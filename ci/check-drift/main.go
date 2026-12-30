package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"gopkg.in/yaml.v3"
)

type driftCatalog struct {
	Targets  map[string]any `yaml:"targets"`
	Defaults struct {
		SpecialTargetBackends map[string]string `yaml:"special_target_backends"`
	} `yaml:"defaults"`
}

func main() {
	if len(os.Args) != 3 {
		panic("usage: check-drift <manifest-dir> <backends.yaml>")
	}
	var catalog driftCatalog
	decodeDrift(os.Args[2], &catalog)
	targets := make([]string, 0, len(catalog.Targets))
	for target := range catalog.Targets {
		targets = append(targets, target)
	}
	sort.Strings(targets)
	files, err := filepath.Glob(filepath.Join(os.Args[1], "*.y*ml"))
	if err != nil {
		panic(err)
	}
	sort.Strings(files)
	for _, path := range files {
		var item struct {
			Service        string   `yaml:"service"`
			Contract       string   `yaml:"contract"`
			Targets        []string `yaml:"targets"`
			SpecialTargets []string `yaml:"special_targets"`
		}
		decodeDrift(path, &item)
		listed := map[string]bool{}
		for _, target := range item.Targets {
			listed[target] = true
		}
		satisfiedBySpecial := map[string]bool{}
		for _, special := range item.SpecialTargets {
			backend, ok := catalog.Defaults.SpecialTargetBackends[special]
			if !ok {
				panic(fmt.Sprintf("%s has unknown special target %s", item.Service, special))
			}
			satisfiedBySpecial[backend] = true
		}
		for _, target := range targets {
			if !listed[target] && !satisfiedBySpecial[target] {
				panic(fmt.Sprintf("%s missing target %s", item.Service, target))
			}
			// Special targets are service-owned and therefore do not appear in
			// the central backend matrix. Rollout checks their SDK directory.
			if !listed[target] {
				continue
			}
			fmt.Printf("%s|%s|%s\n", item.Service, item.Contract, target)
		}
	}
}

func decodeDrift(path string, value any) {
	data, err := os.ReadFile(path)
	if err != nil {
		panic(err)
	}
	if err := yaml.Unmarshal(data, value); err != nil {
		panic(err)
	}
}
