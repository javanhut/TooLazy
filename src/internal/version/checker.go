package version

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"toolazy/src/internal/notice"
	"toolazy/src/internal/wire"
)

const (
	// Page shows the person what's new. It's fixed, so nothing that was downloaded
	// decides what opens.
	Page = "https://github.com/javanhut/TooLazy/commits/main"

	source  = "https://raw.githubusercontent.com/javanhut/TooLazy/main/version.toml"
	fileMax = 4 << 10
	// daily is how often to ask, and hourly how often to see if it's time to. The Mac
	// may have slept, been offline, or another TooLazy may have asked already.
	daily  = 24 * time.Hour
	hourly = time.Hour
)

// Checker finds out about newer versions while TooLazy runs. All it does is read a
// version number: it never downloads, runs or installs a program.
type Checker struct {
	file string
	show func(latest Version, on bool)

	current Version
	source  string
	wake    chan struct{}
	mu      sync.Mutex // held to change the file
}

// kept is what every TooLazy on this Mac shares, in a file.
type kept struct {
	Off     bool      `json:"off"`
	Checked time.Time `json:"checked"`
	Latest  Version   `json:"latest"`
}

// NewChecker keeps what it knows in a folder. show is told about the latest version,
// which is zero unless it's newer than this one, and whether checking is on.
func NewChecker(folder string, show func(latest Version, on bool)) *Checker {
	return &Checker{file: filepath.Join(folder, "updates.json"), show: show, current: Current, source: source, wake: make(chan struct{}, 1)}
}

// Run checks once a day, for as long as the program runs.
func (c *Checker) Run() {
	for {
		c.check()
		select {
		case <-c.wake:
		case <-time.After(hourly):
		}
	}
}

// Toggle turns checking on or off, for every TooLazy on this Mac.
func (c *Checker) Toggle() {
	if err := c.change(func(now *kept) { now.Off = !now.Off }); err != nil {
		notice.Logf("Couldn't change checking for updates: %v.", err)
	}
	select {
	case c.wake <- struct{}{}:
	default: // it's about to look anyway
	}
}

func (c *Checker) check() {
	now := c.read()
	c.tell(now)
	if since := time.Since(now.Checked); now.Off || since >= 0 && since < daily {
		return
	}
	latest, err := c.fetch()
	if err != nil {
		return // such as offline: try again in an hour, without bothering anyone
	}
	if err := c.change(func(now *kept) { now.Checked, now.Latest = time.Now(), latest }); err != nil {
		notice.Logf("Couldn't keep when TooLazy last checked for updates: %v.", err)
	}
	// Not what was read before, because the person may have turned it off meanwhile.
	now = c.read()
	c.tell(now)
}

func (c *Checker) tell(now kept) {
	if now.Off || !c.current.Before(now.Latest) {
		now.Latest = Version{}
	}
	c.show(now.Latest, !now.Off)
}

// fetch asks GitHub for the latest version. It sends nothing about the person or
// their Mac, not even which version they have.
func (c *Checker) fetch() (Version, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.source, nil)
	if err != nil {
		return Version{}, err
	}
	client := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		return Version{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return Version{}, notice.Errorf("GitHub answered %s", response.Status)
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, fileMax+1))
	if err != nil {
		return Version{}, err
	}
	if len(data) > fileMax {
		return Version{}, notice.Errorf("version.toml is too long")
	}
	return Parse(string(data))
}

// read returns what's kept, or nothing if there's no file that makes sense.
func (c *Checker) read() kept {
	var now kept
	data, err := os.ReadFile(c.file)
	if err != nil || json.Unmarshal(data, &now) != nil {
		return kept{}
	}
	return now
}

func (c *Checker) change(change func(*kept)) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.read()
	change(&now)
	data, err := wire.Encode(now)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(c.file), 0o700); err != nil {
		return err
	}
	// Written beside it first, so it's never half a file.
	beside, err := os.CreateTemp(filepath.Dir(c.file), "updates-*.new")
	if err != nil {
		return err
	}
	defer os.Remove(beside.Name()) // which fails once it's moved
	_, err = beside.Write(append(data, '\n'))
	if closed := beside.Close(); err == nil {
		err = closed
	}
	if err != nil {
		return err
	}
	return os.Rename(beside.Name(), c.file)
}
