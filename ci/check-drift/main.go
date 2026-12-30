package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"gopkg.in/yaml.v3"
)

type driftCatalog struct { Targets map[string]any `yaml:"targets"` }

func main() {
	if len(os.Args) != 3 { panic("usage: check-drift <manifest-dir> <backends.yaml>") }
	var catalog driftCatalog; decodeDrift(os.Args[2], &catalog)
	targets := make([]string, 0, len(catalog.Targets)); for target := range catalog.Targets { targets = append(targets, target) }; sort.Strings(targets)
	files, err := filepath.Glob(filepath.Join(os.Args[1], "*.y*ml")); if err != nil { panic(err) }; sort.Strings(files)
	for _, path := range files {
		var item struct { Service string `yaml:"service"`; Contract string `yaml:"contract"`; Targets []string `yaml:"targets"` }
		decodeDrift(path, &item); listed := map[string]bool{}; for _, target := range item.Targets { listed[target] = true }
		for _, target := range targets { if !listed[target] { panic(fmt.Sprintf("%s missing target %s", item.Service, target)) }; fmt.Printf("%s|%s|%s\n", item.Service, item.Contract, target) }
	}
}

func decodeDrift(path string, value any) { data, err := os.ReadFile(path); if err != nil { panic(err) }; if err := yaml.Unmarshal(data, value); err != nil { panic(err) } }
