package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

type catalog struct {
	Version  int `yaml:"version"`
	Defaults struct {
		OutputTemplate        string            `yaml:"output_template"`
		OutputTemplates       map[string]string `yaml:"output_templates"`
		SpecialTargetBackends map[string]string `yaml:"special_target_backends"`
	} `yaml:"defaults"`
	Targets map[string]struct {
		Status        string `yaml:"status"`
		Runtime       string `yaml:"runtime"`
		VersionSource string `yaml:"version_source"`
		Contracts     map[string]struct {
			Status     string `yaml:"status"`
			Executor   string `yaml:"executor"`
			Entrypoint string `yaml:"entrypoint"`
			Check      string `yaml:"check"`
		} `yaml:"contracts"`
	} `yaml:"targets"`
}

type manifest struct {
	Service        string   `yaml:"service"`
	Contract       string   `yaml:"contract"`
	Targets        []string `yaml:"targets"`
	SpecialTargets []string `yaml:"special_targets"`
}

func fail(format string, args ...any) { panic(fmt.Errorf(format, args...)) }

func main() {
	if len(os.Args) != 3 {
		fail("usage: check-backends <backends.yaml> <manifest-dir>")
	}
	var c catalog
	decode(os.Args[1], &c)
	if c.Version != 1 {
		fail("backends.yaml version must be 1")
	}
	if !strings.Contains(c.Defaults.OutputTemplate, "{service}") || !strings.Contains(c.Defaults.OutputTemplate, "{target}") {
		fail("defaults.output_template must include {service} and {target}")
	}
	expectedTargets := []string{"go", "typescript", "swift", "kotlin"}
	gotTargets := make([]string, 0, len(c.Targets))
	for target := range c.Targets {
		gotTargets = append(gotTargets, target)
	}
	sort.Strings(gotTargets)
	wantTargets := append([]string(nil), expectedTargets...)
	sort.Strings(wantTargets)
	if strings.Join(gotTargets, "\x00") != strings.Join(wantTargets, "\x00") {
		fail("target set mismatch: %v", gotTargets)
	}
	for special, backend := range c.Defaults.SpecialTargetBackends {
		if _, ok := c.Targets[backend]; !ok {
			fail("special target %s maps to unknown backend %s", special, backend)
		}
	}
	contracts := []string{"protobuf", "openapi", "mixed", "custom"}
	for _, target := range expectedTargets {
		cfg := c.Targets[target]
		if cfg.Status != "configured" && cfg.Status != "planned" {
			fail("%s.status must be configured or planned", target)
		}
		if cfg.Runtime == "" || cfg.VersionSource == "" {
			fail("%s runtime and version_source are required", target)
		}
		if len(cfg.Contracts) != len(contracts) {
			fail("%s contract set mismatch", target)
		}
		template, ok := c.Defaults.OutputTemplates[target]
		if !ok || template == "" {
			fail("defaults.output_templates.%s is required", target)
		}
		if filepath.IsAbs(template) || strings.Contains(template, "..") || !strings.Contains(template, "{service}") {
			fail("invalid output template %s", target)
		}
		for _, contract := range contracts {
			entry, ok := cfg.Contracts[contract]
			if !ok {
				fail("%s/%s backend is missing", target, contract)
			}
			if entry.Status != "configured" && entry.Status != "planned" {
				fail("%s/%s.status must be configured or planned", target, contract)
			}
			if entry.Executor == "" {
				fail("%s/%s executor is required", target, contract)
			}
			if entry.Executor == "service-script" && (entry.Entrypoint == "" || entry.Check == "") {
				fail("%s/%s service-script entrypoint and check are required", target, contract)
			}
		}
	}
	files, err := filepath.Glob(filepath.Join(os.Args[2], "*.y*ml"))
	if err != nil || len(files) == 0 {
		fail("no manifests found")
	}
	sort.Strings(files)
	for _, path := range files {
		var m manifest
		decode(path, &m)
		seen := map[string]bool{}
		for _, target := range m.Targets {
			seen[target] = true
			if _, ok := c.Targets[target]; !ok {
				fail("%s has unknown target %s", m.Service, target)
			}
		}
		satisfiedBySpecial := map[string]bool{}
		for _, special := range m.SpecialTargets {
			backend, ok := c.Defaults.SpecialTargetBackends[special]
			if !ok {
				fail("%s has unknown special target %s", m.Service, special)
			}
			if _, ok := c.Targets[backend].Contracts[m.Contract]; !ok {
				fail("%s/%s special target %s has no %s backend", m.Service, backend, special, m.Contract)
			}
			satisfiedBySpecial[backend] = true
		}
		for _, target := range expectedTargets {
			if !seen[target] && !satisfiedBySpecial[target] {
				fail("%s missing target %s", m.Service, target)
			}
		}
		for _, target := range m.Targets {
			if _, ok := c.Targets[target].Contracts[m.Contract]; !ok {
				fail("%s/%s has no %s backend", m.Service, target, m.Contract)
			}
			output := c.Defaults.OutputTemplate
			output = strings.ReplaceAll(output, "{service}", m.Service)
			output = strings.ReplaceAll(output, "{target}", target)
			if filepath.IsAbs(output) || strings.Contains(output, "..") {
				fail("invalid output path %s", output)
			}
			if template := c.Defaults.OutputTemplates[target]; filepath.IsAbs(template) || strings.Contains(template, "..") {
				fail("invalid output template %s", target)
			}
		}
	}
	fmt.Printf("SDK backend catalog OK: %d services × %d targets\n", len(files), len(expectedTargets))
}

func decode(path string, value any) {
	data, err := os.ReadFile(path)
	if err != nil {
		fail("read %s: %v", path, err)
	}
	if err := yaml.Unmarshal(data, value); err != nil {
		fail("parse %s: %v", path, err)
	}
}
