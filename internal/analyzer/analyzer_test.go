package analyzer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAnalyzerAnalyzeHexagonal(t *testing.T) {
	a := New(filepath.Join("testdata", "hexagonal"))
	if err := a.LoadPackages(""); err != nil {
		t.Fatalf("LoadPackages() error = %v", err)
	}
	result, err := a.Analyze(context.Background())
	if err != nil {
		t.Fatalf("Analyze() error = %v", err)
	}
	if result.Language != "go" {
		t.Fatalf("Language = %q, want go", result.Language)
	}
	if result.PackageCount == 0 {
		t.Fatal("expected packages")
	}
	if result.Architecture.Confidence <= 0 {
		t.Fatalf("expected architecture confidence > 0, got %v", result.Architecture.Confidence)
	}
}

// Packages no component claims have no dependency rules to enforce. check
// reports them as orphan_package errors; analyze used to say nothing at all, so
// the two disagreed about what was actually being enforced.
func TestAnalyzerReportsUnclaimedPackages(t *testing.T) {
	a := New(filepath.Join("testdata", "orphan"))
	if err := a.LoadPackages(""); err != nil {
		t.Fatalf("LoadPackages() error = %v", err)
	}
	result, err := a.Analyze(context.Background())
	if err != nil {
		t.Fatalf("Analyze() error = %v", err)
	}

	var orphans []string
	for _, v := range result.Violations {
		if v.Rule == "orphan_package" {
			orphans = append(orphans, v.Source)
			if v.Severity != "error" {
				t.Errorf("orphan_package severity = %q, want error (matching check)", v.Severity)
			}
		}
	}

	want := []string{"example.com/orphan/helpers"}
	if len(orphans) != 1 || orphans[0] != want[0] {
		t.Errorf("orphan packages = %v, want %v", orphans, want)
	}
}

// A project whose components claim every package reports no orphans.
func TestAnalyzerNoUnclaimedPackagesWhenFullyMapped(t *testing.T) {
	a := New(filepath.Join("testdata", "hexagonal"))
	if err := a.LoadPackages(""); err != nil {
		t.Fatalf("LoadPackages() error = %v", err)
	}
	result, err := a.Analyze(context.Background())
	if err != nil {
		t.Fatalf("Analyze() error = %v", err)
	}

	// The fixture's own verikt.yaml claims every one of its packages, so a fully
	// mapped project must produce no orphan findings.
	for _, v := range result.Violations {
		if v.Rule == "orphan_package" {
			t.Errorf("unexpected orphan_package with no verikt.yaml: %+v", v)
		}
	}
}

func TestAnalyzerInvalidPath(t *testing.T) {
	a := New(filepath.Join("testdata", "missing"))
	if err := a.LoadPackages(""); err == nil {
		t.Fatal("expected error")
	}
}

// analyze reads components and check.exclude from verikt.yaml; a pattern that
// can never match left every package unclaimed, reported as orphans.
func TestAnalyzerRefusesAnInvalidPathPattern(t *testing.T) {
	dir := t.TempDir()
	writeFile := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	writeFile("go.mod", "module example.com/bad\n\ngo 1.22\n")
	writeFile("main.go", "package main\n\nfunc main() {}\n")
	writeFile("verikt.yaml", "language: go\narchitecture: flat\ncomponents:\n  - name: app\n    in: ['cmd\\**']\n")

	a := New(dir)
	if err := a.LoadPackages(""); err != nil {
		t.Fatalf("LoadPackages() error = %v", err)
	}
	_, err := a.Analyze(context.Background())
	if err == nil || !strings.Contains(err.Error(), "components[0].in[0]") {
		t.Fatalf("Analyze() error = %v, want one naming components[0].in[0]", err)
	}
}

// analyze dropped every component check, without a word, when verikt.yaml did
// not load. Under strict decoding (INV-007) one stray key is enough to make it
// not load, so the silence would hide the whole config.
func TestAnalyzerRefusesAConfigItCannotLoad(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"go.mod":      "module example.com/bad\n\ngo 1.22\n",
		"main.go":     "package main\n\nfunc main() {}\n",
		"verikt.yaml": "language: go\narchitecture: flat\nroot: apps/api\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	a := New(dir)
	if err := a.LoadPackages(""); err != nil {
		t.Fatalf("LoadPackages() error = %v", err)
	}
	_, err := a.Analyze(context.Background())
	if err == nil || !strings.Contains(err.Error(), `unknown key "root"`) {
		t.Fatalf("Analyze() error = %v, want one naming the unknown key", err)
	}

	// analyze --init replaces verikt.yaml, so it does not read the one it replaces.
	a.IgnoreConfig = true
	if _, err := a.Analyze(context.Background()); err != nil {
		t.Fatalf("Analyze() with IgnoreConfig error = %v", err)
	}
}
