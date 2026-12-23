// Package version holds peak's version, stamped in at build time:
//
//	go build -ldflags "-X github.com/strikeraryu/peak/internal/version.Version=v0.1.0 ..."
//
// Release builds (GoReleaser) set all three. A `go install ...@v0.1.0` build
// gets its version from the module info instead; a plain local build is "dev".
package version

import (
	"fmt"
	"runtime/debug"
)

var (
	Version = "dev"
	Commit  = ""
	Date    = ""
)

// Current returns the running version, e.g. "v0.1.0" or "dev".
func Current() string {
	if Version != "dev" {
		return Version
	}
	if v := goInstallVersion(); v != "" {
		return v
	}
	return Version
}

// GoInstalled reports whether this binary came from `go install` (it has a
// module version but no release stamp).
func GoInstalled() bool { return Version == "dev" && goInstallVersion() != "" }

func goInstallVersion() string {
	bi, ok := debug.ReadBuildInfo()
	if !ok || bi.Main.Version == "" || bi.Main.Version == "(devel)" {
		return ""
	}
	return bi.Main.Version
}

// String is the line `peak --version` prints.
func String() string {
	s := "peak " + Current()
	if Commit != "" {
		c := Commit
		if len(c) > 7 {
			c = c[:7]
		}
		s += fmt.Sprintf(" (%s", c)
		if Date != "" {
			s += ", " + Date
		}
		s += ")"
	}
	return s
}
