package cli

import (
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diktahq/verikt/internal/config"
	_ "github.com/diktahq/verikt/providers/golang"
	"go.yaml.in/yaml/v3"
)

func executeCommand(t *testing.T, args ...string) (string, error) {
	t.Helper()
	cmd := newRootCommand()
	buf := new(bytes.Buffer)
	cmd.SetOut(buf)
	cmd.SetErr(buf)
	cmd.SetArgs(args)
	err := cmd.Execute()
	return buf.String(), err
}

func chdir(t *testing.T, dir string) {
	t.Helper()
	orig, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chdir(orig)
	})
}

func TestRootVersionFlag_PrintsVersion(t *testing.T) {
	// The install docs verify an install with `verikt --version`.
	out, err := executeCommand(t, "--version")
	if err != nil {
		t.Fatalf("verikt --version: %v", err)
	}
	if !strings.Contains(out, "verikt version "+version) {
		t.Errorf("verikt --version output = %q, want it to contain %q", out, "verikt version "+version)
	}
}

func TestNewHelp_ListsEveryGoArchitecture(t *testing.T) {
	out, err := executeCommand(t, "new", "--help")
	if err != nil {
		t.Fatalf("verikt new --help: %v", err)
	}
	want := "Architecture pattern (hexagonal, clean, layered, flat"
	if !strings.Contains(out, want) {
		t.Errorf("new --help does not list every Go architecture; want %q in:\n%s", want, out)
	}
}

func TestVersionCommand(t *testing.T) {
	_, err := executeCommand(t, "version")
	if err != nil {
		t.Fatalf("version command should not error, got: %v", err)
	}
}

func TestInvalidOutputFlag(t *testing.T) {
	_, err := executeCommand(t, "--output", "invalid", "version")
	if err == nil {
		t.Fatal("expected error for invalid --output flag")
	}
	if !strings.Contains(err.Error(), "invalid --output value") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestNewHexagonalWithHTTPAPI(t *testing.T) {
	tmp := t.TempDir()
	chdir(t, tmp)

	_, err := executeCommand(t,
		"new", "test-svc",
		"--arch", "hexagonal",
		"--cap", "http-api",
		"--no-wizard",
		"--set", "skip_hooks=true",
	)
	if err != nil {
		t.Fatalf("new command failed: %v", err)
	}

	svcDir := filepath.Join(tmp, "test-svc")

	// Verify output directory exists.
	if _, err := os.Stat(svcDir); os.IsNotExist(err) {
		t.Fatal("expected service directory to exist")
	}

	// Verify key files and dirs exist.
	for _, p := range []string{
		"go.mod",
		"verikt.yaml",
		"domain",
		"adapter",
		"port",
		"service",
	} {
		full := filepath.Join(svcDir, p)
		if _, err := os.Stat(full); os.IsNotExist(err) {
			t.Errorf("expected %s to exist", p)
		}
	}

	// Verify verikt.yaml contains architecture: hexagonal.
	data, err := os.ReadFile(filepath.Join(svcDir, "verikt.yaml"))
	if err != nil {
		t.Fatalf("failed to read verikt.yaml: %v", err)
	}
	if !strings.Contains(string(data), "architecture: hexagonal") {
		t.Errorf("verikt.yaml should contain 'architecture: hexagonal', got:\n%s", string(data))
	}

	assertRecovererIsOutermost(t, filepath.Join(svcDir, "adapter", "httphandler", "router.go"))
}

// assertRecovererIsOutermost checks that the generated router registers
// middleware.Recoverer before any other middleware.
//
// Chi applies middleware in registration order, so anything registered before
// Recoverer runs outside its recover boundary: a panic there kills the process
// instead of returning a 500. The template previously registered Recoverer
// seventh, leaving tracing, logging and security headers unprotected — which the
// project's own chi.md rule ("Recoverer first") forbids.
func assertRecovererIsOutermost(t *testing.T, routerPath string) {
	t.Helper()

	source, err := os.ReadFile(routerPath)
	if err != nil {
		t.Fatalf("failed to read generated router: %v", err)
	}

	var registered []string
	for _, line := range strings.Split(string(source), "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "r.Use(") {
			registered = append(registered, line)
		}
	}

	if len(registered) == 0 {
		t.Fatalf("no middleware registrations found in %s", routerPath)
	}
	if !strings.Contains(registered[0], "middleware.Recoverer") {
		t.Errorf("middleware.Recoverer must be registered first (outermost), but the stack starts with %q.\nfull order: %v",
			registered[0], registered)
	}
}

func TestNewHexagonalWithBFF(t *testing.T) {
	tmp := t.TempDir()
	chdir(t, tmp)

	_, err := executeCommand(t,
		"new", "test-bff",
		"--arch", "hexagonal",
		"--cap", "http-api,bff,health",
		"--no-wizard",
		"--set", "skip_hooks=true",
	)
	if err != nil {
		t.Fatalf("new command failed: %v", err)
	}

	svcDir := filepath.Join(tmp, "test-bff")

	// Verify BFF gateway files exist.
	for _, p := range []string{
		"adapter/bffgateway/gateway.go",
		"adapter/bffgateway/httpclient.go",
		"adapter/httphandler/handler.go",
		"verikt.yaml",
	} {
		full := filepath.Join(svcDir, p)
		if _, err := os.Stat(full); os.IsNotExist(err) {
			t.Errorf("expected %s to exist", p)
		}
	}

	// Verify verikt.yaml includes bff capability.
	data, err := os.ReadFile(filepath.Join(svcDir, "verikt.yaml"))
	if err != nil {
		t.Fatalf("failed to read verikt.yaml: %v", err)
	}
	if !strings.Contains(string(data), "bff") {
		t.Errorf("verikt.yaml should list bff capability")
	}
}

func TestNewFlat(t *testing.T) {
	tmp := t.TempDir()
	chdir(t, tmp)

	_, err := executeCommand(t,
		"new", "test-flat",
		"--arch", "flat",
		"--no-wizard",
		"--set", "skip_hooks=true",
	)
	if err != nil {
		t.Fatalf("new command failed: %v", err)
	}

	svcDir := filepath.Join(tmp, "test-flat")

	for _, p := range []string{
		"main.go",
		"go.mod",
		"verikt.yaml",
	} {
		full := filepath.Join(svcDir, p)
		if _, err := os.Stat(full); os.IsNotExist(err) {
			t.Errorf("expected %s to exist", p)
		}
	}

	data, err := os.ReadFile(filepath.Join(svcDir, "verikt.yaml"))
	if err != nil {
		t.Fatalf("failed to read verikt.yaml: %v", err)
	}
	if !strings.Contains(string(data), "architecture: flat") {
		t.Errorf("verikt.yaml should contain 'architecture: flat', got:\n%s", string(data))
	}
}

func TestNewLayered(t *testing.T) {
	tmp := t.TempDir()
	chdir(t, tmp)

	_, err := executeCommand(t,
		"new", "test-layered",
		"--arch", "layered",
		"--no-wizard",
		"--set", "skip_hooks=true",
	)
	if err != nil {
		t.Fatalf("new command failed: %v", err)
	}

	svcDir := filepath.Join(tmp, "test-layered")

	for _, p := range []string{
		"go.mod",
		"verikt.yaml",
		filepath.Join("internal", "handler"),
		filepath.Join("internal", "service"),
		filepath.Join("internal", "repository"),
		filepath.Join("internal", "model"),
	} {
		full := filepath.Join(svcDir, p)
		if _, err := os.Stat(full); os.IsNotExist(err) {
			t.Errorf("expected %s to exist", p)
		}
	}

	data, err := os.ReadFile(filepath.Join(svcDir, "verikt.yaml"))
	if err != nil {
		t.Fatalf("failed to read verikt.yaml: %v", err)
	}
	if !strings.Contains(string(data), "architecture: layered") {
		t.Errorf("verikt.yaml should contain 'architecture: layered', got:\n%s", string(data))
	}
}

func TestNewClean(t *testing.T) {
	tmp := t.TempDir()
	chdir(t, tmp)

	_, err := executeCommand(t,
		"new", "test-clean",
		"--arch", "clean",
		"--no-wizard",
		"--set", "skip_hooks=true",
	)
	if err != nil {
		t.Fatalf("new command failed: %v", err)
	}

	svcDir := filepath.Join(tmp, "test-clean")

	for _, p := range []string{
		"go.mod",
		"verikt.yaml",
		filepath.Join("internal", "entity"),
		filepath.Join("internal", "usecase"),
		filepath.Join("internal", "interface", "handler"),
		filepath.Join("internal", "infrastructure", "config"),
	} {
		full := filepath.Join(svcDir, p)
		if _, err := os.Stat(full); os.IsNotExist(err) {
			t.Errorf("expected %s to exist", p)
		}
	}

	data, err := os.ReadFile(filepath.Join(svcDir, "verikt.yaml"))
	if err != nil {
		t.Fatalf("failed to read verikt.yaml: %v", err)
	}
	if !strings.Contains(string(data), "architecture: clean") {
		t.Errorf("verikt.yaml should contain 'architecture: clean', got:\n%s", string(data))
	}
}

func scaffoldClean(t *testing.T, dir, name string) string {
	t.Helper()
	chdir(t, dir)
	_, err := executeCommand(t,
		"new", name,
		"--arch", "clean",
		"--no-wizard",
		"--set", "skip_hooks=true",
	)
	if err != nil {
		t.Fatalf("scaffold clean failed: %v", err)
	}
	return filepath.Join(dir, name)
}

func TestGuide_CleanArchitecture(t *testing.T) {
	tmp := t.TempDir()
	svcDir := scaffoldClean(t, tmp, "guide-clean")

	chdir(t, svcDir)
	_, err := executeCommand(t, "guide", "--target", "claude")
	if err != nil {
		t.Fatalf("guide command failed: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(svcDir, ".claude", "rules", "verikt-index.md"))
	if err != nil {
		t.Fatalf("failed to read verikt-index.md: %v", err)
	}

	content := string(data)
	for _, want := range []string{"clean", "entity", "usecase"} {
		if !strings.Contains(content, want) {
			t.Errorf("guide index content should contain %q", want)
		}
	}
	if !strings.Contains(content, "## Layer Rules") {
		t.Errorf("guide index should contain layer rules")
	}
}

func scaffoldLayered(t *testing.T, dir, name string) string {
	t.Helper()
	chdir(t, dir)
	_, err := executeCommand(t,
		"new", name,
		"--arch", "layered",
		"--no-wizard",
		"--set", "skip_hooks=true",
	)
	if err != nil {
		t.Fatalf("scaffold layered failed: %v", err)
	}
	return filepath.Join(dir, name)
}

func TestGuide_LayeredArchitecture(t *testing.T) {
	tmp := t.TempDir()
	svcDir := scaffoldLayered(t, tmp, "guide-layered")

	chdir(t, svcDir)
	_, err := executeCommand(t, "guide", "--target", "claude")
	if err != nil {
		t.Fatalf("guide command failed: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(svcDir, ".claude", "rules", "verikt-index.md"))
	if err != nil {
		t.Fatalf("failed to read verikt-index.md: %v", err)
	}

	content := string(data)
	for _, want := range []string{"layered", "handler", "service", "repository", "model"} {
		if !strings.Contains(content, want) {
			t.Errorf("guide index content should contain %q", want)
		}
	}
	if !strings.Contains(content, "## Layer Rules") {
		t.Errorf("guide index should contain layer rules")
	}
}

func TestNewInvalidArchitecture(t *testing.T) {
	tmp := t.TempDir()
	chdir(t, tmp)

	_, err := executeCommand(t,
		"new", "test-bad",
		"--arch", "nonexistent",
		"--no-wizard",
		"--set", "skip_hooks=true",
	)
	if err == nil {
		t.Fatal("expected error for invalid architecture")
	}
}

func TestNewMultipleCapabilities(t *testing.T) {
	tmp := t.TempDir()
	chdir(t, tmp)

	_, err := executeCommand(t,
		"new", "test-multi",
		"--arch", "hexagonal",
		"--cap", "http-api,mysql,docker",
		"--no-wizard",
		"--set", "skip_hooks=true",
	)
	if err != nil {
		t.Fatalf("new command failed: %v", err)
	}

	svcDir := filepath.Join(tmp, "test-multi")
	data, err := os.ReadFile(filepath.Join(svcDir, "verikt.yaml"))
	if err != nil {
		t.Fatalf("failed to read verikt.yaml: %v", err)
	}

	content := string(data)
	for _, cap := range []string{"http-api", "mysql", "docker"} {
		if !strings.Contains(content, cap) {
			t.Errorf("verikt.yaml should list capability %q, got:\n%s", cap, content)
		}
	}
}

func TestNewRequiresNameWithNoWizard(t *testing.T) {
	tmp := t.TempDir()
	chdir(t, tmp)

	_, err := executeCommand(t,
		"new",
		"--arch", "hexagonal",
		"--no-wizard",
	)
	if err == nil {
		t.Fatal("expected error when name is missing with --no-wizard")
	}
	if !strings.Contains(err.Error(), "name is required") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func scaffoldHexagonal(t *testing.T, dir, name string) string {
	t.Helper()
	chdir(t, dir)
	_, err := executeCommand(t,
		"new", name,
		"--arch", "hexagonal",
		"--cap", "http-api",
		"--no-wizard",
		"--set", "skip_hooks=true",
	)
	if err != nil {
		t.Fatalf("scaffold hexagonal failed: %v", err)
	}
	return filepath.Join(dir, name)
}

func scaffoldFlat(t *testing.T, dir, name string) string {
	t.Helper()
	chdir(t, dir)
	_, err := executeCommand(t,
		"new", name,
		"--arch", "flat",
		"--no-wizard",
		"--set", "skip_hooks=true",
	)
	if err != nil {
		t.Fatalf("scaffold flat failed: %v", err)
	}
	return filepath.Join(dir, name)
}

func TestGuide_GeneratesAllTargets(t *testing.T) {
	tmp := t.TempDir()
	svcDir := scaffoldHexagonal(t, tmp, "guide-all")

	chdir(t, svcDir)
	_, err := executeCommand(t, "guide")
	if err != nil {
		t.Fatalf("guide command failed: %v", err)
	}

	for _, p := range []string{
		filepath.Join(".claude", "rules", "verikt-index.md"),
		filepath.Join(".cursor", "rules", "verikt.mdc"),
		filepath.Join(".github", "copilot-instructions.md"),
		".windsurfrules",
		"AGENTS.md",
		filepath.Join(".verikt", "references", "architecture.md"),
	} {
		full := filepath.Join(svcDir, p)
		if _, err := os.Stat(full); os.IsNotExist(err) {
			t.Errorf("expected %s to exist", p)
		}
	}
}

func TestGuide_SingleTarget(t *testing.T) {
	tmp := t.TempDir()
	svcDir := scaffoldHexagonal(t, tmp, "guide-single")

	// Remove all guide files created by scaffold so we can verify single-target behavior.
	rulesDir := filepath.Join(svcDir, ".claude", "rules")
	entries, _ := os.ReadDir(rulesDir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "verikt-") {
			_ = os.Remove(filepath.Join(rulesDir, e.Name()))
		}
	}
	for _, p := range []string{
		".cursorrules",
		filepath.Join(".cursor", "rules", "verikt.mdc"),
		".windsurfrules",
		filepath.Join(".github", "copilot-instructions.md"),
		"AGENTS.md",
	} {
		_ = os.Remove(filepath.Join(svcDir, p))
	}

	chdir(t, svcDir)
	_, err := executeCommand(t, "guide", "--target", "claude")
	if err != nil {
		t.Fatalf("guide --target claude failed: %v", err)
	}

	// Claude target should exist (split files).
	claudePath := filepath.Join(svcDir, ".claude", "rules", "verikt-index.md")
	if _, err := os.Stat(claudePath); os.IsNotExist(err) {
		t.Error("expected .claude/rules/verikt-index.md to exist")
	}

	// Other targets should NOT exist.
	for _, p := range []string{
		".cursorrules",
		filepath.Join(".cursor", "rules", "verikt.mdc"),
		".windsurfrules",
		filepath.Join(".github", "copilot-instructions.md"),
		"AGENTS.md",
	} {
		full := filepath.Join(svcDir, p)
		if _, err := os.Stat(full); err == nil {
			t.Errorf("expected %s to NOT exist for single target", p)
		}
	}
}

func TestGuide_InvalidTarget(t *testing.T) {
	tmp := t.TempDir()
	svcDir := scaffoldHexagonal(t, tmp, "guide-invalid")

	chdir(t, svcDir)
	_, err := executeCommand(t, "guide", "--target", "invalid")
	if err == nil {
		t.Fatal("expected error for invalid target")
	}
}

func TestGuide_NoVeriktYAML(t *testing.T) {
	tmp := t.TempDir()
	chdir(t, tmp)

	_, err := executeCommand(t, "guide")
	if err == nil {
		t.Fatal("expected error when no verikt.yaml exists")
	}
	if !strings.Contains(err.Error(), "verikt.yaml") {
		t.Fatalf("expected error about verikt.yaml, got: %v", err)
	}
}

func TestGuide_ContentContainsArchitecture(t *testing.T) {
	tmp := t.TempDir()
	svcDir := scaffoldHexagonal(t, tmp, "guide-content")

	chdir(t, svcDir)
	_, err := executeCommand(t, "guide", "--target", "claude")
	if err != nil {
		t.Fatalf("guide command failed: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(svcDir, ".claude", "rules", "verikt-index.md"))
	if err != nil {
		t.Fatalf("failed to read verikt-index.md: %v", err)
	}

	content := string(data)
	for _, want := range []string{"hexagonal", "Layer Rules", "Active Capabilities"} {
		if !strings.Contains(content, want) {
			t.Errorf("guide content should contain %q", want)
		}
	}
}

func TestGuide_FlatArchitecture(t *testing.T) {
	tmp := t.TempDir()
	svcDir := scaffoldFlat(t, tmp, "guide-flat")

	chdir(t, svcDir)
	_, err := executeCommand(t, "guide", "--target", "claude")
	if err != nil {
		t.Fatalf("guide command failed: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(svcDir, ".claude", "rules", "verikt-index.md"))
	if err != nil {
		t.Fatalf("failed to read verikt-index.md: %v", err)
	}

	content := string(data)
	for _, want := range []string{"flat", "no layer restrictions"} {
		if !strings.Contains(content, want) {
			t.Errorf("guide content should contain %q", want)
		}
	}
}

// --- Check command tests ---

func TestCheck_CleanHexagonalProject(t *testing.T) {
	tmp := t.TempDir()
	svcDir := scaffoldHexagonal(t, tmp, "check-hex")

	_, err := executeCommand(t, "check", "--path", svcDir)
	if err != nil {
		t.Fatalf("check should pass on clean hexagonal project: %v", err)
	}
}

func TestCheck_NoVeriktYAML(t *testing.T) {
	tmp := t.TempDir()

	_, err := executeCommand(t, "check", "--path", tmp)
	if err == nil {
		t.Fatal("expected error when no verikt.yaml exists")
	}
	if !strings.Contains(err.Error(), "verikt.yaml") {
		t.Fatalf("expected error about verikt.yaml, got: %v", err)
	}
}

func TestCheck_FlatProject(t *testing.T) {
	tmp := t.TempDir()
	svcDir := scaffoldFlat(t, tmp, "check-flat")

	_, err := executeCommand(t, "check", "--path", svcDir)
	if err != nil {
		t.Fatalf("check should pass on clean flat project: %v", err)
	}
}

// --- Analyze command tests ---

func TestAnalyze_HexagonalProject(t *testing.T) {
	tmp := t.TempDir()
	svcDir := scaffoldHexagonal(t, tmp, "analyze-hex")

	_, err := executeCommand(t, "analyze", "--path", svcDir)
	if err != nil {
		t.Fatalf("analyze should succeed on hexagonal project: %v", err)
	}
}

// analyze --init is how a broken verikt.yaml gets replaced, so it must not
// refuse to run because the file it is about to replace does not load.
func TestAnalyzeInitReplacesAConfigThatDoesNotLoad(t *testing.T) {
	tmp := t.TempDir()
	svcDir := scaffoldHexagonal(t, tmp, "analyze-init-broken")
	cfgPath := filepath.Join(svcDir, "verikt.yaml")
	if err := os.WriteFile(cfgPath, []byte("language: go\narchitecture: hexagonal\nroot: apps/api\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := executeCommand(t, "analyze", "--path", svcDir); err == nil || !strings.Contains(err.Error(), `unknown key "root"`) {
		t.Fatalf("analyze: want an error naming the unknown key, got %v", err)
	}
	if _, err := executeCommand(t, "analyze", "--path", svcDir, "--init"); err != nil {
		t.Fatalf("analyze --init: %v", err)
	}
	if _, err := config.LoadVeriktYAML(cfgPath); err != nil {
		t.Fatalf("the regenerated verikt.yaml does not load: %v", err)
	}
}

func TestAnalyze_EmptyDir(t *testing.T) {
	tmp := t.TempDir()

	_, err := executeCommand(t, "analyze", "--path", tmp)
	if err == nil {
		t.Fatal("expected error when analyzing empty directory")
	}
}

func TestAnalyze_JsonOutput(t *testing.T) {
	tmp := t.TempDir()
	svcDir := scaffoldHexagonal(t, tmp, "analyze-json")

	// Capture stdout to verify JSON output.
	oldStdout := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w

	_, execErr := executeCommand(t, "analyze", "--path", svcDir, "--output", "json")

	_ = w.Close()
	os.Stdout = oldStdout

	if execErr != nil {
		t.Fatalf("analyze --output json failed: %v", execErr)
	}

	buf := new(bytes.Buffer)
	if _, err := buf.ReadFrom(r); err != nil {
		t.Fatal(err)
	}

	output := buf.String()

	// The output may contain a "Detected language:" prefix line before JSON.
	// Find the first '{' to extract the JSON object.
	idx := strings.Index(output, "{")
	if idx < 0 {
		t.Fatalf("expected JSON object in output, got:\n%s", output)
	}
	jsonStr := output[idx:]
	if !json.Valid([]byte(jsonStr)) {
		t.Fatalf("expected valid JSON output, got:\n%s", jsonStr)
	}
}

// --- Add command tests ---

func TestAddCapabilityToExistingProject(t *testing.T) {
	tmp := t.TempDir()
	svcDir := scaffoldHexagonal(t, tmp, "add-redis")

	chdir(t, svcDir)
	_, err := executeCommand(t, "add", "redis")
	if err != nil {
		t.Fatalf("add redis failed: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(svcDir, "verikt.yaml"))
	if err != nil {
		t.Fatalf("failed to read verikt.yaml: %v", err)
	}
	if !strings.Contains(string(data), "redis") {
		t.Errorf("verikt.yaml should contain 'redis' after add, got:\n%s", string(data))
	}
}

func TestAddAlreadyInstalledCapability(t *testing.T) {
	tmp := t.TempDir()
	svcDir := scaffoldHexagonal(t, tmp, "add-dup")

	chdir(t, svcDir)

	// Capture stdout since add prints via fmt.Printf.
	oldStdout := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w

	_, execErr := executeCommand(t, "add", "http-api")

	w.Close()
	os.Stdout = oldStdout

	if execErr != nil {
		t.Fatalf("add http-api should not error: %v", execErr)
	}

	buf := new(bytes.Buffer)
	buf.ReadFrom(r)
	output := buf.String()
	if !strings.Contains(output, "already installed") {
		t.Errorf("expected output to contain 'already installed', got: %s", output)
	}
}

func TestAddUnknownCapability(t *testing.T) {
	tmp := t.TempDir()
	svcDir := scaffoldHexagonal(t, tmp, "add-unknown")

	chdir(t, svcDir)
	_, err := executeCommand(t, "add", "nonexistent")
	if err == nil {
		t.Fatal("expected error for unknown capability")
	}
	if !strings.Contains(err.Error(), "unknown capability") {
		t.Fatalf("expected 'unknown capability' error, got: %v", err)
	}
}

// add writes capability files before saving verikt.yaml; a config the save
// refuses has to stop it first, or the files are left on disk unrecorded.
func TestAddRefusesAnInvalidConfigBeforeWriting(t *testing.T) {
	tmp := t.TempDir()
	svcDir := scaffoldHexagonal(t, tmp, "add-invalid")
	cfgPath := filepath.Join(svcDir, "verikt.yaml")
	cfg, err := config.LoadVeriktYAML(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Check.Exclude = append(cfg.Check.Exclude, `gen\**`)
	raw, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfgPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	before := listFiles(t, svcDir)

	chdir(t, svcDir)
	_, err = executeCommand(t, "add", "redis")
	if err == nil || !strings.Contains(err.Error(), `check.exclude[`) || !strings.Contains(err.Error(), `"gen/**"`) {
		t.Fatalf("add: want an error naming the check.exclude entry, got %v", err)
	}
	if after := listFiles(t, svcDir); len(after) != len(before) {
		t.Errorf("add wrote files before refusing: %d before, %d after", len(before), len(after))
	}
}

func listFiles(t *testing.T, root string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			files = append(files, p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestAddWithoutVeriktYaml(t *testing.T) {
	tmp := t.TempDir()
	chdir(t, tmp)

	_, err := executeCommand(t, "add", "redis")
	if err == nil {
		t.Fatal("expected error when no verikt.yaml exists")
	}
	if !strings.Contains(err.Error(), "no verikt.yaml found") {
		t.Fatalf("expected 'no verikt.yaml found' error, got: %v", err)
	}
}

func TestAddCapabilityWithTransitiveDeps(t *testing.T) {
	tmp := t.TempDir()
	chdir(t, tmp)

	// Scaffold a project with no capabilities.
	_, err := executeCommand(t,
		"new", "add-transitive",
		"--arch", "hexagonal",
		"--no-wizard",
		"--set", "skip_hooks=true",
	)
	if err != nil {
		t.Fatalf("new command failed: %v", err)
	}

	svcDir := filepath.Join(tmp, "add-transitive")
	chdir(t, svcDir)

	// bff requires http-api, so adding bff should also add http-api.
	_, err = executeCommand(t, "add", "bff")
	if err != nil {
		t.Fatalf("add bff failed: %v", err)
	}

	data, err := os.ReadFile(filepath.Join(svcDir, "verikt.yaml"))
	if err != nil {
		t.Fatalf("failed to read verikt.yaml: %v", err)
	}
	content := string(data)
	if !strings.Contains(content, "bff") {
		t.Errorf("verikt.yaml should contain 'bff', got:\n%s", content)
	}
	if !strings.Contains(content, "http-api") {
		t.Errorf("verikt.yaml should contain 'http-api' (transitive dep of bff), got:\n%s", content)
	}
}

// --- Init command tests ---

func TestInit_CreatesVeriktYAML(t *testing.T) {
	tmp := t.TempDir()

	// Create a minimal Go project.
	if err := os.WriteFile(filepath.Join(tmp, "go.mod"), []byte("module example.com/test\n\ngo 1.24\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "main.go"), []byte("package main\n\nfunc main() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := executeCommand(t, "init", "--path", tmp, "--no-wizard")
	if err != nil {
		t.Fatalf("init should succeed: %v", err)
	}

	veriktPath := filepath.Join(tmp, "verikt.yaml")
	if _, err := os.Stat(veriktPath); os.IsNotExist(err) {
		t.Fatal("expected verikt.yaml to be created")
	}

	data, err := os.ReadFile(veriktPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "architecture:") {
		t.Errorf("verikt.yaml should contain architecture field, got:\n%s", string(data))
	}
}

func TestInit_ExistingVeriktYAML(t *testing.T) {
	tmp := t.TempDir()

	// Create an existing verikt.yaml.
	veriktPath := filepath.Join(tmp, "verikt.yaml")
	if err := os.WriteFile(veriktPath, []byte("architecture: flat\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := executeCommand(t, "init", "--path", tmp, "--no-wizard")
	if err == nil {
		t.Fatal("expected error when verikt.yaml already exists")
	}
	if !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected 'already exists' error, got: %v", err)
	}

	// With --force, it should succeed.
	_, err = executeCommand(t, "init", "--path", tmp, "--no-wizard", "--force")
	if err != nil {
		t.Fatalf("init --force should succeed: %v", err)
	}
}

// init --force replaces verikt.yaml, so the file it replaces must not stop it
// detecting the codebase. When analyze refused the broken file, init dropped
// the detection without a word and wrote the default architecture instead.
func TestInit_ForceDetectsArchitectureDespiteABrokenConfig(t *testing.T) {
	writtenArchitecture := func(t *testing.T, existing string) string {
		t.Helper()
		dir := t.TempDir()
		for name, body := range map[string]string{
			"go.mod":  "module example.com/flat\n\ngo 1.24\n",
			"main.go": "package main\n\nfunc main() {}\n",
		} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		args := []string{"init", "--path", dir, "--no-wizard"}
		if existing != "" {
			if err := os.WriteFile(filepath.Join(dir, "verikt.yaml"), []byte(existing), 0o644); err != nil {
				t.Fatal(err)
			}
			args = append(args, "--force")
		}
		if _, err := executeCommand(t, args...); err != nil {
			t.Fatalf("init: %v", err)
		}
		cfg, err := config.LoadVeriktYAML(filepath.Join(dir, "verikt.yaml"))
		if err != nil {
			t.Fatalf("init wrote a verikt.yaml that does not load: %v", err)
		}
		return cfg.Architecture
	}

	detected := writtenArchitecture(t, "")
	if detected == "hexagonal" {
		t.Fatalf("precondition: the fixture must detect something other than the hexagonal default")
	}
	if got := writtenArchitecture(t, "language: go\narchitecture: flat\nroot: apps/api\n"); got != detected {
		t.Fatalf("init --force over a broken verikt.yaml wrote architecture %q, want the detected %q", got, detected)
	}
}

// The TypeScript provider has no analyzer yet. init says so, rather than
// reporting a failure the user can do nothing about.
func TestInit_SaysDetectionIsUnavailableRatherThanFailed(t *testing.T) {
	dir := t.TempDir()
	for name, body := range map[string]string{
		"package.json":  `{"name": "app", "dependencies": {"typescript": "5.6.0"}}`,
		"tsconfig.json": `{"compilerOptions": {}}`,
		"src/index.ts":  "export const x = 1;\n",
	} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	oldStdout := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w
	_, execErr := executeCommand(t, "init", "--path", dir, "--no-wizard", "--language", "typescript")
	w.Close()
	os.Stdout = oldStdout
	out, _ := io.ReadAll(r)

	if execErr != nil {
		t.Fatalf("init: %v", execErr)
	}
	if strings.Contains(string(out), "Could not analyze") {
		t.Fatalf("init reported a failure for an analyzer that does not exist yet:\n%s", out)
	}
	if !strings.Contains(string(out), "not available for typescript") {
		t.Fatalf("init did not say detection is unavailable:\n%s", out)
	}
}

// --- Diff command tests ---

func TestDiffCleanProject(t *testing.T) {
	tmp := t.TempDir()
	svcDir := scaffoldHexagonal(t, tmp, "diff-clean")

	// Capture stdout since diff prints via fmt.Printf.
	oldStdout := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = w

	_, execErr := executeCommand(t, "diff", "--path", svcDir)

	w.Close()
	os.Stdout = oldStdout

	if execErr != nil {
		t.Fatalf("diff should pass on clean project: %v", execErr)
	}

	buf := new(bytes.Buffer)
	buf.ReadFrom(r)
	out := buf.String()

	if !strings.Contains(out, "drift score: 0.00") {
		t.Errorf("expected drift score 0.00 in output, got:\n%s", out)
	}
}

// guide writes component patterns into the agent's rules; a pattern that
// cannot match would hand every agent session a directory that does not exist.
func TestGuideRejectsAnInvalidComponentPattern(t *testing.T) {
	tmp := t.TempDir()
	chdir(t, tmp)
	yaml := "language: go\narchitecture: flat\ncomponents:\n  - name: domain\n    in: ['internal\\domain\\**']\n"
	if err := os.WriteFile(filepath.Join(tmp, "verikt.yaml"), []byte(yaml), 0o644); err != nil {
		t.Fatal(err)
	}

	_, err := executeCommand(t, "guide", "--target", "claude")
	if err == nil || !strings.Contains(err.Error(), "components[0].in[0]") {
		t.Fatalf("want guide to refuse the pattern, got %v", err)
	}
}
