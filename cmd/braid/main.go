package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"

	"github.com/vmarin93/braid/internal/fsutil"
	"github.com/vmarin93/braid/internal/parser"
	"github.com/vmarin93/braid/internal/render"
	"github.com/vmarin93/braid/internal/resolver"
	"github.com/vmarin93/braid/internal/skill"
	"github.com/vmarin93/braid/internal/spec"
)

const (
	exitOK    = 0
	exitErr   = 1
	exitUsage = 2

	// Cap Markdown source files well above realistic explainer documents to avoid OOM on accidental binary/log inputs.
	maxInputFileBytes = 10 << 20 // 10 MiB
)

// version may be set at link time via -ldflags "-X main.version=v0.1.0".
// When empty, currentVersion falls back to Go module build info.
var version string

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printRootUsage(stderr)
		return exitUsage
	}

	switch args[0] {
	case "build":
		return runCompile(ctx, true, args[1:], stdout, stderr)
	case "validate":
		return runCompile(ctx, false, args[1:], stdout, stderr)
	case "skill":
		return runSkill(args[1:], stdout, stderr)
	case "version", "-v", "--version":
		return runVersion(args[1:], stdout, stderr)
	case "-h", "--help", "help":
		return runHelp(args[1:], stdout, stderr)
	default:
		_, _ = fmt.Fprintf(stderr, "braid: unknown command %q\n\n", args[0])
		printRootUsage(stderr)
		return exitUsage
	}
}

func runHelp(args []string, stdout, stderr io.Writer) int {
	if len(args) < 1 {
		printRootUsage(stdout)
		return exitOK
	}
	topic := args[0]
	switch topic {
	case "build":
		printBuildUsage(stdout)
		return exitOK
	case "validate":
		printValidateUsage(stdout)
		return exitOK
	case "skill":
		printSkillUsage(stdout)
		return exitOK
	case "version":
		printVersionUsage(stdout)
		return exitOK
	default:
		_, _ = fmt.Fprintf(stderr, "braid: unknown help topic %q\n\n", topic)
		printRootUsage(stderr)
		return exitUsage
	}
}

func runCompile(ctx context.Context, writeOutput bool, args []string, stdout, stderr io.Writer) int {
	cmdName := "validate"
	printUsage := printValidateUsage
	if writeOutput {
		cmdName = "build"
		printUsage = printBuildUsage
	}

	fs := flag.NewFlagSet(cmdName, flag.ContinueOnError)
	var rootFlag, outFlag string
	fs.StringVar(&rootFlag, "root", "", "repository root directory for snippet resolution")
	if writeOutput {
		fs.StringVar(&outFlag, "o", "", "output HTML file path (default: sibling .html)")
	}

	if err := parseFlags(fs, args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printUsage(stdout)
			return exitOK
		}
		_, _ = fmt.Fprintf(stderr, "braid %s: %v\n", cmdName, err)
		printUsage(stderr)
		return exitUsage
	}

	if fs.NArg() != 1 {
		_, _ = fmt.Fprintf(stderr, "braid %s: expected exactly 1 input argument (<input.md|slug>), got %d\n", cmdName, fs.NArg())
		printUsage(stderr)
		return exitUsage
	}

	var outFlagSet, rootFlagSet bool
	fs.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "o":
			outFlagSet = true
		case "root":
			rootFlagSet = true
		}
	})
	if outFlagSet && strings.TrimSpace(outFlag) == "" {
		_, _ = fmt.Fprintf(stderr, "braid %s: -o output path cannot be empty\n", cmdName)
		return exitUsage
	}
	if rootFlagSet && strings.TrimSpace(rootFlag) == "" {
		_, _ = fmt.Fprintf(stderr, "braid %s: --root directory cannot be empty\n", cmdName)
		return exitUsage
	}

	var reader render.SnippetReader
	if rootFlag != "" {
		explicitReader, err := resolver.NewFileResolver(rootFlag)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "braid %s: invalid --root %q: %v\n", cmdName, rootFlag, err)
			return exitErr
		}
		reader = explicitReader
	}

	inputPath, err := resolveInputPath(fs.Arg(0), rootFlag)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "braid %s: %v\n", cmdName, err)
		return exitErr
	}

	src, inInfo, err := readInputFile(inputPath)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "braid %s: %v\n", cmdName, err)
		return exitErr
	}

	var outputPath string
	if writeOutput {
		outputPath = outFlag
		if !outFlagSet {
			outputPath = defaultOutputPath(inputPath)
		}
		if outErr := validateOutputPath(inputPath, inInfo, outputPath); outErr != nil {
			_, _ = fmt.Fprintf(stderr, "braid %s: %v\n", cmdName, outErr)
			return exitErr
		}
	}

	if reader == nil {
		detected, detectErr := detectSnippetReader(inputPath)
		if detectErr != nil {
			_, _ = fmt.Fprintf(stderr, "braid %s: %v\n", cmdName, detectErr)
			return exitErr
		}
		reader = detected
	}

	res, valErrs, err := compile(ctx, src, reader)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "braid %s: %v\n", cmdName, err)
		return exitErr
	}
	if len(valErrs) > 0 {
		_, _ = fmt.Fprintf(stderr, "%s: %s\n", inputPath, valErrs.Error())
		return exitErr
	}

	if writeOutput {
		if writeErr := fsutil.WriteFileAtomic(outputPath, res.HTML); writeErr != nil {
			_, _ = fmt.Fprintf(stderr, "braid %s: %v\n", cmdName, writeErr)
			return exitErr
		}
		_, _ = fmt.Fprintf(stdout, "built %s (%d bytes, %s)\n", outputPath, len(res.HTML), formatCounts(res))
		return exitOK
	}

	_, _ = fmt.Fprintf(stdout, "valid: %s (%s)\n", inputPath, formatCounts(res))
	return exitOK
}

// compile runs parsing and rendering in a single pass so frontmatter/YAML schema errors,
// D2 syntax errors, and snippet file-slice errors are always reported together.
func compile(ctx context.Context, src []byte, reader render.SnippetReader) (render.Result, spec.ValidationErrors, error) {
	doc, parseErrs := parser.Parse(src)
	res, renderErrs, err := render.Render(ctx, doc, reader)
	if err != nil {
		return render.Result{}, nil, err
	}

	var allErrs spec.ValidationErrors
	allErrs = append(allErrs, parseErrs...)
	allErrs = append(allErrs, renderErrs...)
	allErrs.Sort()
	if len(allErrs) > 0 {
		return render.Result{}, allErrs, nil
	}

	return res, nil, nil
}

func readInputFile(path string) ([]byte, os.FileInfo, error) {
	// Pre-stat before open so FIFOs and device nodes are rejected without blocking or side effects,
	// while still following symlinks to regular Markdown files.
	preInfo, err := os.Stat(path)
	if err != nil {
		return nil, nil, fmt.Errorf("stat input %q: %w", path, err)
	}
	if validErr := validateRegularInputInfo(preInfo, path); validErr != nil {
		return nil, nil, validErr
	}

	//nolint:gosec // G304: CLI explicitly reads the user-supplied Markdown input path.
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, fmt.Errorf("open input %q: %w", path, err)
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		return nil, nil, fmt.Errorf("stat input %q: %w", path, err)
	}
	if validErr := validateRegularInputInfo(info, path); validErr != nil {
		return nil, nil, validErr
	}

	data, err := io.ReadAll(io.LimitReader(f, maxInputFileBytes+1))
	if err != nil {
		return nil, nil, fmt.Errorf("read input %q: %w", path, err)
	}
	if int64(len(data)) > maxInputFileBytes {
		return nil, nil, fmt.Errorf("input %q exceeds maximum size (%d bytes)", path, maxInputFileBytes)
	}
	return data, info, nil
}

func validateRegularInputInfo(info os.FileInfo, path string) error {
	if info.IsDir() {
		return fmt.Errorf("input %q is a directory, expected a Markdown file", path)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("input %q is not a regular file (mode %s)", path, info.Mode())
	}
	if info.Size() > maxInputFileBytes {
		return fmt.Errorf("input %q exceeds maximum size (%d bytes)", path, maxInputFileBytes)
	}
	return nil
}

type boolFlag interface {
	IsBoolFlag() bool
}

// parseFlags suppresses direct FlagSet output, lifts flags past positional arguments so
// both `braid build -o out.html doc.md` and `braid build doc.md -o out.html` work,
// and delegates actual parsing to fs.Parse.
func parseFlags(fs *flag.FlagSet, args []string) error {
	fs.SetOutput(io.Discard)
	normalized, err := reorderFlags(fs, args)
	if err != nil {
		return err
	}
	return fs.Parse(normalized)
}

func reorderFlags(fs *flag.FlagSet, args []string) ([]string, error) {
	flags := make([]string, 0, len(args))
	positionals := make([]string, 0, len(args))
	sawTerminator := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			sawTerminator = true
			positionals = append(positionals, args[i+1:]...)
			break
		}
		if strings.HasPrefix(arg, "-") && arg != "-" {
			flags = append(flags, arg)
			name := strings.TrimPrefix(arg, "-")
			name = strings.TrimPrefix(name, "-")
			flagName, _, hasEq := strings.Cut(name, "=")
			if !hasEq && isValueFlag(fs, flagName) {
				if i+1 >= len(args) {
					return nil, fmt.Errorf("flag needs an argument: %s", arg)
				}
				i++
				flags = append(flags, args[i])
			}
			continue
		}
		positionals = append(positionals, arg)
	}

	out := make([]string, 0, len(flags)+len(positionals)+1)
	out = append(out, flags...)
	if sawTerminator {
		out = append(out, "--")
	}
	out = append(out, positionals...)
	return out, nil
}

func isValueFlag(fs *flag.FlagSet, name string) bool {
	f := fs.Lookup(name)
	if f == nil {
		return false
	}
	if bf, ok := f.Value.(boolFlag); ok && bf.IsBoolFlag() {
		return false
	}
	return true
}

func resolveInputPath(arg, rootFlag string) (string, error) {
	if strings.ContainsRune(arg, '\x00') {
		return "", fmt.Errorf("input path %q contains NUL byte", arg)
	}
	if strings.TrimSpace(arg) == "" {
		return "", errors.New("input path is empty")
	}

	if isPathLike(arg) {
		return arg, nil
	}

	if strings.Contains(arg, "..") || strings.ContainsAny(arg, " \t\r\n") {
		return "", fmt.Errorf("invalid slug %q: pass a simple slug (e.g. invoice-gen) or an explicit .md path", arg)
	}

	baseDir, err := resolveSlugBaseDir(rootFlag)
	if err != nil {
		return "", err
	}
	return filepath.Join(baseDir, ".braid", arg+".md"), nil
}

func isPathLike(arg string) bool {
	if strings.ContainsAny(arg, `/\`) || filepath.VolumeName(arg) != "" {
		return true
	}
	if strings.HasPrefix(arg, ".") {
		return true
	}
	return strings.EqualFold(filepath.Ext(arg), ".md")
}

func resolveSlugBaseDir(rootFlag string) (string, error) {
	if rootFlag != "" {
		return rootFlag, nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("resolve working directory: %w", err)
	}
	repoRoot, err := resolver.FindRoot(cwd)
	if err == nil {
		return repoRoot, nil
	}
	if errors.Is(err, resolver.ErrRootNotFound) {
		return cwd, nil
	}
	return "", fmt.Errorf("find repository root: %w", err)
}

func detectSnippetReader(inputPath string) (render.SnippetReader, error) {
	repoRoot, err := resolver.FindRoot(filepath.Dir(inputPath))
	if err != nil {
		if errors.Is(err, resolver.ErrRootNotFound) {
			// Allow snippet-free documents to build outside git repos; snippet blocks
			// report an actionable validation error pointing to --root when reader is nil.
			return nil, nil
		}
		return nil, fmt.Errorf("find repository root: %w", err)
	}

	r, err := resolver.NewFileResolver(repoRoot)
	if err != nil {
		return nil, fmt.Errorf("initialize resolver at %q: %w", repoRoot, err)
	}
	return r, nil
}

func defaultOutputPath(inputPath string) string {
	ext := filepath.Ext(inputPath)
	if strings.EqualFold(ext, ".md") {
		return inputPath[:len(inputPath)-len(ext)] + ".html"
	}
	return inputPath + ".html"
}

func validateOutputPath(inputPath string, inInfo os.FileInfo, outputPath string) error {
	if strings.ContainsRune(outputPath, '\x00') {
		return fmt.Errorf("output path %q contains NUL byte", outputPath)
	}
	if fsutil.IsDirectoryPath(outputPath) {
		return fmt.Errorf("output path %q is a directory, expected a file path", outputPath)
	}

	outInfo, outStatErr := os.Lstat(outputPath)
	if outStatErr != nil {
		if errors.Is(outStatErr, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("stat output path %q: %w", outputPath, outStatErr)
	}

	if outInfo.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("output path %q is a symlink; remove it or choose a regular file path", outputPath)
	}
	if outInfo.IsDir() {
		return fmt.Errorf("output path %q is a directory, expected a file path", outputPath)
	}
	if os.SameFile(inInfo, outInfo) {
		return fmt.Errorf("output path %q would overwrite input file %q", outputPath, inputPath)
	}
	if !outInfo.Mode().IsRegular() {
		return fmt.Errorf("output path %q is not a regular file (mode %s)", outputPath, outInfo.Mode())
	}
	return nil
}

func formatCounts(res render.Result) string {
	return fmt.Sprintf(
		"%s, %s, %s, %s",
		plural(res.ChapterCount, "chapter", "chapters"),
		plural(res.BlockCount, "block", "blocks"),
		plural(res.DiagramCount, "diagram", "diagrams"),
		plural(res.SnippetCount, "snippet", "snippets"),
	)
}

func plural(n int, singular, pluralForm string) string {
	if n == 1 {
		return "1 " + singular
	}
	return fmt.Sprintf("%d %s", n, pluralForm)
}

func runSkill(args []string, stdout, stderr io.Writer) int {
	if len(args) < 1 {
		_, _ = io.WriteString(stdout, skill.Content())
		return exitOK
	}

	subcmd := args[0]
	switch subcmd {
	case "install":
		return runSkillInstall(args[1:], stdout, stderr)
	case "-h", "--help":
		printSkillUsage(stdout)
		return exitOK
	default:
		_, _ = fmt.Fprintf(stderr, "braid skill: unknown subcommand %q\n\n", subcmd)
		printSkillUsage(stderr)
		return exitUsage
	}
}

func runSkillInstall(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("skill install", flag.ContinueOnError)
	var globalFlag bool
	var rootFlag, agentFlag string
	fs.BoolVar(&globalFlag, "global", false, "install to user-global skill directory instead of workspace")
	fs.StringVar(&rootFlag, "root", "", "workspace root directory (cannot be combined with --global)")
	fs.StringVar(&agentFlag, "agent", string(skill.AgentAntigravity), "target agent: agy, claude, codex, or all")

	if err := parseFlags(fs, args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printSkillUsage(stdout)
			return exitOK
		}
		_, _ = fmt.Fprintf(stderr, "braid skill install: %v\n", err)
		printSkillUsage(stderr)
		return exitUsage
	}

	if fs.NArg() != 0 {
		_, _ = fmt.Fprintf(stderr, "braid skill install: unexpected positional argument %q\n", fs.Arg(0))
		printSkillUsage(stderr)
		return exitUsage
	}

	var rootFlagSet bool
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "root" {
			rootFlagSet = true
		}
	})
	if rootFlagSet && strings.TrimSpace(rootFlag) == "" {
		_, _ = fmt.Fprintln(stderr, "braid skill install: --root directory cannot be empty")
		return exitUsage
	}
	if globalFlag && rootFlagSet {
		_, _ = fmt.Fprintln(stderr, "braid skill install: --global and --root cannot be combined")
		return exitUsage
	}

	agent, err := skill.ParseAgent(agentFlag)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "braid skill install: %v\n", err)
		return exitUsage
	}

	scope := skill.ScopeWorkspace
	var baseDir string
	if globalFlag {
		scope = skill.ScopeGlobal
		homeDir, homeErr := os.UserHomeDir()
		if homeErr != nil {
			_, _ = fmt.Fprintf(stderr, "braid skill install: resolve home directory: %v\n", homeErr)
			return exitErr
		}
		baseDir = homeDir
	} else {
		if rootFlagSet {
			info, statErr := os.Stat(rootFlag)
			if statErr != nil {
				_, _ = fmt.Fprintf(stderr, "braid skill install: invalid --root %q: %v\n", rootFlag, statErr)
				return exitErr
			}
			if !info.IsDir() {
				_, _ = fmt.Fprintf(stderr, "braid skill install: invalid --root %q: not a directory\n", rootFlag)
				return exitErr
			}
		}
		dir, dirErr := resolveSlugBaseDir(rootFlag)
		if dirErr != nil {
			_, _ = fmt.Fprintf(stderr, "braid skill install: %v\n", dirErr)
			return exitErr
		}
		baseDir = dir
	}

	paths, err := skill.TargetPaths(agent, scope, baseDir)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "braid skill install: %v\n", err)
		return exitErr
	}

	for _, dest := range paths {
		res, installErr := skill.Install(dest)
		if installErr != nil {
			_, _ = fmt.Fprintf(stderr, "braid skill install: %v\n", installErr)
			return exitErr
		}
		_, _ = fmt.Fprintf(stdout, "installed skill (%s): %s (%d bytes)\n", res.Status, res.Path, res.Bytes)
	}
	return exitOK
}

func runVersion(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
		printVersionUsage(stdout)
		return exitOK
	}
	if len(args) > 0 {
		_, _ = fmt.Fprintf(stderr, "braid version: unexpected argument %q\n\n", args[0])
		printVersionUsage(stderr)
		return exitUsage
	}

	_, _ = fmt.Fprintf(stdout, "braid %s\n", currentVersion())
	return exitOK
}

func currentVersion() string {
	info, _ := debug.ReadBuildInfo()
	return resolveVersion(version, info)
}

func resolveVersion(override string, info *debug.BuildInfo) string {
	if v := strings.TrimSpace(override); v != "" {
		return v
	}
	if info != nil {
		if v := strings.TrimSpace(info.Main.Version); v != "" && v != "(devel)" {
			return v
		}
	}
	return "dev"
}

func printRootUsage(w io.Writer) {
	_, _ = fmt.Fprint(w, `Usage:
  braid <command> [flags] [arguments]

Commands:
  build      Compile a Braid Markdown document into a standalone zero-JS HTML file
  validate   Validate frontmatter, blocks, D2 diagrams, and snippet line bounds
  skill      Print or install the embedded agent SKILL.md
  version    Print the installed Braid version (-v, --version)

Run 'braid <command> --help' for command-specific flags.
`)
}

func printBuildUsage(w io.Writer) {
	_, _ = fmt.Fprint(w, `Usage:
  braid build <input.md|slug> [--root dir] [-o out.html]

Flags:
  --root dir   Repository root directory for snippet resolution (auto-detected from git if omitted)
  -o path      Output HTML file path (default: sibling .html next to input)
`)
}

func printValidateUsage(w io.Writer) {
	_, _ = fmt.Fprint(w, `Usage:
  braid validate <input.md|slug> [--root dir]

Flags:
  --root dir   Repository root directory for snippet resolution (auto-detected from git if omitted)
`)
}

func printSkillUsage(w io.Writer) {
	_, _ = fmt.Fprint(w, `Usage:
  braid skill
  braid skill install [--global] [--root dir] [--agent agy|claude|codex|all]

Subcommands:
  (none)     Print the embedded SKILL.md to stdout
  install    Install SKILL.md into the workspace or global agent skill directory

Flags (install):
  --global       Install to user-global skill directory instead of workspace
  --root dir     Workspace root directory (auto-detected from git if omitted)
  --agent name   Target agent layout: agy (default), claude, codex, or all
`)
}

func printVersionUsage(w io.Writer) {
	_, _ = fmt.Fprint(w, `Usage:
  braid version
  braid -v | --version
`)
}
