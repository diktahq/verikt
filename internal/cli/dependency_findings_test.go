package cli

import (
	"testing"

	pb "github.com/diktahq/verikt/internal/engineclient/pb"
)

// A component with overlapping `in:` patterns (domain/**, domain/order/**)
// becomes one engine rule per pattern, all with the same rule ID, so the engine
// reports the same import once per matching pattern. The user sees one violation.
func TestDependencyViolations_CollapsesFindingsFromOverlappingPatterns(t *testing.T) {
	dup := &pb.Finding{RuleId: "arch/domain", File: "domain/order/x.go", Line: 3, Message: "domain/order must not import adapter"}
	other := &pb.Finding{RuleId: "arch/domain", File: "domain/order/y.go", Line: 5, Message: "domain/order must not import adapter"}

	got := uniqueDependencyViolations([]*pb.Finding{dup, dup, other})

	if len(got) != 2 {
		t.Fatalf("got %d violations, want 2 (one per distinct finding): %+v", len(got), got)
	}
	if got[0].File != "domain/order/x.go" || got[1].File != "domain/order/y.go" {
		t.Errorf("violations out of order or wrong: %+v", got)
	}
}

// Two components claiming the same importer are two different rules; both report.
func TestDependencyViolations_KeepsSameFileUnderDifferentRules(t *testing.T) {
	a := &pb.Finding{RuleId: "arch/domain", File: "x.go", Line: 1, Message: "m"}
	b := &pb.Finding{RuleId: "arch/core", File: "x.go", Line: 1, Message: "m"}

	if got := uniqueDependencyViolations([]*pb.Finding{a, b}); len(got) != 2 {
		t.Fatalf("got %d violations, want 2: %+v", len(got), got)
	}
}

// The engine reports line 0 for import findings, so two different forbidden
// imports in one file differ only in Match. Both must be reported.
func TestDependencyViolations_KeepsDistinctImportsInTheSameFile(t *testing.T) {
	a := &pb.Finding{RuleId: "arch/domain", File: "domain/x.go", Message: "domain must not import log", Match: "log"}
	b := &pb.Finding{RuleId: "arch/domain", File: "domain/x.go", Message: "domain must not import log", Match: "example.com/app/log"}

	if got := uniqueDependencyViolations([]*pb.Finding{a, b}); len(got) != 2 {
		t.Fatalf("got %d violations, want 2 (distinct imports): %+v", len(got), got)
	}
}
