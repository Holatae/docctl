package app

import (
	"runtime/debug"
)

// version sätts vid bygget med
// -ldflags "-X github.com/Holatae/docctl/internal/app.version=v1.2.3".
var version = ""

// Version returnerar docctl:s version. Utan -ldflags används modulversionen
// från go install, och för lokala byggen "dev" plus git-commit om den finns.
func Version() string {
	if version != "" {
		return version
	}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "dev"
	}
	if v := info.Main.Version; v != "" && v != "(devel)" {
		return v
	}
	v := "dev"
	for _, s := range info.Settings {
		if s.Key == "vcs.revision" && len(s.Value) >= 12 {
			v += "+" + s.Value[:12]
		}
	}
	return v
}
