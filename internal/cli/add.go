package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/diktahq/verikt/internal/config"
	"github.com/diktahq/verikt/internal/guide"
	"github.com/diktahq/verikt/internal/provider"
	"github.com/diktahq/verikt/internal/scaffold"
	"github.com/spf13/cobra"
)

func newAddCommand(_ *globalOptions) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "add <capability> [capability...]",
		Short: "Add capabilities to an existing project",
		Long: `Add one or more capabilities to an existing verikt project.

Capabilities are validated against the provider's template FS, conflicts are checked,
and transitive dependencies are auto-resolved. Existing files are never overwritten.`,
		Example: `  verikt add redis
  verikt add kafka-consumer observability
  verikt add grpc --dry-run`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			dryRun, err := cmd.Flags().GetBool("dry-run")
			if err != nil {
				return fmt.Errorf("read --dry-run flag: %w", err)
			}
			return runAdd(cmd.Context(), args, dryRun)
		},
	}
	cmd.Flags().Bool("dry-run", false, "Show what would be added without writing any files")
	return cmd
}

func runAdd(ctx context.Context, capabilities []string, dryRun bool) error {
	cfgPath, err := config.FindVeriktYAML(".")
	if err != nil {
		return fmt.Errorf("no verikt.yaml found — run `verikt new` first: %w", err)
	}

	cfg, err := config.LoadVeriktYAML(cfgPath)
	if err != nil {
		return fmt.Errorf("load verikt.yaml: %w", err)
	}
	// add writes capability files before it saves verikt.yaml; a config the
	// save would refuse must stop it before the first file is written.
	if errs := config.ValidateVeriktYAML(cfg); len(errs) > 0 {
		return fmt.Errorf("%s: %w", cfgPath, errors.Join(errs...))
	}

	providerImpl, err := provider.Get(cfg.Language)
	if err != nil {
		return fmt.Errorf("get provider: %w", err)
	}
	tFS := providerImpl.GetTemplateFS()

	// The architecture's path mappings decide where capability files go, so an
	// unknown or missing architecture is rejected before anything is rendered.
	if err := validateArchitecture(tFS, cfg.Architecture); err != nil {
		return err
	}

	toAdd, autoDeps, err := resolveCapabilitiesToAdd(tFS, cfg, capabilities)
	if err != nil {
		return err
	}
	if len(toAdd) == 0 {
		fmt.Println("All requested capabilities are already installed.")
		return nil
	}

	if dryRun {
		fmt.Println("Dry run — no files will be written.")
	}
	autoDepSet := make(map[string]bool, len(autoDeps))
	for _, c := range autoDeps {
		autoDepSet[c] = true
	}
	fmt.Println("Adding capabilities:")
	for _, c := range toAdd {
		suffix := ""
		if autoDepSet[c] {
			suffix = " (auto-dependency)"
		}
		fmt.Printf("  + %s%s\n", c, suffix)
	}

	projectDir, vars, err := projectScaffoldVars(cfgPath)
	if err != nil {
		return err
	}
	packages, hasPackages := providerImpl.(provider.PackageProvider)
	if hasPackages {
		stated, err := packages.ProjectVariables(projectDir)
		if err != nil {
			return err
		}
		for name, value := range stated {
			vars[name] = value
		}
	}
	target, err := resolveProjectTarget(ctx, providerImpl, vars)
	if err != nil {
		return err
	}

	// Use ComposeProject to get proper vars with Has* flags for all capabilities.
	finalCaps := make([]string, 0, len(cfg.Capabilities)+len(toAdd))
	finalCaps = append(finalCaps, cfg.Capabilities...)
	finalCaps = append(finalCaps, toAdd...)

	plan, err := scaffold.ComposeProject(tFS, cfg.Architecture, finalCaps, vars)
	var missing *scaffold.MissingFeaturesError
	if errors.As(err, &missing) {
		return explainProjectMissingFeatures(missing, target)
	}
	if err != nil {
		return fmt.Errorf("compose project: %w", err)
	}

	var change provider.PackageChange
	if hasPackages {
		if change, err = packages.PlanPackages(projectDir, toAdd, textOptions(plan.Vars)); err != nil {
			return fmt.Errorf("add packages: %w", err)
		}
	}
	if dryRun {
		err = previewAdd(tFS, plan, toAdd, projectDir, autoDeps)
	} else {
		err = applyAdd(tFS, plan, addition{
			cfg: cfg, cfgPath: cfgPath, projectDir: projectDir,
			added: toAdd, all: finalCaps, autoDeps: autoDeps, packages: change,
		})
	}
	if err != nil {
		return err
	}
	reportPackages(change, dryRun)
	return nil
}

func textOptions(vars map[string]interface{}) map[string]string {
	options := map[string]string{}
	for name, value := range vars {
		if text, ok := value.(string); ok {
			options[name] = text
		}
	}
	return options
}

// reportPackages names the packages that were added to the project's package file and
// tells the user what is left to do.
func reportPackages(change provider.PackageChange, dryRun bool) {
	switch {
	case len(change.Added) == 0:
	case dryRun:
		fmt.Printf("Would add to %s: %s\n", change.File, strings.Join(change.Added, ", "))
	default:
		fmt.Printf("Added to %s: %s\nNext: npm install\n", change.File, strings.Join(change.Added, ", "))
	}
	for _, note := range change.Notes {
		fmt.Printf("Note: %s\n", note)
	}
}

// resolveCapabilitiesToAdd validates the requested capabilities, rejects
// conflicts, and resolves transitive dependencies. It returns the full set to
// install (dependencies first) and the subset that was auto-resolved.
func resolveCapabilitiesToAdd(tFS fs.FS, cfg *config.VeriktConfig, capabilities []string) (toAdd, autoDeps []string, err error) {
	// Build set of already-installed capabilities.
	installedSet := make(map[string]bool, len(cfg.Capabilities))
	for _, c := range cfg.Capabilities {
		installedSet[c] = true
	}

	// Filter out already-installed capabilities.
	newCaps := make([]string, 0, len(capabilities))
	for _, c := range capabilities {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		if installedSet[c] {
			fmt.Printf("  %s: already installed, skipping\n", c)
			continue
		}
		newCaps = append(newCaps, c)
	}
	if len(newCaps) == 0 {
		return nil, nil, nil
	}

	// Validate each capability exists in the provider's template FS.
	available, err := listAvailableCapabilities(tFS)
	if err != nil {
		return nil, nil, fmt.Errorf("list available capabilities: %w", err)
	}
	availableSet := make(map[string]bool, len(available))
	for _, a := range available {
		availableSet[a] = true
	}
	for _, c := range newCaps {
		if !availableSet[c] {
			return nil, nil, fmt.Errorf("unknown capability %q — available: %s", c, strings.Join(available, ", "))
		}
	}

	// Check for conflicts with existing capabilities.
	allCaps := make([]string, 0, len(cfg.Capabilities)+len(newCaps))
	allCaps = append(allCaps, cfg.Capabilities...)
	allCaps = append(allCaps, newCaps...)

	for _, c := range newCaps {
		capDir := path.Join("templates", "capabilities", c)
		data, readErr := fs.ReadFile(tFS, path.Join(capDir, "capability.yaml"))
		if readErr != nil {
			continue
		}
		cm, parseErr := scaffold.ParseCapabilityManifest(data)
		if parseErr != nil {
			continue
		}
		for _, conflict := range cm.Conflicts {
			if installedSet[conflict] || slices.Contains(newCaps, conflict) {
				return nil, nil, fmt.Errorf("capability %q conflicts with %q", c, conflict)
			}
		}
	}

	// Auto-resolve transitive dependencies.
	capSet := make(map[string]bool, len(allCaps))
	for _, c := range allCaps {
		capSet[c] = true
	}
	resolved := resolveNewDeps(tFS, newCaps, capSet, installedSet)

	// Determine auto-resolved deps (not in original newCaps and not already installed).
	newCapsSet := make(map[string]bool, len(newCaps))
	for _, c := range newCaps {
		newCapsSet[c] = true
	}
	for _, c := range resolved {
		if !newCapsSet[c] && !installedSet[c] {
			autoDeps = append(autoDeps, c)
		}
	}

	// Merge: auto-deps + explicitly requested (all that are truly new).
	for _, c := range resolved {
		if !installedSet[c] {
			toAdd = append(toAdd, c)
		}
	}

	return toAdd, autoDeps, nil
}

// projectScaffoldVars infers the template variables for an existing project:
// ServiceName from the directory name, ModulePath and GoVersion from go.mod.
func projectScaffoldVars(cfgPath string) (projectDir string, vars map[string]interface{}, err error) {
	projectDir = strings.TrimSuffix(cfgPath, "/verikt.yaml")
	projectDir = strings.TrimSuffix(projectDir, "\\verikt.yaml")
	absDir, err := filepath.Abs(projectDir)
	if err != nil {
		return "", nil, fmt.Errorf("resolve path: %w", err)
	}
	serviceName := filepath.Base(absDir)
	modulePath := fmt.Sprintf("example.com/%s", serviceName)
	goVersion := ""
	if goModData, readErr := os.ReadFile(filepath.Join(projectDir, "go.mod")); readErr == nil {
		for _, line := range strings.Split(string(goModData), "\n") {
			if strings.HasPrefix(line, "module ") {
				modulePath = strings.TrimSpace(strings.TrimPrefix(line, "module "))
				break
			}
		}
		goVersion = goModGoDirective(string(goModData))
	}

	vars = map[string]interface{}{
		"ServiceName": serviceName,
		"ModulePath":  modulePath,
	}
	if goVersion != "" {
		vars["GoVersion"] = goVersion
	}
	return projectDir, vars, nil
}

// goModGoDirective returns the version in go.mod's go directive, or "" when
// there is none. The directive is the project's declared minimum Go version,
// so it, not the installed toolchain, is what added code must compile under.
func goModGoDirective(goMod string) string {
	for _, line := range strings.Split(goMod, "\n") {
		line, _, _ = strings.Cut(line, "//") // a trailing comment is not part of the version
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[0] == "go" {
			return fields[1]
		}
	}
	return ""
}

// resolveProjectTarget resolves the language version an existing project
// targets and stores its features in vars (ADR-007). A go.mod go directive
// (already in vars as GoVersion) wins; otherwise the installed toolchain.
// There is no fallback default: for an existing project a guessed version
// would be less accurate than reporting it as unknown.
func resolveProjectTarget(ctx context.Context, p provider.LanguageProvider, vars map[string]interface{}) (*scaffold.Target, error) {
	pinned := scaffold.VersionCandidate{Source: scaffold.VersionProject}
	if v, ok := vars["GoVersion"].(string); ok {
		pinned.Version = v
	}
	target, err := (&scaffold.FeatureResolver{}).ResolveTarget(ctx, p, pinned, "")
	if err != nil {
		return nil, fmt.Errorf("go.mod go directive: %w", err)
	}
	vars["Features"] = target.Features
	return target, nil
}

// explainProjectMissingFeatures adds the project's target version, where it
// came from, and how to raise it to a requires_features failure.
func explainProjectMissingFeatures(missing *scaffold.MissingFeaturesError, target *scaffold.Target) error {
	minimum := missing.MinimumVersion()
	switch {
	case target.Version == "":
		return fmt.Errorf("%w\n  the project's language version could not be determined (no go directive in go.mod and no toolchain detected)", missing)
	case minimum == "":
		return fmt.Errorf("%w\n  target version is %s; no version provides that feature, so the capability declares one the feature matrix does not define", missing, target.Version)
	case target.Source == scaffold.VersionProject:
		return fmt.Errorf("%w\n  target Go version is %s (the go directive in go.mod)\n  fix: raise the go directive in go.mod to %s or newer (go get go@%s), then rerun verikt add", missing, target.Version, minimum, minimum)
	default:
		return fmt.Errorf("%w\n  target version is %s (%s toolchain)\n  fix: upgrade the toolchain to %s or newer, then rerun verikt add", missing, target.Version, target.Source, minimum)
	}
}

// previewAdd reports what applyAdd would do without writing anything.
func previewAdd(tFS fs.FS, plan *scaffold.CompositionPlan, toAdd []string, projectDir string, autoDeps []string) error {
	created, skipped, err := scaffold.NewRenderer(tFS).PreviewAddedCapabilities(plan, projectDir, toAdd)
	if err != nil {
		return fmt.Errorf("preview capabilities: %w", err)
	}
	for _, f := range created {
		fmt.Printf("  Would create: %s\n", f)
	}
	for _, f := range skipped {
		fmt.Printf("  Would skip (exists): %s\n", f)
	}

	fmt.Printf("\nDry run: %d files would be created, %d skipped, %d capabilities added\n",
		len(created), len(skipped), len(toAdd))
	fmt.Println("verikt.yaml and the generated guides were not modified.")
	if len(autoDeps) > 0 {
		fmt.Printf("Auto-resolved dependencies: %s\n", strings.Join(autoDeps, ", "))
	}

	return nil
}

// addition is what `verikt add` writes into a project.
type addition struct {
	cfg        *config.VeriktConfig
	cfgPath    string
	projectDir string
	added      []string // capabilities, with those that the requested ones need
	all        []string // with those the project had
	autoDeps   []string
	packages   provider.PackageChange
}

// applyAdd renders the new capabilities, records them in verikt.yaml, and
// regenerates the guides. Only the newly added capabilities are rendered,
// through the same path as `verikt new`: the architecture's path mappings,
// ArchPaths and partials all apply.
//
// verikt.yaml comes last but for the guides. It says what is installed, so a run that
// fails before it can be repeated. It was written before package.json, and a second run
// then called a capability installed whose packages were missing.
func applyAdd(tFS fs.FS, plan *scaffold.CompositionPlan, a addition) error {
	result, skipped, err := scaffold.NewRenderer(tFS).RenderAddedCapabilities(plan, a.projectDir, a.added)
	if err != nil {
		return fmt.Errorf("render capabilities: %w", err)
	}
	for _, f := range result.FilesCreated {
		fmt.Printf("  Created: %s\n", f)
	}
	for _, f := range skipped {
		fmt.Printf("  Skipped (exists): %s\n", f)
	}
	if a.packages.Content != nil {
		if err := guide.WriteProjectFile(a.projectDir, a.packages.File, a.packages.Content); err != nil {
			return fmt.Errorf("write %s: %w", a.packages.File, err)
		}
	}
	if err := saveWithGuides(tFS, a); err != nil {
		return err
	}

	fmt.Printf("\nDone: %d files created, %d files skipped, %d capabilities added\n",
		len(result.FilesCreated), len(skipped), len(a.added))
	if len(a.autoDeps) > 0 {
		fmt.Printf("Auto-resolved dependencies: %s\n", strings.Join(a.autoDeps, ", "))
	}
	for _, note := range filesWrittenWithout(a.projectDir, a.cfg.Language, a.added) {
		fmt.Printf("Note: %s\n", note)
	}
	return nil
}

// saveWithGuides records the capabilities in verikt.yaml and regenerates the guides.
// When a guide cannot be written, verikt.yaml goes back to what it was, so that the
// same command can be run again.
func saveWithGuides(tFS fs.FS, a addition) error {
	before, err := os.ReadFile(a.cfgPath)
	if err != nil {
		return fmt.Errorf("read verikt.yaml: %w", err)
	}
	a.cfg.Capabilities = a.all
	sort.Strings(a.cfg.Capabilities)
	if err := config.SaveVeriktYAML(a.cfgPath, a.cfg); err != nil {
		return fmt.Errorf("save verikt.yaml: %w", err)
	}
	if err := guide.GenerateFromConfig(a.projectDir, a.cfg, "all", tFS); err != nil {
		err = fmt.Errorf("regenerate guide: %w\nverikt.yaml is as it was: run the same command again when this is solved", err)
		return errors.Join(err, os.WriteFile(a.cfgPath, before, 0o644))
	}
	return nil
}

const dockerfileWithoutPrisma = "Dockerfile was written without Prisma: if the project uses it, install openssl in both stages, run npx prisma generate before the build and copy node_modules/.prisma to the production stage"

const tracingNotLoaded = "tracing starts only when it is loaded before the service: add --import ./dist/infrastructure/telemetry/tracing.js "

// dependentFiles lists, for a capability, the project files other templates
// write differently once it is installed: each with the languages whose
// version has the capability's part, and text that part contains.
var dependentFiles = map[string][]struct {
	file, marker, note string
	languages          []string
}{
	"docker": {
		{"Makefile", "docker-build", "Makefile was written without docker: add a docker-build target that runs docker build", []string{"go"}},
		{".gitlab-ci.yml", "docker build", ".gitlab-ci.yml was written without docker: add the docker stage that builds and pushes the image", []string{"go"}},
	},
	"observability": {
		{"package.json", "telemetry/tracing.js", tracingNotLoaded + "in the start script of package.json, and --import ./src/infrastructure/telemetry/tracing.ts in the dev script", []string{"typescript"}},
		{"Dockerfile", "telemetry/tracing.js", tracingNotLoaded + "in the CMD of the Dockerfile", []string{"typescript"}},
	},
	"postgres": {{"Dockerfile", "prisma generate", dockerfileWithoutPrisma, []string{"typescript"}}},
	"mysql":    {{"Dockerfile", "prisma generate", dockerfileWithoutPrisma, []string{"typescript"}}},
}

// filesWrittenWithout names the project files written before a capability
// being added was installed, which verikt add leaves alone as they may have
// been edited. The project's own files decide: a Makefile may come from the
// makefile capability or from the architecture.
func filesWrittenWithout(projectDir, language string, added []string) []string {
	var notes []string
	for _, a := range added {
		for _, dep := range dependentFiles[a] {
			if !slices.Contains(dep.languages, language) {
				continue
			}
			data, err := os.ReadFile(filepath.Join(projectDir, dep.file))
			if errors.Is(err, fs.ErrNotExist) {
				continue // nothing was written without the capability
			}
			if err != nil {
				notes = append(notes, fmt.Sprintf("could not read %s to check it for %s: %v", dep.file, a, err))
				continue
			}
			if !bytes.Contains(data, []byte(dep.marker)) {
				notes = append(notes, dep.note)
			}
		}
	}
	return notes
}

// validateArchitecture fails with a clear error when verikt.yaml names no
// architecture, or one the provider does not ship.
func validateArchitecture(tFS fs.FS, architecture string) error {
	archs, err := listArchitectures(tFS)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(archs))
	for _, a := range archs {
		if a.name == architecture {
			return nil
		}
		names = append(names, a.name)
	}
	if strings.TrimSpace(architecture) == "" {
		return fmt.Errorf("verikt.yaml declares no architecture — set `architecture:` to one of: %s", strings.Join(names, ", "))
	}
	return fmt.Errorf("unknown architecture %q in verikt.yaml — available: %s", architecture, strings.Join(names, ", "))
}

// listAvailableCapabilities returns the names of all capabilities in the template FS.
func listAvailableCapabilities(tFS fs.FS) ([]string, error) {
	entries, err := fs.ReadDir(tFS, path.Join("templates", "capabilities"))
	if err != nil {
		return nil, fmt.Errorf("read capabilities dir: %w", err)
	}
	caps := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		// Verify it has a capability.yaml.
		if _, statErr := fs.Stat(tFS, path.Join("templates", "capabilities", entry.Name(), "capability.yaml")); statErr != nil {
			continue
		}
		caps = append(caps, entry.Name())
	}
	return caps, nil
}

// resolveNewDeps resolves transitive dependencies for the new capabilities,
// excluding those already installed.
func resolveNewDeps(tFS fs.FS, newCaps []string, capSet map[string]bool, installedSet map[string]bool) []string {
	queue := make([]string, len(newCaps))
	copy(queue, newCaps)
	visited := make(map[string]bool, len(newCaps))
	var ordered []string

	for len(queue) > 0 {
		cap := queue[0]
		queue = queue[1:]
		if visited[cap] {
			continue
		}
		visited[cap] = true

		capDir := path.Join("templates", "capabilities", cap)
		data, err := fs.ReadFile(tFS, path.Join(capDir, "capability.yaml"))
		if err != nil {
			ordered = append(ordered, cap)
			continue
		}
		cm, err := scaffold.ParseCapabilityManifest(data)
		if err != nil {
			ordered = append(ordered, cap)
			continue
		}

		for _, req := range cm.Requires {
			if !capSet[req] && !installedSet[req] {
				capSet[req] = true
				queue = append(queue, req)
			}
		}
		ordered = append(ordered, cap)
	}

	// Dependencies first, then explicitly requested.
	newCapsSet := make(map[string]bool, len(newCaps))
	for _, c := range newCaps {
		newCapsSet[c] = true
	}
	var deps, orig []string
	for _, c := range ordered {
		if newCapsSet[c] {
			orig = append(orig, c)
		} else {
			deps = append(deps, c)
		}
	}
	return append(deps, orig...)
}
