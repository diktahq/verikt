package scaffold

import (
	"fmt"

	"github.com/diktahq/verikt/internal/config"
	"go.yaml.in/yaml/v3"
)

// FlexOption supports both plain strings and labeled {label, value} in YAML.
// Plain string "foo" unmarshals as FlexOption{Label: "foo", Value: "foo"}.
// Map {label: "Foo Bar", value: "foo"} unmarshals as FlexOption{Label: "Foo Bar", Value: "foo"}.
type FlexOption struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

func (o *FlexOption) UnmarshalYAML(value *yaml.Node) error {
	if value.Kind == yaml.ScalarNode {
		o.Label = value.Value
		o.Value = value.Value
		return nil
	}
	if value.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: an option is a string or a {label, value} map", value.Line)
	}
	// Checked by hand: node.Decode does not inherit the decoder's KnownFields,
	// so a misspelt "lable" would be dropped and the option shown blank (INV-007).
	// Each value still goes through Decode, which keeps yaml.v3's refusal of a
	// list or a map where a string belongs.
	seen := make(map[string]bool, 2)
	for i := 0; i+1 < len(value.Content); i += 2 {
		key, val := value.Content[i], value.Content[i+1]
		var dst *string
		switch key.Value {
		case "label":
			dst = &o.Label
		case "value":
			dst = &o.Value
		default:
			return fmt.Errorf("line %d: unknown key %q in an option; options take label and value", key.Line, key.Value)
		}
		if seen[key.Value] {
			return fmt.Errorf("line %d: %q appears twice in one option", key.Line, key.Value)
		}
		seen[key.Value] = true
		if err := val.Decode(dst); err != nil {
			return fmt.Errorf("option %s: %w", key.Value, err)
		}
	}
	return nil
}

type WizardConfig struct {
	Steps []WizardStep `yaml:"steps" json:"steps"`
}

type WizardStep struct {
	ID        string           `yaml:"id" json:"id"`
	Questions []WizardQuestion `yaml:"questions" json:"questions"`
}

type WizardQuestion struct {
	Variable string       `yaml:"variable" json:"variable"`
	Prompt   string       `yaml:"prompt" json:"prompt"`
	Type     string       `yaml:"type" json:"type"`
	Validate string       `yaml:"validate,omitempty" json:"validate,omitempty"`
	Options  []FlexOption `yaml:"options,omitempty" json:"options,omitempty"`
	When     string       `yaml:"when,omitempty" json:"when,omitempty"`
}

func ParseWizard(data []byte) (*WizardConfig, error) {
	cfg := &WizardConfig{}
	if err := config.StrictDecode(data, cfg); err != nil {
		return nil, fmt.Errorf("parse wizard: %w", err)
	}
	for i := range cfg.Steps {
		for j := range cfg.Steps[i].Questions {
			if cfg.Steps[i].Questions[j].Type == "" {
				cfg.Steps[i].Questions[j].Type = "input"
			}
		}
	}
	return cfg, nil
}

// ProviderWizardConfig is the top-level wizard that runs before template selection.
// It lives at the provider level (e.g., providers/golang/templates/wizard.yaml).
type ProviderWizardConfig struct {
	Steps     []WizardStep `yaml:"steps" json:"steps"`
	Routing   []RouteRule  `yaml:"routing" json:"routing"`
	FastPaths []FastPath   `yaml:"fast_paths,omitempty" json:"fast_paths,omitempty"`
}

type RouteRule struct {
	Template string `yaml:"template" json:"template"`
	When     string `yaml:"when" json:"when"`
}

type FastPath struct {
	When      string                 `yaml:"when" json:"when"`
	SkipSteps []string               `yaml:"skip_steps" json:"skip_steps"`
	Defaults  map[string]interface{} `yaml:"defaults,omitempty" json:"defaults,omitempty"`
}

func ParseProviderWizard(data []byte) (*ProviderWizardConfig, error) {
	cfg := &ProviderWizardConfig{}
	if err := config.StrictDecode(data, cfg); err != nil {
		return nil, fmt.Errorf("parse provider wizard: %w", err)
	}
	for i := range cfg.Steps {
		for j := range cfg.Steps[i].Questions {
			if cfg.Steps[i].Questions[j].Type == "" {
				cfg.Steps[i].Questions[j].Type = "input"
			}
		}
	}
	return cfg, nil
}

// ResolveTemplate finds the first routing rule whose condition matches.
func (c *ProviderWizardConfig) ResolveTemplate(state map[string]interface{}) (string, error) {
	for _, rule := range c.Routing {
		if evaluateWhen(rule.When, state) {
			return rule.Template, nil
		}
	}
	return "", fmt.Errorf("no template matched intent answers")
}

// ResolveFastPath returns the first matching fast path, or nil if none match.
func (c *ProviderWizardConfig) ResolveFastPath(state map[string]interface{}) *FastPath {
	for i, fp := range c.FastPaths {
		if evaluateWhen(fp.When, state) {
			return &c.FastPaths[i]
		}
	}
	return nil
}
