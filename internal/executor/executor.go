// Package executor runs audited SDK backend jobs.
package executor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"github.com/luminyra/sdk-generator/internal/generator"
	"github.com/luminyra/sdk-generator/internal/manifest"
)

// CommandRunner is the narrow boundary around external generators.
type CommandRunner interface {
	Run(ctx context.Context, workdir string, env []string, name string, args ...string) error
}

// ServiceDirectoryResolver maps a manifest service name to its checkout.
// It is useful when the workspace layout is not simply <root>/<service>.
type ServiceDirectoryResolver func(service string) (string, error)

type processRunner struct{}

func (processRunner) Run(ctx context.Context, workdir string, env []string, name string, args ...string) error {
	command := exec.CommandContext(ctx, name, args...)
	command.Dir = workdir
	command.Env = append(os.Environ(), env...)
	command.Stdout = os.Stdout
	command.Stderr = os.Stderr
	return command.Run()
}

// Options controls execution and output publication.
type Options struct {
	// WorkDir runs every job in one service checkout. It is retained for
	// single-service callers and takes precedence over WorkspaceRoot.
	WorkDir string
	// WorkspaceRoot resolves each job in <WorkspaceRoot>/<service>.
	WorkspaceRoot string
	// ServiceDirectoryResolver can provide a repository path per service.
	ServiceDirectoryResolver ServiceDirectoryResolver
	OutputDir                string
	KeepStaging              bool
	CommandRunner            CommandRunner
}

// Command is an auditable external invocation.
type Command struct {
	Name    string   `json:"name"`
	Args    []string `json:"args"`
	Env     []string `json:"env,omitempty"`
	WorkDir string   `json:"workdir,omitempty"`
}

// Result records one completed service job.
type Result struct {
	Service         string    `json:"service"`
	Commands        []Command `json:"commands"`
	OutputDirectory string    `json:"output_directory"`
	Generated       bool      `json:"generated"`
}

// Execute runs all jobs into a temporary directory and publishes atomically.
// A failed command removes the temporary directory and leaves the existing
// output untouched.
func Execute(ctx context.Context, jobs []generator.BackendJob, options Options) ([]Result, error) {
	if ctx == nil {
		return nil, errors.New("context is required")
	}
	root, err := executionRoot(options)
	if err != nil {
		return nil, fmt.Errorf("resolve execution root: %w", err)
	}
	outputRoot, err := resolveOutputRoot(root, options.OutputDir)
	if err != nil {
		return nil, err
	}
	runner := options.CommandRunner
	if runner == nil {
		runner = processRunner{}
	}
	ordered := append([]generator.BackendJob(nil), jobs...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Service < ordered[j].Service })
	stageParent := filepath.Dir(outputRoot)
	if err := os.MkdirAll(stageParent, 0o755); err != nil {
		return nil, fmt.Errorf("create output parent: %w", err)
	}
	stage, err := os.MkdirTemp(stageParent, ".sdk-generator-")
	if err != nil {
		return nil, fmt.Errorf("create staging directory: %w", err)
	}
	cleanup := true
	defer func() {
		if cleanup && !options.KeepStaging {
			_ = os.RemoveAll(stage)
		}
	}()

	// Resolve every service and validate every command before invoking an
	// external generator. This makes a missing source in a later service a
	// cheap, side-effect-free failure for the whole execution.
	type executionPlan struct {
		job      generator.BackendJob
		workdir  string
		commands []Command
	}
	plans := make([]executionPlan, 0, len(ordered))
	for _, job := range ordered {
		serviceWorkdir, err := resolveServiceWorkdir(options, job.Service)
		if err != nil {
			return nil, fmt.Errorf("resolve %s workdir: %w", job.Service, err)
		}
		commands, err := commandsForJob(serviceWorkdir, stage, job)
		if err != nil {
			return nil, fmt.Errorf("prepare %s: %w", job.Service, err)
		}
		for index := range commands {
			commands[index].WorkDir = serviceWorkdir
			if err := validateCommand(commands[index]); err != nil {
				return nil, fmt.Errorf("validate %s command: %w", job.Service, err)
			}
		}
		plans = append(plans, executionPlan{job: job, workdir: serviceWorkdir, commands: commands})
	}

	results := make([]Result, 0, len(plans))
	for _, plan := range plans {
		for _, command := range plan.commands {
			if err := runner.Run(ctx, plan.workdir, command.Env, command.Name, command.Args...); err != nil {
				return nil, fmt.Errorf("execute %s %s: %w", plan.job.Service, command.Name, err)
			}
		}
		results = append(results, Result{Service: plan.job.Service, Commands: plan.commands, OutputDirectory: filepath.Join(outputRoot, plan.job.Service), Generated: true})
	}
	if err := ensureStagingHasFiles(stage); err != nil {
		return nil, err
	}
	if err := publish(stage, outputRoot); err != nil {
		return nil, err
	}
	cleanup = false
	if options.KeepStaging {
		// publish renames stage, so there is no separate staging directory.
	}
	return results, nil
}

func resolveServiceWorkdir(options Options, service string) (string, error) {
	if options.ServiceDirectoryResolver != nil {
		path, err := options.ServiceDirectoryResolver(service)
		return absoluteDirectory(path, err)
	}
	if strings.TrimSpace(options.WorkDir) != "" {
		return absoluteDirectory(options.WorkDir, nil)
	}
	if strings.TrimSpace(options.WorkspaceRoot) == "" {
		return "", errors.New("either workdir or workspace root is required")
	}
	root, err := filepath.Abs(options.WorkspaceRoot)
	if err != nil {
		return "", err
	}
	servicePath := filepath.Join(root, service)
	rel, err := filepath.Rel(root, servicePath)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("service %q must stay below workspace root", service)
	}
	return absoluteDirectory(servicePath, nil)
}

func executionRoot(options Options) (string, error) {
	base := options.WorkDir
	if strings.TrimSpace(base) == "" {
		base = options.WorkspaceRoot
	}
	if strings.TrimSpace(base) == "" {
		base = "."
	}
	root, err := filepath.Abs(base)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(root)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s is not a directory", root)
	}
	return root, nil
}

func absoluteDirectory(path string, resolveErr error) (string, error) {
	if resolveErr != nil {
		return "", resolveErr
	}
	if strings.TrimSpace(path) == "" {
		return "", errors.New("service directory is empty")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	info, err := os.Stat(absolute)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", fmt.Errorf("%s is not a directory", absolute)
	}
	return absolute, nil
}

func commandsForJob(workdir, stage string, job generator.BackendJob) ([]Command, error) {
	if err := validateServiceName(job.Service); err != nil {
		return nil, err
	}
	serviceStage := filepath.Join(stage, job.Service)
	if err := os.MkdirAll(serviceStage, 0o755); err != nil {
		return nil, err
	}
	switch job.Contract {
	case "protobuf":
		source, err := oneSource(job, "protobuf")
		if err != nil {
			return nil, err
		}
		if err := requirePath(workdir, source); err != nil {
			return nil, err
		}
		script := filepath.Join(workdir, "scripts", "generate-sdk.sh")
		_, scriptStatErr := os.Stat(script)
		hasServiceScript := scriptStatErr == nil
		if scriptStatErr != nil && !os.IsNotExist(scriptStatErr) {
			return nil, fmt.Errorf("inspect scripts/generate-sdk.sh: %w", scriptStatErr)
		}
		commands := make([]Command, 0, len(job.Targets))
		if hasServiceScript && (len(job.Targets) == 0 || containsTarget(job.Targets, "go")) {
			commands = append(commands, Command{Name: "sh", Args: []string{filepath.ToSlash(filepath.Join("scripts", "generate-sdk.sh"))}, Env: []string{"SDK_OUTPUT_DIR=" + serviceStage}})
		}
		for _, target := range protobufTargetsRequiringServiceScript(job.Targets) {
			command, err := serviceGeneratorCommand(workdir, serviceStage, target, "protobuf")
			if err != nil {
				if !hasServiceScript {
					return nil, fmt.Errorf("protobuf target %q requires service-owned %s when scripts/generate-sdk.sh is absent: %w", target, serviceGeneratorPath(), err)
				}
				return nil, err
			}
			commands = append(commands, command)
		}
		if len(commands) > 0 {
			return commands, nil
		}
		template := filepath.Join(source, "buf.gen.sdk.yaml")
		if _, statErr := os.Stat(template); statErr != nil {
			template = filepath.Join(workdir, "api", "buf.gen.sdk.yaml")
		}
		if _, statErr := os.Stat(template); statErr != nil {
			return nil, fmt.Errorf("protobuf SDK template not found, expected api/buf.gen.sdk.yaml or %s", filepath.ToSlash(filepath.Join(source, "buf.gen.sdk.yaml")))
		}
		relTemplate, _ := filepath.Rel(workdir, template)
		return []Command{{Name: "buf", Args: []string{"generate", "--path", source, "--template", filepath.ToSlash(relTemplate)}, Env: []string{"SDK_OUTPUT_DIR=" + serviceStage}}}, nil
	case "openapi":
		return commandsForOpenAPI(workdir, stage, job, "go")
	case "mixed":
		protobufJob := job
		protobufJob.Contract = "protobuf"
		// The service-owned generator consumes the mixed service's OpenAPI
		// contract. Keep protobuf generation focused on Go so non-Go clients are
		// not generated twice by the two contract branches.
		protobufJob.Targets = []string{"go"}
		protobufCommands, err := commandsForJob(workdir, stage, protobufJob)
		if err != nil {
			return nil, err
		}
		openapiJob := job
		openapiJob.Contract = "openapi"
		// Mixed services have two independent Go contract surfaces. Keep the
		// OpenAPI output in its own directory so it cannot be mistaken for or
		// overwrite the protobuf SDK tree produced by the service script.
		openapiCommands, err := commandsForOpenAPI(workdir, stage, openapiJob, "openapi-go")
		if err != nil {
			return nil, err
		}
		return append(protobufCommands, openapiCommands...), nil
	case "custom":
		script := filepath.Join(workdir, "scripts", "generate-sdk.sh")
		info, statErr := os.Lstat(script)
		if statErr != nil {
			if os.IsNotExist(statErr) {
				return nil, fmt.Errorf("custom protocol %q requires service-owned scripts/generate-sdk.sh", job.Protocol)
			}
			return nil, fmt.Errorf("inspect scripts/generate-sdk.sh: %w", statErr)
		}
		if !info.Mode().IsRegular() {
			return nil, errors.New("service-owned scripts/generate-sdk.sh must be a regular file")
		}
		source, err := oneSource(job, "custom")
		if err != nil {
			return nil, err
		}
		if err := requirePath(workdir, source); err != nil {
			return nil, err
		}
		if len(job.Targets) == 0 {
			return nil, fmt.Errorf("custom protocol %q requires at least one SDK target", job.Protocol)
		}
		commands := make([]Command, 0, len(job.Targets))
		for _, target := range sortedTargets(job.Targets) {
			if _, ok := openAPIGeneratorName(target); !ok {
				return nil, fmt.Errorf("unsupported custom SDK target %q", target)
			}
			commands = append(commands, Command{
				Name: "sh",
				Args: []string{"scripts/generate-sdk.sh"},
				Env:  []string{"SDK_OUTPUT_DIR=" + serviceStage, "SDK_TARGET=" + target},
			})
		}
		return commands, nil
	default:
		return nil, fmt.Errorf("unsupported contract %q", job.Contract)
	}
}

// commandsForOpenAPI creates commands for one OpenAPI source. goOutputName is
// deliberately explicit because mixed contracts need separate output trees for
// their protobuf and OpenAPI Go clients. Non-Go service-owned generators keep
// using the service staging root, where their language-specific paths are
// defined by the service generator.
func commandsForOpenAPI(workdir, stage string, job generator.BackendJob, goOutputName string) ([]Command, error) {
	if goOutputName == "" || filepath.IsAbs(goOutputName) || goOutputName == "." || goOutputName == ".." || strings.ContainsAny(goOutputName, "/\\") {
		return nil, fmt.Errorf("invalid OpenAPI Go output directory %q", goOutputName)
	}
	serviceStage := filepath.Join(stage, job.Service)
	if err := os.MkdirAll(serviceStage, 0o755); err != nil {
		return nil, err
	}
	source, err := oneSource(job, "openapi")
	if err != nil {
		return nil, err
	}
	if err := requirePath(workdir, source); err != nil {
		return nil, err
	}
	commands := make([]Command, 0, len(job.Targets))
	for _, target := range sortedTargets(job.Targets) {
		generatorName, ok := openAPIGeneratorName(target)
		if !ok {
			return nil, fmt.Errorf("unsupported OpenAPI target %q", target)
		}
		if target != "go" {
			command, err := serviceGeneratorCommand(workdir, serviceStage, target, "openapi")
			if err != nil {
				return nil, err
			}
			commands = append(commands, command)
			continue
		}
		targetDir := filepath.Join(serviceStage, goOutputName)
		commands = append(commands, Command{Name: "openapi-generator-cli", Args: []string{"generate", "--input-spec", source, "--generator-name", generatorName, "--output", targetDir}})
	}
	return commands, nil
}

const serviceGeneratorRelativePath = "clients/typescript/tool/generate.mjs"

func serviceGeneratorPath() string {
	return filepath.ToSlash(serviceGeneratorRelativePath)
}

func serviceGeneratorCommand(workdir, outputDir, target, contract string) (Command, error) {
	if target != "typescript" && target != "swift" && target != "kotlin" {
		return Command{}, fmt.Errorf("unsupported %s service-script target %q", contract, target)
	}
	if err := requirePath(workdir, serviceGeneratorRelativePath); err != nil {
		return Command{}, fmt.Errorf("%s target %q requires service-owned %s: %w", contract, target, serviceGeneratorPath(), err)
	}
	return Command{
		Name: "node",
		Args: []string{serviceGeneratorPath(), target},
		Env:  []string{"SDK_OUTPUT_DIR=" + outputDir, "SDK_TARGET=" + target},
	}, nil
}

func containsTarget(targets []string, want string) bool {
	for _, target := range targets {
		if target == want {
			return true
		}
	}
	return false
}

func sortedTargets(targets []string) []string {
	ordered := append([]string(nil), targets...)
	sort.Strings(ordered)
	return ordered
}

// protobufTargetsRequiringServiceScript returns every target that cannot be
// safely generated by the generic Go/Buf fallback. A service-owned generator
// is required for non-Go SDKs because Buf output plugins and output paths are
// service-specific and are not guaranteed by the central executor contract.
func protobufTargetsRequiringServiceScript(targets []string) []string {
	required := make([]string, 0, len(targets))
	for _, target := range targets {
		if target != "go" {
			required = append(required, target)
		}
	}
	sort.Strings(required)
	return required
}

func validateServiceName(service string) error {
	if strings.TrimSpace(service) == "" {
		return errors.New("service is required")
	}
	if service == "." || service == ".." || strings.ContainsAny(service, "/\\") {
		return fmt.Errorf("service %q contains a path separator", service)
	}
	return nil
}

func oneSource(job generator.BackendJob, kind string) (string, error) {
	sources := job.Sources
	if len(sources) == 0 && job.Source != nil {
		sources = []manifest.Source{{Kind: job.Source.Kind, Path: job.Source.Path}}
	}
	for _, source := range sources {
		if source.Kind == kind {
			return source.Path, nil
		}
	}
	return "", fmt.Errorf("%s source is required", kind)
}

func requirePath(workdir, path string) error {
	if filepath.IsAbs(path) || strings.TrimSpace(path) == "" {
		return fmt.Errorf("source path must be relative to workdir: %q", path)
	}
	root, err := filepath.Abs(workdir)
	if err != nil {
		return fmt.Errorf("resolve workdir: %w", err)
	}
	target := filepath.Join(root, filepath.FromSlash(path))
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("source path must stay below workdir: %q", path)
	}
	resolved, err := filepath.EvalSymlinks(target)
	if err != nil {
		return fmt.Errorf("source path %q is unavailable: %w", path, err)
	}
	resolvedRel, err := filepath.Rel(root, resolved)
	if err != nil || resolvedRel == ".." || strings.HasPrefix(resolvedRel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("source path must stay below workdir: %q", path)
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return fmt.Errorf("source path %q is unavailable: %w", path, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("source path %q must not be a symlink", path)
	}
	return nil
}

func validateCommand(command Command) error {
	switch command.Name {
	case "buf", "openapi-generator-cli", "sh", "node":
	default:
		return fmt.Errorf("command %q is not on the execution allowlist", command.Name)
	}
	switch command.Name {
	case "sh":
		if len(command.Args) != 1 || filepath.ToSlash(command.Args[0]) != "scripts/generate-sdk.sh" {
			return errors.New("script command must invoke scripts/generate-sdk.sh")
		}
	case "node":
		if len(command.Args) != 2 || filepath.ToSlash(command.Args[0]) != serviceGeneratorPath() {
			return fmt.Errorf("node command must invoke %s with one target", serviceGeneratorPath())
		}
		if _, ok := openAPIGeneratorName(command.Args[1]); !ok || command.Args[1] == "go" {
			return fmt.Errorf("node command target %q is not supported", command.Args[1])
		}
	}
	return nil
}

func openAPIGeneratorName(target string) (string, bool) {
	switch target {
	case "go":
		return "go", true
	case "typescript":
		return "typescript-fetch", true
	case "swift":
		return "swift5", true
	case "kotlin":
		return "kotlin", true
	default:
		return "", false
	}
}

func resolveOutputRoot(workdir, output string) (string, error) {
	if output == "" {
		output = "generated"
	}
	if filepath.IsAbs(output) {
		return filepath.Clean(output), nil
	}
	root, err := filepath.Abs(workdir)
	if err != nil {
		return "", fmt.Errorf("resolve output root: %w", err)
	}
	target, err := filepath.Abs(filepath.Join(root, filepath.FromSlash(output)))
	if err != nil {
		return "", fmt.Errorf("resolve output root: %w", err)
	}
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("output directory must stay below workdir: %q", output)
	}
	return target, nil
}

func publish(stage, outputRoot string) error {
	backup := outputRoot + ".previous"
	_ = os.RemoveAll(backup)
	if _, err := os.Stat(outputRoot); err == nil {
		if err := os.Rename(outputRoot, backup); err != nil {
			return fmt.Errorf("backup existing output: %w", err)
		}
	}
	if err := os.Rename(stage, outputRoot); err != nil {
		_ = os.Rename(backup, outputRoot)
		return fmt.Errorf("publish generated output: %w", err)
	}
	_ = os.RemoveAll(backup)
	return nil
}

func ensureStagingHasFiles(stage string) error {
	hasFile := false
	err := filepath.WalkDir(stage, func(_ string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() && entry.Type().IsRegular() {
			hasFile = true
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("inspect generated staging output: %w", err)
	}
	if !hasFile {
		return errors.New("generator produced no files in staging output")
	}
	return nil
}

func defaultString(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}
