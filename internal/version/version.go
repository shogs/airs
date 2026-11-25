// Package version says which airs this is.
package version

import (
	"runtime/debug"
	"strings"
)

// Version is set by release builds (-ldflags -X); see .goreleaser.yaml.
var Version string

// String is the release version, the one Go recorded for a build from source
// (a tag, or a pseudo-version between tags), or "dev".
func String() string {
	build := ""
	if bi, ok := debug.ReadBuildInfo(); ok {
		build = bi.Main.Version
	}
	return pick(Version, build)
}

func pick(set, build string) string {
	v := set
	if v == "" {
		v = build
	}
	if v == "" || v == "(devel)" {
		return "dev"
	}
	return strings.TrimPrefix(v, "v")
}
