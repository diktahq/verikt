package config

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// strictDecodeHome is the one file that may build a yaml.Decoder: the one that
// sets KnownFields(true) on it. Everything else goes through config.StrictDecode,
// so there is one place to get it right.
const strictDecodeHome = "internal/config/verikt_yaml.go"

// selfDecodingTypes lists the UnmarshalYAML methods in production code, each
// with how it checks its own keys. node.Decode does not inherit the decoder's
// KnownFields, so every such method is a place an unknown key can slip through;
// a new one fails the guard until a reviewer has read it and listed it here.
var selfDecodingTypes = map[string]string{
	"internal/scaffold/wizard.go:FlexOption": "walks the mapping itself and accepts only label and value",
}

// TestEveryYAMLDecodeRejectsUnknownKeys is the guard for the rule that a key the
// schema does not define is never silently discarded (INV-007).
//
// It reads the syntax tree, not the text, so it holds against an aliased or dot
// import, a different YAML package, `Unmarshal` taken as a function value, and
// a comment that happens to mention KnownFields.
//
// This exists because the same defect was found four times in one audit, in four
// different schemas, and each instance read as configuration and behaved as
// nothing:
//
//   - verikt.yaml carried `root: apps/api` and `custom_rules:`. Neither exists.
//     That project's Go module lives under apps/api, so verikt analysed the
//     repository root, walked no Go files, reported no anti-patterns on a real
//     service and exited 0.
//   - A proxy rule carried `must_not_contain:` where the schema says
//     `must-not-contain:`. The rule loaded as valid and then flagged, at error
//     severity, the very line its author wrote the key to exclude.
//   - Architecture manifests declared a `components:` block that
//     scaffold.Manifest had no field for, so three of four Go architectures
//     scaffolded projects that failed their own first `verikt check`.
//   - The reference page documented `rules.max_function_lines` and four other
//     keys verikt never read.
//
// Fixing them one at a time leaves the fifth. This test is what makes the class
// unrepresentable.
func TestEveryYAMLDecodeRejectsUnknownKeys(t *testing.T) {
	root := moduleRoot(t)
	files := productionGoFiles(t, root)

	offenders := make([]string, 0, len(files))
	for _, path := range files {
		src, err := os.ReadFile(filepath.Join(root, path))
		require.NoError(t, err)
		offenders = append(offenders, lenientYAMLDecodes(t, path, src)...)
	}

	require.Empty(t, offenders,
		"every YAML decode in production code must reject unknown keys:\n%s",
		strings.Join(offenders, "\n"))
}

// The guard has to catch what it is for. Each source here is a lenient decode
// a line-matching guard let through.
func TestYAMLStrictnessGuardCatchesEvasions(t *testing.T) {
	for name, src := range map[string]string{
		"aliased import":                       "package p\nimport y \"go.yaml.in/yaml/v3\"\nfunc f(b []byte, v any) error { return y.Unmarshal(b, v) }\n",
		"other yaml package":                   "package p\nimport \"gopkg.in/yaml.v3\"\nfunc f(b []byte, v any) error { return yaml.Unmarshal(b, v) }\n",
		"function value":                       "package p\nimport \"go.yaml.in/yaml/v3\"\nvar decode = yaml.Unmarshal\n",
		"dot import":                           "package p\nimport . \"go.yaml.in/yaml/v3\"\nfunc f(b []byte, v any) error { return Unmarshal(b, v) }\n",
		"decoder elsewhere":                    "package p\nimport (\"io\"; \"go.yaml.in/yaml/v3\")\n// KnownFields(true)\nfunc f(r io.Reader, v any) error { return yaml.NewDecoder(r).Decode(v) }\n",
		"unlisted UnmarshalYAML":               "package p\nimport \"go.yaml.in/yaml/v3\"\ntype T struct{}\nfunc (t *T) UnmarshalYAML(n *yaml.Node) error { var m map[string]any; return n.Decode(&m) }\n",
		"UnmarshalYAML without a yaml import":  "package p\ntype T struct{}\nfunc (t *T) UnmarshalYAML(unmarshal func(any) error) error { var m map[string]any; return unmarshal(&m) }\n",
		"strict into a Node, then Node.Decode": "package p\nimport (\"go.yaml.in/yaml/v3\"; \"x/config\")\nfunc f(b []byte, v any) error { var n yaml.Node; if err := config.StrictDecode(b, &n); err != nil { return err }; return n.Decode(v) }\n",
		"a yml import path":                    "package p\nimport y \"example.com/goyml\"\nfunc f(b []byte, v any) error { return y.Load(b, v) }\n",
	} {
		t.Run(name, func(t *testing.T) {
			assert.NotEmpty(t, lenientYAMLDecodes(t, "internal/p/p.go", []byte(src)))
		})
	}
	assert.Empty(t, lenientYAMLDecodes(t, "internal/p/p.go",
		[]byte("package p\n// yaml.Unmarshal( in a comment is not a call\nfunc f() {}\n")))

	home := func(body string) []string {
		return lenientYAMLDecodes(t, strictDecodeHome, []byte("package config\nimport (\"bytes\"; \"go.yaml.in/yaml/v3\")\n"+body))
	}
	assert.NotEmpty(t, home("func other(b []byte, v any) error { return yaml.NewDecoder(bytes.NewReader(b)).Decode(v) }\n"),
		"a second decoder in StrictDecode's own file")
	assert.NotEmpty(t, home("func StrictDecode(b []byte, v any) error { d := yaml.NewDecoder(bytes.NewReader(b)); return d.Decode(v) }\n"),
		"StrictDecode without KnownFields(true)")
	assert.Empty(t, home("func StrictDecode(b []byte, v any) error { d := yaml.NewDecoder(bytes.NewReader(b)); d.KnownFields(true); return d.Decode(v) }\n"))
}

// TestYAMLStrictnessGuardActuallyScans keeps the guard above from passing
// vacuously. A path filter that stops matching, or a walk that finds nothing,
// would report success over an empty set — which is the shape of failure this
// whole invariant is about.
func TestYAMLStrictnessGuardActuallyScans(t *testing.T) {
	root := moduleRoot(t)
	files := productionGoFiles(t, root)

	require.NotEmpty(t, files, "the walk found no production Go files")
	require.Greater(t, len(files), 50, "the walk found implausibly few files: %d", len(files))

	// Since every decode goes through StrictDecode, few files import YAML. What
	// proves the walk reaches the decode sites is finding StrictDecode's home and
	// its callers: verikt.yaml, proxy rules, and the five scaffold schemas.
	var home bool
	var callers int
	for _, path := range files {
		src, err := os.ReadFile(filepath.Join(root, path))
		require.NoError(t, err)
		file, err := parser.ParseFile(token.NewFileSet(), path, src, 0)
		require.NoError(t, err)
		if path == strictDecodeHome && len(yamlImportNames(file)) > 0 {
			home = true
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				if fn, ok := call.Fun.(*ast.SelectorExpr); ok && fn.Sel.Name == "StrictDecode" {
					callers++
				} else if fn, ok := call.Fun.(*ast.Ident); ok && fn.Name == "StrictDecode" {
					callers++
				}
			}
			return true
		})
	}
	require.True(t, home, "the walk did not reach %s", strictDecodeHome)
	require.GreaterOrEqual(t, callers, 7, "found %d StrictDecode calls; the guard is not reaching the decode sites", callers)
}

// yamlImporters are the production files that may import a YAML package, with
// why. Anywhere else, the import is the defect: any decode built from it, be it
// Unmarshal, a Decoder, or a yaml.Node decoded after the fact, skips KnownFields.
var yamlImporters = map[string]string{
	strictDecodeHome:              "StrictDecode itself, and SaveVeriktYAML's yaml.Marshal",
	"internal/scaffold/wizard.go": "FlexOption reads the yaml.Node it is handed (see selfDecodingTypes)",
}

// lenientYAMLDecodes returns the places in one Go source that could decode YAML
// without rejecting an unknown key.
func lenientYAMLDecodes(t *testing.T, path string, src []byte) []string {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, path, src, 0)
	require.NoError(t, err, path)

	var offenders []string
	report := func(pos token.Pos, why string) {
		offenders = append(offenders, formatOffender(path, fset.Position(pos).Line, why))
	}

	names := yamlImportNames(file)
	if _, listed := yamlImporters[path]; len(names) > 0 && !listed {
		report(file.Imports[0].Pos(), "imports a YAML package; decode through config.StrictDecode")
	}
	if names["."] {
		report(file.Package, "dot-imports a YAML package; its Unmarshal cannot be told apart from anything else")
	}

	for _, decl := range file.Decls {
		fn, _ := decl.(*ast.FuncDecl)
		if fn != nil && fn.Name.Name == "UnmarshalYAML" && fn.Recv != nil {
			if _, ok := selfDecodingTypes[path+":"+receiverTypeName(fn.Recv)]; !ok {
				report(fn.Pos(), "UnmarshalYAML bypasses KnownFields; check the keys by hand and list it in selfDecodingTypes")
			}
		}
		inStrictDecode := path == strictDecodeHome && fn != nil && fn.Recv == nil && fn.Name.Name == "StrictDecode"
		ast.Inspect(decl, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); ok && names[pkg.Name] {
				switch {
				case sel.Sel.Name == "Unmarshal":
					report(sel.Pos(), "yaml.Unmarshal cannot reject an unknown key; use config.StrictDecode")
				case sel.Sel.Name == "NewDecoder" && !inStrictDecode:
					report(sel.Pos(), "builds a yaml.Decoder outside StrictDecode; use config.StrictDecode")
				case sel.Sel.Name == "NewDecoder" && !callsKnownFieldsTrue(fn):
					report(sel.Pos(), "StrictDecode's decoder does not call KnownFields(true)")
				}
			}
			return true
		})
	}
	return offenders
}

// callsKnownFieldsTrue reports whether fn calls KnownFields(true) on something.
func callsKnownFieldsTrue(fn *ast.FuncDecl) bool {
	found := false
	ast.Inspect(fn, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok || len(call.Args) != 1 {
			return true
		}
		sel, ok := call.Fun.(*ast.SelectorExpr)
		arg, isIdent := call.Args[0].(*ast.Ident)
		if ok && isIdent && sel.Sel.Name == "KnownFields" && arg.Name == "true" {
			found = true
		}
		return !found
	})
	return found
}

// yamlImportNames returns the local names a file gives YAML packages: the alias
// when there is one, otherwise "yaml". Any import path mentioning yaml or yml
// counts; the guard only needs to know one is there.
func yamlImportNames(file *ast.File) map[string]bool {
	names := map[string]bool{}
	for _, imp := range file.Imports {
		importPath, err := strconv.Unquote(imp.Path.Value)
		if err != nil || (!strings.Contains(importPath, "yaml") && !strings.Contains(importPath, "yml")) {
			continue
		}
		if imp.Name != nil {
			names[imp.Name.Name] = true
		} else {
			names["yaml"] = true
		}
	}
	return names
}

func receiverTypeName(recv *ast.FieldList) string {
	expr := recv.List[0].Type
	if star, ok := expr.(*ast.StarExpr); ok {
		expr = star.X
	}
	if ident, ok := expr.(*ast.Ident); ok {
		return ident.Name
	}
	return "?"
}

func formatOffender(path string, line int, why string) string {
	return "  " + path + ":" + itoa(line) + " — " + why
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var digits []byte
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	return string(digits)
}

// productionGoFiles returns the module-relative paths of Go files that ship as
// verikt's own implementation.
//
// Excluded, and why each is not verikt's code to hold to this rule:
//   - _test.go — a fixture loader reading a hand-written document may be lenient.
//   - testdata/ — fixtures, deliberately including malformed ones.
//   - experiments/ — scaffolded output from experiment runs, not verikt's source.
//   - website/, engine/ — not Go, or not this module.
func productionGoFiles(t *testing.T, root string) []string {
	t.Helper()

	var files []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			name := d.Name()
			if path != root && (strings.HasPrefix(name, ".") ||
				name == "testdata" || name == "experiments" ||
				name == "website" || name == "engine" ||
				name == "vendor" || name == "node_modules") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), ".go") || strings.HasSuffix(d.Name(), "_test.go") {
			return nil
		}
		rel, relErr := filepath.Rel(root, path)
		if relErr != nil {
			return relErr
		}
		files = append(files, filepath.ToSlash(rel))
		return nil
	})
	require.NoError(t, err, "walking the module for Go files")
	return files
}

// moduleRoot walks up from the test's working directory to the module root.
func moduleRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	require.NoError(t, err)
	for {
		if _, statErr := os.Stat(filepath.Join(dir, "go.mod")); statErr == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		require.NotEqual(t, parent, dir, "go.mod not found above the test directory")
		dir = parent
	}
}
