package scaffold

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Suggestion represents a capability the user might want to add.
type Suggestion struct {
	Capability string
	Reason     string
}

// SuggestedCapability is one entry under suggests: in capability.yaml. It is
// written either as a bare capability name or as a mapping that also says why
// the two belong together:
//
//	suggests:
//	  - health
//	  - capability: rate-limiting
//	    reason: "HTTP APIs need rate limiting to prevent abuse"
//
// With no reason, the suggested capability's own description is shown.
type SuggestedCapability struct {
	Capability string `yaml:"capability" json:"capability"`
	Reason     string `yaml:"reason,omitempty" json:"reason,omitempty"`
}

// UnmarshalYAML accepts both forms. Unknown keys are refused so that a typo
// such as "because:" fails loudly instead of dropping the reason.
func (s *SuggestedCapability) UnmarshalYAML(node *yaml.Node) error {
	switch node.Kind {
	case yaml.ScalarNode:
		s.Capability = strings.TrimSpace(node.Value)
	case yaml.MappingNode:
		for i := 0; i+1 < len(node.Content); i += 2 {
			key, val := node.Content[i].Value, node.Content[i+1].Value
			if node.Content[i+1].Kind != yaml.ScalarNode {
				return fmt.Errorf("line %d: suggests %s must be text", node.Content[i+1].Line, key)
			}
			switch key {
			case "capability":
				s.Capability = strings.TrimSpace(val)
			case "reason":
				s.Reason = strings.TrimSpace(val)
			default:
				return fmt.Errorf("line %d: unknown suggests key %q (want capability, reason)", node.Content[i].Line, key)
			}
		}
	default:
		return fmt.Errorf("line %d: suggests entry must be a capability name or a {capability, reason} mapping", node.Line)
	}
	if s.Capability == "" {
		return fmt.Errorf("line %d: suggests entry names no capability", node.Line)
	}
	return nil
}

// ComputeSuggestions returns the capabilities that the selected ones suggest
// in their capability.yaml, in selection order, each once. It leaves out any
// that are already selected, and any that conflict with a selected one in
// either direction: a suggestion the user cannot add is not a suggestion.
// capability.yaml is the only source: the wizards of verikt new and verikt
// init and every guide read suggestions from here.
//
// A selected capability with no manifest in templateFS is skipped: verikt.yaml
// may name one this provider does not ship, and there is nothing to suggest
// from. A manifest that exists but cannot be parsed is an error.
func ComputeSuggestions(templateFS fs.FS, selected []string) ([]Suggestion, error) {
	if templateFS == nil || len(selected) == 0 {
		return nil, nil
	}
	selectedSet := make(map[string]bool, len(selected))
	for _, s := range selected {
		selectedSet[s] = true
	}
	excluded := maps.Clone(selectedSet)
	var suggested []SuggestedCapability
	for _, name := range selected {
		cm, err := readSuggestionManifest(templateFS, name)
		if err != nil {
			return nil, err
		}
		if cm == nil {
			continue
		}
		for _, c := range cm.Conflicts {
			excluded[c] = true
		}
		suggested = append(suggested, cm.Suggests...)
	}
	return suggestionsFrom(templateFS, suggested, selectedSet, excluded)
}

// suggestionsFrom keeps each suggested capability once, unless it is excluded
// or its own manifest conflicts with a selected capability, and gives each the
// pairing reason or, failing that, the target's description.
func suggestionsFrom(templateFS fs.FS, suggested []SuggestedCapability, selected, excluded map[string]bool) ([]Suggestion, error) {
	seen := map[string]bool{}
	var suggestions []Suggestion
	for _, sc := range suggested {
		if excluded[sc.Capability] || seen[sc.Capability] {
			continue
		}
		seen[sc.Capability] = true
		target, err := readSuggestionManifest(templateFS, sc.Capability)
		if err != nil {
			return nil, err
		}
		reason := sc.Reason
		if target != nil {
			if slices.ContainsFunc(target.Conflicts, func(c string) bool { return selected[c] }) {
				continue
			}
			if reason == "" {
				reason = target.Description
			}
		}
		suggestions = append(suggestions, Suggestion{Capability: sc.Capability, Reason: reason})
	}
	return suggestions, nil
}

// readSuggestionManifest returns nil, nil when name has no capability.yaml.
func readSuggestionManifest(templateFS fs.FS, name string) (*CapabilityManifest, error) {
	data, err := fs.ReadFile(templateFS, path.Join("templates", "capabilities", name, "capability.yaml"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read capability %q: %w", name, err)
	}
	cm, err := ParseCapabilityManifest(data)
	if err != nil {
		return nil, fmt.Errorf("capability %q: %w", name, err)
	}
	return cm, nil
}

// CapabilityWarning represents a potential issue with the selected capability combination.
type CapabilityWarning struct {
	Key      string   // the triggering capability (ifHas), used as override key
	Missing  []string // the capabilities the warning asks the user to add
	Message  string
	Critical bool // true = 🔴 MUST, false = 🟡 SHOULD
}

// warningRule defines when to warn about a capability combination.
type warningRule struct {
	ifHas    string   // capability that triggers the check
	missing  []string // warn if NONE of these are selected
	message  string
	critical bool // true = 🔴 MUST, false = 🟡 SHOULD
}

var defaultWarningRules = []warningRule{
	// 🔴 MUST — skipping causes data loss, duplicates, or security breaches.
	{ifHas: "http-client", missing: []string{"circuit-breaker"}, message: "**http-client without circuit-breaker** → A slow/failing dependency exhausts your connection pool and cascades failure to your callers. Add circuit-breaker.", critical: true},
	{ifHas: "multi-tenancy", missing: []string{"auth-jwt"}, message: "**multi-tenancy without auth** → Any caller can impersonate any tenant by setting the header. Add auth-jwt to verify identity before trusting tenant context.", critical: true},
	{ifHas: "event-bus", missing: []string{"outbox"}, message: "**event-bus without outbox** → Events published after DB commit can be lost on crash. Add outbox for guaranteed delivery.", critical: true},

	// 🟡 SHOULD — skipping creates operational blind spots or reliability gaps.
	{ifHas: "postgres", missing: []string{"uuid"}, message: "**postgres without uuid** → Auto-increment IDs leak row counts. Random UUIDs fragment indexes. Use UUIDv7 (time-sortable, index-friendly).", critical: false},
	{ifHas: "mysql", missing: []string{"uuid"}, message: "**mysql without uuid** → Auto-increment IDs leak row counts. Random UUIDs fragment indexes. Use UUIDv7 (time-sortable, index-friendly).", critical: false},
	{ifHas: "http-api", missing: []string{"health"}, message: "**http-api without health** → Load balancers and Kubernetes need /healthz and /readyz to route traffic correctly.", critical: false},
	{ifHas: "kafka-consumer", missing: []string{"graceful"}, message: "**kafka-consumer without graceful shutdown** → Abrupt exit causes consumer group rebalancing storms and duplicate message processing.", critical: false},
	{ifHas: "grpc", missing: []string{"health"}, message: "**grpc without health** → gRPC services should implement the health checking protocol for load balancer integration.", critical: false},
	{ifHas: "http-api", missing: []string{"observability", "request-id"}, message: "**http-api without request-id** → Without request ID propagation, you cannot trace a request across logs. Add request-id at minimum.", critical: false},
	{ifHas: "http-api", missing: []string{"rate-limiting"}, message: "**http-api without rate-limiting** → Public APIs are vulnerable to abuse and thundering herd. Add rate-limiting.", critical: false},
	{ifHas: "http-client", missing: []string{"retry"}, message: "**http-client without retry** → Transient failures silently propagate. Add retry with exponential backoff for idempotent calls.", critical: false},
	{ifHas: "http-api", missing: []string{"cors"}, message: "**http-api without cors** → Browser clients will be blocked by CORS policy. Add cors if this API serves browser traffic.", critical: false},
}

// CapabilityWarnings returns warnings about potentially problematic capability combinations.
func CapabilityWarnings(selected []string) []CapabilityWarning {
	selectedSet := make(map[string]bool, len(selected))
	for _, s := range selected {
		selectedSet[s] = true
	}

	var warnings []CapabilityWarning
	for _, rule := range defaultWarningRules {
		if !selectedSet[rule.ifHas] {
			continue
		}
		// Warn only if NONE of the missing capabilities are selected.
		hasSome := false
		for _, m := range rule.missing {
			if selectedSet[m] {
				hasSome = true
				break
			}
		}
		if !hasSome {
			warnings = append(warnings, CapabilityWarning{Key: rule.ifHas, Missing: rule.missing, Message: rule.message, Critical: rule.critical})
		}
	}
	return warnings
}
