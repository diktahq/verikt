package config

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadVeriktYAML(t *testing.T) {
	path := filepath.Join("testdata", "verikt.yaml")
	cfg, err := LoadVeriktYAML(path)
	if err != nil {
		t.Fatalf("LoadVeriktYAML() error = %v", err)
	}
	if cfg.Language != "go" {
		t.Fatalf("Language = %q, want go", cfg.Language)
	}
	if cfg.Architecture != "hexagonal" {
		t.Fatalf("Architecture = %q, want hexagonal", cfg.Architecture)
	}
	if len(cfg.Components) != 5 {
		t.Fatalf("Components len = %d, want 5", len(cfg.Components))
	}
	if cfg.Components[0].Name != "domain" {
		t.Fatalf("Components[0].Name = %q, want domain", cfg.Components[0].Name)
	}
}

func TestValidateVeriktYAML(t *testing.T) {
	errs := ValidateVeriktYAML(&VeriktConfig{})
	if len(errs) == 0 {
		t.Fatal("expected validation errors")
	}
	valid := DefaultVeriktConfig("go", "hexagonal")
	if got := ValidateVeriktYAML(valid); len(got) != 0 {
		t.Fatalf("unexpected validation errors: %v", got)
	}
}

// A typo in the capabilities list used to be accepted silently by both check
// and guide, and rendered into the guide as a real capability.
func TestValidateCapabilities(t *testing.T) {
	known := []string{"http-api", "postgres", "redis"}

	tests := []struct {
		name         string
		capabilities []string
		wantErrs     int
		wantContains string
	}{
		{name: "all known", capabilities: []string{"http-api", "redis"}, wantErrs: 0},
		{name: "none declared", capabilities: nil, wantErrs: 0},
		{
			name:         "unknown name",
			capabilities: []string{"http-api", "totally-made-up"},
			wantErrs:     1,
			wantContains: `"totally-made-up"`,
		},
		{
			name:         "each unknown reported",
			capabilities: []string{"nope", "also-nope"},
			wantErrs:     2,
			wantContains: `"nope"`,
		},
		{
			name:         "blank entry",
			capabilities: []string{""},
			wantErrs:     1,
			wantContains: "capabilities[0]",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := &VeriktConfig{Language: "go", Architecture: "hexagonal", Capabilities: tt.capabilities}

			errs := ValidateCapabilities(cfg, known)

			if len(errs) != tt.wantErrs {
				t.Fatalf("ValidateCapabilities() returned %d errors, want %d: %v", len(errs), tt.wantErrs, errs)
			}
			if tt.wantContains != "" && !strings.Contains(errs[0].Error(), tt.wantContains) {
				t.Errorf("error %q does not mention %q", errs[0], tt.wantContains)
			}
		})
	}
}

// An empty known set means the provider exposed no templates; validating against
// it would reject every capability, so validation must be skipped instead.
func TestValidateCapabilitiesSkipsWhenKnownSetEmpty(t *testing.T) {
	cfg := &VeriktConfig{Language: "go", Capabilities: []string{"anything"}}

	if errs := ValidateCapabilities(cfg, nil); len(errs) != 0 {
		t.Fatalf("expected no errors with an empty known set, got %v", errs)
	}
}

func TestSaveLoadVeriktYAMLRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "verikt.yaml")
	in := DefaultVeriktConfig("go", "hexagonal")
	if err := SaveVeriktYAML(path, in); err != nil {
		t.Fatalf("SaveVeriktYAML() error = %v", err)
	}
	out, err := LoadVeriktYAML(path)
	if err != nil {
		t.Fatalf("LoadVeriktYAML() error = %v", err)
	}
	if out.Language != in.Language || out.Architecture != in.Architecture {
		t.Fatalf("round-trip mismatch: in=%+v out=%+v", in, out)
	}
}

func TestFindVeriktYAML(t *testing.T) {
	dir := t.TempDir()
	project := filepath.Join(dir, "project")
	nested := filepath.Join(project, "internal", "adapter")
	if err := mkdirAll(nested); err != nil {
		t.Fatalf("mkdirAll: %v", err)
	}
	cfg := DefaultVeriktConfig("go", "hexagonal")
	path := filepath.Join(project, "verikt.yaml")
	if err := SaveVeriktYAML(path, cfg); err != nil {
		t.Fatalf("SaveVeriktYAML: %v", err)
	}
	found, err := FindVeriktYAML(nested)
	if err != nil {
		t.Fatalf("FindVeriktYAML: %v", err)
	}
	if found != path {
		t.Fatalf("FindVeriktYAML = %q, want %q", found, path)
	}
}

// A nested project with its own module manifest is a different project. The
// ancestor search used to walk straight past it, so a directory with its own
// go.mod and no verikt.yaml was checked against the parent repository's config —
// every one of its packages then looked like it belonged to no component.
func TestFindVeriktYAML_StopsAtNestedModuleBoundary(t *testing.T) {
	dir := t.TempDir()
	nested := filepath.Join(dir, "testdata", "fixture")
	if err := mkdirAll(nested); err != nil {
		t.Fatalf("mkdirAll: %v", err)
	}
	if err := SaveVeriktYAML(filepath.Join(dir, "verikt.yaml"), DefaultVeriktConfig("go", "hexagonal")); err != nil {
		t.Fatalf("SaveVeriktYAML: %v", err)
	}
	if err := os.WriteFile(filepath.Join(nested, "go.mod"), []byte("module example.com/fixture\n"), 0o644); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}

	if found, err := FindVeriktYAML(nested); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("FindVeriktYAML = (%q, %v), want os.ErrNotExist", found, err)
	}
}

// The boundary check must not shadow a config in the same directory: a project
// root normally holds both go.mod and verikt.yaml.
func TestFindVeriktYAML_ConfigBesideModuleManifestIsFound(t *testing.T) {
	dir := t.TempDir()
	nested := filepath.Join(dir, "internal", "adapter")
	if err := mkdirAll(nested); err != nil {
		t.Fatalf("mkdirAll: %v", err)
	}
	path := filepath.Join(dir, "verikt.yaml")
	if err := SaveVeriktYAML(path, DefaultVeriktConfig("go", "hexagonal")); err != nil {
		t.Fatalf("SaveVeriktYAML: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/app\n"), 0o644); err != nil {
		t.Fatalf("write go.mod: %v", err)
	}

	found, err := FindVeriktYAML(nested)
	if err != nil {
		t.Fatalf("FindVeriktYAML: %v", err)
	}
	if found != path {
		t.Fatalf("FindVeriktYAML = %q, want %q", found, path)
	}
}

// The same boundary applies to TypeScript projects, which verikt also supports.
func TestFindVeriktYAML_StopsAtNestedPackageJSON(t *testing.T) {
	dir := t.TempDir()
	nested := filepath.Join(dir, "website")
	if err := mkdirAll(nested); err != nil {
		t.Fatalf("mkdirAll: %v", err)
	}
	if err := SaveVeriktYAML(filepath.Join(dir, "verikt.yaml"), DefaultVeriktConfig("go", "hexagonal")); err != nil {
		t.Fatalf("SaveVeriktYAML: %v", err)
	}
	if err := os.WriteFile(filepath.Join(nested, "package.json"), []byte("{}\n"), 0o644); err != nil {
		t.Fatalf("write package.json: %v", err)
	}

	if found, err := FindVeriktYAML(nested); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("FindVeriktYAML = (%q, %v), want os.ErrNotExist", found, err)
	}
}

func TestValidateComponentUniqueNames(t *testing.T) {
	cfg := DefaultVeriktConfig("go", "hexagonal")
	cfg.Components = append(cfg.Components, Component{Name: "domain", In: []string{"other/**"}, MayDependOn: []string{}})
	errs := ValidateVeriktYAML(cfg)
	if len(errs) == 0 {
		t.Fatal("expected duplicate name error")
	}
}

func TestValidateComponentNoSelfReference(t *testing.T) {
	cfg := DefaultVeriktConfig("go", "hexagonal")
	cfg.Components = []Component{
		{Name: "domain", In: []string{"domain/**"}, MayDependOn: []string{"domain"}},
	}
	errs := ValidateVeriktYAML(cfg)
	if len(errs) == 0 {
		t.Fatal("expected self-reference error")
	}
}

func TestValidateComponentUnknownDependency(t *testing.T) {
	cfg := DefaultVeriktConfig("go", "hexagonal")
	cfg.Components = []Component{
		{Name: "domain", In: []string{"domain/**"}, MayDependOn: []string{"nonexistent"}},
	}
	errs := ValidateVeriktYAML(cfg)
	if len(errs) == 0 {
		t.Fatal("expected unknown dependency error")
	}
}

func TestSeverityOverrides_ParsesValidYAML(t *testing.T) {
	yaml := `
language: go
architecture: hexagonal
severity_overrides:
  max_lines:
    - severity: ignore
      reason: "Generated code"
      paths: [generated/**]
    - severity: should
      reason: "Test helpers can be longer"
      paths: ["**/*_test.go"]
  orphan_package:
    - severity: ignore
      reason: "Scripts directory is intentionally outside components"
      paths: [scripts/**]
  arch/domain:
    - severity: should
      reason: "Legacy adapter, will be migrated"
      paths: [adapter/legacy/**]
`
	dir := t.TempDir()
	path := filepath.Join(dir, "verikt.yaml")
	if err := os.WriteFile(path, []byte(yaml), 0o644); err != nil {
		t.Fatalf("write file: %v", err)
	}
	cfg, err := LoadVeriktYAML(path)
	if err != nil {
		t.Fatalf("LoadVeriktYAML() error = %v", err)
	}
	if len(cfg.SeverityOverrides) != 3 {
		t.Fatalf("SeverityOverrides len = %d, want 3", len(cfg.SeverityOverrides))
	}
	maxLines := cfg.SeverityOverrides["max_lines"]
	if len(maxLines) != 2 {
		t.Fatalf("max_lines entries = %d, want 2", len(maxLines))
	}
	if maxLines[0].Severity != "ignore" {
		t.Fatalf("max_lines[0].Severity = %q, want ignore", maxLines[0].Severity)
	}
	if maxLines[0].Reason != "Generated code" {
		t.Fatalf("max_lines[0].Reason = %q, want 'Generated code'", maxLines[0].Reason)
	}
	if len(maxLines[0].Paths) != 1 || maxLines[0].Paths[0] != "generated/**" {
		t.Fatalf("max_lines[0].Paths = %v, want [generated/**]", maxLines[0].Paths)
	}
	archDomain := cfg.SeverityOverrides["arch/domain"]
	if len(archDomain) != 1 || archDomain[0].Severity != "should" {
		t.Fatalf("arch/domain entry unexpected: %+v", archDomain)
	}
}

func TestSeverityOverrides_RejectsEmptyReason(t *testing.T) {
	cfg := DefaultVeriktConfig("go", "hexagonal")
	cfg.SeverityOverrides = SeverityOverrides{
		"max_lines": []SeverityOverride{
			{Severity: "ignore", Reason: ""},
		},
	}
	errs := ValidateVeriktYAML(cfg)
	if len(errs) == 0 {
		t.Fatal("expected validation error for empty reason")
	}
	found := false
	for _, e := range errs {
		if strings.Contains(e.Error(), "reason is required") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected 'reason is required' error, got: %v", errs)
	}
}

func TestSeverityOverrides_RejectsInvalidSeverity(t *testing.T) {
	cfg := DefaultVeriktConfig("go", "hexagonal")
	cfg.SeverityOverrides = SeverityOverrides{
		"max_lines": []SeverityOverride{
			{Severity: "critical", Reason: "some reason"},
		},
	}
	errs := ValidateVeriktYAML(cfg)
	if len(errs) == 0 {
		t.Fatal("expected validation error for invalid severity")
	}
	found := false
	for _, e := range errs {
		if strings.Contains(e.Error(), "is invalid") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected 'is invalid' error, got: %v", errs)
	}
}

func TestSeverityOverrides_WarnsCatchAllNotLast(t *testing.T) {
	cfg := DefaultVeriktConfig("go", "hexagonal")
	cfg.SeverityOverrides = SeverityOverrides{
		"max_lines": []SeverityOverride{
			// catch-all (no paths) placed first — subsequent entry is unreachable
			{Severity: "ignore", Reason: "catch-all"},
			{Severity: "should", Reason: "test files", Paths: []string{"**/*_test.go"}},
		},
	}
	errs := ValidateVeriktYAML(cfg)
	if len(errs) == 0 {
		t.Fatal("expected validation error for catch-all not last")
	}
	found := false
	for _, e := range errs {
		if strings.Contains(e.Error(), "unreachable") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected 'unreachable' error, got: %v", errs)
	}
}

func mkdirAll(path string) error {
	return os.MkdirAll(path, 0o755)
}

func loadCheckYAML(t *testing.T, body string) *VeriktConfig {
	t.Helper()
	path := filepath.Join(t.TempDir(), "verikt.yaml")
	if err := os.WriteFile(path, []byte("language: go\narchitecture: flat\n"+body), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadVeriktYAML(path)
	if err != nil {
		t.Fatalf("LoadVeriktYAML() error = %v", err)
	}
	return cfg
}

func TestAllowedEntrypoints_AbsentKeyLeavesDetectorOff(t *testing.T) {
	cfg := loadCheckYAML(t, "check:\n  exclude: [\"vendor/**\"]\n")
	if got, on := cfg.Check.EntrypointAllowlist(); on || got != nil {
		t.Fatalf("EntrypointAllowlist() = %v, %v; want nil, false", got, on)
	}
}

func TestAllowedEntrypoints_NullValueLeavesDetectorOff(t *testing.T) {
	cfg := loadCheckYAML(t, "check:\n  allowed_entrypoints:\n")
	if _, on := cfg.Check.EntrypointAllowlist(); on {
		t.Fatal("null allowed_entrypoints must leave the detector off")
	}
}

func TestAllowedEntrypoints_EmptyListTurnsDetectorOnWithNothingApproved(t *testing.T) {
	cfg := loadCheckYAML(t, "check:\n  allowed_entrypoints: []\n")
	got, on := cfg.Check.EntrypointAllowlist()
	if !on || len(got) != 0 {
		t.Fatalf("EntrypointAllowlist() = %v, %v; want [], true", got, on)
	}
}

func TestAllowedEntrypoints_EntriesAreNormalised(t *testing.T) {
	cfg := loadCheckYAML(t, "check:\n  allowed_entrypoints: [cmd/server, ./cmd/cli/, \".\", \"./\", 'cmd\\tool']\n")
	got, on := cfg.Check.EntrypointAllowlist()
	want := []string{"cmd/server", "cmd/cli", ".", ".", "cmd/tool"}
	if !on || strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("EntrypointAllowlist() = %v, %v; want %v, true", got, on, want)
	}
}

func TestAllowedEntrypoints_EmptyListSurvivesSaveAndLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "verikt.yaml")
	in := DefaultVeriktConfig("go", "flat")
	empty := []string{}
	in.Check.AllowedEntrypoints = &empty
	if err := SaveVeriktYAML(path, in); err != nil {
		t.Fatalf("SaveVeriktYAML() error = %v", err)
	}
	out, err := LoadVeriktYAML(path)
	if err != nil {
		t.Fatalf("LoadVeriktYAML() error = %v", err)
	}
	if _, on := out.Check.EntrypointAllowlist(); !on {
		t.Fatal("an explicit empty allowlist was lost on save and load, which would switch the detector off")
	}
}

func TestValidateVeriktYAML_RejectsAllowedEntrypointsOutsideTheProject(t *testing.T) {
	cfg := DefaultVeriktConfig("go", "flat")
	entries := []string{"cmd/server", "", "/abs/cmd", "../outside"}
	cfg.Check.AllowedEntrypoints = &entries
	errs := ValidateVeriktYAML(cfg)
	if len(errs) != 3 {
		t.Fatalf("ValidateVeriktYAML() errors = %v, want 3 allowlist errors", errs)
	}
	for _, e := range errs {
		if !strings.Contains(e.Error(), "check.allowed_entrypoints[") {
			t.Errorf("unexpected error %v", e)
		}
	}
}

// Patterns are slash-separated on every platform. A backslash is a glob escape
// to both matchers, so ".\internal\**" matched nothing, silently.
func TestValidatePathPatterns_RejectsBackslashes(t *testing.T) {
	cfg := &VeriktConfig{
		Components: []Component{{Name: "domain", In: []string{"internal\\domain\\**"}}},
		Check:      CheckConfig{Exclude: []string{".\\gen\\**"}},
		SeverityOverrides: SeverityOverrides{
			"orphan_package": {{Severity: "ignore", Reason: "x", Paths: []string{"tools\\**"}}},
		},
	}

	errs := ValidatePathPatterns(cfg)

	if len(errs) != 3 {
		t.Fatalf("got %d errors, want one per backslashed pattern: %v", len(errs), errs)
	}
	for _, want := range []string{`components[0].in`, `check.exclude`, `severity_overrides["orphan_package"][0].paths`} {
		if !strings.Contains(errors.Join(errs...).Error(), want) {
			t.Errorf("no error names %s: %v", want, errs)
		}
	}
}

func TestValidatePathPatterns_AcceptsSlashPatterns(t *testing.T) {
	cfg := &VeriktConfig{
		Components: []Component{{Name: "domain", In: []string{"./internal/domain/**"}}},
		Check:      CheckConfig{Exclude: []string{"gen/**"}},
	}
	if errs := ValidatePathPatterns(cfg); len(errs) != 0 {
		t.Errorf("slash patterns rejected: %v", errs)
	}
}

// Saving refuses the pattern too, so add, decide and new cannot write one.
func TestSaveVeriktYAML_RejectsAnInvalidPattern(t *testing.T) {
	cfg := &VeriktConfig{Language: "go", Architecture: "flat", Check: CheckConfig{Exclude: []string{"/abs/**"}}}
	if err := SaveVeriktYAML(filepath.Join(t.TempDir(), "verikt.yaml"), cfg); err == nil {
		t.Fatal("saved a config with an absolute pattern")
	}
}

func TestValidatePathPatterns_NilConfig(t *testing.T) {
	if errs := ValidatePathPatterns(nil); len(errs) != 0 {
		t.Errorf("nil config: %v", errs)
	}
}

// required_dirs and forbidden_dirs name directories in the project: an empty
// entry resolved to the project root, which always exists, and ".." stat'd
// outside it.
func TestValidateStructureDirs(t *testing.T) {
	errs := ValidateStructureDirs(StructureConfig{
		RequiredDirs:  []string{"", "internal/utils", `internal\domain`},
		ForbiddenDirs: []string{"/abs", `..\outside`, " utils "},
	})
	joined := errors.Join(errs...).Error()
	for _, want := range []string{"rules.structure.required_dirs[0]", "rules.structure.forbidden_dirs[0]", "rules.structure.forbidden_dirs[1]"} {
		if !strings.Contains(joined, want) {
			t.Errorf("no error for %s: %v", want, errs)
		}
	}
	if len(errs) != 3 {
		t.Errorf("got %d errors, want 3: %v", len(errs), errs)
	}
}

func writeVeriktYAML(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "verikt.yaml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestGuideConfigHooks(t *testing.T) {
	for name, tc := range map[string]struct {
		yaml string
		want bool
	}{
		"installed when the key is absent":      {"language: go\narchitecture: flat\n", true},
		"installed when guide has no hooks key": {"language: go\narchitecture: flat\nguide:\n  mode: audit\n", true},
		"installed when hooks is true":          {"language: go\narchitecture: flat\nguide:\n  hooks: true\n", true},
		"not installed when hooks is false":     {"language: go\narchitecture: flat\nguide:\n  hooks: false\n", false},
	} {
		t.Run(name, func(t *testing.T) {
			cfg, err := LoadVeriktYAML(writeVeriktYAML(t, tc.yaml))
			if err != nil {
				t.Fatalf("LoadVeriktYAML() error = %v", err)
			}
			if got := cfg.Guide.InstallHooks(); got != tc.want {
				t.Fatalf("InstallHooks() = %v, want %v", got, tc.want)
			}
		})
	}
}

// verikt add, init and analyze rewrite verikt.yaml through SaveVeriktYAML, so a
// choice that does not survive the round trip is lost the first time one runs.
func TestGuideConfigHooksSurvivesSave(t *testing.T) {
	path := writeVeriktYAML(t, "language: go\narchitecture: flat\nguide:\n  hooks: false\n")
	cfg, err := LoadVeriktYAML(path)
	if err != nil {
		t.Fatalf("LoadVeriktYAML() error = %v", err)
	}

	if err := SaveVeriktYAML(path, cfg); err != nil {
		t.Fatalf("SaveVeriktYAML() error = %v", err)
	}

	reloaded, err := LoadVeriktYAML(path)
	if err != nil {
		t.Fatalf("LoadVeriktYAML() after save error = %v", err)
	}
	if reloaded.Guide.InstallHooks() {
		t.Fatal("guide.hooks: false was lost when verikt.yaml was saved")
	}
}

func TestGuideConfigHooksIsNotWrittenWhenUnset(t *testing.T) {
	path := writeVeriktYAML(t, "language: go\narchitecture: flat\n")
	cfg, err := LoadVeriktYAML(path)
	if err != nil {
		t.Fatalf("LoadVeriktYAML() error = %v", err)
	}

	if err := SaveVeriktYAML(path, cfg); err != nil {
		t.Fatalf("SaveVeriktYAML() error = %v", err)
	}

	data, _ := os.ReadFile(path)
	if strings.Contains(string(data), "hooks") {
		t.Fatalf("saving a config without guide.hooks added the key:\n%s", data)
	}
}
