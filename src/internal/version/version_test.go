package version

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParse(t *testing.T) {
	for file, want := range map[string]Version{
		"version = \"0.1.0\"\n":                       {0, 1, 0},
		"# version = \"9.9.9\"\nversion = \"1.20.3\"": {1, 20, 3},
	} {
		if got, err := Parse(file); err != nil || got != want {
			t.Errorf("%q: got %v, %v", file, got, err)
		}
	}
	for _, file := range []string{
		"", "<html>404</html>", `version = "1.0"`, `version = "01.0.0"`, `version = "1.0.0-beta"`, `version = "1.0.0; rm -rf"`,
		`version = "1.0.9999999"`, "version = \"1.0.0\"\nversion = \"2.0.0\"",
	} {
		if got, err := Parse(file); err == nil {
			t.Errorf("%q: accepted as %v", file, got)
		}
	}
}

func TestBefore(t *testing.T) {
	rising := []Version{{}, {0, 1, 9}, {0, 1, 10}, {0, 2, 0}, {1, 0, 0}, {1, 0, 1}}
	for i, a := range rising {
		for j, b := range rising {
			if a.Before(b) != (i < j) {
				t.Errorf("%v before %v: %v", a, b, a.Before(b))
			}
		}
	}
}

// github is a checker for version 0.1.5 against a server that counts its visits.
func github(t *testing.T, answer http.HandlerFunc) (c *Checker, visits *int, latest *Version, on *bool) {
	visits, latest, on = new(int), new(Version), new(bool)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*visits++
		answer(w, r)
	}))
	t.Cleanup(server.Close)
	c = NewChecker(t.TempDir(), func(newest Version, checking bool) { *latest, *on = newest, checking })
	c.current, c.source = Version{0, 1, 5}, server.URL
	return
}

func says(text string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(text)) }
}

func TestCheckAsksOnceADay(t *testing.T) {
	c, visits, latest, on := github(t, says(`version = "0.2.0"`))
	c.check()
	c.check()
	if *visits != 1 || *latest != (Version{0, 2, 0}) || !*on {
		t.Fatalf("asked %d times, showing %v, %v", *visits, *latest, *on)
	}
	for _, checked := range []time.Time{time.Now().Add(-25 * time.Hour), time.Now().Add(time.Hour)} { // or the clock was wrong
		c.change(func(now *kept) { now.Checked = checked })
		c.check()
	}
	if *visits != 3 {
		t.Errorf("asked %d times", *visits)
	}
	c.current = Version{0, 2, 0} // it was installed
	if c.check(); *latest != (Version{}) {
		t.Errorf("still offers %v", *latest)
	}
}

func TestTurnedOff(t *testing.T) {
	c, visits, latest, on := github(t, says(`version = "0.2.0"`))
	c.Toggle()
	c.check()
	if *visits != 0 || *on || *latest != (Version{}) {
		t.Fatalf("asked %d times, showing %v, %v", *visits, *latest, *on)
	}
	c.Toggle()
	c.check()
	if *visits != 1 || !*on || *latest != (Version{0, 2, 0}) {
		t.Errorf("asked %d times, showing %v, %v", *visits, *latest, *on)
	}
}

func TestTurnedOffWhileAsking(t *testing.T) {
	var c *Checker
	c, _, latest, on := github(t, func(w http.ResponseWriter, r *http.Request) {
		c.Toggle()
		says(`version = "0.2.0"`)(w, r)
	})
	if c.check(); *on || *latest != (Version{}) || !c.read().Off {
		t.Errorf("showing %v, %v", *latest, *on)
	}
}

// Whatever goes wrong, it stays quiet, and tries again the next hour.
func TestBadAnswers(t *testing.T) {
	for name, answer := range map[string]http.HandlerFunc{
		"older":    says(`version = "0.1.4"`),
		"nonsense": says("<html>hello</html>"),
		"too long": says(`version = "9.0.0"` + "\n" + strings.Repeat("#", fileMax)),
		"missing": func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte(`version = "9.0.0"`))
		},
		"elsewhere": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/other" {
				says(`version = "9.0.0"`)(w, r)
				return
			}
			http.Redirect(w, r, "/other", http.StatusFound)
		},
	} {
		c, _, latest, on := github(t, answer)
		if c.check(); *latest != (Version{}) || !*on || c.read().Checked.IsZero() != (name != "older") {
			t.Errorf("%s: showing %v, kept %+v", name, *latest, c.read())
		}
	}
}

// TestScript covers how GitHub Actions raises the version.
func TestScript(t *testing.T) {
	root := t.TempDir()
	script, err := os.ReadFile("../../../scripts/version.sh")
	if err != nil {
		t.Fatal(err)
	}
	os.Mkdir(filepath.Join(root, "scripts"), 0o700)
	path, file := filepath.Join(root, "scripts", "version.sh"), filepath.Join(root, "version.toml")
	os.WriteFile(path, script, 0o600)
	const comment = "# About \"this\".\n"
	for _, test := range []struct{ from, raise, want string }{
		{"0.1.0", "", "0.1.0"}, {"0.1.0", "patch", "0.1.1"}, {"0.1.9", "patch", "0.1.10"}, {"0.1.7", "v0.2.0", "0.2.0"},
		{"0.9.7", "v1.0.0", "1.0.0"}, {"0.1.9", "v0.1.10", "0.1.10"},
		{"0.2.0", "v0.2.0", ""}, {"0.2.0", "v0.1.9", ""}, {"1.0.0", "v0.9.9", ""}, {"0.1.0", "v0.2", ""}, {"0.1.0", "v1.0.0-beta", ""},
		{"0.1.0", "v1.0.0\n2.0.0", ""}, {"0.1.0", "v$(id)", ""}, {"0.1.0", "minor", ""}, {"0.1", "patch", ""},
	} {
		before := comment + `version = "` + test.from + "\"\n"
		os.WriteFile(file, []byte(before), 0o600)
		arguments := []string{path}
		if test.raise != "" {
			arguments = append(arguments, test.raise)
		}
		output, err := exec.Command("sh", arguments...).Output()
		after, _ := os.ReadFile(file)
		want := comment + `version = "` + test.want + "\"\n"
		if test.want == "" {
			want = before
		}
		if got := strings.TrimSpace(string(output)); got != test.want || (err != nil) != (test.want == "") || string(after) != want {
			t.Errorf("%s, %q: got %q, %v, file %q", test.from, test.raise, got, err, after)
		}
	}
}
