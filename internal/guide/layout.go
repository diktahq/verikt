package guide

import (
	"bytes"
	"io/fs"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/diktahq/verikt/internal/config"
	"github.com/diktahq/verikt/internal/pathglob"
	"github.com/diktahq/verikt/internal/scaffold"
)

// scaffoldLayout says where a capability's code lives in this project. The
// files a capability writes come from verikt's own embedded templates (the
// architecture manifest's path_mappings and each capability's files/ tree);
// where they belong comes from the components verikt.yaml declares. Nothing is
// read from the project's directories: the guide describes intent (ADR-008).
type scaffoldLayout struct {
	fsys      fs.FS
	mapper    *scaffold.PathMapper
	archPaths map[string]string
	// declared are the project's components: verikt.yaml's, or the
	// architecture's defaults when it declares none.
	declared []config.Component
	// scaffolded are the architecture's own components. A file under one of
	// them that no declared component owns is in a layer the project has not
	// placed, so its location is unknown.
	scaffolded []config.Component
}

// layoutFor returns the layout for opts, or nil when there are no templates
// to read or the provider does not ship the architecture.
func layoutFor(opts GenerateOptions) *scaffoldLayout {
	if opts.TemplateFS == nil || opts.Architecture == "" {
		return nil
	}
	data, err := fs.ReadFile(opts.TemplateFS, path.Join("templates", "architectures", opts.Architecture, "manifest.yaml"))
	if err != nil {
		return nil // the provider does not ship this architecture
	}
	manifest, err := scaffold.ParseManifest(data)
	if err != nil {
		// Embedded manifests are parsed by the provider tests; one that fails
		// here leaves the guide without directories rather than without a guide.
		return nil
	}
	declared := opts.Components
	if len(declared) == 0 {
		declared = manifest.Components
	}
	mapper := scaffold.NewPathMapper(manifest.PathMappings)
	return &scaffoldLayout{
		fsys:       opts.TemplateFS,
		mapper:     mapper,
		archPaths:  mapper.ArchPaths(),
		declared:   declared,
		scaffolded: manifest.Components,
	}
}

// owner returns the declared component a project path belongs to: the first
// whose globs match it, the rule verikt check uses.
func (l *scaffoldLayout) owner(file string) (config.Component, bool) {
	for _, c := range l.declared {
		if pathglob.MatchAny(file, c.In) {
			return c, true
		}
	}
	return config.Component{}, false
}

// isPlaced reports whether the project says where file lives: a declared
// component owns it, or it is outside every scaffolded layer (a Dockerfile,
// .github/, api/), where no layer could have moved it.
func (l *scaffoldLayout) isPlaced(file string) bool {
	if _, ok := l.owner(file); ok {
		return true
	}
	for _, c := range l.scaffolded {
		if pathglob.MatchAny(file, c.In) {
			return false
		}
	}
	return true
}

// pathVarRE matches a __Var__ path segment, which the renderer fills in.
var pathVarRE = regexp.MustCompile(`__([A-Za-z]+)__`)

// capabilityFiles returns the project paths a capability's templates write,
// after the architecture's path mapping, sorted.
func (l *scaffoldLayout) capabilityFiles(capName string) []string {
	root := path.Join("templates", "capabilities", capName, "files")
	defaults := l.variableDefaults(capName)
	var files []string
	// A capability with no files/ directory writes nothing; that is not an error.
	_ = fs.WalkDir(l.fsys, root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil //nolint:nilerr // a missing files/ tree means no files
		}
		// INV-002: check for a symlink before the directory filter.
		if d.Type()&fs.ModeSymlink != 0 || d.IsDir() {
			return nil
		}
		if !l.writtenByDefault(p, defaults) {
			return nil
		}
		rel := strings.TrimSuffix(strings.TrimPrefix(p, root+"/"), ".tmpl")
		files = append(files, l.mapper.Map(rel))
		return nil
	})
	slices.Sort(files)
	return files
}

// wholeFileGuardRE matches a template whose body is one {{if eq .Var "value"}}
// block, such as drizzle.config.ts, written only with OrmLibrary=drizzle.
var wholeFileGuardRE = regexp.MustCompile(`^\{\{-?\s*if eq \.([A-Za-z]+) "([^"]*)"\s*-?\}\}`)

// variableDefaults returns the defaults a capability declares for its
// variables. verikt.yaml does not record the values chosen with --set, so a
// project is described as verikt new writes it without them.
func (l *scaffoldLayout) variableDefaults(capName string) map[string]string {
	data, err := fs.ReadFile(l.fsys, path.Join("templates", "capabilities", capName, "capability.yaml"))
	if err != nil {
		return nil
	}
	cm, err := scaffold.ParseCapabilityManifest(data)
	if err != nil {
		return nil
	}
	defaults := make(map[string]string, len(cm.Variables))
	for _, v := range cm.Variables {
		defaults[v.Name] = v.Default
	}
	return defaults
}

// writtenByDefault reports whether a template renders to a file with the
// capability's default variables. Only a guard on the whole file is read: the
// renderer writes nothing for a template that renders empty.
func (l *scaffoldLayout) writtenByDefault(templatePath string, defaults map[string]string) bool {
	data, err := fs.ReadFile(l.fsys, templatePath)
	if err != nil {
		return true
	}
	m := wholeFileGuardRE.FindSubmatch(data)
	if m == nil || !bytes.HasSuffix(bytes.TrimSpace(data), []byte("end}}")) {
		return true
	}
	value, declared := defaults[string(m[1])]
	return !declared || value == string(m[2])
}

// capabilityDirs returns where a capability's placed files land: each
// directory with a trailing slash, nested ones folded into their parent. A
// file at the project root, or directly in a dot-directory such as .github/
// that other tools also write to, is named by its path rather than claiming
// the directory.
func (l *scaffoldLayout) capabilityDirs(capName string) []string {
	var entries []string
	for _, f := range l.capabilityFiles(capName) {
		if !l.isPlaced(f) {
			continue
		}
		entry := f
		if dir := path.Dir(f); dir != "." && !strings.HasPrefix(path.Base(dir), ".") {
			entry = dir + "/"
		}
		entries = append(entries, pathVarRE.ReplaceAllStringFunc(entry, displayPathVar))
	}
	slices.Sort(entries)
	entries = slices.Compact(entries)
	var folded []string
	for _, e := range entries {
		if len(folded) > 0 && strings.HasSuffix(folded[len(folded)-1], "/") && strings.HasPrefix(e, folded[len(folded)-1]) {
			continue
		}
		folded = append(folded, e)
	}
	return folded
}

func displayPathVar(v string) string {
	return "<" + strings.ToLower(strings.Trim(v, "_")) + ">"
}

// categoryGlobs returns the `paths:` globs for a category file: the `in:`
// globs that hold its capabilities' code, so the guidance loads anywhere in
// that part of the layer, plus the directories of files outside every layer.
// When no declared layer owns any of the code its location is unknown, and
// there are no globs. An architecture with no layers at all (flat) is scoped
// to the directories its templates write.
func (l *scaffoldLayout) categoryGlobs(installed []string) []string {
	var layerGlobs, otherGlobs []string
	for _, capName := range installed {
		for _, f := range l.capabilityFiles(capName) {
			if c, ok := l.owner(f); ok {
				layerGlobs = append(layerGlobs, matchingGlobs(f, c.In)...)
			} else if l.isPlaced(f) {
				otherGlobs = append(otherGlobs, fileGlob(f))
			}
		}
	}
	if len(layerGlobs) == 0 && len(l.declared) > 0 {
		return nil
	}
	layerGlobs = append(layerGlobs, otherGlobs...)
	globs := layerGlobs
	slices.Sort(globs)
	return slices.Compact(globs)
}

// matchingGlobs returns the globs in patterns that match file.
func matchingGlobs(file string, patterns []string) []string {
	var out []string
	for _, p := range patterns {
		if pathglob.Match(p, file) {
			out = append(out, p)
		}
	}
	return out
}

// fileGlob is the glob for a file outside every layer: its directory, or the
// file itself at the project root or directly in a dot-directory.
func fileGlob(file string) string {
	file = pathVarRE.ReplaceAllString(file, "*")
	dir := path.Dir(file)
	if dir == "." || strings.HasPrefix(path.Base(dir), ".") {
		return file
	}
	return dir + "/**"
}

// testFileGlobs are the files the quality category's guidance is about.
func testFileGlobs(language string) []string {
	if language == "typescript" {
		return []string{"**/*.test.ts", "**/*.spec.ts"}
	}
	return []string{"**/*_test.go", "testdata/**"}
}
