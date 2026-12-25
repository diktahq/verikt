// Package project says what verikt looks at in a project: which files, under which
// module path, and where a TypeScript import leads.
//
// It is the only place that decides it. Go and the Rust engine used to walk the
// project each with their own list of folders to skip, and a file that one of them
// left out passed the check. The engine now gets this list and walks nothing.
package project

import (
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"strings"

	"github.com/diktahq/verikt/internal/treewalk"
)

// Project is a project before any of its code is read. Paths are relative to Root,
// with forward slashes.
type Project struct {
	Root     string
	Language string
	// Dirs holds every folder that can hold source, parents first.
	Dirs []string
	// Files holds what the engine reads.
	Files []string
	// Links holds the source files that are symlinks. They are not read (INV-002).
	Links []string
	// Module is the path in go.mod, empty without one.
	Module string
	// Aliases say where a TypeScript import that is no relative path leads.
	Aliases []Alias
	// Broken holds the files that say where imports lead and do not parse.
	Broken []Broken
}

// Broken is a file that verikt needs and cannot read.
type Broken struct {
	File string
	Why  string
}

// Open lists the source of the project in root. An unreadable folder is left out:
// the checker reports it.
func Open(root, language string) (Project, error) {
	p := Project{Root: root, Language: language}
	err := treewalk.Walk(root, func(dir string, d fs.DirEntry, err error) error {
		if err != nil {
			return skipUnreadable(root, dir, err)
		}
		if !d.IsDir() {
			return nil
		}
		rel := relative(root, dir)
		if rel != "." && p.skipsDir(dir) {
			return filepath.SkipDir
		}
		entries, links, err := treewalk.ReadDir(dir, ".")
		if err != nil {
			return skipUnreadable(root, dir, err)
		}
		p.Dirs = append(p.Dirs, rel)
		for _, e := range entries {
			if !e.IsDir() && IsSource(language, e.Name()) {
				p.Files = append(p.Files, path.Join(rel, e.Name()))
			}
		}
		for _, name := range links {
			if IsSource(language, name) {
				p.Links = append(p.Links, path.Join(rel, name))
			}
		}
		return nil
	})
	if err != nil {
		return Project{}, fmt.Errorf("list the project: %w", err)
	}

	if IsTypeScript(language) {
		p.addAliases()
	} else {
		p.Module, err = ModulePath(root)
	}
	return p, err
}

// skipsDir reports whether a folder below the project holds no code of it.
//
// A folder with its own go.mod is a different module, and its packages belong to
// that module's import path, not this one.
func (p Project) skipsDir(dir string) bool {
	return p.leavesOutDir(dir) || IsThirdParty(p.Root, dir) || isFile(filepath.Join(dir, "go.mod"))
}

// leavesOutDir reports whether a folder is hidden or holds tests, fixtures or what a
// build wrote.
func (p Project) leavesOutDir(dir string) bool {
	name := filepath.Base(dir)
	if strings.HasPrefix(name, ".") || name == "testdata" {
		return true
	}
	return IsTypeScript(p.Language) &&
		(name == "__tests__" || name == "__mocks__" || treewalk.IsBuildOutput(filepath.Dir(dir), name))
}

// LeavesOut reports whether a path is code of the project that verikt does not read on
// purpose: a test, a fixture, something hidden or what a build wrote. The path need not
// exist, because code can import what the build has yet to write.
func (p Project) LeavesOut(rel string) bool {
	if !filepath.IsLocal(filepath.FromSlash(rel)) {
		return false
	}
	left := IsTypeScript(p.Language) && isTest(p.Language, strings.TrimSuffix(rel, sourceExtension(p.Language, rel)))
	for dir := rel; dir != "."; dir = path.Dir(dir) {
		abs := filepath.Join(p.Root, filepath.FromSlash(dir))
		if IsThirdParty(p.Root, abs) || isFile(filepath.Join(abs, "go.mod")) {
			return false
		}
		left = left || p.leavesOutDir(abs)
	}
	return left
}

// IsThirdParty reports whether a folder holds the packages of others.
//
// A folder named vendor is that only where a tool puts one. Anywhere else it is a
// package like any other, such as one about suppliers, and Go builds it.
func IsThirdParty(root, dir string) bool {
	switch filepath.Base(dir) {
	case "node_modules":
		return true
	case "vendor":
		parent := filepath.Dir(dir)
		return filepath.Clean(parent) == filepath.Clean(root) ||
			isFile(filepath.Join(parent, "go.mod")) ||
			isFile(filepath.Join(parent, "composer.json")) ||
			isFile(filepath.Join(dir, "modules.txt"))
	default:
		return false
	}
}

// Without returns the project without the paths that excluded holds for. A folder
// that is excluded takes what is below it along.
func (p Project) Without(excluded func(rel string) bool) Project {
	gone := map[string]bool{}
	keep := func(paths []string) []string {
		var kept []string
		for _, rel := range paths {
			if gone[path.Dir(rel)] && rel != "." || excluded(rel) {
				gone[rel] = true
				continue
			}
			kept = append(kept, rel)
		}
		return kept
	}
	p.Dirs = keep(p.Dirs)
	p.Files = keep(p.Files)
	p.Links = keep(p.Links)
	return p
}

// SourceDirs returns the folders that hold a source file, parents first.
func (p Project) SourceDirs() []string {
	seen := map[string]bool{}
	var dirs []string
	for _, file := range p.Files {
		if dir := path.Dir(file); !seen[dir] {
			seen[dir] = true
			dirs = append(dirs, dir)
		}
	}
	return dirs
}

// TextFiles lists every file that a text rule may read, whatever its language.
//
// Go does not build what lies in a folder whose name starts with an underscore. Next.js
// keeps components in such folders, so only the Go files there are left out.
func TextFiles(root string) (Project, error) {
	p := Project{Root: root}
	unbuilt := map[string]bool{}
	err := treewalk.Walk(root, func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			return skipUnreadable(root, file, err)
		}
		rel := relative(root, file)
		if d.IsDir() {
			name := d.Name()
			if rel == "." {
				return nil
			}
			if strings.HasPrefix(name, ".") || name == "testdata" || IsThirdParty(root, file) ||
				name == "target" && treewalk.IsBuildOutput(filepath.Dir(file), name) {
				return filepath.SkipDir
			}
			unbuilt[rel] = strings.HasPrefix(name, "_") || unbuilt[path.Dir(rel)]
			return nil
		}
		if strings.HasSuffix(rel, ".go") && unbuilt[path.Dir(rel)] {
			return nil
		}
		p.Files = append(p.Files, rel)
		return nil
	})
	if err != nil {
		return Project{}, fmt.Errorf("list the project: %w", err)
	}
	return p, nil
}

// Only returns the project with those of its files that files names.
func (p Project) Only(files []string) Project {
	named := make(map[string]bool, len(files))
	for _, f := range files {
		named[f] = true
	}
	var kept []string
	for _, f := range p.Files {
		if named[f] {
			kept = append(kept, f)
		}
	}
	p.Files = kept
	return p
}

// skipUnreadable leaves out a folder that cannot be read. When that is the project
// itself there is nothing to check, which must not pass for a project without code.
func skipUnreadable(root, dir string, err error) error {
	if dir == root {
		return err
	}
	return filepath.SkipDir
}

func relative(root, file string) string {
	rel, err := filepath.Rel(root, file)
	if err != nil {
		return filepath.ToSlash(file)
	}
	return filepath.ToSlash(rel)
}
