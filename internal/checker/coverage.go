package checker

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/diktahq/verikt/internal/config"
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
// checker lists the source files itself and holds the engine to that list.
//
// A file that cannot be read is left to detectUnreadablePaths, which names the
// cause.
func detectNotAnalysed(cfg *config.VeriktConfig, projectPath string, looked []coverage) []Violation {
	var violations []Violation
	for _, file := range scanProject(cfg, projectPath).files {
		var missedBy []string
		for _, c := range looked {
			if c.files != nil && !c.files[file] {
				missedBy = append(missedBy, c.analysis)
			}
		}
		if len(missedBy) == 0 || checkReadable(filepath.Join(projectPath, file)) != nil {
			continue
		}
		violations = append(violations, Violation{
			Category: "architecture",
			File:     file,
			Message:  fmt.Sprintf("%s was not checked for %s: the engine skipped it", file, strings.Join(missedBy, ", ")),
			Rule:     "not_analysed",
			Severity: "error",
		})
	}
	return violations
}
