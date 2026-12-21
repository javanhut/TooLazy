//go:build darwin

package avatar

import (
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"

	"toolazy/src/internal/notice"
	"toolazy/src/internal/tool"
	"toolazy/src/internal/wire"
)

// Look is how captions look. The model changes it when the person asks.
type Look struct {
	// Font is system, rounded, serif, mono or the name of an installed font.
	Font string `json:"font"`
	// Size is in macOS points. Long captions are drawn smaller, in proportion.
	Size float64 `json:"size"`
	// Color and Background are #RRGGBB. The background is always solid: captions
	// appear over anything, and must stay readable over all of it.
	Color      string `json:"color"`
	Background string `json:"background"`
}

// DefaultLook is white on black in the system font, as captions always looked.
var DefaultLook = Look{Font: "system", Size: 21, Color: "#FFFFFF", Background: "#000000"}

const (
	// Smaller is hard to read at a glance, and larger leaves room for only a few
	// words in a caption that has to fit on the screen.
	minCaptionSize, maxCaptionSize = 12, 48
	// minContrast is WCAG's ratio for normal text.
	minContrast = 4.5
)

// fontNames are the fonts that need no installed name.
var fontNames = map[string]bool{"system": true, "rounded": true, "serif": true, "mono": true}

// Changed is the look with what the arguments of the captions tool ask for. reset
// starts from the default, and what else is given changes that.
func (l Look) Changed(arguments map[string]any) (Look, error) {
	if reset, _ := arguments["reset"].(bool); reset {
		l = DefaultLook
	}
	if value, given := arguments["font"]; given && value != nil {
		font, _ := value.(string)
		font = strings.TrimSpace(font)
		if lower := strings.ToLower(font); fontNames[lower] {
			font = lower
		}
		if font == "" || len(font) > 128 || strings.ContainsRune(font, 0) {
			return l, notice.Errorf("font must be system, rounded, serif, mono or the name of an installed font.")
		}
		l.Font = font
	}
	if value, given := arguments["size"]; given && value != nil {
		size, ok := wire.Number(value)
		if !ok || size < minCaptionSize || size > maxCaptionSize {
			return l, notice.Errorf("size must be %d to %d points. They're %g now.", minCaptionSize, maxCaptionSize, l.Size)
		}
		l.Size = math.Round(size*2) / 2
	}
	for key, field := range map[string]*string{"color": &l.Color, "background": &l.Background} {
		value, given := arguments[key]
		if !given || value == nil {
			continue
		}
		text, _ := value.(string)
		if !isColor(text) {
			return l, notice.Errorf("%s must be a #RRGGBB color, such as #FFD60A.", key)
		}
		*field = strings.ToUpper(text)
	}
	if ratio := contrast(l.Color, l.Background); ratio < minContrast {
		return l, notice.Errorf("%s on %s would be hard to read (contrast %.1f:1, at least %.1f:1 is needed). Change the other color too, or choose another.",
			l.Color, l.Background, ratio, minContrast)
	}
	return l, nil
}

// String describes the look for the model and the person.
func (l Look) String() string {
	return fmt.Sprintf("font %s, %g points, %s on %s", l.Font, l.Size, l.Color, l.Background)
}

func isColor(text string) bool {
	if len(text) != 7 || text[0] != '#' {
		return false
	}
	_, err := hex.DecodeString(text[1:])
	return err == nil
}

// contrast is the WCAG contrast ratio of two #RRGGBB colors, from 1 to 21.
func contrast(a, b string) float64 {
	la, lb := luminance(a), luminance(b)
	return (max(la, lb) + 0.05) / (min(la, lb) + 0.05)
}

func luminance(color string) float64 {
	rgb, _ := hex.DecodeString(strings.TrimPrefix(color, "#"))
	if len(rgb) != 3 {
		return 0
	}
	channel := func(value byte) float64 {
		c := float64(value) / 255
		if c <= 0.04045 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(rgb[0]) + 0.7152*channel(rgb[1]) + 0.0722*channel(rgb[2])
}

// lookFile is where the look is kept between sessions.
const lookFile = "captions.json"

// LoadLook reads the look kept in a folder. Without one, or with one that's no good
// any more, it's the default.
func LoadLook(folder string) (Look, error) {
	data, err := os.ReadFile(filepath.Join(folder, lookFile))
	if errors.Is(err, fs.ErrNotExist) {
		return DefaultLook, nil
	}
	if err != nil {
		return DefaultLook, err
	}
	decoded, err := wire.Decode(data)
	kept, ok := decoded.(map[string]any)
	if err != nil || !ok {
		return DefaultLook, fmt.Errorf("%s isn't a look", lookFile)
	}
	look, err := DefaultLook.Changed(kept)
	if err != nil {
		return DefaultLook, fmt.Errorf("%s: %w", lookFile, err)
	}
	return look, nil
}

// SaveLook keeps a look in a folder. The default is kept by having none.
func SaveLook(folder string, look Look) error {
	path := filepath.Join(folder, lookFile)
	if look == DefaultLook {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}
	data, err := wire.Encode(look)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return err
	}
	// Written beside it first, so it's never half a file.
	if err := os.WriteFile(path+".new", append(data, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(path+".new", path)
}

// Restyle carries out the captions tool: it changes how captions look, at once, and
// keeps that for next time. Tools run one at a time, so changes can't cross.
func (a *Avatar) Restyle(arguments map[string]any) tool.Result {
	look, err := a.Look().Changed(arguments)
	if err == nil {
		err = a.UseLook(look) // outside the lock: Apply waits for the main thread
	}
	if err != nil {
		return tool.Result{Text: err.Error() + " Nothing was changed.", IsError: true}
	}
	text := "Captions now use " + look.String() + "."
	if a.Keep != nil {
		if err := a.Keep(look); err != nil {
			text += fmt.Sprintf(" This won't be remembered next time: %v", err)
		}
	}
	return tool.Result{Text: text}
}

// Look is how captions look now.
func (a *Avatar) Look() Look {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.look == (Look{}) {
		return DefaultLook
	}
	return a.look
}

// UseLook shows captions with a look, such as the one kept from last time.
func (a *Avatar) UseLook(look Look) error {
	if a.Apply != nil {
		if err := a.Apply(look); err != nil {
			return err
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.look = look
	return nil
}
