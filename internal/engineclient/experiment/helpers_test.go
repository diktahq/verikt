package experiment

import (
	"context"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/diktahq/verikt/internal/checker"
	"github.com/diktahq/verikt/internal/config"
	"github.com/diktahq/verikt/internal/engineclient"
	pb "github.com/diktahq/verikt/internal/engineclient/pb"
	"github.com/diktahq/verikt/internal/project"
)

// newEngineClient returns a client backed by the embedded engine binary,
// or skips the test if the binary is unavailable.
func newEngineClient(t *testing.T) *engineclient.Client {
	t.Helper()
	path, err := engineclient.EnginePath()
	if err != nil {
		t.Skipf("engine binary not available: %v", err)
	}
	return engineclient.New(path)
}

// checkerTestdataDir returns the path to internal/checker/testdata.
func checkerTestdataDir(t *testing.T) string {
	t.Helper()
	_, filename, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot determine test file path")
	}
	// helpers_test.go is at internal/engineclient/experiment/
	// testdata is at internal/checker/testdata/
	return filepath.Join(filepath.Dir(filename), "..", "..", "checker", "testdata")
}

// engineHexagonalPath returns the self-contained hexagonal fixture under this
// package's own testdata.
//
// It is passed as the project root rather than the repository root: the engine
// skips testdata directories, mirroring the Go toolchain, so a fixture nested
// under testdata is only visible when it is itself the project being analysed.
// The fixture carries its own go.mod so the engine can resolve its import paths.
func engineHexagonalPath(t *testing.T) string {
	t.Helper()
	_, filename, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot determine test file path")
	}
	return filepath.Join(filepath.Dir(filename), "testdata", "hexagonal")
}

// checkFunctionMetrics calls the engine for function metric violations.
func checkFunctionMetrics(t *testing.T, client *engineclient.Client, projectPath string, rules config.FunctionRules) []checker.Violation {
	t.Helper()
	if rules.MaxLines == 0 && rules.MaxParams == 0 && rules.MaxReturnValues == 0 {
		return nil
	}
	rule := &pb.Rule{
		Id:       "function-metrics",
		Severity: pb.Severity_WARNING,
		Message:  "function metric violation",
		Engine:   pb.EngineType_METRIC,
		Spec: &pb.Rule_FunctionMetric{
			FunctionMetric: &pb.FunctionMetricSpec{
				MaxLines:   int32(rules.MaxLines),
				MaxParams:  int32(rules.MaxParams),
				MaxReturns: int32(rules.MaxReturnValues),
			},
		},
	}
	result, err := client.Check(context.Background(), opened(t, projectPath, "go"), []*pb.Rule{rule})
	if err != nil {
		t.Fatalf("engine CheckFunctionMetrics: %v", err)
	}
	out := make([]checker.Violation, 0, len(result.Findings))
	for _, f := range result.Findings {
		out = append(out, checker.Violation{
			Category: "function",
			File:     f.File,
			Line:     int(f.Line),
			Message:  f.Message,
			Rule:     f.Match,
			Severity: "warning",
		})
	}
	return out
}

// checkDependencies calls the engine import graph for component dependency violations.
func checkDependencies(t *testing.T, client *engineclient.Client, projectPath string, components []config.Component) []checker.Violation {
	t.Helper()
	rules := componentsToImportRules(components)
	if len(rules) == 0 {
		return nil
	}
	result, err := client.Check(context.Background(), opened(t, projectPath, "go"), rules)
	if err != nil {
		t.Fatalf("engine CheckDependencies: %v", err)
	}
	out := make([]checker.Violation, 0, len(result.Findings))
	for _, f := range result.Findings {
		out = append(out, checker.Violation{
			Category: "dependency",
			File:     f.File,
			Line:     int(f.Line),
			Message:  f.Message,
			Rule:     f.RuleId,
			Severity: "error",
		})
	}
	return out
}

// componentsToImportRules converts verikt components to ImportGraphSpec rules.
func componentsToImportRules(components []config.Component) []*pb.Rule {
	var rules []*pb.Rule
	for _, comp := range components {
		allowedNames := map[string]bool{}
		for _, dep := range comp.MayDependOn {
			allowedNames[dep] = true
		}
		var forbidden []string
		for _, other := range components {
			if other.Name == comp.Name || allowedNames[other.Name] {
				continue
			}
			for _, p := range other.In {
				// Add both the glob pattern and the bare directory so that
				// single-level imports (e.g. "service") match "service/**".
				forbidden = append(forbidden, p)
				if dir := strings.TrimSuffix(p, "/**"); dir != p {
					forbidden = append(forbidden, dir)
				}
			}
		}
		for _, pkgPattern := range comp.In {
			rules = append(rules, &pb.Rule{
				Id:       "arch/" + comp.Name,
				Severity: pb.Severity_ERROR,
				Message:  comp.Name + " has a forbidden dependency",
				Engine:   pb.EngineType_IMPORT_GRAPH,
				Spec: &pb.Rule_ImportGraph{ImportGraph: &pb.ImportGraphSpec{
					PackagePattern: pkgPattern,
					Forbidden:      forbidden,
				}},
			})
		}
	}
	return rules
}

// --- Adapters bridging engineclient.Client to checker interfaces ---

type apAdapter struct{ c *engineclient.Client }

func (a *apAdapter) CheckAntiPatterns(p project.Project, detectors []string) (checker.Analysis[checker.AntiPattern], error) {
	findings, files, err := a.c.CheckAntiPatterns(p, detectors)
	if err != nil {
		return checker.Analysis[checker.AntiPattern]{}, err
	}
	out := make([]checker.AntiPattern, len(findings))
	for i, f := range findings {
		out[i] = checker.AntiPattern{
			Name:     f.Name,
			File:     f.File,
			Line:     f.Line,
			Message:  f.Message,
			Severity: f.Severity,
		}
	}
	return checker.Analysis[checker.AntiPattern]{Findings: out, FilesAnalysed: files}, nil
}

type depAdapter struct{ c *engineclient.Client }

func (d *depAdapter) CheckDependencies(p project.Project, components []config.Component) (checker.Analysis[checker.Violation], error) {
	rules := componentsToImportRules(components)
	if len(rules) == 0 {
		return checker.Analysis[checker.Violation]{NotNeeded: true}, nil
	}
	result, err := d.c.Check(context.Background(), p, rules)
	if err != nil {
		return checker.Analysis[checker.Violation]{}, err
	}
	out := make([]checker.Violation, 0, len(result.Findings))
	for _, f := range result.Findings {
		out = append(out, checker.Violation{
			Category: "dependency",
			File:     f.File,
			Line:     int(f.Line),
			Message:  f.Message,
			Rule:     f.RuleId,
			Severity: "error",
		})
	}
	return checker.Analysis[checker.Violation]{Findings: out, FilesAnalysed: result.Summary.FilesAnalysed}, nil
}

type metricAdapter struct{ c *engineclient.Client }

func (m *metricAdapter) CheckFunctionMetrics(p project.Project, rules config.FunctionRules) (checker.Analysis[checker.Violation], error) {
	if rules.MaxLines == 0 && rules.MaxParams == 0 && rules.MaxReturnValues == 0 {
		return checker.Analysis[checker.Violation]{NotNeeded: true}, nil
	}
	rule := &pb.Rule{
		Id:       "function-metrics",
		Severity: pb.Severity_WARNING,
		Message:  "function metric violation",
		Engine:   pb.EngineType_METRIC,
		Spec: &pb.Rule_FunctionMetric{
			FunctionMetric: &pb.FunctionMetricSpec{
				MaxLines:   int32(rules.MaxLines),
				MaxParams:  int32(rules.MaxParams),
				MaxReturns: int32(rules.MaxReturnValues),
			},
		},
	}
	result, err := m.c.Check(context.Background(), p, []*pb.Rule{rule})
	if err != nil {
		return checker.Analysis[checker.Violation]{}, err
	}
	out := make([]checker.Violation, 0, len(result.Findings))
	for _, f := range result.Findings {
		out = append(out, checker.Violation{
			Category: "function",
			File:     f.File,
			Line:     int(f.Line),
			Message:  f.Message,
			Rule:     f.Match,
			Severity: "warning",
		})
	}
	return checker.Analysis[checker.Violation]{Findings: out, FilesAnalysed: result.Summary.FilesAnalysed}, nil
}

// checkViaEngine runs a full `verikt check` through the Rust engine.
//
// It replaces checker.Check, which ran the Go duplicates of the engine's analysis.
// Those were deleted per ADR-006's "clean cut" and ADR-011: the engine is the sole
// implementation, so a test exercising check behaviour must go through it.
//
// Signature mirrors the old checker.Check so call sites keep their error handling.
func checkViaEngine(t *testing.T, cfg *config.VeriktConfig, projectPath string) (*checker.CheckResult, error) {
	t.Helper()
	client := newEngineClient(t) // skips the test when no engine is available
	return checker.CheckWithEngine(cfg, projectPath,
		&testAntiPatternAdapter{client: client},
		&testDependencyAdapter{t: t, client: client},
		&testMetricAdapter{t: t, client: client},
	)
}

// The adapters below bridge engineclient results into the checker interfaces. The
// production equivalents live in internal/cli; these exist so the experiment suite
// does not depend on that package.
type testAntiPatternAdapter struct{ client *engineclient.Client }

func (a *testAntiPatternAdapter) CheckAntiPatterns(p project.Project, detectors []string) (checker.Analysis[checker.AntiPattern], error) {
	results, files, err := a.client.CheckAntiPatterns(p, detectors)
	if err != nil {
		return checker.Analysis[checker.AntiPattern]{}, err
	}
	out := make([]checker.AntiPattern, 0, len(results))
	for _, r := range results {
		out = append(out, checker.AntiPattern{
			Name: r.Name, Category: r.Category, Severity: r.Severity,
			File: r.File, Line: r.Line, Message: r.Message,
		})
	}
	return checker.Analysis[checker.AntiPattern]{Findings: out, FilesAnalysed: files}, nil
}

type testDependencyAdapter struct {
	t      *testing.T
	client *engineclient.Client
}

func (a *testDependencyAdapter) CheckDependencies(p project.Project, components []config.Component) (checker.Analysis[checker.Violation], error) {
	return (&depAdapter{c: a.client}).CheckDependencies(p, components)
}

type testMetricAdapter struct {
	t      *testing.T
	client *engineclient.Client
}

func (a *testMetricAdapter) CheckFunctionMetrics(p project.Project, rules config.FunctionRules) (checker.Analysis[checker.Violation], error) {
	return (&metricAdapter{c: a.client}).CheckFunctionMetrics(p, rules)
}

func opened(t *testing.T, dir, language string) project.Project {
	t.Helper()
	p, err := project.Open(dir, language)
	if err != nil {
		t.Fatal(err)
	}
	return p
}
