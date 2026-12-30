package executor

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/luminyra/forge/internal/generator"
	"github.com/luminyra/forge/internal/manifest"
)

type recordingRunner struct {
	calls  []Command
	failAt int
}

type noOutputRunner struct{}

func (noOutputRunner) Run(_ context.Context, _ string, _ []string, _ string, _ ...string) error {
	return nil
}

func (r *recordingRunner) Run(_ context.Context, workdir string, env []string, name string, args ...string) error {
	r.calls = append(r.calls, Command{Name: name, Args: append([]string(nil), args...), Env: append([]string(nil), env...), WorkDir: workdir})
	if r.failAt > 0 && len(r.calls) == r.failAt {
		return errors.New("simulated failure")
	}
	for _, value := range env {
		if strings.HasPrefix(value, "SDK_OUTPUT_DIR=") {
			output := strings.TrimPrefix(value, "SDK_OUTPUT_DIR=")
			if err := os.MkdirAll(output, 0o755); err != nil {
				return err
			}
			return os.WriteFile(filepath.Join(output, "generated.txt"), []byte(workdir), 0o644)
		}
	}
	return nil
}

func TestExecuteProtobufScriptPublishesAtomically(t *testing.T) {
	workdir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(workdir, "api", "proto"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workdir, "api", "proto", "bell.proto"), []byte("syntax = \"proto3\";"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(workdir, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workdir, "scripts", "generate-sdk.sh"), []byte("#!/bin/sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	runner := &recordingRunner{}
	job := generator.BackendJob{Service: "bell", Contract: "protobuf", Source: &manifest.Source{Kind: "protobuf", Path: "api/proto"}, Targets: []string{"go"}}
	results, err := Execute(context.Background(), []generator.BackendJob{job}, Options{WorkDir: workdir, OutputDir: "generated", CommandRunner: runner})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || !results[0].Generated {
		t.Fatalf("results = %#v", results)
	}
	if len(runner.calls) != 1 || runner.calls[0].Name != "sh" {
		t.Fatalf("calls = %#v", runner.calls)
	}
	if _, err := os.Stat(filepath.Join(workdir, "generated", "bell", "generated.txt")); err != nil {
		t.Fatal(err)
	}
}

func TestExecuteFailureLeavesExistingOutput(t *testing.T) {
	workdir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(workdir, "api", "proto"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workdir, "api", "proto", "bell.proto"), []byte("proto"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(workdir, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workdir, "scripts", "generate-sdk.sh"), []byte("#!/bin/sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(workdir, "generated", "bell")
	if err := os.MkdirAll(output, 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(output, "keep.txt")
	if err := os.WriteFile(marker, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	runner := &recordingRunner{failAt: 1}
	job := generator.BackendJob{Service: "bell", Contract: "protobuf", Source: &manifest.Source{Kind: "protobuf", Path: "api/proto"}}
	if _, err := Execute(context.Background(), []generator.BackendJob{job}, Options{WorkDir: workdir, OutputDir: "generated", CommandRunner: runner}); err == nil {
		t.Fatal("Execute() error = nil")
	}
	data, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "keep" {
		t.Fatalf("marker = %q", data)
	}
}

func TestExecuteLaterFailureDoesNotPublishEarlierJob(t *testing.T) {
	workspace := t.TempDir()
	for _, service := range []string{"bell", "crate"} {
		root := filepath.Join(workspace, service)
		if err := os.MkdirAll(filepath.Join(root, "api", "proto"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "api", "proto", "service.proto"), []byte("proto"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(root, "scripts"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "scripts", "generate-sdk.sh"), []byte("#!/bin/sh"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	outputRoot := filepath.Join(workspace, "generated")
	if err := os.MkdirAll(outputRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(outputRoot, "previous.txt")
	if err := os.WriteFile(marker, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	runner := &recordingRunner{failAt: 2}
	jobs := []generator.BackendJob{
		{Service: "bell", Contract: "protobuf", Source: &manifest.Source{Kind: "protobuf", Path: "api/proto"}},
		{Service: "crate", Contract: "protobuf", Source: &manifest.Source{Kind: "protobuf", Path: "api/proto"}},
	}
	if _, err := Execute(context.Background(), jobs, Options{
		WorkspaceRoot: workspace,
		OutputDir:     outputRoot,
		CommandRunner: runner,
	}); err == nil {
		t.Fatal("Execute() error = nil")
	}
	if len(runner.calls) != 2 {
		t.Fatalf("calls = %#v, want both jobs attempted", runner.calls)
	}
	data, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "keep" {
		t.Fatalf("marker = %q, want previous output preserved", data)
	}
	if _, err := os.Stat(filepath.Join(outputRoot, "bell")); !os.IsNotExist(err) {
		t.Fatalf("partial generated output exists, stat error = %v", err)
	}
}

func TestExecuteRejectsEmptyStagingOutput(t *testing.T) {
	workdir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(workdir, "api", "proto"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workdir, "api", "proto", "bell.proto"), []byte("proto"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(workdir, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workdir, "scripts", "generate-sdk.sh"), []byte("#!/bin/sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(workdir, "generated")
	if err := os.MkdirAll(output, 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(output, "keep.txt")
	if err := os.WriteFile(marker, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	job := generator.BackendJob{Service: "bell", Contract: "protobuf", Source: &manifest.Source{Kind: "protobuf", Path: "api/proto"}}
	_, err := Execute(context.Background(), []generator.BackendJob{job}, Options{
		WorkDir:       workdir,
		OutputDir:     output,
		CommandRunner: noOutputRunner{},
	})
	if err == nil || !strings.Contains(err.Error(), "produced no files") {
		t.Fatalf("Execute() error = %v, want empty staging error", err)
	}
	data, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "keep" {
		t.Fatalf("marker = %q, want previous output preserved", data)
	}
}

func TestCommandsForOpenAPITargets(t *testing.T) {
	workdir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(workdir, "sdk", "typescript", "tool"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(workdir, "sdk", "contract"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workdir, "sdk", "contract", "openapi.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workdir, serviceGeneratorRelativePath), []byte("// test generator\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	job := generator.BackendJob{Service: "atoll", Contract: "openapi", Sources: []manifest.Source{{Kind: "openapi", Path: "sdk/contract/openapi.json"}}, Targets: []string{"kotlin", "go", "typescript", "swift"}}
	commands, err := commandsForJob(workdir, filepath.Join(workdir, "stage"), job)
	if err != nil {
		t.Fatal(err)
	}
	if len(commands) != 4 {
		t.Fatalf("commands = %#v", commands)
	}
	if commands[0].Name != "openapi-generator-cli" || commands[0].Args[4] != "go" {
		t.Fatalf("go command = %#v", commands[0])
	}
	want := []string{"kotlin", "swift", "typescript"}
	for i, target := range want {
		command := commands[i+1]
		if command.Name != "node" || len(command.Args) != 2 || command.Args[0] != serviceGeneratorPath() || command.Args[1] != target {
			t.Fatalf("service command %d = %#v, want node %s", i, command, target)
		}
	}
}

func TestCommandsForMixedKeepOpenAPIGoSeparateFromProtobufGo(t *testing.T) {
	workdir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(workdir, "api", "proto"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workdir, "api", "proto", "service.proto"), []byte("syntax = \"proto3\";"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(workdir, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workdir, "scripts", "generate-sdk.sh"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(workdir, "sdk", "contract"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workdir, "sdk", "contract", "openapi.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	job := generator.BackendJob{
		Service:  "mast",
		Contract: "mixed",
		Sources: []manifest.Source{
			{Kind: "protobuf", Path: "api/proto"},
			{Kind: "openapi", Path: "sdk/contract/openapi.json"},
		},
		Targets: []string{"go"},
	}
	stage := filepath.Join(workdir, "stage")
	commands, err := commandsForJob(workdir, stage, job)
	if err != nil {
		t.Fatal(err)
	}
	if len(commands) != 2 {
		t.Fatalf("commands = %#v, want protobuf and OpenAPI commands", commands)
	}
	if commands[0].Name != "sh" || !containsEnv(commands[0].Env, "SDK_OUTPUT_DIR="+filepath.Join(stage, "mast")) {
		t.Fatalf("protobuf command = %#v, want service staging root", commands[0])
	}
	if commands[1].Name != "openapi-generator-cli" {
		t.Fatalf("OpenAPI command = %#v, want openapi-generator-cli", commands[1])
	}
	wantOpenAPIOutput := filepath.Join(stage, "mast", "openapi-go")
	if got := commands[1].Args[len(commands[1].Args)-1]; got != wantOpenAPIOutput {
		t.Fatalf("OpenAPI output = %q, want isolated %q", got, wantOpenAPIOutput)
	}
	if got := commands[1].Args[len(commands[1].Args)-1]; got == filepath.Join(stage, "mast", "go") {
		t.Fatalf("OpenAPI output shares protobuf Go directory: %q", got)
	}
}

func TestCommandsForProtobufGoFallsBackToBufWithoutServiceScript(t *testing.T) {
	workdir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(workdir, "api", "proto"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workdir, "api", "proto", "service.proto"), []byte("syntax = \"proto3\";"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workdir, "api", "buf.gen.sdk.yaml"), []byte("version: v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	job := generator.BackendJob{
		Service:  "bell",
		Contract: "protobuf",
		Source:   &manifest.Source{Kind: "protobuf", Path: "api/proto"},
		Targets:  []string{"go"},
	}
	commands, err := commandsForJob(workdir, filepath.Join(workdir, "stage"), job)
	if err != nil {
		t.Fatal(err)
	}
	if len(commands) != 1 || commands[0].Name != "buf" {
		t.Fatalf("commands = %#v, want one buf command", commands)
	}
	if got := strings.Join(commands[0].Args, " "); !strings.Contains(got, "generate --path api/proto --template api/buf.gen.sdk.yaml") {
		t.Fatalf("buf args = %q", got)
	}
}

func TestCommandsForProtobufNonGoUseServiceGenerator(t *testing.T) {
	for _, target := range []string{"typescript", "swift", "kotlin"} {
		t.Run(target, func(t *testing.T) {
			workdir := t.TempDir()
			if err := os.MkdirAll(filepath.Join(workdir, "api", "proto"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(workdir, "api", "proto", "service.proto"), []byte("syntax = \"proto3\";"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Join(workdir, "sdk", "typescript", "tool"), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(workdir, serviceGeneratorRelativePath), []byte("// test generator\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			job := generator.BackendJob{
				Service:  "bell",
				Contract: "protobuf",
				Source:   &manifest.Source{Kind: "protobuf", Path: "api/proto"},
				Targets:  []string{target},
			}
			commands, err := commandsForJob(workdir, filepath.Join(workdir, "stage"), job)
			if err != nil {
				t.Fatal(err)
			}
			if len(commands) != 1 || commands[0].Name != "node" || commands[0].Args[1] != target {
				t.Fatalf("commands = %#v, want node target %s", commands, target)
			}
			if !strings.Contains(strings.Join(commands[0].Env, "\x00"), "SDK_OUTPUT_DIR=") {
				t.Fatalf("command env = %#v, want SDK_OUTPUT_DIR", commands[0].Env)
			}
		})
	}
}

func TestCommandsForProtobufNonGoWithoutOwnedGeneratorFailsClearly(t *testing.T) {
	workdir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(workdir, "api", "proto"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workdir, "api", "proto", "service.proto"), []byte("syntax = \"proto3\";"), 0o644); err != nil {
		t.Fatal(err)
	}
	job := generator.BackendJob{Service: "bell", Contract: "protobuf", Source: &manifest.Source{Kind: "protobuf", Path: "api/proto"}, Targets: []string{"typescript"}}
	_, err := commandsForJob(workdir, filepath.Join(workdir, "stage"), job)
	if err == nil || !strings.Contains(err.Error(), "sdk/typescript/tool/generate.mjs") {
		t.Fatalf("error = %v, want service generator guidance", err)
	}
}

func TestCustomProtocolRequiresOwnedExecutor(t *testing.T) {
	workdir := t.TempDir()
	job := generator.BackendJob{
		Service:  "pier",
		Contract: "custom",
		Protocol: "binary-frame",
	}
	_, err := commandsForJob(workdir, filepath.Join(workdir, "stage"), job)
	if err == nil || !strings.Contains(err.Error(), "service-owned scripts/generate-sdk.sh") {
		t.Fatalf("error = %v", err)
	}
}

func TestCommandsForCustomUseServiceScriptPerTarget(t *testing.T) {
	workdir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(workdir, "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(workdir, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workdir, "scripts", "generate-sdk.sh"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	job := generator.BackendJob{
		Service:  "pier",
		Contract: "custom",
		Protocol: "binary-frame",
		Source:   &manifest.Source{Kind: "custom", Path: "api"},
		Targets:  []string{"swift", "go", "typescript", "kotlin"},
	}
	stage := filepath.Join(workdir, "stage")
	commands, err := commandsForJob(workdir, stage, job)
	if err != nil {
		t.Fatal(err)
	}
	if len(commands) != 4 {
		t.Fatalf("commands = %#v, want one command per target", commands)
	}
	wantTargets := []string{"go", "kotlin", "swift", "typescript"}
	for index, command := range commands {
		if command.Name != "sh" || len(command.Args) != 1 || command.Args[0] != "scripts/generate-sdk.sh" {
			t.Fatalf("command %d = %#v, want service script", index, command)
		}
		if !containsEnv(command.Env, "SDK_OUTPUT_DIR="+filepath.Join(stage, "pier")) {
			t.Fatalf("command %d env = %#v, want SDK_OUTPUT_DIR", index, command.Env)
		}
		if !containsEnv(command.Env, "SDK_TARGET="+wantTargets[index]) {
			t.Fatalf("command %d env = %#v, want target %q", index, command.Env, wantTargets[index])
		}
	}
}

func TestCustomProtocolScriptFailureLeavesExistingOutput(t *testing.T) {
	workdir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(workdir, "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(workdir, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workdir, "scripts", "generate-sdk.sh"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	output := filepath.Join(workdir, "generated", "pier")
	if err := os.MkdirAll(output, 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(output, "keep.txt")
	if err := os.WriteFile(marker, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	runner := &recordingRunner{failAt: 2}
	job := generator.BackendJob{
		Service:  "pier",
		Contract: "custom",
		Protocol: "binary-frame",
		Source:   &manifest.Source{Kind: "custom", Path: "api"},
		Targets:  []string{"go", "typescript"},
	}
	if _, err := Execute(context.Background(), []generator.BackendJob{job}, Options{
		WorkDir:       workdir,
		OutputDir:     "generated",
		CommandRunner: runner,
	}); err == nil {
		t.Fatal("Execute() error = nil")
	}
	data, err := os.ReadFile(marker)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "keep" {
		t.Fatalf("marker = %q, want previous output preserved", data)
	}
	if _, err := os.Stat(filepath.Join(output, "generated.txt")); !os.IsNotExist(err) {
		t.Fatalf("partial generated output published, stat error = %v", err)
	}
}

func TestCustomProtocolRejectsUnknownTarget(t *testing.T) {
	workdir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(workdir, "api"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(workdir, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workdir, "scripts", "generate-sdk.sh"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	job := generator.BackendJob{
		Service:  "pier",
		Contract: "custom",
		Protocol: "binary-frame",
		Source:   &manifest.Source{Kind: "custom", Path: "api"},
		Targets:  []string{"ruby"},
	}
	_, err := commandsForJob(workdir, filepath.Join(workdir, "stage"), job)
	if err == nil || !strings.Contains(err.Error(), "unsupported custom SDK target") {
		t.Fatalf("error = %v, want unsupported target error", err)
	}
}

func containsEnv(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func TestValidateCommandRestrictsNodeToOwnedGenerator(t *testing.T) {
	valid := Command{Name: "node", Args: []string{serviceGeneratorPath(), "swift"}}
	if err := validateCommand(valid); err != nil {
		t.Fatalf("validateCommand(valid) error = %v", err)
	}
	for _, command := range []Command{
		{Name: "node", Args: []string{"./arbitrary.mjs", "swift"}},
		{Name: "node", Args: []string{serviceGeneratorPath(), "go"}},
		{Name: "node", Args: []string{serviceGeneratorPath(), "typescript", "extra"}},
	} {
		if err := validateCommand(command); err == nil {
			t.Fatalf("validateCommand(%#v) error = nil", command)
		}
	}
}

func TestExecuteResolvesWorkspaceServiceDirectories(t *testing.T) {
	workspace := t.TempDir()
	for _, service := range []string{"bell", "crate"} {
		root := filepath.Join(workspace, service)
		if err := os.MkdirAll(filepath.Join(root, "api", "proto"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "api", "proto", "service.proto"), []byte("proto"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(root, "scripts"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "scripts", "generate-sdk.sh"), []byte("#!/bin/sh"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	runner := &recordingRunner{}
	jobs := []generator.BackendJob{
		{Service: "crate", Contract: "protobuf", Source: &manifest.Source{Kind: "protobuf", Path: "api/proto"}},
		{Service: "bell", Contract: "protobuf", Source: &manifest.Source{Kind: "protobuf", Path: "api/proto"}},
	}
	results, err := Execute(context.Background(), jobs, Options{WorkspaceRoot: workspace, OutputDir: filepath.Join(workspace, "generated"), CommandRunner: runner})
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 || len(runner.calls) != 2 {
		t.Fatalf("calls = %#v", runner.calls)
	}
	for _, call := range runner.calls {
		if !strings.HasPrefix(call.WorkDir, workspace+string(filepath.Separator)) {
			t.Fatalf("workdir = %q", call.WorkDir)
		}
		if filepath.Base(call.WorkDir) != "bell" && filepath.Base(call.WorkDir) != "crate" {
			t.Fatalf("workdir = %q", call.WorkDir)
		}
	}
	for _, result := range results {
		if len(result.Commands) != 1 || result.Commands[0].WorkDir != filepath.Join(workspace, result.Service) {
			t.Fatalf("result = %#v", result)
		}
	}
	if _, err := os.Stat(filepath.Join(workspace, "generated", "bell", "generated.txt")); err != nil {
		t.Fatalf("workspace output missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(workspace, "generated", "crate", "generated.txt")); err != nil {
		t.Fatalf("workspace output missing: %v", err)
	}
}

func TestExecuteUsesServiceDirectoryResolver(t *testing.T) {
	workspace := t.TempDir()
	serviceRoot := filepath.Join(workspace, "custom-bell-checkout")
	if err := os.MkdirAll(filepath.Join(serviceRoot, "api", "proto"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(serviceRoot, "api", "proto", "service.proto"), []byte("proto"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(serviceRoot, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(serviceRoot, "scripts", "generate-sdk.sh"), []byte("#!/bin/sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	runner := &recordingRunner{}
	job := generator.BackendJob{Service: "bell", Contract: "protobuf", Source: &manifest.Source{Kind: "protobuf", Path: "api/proto"}}
	_, err := Execute(context.Background(), []generator.BackendJob{job}, Options{
		WorkspaceRoot: workspace,
		ServiceDirectoryResolver: func(service string) (string, error) {
			if service != "bell" {
				t.Fatalf("resolver service = %q", service)
			}
			return serviceRoot, nil
		},
		OutputDir:     "generated",
		CommandRunner: runner,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(runner.calls) != 1 || runner.calls[0].WorkDir != serviceRoot {
		t.Fatalf("calls = %#v, want workdir %q", runner.calls, serviceRoot)
	}
}

func TestExecutePreflightsAllJobsBeforeRunningCommands(t *testing.T) {
	workspace := t.TempDir()
	for _, service := range []string{"bell", "crate"} {
		root := filepath.Join(workspace, service)
		if err := os.MkdirAll(filepath.Join(root, "scripts"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "scripts", "generate-sdk.sh"), []byte("#!/bin/sh"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(workspace, "bell", "api", "proto"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "bell", "api", "proto", "service.proto"), []byte("proto"), 0o644); err != nil {
		t.Fatal(err)
	}
	runner := &recordingRunner{}
	jobs := []generator.BackendJob{
		{Service: "bell", Contract: "protobuf", Source: &manifest.Source{Kind: "protobuf", Path: "api/proto"}},
		{Service: "crate", Contract: "protobuf", Source: &manifest.Source{Kind: "protobuf", Path: "missing"}},
	}
	if _, err := Execute(context.Background(), jobs, Options{WorkspaceRoot: workspace, CommandRunner: runner}); err == nil {
		t.Fatal("Execute() error = nil")
	}
	if len(runner.calls) != 0 {
		t.Fatalf("commands ran before preflight completed: %#v", runner.calls)
	}
}

func TestExecuteRejectsServiceOutsideWorkspaceRoot(t *testing.T) {
	workspace := t.TempDir()
	job := generator.BackendJob{Service: "../outside", Contract: "protobuf", Source: &manifest.Source{Kind: "protobuf", Path: "api/proto"}}
	_, err := Execute(context.Background(), []generator.BackendJob{job}, Options{WorkspaceRoot: workspace, CommandRunner: &recordingRunner{}})
	if err == nil || !strings.Contains(err.Error(), "must stay below workspace root") {
		t.Fatalf("error = %v", err)
	}
}
