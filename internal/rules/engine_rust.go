package rules

import (
	"context"
	"fmt"

	"github.com/diktahq/verikt/internal/engineclient"
	pb "github.com/diktahq/verikt/internal/engineclient/pb"
)

// runGrepViaRust sends all grep rules to the Rust engine in a single call and
// returns violations and updated rule statuses. It is a drop-in replacement for
// running grep rules one-by-one via RunGrep.
func runGrepViaRust(client *engineclient.Client, grepRules []Rule, projectRoot string, targetFiles []string) ([]RuleViolation, map[string]pb.RuleStatus_Status, error) {
	pbRules := make([]*pb.Rule, 0, len(grepRules))
	for _, r := range grepRules {
		pbRules = append(pbRules, ruleToProto(r))
	}

	result, err := client.Check(context.Background(), projectRoot, pbRules, targetFiles)
	if err != nil {
		return nil, nil, fmt.Errorf("rust engine check: %w", err)
	}

	violations := make([]RuleViolation, 0, len(result.Findings))
	for _, f := range result.Findings {
		violations = append(violations, findingToViolation(f))
	}

	statuses := make(map[string]pb.RuleStatus_Status, len(result.Summary.RuleStatuses))
	for _, s := range result.Summary.RuleStatuses {
		statuses[s.RuleId] = s.Status
	}

	missed, err := filesNotRead(grepRules, statuses, result.Summary.FilesAnalysed, projectRoot, targetFiles)
	if err != nil {
		return nil, nil, err
	}
	return append(violations, missed...), statuses, nil
}

// filesNotRead returns a violation for every file that Go puts in the scope of a
// rule the engine ran and that the engine did not read.
func filesNotRead(grepRules []Rule, statuses map[string]pb.RuleStatus_Status, analysed []string, projectRoot string, targetFiles []string) ([]RuleViolation, error) {
	read := make(map[string]bool, len(analysed))
	for _, f := range analysed {
		read[f] = true
	}
	var missed []RuleViolation
	for _, rule := range grepRules {
		if statuses[rule.ID] != pb.RuleStatus_VALID {
			continue // reported as stale or invalid
		}
		inScope, err := ExpandScope(rule.Scope, rule.Exclude, projectRoot, targetFiles)
		if err != nil {
			return nil, fmt.Errorf("expand scope for rule %s: %w", rule.ID, err)
		}
		for _, file := range inScope {
			if !read[file] {
				missed = append(missed, notChecked(rule, file))
			}
		}
	}
	return missed, nil
}

// ruleToProto converts a Rule to its protobuf representation.
func ruleToProto(r Rule) *pb.Rule {
	return &pb.Rule{
		Id:       r.ID,
		Severity: severityToProto(r.Severity),
		Message:  r.Description,
		Engine:   pb.EngineType_GREP,
		Scope: &pb.RuleScope{
			Include: r.Scope,
			Exclude: r.Exclude,
		},
		Spec: &pb.Rule_Grep{
			Grep: &pb.GrepSpec{
				Pattern:         r.Pattern,
				MustContain:     r.MustContain,
				MustNotContain:  r.MustNotContain,
				FileMustContain: r.FileMustContain,
			},
		},
	}
}

// findingToViolation converts a protobuf Finding to a RuleViolation.
func findingToViolation(f *pb.Finding) RuleViolation {
	return RuleViolation{
		RuleID:      f.RuleId,
		Engine:      "grep",
		Description: f.Message,
		Severity:    severityFromProto(f.Severity),
		File:        f.File,
		Line:        int(f.Line),
		Match:       f.Match,
	}
}

// severityToProto fails closed: anything but a recognised severity is an
// error. Info never fails the check, so defaulting to it turned an empty or
// misspelled severity into a silent pass.
func severityToProto(s string) pb.Severity {
	switch s {
	case "warning":
		return pb.Severity_WARNING
	case "info":
		return pb.Severity_INFO
	default:
		return pb.Severity_ERROR
	}
}

// severityFromProto fails closed the same way: a finding with no severity on
// the wire is an error.
func severityFromProto(s pb.Severity) string {
	switch s {
	case pb.Severity_WARNING:
		return "warning"
	case pb.Severity_INFO:
		return "info"
	default: // ERROR, SEVERITY_UNSPECIFIED, or a value this build does not know
		return "error"
	}
}
