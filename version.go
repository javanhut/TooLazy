// Package toolazy only holds what has to be at the root to be built into the program.
package toolazy

import _ "embed"

// VersionFile is version.toml as it was when this was built.
//
//go:embed version.toml
var VersionFile string
