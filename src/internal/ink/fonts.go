package ink

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/image/font/opentype"
)

// fontFolders are where macOS and Linux keep fonts.
var fontFolders = []string{
	"/System/Library/Fonts", "/Library/Fonts", "~/Library/Fonts",
	"/usr/share/fonts", "/usr/local/share/fonts", "~/.local/share/fonts",
}

// fontKey is a font's name without what differs between ways to write it.
func fontKey(name string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, name)
}

// fontFiles are the installed fonts, by the name of their file.
var fontFiles = sync.OnceValue(func() map[string]string {
	files := map[string]string{}
	home, _ := os.UserHomeDir()
	for _, folder := range fontFolders {
		if rest, inHome := strings.CutPrefix(folder, "~"); inHome {
			folder = home + rest
		}
		filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return nil // such as a folder that isn't there
			}
			switch kind := strings.ToLower(filepath.Ext(path)); kind {
			case ".ttf", ".otf", ".ttc":
				key := fontKey(strings.TrimSuffix(entry.Name(), filepath.Ext(path)))
				for _, usual := range []string{key, strings.TrimSuffix(key, "regular")} {
					if files[usual] == "" {
						files[usual] = path
					}
				}
			}
			return nil
		})
	}
	return files
})

var (
	fontsMu sync.Mutex
	fonts   = map[string]*opentype.Font{}
)

// fontNamed is the font for a name: system, mono, serif or an installed one. An
// unknown name gives the system font.
func fontNamed(name string) *opentype.Font {
	key := fontKey(name)
	switch key {
	case "", "system":
		return regular()
	case "mono":
		return mono()
	}
	fontsMu.Lock()
	defer fontsMu.Unlock()
	if known := fonts[key]; known != nil {
		return known
	}
	candidates := []string{key}
	if key == "serif" {
		candidates = []string{"georgia", "dejavuserif", "liberationserif", "notoserif"}
	}
	found := regular()
	for _, candidate := range candidates {
		if font := readFont(fontFiles()[candidate]); font != nil {
			found = font
			break
		}
	}
	if len(fonts) < 64 { // names come from a model
		fonts[key] = found
	}
	return found
}

func readFont(path string) *opentype.Font {
	if path == "" {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	collection, err := opentype.ParseCollection(data) // a single font counts as one
	if err != nil {
		return nil
	}
	font, err := collection.Font(0)
	if err != nil {
		return nil
	}
	return font
}
