package pathglob_test

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/diktahq/verikt/internal/pathglob"
	"github.com/stretchr/testify/require"
)

// ParityCase is one (pattern, path, expected) row from the shared fixture.
type ParityCase struct {
	Pattern string
	Path    string
	Match   bool
	// Invalid rows name patterns pathglob.Validate refuses; Path is unused.
	Invalid bool
	Line    int
}

// LoadParityCases reads the fixture both language sides are checked against.
//
// It is exported through this test package's file layout so the Rust side can
// consume the same file: the fixture, not a duplicated table, is what makes the
// two implementations comparable.
func LoadParityCases(t *testing.T, path string) []ParityCase {
	t.Helper()

	f, err := os.Open(path)
	require.NoError(t, err)
	defer func() { _ = f.Close() }()

	var cases []ParityCase
	scanner := bufio.NewScanner(f)
	for line := 1; scanner.Scan(); line++ {
		text := strings.TrimSpace(scanner.Text())
		if text == "" || strings.HasPrefix(text, "#") {
			continue
		}
		fields := strings.Split(scanner.Text(), "\t")
		require.Len(t, fields, 3, "line %d is malformed: %q", line, text)

		var want, invalid bool
		switch strings.TrimSpace(fields[2]) {
		case "match":
			want = true
		case "no-match":
			want = false
		case "invalid":
			invalid = true
		default:
			t.Fatalf("line %d: expected match|no-match|invalid, got %q", line, fields[2])
		}

		cases = append(cases, ParityCase{
			// Untrimmed: whitespace around a pattern is a case under test.
			Pattern: fields[0],
			Path:    strings.TrimSpace(fields[1]),
			Match:   want,
			Invalid: invalid,
			Line:    line,
		})
	}
	require.NoError(t, scanner.Err())
	require.NotEmpty(t, cases, "no cases loaded; this test guards nothing")
	return cases
}

// The Go matcher agrees with the shared fixture.
//
// The Rust side asserts the same file in engine-bin's glob_parity test. Neither
// test proves the two agree with each other directly — what they prove is that
// both agree with one written-down specification, which is the property that was
// missing. pathglob's package comment claimed to match globset; nothing checked
// it, and component patterns are matched by pathglob for orphan_package and
// missing_component but by globset for dependency and layer rules.
func TestGoMatcherAgreesWithSharedParityFixture(t *testing.T) {
	cases := LoadParityCases(t, filepath.Join("testdata", "parity-cases.txt"))

	checked := 0
	for _, c := range cases {
		if c.Invalid {
			continue
		}
		checked++
		got := pathglob.Match(c.Pattern, c.Path)
		require.Equal(t, c.Match, got,
			"line %d: Match(%q, %q) = %v, fixture says %v",
			c.Line, c.Pattern, c.Path, got, c.Match)
	}
	require.NotZero(t, checked, "no match rows checked; this test guards nothing")
}

// The fixture must stay reachable from the Rust side, which reads it by relative
// path from the engine crate. A rename that only updates the Go test would leave
// the Rust test silently reading nothing.
func TestParityFixtureIsWhereTheEngineExpectsIt(t *testing.T) {
	const fromEngineCrate = "../../../internal/pathglob/testdata/parity-cases.txt"

	// engine/crates/engine-bin/ + the relative path the Rust test uses.
	resolved := filepath.Join("..", "..", "engine", "crates", "engine-bin", fromEngineCrate)
	_, err := os.Stat(resolved)
	require.NoError(t, err,
		"the Rust parity test reads %q relative to engine/crates/engine-bin; keep them in step", fromEngineCrate)
}

// Validate refuses every "invalid" row and accepts every pattern the fixture
// specifies matching for, so the two halves of the spec cannot drift apart.
// The engine skips invalid rows: Go refuses those patterns before a rule or a
// component reaches it.
func TestValidateAgreesWithSharedParityFixture(t *testing.T) {
	cases := LoadParityCases(t, filepath.Join("testdata", "parity-cases.txt"))

	invalid := 0
	for _, c := range cases {
		err := pathglob.Validate(c.Pattern)
		if c.Invalid {
			invalid++
			require.Error(t, err, "line %d: Validate(%q) accepted a pattern the fixture marks invalid", c.Line, c.Pattern)
			continue
		}
		require.NoError(t, err, "line %d: Validate(%q) refused a pattern the fixture matches with", c.Line, c.Pattern)
	}
	require.NotZero(t, invalid, "no invalid rows; this test guards half of nothing")
}
