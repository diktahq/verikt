package project

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"slices"
	"sort"
	"strings"
)

// Alias says where an import that is no relative path leads, for the files in Dir.
//
// Pattern and Targets may hold one "*", which stands for the same text in both, as in
// tsconfig.json. The first target that is a file of the project is meant.
type Alias struct {
	Dir     string
	Pattern string
	Targets []string
}

// addAliases collects what tsconfig.json, jsconfig.json and package.json say about
// imports. Without them `@/adapters/db` reads as an npm package, and a forbidden
// import through it passed.
//
// A file that does not parse is noted in Broken, not an error: a generator keeps
// package.json templates that are no JSON, and they must not stop the check.
func (p *Project) addAliases() {
	for _, dir := range p.Dirs {
		for _, name := range []string{"tsconfig.json", "jsconfig.json"} {
			file := path.Join(dir, name)
			c, err := readCompilerConfig(p.Root, file, nil)
			if err != nil {
				p.Broken = append(p.Broken, Broken{File: file, Why: err.Error()})
				continue
			}
			p.Aliases = append(p.Aliases, c.aliases(*p, dir)...)
		}
		found, err := packageAliases(*p, dir)
		if err != nil {
			p.Broken = append(p.Broken, Broken{File: path.Join(dir, "package.json"), Why: err.Error()})
			continue
		}
		p.Aliases = append(p.Aliases, found...)
	}
}

// compilerConfig is the part of a tsconfig.json that moves imports.
type compilerConfig struct {
	baseURL string // relative to the project, empty when not set
	paths   map[string][]string
	pathsIn string // the folder the paths are relative to
}

// readCompilerConfig reads a tsconfig.json with what it extends and refers to. seen
// holds the files on the way, for two that name each other.
func readCompilerConfig(root, file string, seen []string) (compilerConfig, error) {
	var c compilerConfig
	if file == ".." || strings.HasPrefix(file, "../") || slices.Contains(seen, file) {
		return c, nil
	}
	seen = append(seen, file)
	data, err := readRegular(root, file)
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	var raw struct {
		Extends         any
		References      []struct{ Path string }
		CompilerOptions struct {
			BaseURL *string `json:"baseUrl"`
			Paths   map[string][]string
		}
	}
	if err := json.Unmarshal(plainJSON(data), &raw); err != nil {
		return c, fmt.Errorf("%s: %w", file, err)
	}

	dir := path.Dir(file)
	var others []string
	for _, ref := range raw.References {
		others = append(others, ref.Path)
	}
	for _, other := range append(others, stringsIn(raw.Extends)...) {
		if !strings.HasPrefix(other, ".") {
			continue // a package, whose paths say nothing about this project
		}
		inherited, err := readCompilerConfig(root, configFile(root, path.Join(dir, other)), seen)
		if err != nil {
			return c, err
		}
		c.take(inherited)
	}
	if raw.CompilerOptions.BaseURL != nil {
		c.baseURL = path.Join(dir, *raw.CompilerOptions.BaseURL)
	}
	if raw.CompilerOptions.Paths != nil {
		c.paths, c.pathsIn = raw.CompilerOptions.Paths, dir
		if c.baseURL != "" {
			c.pathsIn = c.baseURL
		}
	}
	return c, nil
}

// configFile returns the file that a path in a tsconfig.json means: it may leave out
// the ending, and a folder means the tsconfig.json in it.
func configFile(root, named string) string {
	switch {
	case strings.HasSuffix(named, ".json"):
		return named
	case isFile(path.Join(root, named+".json")):
		return named + ".json"
	default:
		return path.Join(named, "tsconfig.json")
	}
}

// take overwrites what other sets.
func (c *compilerConfig) take(other compilerConfig) {
	if other.baseURL != "" {
		c.baseURL = other.baseURL
	}
	if other.paths != nil {
		c.paths, c.pathsIn = other.paths, other.pathsIn
	}
}

func (c compilerConfig) aliases(p Project, dir string) []Alias {
	var all []Alias
	for _, pattern := range sortedKeys(c.paths) {
		a := Alias{Dir: dir, Pattern: pattern}
		for _, target := range c.paths[pattern] {
			a.Targets = append(a.Targets, path.Join(c.pathsIn, target))
		}
		all = append(all, a)
	}
	if c.baseURL == "" {
		return all
	}
	// With a baseUrl, `adapters/db` means the folder there if it exists and a package
	// otherwise. So only what exists there is an alias.
	seen := map[string]bool{}
	for _, file := range p.Files {
		rest, ok := strings.CutPrefix(file, prefixOf(c.baseURL))
		if !ok {
			continue
		}
		top, _, nested := strings.Cut(rest, "/")
		if !nested {
			top = withoutExtension(top)
		}
		if seen[top] {
			continue
		}
		seen[top] = true
		target := path.Join(c.baseURL, top)
		all = append(all,
			Alias{Dir: dir, Pattern: top, Targets: []string{target}},
			Alias{Dir: dir, Pattern: top + "/*", Targets: []string{target + "/*"}})
	}
	return all
}

// packageAliases returns what the package.json in dir adds: its private imports
// (`#db`) and its own name, by which the other packages of a workspace import it.
func packageAliases(p Project, dir string) ([]Alias, error) {
	data, err := readRegular(p.Root, path.Join(dir, "package.json"))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			err = nil
		}
		return nil, err
	}
	var pkg struct {
		Name    string
		Imports map[string]any
		Exports any
		Main    any
		Module  any
		Types   any
	}
	if err := json.Unmarshal(trimBOM(data), &pkg); err != nil {
		return nil, err
	}

	var all []Alias
	for _, pattern := range sortedKeys(pkg.Imports) {
		if targets := pathsIn(dir, pkg.Imports[pattern]); len(targets) > 0 {
			all = append(all, Alias{Dir: dir, Pattern: pattern, Targets: targets})
		}
	}
	if pkg.Name == "" {
		return all, nil
	}
	exports, _ := pkg.Exports.(map[string]any)
	entry := pkg.Exports
	for _, sub := range sortedKeys(exports) {
		switch {
		case sub == ".":
			entry = exports[sub]
		case strings.HasPrefix(sub, "./"):
			all = append(all, Alias{
				Dir: ".", Pattern: pkg.Name + sub[1:], Targets: append(pathsIn(dir, exports[sub]), sources(dir, sub)...),
			})
		}
	}
	entries := pathsIn(dir, entry)
	for _, field := range []any{pkg.Types, pkg.Module, pkg.Main} {
		entries = append(entries, pathsIn(dir, field)...)
	}
	return append(all,
		Alias{Dir: ".", Pattern: pkg.Name, Targets: append(entries, append(sources(dir, "index"), dir)...)},
		Alias{Dir: ".", Pattern: pkg.Name + "/*", Targets: sources(dir, "*")}), nil
}

// sources returns where the source of a path inside a package lies: beside the
// package.json, or in src when the package.json names only what the build wrote.
func sources(dir, sub string) []string {
	return []string{path.Join(dir, "src", sub), path.Join(dir, sub)}
}

// pathsIn returns the files that an entry of package.json names, whatever the
// conditions are under which it does.
func pathsIn(dir string, entry any) []string {
	var paths []string
	for _, s := range stringsIn(entry) {
		if !strings.HasPrefix(s, "#") {
			paths = append(paths, path.Join(dir, s))
		}
	}
	return paths
}

// stringsIn returns every string in a JSON value, in a fixed order.
func stringsIn(value any) []string {
	switch v := value.(type) {
	case string:
		return []string{v}
	case []any:
		var all []string
		for _, item := range v {
			all = append(all, stringsIn(item)...)
		}
		return all
	case map[string]any:
		var all []string
		for _, key := range sortedKeys(v) {
			if !strings.HasPrefix(key, ".") {
				all = append(all, stringsIn(v[key])...)
			}
		}
		return all
	default:
		return nil
	}
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func prefixOf(dir string) string {
	if dir == "." {
		return ""
	}
	return dir + "/"
}

func withoutExtension(name string) string {
	return strings.TrimSuffix(name, path.Ext(name))
}

func trimBOM(data []byte) []byte {
	return bytes.TrimPrefix(data, []byte("\ufeff"))
}

// plainJSON turns the JSON of a tsconfig.json, which may hold comments and a comma
// before a closing bracket, into JSON without them.
func plainJSON(data []byte) []byte {
	data = trimBOM(data)
	out := make([]byte, 0, len(data))
	for i := 0; i < len(data); i++ {
		switch c := data[i]; {
		case c == '"':
			end := i + 1
			for end < len(data) && data[end] != '"' {
				if data[end] == '\\' {
					end++
				}
				end++
			}
			end = min(end+1, len(data))
			out = append(out, data[i:end]...)
			i = end - 1
		case c == '/' && i+1 < len(data) && data[i+1] == '/':
			for i < len(data) && data[i] != '\n' {
				i++
			}
			i--
		case c == '/' && i+1 < len(data) && data[i+1] == '*':
			end := bytes.Index(data[i+2:], []byte("*/"))
			if end < 0 {
				return out
			}
			i += end + 3
		case c == '}' || c == ']':
			out = append(bytes.TrimSuffix(bytes.TrimRight(out, " \t\r\n"), []byte(",")), c)
		default:
			out = append(out, c)
		}
	}
	return out
}
