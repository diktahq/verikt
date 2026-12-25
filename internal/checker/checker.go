package checker

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	pathpkg "path"
	"path/filepath"
	"strings"

	"github.com/diktahq/verikt/internal/analyzer/graph"
	"github.com/diktahq/verikt/internal/config"
	"github.com/diktahq/verikt/internal/pathglob"
	"github.com/diktahq/verikt/internal/treewalk"
)

// Violation represents a single rule violation.
type Violation struct {
	Category string `json:"category"`
	File     string `json:"file"`
	Line     int    `json:"line,omitempty"`
	Message  string `json:"message"`
	Rule     string `json:"rule"`
	Severity string `json:"severity"`
}

// CheckResult holds the outcome of all checks.
type CheckResult struct {
	DependencyViolations  []Violation   `json:"dependency_violations"`
	StructureViolations   []Violation   `json:"structure_violations"`
	FunctionViolations    []Violation   `json:"function_violations"`
	NamingViolations      []Violation   `json:"naming_violations"`
	AntiPatternViolations []AntiPattern `json:"anti_pattern_violations"`
	ComponentsCovered     int           `json:"components_covered"`
	ComponentsTotal       int           `json:"components_total"`
	RulesChecked          int           `json:"rules_checked"`
	RulesPassing          int           `json:"rules_passing"`

	// WaivedFindings are findings a severity_overrides entry set to "ignore".
	// They are held apart from the violation lists so counts, metrics and the
	// exit code see only what still blocks, and reported separately so a waiver
	// remains visible with the reason its author gave. A finding that vanishes
	// entirely is indistinguishable from one that was never detected.
	WaivedFindings []WaivedFinding `json:"waived_findings,omitempty"`
}

// WaivedFinding is a violation or detector finding that a severity_overrides
// entry set to "ignore", together with the reason that entry gave.
type WaivedFinding struct {
	Category string `json:"category"` // "dependency", "structure", "function", "naming", "anti_pattern"
	Rule     string `json:"rule"`     // violation.Rule or antipattern.Name
	File     string `json:"file"`
	Line     int    `json:"line,omitempty"`
	Message  string `json:"message"`
	Reason   string `json:"reason"`
}

// TotalViolations returns the count of all violations.
func (r *CheckResult) TotalViolations() int {
	return len(r.DependencyViolations) + len(r.StructureViolations) +
		len(r.FunctionViolations) + len(r.NamingViolations) +
		len(r.AntiPatternViolations)
}

// Severities returns the severity of every finding, in the order dependency,
// structure, function, naming, anti-pattern. TotalViolations stays the raw
// count; pass/fail is config.SeverityFails over these.
func (r *CheckResult) Severities() []string {
	out := make([]string, 0, r.TotalViolations())
	for _, group := range [][]Violation{
		r.DependencyViolations, r.StructureViolations, r.FunctionViolations, r.NamingViolations,
	} {
		for _, v := range group {
			out = append(out, v.Severity)
		}
	}
	for _, ap := range r.AntiPatternViolations {
		out = append(out, ap.Severity)
	}
	return out
}

// Fails reports whether any finding fails the check at threshold failOn
// (config.FailOnError or config.FailOnWarning).
func (r *CheckResult) Fails(failOn string) bool {
	for _, sev := range r.Severities() {
		if config.SeverityFails(sev, failOn) {
			return true
		}
	}
	return false
}

// Passed reports whether the result passes at the default threshold: no
// error-severity (or unset-severity) finding. Warnings and info pass.
//
// It used to be TotalViolations() == 0, so a result holding only warnings did
// not pass — while `verikt check` itself, gating on severity, exited 0 for it.
func (r *CheckResult) Passed() bool {
	return !r.Fails(config.FailOnError)
}

// RecalculateMetrics re-derives RulesPassing from the current slice lengths.
// Must be called after any filtering operation that removes violations.
func (r *CheckResult) RecalculateMetrics() {
	r.RulesPassing = r.RulesChecked - r.TotalViolations()
	if r.RulesPassing < 0 {
		r.RulesPassing = 0
	}
}

// Compliance returns the ratio of passing rules (0.0 to 1.0).
func (r *CheckResult) Compliance() float64 {
	if r.RulesChecked == 0 {
		return 1.0
	}
	return float64(r.RulesPassing) / float64(r.RulesChecked)
}

// AntiPatternClient is the interface used to run anti-pattern checks via the
// Rust engine. Satisfied by *engineclient.Client; nil falls back to Go AST.
type AntiPatternClient interface {
	CheckAntiPatterns(projectPath string, detectors []string) (Analysis[AntiPattern], error)
}

// DependencyClient is the interface used to run component dependency checks via
// the Rust engine. Nil falls back to the Go packages-based implementation.
type DependencyClient interface {
	CheckDependencies(projectPath string, components []config.Component) (Analysis[Violation], error)
}

// MetricClient is the interface used to run function metric checks (max lines,
// params, return values) via the Rust engine. Nil falls back to Go AST.
type MetricClient interface {
	CheckFunctionMetrics(projectPath string, rules config.FunctionRules) (Analysis[Violation], error)
}

// ErrEngineRequired is returned when analysis is requested without an engine.
//
// ADR-006 made the Rust engine the sole implementation of code analysis, and ADR-011
// keeps it that way. There is deliberately no Go fallback: two implementations of the
// same detector disagreed silently, and which one ran depended on whether the embedded
// binary resolved — invisible to the user.
var ErrEngineRequired = errors.New("analysis engine unavailable: verikt check requires the embedded Rust engine")

// CheckWithEngine validates a project against its verikt.yaml config.
//
// All three engine clients are required. Structure, component coverage and
// architecture-shape checks are filesystem-based and need no engine; dependency,
// function-metric and anti-pattern analysis are the engine's.
func CheckWithEngine(cfg *config.VeriktConfig, projectPath string, apClient AntiPatternClient, depClient DependencyClient, metricClient MetricClient) (*CheckResult, error) {
	result := &CheckResult{
		ComponentsTotal: len(cfg.Components),
	}

	// Required clients are checked before the language branch. TypeScript used to
	// return above this point, so a TypeScript project with every client nil got a
	// clean result — and TypeScript dependency analysis is engine-only, so nothing
	// checked its imports at all. That is the failure ErrEngineRequired exists to
	// prevent, reached by taking the other branch.
	//
	// The requirement differs by language: TypeScript uses only the dependency
	// client, and demanding the Go-only ones would fail a check that could run
	// correctly.
	if cfg.Language == "typescript" {
		if depClient == nil {
			return nil, ErrEngineRequired
		}
		return checkTypeScript(cfg, projectPath, result, apClient, depClient, metricClient)
	}

	if apClient == nil || depClient == nil || metricClient == nil {
		return nil, ErrEngineRequired
	}

	return checkWithEngineOnly(cfg, projectPath, result, apClient, depClient, metricClient)
}

// checkTypeScript runs checks for TypeScript projects.
// It skips Go-specific checks (go/packages, anti-patterns, function metrics) and
// uses the Rust engine for import graph dependency checks when a client is available.
func checkTypeScript(cfg *config.VeriktConfig, projectPath string, result *CheckResult, _ AntiPatternClient, depClient DependencyClient, _ MetricClient) (*CheckResult, error) {
	// Structure and coverage checks are language-agnostic.
	result.StructureViolations, result.WaivedFindings = detectStructure(cfg, projectPath)
	result.ComponentsCovered = countCoveredComponents(cfg, projectPath)
	result.DependencyViolations = detectMissingComponents(cfg, projectPath)
	result.DependencyViolations = append(result.DependencyViolations,
		detectUnreadablePaths(projectPath, cfg.Check.Exclude)...)

	// Dependency checks via the Rust engine's TypeScript import graph.
	//
	// An engine that could not run has not found zero violations, so its error is
	// returned rather than dropped. Discarding it made a crashed, missing or
	// timed-out engine indistinguishable from a clean project — on the one
	// language where the engine is optional, and therefore the one place
	// ErrEngineRequired does not already cover.
	var depErr error
	deps, err := depClient.CheckDependencies(projectPath, cfg.Components)
	if err != nil {
		depErr = fmt.Errorf("dependency check: %w", err)
	} else {
		result.DependencyViolations = append(result.DependencyViolations, deps.Findings...)
		result.DependencyViolations = append(result.DependencyViolations,
			detectNotAnalysed(cfg, projectPath, []coverage{covered("dependency rules", deps)})...)
	}

	applyExcludes(result, cfg.Check.Exclude)
	computeMetrics(cfg, result)
	return result, depErr
}

// checkWithEngineOnly runs all checks via the Rust engine, skipping go/packages.
func checkWithEngineOnly(cfg *config.VeriktConfig, projectPath string, result *CheckResult, apClient AntiPatternClient, depClient DependencyClient, metricClient MetricClient) (*CheckResult, error) {
	var errs []error
	var looked []coverage

	if deps, err := depClient.CheckDependencies(projectPath, cfg.Components); err == nil {
		result.DependencyViolations = deps.Findings
		looked = append(looked, covered("dependency rules", deps))
	} else {
		errs = append(errs, fmt.Errorf("dependency check: %w", err))
	}

	// Component coverage via filesystem (no go/packages needed).
	result.ComponentsCovered = countCoveredComponents(cfg, projectPath)

	result.DependencyViolations = append(result.DependencyViolations,
		detectArchitectureShape(cfg, projectPath)...)
	result.StructureViolations, result.WaivedFindings = detectStructure(cfg, projectPath)

	if metrics, err := metricClient.CheckFunctionMetrics(projectPath, cfg.Rules.Functions); err == nil {
		result.FunctionViolations = metrics.Findings
		looked = append(looked, covered("function limits", metrics))
	} else {
		errs = append(errs, fmt.Errorf("function metric check: %w", err))
	}

	if antiPatterns, err := apClient.CheckAntiPatterns(projectPath, nil); err == nil {
		result.AntiPatternViolations = antiPatterns.Findings
		looked = append(looked, covered("anti-patterns", antiPatterns))
	} else {
		errs = append(errs, fmt.Errorf("anti-pattern check: %w", err))
	}
	result.DependencyViolations = append(result.DependencyViolations,
		detectNotAnalysed(cfg, projectPath, looked)...)

	// Excludes and metrics are applied even when a check failed, so partial
	// results a caller chooses to render still honour the configuration.
	applyExcludes(result, cfg.Check.Exclude)

	// Added after applyExcludes on purpose: projects exclude cmd/** from
	// orphan detection (verikt's own defaults once did), and filtering by
	// check.exclude would switch this detector off in exactly those projects.
	// severity_overrides waives a specific entrypoint.
	result.StructureViolations = append(result.StructureViolations,
		detectUnapprovedEntrypoints(cfg, projectPath)...)
	computeMetrics(cfg, result)

	if len(errs) > 0 {
		// Return partial results with the first error.
		return result, errs[0]
	}
	return result, nil
}

// detectArchitectureShape runs the filesystem-based architecture checks —
// missing components, orphan packages, unreadable paths. None needs the engine.
func detectArchitectureShape(cfg *config.VeriktConfig, projectPath string) []Violation {
	violations := detectMissingComponents(cfg, projectPath)
	violations = append(violations, detectOrphanPackagesFS(cfg, projectPath)...)
	return append(violations, detectUnreadablePaths(projectPath, cfg.Check.Exclude)...)
}

// detectStructure runs the language-agnostic repository-structure checks: the
// declared required and forbidden directories, live agent configuration under
// fixture paths, and the line-based guards over CI, script, build and
// container files (silent_ci_swallow, mutable_install_url). cmd_allowlist is
// also a structure finding, but is added separately because check.exclude
// must not apply to it. The second result holds the line-based findings an
// inline verikt:allow marker waived.
func detectStructure(cfg *config.VeriktConfig, projectPath string) ([]Violation, []WaivedFinding) {
	violations := checkStructure(cfg.Rules.Structure, projectPath)
	violations = append(violations, detectLiveAgentFixtures(projectPath, cfg.Check.Exclude)...)
	guards, waived := detectScriptGuards(projectPath, cfg.Check)
	return append(violations, guards...), waived
}

// detectMissingComponents finds components declared in verikt.yaml that have
// no Go files in their declared paths. The architecture shape is not implemented.
// detectMissingComponents finds components declared in verikt.yaml that no
// source directory matches. The architecture shape is not implemented.
func detectMissingComponents(cfg *config.VeriktConfig, projectPath string) []Violation {
	var violations []Violation
	for i, state := range componentCoverage(cfg, projectPath) {
		comp := cfg.Components[i]
		// An optional component may be absent (platform code exists only when
		// a capability writes it). Its dependency rules still apply once it
		// has code.
		if state == componentCovered || comp.Optional {
			continue
		}

		// A declared component whose directory does not exist is config drift:
		// the shape is not implemented, and error severity is earned.
		//
		// A directory that exists but holds no source in this language is a
		// different claim, and reporting it at error severity failed the build
		// on a repository whose "web" component is a Vite frontend — accurate
		// documentation of real structure, with no remedy available but to
		// delete it and make the config less true. Warning says what verikt
		// found without demanding the user degrade their own config (INV-005).
		message := fmt.Sprintf("component %q declared in verikt.yaml but no directory matches %v", comp.Name, comp.In)
		severity := "error"
		if state == componentNoSource {
			message = fmt.Sprintf("component %q matches a directory but holds no %s source — verikt cannot enforce rules for it", comp.Name, cfg.Language)
			severity = "warning"
		}

		violations = append(violations, Violation{
			Category: "architecture",
			Message:  message,
			Rule:     "missing_component",
			Severity: severity,
		})
	}
	return violations
}

// detectOrphanPackagesFS is the filesystem-based version of orphan package
// detection — used when go/packages is not available (engine-only path).
// It reads go.mod for the module path, walks directories containing .go files,
// derives import paths, and checks them against declared components.
// sourceDirs returns every project-relative directory holding at least one
// non-test source file, honouring the walk rules the analysis depends on:
// symlinks (INV-002), hidden directories, vendor, testdata, nested modules and
// check.exclude are all skipped.
//
// Component coverage and orphan detection both need this set, and deriving it
// separately is what let them disagree. Coverage used to os.Stat the pattern
// with "/**" trimmed off, which is a directory-existence test rather than a
// glob match: `in: ["**"]` became a stat for a directory literally named "**",
// so a catch-all component was reported as missing_component at error severity
// in the very same run where orphan detection saw it claim every package. Any
// pattern that is not exactly "dir/**" or a bare directory failed the same way
// — "internal/*/store", "**/adapter/**", "cmd/**/main". Found by corpus audit
// on four repositories, where it failed the build with a finding whose only
// remedy was to write a less expressive config.
func sourceDirs(cfg *config.VeriktConfig, projectPath string) []string {
	return scanProject(cfg, projectPath).source
}

// projectScan is what one walk of the project found. Paths are relative to it.
type projectScan struct {
	source []string // directories that hold source in the project's language
	all    []string // every directory: one with no source is not a missing one
	files  []string // the source files the engine has to analyse
}

// scanProject walks the project once.
//
// An unreadable path is skipped here and reported by detectUnreadablePaths. What
// matters is that it is not fatal: returning the error aborted the walk, and one
// unreadable directory anywhere under the root turned detection off entirely and
// reported a clean tree.
func scanProject(cfg *config.VeriktConfig, projectPath string) projectScan {
	var scan projectScan
	_ = treewalk.Walk(projectPath, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return filepath.SkipDir
		}
		if !d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(projectPath, path)
		if err != nil {
			return nil //nolint:nilerr // path is under projectPath; Rel cannot fail
		}
		rel = filepath.ToSlash(rel)
		if rel != "." && (holdsNoSource(cfg.Language, path) || isExcluded(rel, cfg.Check.Exclude)) {
			return filepath.SkipDir
		}
		entries, _, err := treewalk.ReadDir(path, ".")
		if err != nil {
			return filepath.SkipDir
		}
		scan.add(cfg, rel, entries)
		return nil
	})
	return scan
}

// add records one directory and the source it holds.
func (s *projectScan) add(cfg *config.VeriktConfig, dir string, entries []fs.DirEntry) {
	s.all = append(s.all, dir)
	hasSource := false
	for _, e := range entries {
		if e.IsDir() || isTestSourceFile(e.Name()) {
			continue
		}
		hasSource = hasSource || hasAnySuffix(e.Name(), sourceExtensions(cfg.Language))
		file := pathpkg.Join(dir, e.Name())
		if hasAnySuffix(e.Name(), analysedExtensions(cfg.Language)) && !isExcluded(file, cfg.Check.Exclude) {
			s.files = append(s.files, file)
		}
	}
	if hasSource {
		s.source = append(s.source, dir)
	}
}

// holdsNoSource reports whether a directory below the project holds nothing to
// check: hidden and vendored code, fixtures, another module.
//
// A directory with its own go.mod is a different module, and its packages belong
// to that module's import path, not this one. Config lookup already stops at this
// boundary; the analysis walked straight through it and reported a nested module
// as an orphan under a path that does not exist.
func holdsNoSource(language, dir string) bool {
	name := filepath.Base(dir)
	if strings.HasPrefix(name, ".") || name == "vendor" || name == "testdata" || isModuleRoot(dir) {
		return true
	}
	if !isTypeScript(language) {
		return false
	}
	return name == "node_modules" || name == "__tests__" || name == "__mocks__" ||
		treewalk.IsBuildOutput(filepath.Dir(dir), name)
}

func isTypeScript(language string) bool {
	return strings.EqualFold(language, "typescript")
}

// analysedExtensions returns the extensions of the files the engine analyses. In
// a TypeScript project it reads no .js, .jsx, .mts or .cts file.
func analysedExtensions(language string) []string {
	if isTypeScript(language) {
		return []string{".ts", ".tsx"}
	}
	return []string{".go"}
}

// sourceExtensions returns the file extensions that count as source for a
// language. Test files are excluded separately (INV-004).
func sourceExtensions(language string) []string {
	switch strings.ToLower(language) {
	case "typescript", "javascript":
		return []string{".ts", ".tsx", ".js", ".jsx"}
	default:
		return []string{".go"}
	}
}

// isTestSourceFile reports whether a file name is a test file in any of the
// languages verikt analyses. Detectors never see test files (INV-004).
func isTestSourceFile(name string) bool {
	return strings.HasSuffix(name, "_test.go") ||
		strings.Contains(name, ".test.") ||
		strings.Contains(name, ".spec.")
}

func hasAnySuffix(name string, suffixes []string) bool {
	for _, s := range suffixes {
		if strings.HasSuffix(name, s) {
			return true
		}
	}
	return false
}

// componentCoverage reports, for each declared component in order, whether any
// source directory in the project matches it.
//
// It matches with graph.MatchesComponent — the same matcher orphan detection
// uses — so a component that claims a package can never simultaneously be
// reported as claiming nothing.
func componentCoverage(cfg *config.VeriktConfig, projectPath string) []componentState {
	scan := scanProject(cfg, projectPath)

	states := make([]componentState, len(cfg.Components))
	for i, comp := range cfg.Components {
		states[i] = componentAbsent
		for _, dir := range scan.all {
			if graph.MatchesComponent(dir, comp) {
				states[i] = componentNoSource
				break
			}
		}
		for _, dir := range scan.source {
			if graph.MatchesComponent(dir, comp) {
				states[i] = componentCovered
				break
			}
		}
	}
	return states
}

// componentState is how much of a declared component the checker can find.
type componentState int

const (
	// componentAbsent: no directory matches the component at all. The
	// declaration names something that is not there.
	componentAbsent componentState = iota
	// componentNoSource: the directory is there, but holds no source in the
	// project's language. A Go project with a TypeScript frontend under web/
	// looks exactly like this, and the declaration is accurate — it is verikt
	// that cannot enforce anything for it.
	componentNoSource
	// componentCovered: source found.
	componentCovered
)

// detectOrphanPackagesFS reports packages no declared component claims, using
// the filesystem rather than go/packages (the engine-only path).
func detectOrphanPackagesFS(cfg *config.VeriktConfig, projectPath string) []Violation {
	if len(cfg.Components) == 0 {
		return nil
	}

	modulePath := readModulePath(projectPath)
	if modulePath == "" {
		return nil
	}

	var violations []Violation
	for _, dir := range sourceDirs(cfg, projectPath) {
		importPath := modulePath
		if dir != "." {
			importPath = modulePath + "/" + dir
		}

		matched := false
		for _, comp := range cfg.Components {
			if graph.MatchesComponent(importPath, comp) {
				matched = true
				break
			}
		}
		if matched {
			continue
		}

		// File is the project-relative directory, not the import path. Every
		// path-scoped feature — check.exclude, severity_overrides paths, the
		// --diff and --staged filters — matches File against project-relative
		// globs, so an import path here could never be matched by any of them:
		// a waiver for "internal/stray/**" silently did nothing. The import
		// path is still named in the message.
		violations = append(violations, Violation{
			Category: "architecture",
			File:     dir,
			Message:  fmt.Sprintf("package %q matches no declared component — does not conform to %s architecture", importPath, cfg.Architecture),
			Rule:     "orphan_package",
			Severity: "error",
		})
	}
	return violations
}

// detectUnreadablePaths walks the project and reports every path it cannot read.
//
// A path the tool could not read has not been checked, so reporting nothing for
// it is indistinguishable from checking it and finding nothing — the failure this
// whole package is built to avoid. The engine's walkers discard read errors
// silently, so this is the only thing looking.
//
// It runs for every language and needs no module path: the detection used to live
// inside orphan-package detection, which is Go-only and returns early without a
// go.mod, so a TypeScript project or a Go project before `go mod init` got a clean
// report for a tree that was never read.
//
// excludes are honoured, so a deliberately excluded path that happens to be
// unreadable is not reported.
func detectUnreadablePaths(projectPath string, excludes []string) []Violation {
	var violations []Violation
	reported := map[string]bool{}

	report := func(path string, cause error) {
		if reported[path] {
			return
		}
		reported[path] = true
		violations = append(violations, unreadablePathViolation(projectPath, path, cause))
	}

	err := treewalk.Walk(projectPath, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			// WalkDir reports an unreadable directory twice: once as an entry in
			// its parent's listing, once when descending into it fails.
			report(path, err)
			return nil
		}
		if !d.IsDir() {
			if openErr := checkReadable(path); openErr != nil {
				report(path, openErr)
			}
			return nil
		}
		if skipUnreadableScan(projectPath, path, d.Name(), excludes) {
			return filepath.SkipDir
		}
		return nil
	})
	if err != nil {
		report(projectPath, err)
	}

	return violations
}

// checkReadable opens a source file to confirm the analysis could read it.
//
// A file that exists and is listed but cannot be read is the case a directory
// walk cannot see: WalkDir succeeds on it, because Lstat succeeds, and only the
// read fails — inside the engine, which discards the error, so the file is
// silently not analysed.
//
// Only files the analysis reads are opened. An unreadable image is not a gap in
// the analysis, and opening every file in the tree to discover that would be
// wasteful.
func checkReadable(path string) error {
	if !isAnalysedSource(path) {
		return nil
	}
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	return file.Close()
}

// skipUnreadableScan reports whether a directory is outside the scan.
func skipUnreadableScan(projectPath, path, name string, excludes []string) bool {
	if path == projectPath {
		return false
	}
	if strings.HasPrefix(name, ".") || name == "vendor" || name == "node_modules" {
		return true
	}
	rel, err := filepath.Rel(projectPath, path)
	if err != nil {
		return false
	}
	relSlash := filepath.ToSlash(rel)
	return relSlash != "." && isExcluded(relSlash, excludes)
}

// isAnalysedSource reports whether a path is a file the analysis reads.
//
// Kept in step with the engine's collectors: Go sources (excluding tests, which
// detectors never see — INV-004) and TypeScript sources.
func isAnalysedSource(path string) bool {
	name := filepath.Base(path)
	switch {
	case strings.HasSuffix(name, "_test.go"):
		return false
	case strings.HasSuffix(name, ".go"):
		return true
	case strings.HasSuffix(name, ".ts"), strings.HasSuffix(name, ".tsx"):
		return !strings.HasSuffix(name, ".d.ts")
	default:
		return false
	}
}

// unreadablePathViolation reports a path the checker could not read.
//
// Its own severity is error: analysis did not happen there, and reporting
// nothing would be indistinguishable from analysis that found nothing. Where a
// path is legitimately unreadable, severity_overrides can waive it with a reason.
func unreadablePathViolation(projectPath, path string, cause error) Violation {
	rel, relErr := filepath.Rel(projectPath, path)
	if relErr != nil {
		rel = path
	}
	return Violation{
		Category: "architecture",
		File:     filepath.ToSlash(rel),
		Message:  fmt.Sprintf("%s could not be read, so it was not analysed: %v", filepath.ToSlash(rel), cause),
		Rule:     "unreadable_path",
		Severity: "error",
	}
}

// isModuleRoot reports whether dir declares its own Go module.
func isModuleRoot(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, "go.mod"))
	return err == nil && !info.IsDir()
}

// readModulePath reads the module path from go.mod in projectPath.
func readModulePath(projectPath string) string {
	data, err := os.ReadFile(filepath.Join(projectPath, "go.mod"))
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "module ") {
			return strings.TrimSpace(strings.TrimPrefix(line, "module "))
		}
	}
	return ""
}

// isExcluded returns true if the given project-relative path matches any of the
// exclude globs.
//
// The path must be project-relative: matching was previously done by substring
// containment against full import paths, so "gen/**" excluded anything whose path
// merely contained "gen" — internal/agent among them. applyExcludes then extended
// that to every finding category, so an unrelated exclude could silence a SQL
// injection finding and still print "All checks pass".
func isExcluded(relPath string, excludes []string) bool {
	return pathglob.MatchAny(relPath, excludes)
}

// countCoveredComponentsFS checks component coverage using the filesystem —
// no go/packages required. A component is covered if any directory matching
// one of its In patterns exists under projectPath.
// countCoveredComponents counts declared components that at least one source
// directory matches.
func countCoveredComponents(cfg *config.VeriktConfig, projectPath string) int {
	count := 0
	for _, state := range componentCoverage(cfg, projectPath) {
		if state == componentCovered {
			count++
		}
	}
	return count
}

func computeMetrics(cfg *config.VeriktConfig, result *CheckResult) {
	result.RulesChecked = len(cfg.Components) + structureRuleCount(cfg.Rules.Structure) + functionRuleCount(cfg.Rules.Functions)
	result.RulesPassing = result.RulesChecked - result.TotalViolations()
	if result.RulesPassing < 0 {
		result.RulesPassing = 0
	}
}

func checkStructure(rules config.StructureConfig, projectPath string) []Violation {
	var violations []Violation
	for _, dir := range rules.RequiredDirs {
		dirPath := structureDirPath(projectPath, dir)
		if _, err := os.Stat(dirPath); errors.Is(err, fs.ErrNotExist) {
			violations = append(violations, Violation{
				Category: "structure",
				Message:  fmt.Sprintf("missing required directory: %s", dir),
				Rule:     "required_dir",
				Severity: "error",
			})
		}
	}
	for _, dir := range rules.ForbiddenDirs {
		dirPath := structureDirPath(projectPath, dir)
		if _, err := os.Stat(dirPath); err == nil {
			violations = append(violations, Violation{
				Category: "structure",
				Message:  fmt.Sprintf("forbidden directory exists: %s", dir),
				Rule:     "forbidden_dir",
				Severity: "error",
			})
		}
	}
	return violations
}

// structureDirPath resolves a rules.structure.required_dirs or forbidden_dirs
// entry. These are directory paths, not patterns: like allowed_entrypoints,
// they take "\" as a separator and are trimmed, so "utils\" no longer looks
// for a directory with a backslash in its name.
func structureDirPath(projectPath, dir string) string {
	return filepath.Join(projectPath, filepath.FromSlash(config.NormalizeEntrypoint(dir)))
}

func structureRuleCount(rules config.StructureConfig) int {
	return len(rules.RequiredDirs) + len(rules.ForbiddenDirs)
}

func functionRuleCount(rules config.FunctionRules) int {
	count := 0
	if rules.MaxLines > 0 {
		count++
	}
	if rules.MaxParams > 0 {
		count++
	}
	if rules.MaxReturnValues > 0 {
		count++
	}
	return count
}
