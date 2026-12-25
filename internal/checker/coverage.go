package checker

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/diktahq/verikt/internal/project"
)

// Analysis is what one engine analysis found, and what it looked at.
//
// The zero value says that it looked at nothing, so a client that forgets to say
// what it analysed fails the check instead of passing it.
type Analysis[T any] struct {
	Findings []T
	// FilesAnalysed names the source files the engine was done with, relative to
	// the project. Generated files that it read and left out are among them.
	FilesAnalysed []string
	// Imports holds what the files import from the project itself.
	Imports []Import
	// NotNeeded says that the configuration asks nothing of this analysis.
	NotNeeded bool
}

// coverage is what one analysis looked at. files is nil when it was not needed.
type coverage struct {
	analysis string
	files    map[string]bool
}

func covered[T any](analysis string, a Analysis[T]) coverage {
	if a.NotNeeded {
		return coverage{analysis: analysis}
	}
	files := make(map[string]bool, len(a.FilesAnalysed))
	for _, f := range a.FilesAnalysed {
		files[f] = true
	}
	return coverage{analysis: analysis, files: files}
}

// detectNotAnalysed reports every source file of the project that an analysis did
// not look at.
//
// No findings means two things: nothing is wrong, or nobody looked. The engine
// used to answer both the same way, and a folder that it skipped, a file that it
// could not read and a walk that ended early each passed the check. So the
// checker holds the engine to the list of files it was given.
//
// A file that cannot be read is left to detectUnreadablePaths, which names the
// cause.
func detectNotAnalysed(p project.Project, looked []coverage) []Violation {
	violations := make([]Violation, 0, len(p.Links))
	for _, link := range p.Links {
		violations = append(violations, unanalysed(link,
			"%s was not checked: it is a symlink, and verikt reads nothing outside the project", link))
	}
	for _, broken := range p.Broken {
		v := unanalysed(broken.File,
			"%s does not parse, so verikt does not know where the imports it describes lead: %s", broken.File, broken.Why)
		v.Severity = "warning"
		violations = append(violations, v)
	}
	for _, file := range p.Files {
		var missedBy []string
		for _, c := range looked {
			if c.files != nil && !c.files[file] {
				missedBy = append(missedBy, c.analysis)
			}
		}
		if len(missedBy) == 0 || checkReadable(filepath.Join(p.Root, file)) != nil {
			continue
		}
		violations = append(violations, unanalysed(file,
			"%s was not checked for %s: the engine skipped it", file, strings.Join(missedBy, ", ")))
	}
	return violations
}

func unanalysed(file, message string, args ...any) Violation {
	return Violation{
		Category: "architecture",
		File:     file,
		Message:  fmt.Sprintf(message, args...),
		Rule:     "not_analysed",
		Severity: "error",
	}
}
