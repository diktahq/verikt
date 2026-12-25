package project

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"golang.org/x/mod/modfile"
)

// ModulePath returns the module path in the go.mod of root, or "" without a go.mod.
//
// The dependency rules compare every import with it. A go.mod that names no module
// that verikt can read is an error: no import would be the project's own, and every
// rule would pass.
func ModulePath(root string) (string, error) {
	data, err := readRegular(root, "go.mod")
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	parsed, err := modfile.ParseLax("go.mod", data, nil)
	if err != nil {
		return "", fmt.Errorf("read the module path: %w", err)
	}
	if parsed.Module == nil || parsed.Module.Mod.Path == "" {
		return "", errors.New("go.mod names no module, so verikt cannot tell which imports are the project's own")
	}
	return parsed.Module.Mod.Path, nil
}

// readRegular reads a file of the project that is no symlink (INV-002).
func readRegular(root, rel string) ([]byte, error) {
	file := filepath.Join(root, filepath.FromSlash(rel))
	info, err := os.Lstat(file)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is no regular file, and verikt reads nothing outside the project", rel)
	}
	return os.ReadFile(file)
}

func isFile(file string) bool {
	info, err := os.Lstat(file)
	return err == nil && info.Mode().IsRegular()
}
