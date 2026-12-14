package golang

import (
	"io/fs"
	"path"
	"sort"
	"strings"
	"testing"

	"github.com/diktahq/verikt/internal/scaffold"
)

// TestCapabilityFilesDoNotOverwriteEachOther: two capabilities that write the
// same file cannot both be selected; whichever renders last replaces the
// other's file. ddd and event-bus both wrote domain/event.go, so
// --cap ddd,event-bus lost DomainEvent and the project did not compile.
//
// Each architecture maps the template paths somewhere else, and that is where
// it went wrong next: flat and layered sent pgxrepo, mysqlrepo and redisrepo to
// one repository/ and kafkahandler to the HTTP handler/, so connection.go and
// handler.go overwrote each other. TestScaffoldBuilds caught it, but it needs
// the network and does not run in CI; this does.
func TestCapabilityFilesDoNotOverwriteEachOther(t *testing.T) {
	files := capabilityTemplateFiles(t)
	archs, err := fs.ReadDir(templatesFS, "templates/architectures")
	if err != nil {
		t.Fatal(err)
	}
	for _, arch := range archs {
		if !arch.IsDir() {
			continue
		}
		t.Run(arch.Name(), func(t *testing.T) {
			manifest, err := loadManifest(path.Join("templates", "architectures", arch.Name()))
			if err != nil {
				t.Fatal(err)
			}
			mapper := scaffold.NewPathMapper(manifest.PathMappings)
			writers := map[string][]string{} // destination path -> capabilities
			for _, f := range files {
				dst := mapper.Map(f.rel)
				writers[dst] = append(writers[dst], f.capability)
			}
			dsts := make([]string, 0, len(writers))
			for dst := range writers {
				dsts = append(dsts, dst)
			}
			sort.Strings(dsts)
			for _, dst := range dsts {
				if caps := writers[dst]; len(caps) > 1 {
					t.Errorf("%s is written by %s; selecting them together keeps only one",
						path.Clean(dst), strings.Join(caps, " and "))
				}
			}
		})
	}
}

type capabilityTemplateFile struct {
	capability string
	rel        string // path inside the capability's files/
}

func capabilityTemplateFiles(t *testing.T) []capabilityTemplateFile {
	t.Helper()
	var out []capabilityTemplateFile
	root := "templates/capabilities"
	err := fs.WalkDir(templatesFS, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		capName, rest, _ := strings.Cut(strings.TrimPrefix(p, root+"/"), "/")
		if rel, ok := strings.CutPrefix(rest, "files/"); ok {
			out = append(out, capabilityTemplateFile{capability: capName, rel: rel})
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(out) == 0 {
		t.Fatal("no capability files found; the test cannot check anything")
	}
	return out
}
