package rules

import (
	"slices"

	"github.com/diktahq/verikt/internal/pathglob"
)

// ExpandScope returns those of files that a scope pattern matches and no exclude
// pattern does.
func ExpandScope(scope, exclude, files []string) []string {
	var matched []string
	for _, file := range files {
		if pathglob.MatchAny(file, scope) && !pathglob.MatchAny(file, exclude) {
			matched = append(matched, file)
		}
	}
	slices.Sort(matched)
	return matched
}
