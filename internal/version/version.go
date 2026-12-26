// Package version holds build metadata for telegram-notify.
//
// The variables are set at build time via -ldflags, e.g.:
//
//	-X github.com/Martins6/telegram-notify/internal/version.Version=v0.1.0
package version

import "fmt"

var (
	// Version is the release version, e.g. "v0.1.0". Defaults to "dev".
	Version = "dev"
	// Commit is the short git SHA of the build.
	Commit = ""
	// Date is the UTC build date (RFC3339).
	Date = ""
)

// String returns a human-readable version line, e.g.
// "telegram-notify v0.1.0 (abc1234, 2026-12-26T18:00:00Z)".
func String() string {
	out := "telegram-notify " + Version
	var extras []string
	if Commit != "" {
		extras = append(extras, Commit)
	}
	if Date != "" {
		extras = append(extras, Date)
	}
	if len(extras) > 0 {
		out += " (" + joinComma(extras) + ")"
	}
	return out
}

func joinComma(parts []string) string {
	s := ""
	for i, p := range parts {
		if i > 0 {
			s += ", "
		}
		s += p
	}
	return s
}

// Short returns just the version, useful for `--version`.
func Short() string { return fmt.Sprintf("%s", Version) }
