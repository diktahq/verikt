package rules

import "github.com/diktahq/verikt/internal/project"

// filesIn lists the files of dir, or those of them that allowed names.
func filesIn(dir string, allowed []string) (project.Project, error) {
	p, err := project.TextFiles(dir)
	if len(allowed) > 0 {
		p = p.Only(allowed)
	}
	return p, err
}

func expandIn(scope, exclude []string, dir string, allowed []string) ([]string, error) {
	p, err := filesIn(dir, allowed)
	return ExpandScope(scope, exclude, p.Files), err
}

func runGrepIn(rule Rule, dir string, allowed []string) ([]RuleViolation, error) {
	p, err := filesIn(dir, allowed)
	if err != nil {
		return nil, err
	}
	return RunGrep(rule, p)
}

func runASTIn(rule Rule, dir string, allowed []string) ([]RuleViolation, error) {
	p, err := filesIn(dir, allowed)
	if err != nil {
		return nil, err
	}
	return RunAST(rule, p)
}
