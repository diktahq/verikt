package checker

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diktahq/verikt/internal/config"
)

func TestCheckStructure_RequiredDirs(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "domain"), 0o755)
	// "port/" is missing.

	rules := config.StructureConfig{
		RequiredDirs: []string{"domain/", "port/"},
	}

	violations := checkStructure(rules, dir)
	if len(violations) != 1 {
		t.Fatalf("expected 1 violation, got %d", len(violations))
	}
	if violations[0].Rule != "required_dir" {
		t.Errorf("expected rule required_dir, got %s", violations[0].Rule)
	}
}

func TestCheckStructure_ForbiddenDirs(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "utils"), 0o755)

	rules := config.StructureConfig{
		ForbiddenDirs: []string{"utils/"},
	}

	violations := checkStructure(rules, dir)
	if len(violations) != 1 {
		t.Fatalf("expected 1 violation, got %d", len(violations))
	}
	if violations[0].Rule != "forbidden_dir" {
		t.Errorf("expected rule forbidden_dir, got %s", violations[0].Rule)
	}
}

func TestCheckStructure_AllPresent(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "domain"), 0o755)
	os.MkdirAll(filepath.Join(dir, "port"), 0o755)

	rules := config.StructureConfig{
		RequiredDirs: []string{"domain/", "port/"},
	}

	violations := checkStructure(rules, dir)
	if len(violations) != 0 {
		t.Fatalf("expected 0 violations, got %d", len(violations))
	}
}

func TestCheckResult_Metrics(t *testing.T) {
	result := &CheckResult{
		DependencyViolations: []Violation{{Category: "dependency"}},
		StructureViolations:  []Violation{{Category: "structure"}},
		RulesChecked:         10,
		RulesPassing:         8,
		ComponentsTotal:      5,
		ComponentsCovered:    4,
	}

	if result.TotalViolations() != 2 {
		t.Errorf("TotalViolations = %d, want 2", result.TotalViolations())
	}
	if result.Passed() {
		t.Error("Passed() should be false")
	}
	if result.Compliance() != 0.8 {
		t.Errorf("Compliance = %f, want 0.8", result.Compliance())
	}
}

func TestCheckResult_AllPassing(t *testing.T) {
	result := &CheckResult{
		RulesChecked: 5,
		RulesPassing: 5,
	}

	if !result.Passed() {
		t.Error("Passed() should be true")
	}
	if result.Compliance() != 1.0 {
		t.Errorf("Compliance = %f, want 1.0", result.Compliance())
	}
}

func TestCheckResult_ZeroViolations(t *testing.T) {
	result := &CheckResult{}
	if !result.Passed() {
		t.Error("Passed() should be true when there are zero violations")
	}
	if result.TotalViolations() != 0 {
		t.Errorf("TotalViolations() = %d, want 0", result.TotalViolations())
	}
}

func TestCheckResult_MixedViolations(t *testing.T) {
	result := &CheckResult{
		DependencyViolations: []Violation{{Category: "dependency"}, {Category: "dependency"}},
		StructureViolations:  []Violation{{Category: "structure"}},
		FunctionViolations:   []Violation{{Category: "function"}, {Category: "function"}, {Category: "function"}},
		NamingViolations:     []Violation{{Category: "naming"}},
		AntiPatternViolations: []AntiPattern{
			{Category: "anti-pattern", Name: "test", Message: "test"},
		},
		RulesChecked: 20,
		RulesPassing: 12,
	}

	if result.TotalViolations() != 8 {
		t.Errorf("TotalViolations() = %d, want 8", result.TotalViolations())
	}
	if result.Passed() {
		t.Error("Passed() should be false with violations")
	}
}

func TestCheckResult_ComplianceZeroRulesChecked(t *testing.T) {
	result := &CheckResult{
		RulesChecked: 0,
		RulesPassing: 0,
	}
	if result.Compliance() != 1.0 {
		t.Errorf("Compliance() = %f, want 1.0 when no rules checked", result.Compliance())
	}
}

// Passed is severity-aware: it counted every violation, so a run whose only
// findings were warnings — function metrics, naked_goroutine, the warning-level
// structure detectors — did not pass.
func TestCheckResult_PassedIgnoresWarningsAndInfo(t *testing.T) {
	result := &CheckResult{
		FunctionViolations:    []Violation{{Rule: "function_params", Severity: "warning"}},
		StructureViolations:   []Violation{{Rule: RuleCmdAllowlist, Severity: "warning"}},
		AntiPatternViolations: []AntiPattern{{Name: "naked_goroutine", Severity: "warning"}, {Name: "x", Severity: "info"}},
	}
	if !result.Passed() {
		t.Error("Passed() must be true when every finding is a warning or info")
	}
	if !result.Fails(config.FailOnWarning) {
		t.Error("Fails(warning) must be true when there are warnings")
	}
}

func TestCheckResult_PassedFailsOnErrorOrUnsetSeverity(t *testing.T) {
	withError := &CheckResult{AntiPatternViolations: []AntiPattern{{Name: "sql_concatenation", Severity: "error"}}}
	if withError.Passed() {
		t.Error("Passed() must be false with an error-severity finding")
	}
	unset := &CheckResult{StructureViolations: []Violation{{Rule: "required_dir"}}}
	if unset.Passed() {
		t.Error("a finding with no severity counts as an error")
	}
}

func TestDetectOrphanPackages_FlagsUnmatchedPackage(t *testing.T) {
	cfg := &config.VeriktConfig{
		Architecture: "hexagonal",
		Components: []config.Component{
			{Name: "domain", In: []string{"domain/**"}},
			{Name: "port", In: []string{"port/**"}},
		},
	}
	// A package directory matching no component. detectOrphanPackages is the
	// surviving implementation: the go/packages variant went with the Go analysis
	// path (ADR-011).
	dir := t.TempDir()
	writeGoFile(t, dir, "go.mod", "module example.com/flatproject\n")
	writeGoFile(t, dir, "handlers/handler.go", "package handlers\n")
	violations := detectOrphanPackages(cfg, opened(t, cfg, dir))
	if len(violations) != 1 {
		t.Fatalf("expected 1 orphan violation, got %d", len(violations))
	}
	if violations[0].Rule != "orphan_package" {
		t.Errorf("expected rule orphan_package, got %s", violations[0].Rule)
	}
	if violations[0].Category != "architecture" {
		t.Errorf("expected category architecture, got %s", violations[0].Category)
	}
}

func TestDetectOrphanPackages_NoViolationWhenMatched(t *testing.T) {
	cfg := &config.VeriktConfig{
		Architecture: "hexagonal",
		Components: []config.Component{
			{Name: "domain", In: []string{"domain/**"}},
		},
	}
	dir := t.TempDir()
	writeGoFile(t, dir, "go.mod", "module example.com/testproject\n")
	writeGoFile(t, dir, "domain/order.go", "package domain\n")
	violations := detectOrphanPackages(cfg, opened(t, cfg, dir))
	if len(violations) != 0 {
		t.Errorf("expected 0 violations, got %d: %v", len(violations), violations)
	}
}

func TestDetectMissingComponents(t *testing.T) {
	dir := t.TempDir()
	// Create domain/ dir with a Go file.
	if err := os.MkdirAll(filepath.Join(dir, "domain"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "domain", "order.go"), []byte("package domain\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// port/ dir is missing.

	cfg := &config.VeriktConfig{
		Components: []config.Component{
			{Name: "domain", In: []string{"domain/**"}},
			{Name: "port", In: []string{"port/**"}},
		},
	}
	violations := detectMissingComponents(cfg, opened(t, cfg, dir))
	if len(violations) != 1 {
		t.Fatalf("expected 1 missing_component violation, got %d: %v", len(violations), violations)
	}
	if violations[0].Rule != "missing_component" {
		t.Errorf("expected rule missing_component, got %s", violations[0].Rule)
	}
}

func TestDetectMissingComponents_SkipsOptionalComponents(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "domain"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "domain", "order.go"), []byte("package domain\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// platform/ and port/ are both absent; only port is required.
	cfg := &config.VeriktConfig{
		Language: "go",
		Components: []config.Component{
			{Name: "domain", In: []string{"domain/**"}},
			{Name: "platform", In: []string{"platform/**"}, Optional: true},
			{Name: "port", In: []string{"port/**"}},
		},
	}
	violations := detectMissingComponents(cfg, opened(t, cfg, dir))
	if len(violations) != 1 {
		t.Fatalf("expected 1 missing_component violation (port), got %d: %v", len(violations), violations)
	}
	if want := `component "port"`; !strings.Contains(violations[0].Message, want) {
		t.Errorf("violation = %q, want it to name %s", violations[0].Message, want)
	}
}

// An optional component whose directory exists but holds no source is not
// reported either: it is allowed to be empty.
func TestDetectMissingComponents_SkipsOptionalComponentWithoutSource(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "platform"), 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := &config.VeriktConfig{
		Language:   "go",
		Components: []config.Component{{Name: "platform", In: []string{"platform/**"}, Optional: true}},
	}
	if violations := detectMissingComponents(cfg, opened(t, cfg, dir)); len(violations) != 0 {
		t.Fatalf("expected no violations for an empty optional component, got %v", violations)
	}
}

func TestIsExcluded(t *testing.T) {
	tests := []struct {
		pkgPath  string
		excludes []string
		want     bool
	}{
		{"generated/proto", []string{"generated/**"}, true},
		{"domain/order", []string{"generated/**"}, false},
		{"tools/gen", []string{"tools/**", "generated/**"}, true},
		// "agent" contains "gen": substring matching silenced unrelated findings.
		{"internal/agent/db.go", []string{"gen/**"}, false},
	}
	for _, tt := range tests {
		got := isExcluded(tt.pkgPath, tt.excludes)
		if got != tt.want {
			t.Errorf("isExcluded(%q, %v) = %v, want %v", tt.pkgPath, tt.excludes, got, tt.want)
		}
	}
}
func TestFunctionRuleCount(t *testing.T) {
	tests := []struct {
		name  string
		rules config.FunctionRules
		want  int
	}{
		{"all set", config.FunctionRules{MaxLines: 80, MaxParams: 4, MaxReturnValues: 2}, 3},
		{"none set", config.FunctionRules{}, 0},
		{"only lines", config.FunctionRules{MaxLines: 50}, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := functionRuleCount(tt.rules)
			if got != tt.want {
				t.Errorf("functionRuleCount() = %d, want %d", got, tt.want)
			}
		})
	}
}

// TestCheckTypeScript_StructureChecks verifies that TypeScript projects run
// language-agnostic structure checks without requiring go/packages.
func TestCheckTypeScript_StructureChecks(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "src", "domain"), 0o755)
	os.MkdirAll(filepath.Join(dir, "src", "application"), 0o755)
	// src/infrastructure is missing → missing_component violation

	cfg := &config.VeriktConfig{
		Language:     "typescript",
		Architecture: "hexagonal",
		Components: []config.Component{
			{Name: "domain", In: []string{"src/domain/**"}},
			{Name: "application", In: []string{"src/application/**"}},
			{Name: "infrastructure", In: []string{"src/infrastructure/**"}},
		},
		Rules: config.RulesConfig{
			Structure: config.StructureConfig{
				RequiredDirs: []string{"src/domain"},
			},
		},
	}

	// TypeScript requires the dependency client — a check with no engine has
	// verified nothing. The Go-only clients stay nil: TypeScript ignores them.
	result, err := CheckWithEngine(cfg, dir, nil, dependencyClientReturning(nil), nil)
	if err != nil {
		t.Fatalf("Check() error = %v", err)
	}

	// Structure check should find src/domain present.
	if len(result.StructureViolations) != 0 {
		t.Errorf("expected 0 structure violations, got %d", len(result.StructureViolations))
	}

	// Missing infrastructure component.
	foundMissing := false
	for _, v := range result.DependencyViolations {
		if v.Rule == "missing_component" {
			foundMissing = true
			break
		}
	}
	if !foundMissing {
		t.Error("expected missing_component violation for infrastructure")
	}
}

// TestCheckTypeScript_SkipsGoPackages verifies that Check on a TypeScript project
// returns without error even when there is no go.mod and no Go source files.
func TestCheckTypeScript_SkipsGoPackages(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "src", "domain"), 0o755)

	// Write a TypeScript file (no Go files, no go.mod).
	os.WriteFile(filepath.Join(dir, "src", "domain", "user.ts"), []byte("export class User {}\n"), 0o644)

	cfg := &config.VeriktConfig{
		Language:     "typescript",
		Architecture: "hexagonal",
		Components: []config.Component{
			{Name: "domain", In: []string{"src/domain/**"}},
		},
	}

	// TypeScript requires the dependency client — a check with no engine has
	// verified nothing. The Go-only clients stay nil: TypeScript ignores them.
	result, err := CheckWithEngine(cfg, dir, nil, dependencyClientReturning(nil), nil)
	if err != nil {
		t.Fatalf("Check() must not error for TypeScript project: %v", err)
	}
	if result == nil {
		t.Fatal("result must not be nil")
	}
}

// writeGoFile creates a file (and its parents) under dir.
func writeGoFile(t *testing.T, dir, rel, content string) {
	t.Helper()
	path := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// required_dirs and forbidden_dirs are directory paths, not patterns, and take
// "\" as a separator like allowed_entrypoints does. "utils\" looked for a
// directory literally named "utils\", so the forbidden one was never found.
func TestCheckStructure_BackslashSeparatedDirs(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "internal", "utils"), 0o755); err != nil {
		t.Fatal(err)
	}

	violations := checkStructure(config.StructureConfig{
		RequiredDirs:  []string{`internal\utils`, " internal/utils "},
		ForbiddenDirs: []string{`internal\utils\`},
	}, dir)

	if len(violations) != 1 || violations[0].Rule != "forbidden_dir" {
		t.Fatalf("want only the forbidden_dir violation, got %+v", violations)
	}
}
