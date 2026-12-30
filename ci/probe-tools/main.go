package main

import (
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

type pinnedTools struct {
	BufCLI              string `yaml:"buf_cli"`
	OpenAPIGeneratorCLI string `yaml:"openapi-generator-cli"`
}

type toolProbe struct{ name, command, expected string }

func main() {
	if len(os.Args) < 2 || len(os.Args) > 3 || (len(os.Args) == 3 && os.Args[2] != "--strict") {
		fmt.Fprintln(os.Stderr, "usage: probe-tools <tool-versions.yaml> [--strict]")
		os.Exit(2)
	}
	data, err := os.ReadFile(os.Args[1])
	if err != nil {
		fail(err)
	}
	var pins pinnedTools
	if err := yaml.Unmarshal(data, &pins); err != nil {
		fail(err)
	}
	probes := []toolProbe{
		{name: "buf", command: "buf", expected: pins.BufCLI},
		{name: "openapi-generator-cli", command: "openapi-generator-cli", expected: pins.OpenAPIGeneratorCLI},
		{name: "node", command: "node", expected: "package-lock"},
		{name: "swift", command: "swift", expected: "Package.resolved"},
		{name: "gradle", command: "gradle", expected: "gradle/libs.versions.toml"},
	}
	strict := len(os.Args) == 3 && os.Args[2] == "--strict"
	failures := 0
	for _, probe := range probes {
		path, err := exec.LookPath(probe.command)
		if err != nil {
			fmt.Printf("missing %s (expected %s)\n", probe.name, probe.expected)
			failures++
			continue
		}
		version := commandVersion(probe.command)
		state := "available"
		if probe.name == "buf" || probe.name == "openapi-generator-cli" {
			if probe.expected == "" {
				state = "unlocked"
			} else if !versionMatches(version, probe.expected) {
				state = "version-mismatch"
				failures++
			}
		}
		fmt.Printf("%s %s path=%s version=%s expected=%s\n", state, probe.name, path, version, probe.expected)
	}
	if strict && failures > 0 {
		os.Exit(1)
	}
}

func commandVersion(name string) string {
	output, err := exec.Command(name, "--version").CombinedOutput()
	if err != nil {
		return "unknown"
	}
	text := strings.TrimSpace(string(output))
	re := regexp.MustCompile(`v?[0-9]+\.[0-9]+\.[0-9]+`)
	if match := re.FindString(text); match != "" {
		return strings.TrimPrefix(match, "v")
	}
	return text
}

func versionMatches(actual, expected string) bool {
	return strings.TrimPrefix(actual, "v") == strings.TrimPrefix(expected, "v")
}
func fail(err error) { fmt.Fprintln(os.Stderr, err); os.Exit(2) }
