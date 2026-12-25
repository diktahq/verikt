package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/huh"
	"github.com/diktahq/verikt/internal/provider"
	"github.com/diktahq/verikt/internal/scaffold"
	"github.com/diktahq/verikt/internal/treewalk"
	"github.com/spf13/cobra"
)

type newCommandOptions struct {
	Name         string
	Language     string
	Template     string
	Architecture string
	Capabilities string
	NoWizard     bool
	ModulePath   string
	OutputDir    string
	Sets         []string
	GuideMode    string
	Force        bool
}

func newNewCommand(_ *globalOptions) *cobra.Command {
	opts := &newCommandOptions{}

	cmd := &cobra.Command{
		Use:   "new [name]",
		Short: "Scaffold a new project",
		Long: `Create a new project scaffold by composing architecture + capabilities.

This command runs an interactive wizard by default, or can be used non-interactively with flags.`,
		Example: `  verikt new my-service
  verikt new my-service --arch hexagonal --cap http-api,mysql,observability --no-wizard
  verikt new my-service --template cli --no-wizard`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) > 0 {
				if err := applyNameArgument(opts, args[0], cmd.Flags().Changed("output-dir")); err != nil {
					return err
				}
			}
			if opts.NoWizard && strings.TrimSpace(opts.Name) == "" {
				return fmt.Errorf("name is required: verikt new <name> or --name <name>")
			}
			return runNew(cmd.Context(), opts)
		},
	}

	cmd.Flags().StringVar(&opts.Name, "name", "", "Project/service name")
	cmd.Flags().StringVar(&opts.Language, "language", "", "Project language (defaults to go)")
	cmd.Flags().StringVar(&opts.Template, "template", "", "Legacy template name (use --arch instead)")
	cmd.Flags().StringVar(&opts.Architecture, "arch", "", "Architecture pattern (hexagonal, clean, layered, flat; TypeScript: hexagonal, flat)")
	cmd.Flags().StringVar(&opts.Capabilities, "cap", "", "Capabilities (comma-separated: http-api,mysql,redis)")
	cmd.Flags().BoolVar(&opts.NoWizard, "no-wizard", false, "Disable interactive wizard")
	cmd.Flags().StringVar(&opts.ModulePath, "module", "", "Go module path")
	cmd.Flags().StringVar(&opts.OutputDir, "output-dir", ".", "Output directory")
	cmd.Flags().StringArrayVar(&opts.Sets, "set", nil, "Template variable assignment (key=value), repeatable")
	cmd.Flags().StringVar(&opts.GuideMode, "guide-mode", "", "AI agent guide mode: passive|audit|prompted (default: passive)")
	cmd.Flags().BoolVar(&opts.Force, "force", false, "Scaffold into an existing directory that is not empty, overwriting files with the same names")

	return cmd
}

func runNew(ctx context.Context, opts *newCommandOptions) error {
	if strings.TrimSpace(opts.Language) == "" {
		opts.Language = "go"
	}

	wizardVars := map[string]interface{}{}
	if !opts.NoWizard {
		var err error
		wizardVars, err = runCompositionWizard(opts)
		if err != nil {
			return err
		}
	}

	if strings.TrimSpace(opts.Name) == "" {
		return fmt.Errorf("project name is required")
	}
	if strings.TrimSpace(opts.ModulePath) == "" {
		opts.ModulePath = fmt.Sprintf("example.com/%s", opts.Name)
	}
	if strings.TrimSpace(opts.OutputDir) == "" {
		opts.OutputDir = "."
	}

	// Resolve template from architecture flag.
	template := opts.Template
	if template == "" && opts.Architecture != "" {
		template = opts.Architecture
	}
	if template == "" {
		template = "api"
	}

	providerImpl, err := provider.Get(opts.Language)
	if err != nil {
		return err
	}

	options := map[string]string{}
	for k, v := range wizardVars {
		options[k] = fmt.Sprint(v)
	}
	sets, err := setValues(opts.Sets)
	if err != nil {
		return err
	}
	for k, v := range sets {
		options[k] = v
	}

	// Pass capabilities to the provider.
	if opts.Capabilities != "" {
		options["capabilities"] = opts.Capabilities
	}
	if opts.GuideMode != "" {
		options["guide_mode"] = opts.GuideMode
	}

	outputDir, err := resolveOutputDir(opts)
	if err != nil {
		return err
	}

	request := provider.ScaffoldRequest{
		ProjectName:  opts.Name,
		ModulePath:   opts.ModulePath,
		TemplateName: template,
		OutputDir:    outputDir,
		Options:      options,
	}

	resp, err := providerImpl.Scaffold(ctx, request)
	if err != nil {
		return err
	}

	if opts.Capabilities != "" {
		if err := printCapabilityWarnings(providerImpl.GetTemplateFS(), strings.Split(opts.Capabilities, ","), options); err != nil {
			return err
		}
	}

	fmt.Printf("\nScaffold complete: %d files created\n", len(resp.FilesCreated))
	for _, file := range resp.FilesCreated {
		fmt.Printf("  %s\n", file)
	}

	// Print equivalent non-interactive command.
	printEquivalentCommand(opts)

	fmt.Println("\nNext steps:")
	fmt.Printf("  cd %s\n", filepath.Join(opts.OutputDir, opts.Name))
	switch opts.Language {
	case "typescript":
		fmt.Println("  npm install")
		fmt.Println("  npm run dev")
	default: // go
		if template == "flat" || opts.Architecture == "flat" {
			fmt.Println("  go run .")
		} else {
			fmt.Printf("  go run ./cmd/%s\n", opts.Name)
		}
	}
	fmt.Println("\nTip: Run 'edikt:init' to set up AI-powered development guardrails.")

	return nil
}

func printEquivalentCommand(opts *newCommandOptions) {
	fmt.Printf("\nEquivalent command:\n  %s\n", equivalentCommand(opts))
}

// equivalentCommand returns the non-interactive command that reproduces opts.
func equivalentCommand(opts *newCommandOptions) string {
	parts := []string{"verikt new", opts.Name}
	if opts.Architecture != "" {
		parts = append(parts, "--arch", opts.Architecture)
	} else if opts.Template != "" && opts.Template != "api" {
		parts = append(parts, "--template", opts.Template)
	}
	if opts.Capabilities != "" {
		parts = append(parts, "--cap", opts.Capabilities)
	}
	if opts.ModulePath != "" && opts.Language != "typescript" {
		parts = append(parts, "--module", opts.ModulePath)
	}
	if opts.Language != "" && opts.Language != "go" {
		parts = append(parts, "--language", opts.Language)
	}
	parts = append(parts, "--no-wizard")
	if opts.Force {
		parts = append(parts, "--force")
	}
	return strings.Join(parts, " ")
}

// runCompositionWizard runs the interactive wizard for architecture + capability selection.
func runCompositionWizard(opts *newCommandOptions) (map[string]interface{}, error) {
	// Step 1: Project basics.
	languages := provider.List()
	if opts.Language == "" {
		opts.Language = "go"
	}

	fields := []huh.Field{
		huh.NewInput().Title("Service name").Value(&opts.Name).Validate(wizardNameCheck(opts)),
		huh.NewInput().Title("Go module path").
			Description("e.g. github.com/org/my-service").
			Value(&opts.ModulePath),
		huh.NewInput().Title("Output directory").
			Placeholder(".").
			Value(&opts.OutputDir),
	}
	if len(languages) > 1 {
		langOpts := make([]huh.Option[string], 0, len(languages))
		for _, lang := range languages {
			langOpts = append(langOpts, huh.NewOption(lang, lang))
		}
		fields = append(fields, huh.NewSelect[string]().Title("Language").Value(&opts.Language).Options(langOpts...))
	}

	if err := huh.NewForm(huh.NewGroup(fields...)).Run(); err != nil {
		return nil, err
	}

	// Set default module path.
	if strings.TrimSpace(opts.ModulePath) == "" && opts.Name != "" {
		opts.ModulePath = fmt.Sprintf("github.com/example/%s", opts.Name)
	}

	providerImpl, err := provider.Get(opts.Language)
	if err != nil {
		return nil, err
	}
	tFS := providerImpl.GetTemplateFS()

	// Step 2: Architecture selection.
	architectures, err := listArchitectures(tFS)
	if err != nil {
		return nil, err
	}

	archOpts := make([]huh.Option[string], 0, len(architectures))
	for _, a := range architectures {
		archOpts = append(archOpts, huh.NewOption(a.label, a.name))
	}
	if opts.Architecture == "" && len(architectures) > 0 {
		opts.Architecture = architectures[0].name
	}

	if err := huh.NewForm(huh.NewGroup(
		huh.NewSelect[string]().
			Title("Architecture pattern").
			Options(archOpts...).
			Value(&opts.Architecture),
	)).Run(); err != nil {
		return nil, err
	}

	// Step 3: Capability selection (multi-select).
	capabilities, err := listCapabilities(tFS)
	if err != nil {
		return nil, err
	}

	// --set values that a capability does not support rule it out: verikt
	// new would refuse it after the last question.
	sets, err := setValues(opts.Sets)
	if err != nil {
		return nil, err
	}
	capOpts := make([]huh.Option[string], 0, len(capabilities))
	for _, c := range capabilities {
		if out, err := scaffold.Unavailable(tFS, c.name, sets); err != nil {
			return nil, err
		} else if out {
			continue
		}
		capOpts = append(capOpts, huh.NewOption(
			fmt.Sprintf("%-18s %s", c.name, c.description),
			c.name,
		))
	}

	var selectedCaps []string
	if err := huh.NewForm(huh.NewGroup(
		huh.NewMultiSelect[string]().
			Title("What does your service need? (space to toggle)").
			Options(capOpts...).
			Value(&selectedCaps),
	)).Run(); err != nil {
		return nil, err
	}

	// Step 4: Suggestions.
	suggestions, err := scaffold.ComputeSuggestions(tFS, selectedCaps)
	if err != nil {
		return nil, fmt.Errorf("compute capability suggestions: %w", err)
	}
	if suggestions, err = scaffold.AvailableSuggestions(tFS, suggestions, sets); err != nil {
		return nil, fmt.Errorf("compute capability suggestions: %w", err)
	}
	if len(suggestions) > 0 {
		suggOpts := make([]huh.Option[string], 0, len(suggestions))
		for _, s := range suggestions {
			suggOpts = append(suggOpts, huh.NewOption(
				fmt.Sprintf("%-18s %s", s.Capability, s.Reason),
				s.Capability,
			))
		}

		var acceptedSuggestions []string
		if err := huh.NewForm(huh.NewGroup(
			huh.NewMultiSelect[string]().
				Title("Based on your selections, you might also want:").
				Options(suggOpts...).
				Value(&acceptedSuggestions),
		)).Run(); err != nil {
			return nil, err
		}
		selectedCaps = append(selectedCaps, acceptedSuggestions...)
	}

	// Step 4b: Capability warnings.
	if err := printCapabilityWarnings(tFS, selectedCaps, sets); err != nil {
		return nil, err
	}

	opts.Capabilities = strings.Join(selectedCaps, ",")

	// Step 5: Guide mode.
	if err := huh.NewForm(huh.NewGroup(
		huh.NewSelect[string]().
			Title("How should AI agents use the architecture guide?").
			Description("Controls how Claude, Cursor, Copilot, and Windsurf behave with verikt context.").
			Options(
				huh.NewOption("passive  — answer first, architecture notes at the end", "passive"),
				huh.NewOption("audit    — read codebase on session start, lead with gap analysis", "audit"),
				huh.NewOption("prompted — passive + suggested prompts appended to guide", "prompted"),
			).
			Value(&opts.GuideMode),
	)).Run(); err != nil {
		return nil, err
	}

	// Step 6: Confirmation.
	fmt.Printf("\nReady to scaffold:\n")
	fmt.Printf("  Project:        %s\n", opts.Name)
	fmt.Printf("  Module:         %s\n", opts.ModulePath)
	fmt.Printf("  Architecture:   %s\n", opts.Architecture)
	if len(selectedCaps) > 0 {
		fmt.Printf("  Capabilities:   %s\n", strings.Join(selectedCaps, ", "))
	}
	fmt.Printf("  Guide mode:     %s\n", opts.GuideMode)
	fmt.Printf("  Output:         %s\n", filepath.Join(opts.OutputDir, opts.Name))

	var confirmed bool
	if err := huh.NewForm(huh.NewGroup(
		huh.NewConfirm().Title("Proceed?").Value(&confirmed),
	)).Run(); err != nil {
		return nil, err
	}
	if !confirmed {
		return nil, fmt.Errorf("cancelled")
	}

	return map[string]interface{}{
		"ServiceName": opts.Name,
		"ModulePath":  opts.ModulePath,
	}, nil
}

type archEntry struct {
	name        string
	label       string
	description string
}

func listArchitectures(tFS fs.FS) ([]archEntry, error) {
	entries, err := fs.ReadDir(tFS, path.Join("templates", "architectures"))
	if err != nil {
		return nil, fmt.Errorf("list architectures: %w", err)
	}
	archs := make([]archEntry, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		data, err := fs.ReadFile(tFS, path.Join("templates", "architectures", entry.Name(), "manifest.yaml"))
		if err != nil {
			continue
		}
		m, err := scaffold.ParseManifest(data)
		if err != nil {
			continue
		}
		archs = append(archs, archEntry{
			name:        entry.Name(),
			label:       fmt.Sprintf("%s — %s", m.Name, m.Description),
			description: m.Description,
		})
	}
	return archs, nil
}

type capEntry struct {
	name        string
	description string
}

func listCapabilities(tFS fs.FS) ([]capEntry, error) {
	entries, err := fs.ReadDir(tFS, path.Join("templates", "capabilities"))
	if err != nil {
		return nil, fmt.Errorf("list capabilities: %w", err)
	}
	caps := make([]capEntry, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		data, err := fs.ReadFile(tFS, path.Join("templates", "capabilities", entry.Name(), "capability.yaml"))
		if err != nil {
			continue
		}
		cm, err := scaffold.ParseCapabilityManifest(data)
		if err != nil {
			continue
		}
		caps = append(caps, capEntry{
			name:        cm.Name,
			description: cm.Description,
		})
	}
	return caps, nil
}

// applyNameArgument sets opts.Name, and for a path argument opts.OutputDir, from
// verikt new's positional argument. outputDirSet says --output-dir was given:
// a path that leaves it, absolute or through "..", contradicts it and is
// refused rather than one of the two being silently ignored.
func applyNameArgument(opts *newCommandOptions, arg string, outputDirSet bool) error {
	// Clean first: "existing/" from shell completion names the
	// directory existing, not a project inside it.
	arg = filepath.Clean(arg)
	if strings.TrimSpace(opts.OutputDir) == "" {
		opts.OutputDir = "."
	}
	dir := filepath.Dir(arg)
	sep := string(filepath.Separator)
	leaves := filepath.IsAbs(arg) || arg == ".." || strings.HasPrefix(arg, ".."+sep)
	if leaves && outputDirSet {
		return fmt.Errorf("%q cannot be combined with --output-dir %q; give the full path without --output-dir, or a relative path inside it", arg, opts.OutputDir)
	}
	// A path argument is directory + name. The directory goes under
	// --output-dir when one is given; it was dropped, so
	// `services/api --output-dir ws` landed in ws/api. filepath.Dir,
	// not a "/" test, because Clean uses the OS separator.
	if dir != "." {
		if filepath.IsAbs(dir) {
			opts.OutputDir = dir
		} else {
			opts.OutputDir = filepath.Join(opts.OutputDir, dir)
		}
		if strings.TrimSpace(opts.Name) == "" {
			opts.Name = filepath.Base(arg)
		}
	} else if strings.TrimSpace(opts.Name) == "" {
		opts.Name = arg
	}
	return nil
}

// wizardNameCheck validates the wizard's first answer with the checks
// resolveOutputDir applies at the end, so a name verikt new will refuse is
// refused before the remaining steps are answered.
func wizardNameCheck(opts *newCommandOptions) func(string) error {
	return func(value string) error {
		if strings.TrimSpace(value) == "" {
			return fmt.Errorf("service name is required")
		}
		_, err := resolveOutputDir(&newCommandOptions{Name: value, OutputDir: opts.OutputDir, Force: opts.Force})
		return err
	}
}

// resolveOutputDir returns <output-dir>/<name>, after checking that the name is
// a single directory name and, unless --force is set, that the target holds
// nothing verikt new would overwrite.
func resolveOutputDir(opts *newCommandOptions) (string, error) {
	if err := validateProjectName(opts.Name); err != nil {
		return "", err
	}
	outputDir := filepath.Clean(filepath.Join(opts.OutputDir, opts.Name))
	if !opts.Force {
		if err := ensureEmptyOrMissing(outputDir); err != nil {
			return "", err
		}
	}
	return outputDir, nil
}

// validateProjectName rejects a name that is not a single directory name. The
// project is written to <output-dir>/<name>, so "..", "." or a name with a
// separator would put it somewhere other than a new directory: `--name ..`
// scaffolded into the parent of the working directory.
func validateProjectName(name string) error {
	if name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return fmt.Errorf("invalid project name %q: it must be a single directory name (use --output-dir to choose where it is created)", name)
	}
	return nil
}

// ensureEmptyOrMissing refuses to scaffold into a directory that already holds
// files. The renderer truncates every file it writes, so scaffolding over an
// existing project replaced its go.mod, main.go and the rest without a word.
func ensureEmptyOrMissing(dir string) error {
	entries, links, err := treewalk.ReadDir(dir, ".")
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("check output directory %s: %w", dir, err)
	}
	occupied := len(links) > 0
	for _, e := range entries {
		// A repository created first (git init, then verikt new) holds only
		// .git, which no template writes into.
		occupied = occupied || e.Name() != ".git"
	}
	if occupied {
		return fmt.Errorf("%s already exists and is not empty; verikt new would overwrite its files. Choose another name, or pass --force to scaffold into it anyway", dir)
	}
	return nil
}

// setValues parses --set key=value pairs.
func setValues(sets []string) (map[string]string, error) {
	values := make(map[string]string, len(sets))
	for _, kv := range sets {
		parts := strings.SplitN(kv, "=", 2)
		if len(parts) != 2 {
			return nil, fmt.Errorf("invalid --set %q (expected key=value)", kv)
		}
		values[strings.TrimSpace(parts[0])] = strings.TrimSpace(parts[1])
	}
	return values, nil
}

// printCapabilityWarnings prints the warnings for caps, leaving out advice to
// add a capability that vars rule out.
func printCapabilityWarnings(tFS fs.FS, caps []string, vars map[string]string) error {
	warnings, err := scaffold.AvailableWarnings(tFS, scaffold.CapabilityWarnings(caps), vars)
	if err != nil {
		return fmt.Errorf("capability warnings: %w", err)
	}
	if len(warnings) == 0 {
		return nil
	}
	fmt.Println("\n⚠  Capability warnings:")
	for _, w := range warnings {
		fmt.Printf("  • %s\n", w.Message)
	}
	fmt.Println()
	return nil
}
