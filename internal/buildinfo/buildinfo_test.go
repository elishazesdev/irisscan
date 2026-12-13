package buildinfo

import (
	"strings"
	"testing"
)

// TestStampNeverEmpty is the contract the screenshot rule rests on: a missing
// -ldflags value must degrade to a visible literal, never to an empty string
// that would render as a blank footer.
func TestStampNeverEmpty(t *testing.T) {
	ver, sha, at := Stamp()
	for name, v := range map[string]string{"version": ver, "git_sha": sha, "built_at": at} {
		if strings.TrimSpace(v) == "" {
			t.Errorf("%s is empty — a screenshot could not be attributed to a build", name)
		}
	}
	if ver == "unknown" && sha == "unknown" && at == "unknown" {
		t.Errorf("all three fields unknown: neither -ldflags nor ReadBuildInfo supplied anything")
	}
}

// TestLineIsStable pins the exact rendering shared by the footer and
// /v1/status, so the two can never drift apart.
func TestLineIsStable(t *testing.T) {
	ver, sha, at := Stamp()
	want := ver + " · " + sha + " · built " + at
	if got := Line(); got != want {
		t.Fatalf("Line() = %q, want %q", got, want)
	}
	if strings.Count(Line(), " · ") != 2 {
		t.Errorf("Line() = %q, want exactly two separators", Line())
	}
}
