package analyzer

import (
	"context"
	"errors"
	"fmt"
	"go/ast"
	"os"
	"path/filepath"
	"strings"

	"github.com/diktahq/verikt/internal/analyzer/detector"
	"github.com/diktahq/verikt/internal/analyzer/graph"
	"github.com/diktahq/verikt/internal/config"
	"github.com/diktahq/verikt/internal/provider"
	"golang.org/x/tools/go/packages"
)

type Analyzer struct {
	path         string
	pkgs         []*packages.Package
	goModContent string

	// IgnoreConfig skips the project's verikt.yaml. analyze --init sets it: the
	// file is about to be replaced, and refusing to replace one that does not
	// load would leave no way out of it.
	IgnoreConfig bool
}

func New(path string) *Analyzer {
	return &Analyzer{path: path}
}

func (a *Analyzer) LoadPackages(path string) error {
	if path != "" {
		a.path = path
	}
	if a.path == "" {
		a.path = "."
	}
	cfg := &packages.Config{
		Mode: packages.NeedName |
			packages.NeedFiles |
			packages.NeedImports |
			packages.NeedSyntax |
			packages.NeedModule |
			packages.NeedCompiledGoFiles,
		Dir: a.path,
	}
	goEnv, err := withSafeGoEnv()
	if err != nil {
		return fmt.Errorf("prepare go env: %w", err)
	}
	cfg.Env = goEnv

	pkgs, err := packages.Load(cfg, "./...")
	if err != nil {
		return fmt.Errorf("load packages: %w", err)
	}
	a.pkgs = pkgs

	goModPath := filepath.Join(a.path, "go.mod")
	if data, err := os.ReadFile(goModPath); err == nil {
		a.goModContent = string(data)
	}

	return nil
}

func (a *Analyzer) Analyze(_ context.Context) (*provider.AnalyzeResponse, error) {
	if len(a.pkgs) == 0 {
		if err := a.LoadPackages(a.path); err != nil {
			return nil, err
		}
	}

	lang, _, err := detector.DetectLanguage(a.path)
	if err != nil {
		lang = "unknown"
	}

	depGraph := graph.BuildGraph(a.pkgs)
	arch := detector.DetectArchitecture(depGraph, a.pkgs)
	framework := detector.DetectFramework(a.goModContent, a.pkgs)
	conventions := detector.DetectConventions(a.pkgs)

	result := &provider.AnalyzeResponse{
		Language:        lang,
		Architecture:    arch,
		Framework:       framework,
		Conventions:     conventions,
		DependencyGraph: depGraph,
		PackageCount:    len(depGraph.Nodes),
		FileCount:       countFiles(a.pkgs),
		FunctionCount:   countFunctions(a.pkgs),
		Metadata: map[string]string{
			"analyzer": "go/packages",
		},
	}

	violations, err := a.configViolations(depGraph)
	if err != nil {
		return nil, err
	}
	result.Violations = violations
	return result, nil
}

// configViolations checks the code against the components verikt.yaml declares.
// A project with no verikt.yaml has none to check. One that does not load stops
// the run: reporting without it would drop every component check silently, and
// under INV-007 a single misspelt key is enough to make it not load.
func (a *Analyzer) configViolations(depGraph provider.DependencyGraph) ([]provider.Violation, error) {
	if a.IgnoreConfig {
		return nil, nil
	}
	veriktPath, err := config.FindVeriktYAML(a.path)
	if err != nil {
		return nil, nil //nolint:nilerr // no verikt.yaml: nothing declared to check against
	}
	cfg, err := config.LoadVeriktYAML(veriktPath)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", veriktPath, err)
	}
	// A component pattern that can never match claims nothing, and every
	// package would be reported as an orphan.
	if errs := config.ValidatePathPatterns(cfg); len(errs) > 0 {
		return nil, fmt.Errorf("%s: %w", veriktPath, errors.Join(errs...))
	}
	violations := graph.LayerViolations(depGraph, cfg.Components)
	return append(violations, unclaimedPackageViolations(a.pkgs, a.path, cfg)...), nil
}

// unclaimedPackageViolations reports project packages that no declared component
// claims. Their dependency rules cannot be enforced, so leaving them unreported
// here made analyze look cleaner than the code was — checker reports the same
// condition as an orphan_package error.
func unclaimedPackageViolations(pkgs []*packages.Package, projectPath string, cfg *config.VeriktConfig) []provider.Violation {
	localPaths := graph.ProjectLocalPackages(pkgs, projectPath, cfg.Check.Exclude)
	unclaimed := graph.UnclaimedPackages(localPaths, cfg.Components)

	violations := make([]provider.Violation, 0, len(unclaimed))
	for _, pkgPath := range unclaimed {
		violations = append(violations, provider.Violation{
			Rule:     "orphan_package",
			Message:  fmt.Sprintf("package %q matches no declared component in verikt.yaml — its dependencies are not enforced", pkgPath),
			Source:   pkgPath,
			Severity: "error",
		})
	}
	return violations
}

func countFiles(pkgs []*packages.Package) int {
	files := map[string]bool{}
	for _, pkg := range pkgs {
		for _, file := range pkg.CompiledGoFiles {
			files[file] = true
		}
	}
	return len(files)
}

func countFunctions(pkgs []*packages.Package) int {
	total := 0
	for _, pkg := range pkgs {
		for _, file := range pkg.Syntax {
			for _, decl := range file.Decls {
				if fn, ok := decl.(*ast.FuncDecl); ok && fn != nil {
					total++
				}
			}
		}
	}
	return total
}

func (a *Analyzer) Packages() []*packages.Package {
	return a.pkgs
}

func (a *Analyzer) Path() string {
	if strings.TrimSpace(a.path) == "" {
		return "."
	}
	return a.path
}

func withSafeGoEnv() ([]string, error) {
	env := os.Environ()
	has := func(key string) bool {
		prefix := key + "="
		for _, entry := range env {
			if strings.HasPrefix(entry, prefix) {
				return true
			}
		}
		return false
	}

	if !has("GOCACHE") {
		cache := filepath.Join(os.TempDir(), "verikt-go-build-cache")
		if err := os.MkdirAll(cache, 0o755); err != nil {
			return nil, fmt.Errorf("creating build cache dir: %w", err)
		}
		env = append(env, "GOCACHE="+cache)
	}
	if !has("GOMODCACHE") {
		modcache := filepath.Join(os.TempDir(), "verikt-go-mod-cache")
		if err := os.MkdirAll(modcache, 0o755); err != nil {
			return nil, fmt.Errorf("creating mod cache dir: %w", err)
		}
		env = append(env, "GOMODCACHE="+modcache)
	}
	return env, nil
}
