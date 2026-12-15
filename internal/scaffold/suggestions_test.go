package scaffold

import "testing"

func TestCapabilityWarnings(t *testing.T) {
	tests := []struct {
		name     string
		caps     []string
		wantMin  int // minimum expected warnings
		wantZero bool
	}{
		{"postgres without uuid warns", []string{"postgres"}, 1, false},
		{"postgres with uuid no warn", []string{"postgres", "uuid"}, 0, true},
		{"http-api without health warns", []string{"http-api"}, 1, false},
		{"http-api with health fewer warns", []string{"http-api", "health"}, 0, false},
		{"event-bus without outbox warns", []string{"event-bus"}, 1, false},
		{"event-bus with outbox no warn", []string{"event-bus", "outbox"}, 0, true},
		{"empty caps no warnings", []string{}, 0, true},
		{"full stack fewer warnings", []string{"http-api", "postgres", "uuid", "health", "cors", "observability", "request-id", "rate-limiting"}, 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			warnings := CapabilityWarnings(tt.caps)
			if tt.wantZero && len(warnings) != 0 {
				t.Errorf("expected no warnings, got %d: %v", len(warnings), warnings)
			}
			if tt.wantMin > 0 && len(warnings) < tt.wantMin {
				t.Errorf("expected at least %d warnings, got %d", tt.wantMin, len(warnings))
			}
		})
	}
}
