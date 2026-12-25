package project

import (
	"path"
	"slices"
	"strings"
)

// Languages that verikt checks, as verikt.yaml names them.
const (
	Go         = "go"
	TypeScript = "typescript"
)

// Language returns the language that a verikt.yaml means, and whether verikt checks
// it. JavaScript is checked as TypeScript is.
//
// Each reader of the key used to compare it in its own way, and with
// `language: TypeScript` one half of a check took the project for Go.
func Language(name string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "go", "golang":
		return Go, true
	case "typescript", "ts", "javascript", "js":
		return TypeScript, true
	default:
		return name, false
	}
}

// IsTypeScript reports whether a project in this language is checked as TypeScript.
func IsTypeScript(language string) bool {
	l, _ := Language(language)
	return l == TypeScript
}

// Extensions returns the endings of the files that hold code of a language. A .js
// file imports as well as a .ts one does, and a component file does in its script.
func Extensions(language string) []string {
	if IsTypeScript(language) {
		return []string{".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs", ".vue", ".svelte", ".astro"}
	}
	return []string{".go"}
}

// IsSource reports whether a file of this name holds code to check. Test files do
// not: a test reaches across layers to set up what it tests (INV-004). Neither does
// a file whose whole name is the ending, such as ".ts": it is a hidden file.
func IsSource(language, name string) bool {
	base := path.Base(name)
	ext := sourceExtension(language, base)
	stem := strings.TrimSuffix(base, ext)
	return ext != "" && stem != "" && !isTest(language, stem)
}

// sourceExtension returns the ending of the name if it is one of a source file.
func sourceExtension(language, name string) string {
	if ext := path.Ext(name); slices.Contains(Extensions(language), ext) {
		return ext
	}
	return ""
}

func isTest(language, stem string) bool {
	if IsTypeScript(language) {
		return strings.HasSuffix(stem, ".test") || strings.HasSuffix(stem, ".spec")
	}
	return strings.HasSuffix(stem, "_test")
}
