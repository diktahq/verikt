package guide

import (
	"strings"
	"testing"
)

// verikt new refuses rate-limiting on Hono. An agent following the interview
// must not be told to suggest it to every http-api service.
func TestInterviewDoesNotSuggestRateLimitingOnHono(t *testing.T) {
	var b strings.Builder
	writeInterviewProtocol(&b)
	for _, line := range strings.Split(b.String(), "\n") {
		if strings.Contains(line, "`http-api` →") && strings.Contains(line, "rate-limiting") && !strings.Contains(line, "Hono") {
			t.Errorf("the interview suggests rate-limiting for every http-api, Hono included:\n%s", line)
		}
	}
}
