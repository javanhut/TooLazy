// Package version is which TooLazy this is, and whether there's a newer one.
package version

import (
	"cmp"
	"fmt"
	"regexp"
	"strconv"

	"toolazy"
	"toolazy/src/internal/notice"
)

// Version is a semantic version, without the extras for prereleases and builds.
type Version struct{ Major, Minor, Patch int }

// Current is the version of this program.
var Current = func() Version {
	current, err := Parse(toolazy.VersionFile)
	if err != nil {
		panic(err) // it was built like this, and the tests notice
	}
	return current
}()

func (v Version) String() string { return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch) }

// Before is whether other is a newer version.
func (v Version) Before(other Version) bool {
	return cmp.Or(cmp.Compare(v.Major, other.Major), cmp.Compare(v.Minor, other.Minor), cmp.Compare(v.Patch, other.Patch)) < 0
}

// line is the only form a version is accepted in, as in scripts/version.sh.
var line = regexp.MustCompile(`(?m)^version = "(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})\.(0|[1-9][0-9]{0,5})"$`)

// Parse reads version.toml. It may come from the internet, so it takes three numbers
// from it and nothing else.
func Parse(file string) (Version, error) {
	found := line.FindAllStringSubmatch(file, -1)
	if len(found) != 1 {
		return Version{}, notice.Errorf(`version.toml needs one line such as: version = "0.1.0"`)
	}
	var numbers [3]int
	for index := range numbers {
		numbers[index], _ = strconv.Atoi(found[0][index+1]) // six digits at most
	}
	return Version{numbers[0], numbers[1], numbers[2]}, nil
}
