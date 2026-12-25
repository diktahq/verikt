package checker

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/diktahq/verikt/internal/config"
	"github.com/diktahq/verikt/internal/project"
)

// Import is one import that a file makes of the project's own code.
type Import struct {
	File string
	// Target is the package or, in TypeScript, the file it leads to, relative to the
	// project.
	Target string
	// Unresolved is true when nothing in the project says where the import leads.
	// Target is then the import as written.
	Unresolved bool
}

// detectImportsOutOfReach reports the imports of a component that lead to code which
// no rule covers. A component could reach a forbidden one through such code, and the
// check passed.
func detectImportsOutOfReach(cfg *config.VeriktConfig, p project.Project, imports []Import) []Violation {
	known := make(map[string]bool, len(p.Files))
	for _, file := range p.Files {
		known[file] = true
	}
	for _, dir := range p.SourceDirs() {
		known[dir] = true
	}
	linked := make(map[string]bool, len(p.Links))
	for _, link := range p.Links {
		linked[link] = true
	}

	var violations []Violation
	unresolved := map[string][]Import{}
	seen := map[Import]bool{}
	for _, i := range imports {
		from := i.File
		if !project.IsTypeScript(p.Language) {
			from = path.Dir(i.File)
		}
		if seen[i] || isExcluded(i.File, cfg.Check.Exclude) || componentOf(cfg, from) == nil {
			continue
		}
		seen[i] = true
		if i.Unresolved {
			alias, _, _ := strings.Cut(i.Target, "/")
			unresolved[alias] = append(unresolved[alias], i)
			continue
		}
		if isExcluded(i.Target, cfg.Check.Exclude) {
			continue
		}
		switch {
		case known[i.Target]:
			// A Go package that no component holds is an orphan, reported once for itself.
			if project.IsTypeScript(p.Language) && componentOf(cfg, i.Target) == nil {
				violations = append(violations, outOfReach(i, "no component in verikt.yaml holds it"))
			}
		case p.LeavesOut(i.Target):
			violations = append(violations, outOfReach(i, "verikt reads no tests, fixtures, hidden folders or build output"))
		case !linked[i.Target] && throughLink(p.Root, i.Target):
			violations = append(violations, outOfReach(i, "it lies behind a symlink, and verikt follows none"))
		}
	}
	return append(violations, unresolvedAliases(unresolved)...)
}

func outOfReach(i Import, why string) Violation {
	return Violation{
		Category: "dependency",
		File:     i.File,
		Message:  fmt.Sprintf("%s imports %s, which no rule covers: %s", i.File, i.Target, why),
		Rule:     "unchecked_import",
		Severity: "error",
	}
}

// unresolvedAliases reports each alias once. It is a warning: the alias may lead to a
// place that the component may use.
func unresolvedAliases(byAlias map[string][]Import) []Violation {
	aliases := make([]string, 0, len(byAlias))
	for alias := range byAlias {
		aliases = append(aliases, alias)
	}
	sort.Strings(aliases)

	violations := make([]Violation, 0, len(aliases))
	for _, alias := range aliases {
		first := byAlias[alias][0]
		violations = append(violations, Violation{
			Category: "dependency",
			Message: fmt.Sprintf("%d imports start with %q, such as %q in %s, and no rule covers them: say where it leads under paths in tsconfig.json or jsconfig.json",
				len(byAlias[alias]), alias+"/", first.Target, first.File),
			Rule:     "unchecked_import",
			Severity: "warning",
		})
	}
	return violations
}

// throughLink reports whether a symlink lies on the way from root to a path.
func throughLink(root, rel string) bool {
	at := root
	for _, part := range strings.Split(rel, "/") {
		at = filepath.Join(at, part)
		info, err := os.Lstat(at)
		if err != nil {
			return false
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return true
		}
	}
	return false
}
