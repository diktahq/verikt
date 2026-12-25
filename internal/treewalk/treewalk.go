// Package treewalk is the only place verikt lists the folders of a project.
//
// A symlink points outside the project, so what it leads to is not project code
// (INV-002). Every folder walk used to test for that itself, and eight fixes were
// for a walk that did not, or that tested after an IsDir filter no symlink passes.
// Here a symlink never reaches the caller, so there is nothing to remember.
//
// The proxy rules one-tree-walk and one-folder-listing refuse a walk of its own
// anywhere else.
package treewalk

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// Walk is filepath.WalkDir without the symlinks: fn is never called for one, and
// none is followed.
//
// The root is the folder the user named, so it is walked even when it is itself
// a symlink. filepath.WalkDir does not descend into such a root, and
// `verikt check --path link` then found no component at all.
func Walk(root string, fn fs.WalkDirFunc) error {
	start := root
	if info, err := os.Lstat(root); err == nil && info.Mode()&fs.ModeSymlink != 0 {
		start = root + string(filepath.Separator)
	}
	return filepath.WalkDir(start, func(path string, d fs.DirEntry, err error) error {
		if path == start {
			path = root
		}
		if d != nil && d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		return fn(path, d, err)
	})
}

// IsBuildOutput reports whether the folder name inside parent is where a build
// puts its output.
//
// The name alone does not say so: target, build and dist are fine names for a
// package, and skipping them by name left such a package unchecked. The build
// file beside the folder says it. The engine's walk::is_build_output is the same.
func IsBuildOutput(parent, name string) bool {
	buildFiles := map[string][]string{
		"target": {"Cargo.toml", "pom.xml"},
		"build":  {"package.json"},
		"dist":   {"package.json"},
	}[name]
	for _, file := range buildFiles {
		if info, err := os.Stat(filepath.Join(parent, file)); err == nil && info.Mode().IsRegular() {
			return true
		}
	}
	return false
}

// ReadDir lists the folder rel inside root, which may be ".".
//
// Symlinks are not among the entries. Their names come back apart, so that a
// caller for which a missing file matters can say so. A symlink on the way from
// root to rel is an error; root itself is the folder the user named.
func ReadDir(root, rel string) (entries []fs.DirEntry, links []string, err error) {
	dir := root
	for _, part := range strings.Split(filepath.ToSlash(filepath.Clean(rel)), "/") {
		if part == "." {
			continue
		}
		dir = filepath.Join(dir, part)
		info, err := os.Lstat(dir)
		if err != nil {
			return nil, nil, err
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return nil, nil, fmt.Errorf("%s is a symlink, and verikt reads nothing outside the project", dir)
		}
	}
	all, err := os.ReadDir(dir)
	if err != nil {
		return nil, nil, err
	}
	for _, e := range all {
		if e.Type()&fs.ModeSymlink != 0 {
			links = append(links, e.Name())
			continue
		}
		entries = append(entries, e)
	}
	return entries, links, nil
}
