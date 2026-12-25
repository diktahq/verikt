package engineclient

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	pb "github.com/diktahq/verikt/internal/engineclient/pb"
)

func TestPing(t *testing.T) {
	client := newTestClient(t)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	result, err := client.Ping(ctx)
	if err != nil {
		t.Fatalf("Ping failed: %v", err)
	}

	if result.Version != "0.1.0" {
		t.Errorf("expected version 0.1.0, got %s", result.Version)
	}

	if len(result.Capabilities) < 2 {
		t.Errorf("expected at least 2 capabilities, got %v", result.Capabilities)
	}
}

func TestCheckGrepFindsViolation(t *testing.T) {
	client := newTestClient(t)

	// Create a temp project with a file containing a known violation
	projectDir := t.TempDir()
	violatingCode := `package main

import "fmt"

var GlobalState = map[string]string{} // mutable global

func main() {
	fmt.Println(GlobalState)
}
`
	if err := os.WriteFile(filepath.Join(projectDir, "main.go"), []byte(violatingCode), 0644); err != nil {
		t.Fatal(err)
	}

	rules := []*pb.Rule{
		{
			Id:       "arch/no-global-mutable-state",
			Severity: pb.Severity_ERROR,
			Message:  "Global mutable state is forbidden",
			Engine:   pb.EngineType_GREP,
			Scope: &pb.RuleScope{
				Include: []string{"*.go"},
			},
			Spec: &pb.Rule_Grep{Grep: &pb.GrepSpec{
				Pattern: `var\s+\w+\s*=\s*(map\[|&|\[\])`,
			}},
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	result, err := client.Check(ctx, opened(t, projectDir, "go"), rules)
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}

	if len(result.Findings) != 1 {
		t.Fatalf("expected 1 finding, got %d", len(result.Findings))
	}

	f := result.Findings[0]
	if f.RuleId != "arch/no-global-mutable-state" {
		t.Errorf("expected rule id arch/no-global-mutable-state, got %s", f.RuleId)
	}
	if f.Line != 5 {
		t.Errorf("expected line 5, got %d", f.Line)
	}
	if f.File != "main.go" {
		t.Errorf("expected file main.go, got %s", f.File)
	}
	if f.Engine != "grep" {
		t.Errorf("expected engine grep, got %s", f.Engine)
	}

	if result.Summary.FilesChecked != 1 {
		t.Errorf("expected 1 file checked, got %d", result.Summary.FilesChecked)
	}
	if result.Summary.FindingsError != 1 {
		t.Errorf("expected 1 error finding, got %d", result.Summary.FindingsError)
	}
	if result.Summary.DurationMs <= 0 {
		t.Error("expected positive duration")
	}
}

func TestCheckGrepNoViolation(t *testing.T) {
	client := newTestClient(t)

	projectDir := t.TempDir()
	cleanCode := `package main

import "fmt"

func main() {
	fmt.Println("clean code")
}
`
	if err := os.WriteFile(filepath.Join(projectDir, "main.go"), []byte(cleanCode), 0644); err != nil {
		t.Fatal(err)
	}

	rules := []*pb.Rule{
		{
			Id:       "arch/no-global-mutable-state",
			Severity: pb.Severity_ERROR,
			Message:  "Global mutable state is forbidden",
			Engine:   pb.EngineType_GREP,
			Scope: &pb.RuleScope{
				Include: []string{"*.go"},
			},
			Spec: &pb.Rule_Grep{Grep: &pb.GrepSpec{
				Pattern: `var\s+\w+\s*=\s*(map\[|&|\[\])`,
			}},
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	result, err := client.Check(ctx, opened(t, projectDir, "go"), rules)
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}

	if len(result.Findings) != 0 {
		t.Errorf("expected 0 findings, got %d", len(result.Findings))
	}

	if result.Summary.FindingsTotal != 0 {
		t.Errorf("expected 0 total findings, got %d", result.Summary.FindingsTotal)
	}

	// The rule ran over a file in its scope and found nothing, so it is VALID.
	// Reporting it stale conflated "found no violations" with "could not run",
	// and stale rules fail the build — every clean project exited 1.
	if len(result.Summary.RuleStatuses) != 1 {
		t.Fatalf("expected 1 rule status, got %d", len(result.Summary.RuleStatuses))
	}
	if result.Summary.RuleStatuses[0].Status != pb.RuleStatus_VALID {
		t.Errorf("a rule that scanned its scope and found nothing is VALID, got %v",
			result.Summary.RuleStatuses[0].Status)
	}
}

// A scope that expands to no files is the real stale case: the rule never ran,
// so reporting it as passing would hide a rule that silently stopped working.
func TestCheckGrepUnmatchedScopeIsStale(t *testing.T) {
	client := newTestClient(t)

	projectDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(projectDir, "main.go"), []byte("package main\n"), 0644); err != nil {
		t.Fatal(err)
	}

	rules := []*pb.Rule{
		{
			Id:       "arch/no-global-mutable-state",
			Severity: pb.Severity_ERROR,
			Message:  "Global mutable state is forbidden",
			Engine:   pb.EngineType_GREP,
			Scope: &pb.RuleScope{
				Include: []string{"removed/**/*.go"},
			},
			Spec: &pb.Rule_Grep{Grep: &pb.GrepSpec{Pattern: `var\s+\w+`}},
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	result, err := client.Check(ctx, opened(t, projectDir, "go"), rules)
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}

	if len(result.Summary.RuleStatuses) != 1 {
		t.Fatalf("expected 1 rule status, got %d", len(result.Summary.RuleStatuses))
	}
	if result.Summary.RuleStatuses[0].Status != pb.RuleStatus_STALE {
		t.Errorf("a scope matching no files is STALE, got %v", result.Summary.RuleStatuses[0].Status)
	}
}

func TestCheckGrepMustNotContain(t *testing.T) {
	client := newTestClient(t)

	projectDir := t.TempDir()
	code := `package main

import "fmt"

var cache = map[string]string{} // nolint:globals
var config = map[string]string{}

func main() {
	fmt.Println(cache, config)
}
`
	if err := os.WriteFile(filepath.Join(projectDir, "main.go"), []byte(code), 0644); err != nil {
		t.Fatal(err)
	}

	rules := []*pb.Rule{
		{
			Id:       "arch/no-global-mutable-state",
			Severity: pb.Severity_ERROR,
			Message:  "Global mutable state is forbidden",
			Engine:   pb.EngineType_GREP,
			Spec: &pb.Rule_Grep{Grep: &pb.GrepSpec{
				Pattern:        `var\s+\w+\s*=\s*map\[`,
				MustNotContain: `nolint`,
			}},
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	result, err := client.Check(ctx, opened(t, projectDir, "go"), rules)
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}

	// must_not_contain names forbidden text (engine.proto: "matched lines must
	// NOT match this"; the Go grep agrees): the matched line carrying `nolint`
	// (cache, line 5) is the violation, and config (line 6) complies.
	if len(result.Findings) != 1 {
		t.Fatalf("expected 1 finding, got %d", len(result.Findings))
	}
	if result.Findings[0].Line != 5 {
		t.Errorf("expected line 5, got %d", result.Findings[0].Line)
	}
}

func TestCheckGrepTargetFiles(t *testing.T) {
	client := newTestClient(t)

	projectDir := t.TempDir()
	code := `package main
var state = map[string]string{}
`
	if err := os.WriteFile(filepath.Join(projectDir, "a.go"), []byte(code), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projectDir, "b.go"), []byte(code), 0644); err != nil {
		t.Fatal(err)
	}

	rules := []*pb.Rule{
		{
			Id:       "test/grep-target",
			Severity: pb.Severity_WARNING,
			Message:  "found it",
			Engine:   pb.EngineType_GREP,
			Spec:     &pb.Rule_Grep{Grep: &pb.GrepSpec{Pattern: `var state`}},
		},
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Only check a.go (simulates --staged)
	result, err := client.Check(ctx, opened(t, projectDir, "go").Only([]string{"a.go"}), rules)
	if err != nil {
		t.Fatalf("Check failed: %v", err)
	}

	if len(result.Findings) != 1 {
		t.Fatalf("expected 1 finding (only a.go), got %d", len(result.Findings))
	}
	if result.Summary.FilesChecked != 1 {
		t.Errorf("expected 1 file checked, got %d", result.Summary.FilesChecked)
	}
}

func newTestClient(t *testing.T) *Client {
	t.Helper()
	engineBin := findEngineBinary(t)
	return New(engineBin)
}

func findEngineBinary(t *testing.T) string {
	t.Helper()

	if p := os.Getenv("VERIKT_ENGINE_BIN"); p != "" {
		return p
	}

	repoRoot := findRepoRoot(t)
	debugPath := filepath.Join(repoRoot, "engine", "target", "debug", "verikt-engine")
	if _, err := os.Stat(debugPath); err == nil {
		return debugPath
	}

	// Fall back to the extracted cache binary before trying to build from source.
	// The cache directory is content-addressed, so ask EnginePath for it rather
	// than reconstructing the name.
	if cachePath, err := EnginePath(); err == nil {
		if _, err := os.Stat(cachePath); err == nil {
			return cachePath
		}
	}

	// These are engine integration tests: with no engine available they have nothing
	// to exercise, so they skip — the same treatment the experiment suite gives them.
	// Failing instead meant a checkout without Rust could not run `go test ./...` at
	// all, which is the situation a fresh clone is in.
	if _, err := exec.LookPath("cargo"); err != nil {
		t.Skip("engine binary not found and cargo is not installed — run `mise run build-engine`")
	}

	// A build that *fails* is not the same as a toolchain that is absent. Skipping
	// here hid a broken engine — the required implementation — behind a green test
	// run, which is the failure this package spends its time preventing elsewhere.
	t.Log("Engine binary not found, building...")
	cmd := exec.Command("cargo", "build") //nolint:noctx
	cmd.Dir = filepath.Join(repoRoot, "engine")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("cargo is installed but building the engine failed: %v\n%s", err, out)
	}

	return debugPath
}

func findRepoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("could not find repo root")
		}
		dir = parent
	}
}
