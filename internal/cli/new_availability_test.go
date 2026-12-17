package cli

import (
	"strings"
	"testing"
)

// verikt new refuses rate-limiting on Hono, so it must not tell a Hono
// project to add it. On Express the advice stands.
func TestNewAdvisesOnlyCapabilitiesTheFrameworkCanUse(t *testing.T) {
	for framework, wantAdvice := range map[string]bool{"hono": false, "express": true} {
		t.Run(framework, func(t *testing.T) {
			chdir(t, t.TempDir())
			out := captureStdout(t, func() {
				if _, err := executeCommand(t,
					"new", "svc", "--language", "typescript", "--arch", "hexagonal",
					"--cap", "http-api", "--no-wizard",
					"--set", "skip_hooks=true", "--set", "NodeVersion=20", "--set", "HttpFramework="+framework,
				); err != nil {
					t.Errorf("new: %v", err)
				}
			})
			if got := strings.Contains(out, "Add rate-limiting"); got != wantAdvice {
				t.Errorf("advice to add rate-limiting shown = %v, want %v:\n%s", got, wantAdvice, out)
			}
		})
	}
}
