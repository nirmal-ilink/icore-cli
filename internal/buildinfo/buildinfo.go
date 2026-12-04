// Package buildinfo holds values stamped into the binary at release time.
package buildinfo

import "runtime"

// Set with -ldflags "-X github.com/nirmal-ilink/icore-cli/internal/buildinfo.Version=…" by GoReleaser.
var (
	Version = "dev"
	Commit  = ""
	Date    = ""
)

// Repository is the GitHub repository that publishes releases.
const Repository = "nirmal-ilink/icore-cli"

// Info is the stable JSON shape printed by `icore version --json`.
type Info struct {
	Version   string `json:"version"`
	Commit    string `json:"commit"`
	BuildDate string `json:"build_date"`
	GoVersion string `json:"go_version"`
	OS        string `json:"os"`
	Arch      string `json:"arch"`
}

// Get returns the build information of the running binary.
func Get() Info {
	return Info{
		Version:   Version,
		Commit:    Commit,
		BuildDate: Date,
		GoVersion: runtime.Version(),
		OS:        runtime.GOOS,
		Arch:      runtime.GOARCH,
	}
}

// IsRelease reports whether the binary came from a tagged release build.
func IsRelease() bool { return Version != "dev" && Version != "" }
