package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/luminyra/forge/internal/executor"
	"github.com/luminyra/forge/internal/generator"
	"github.com/luminyra/forge/internal/manifest"
)

type plan struct {
	Service        string            `json:"service"`
	Contract       string            `json:"contract"`
	Source         *manifest.Source  `json:"source,omitempty"`
	Sources        []manifest.Source `json:"sources,omitempty"`
	Protocol       string            `json:"protocol,omitempty"`
	Transports     []string          `json:"transports"`
	Targets        []string          `json:"targets"`
	SpecialTargets []string          `json:"special_targets,omitempty"`
	PublicMethods  []string          `json:"public_methods,omitempty"`
	Auth           *manifest.Auth    `json:"auth,omitempty"`
	REST           *manifest.REST    `json:"rest,omitempty"`
	Runtime        *manifest.Runtime `json:"runtime,omitempty"`
	Package        *manifest.Package `json:"package,omitempty"`
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	command := "plan"
	if len(args) > 0 {
		switch args[0] {
		case "generate", "check-drift":
			command = args[0]
			args = args[1:]
		}
	}
	flags := flag.NewFlagSet("luminyra-forge", flag.ContinueOnError)
	flags.SetOutput(os.Stderr)
	manifestDir := flags.String("manifest-dir", "manifests", "directory containing service manifests")
	jsonOutput := flags.Bool("json", false, "write the result as JSON")
	outputDir := flags.String("output-dir", "generated", "directory recorded in generation jobs")
	workspaceRoot := flags.String("workspace-root", ".", "workspace root containing service repositories")
	serviceFilter := flags.String("service", "", "limit check-drift to one service manifest")
	execute := flags.Bool("execute", false, "execute backend commands in the service checkout")
	var workDir string
	flags.StringVar(&workDir, "workdir", "", "single service checkout used for source paths and execution")
	flags.StringVar(&workDir, "work-dir", "", "single service checkout used for source paths and execution (compatibility alias)")
	keepStaging := flags.Bool("keep-staging", false, "keep the published staging directory after execution")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *execute && command != "generate" {
		return fmt.Errorf("-execute is only supported with the generate command")
	}
	if *serviceFilter != "" && command != "check-drift" {
		return fmt.Errorf("-service is only supported with the check-drift command")
	}
	manifests, err := manifest.LoadDir(*manifestDir)
	if err != nil {
		return err
	}
	if command == "generate" {
		if *execute {
			return executeJobs(manifests, *manifestDir, *outputDir, workDir, *workspaceRoot, *keepStaging, *jsonOutput)
		}
		return writeJobs(manifests, *manifestDir, *outputDir, *jsonOutput)
	}
	if command == "check-drift" {
		if *serviceFilter != "" {
			filtered := make([]manifest.Manifest, 0, 1)
			for _, item := range manifests {
				if item.Service == *serviceFilter {
					filtered = append(filtered, item)
				}
			}
			if len(filtered) == 0 {
				return fmt.Errorf("service %q is not present in manifest directory", *serviceFilter)
			}
			manifests = filtered
		}
		if err := manifest.CheckRPCDrift(manifests, *workspaceRoot); err != nil {
			return err
		}
		fmt.Printf("public method drift check OK: %d manifests\n", len(manifests))
		return nil
	}
	return writePlans(manifests, *jsonOutput)
}

func writePlans(manifests []manifest.Manifest, jsonOutput bool) error {
	plans := make([]plan, 0, len(manifests))
	for _, item := range manifests {
		plans = append(plans, plan{
			Service:        item.Service,
			Contract:       item.Contract,
			Source:         item.Source,
			Sources:        sortedSources(item.Sources),
			Protocol:       item.Protocol,
			Transports:     sortedCopy(item.Transports),
			Targets:        sortedCopy(item.Targets),
			SpecialTargets: sortedCopy(item.SpecialTargets),
			PublicMethods:  sortedCopy(item.PublicMethods),
			Auth:           item.Auth,
			REST:           item.REST,
			Runtime:        item.Runtime,
			Package:        item.Package,
		})
	}
	sort.Slice(plans, func(i, j int) bool { return plans[i].Service < plans[j].Service })
	if jsonOutput {
		return encodeJSON(plans)
	}
	for _, item := range plans {
		fmt.Printf("%s contract=%s transports=%v targets=%v", item.Service, item.Contract, item.Transports, item.Targets)
		if len(item.SpecialTargets) > 0 {
			fmt.Printf(" special_targets=%v", item.SpecialTargets)
		}
		if item.Protocol != "" {
			fmt.Printf(" protocol=%s", item.Protocol)
		}
		if item.Source != nil {
			fmt.Printf(" source=%s:%s", item.Source.Kind, item.Source.Path)
		}
		if len(item.Sources) > 0 {
			formattedSources := make([]string, 0, len(item.Sources))
			for _, source := range sortedSources(item.Sources) {
				formattedSources = append(formattedSources, source.Kind+":"+source.Path)
			}
			fmt.Printf(" sources=%s", strings.Join(formattedSources, ","))
		}
		if len(item.PublicMethods) > 0 {
			fmt.Printf(" public_methods=%v", item.PublicMethods)
		}
		if item.Auth != nil {
			fmt.Printf(" auth=%s", item.Auth.Mode)
			if item.Auth.AppIDHeader != "" {
				fmt.Printf(" app_id_header=%s", item.Auth.AppIDHeader)
			}
		}
		if item.REST != nil {
			fmt.Printf(" rest_generator=%s", item.REST.Generator)
			if item.REST.OpenAPI != "" {
				fmt.Printf(" openapi=%s", item.REST.OpenAPI)
			}
		}
		if item.Runtime != nil {
			fmt.Printf(" runtime=%s", item.Runtime.Name)
			if item.Runtime.Version != "" {
				fmt.Printf("@%s", item.Runtime.Version)
			}
		}
		if item.Package != nil {
			fmt.Printf(" package=%s", item.Package.Name)
			if item.Package.Version != "" {
				fmt.Printf("@%s", item.Package.Version)
			}
			if item.Package.Registry != "" {
				fmt.Printf(" registry=%s", item.Package.Registry)
			}
		}
		fmt.Println()
	}
	return nil
}

func writeJobs(manifests []manifest.Manifest, manifestDir, outputDir string, jsonOutput bool) error {
	jobs, err := generator.BuildJobs(manifests, generator.Options{
		ManifestDirectory: manifestDir,
		OutputDirectory:   outputDir,
	})
	if err != nil {
		return err
	}
	if jsonOutput {
		return encodeJSON(jobs)
	}
	for _, job := range jobs {
		fmt.Printf("%s contract=%s adapter=%s backend=%s transports=%v targets=%v input=%s output=%s generated=%t command=%s\n",
			job.Service, job.Contract, job.Adapter, job.Backend, job.Transports, job.Targets, job.Input, job.OutputDirectory, job.Generated, strings.Join(job.Command, " "))
	}
	return nil
}

func executeJobs(manifests []manifest.Manifest, manifestDir, outputDir, workDir, workspaceRoot string, keepStaging, jsonOutput bool) error {
	jobs, err := generator.BuildJobs(manifests, generator.Options{
		ManifestDirectory: manifestDir,
		OutputDirectory:   outputDir,
	})
	if err != nil {
		return err
	}
	results, err := executor.Execute(context.Background(), jobs, executor.Options{
		WorkDir:       workDir,
		WorkspaceRoot: workspaceRoot,
		OutputDir:     outputDir,
		KeepStaging:   keepStaging,
	})
	if err != nil {
		return err
	}
	if jsonOutput {
		return encodeJSON(results)
	}
	for _, result := range results {
		commandNames := make([]string, 0, len(result.Commands))
		for _, command := range result.Commands {
			commandNames = append(commandNames, strings.Join(append([]string{command.Name}, command.Args...), " "))
		}
		fmt.Printf("%s output=%s generated=%t commands=%s\n", result.Service, result.OutputDirectory, result.Generated, strings.Join(commandNames, " && "))
	}
	return nil
}

func encodeJSON(value any) error {
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	return encoder.Encode(value)
}

func sortedCopy(values []string) []string {
	copyOfValues := append([]string(nil), values...)
	sort.Strings(copyOfValues)
	return copyOfValues
}

func sortedSources(values []manifest.Source) []manifest.Source {
	copyOfValues := append([]manifest.Source(nil), values...)
	sort.Slice(copyOfValues, func(i, j int) bool {
		if copyOfValues[i].Kind != copyOfValues[j].Kind {
			return copyOfValues[i].Kind < copyOfValues[j].Kind
		}
		return copyOfValues[i].Path < copyOfValues[j].Path
	})
	return copyOfValues
}
