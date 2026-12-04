package release

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// NPMPackage is the npm wrapper package name.
const NPMPackage = "@nirmal-ilink/icore"

// CheckInterval is how often the update notice looks for a new release.
const CheckInterval = 24 * time.Hour

func nowUTC() time.Time { return time.Now().UTC() }

type checkState struct {
	CheckedAt time.Time `json:"checked_at"`
	Latest    string    `json:"latest"`
}

// ciEnvVars mark a CI or automation environment, where notices are noise.
var ciEnvVars = []string{
	"CI", "GITHUB_ACTIONS", "GITLAB_CI", "BUILDKITE", "CIRCLECI", "TF_BUILD",
	"JENKINS_URL", "TEAMCITY_VERSION", "BITBUCKET_BUILD_NUMBER", "CODEBUILD_BUILD_ID",
}

// TelemetryOff reports ICORE_TELEMETRY=0 (or false/off/no). icore sends no telemetry
// at all; the switch also stops the only call it makes on its own, the release check,
// so that "=0" means no outbound call except those a command makes for its job.
func TelemetryOff() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("ICORE_TELEMETRY"))) {
	case "0", "false", "off", "no":
		return true
	}
	return false
}

// NoticeDisabled reports whether the update notice must be skipped in this environment.
func NoticeDisabled() bool {
	if v := strings.ToLower(os.Getenv("ICORE_NO_UPDATE_NOTIFIER")); v != "" && v != "0" && v != "false" {
		return true
	}
	if TelemetryOff() {
		return true
	}
	for _, k := range ciEnvVars {
		if os.Getenv(k) != "" {
			return true
		}
	}
	return false
}

// Notifier checks for a newer release at most once per CheckInterval. The network
// check runs in the background while the command runs and is never waited on: Result
// only reports what is already known, so a slow network never delays a command.
type Notifier struct {
	statePath string
	current   string
	done      chan string
}

// StartNotifier begins a background check when one is due. It returns nil when the
// notice is disabled or the running binary is not a release build.
func StartNotifier(stateDir, current string, client *Client) *Notifier {
	if NoticeDisabled() || stateDir == "" {
		return nil
	}
	if _, err := NormalizeVersion(current); err != nil {
		return nil // dev builds
	}
	n := &Notifier{statePath: filepath.Join(stateDir, "update-check.json"), current: current, done: make(chan string, 1)}
	st := n.read()
	if time.Since(st.CheckedAt) < CheckInterval {
		n.done <- st.Latest
		return n
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		latest, err := client.Latest(ctx)
		if err != nil {
			n.done <- st.Latest // keep the last known answer; retry next run
			return
		}
		n.write(checkState{CheckedAt: nowUTC(), Latest: latest})
		n.done <- latest
	}()
	return n
}

// Result returns the newer version if one is known right now, else "".
func (n *Notifier) Result() string {
	if n == nil {
		return ""
	}
	select {
	case latest := <-n.done:
		if Newer(latest, n.current) {
			return latest
		}
	default:
	}
	return ""
}

func (n *Notifier) read() checkState {
	var st checkState
	b, err := os.ReadFile(n.statePath)
	if err == nil {
		_ = json.Unmarshal(b, &st)
	}
	return st
}

func (n *Notifier) write(st checkState) {
	if err := os.MkdirAll(filepath.Dir(n.statePath), 0o700); err != nil {
		return
	}
	b, _ := json.Marshal(st)
	f, err := os.CreateTemp(filepath.Dir(n.statePath), ".update-check-*.tmp")
	if err != nil {
		return
	}
	tmp := f.Name()
	_, werr := f.Write(b)
	if cerr := f.Close(); werr == nil && cerr == nil && os.Rename(tmp, n.statePath) == nil {
		return
	}
	_ = os.Remove(tmp)
}
