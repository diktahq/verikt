package checker

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/diktahq/verikt/internal/config"
	"github.com/diktahq/verikt/internal/project"
)

// lookedAt is an engine that analyses only the files it names.
type lookedAt struct {
	files     []string
	notNeeded bool
}

func (l lookedAt) CheckDependencies(project.Project, []config.Component) (Analysis[Violation], error) {
	return Analysis[Violation]{FilesAnalysed: l.files, NotNeeded: l.notNeeded}, nil
}

func (l lookedAt) CheckAntiPatterns(project.Project, []string) (Analysis[AntiPattern], error) {
	return Analysis[AntiPattern]{FilesAnalysed: l.files, NotNeeded: l.notNeeded}, nil
}

func (l lookedAt) CheckFunctionMetrics(project.Project, config.FunctionRules) (Analysis[Violation], error) {
	return Analysis[Violation]{FilesAnalysed: l.files, NotNeeded: l.notNeeded}, nil
}

func projectWith(t *testing.T, files ...string) string {
	t.Helper()
	dir := t.TempDir()
	for _, f := range files {
		require.NoError(t, os.MkdirAll(filepath.Join(dir, filepath.Dir(f)), 0o755))
		content := "package p\n"
		if filepath.Ext(f) == ".json" {
			content = "{}"
		}
		require.NoError(t, os.WriteFile(filepath.Join(dir, f), []byte(content), 0o644))
	}
	return dir
}

func notAnalysed(t *testing.T, cfg *config.VeriktConfig, dir string, ap, dep, metric lookedAt) map[string]string {
	t.Helper()
	result, err := CheckWithEngine(cfg, dir, ap, dep, metric)
	require.NoError(t, err)
	out := map[string]string{}
	for _, v := range result.DependencyViolations {
		if v.Rule == "not_analysed" {
			assert.Equal(t, "error", v.Severity, "a file nobody checked must fail the check")
			out[v.File] = v.Message
		}
	}
	return out
}

func goConfig(exclude ...string) *config.VeriktConfig {
	return &config.VeriktConfig{
		Language: "go", Architecture: "flat",
		Components: []config.Component{{Name: "all", In: []string{"**"}}},
		Check:      config.CheckConfig{Exclude: exclude},
	}
}

func TestAFileThatAnAnalysisSkippedFailsTheCheck(t *testing.T) {
	dir := projectWith(t, "internal/a/a.go", "internal/target/b.go")
	all := lookedAt{files: []string{"internal/a/a.go", "internal/target/b.go"}}
	some := lookedAt{files: []string{"internal/a/a.go"}}

	assert.Empty(t, notAnalysed(t, goConfig(), dir, all, all, all))

	got := notAnalysed(t, goConfig(), dir, all, some, all)
	assert.Len(t, got, 1)
	assert.Contains(t, got["internal/target/b.go"], "dependency rules")
	assert.NotContains(t, got["internal/target/b.go"], "anti-patterns", "that one did look")
}

// A client that says nothing about what it looked at has checked nothing.
func TestAnAnalysisThatReportsNoFilesFailsTheCheck(t *testing.T) {
	dir := projectWith(t, "internal/a/a.go")

	got := notAnalysed(t, goConfig(), dir, lookedAt{}, lookedAt{}, lookedAt{})

	assert.Contains(t, got["internal/a/a.go"], "dependency rules, function limits, anti-patterns")
}

func TestAnAnalysisThatWasNotNeededMissesNothing(t *testing.T) {
	dir := projectWith(t, "internal/a/a.go")
	none := lookedAt{notNeeded: true}

	assert.Empty(t, notAnalysed(t, goConfig(), dir, none, none, none))
}

// What verikt leaves out on purpose is not a hole in the check.
func TestOnlyTheProjectsOwnSourceHasToBeAnalysed(t *testing.T) {
	dir := projectWith(t, "a.go", "a_test.go", "testdata/b.go", "vendor/c/c.go", ".tools/d.go",
		"gen/e.go", "README.md", "other/go.mod", "other/f.go")

	got := notAnalysed(t, goConfig("gen/**"), dir,
		lookedAt{files: []string{"a.go"}}, lookedAt{files: []string{"a.go"}}, lookedAt{files: []string{"a.go"}})

	assert.Empty(t, got)
}

func TestATypeScriptFileThatWasSkippedFailsTheCheck(t *testing.T) {
	dir := projectWith(t, "package.json", "src/a.ts", "src/build/b.tsx", "src/a.test.ts",
		"dist/a.ts", "node_modules/x/x.ts", "src/__tests__/c.ts")
	cfg := &config.VeriktConfig{
		Language: "typescript", Architecture: "flat",
		Components: []config.Component{{Name: "all", In: []string{"**"}}},
	}

	got := notAnalysed(t, cfg, dir, lookedAt{}, lookedAt{files: []string{"src/a.ts"}}, lookedAt{})

	assert.Len(t, got, 1)
	assert.Contains(t, got, "src/build/b.tsx")
}
