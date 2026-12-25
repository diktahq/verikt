package engineclient

import (
	"testing"

	"github.com/stretchr/testify/assert"

	pb "github.com/diktahq/verikt/internal/engineclient/pb"
)

// A rule the engine says nothing about did not run, and no findings would read
// as a pass.
func TestEveryRuleRan(t *testing.T) {
	layers := &pb.Rule{Id: "layers", Spec: &pb.Rule_ImportGraph{}}
	text := &pb.Rule{Id: "text", Spec: &pb.Rule_Grep{Grep: &pb.GrepSpec{}}}
	status := func(id string, s pb.RuleStatus_Status) *pb.RuleStatus {
		return &pb.RuleStatus{RuleId: id, Status: s, Error: "bad pattern"}
	}
	rules := []*pb.Rule{layers, text}

	assert.NoError(t, everyRuleRan(rules, []*pb.RuleStatus{
		status("layers", pb.RuleStatus_VALID), status("text", pb.RuleStatus_STALE),
	}))
	assert.ErrorContains(t, everyRuleRan(rules, []*pb.RuleStatus{
		status("text", pb.RuleStatus_VALID),
	}), `did not run rule "layers"`)
	assert.ErrorContains(t, everyRuleRan(rules, []*pb.RuleStatus{
		status("layers", pb.RuleStatus_INVALID), status("text", pb.RuleStatus_VALID),
	}), "bad pattern")
	assert.ErrorContains(t, everyRuleRan([]*pb.Rule{layers}, []*pb.RuleStatus{
		status("layers", pb.RuleStatus_INVALID), status("layers", pb.RuleStatus_VALID),
	}), "bad pattern", "one of the paths of a component could not be checked")
	assert.NoError(t, everyRuleRan(rules, []*pb.RuleStatus{
		status("layers", pb.RuleStatus_VALID), status("text", pb.RuleStatus_INVALID),
	}), "the proxy rules report an invalid grep rule by name")
}

// One component sends a rule per path under a single ID. If one of them could not
// run, the others must not hide it, in whichever order they come back.
func TestMergeKeepsAnInvalidStatus(t *testing.T) {
	valid := &pb.CheckComplete{
		RuleStatuses:  []*pb.RuleStatus{{RuleId: "r", Status: pb.RuleStatus_VALID}},
		FilesAnalysed: []string{"a.go"},
	}
	invalid := &pb.CheckComplete{
		RuleStatuses:  []*pb.RuleStatus{{RuleId: "r", Status: pb.RuleStatus_INVALID}},
		FilesAnalysed: []string{"b.go"},
	}

	merged := mergeCheckComplete(valid, invalid)

	assert.Equal(t, pb.RuleStatus_INVALID, merged.RuleStatuses[0].Status)
	assert.Equal(t, []string{"a.go", "b.go"}, merged.FilesAnalysed)
}
