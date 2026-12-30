// Package generator builds deterministic backend jobs from SDK manifests.
//
// The package deliberately stops at orchestration metadata. A BackendJob is a
// description for a later executor and does not run buf, openapi-generator, or
// a custom protocol tool.
package generator

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/luminyra/sdk-generator/internal/manifest"
)

// BackendJob is a deterministic description of one backend generation job.
// Generated is always false in this package because no source code is emitted.
type BackendJob struct {
	Service         string            `json:"service"`
	Contract        string            `json:"contract"`
	Protocol        string            `json:"protocol,omitempty"`
	Adapter         string            `json:"adapter"`
	Backend         string            `json:"backend"`
	Source          *manifest.Source  `json:"source,omitempty"`
	Sources         []manifest.Source `json:"sources,omitempty"`
	Input           string            `json:"input"`
	OutputDirectory string            `json:"output_directory"`
	Command         []string          `json:"command"`
	CommandTemplate string            `json:"command_template"`
	Targets         []string          `json:"targets"`
	Transports      []string          `json:"transports"`
	Runtime         *manifest.Runtime `json:"runtime,omitempty"`
	Package         *manifest.Package `json:"package,omitempty"`
	Generated       bool              `json:"generated"`
}

// Options controls paths recorded in generated jobs. Paths are metadata only.
type Options struct {
	ManifestDirectory string
	OutputDirectory   string
}

// Adapter converts one contract type into a backend job description.
type Adapter interface {
	Name() string
	Contract() string
	Build(manifest.Manifest, Options) (BackendJob, error)
}

// Registry maps manifest contract types to adapters.
type Registry struct {
	adapters map[string]Adapter
}

func NewRegistry() *Registry {
	registry := &Registry{adapters: make(map[string]Adapter)}
	for _, adapter := range []Adapter{protobufAdapter{}, openAPIAdapter{}, mixedAdapter{}, customAdapter{}} {
		// Built-in keys are unique by construction.
		_ = registry.Register(adapter)
	}
	return registry
}

func (r *Registry) Register(adapter Adapter) error {
	if r == nil {
		return errors.New("adapter registry is nil")
	}
	if adapter == nil {
		return errors.New("adapter is nil")
	}
	contract := strings.TrimSpace(adapter.Contract())
	if contract == "" {
		return errors.New("adapter contract is required")
	}
	if strings.TrimSpace(adapter.Name()) == "" {
		return errors.New("adapter name is required")
	}
	if r.adapters == nil {
		r.adapters = make(map[string]Adapter)
	}
	if _, exists := r.adapters[contract]; exists {
		return fmt.Errorf("adapter already registered for contract %q", contract)
	}
	r.adapters[contract] = adapter
	return nil
}

func (r *Registry) Resolve(contract string) (Adapter, error) {
	if r == nil {
		return nil, errors.New("adapter registry is nil")
	}
	adapter, ok := r.adapters[contract]
	if !ok {
		return nil, fmt.Errorf("no adapter registered for contract %q", contract)
	}
	return adapter, nil
}

// BuildJobs creates one stable job per manifest. Jobs and all array fields are
// sorted so repeated runs produce byte-for-byte equivalent JSON after encoding.
func BuildJobs(manifests []manifest.Manifest, options Options) ([]BackendJob, error) {
	return BuildJobsWithRegistry(manifests, options, NewRegistry())
}

func BuildJobsWithRegistry(manifests []manifest.Manifest, options Options, registry *Registry) ([]BackendJob, error) {
	if registry == nil {
		return nil, errors.New("adapter registry is required")
	}
	jobs := make([]BackendJob, 0, len(manifests))
	seen := make(map[string]struct{}, len(manifests))
	for _, item := range manifests {
		if err := manifest.Validate(item); err != nil {
			return nil, fmt.Errorf("validate %s: %w", item.Service, err)
		}
		if _, exists := seen[item.Service]; exists {
			return nil, fmt.Errorf("duplicate service %q", item.Service)
		}
		seen[item.Service] = struct{}{}
		adapter, err := registry.Resolve(item.Contract)
		if err != nil {
			return nil, err
		}
		job, err := adapter.Build(item, options)
		if err != nil {
			return nil, fmt.Errorf("build %s job: %w", item.Service, err)
		}
		jobs = append(jobs, job)
	}
	sort.Slice(jobs, func(i, j int) bool { return jobs[i].Service < jobs[j].Service })
	return jobs, nil
}

type protobufAdapter struct{}

func (protobufAdapter) Name() string     { return "protobuf" }
func (protobufAdapter) Contract() string { return "protobuf" }
func (protobufAdapter) Build(item manifest.Manifest, options Options) (BackendJob, error) {
	return buildJob(item, options, "protobuf", "buf", []string{"buf", "generate", "--path", "${SOURCE}", "--template", "buf.gen.yaml"}, "buf generate --path ${SOURCE} --template buf.gen.yaml")
}

type openAPIAdapter struct{}

func (openAPIAdapter) Name() string     { return "openapi" }
func (openAPIAdapter) Contract() string { return "openapi" }
func (openAPIAdapter) Build(item manifest.Manifest, options Options) (BackendJob, error) {
	return buildJob(item, options, "openapi", "openapi-generator", []string{"openapi-generator", "generate", "--input-spec", "${SOURCE}", "--generator-name", "${TARGET}"}, "openapi-generator generate --input-spec ${SOURCE} --generator-name ${TARGET}")
}

type mixedAdapter struct{}

func (mixedAdapter) Name() string     { return "mixed" }
func (mixedAdapter) Contract() string { return "mixed" }
func (mixedAdapter) Build(item manifest.Manifest, options Options) (BackendJob, error) {
	return buildJob(item, options, "mixed", "composite", []string{"buf", "generate", "--path", "${SOURCE}", "--template", "buf.gen.yaml", "&&", "openapi-generator", "generate", "--input-spec", "${SOURCE}", "--generator-name", "${TARGET}"}, "buf generate --path ${SOURCE} --template buf.gen.yaml && openapi-generator generate --input-spec ${SOURCE} --generator-name ${TARGET}")
}

type customAdapter struct{}

func (customAdapter) Name() string     { return "custom" }
func (customAdapter) Contract() string { return "custom" }
func (customAdapter) Build(item manifest.Manifest, options Options) (BackendJob, error) {
	return buildJob(item, options, "custom", "manual/custom", []string{"manual/custom", "--service", "${SERVICE}", "--source", "${SOURCE}"}, "manual/custom --service ${SERVICE} --source ${SOURCE}")
}

func buildJob(item manifest.Manifest, options Options, adapterName, backend string, command []string, commandTemplate string) (BackendJob, error) {
	outputDirectory := options.OutputDirectory
	if outputDirectory == "" {
		outputDirectory = "generated"
	}
	input := ""
	var source *manifest.Source
	if item.Source != nil {
		copyOfSource := *item.Source
		source = &copyOfSource
	}
	sources := sortedSources(item.Sources)
	effectiveSources := sources
	if len(effectiveSources) == 0 && source != nil {
		effectiveSources = []manifest.Source{*source}
	}
	if source == nil && len(effectiveSources) > 0 {
		copyOfSource := effectiveSources[0]
		source = &copyOfSource
	}
	if len(effectiveSources) > 0 {
		paths := make([]string, 0, len(effectiveSources))
		for _, itemSource := range effectiveSources {
			paths = append(paths, itemSource.Path)
		}
		input = strings.Join(paths, ",")
	}
	if input == "" {
		input = "<source path not declared>"
	}
	return BackendJob{
		Service:         item.Service,
		Contract:        item.Contract,
		Protocol:        item.Protocol,
		Adapter:         adapterName,
		Backend:         backend,
		Source:          source,
		Sources:         sources,
		Input:           input,
		OutputDirectory: outputDirectory + "/" + item.Service,
		Command:         append([]string(nil), command...),
		CommandTemplate: commandTemplate,
		Targets:         sortedCopy(item.Targets),
		Transports:      sortedCopy(item.Transports),
		Runtime:         item.Runtime,
		Package:         item.Package,
		Generated:       false,
	}, nil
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
