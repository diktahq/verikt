package scaffold

import (
	"strings"
	"testing"
	"testing/fstest"
)

// choicesFS has a server that runs on three frameworks and a middleware
// written for two of them.
func choicesFS() fstest.MapFS {
	fsys := testCapabilityFS().(fstest.MapFS)
	fsys["templates/capabilities/server/capability.yaml"] = &fstest.MapFile{Data: []byte(`name: server
variables:
  - name: HttpFramework
    type: string
    default: "express"
    choices: ["express", "fastify", "hono"]
`)}
	fsys["templates/capabilities/limiter/capability.yaml"] = &fstest.MapFile{Data: []byte(`name: limiter
variables:
  - name: HttpFramework
    type: string
    default: "express"
    choices: ["express", "fastify"]
`)}
	return fsys
}

func composeWith(caps []string, framework string) error {
	vars := map[string]interface{}{"ServiceName": "svc", "ModulePath": "example.com/svc"}
	if framework != "" {
		vars["HttpFramework"] = framework
	}
	_, err := ComposeProject(choicesFS(), "hexagonal", caps, vars)
	return err
}

// A capability's templates render only the values it lists, so a value it
// does not list would get code written for another framework. It is refused,
// naming the capability and what it supports.
func TestComposeRefusesAValueACapabilityDoesNotList(t *testing.T) {
	err := composeWith([]string{"server", "limiter"}, "hono")
	if err == nil {
		t.Fatal("limiter was composed for hono, which it does not list")
	}
	for _, want := range []string{"limiter", "HttpFramework", "hono", "express, fastify"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not name %q", err, want)
		}
	}
}

func TestComposeAcceptsAValueEveryCapabilityLists(t *testing.T) {
	if err := composeWith([]string{"server", "limiter"}, "fastify"); err != nil {
		t.Fatal(err)
	}
}

// A capability that does not declare the variable is not constrained by it.
func TestComposeLeavesACapabilityWithoutTheVariableAlone(t *testing.T) {
	if err := composeWith([]string{"server", "http-api"}, "hono"); err != nil {
		t.Fatal(err)
	}
}

// An empty value is no framework at all: no template renders for it.
func TestComposeRefusesAnEmptyValueACapabilityConstrains(t *testing.T) {
	if err := composeWith([]string{"limiter"}, " "); err == nil {
		t.Fatal("limiter was composed with a blank HttpFramework")
	}
}

// A value that is not a string, such as a bool default, is checked by its
// text: choices are strings in capability.yaml.
func TestComposeChecksAValueThatIsNotAString(t *testing.T) {
	fsys := choicesFS()
	fsys["templates/capabilities/flagged/capability.yaml"] = &fstest.MapFile{Data: []byte(`name: flagged
variables:
  - name: Strict
    type: bool
    default: "false"
    choices: ["false"]
`)}
	vars := map[string]interface{}{"ServiceName": "svc", "ModulePath": "example.com/svc", "Strict": true}
	if _, err := ComposeProject(fsys, "hexagonal", []string{"flagged"}, vars); err == nil {
		t.Fatal("Strict=true was accepted by a capability that lists only false")
	}
}
