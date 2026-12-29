package portable

import (
	"github.com/obahamondev/Minka/internal/domain"
	"runtime/debug"
)

// ControllerRevision is the controller base bound into a clean native build.
// Missing VCS metadata cannot be filled from command-line flags or a journal.
func ControllerRevision() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	sha, clean := "", false
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			sha = s.Value
		case "vcs.modified":
			clean = s.Value == "false"
		}
	}
	if clean && domain.SHA(sha) {
		return sha
	}
	return ""
}
