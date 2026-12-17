package guide

import (
	"strings"
	"testing"
)

func interviewLines() []string {
	var b strings.Builder
	writeInterviewProtocol(&b)
	return strings.Split(b.String(), "\n")
}

// verikt new refuses rate-limiting on Hono. The interview still suggests it
// for http-api, with the frameworks it works on, and never unqualified.
func TestInterviewSuggestsRateLimitingOnlyForExpressAndFastify(t *testing.T) {
	suggested := false
	for _, line := range interviewLines() {
		if !strings.Contains(line, "`http-api` →") || !strings.Contains(line, "rate-limiting") {
			continue
		}
		suggested = true
		if !strings.Contains(line, "Express and Fastify only") {
			t.Errorf("the interview suggests rate-limiting without naming the frameworks it works on:\n%s", line)
		}
	}
	if !suggested {
		t.Error("the interview no longer suggests rate-limiting for http-api")
	}
}

// The choices check compares values exactly, so the interview must show the
// literal values --set accepts, not capitalized product names.
func TestInterviewShowsTheHttpFrameworkValuesSetAccepts(t *testing.T) {
	for _, line := range interviewLines() {
		if !strings.Contains(line, "HttpFramework") {
			continue
		}
		for _, value := range []string{"`express`", "`fastify`", "`hono`"} {
			if !strings.Contains(line, value) {
				t.Errorf("the framework question does not show the literal value %s:\n%s", value, line)
			}
		}
		return
	}
	t.Error("the interview no longer asks for the HTTP framework")
}
