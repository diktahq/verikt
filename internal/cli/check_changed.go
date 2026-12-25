package cli

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"

	"golang.org/x/text/unicode/norm"
)

// changedFiles is what --diff or --staged narrows a check to.
type changedFiles struct {
	files map[string]bool
	dirs  map[string]bool
}

func newChangedFiles(files []string) changedFiles {
	c := changedFiles{files: map[string]bool{}, dirs: map[string]bool{}}
	for _, file := range files {
		file = norm.NFC.String(file)
		c.files[file] = true
		for dir := path.Dir(file); !c.dirs[dir]; dir = path.Dir(dir) {
			c.dirs[dir] = true
		}
	}
	return c
}

// touches reports whether a finding is about something that changed.
//
// A finding can name a folder, such as a package that no component holds, and a file
// that changed in it makes it one of this change. One that names nothing, such as a
// component without code, is about the whole project, and is always kept: a deletion
// causes it, and the deleted file cannot carry it. Dropping these let `--diff main`
// pass where the check of the whole project failed.
//
// Names are compared in one spelling of Unicode, because git and the disk of a Mac
// can write the same letter in two ways.
func (c changedFiles) touches(finding string) bool {
	if finding == "" {
		return true
	}
	finding = norm.NFC.String(finding)
	if c.files[finding] || c.dirs[strings.TrimSuffix(finding, "/")] {
		return true
	}
	// Git names a submodule and not the files in it.
	for dir := path.Dir(finding); dir != "." && dir != "/"; dir = path.Dir(dir) {
		if c.files[dir] {
			return true
		}
	}
	return false
}

// touching returns the findings that are about something that changed.
func touching[F any](c changedFiles, findings []F, file func(F) string) []F {
	var kept []F
	for _, f := range findings {
		if c.touches(file(f)) {
			kept = append(kept, f)
		}
	}
	return kept
}

// stagedProject returns a folder that holds the project as it is staged, and a
// function that removes it.
//
// A commit takes what is staged. With a file staged and then changed again, --staged
// read the version on disk: the violation in the commit passed, or a finding failed a
// commit that does not hold it. When the two are the same, the project itself is
// returned. verikt.yaml and the rules are read from the project either way, because
// they say what to check and are not what is checked.
func stagedProject(projectPath string) (dir string, remove func(), err error) {
	remove = func() {}
	unstaged, err := gitPaths(projectPath, "diff", "--relative", "--name-only")
	if err != nil {
		return "", remove, err
	}
	untracked, err := gitPaths(projectPath, "ls-files", "--others", "--exclude-standard")
	if err != nil {
		return "", remove, err
	}
	if len(unstaged)+len(untracked) == 0 {
		return projectPath, remove, nil
	}

	prefix, err := git(projectPath, "rev-parse", "--show-prefix")
	if err != nil {
		return "", remove, err
	}
	copied, err := os.MkdirTemp("", "verikt-staged-")
	if err != nil {
		return "", remove, fmt.Errorf("make room for the staged files: %w", err)
	}
	remove = func() { _ = os.RemoveAll(copied) }
	if _, err := git(projectPath, "checkout-index", "--all", "--prefix="+copied+string(filepath.Separator)); err != nil {
		remove()
		return "", func() {}, err
	}
	dir = filepath.Join(copied, filepath.FromSlash(strings.TrimSpace(prefix)))
	return dir, remove, os.MkdirAll(dir, 0o750)
}

// git runs a git command in dir and returns what it prints.
func git(dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(context.Background(), "git", args...) //nolint:gosec // G204: fixed git subcommands
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return string(out), nil
}
