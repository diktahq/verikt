package engineclient

import (
	"context"
	"fmt"

	pb "github.com/diktahq/verikt/internal/engineclient/pb"
	"github.com/diktahq/verikt/internal/project"
)

// AntiPattern mirrors checker.AntiPattern but lives here to avoid import cycles.
// The checker package defines its own AntiPattern type; the CLI converts between them.
type AntiPatternResult struct {
	Name     string
	Category string
	Severity string
	File     string
	Line     int
	Message  string
}

// CheckAntiPatterns runs all anti-pattern detectors (or a subset if detectors is non-nil)
// via the Rust engine and returns results in a form the checker package can consume.
//
// It also returns the files the engine analysed, for the caller to compare with
// the files the project has.
//
// The checker.AntiPatternClient interface is satisfied by wrapping this in an adapter
// so that the checker package does not import engineclient directly.
func (c *Client) CheckAntiPatterns(p project.Project, detectors []string) (findings []AntiPatternResult, filesAnalysed []string, err error) {
	rule := &pb.Rule{
		Id:       "anti-patterns",
		Severity: pb.Severity_WARNING,
		Message:  "anti-pattern detected",
		Engine:   pb.EngineType_ANTI_PATTERN,
		Spec: &pb.Rule_AntiPattern{
			AntiPattern: &pb.AntiPatternSpec{
				Detectors: detectors,
			},
		},
	}

	result, err := c.Check(context.Background(), p, []*pb.Rule{rule})
	if err != nil {
		return nil, nil, fmt.Errorf("engine anti-pattern check: %w", err)
	}

	findings = make([]AntiPatternResult, 0, len(result.Findings))
	for _, f := range result.Findings {
		findings = append(findings, AntiPatternResult{
			Name:     f.Match, // Match field carries the detector name.
			Category: detectorCategory(f.Match),
			// Severity is resolved per detector, not taken from the wire: the
			// engine stamps every finding with the requesting rule's severity.
			Severity: detectorSeverity(f.Match, severityString(f.Severity)),
			File:     f.File,
			Line:     int(f.Line),
			Message:  f.Message,
		})
	}
	return findings, result.Summary.FilesAnalysed, nil
}

func detectorCategory(detector string) string {
	switch detector {
	case "sql_concatenation":
		return "security"
	case "god_package", "fat_handler", "domain_imports_adapter", "mvc_in_hexagonal":
		return "architecture"
	default:
		return "code"
	}
}

func severityString(s pb.Severity) string {
	switch s {
	case pb.Severity_ERROR:
		return "error"
	case pb.Severity_WARNING:
		return "warning"
	case pb.Severity_INFO:
		return "info"
	default:
		return "warning"
	}
}
