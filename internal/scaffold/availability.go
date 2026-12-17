package scaffold

import (
	"io/fs"
	"slices"
)

// Unavailable reports whether vars set a variable that capName lists choices
// for to a value outside them. Composing capName with those vars would be
// refused (see enforceChoices), so it should not be offered.
func Unavailable(templateFS fs.FS, capName string, vars map[string]string) (bool, error) {
	cm, err := readSuggestionManifest(templateFS, capName)
	if err != nil || cm == nil {
		return false, err
	}
	for _, v := range cm.Variables {
		value, set := vars[v.Name]
		if set && len(v.Choices) > 0 && !slices.Contains(v.Choices, value) {
			return true, nil
		}
	}
	return false, nil
}

// AvailableSuggestions drops the suggestions vars rule out.
func AvailableSuggestions(templateFS fs.FS, suggestions []Suggestion, vars map[string]string) ([]Suggestion, error) {
	kept := make([]Suggestion, 0, len(suggestions))
	for _, s := range suggestions {
		out, err := Unavailable(templateFS, s.Capability, vars)
		if err != nil {
			return nil, err
		}
		if !out {
			kept = append(kept, s)
		}
	}
	return kept, nil
}

// AvailableWarnings drops a warning when vars rule out every capability it
// asks the user to add: advice the user cannot follow is noise.
func AvailableWarnings(templateFS fs.FS, warnings []CapabilityWarning, vars map[string]string) ([]CapabilityWarning, error) {
	kept := make([]CapabilityWarning, 0, len(warnings))
	for _, w := range warnings {
		followable := len(w.Missing) == 0
		for _, m := range w.Missing {
			out, err := Unavailable(templateFS, m, vars)
			if err != nil {
				return nil, err
			}
			if !out {
				followable = true
				break
			}
		}
		if followable {
			kept = append(kept, w)
		}
	}
	return kept, nil
}
