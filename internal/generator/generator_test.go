package generator

import (
	"testing"

	"github.com/luminyra/forge/internal/manifest"
)

func baseManifest(contract string) manifest.Manifest {
	item := manifest.Manifest{
		Service:    "bell",
		Contract:   contract,
		Transports: []string{"grpc"},
		Targets:    []string{"typescript", "go"},
	}
	if contract == "openapi" {
		item.Transports = []string{"rest"}
		item.REST = &manifest.REST{Generator: "openapi-generator"}
	}
	if contract == "mixed" {
		item.Transports = []string{"rest", "grpc"}
	}
	if contract == "custom" {
		item.Protocol = "websocket"
		item.Transports = []string{"websocket"}
	}
	return item
}

func TestRegistryRejectsDuplicateAndUnknown(t *testing.T) {
	registry := NewRegistry()
	if _, err := registry.Resolve("missing"); err == nil {
		t.Fatal("Resolve() error = nil, want unknown contract error")
	}
	if err := registry.Register(protobufAdapter{}); err == nil {
		t.Fatal("Register() error = nil, want duplicate error")
	}
}

func TestBuildJobsSelectsAdapters(t *testing.T) {
	manifests := []manifest.Manifest{
		baseManifest("custom"),
		func() manifest.Manifest {
			item := baseManifest("openapi")
			item.Service = "atoll"
			return item
		}(),
		func() manifest.Manifest {
			item := baseManifest("protobuf")
			item.Service = "crate"
			return item
		}(),
		func() manifest.Manifest {
			item := baseManifest("mixed")
			item.Service = "mast"
			return item
		}(),
	}
	jobs, err := BuildJobs(manifests, Options{OutputDirectory: "out"})
	if err != nil {
		t.Fatal(err)
	}
	if got := []string{jobs[0].Service, jobs[1].Service, jobs[2].Service, jobs[3].Service}; got[0] != "atoll" || got[1] != "bell" || got[2] != "crate" || got[3] != "mast" {
		t.Fatalf("jobs are not sorted: %v", got)
	}
	if jobs[0].Backend != "openapi-generator" || jobs[0].Adapter != "openapi" {
		t.Fatalf("openapi job = %#v", jobs[0])
	}
	if jobs[1].Backend != "manual/custom" || jobs[1].Generated {
		t.Fatalf("custom job = %#v", jobs[1])
	}
	if jobs[2].Backend != "buf" || jobs[2].CommandTemplate == "" {
		t.Fatalf("protobuf job = %#v", jobs[2])
	}
	if jobs[3].Backend != "composite" || jobs[3].Adapter != "mixed" {
		t.Fatalf("mixed job = %#v", jobs[3])
	}
}

func TestBuildJobsCarriesSourceAndStableFields(t *testing.T) {
	item := baseManifest("protobuf")
	item.Source = &manifest.Source{Kind: "protobuf", Path: "proto/bell/v1/bell.proto"}
	jobs, err := BuildJobs([]manifest.Manifest{item}, Options{OutputDirectory: "sdk"})
	if err != nil {
		t.Fatal(err)
	}
	job := jobs[0]
	if job.Input != "proto/bell/v1/bell.proto" || job.OutputDirectory != "sdk/bell" {
		t.Fatalf("paths = input %q output %q", job.Input, job.OutputDirectory)
	}
	if job.Targets[0] != "go" || job.Targets[1] != "typescript" {
		t.Fatalf("targets = %v, want sorted", job.Targets)
	}
	if job.Generated {
		t.Fatal("backend description must not claim generated code")
	}
}

func TestBuildJobsDoesNotScheduleSpecialTargets(t *testing.T) {
	item := manifest.Manifest{
		Service:        "parley",
		Contract:       "protobuf",
		Protocol:       "websocket",
		Transports:     []string{"grpc", "rest", "websocket"},
		Targets:        []string{"go", "swift", "kotlin"},
		SpecialTargets: []string{"react"},
	}
	jobs, err := BuildJobs([]manifest.Manifest{item}, Options{OutputDirectory: "generated"})
	if err != nil {
		t.Fatal(err)
	}
	if len(jobs) != 1 {
		t.Fatalf("jobs = %d, want one", len(jobs))
	}
	if got := jobs[0].Targets; len(got) != 3 || got[0] != "go" || got[1] != "kotlin" || got[2] != "swift" {
		t.Fatalf("targets = %v, want only standard targets", got)
	}
	for _, target := range jobs[0].Targets {
		if target == "react" || target == "typescript" {
			t.Fatalf("special target leaked into backend job: %q", target)
		}
	}
}

func TestBuildJobsCarriesAndSortsMultipleSources(t *testing.T) {
	item := baseManifest("mixed")
	item.Service = "mast"
	item.Sources = []manifest.Source{
		{Kind: "openapi", Path: "sdk/contract/openapi.json"},
		{Kind: "protobuf", Path: "api/proto/mast/v1"},
	}
	jJobs, err := BuildJobs([]manifest.Manifest{item}, Options{OutputDirectory: "sdk"})
	if err != nil {
		t.Fatal(err)
	}
	job := jJobs[0]
	if len(job.Sources) != 2 || job.Sources[0].Kind != "openapi" || job.Sources[1].Kind != "protobuf" {
		t.Fatalf("sources = %#v, want deterministic kind order", job.Sources)
	}
	if job.Source == nil || job.Source.Kind != "openapi" {
		t.Fatalf("primary source = %#v, want first sorted source", job.Source)
	}
	if job.Input != "sdk/contract/openapi.json,api/proto/mast/v1" {
		t.Fatalf("input = %q, want comma-delimited stable paths", job.Input)
	}
}

func TestBuildJobsPreservesLegacySourceAlongsideSources(t *testing.T) {
	item := baseManifest("mixed")
	item.Service = "mast"
	item.Source = &manifest.Source{Kind: "protobuf", Path: "api/proto/mast/v1"}
	item.Sources = []manifest.Source{
		{Kind: "openapi", Path: "sdk/contract/openapi.json"},
		{Kind: "protobuf", Path: "api/proto/mast/v1"},
	}
	jJobs, err := BuildJobs([]manifest.Manifest{item}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	job := jJobs[0]
	if job.Source == nil || job.Source.Kind != "protobuf" || job.Source.Path != "api/proto/mast/v1" {
		t.Fatalf("legacy source = %#v, want explicit source preserved", job.Source)
	}
	if len(job.Sources) != 2 || job.Sources[0].Kind != "openapi" || job.Sources[1].Kind != "protobuf" {
		t.Fatalf("sources = %#v, want sorted complete source set", job.Sources)
	}
	if job.Input != "sdk/contract/openapi.json,api/proto/mast/v1" {
		t.Fatalf("input = %q, want all source paths", job.Input)
	}
}

func TestBuildJobsRejectsInvalidManifest(t *testing.T) {
	item := baseManifest("custom")
	item.Protocol = ""
	if _, err := BuildJobs([]manifest.Manifest{item}, Options{}); err == nil {
		t.Fatal("BuildJobs() error = nil, want validation error")
	}
}

func TestCustomBinaryFrameJobRemainsPlanned(t *testing.T) {
	item := baseManifest("custom")
	item.Protocol = "binary-frame"
	item.Transports = []string{"tcp", "websocket"}
	item.Source = &manifest.Source{Kind: "custom", Path: "protocol/pier"}
	jobs, err := BuildJobs([]manifest.Manifest{item}, Options{})
	if err != nil {
		t.Fatal(err)
	}
	job := jobs[0]
	if job.Backend != "manual/custom" || job.Generated || job.Protocol != "binary-frame" {
		t.Fatalf("binary-frame custom job = %#v", job)
	}
}
