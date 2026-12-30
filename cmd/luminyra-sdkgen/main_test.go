package main

import (
	"strings"
	"testing"
)

func TestRunExecuteRequiresServiceSources(t *testing.T) {
	err := run([]string{"generate", "-manifest-dir", "../../manifests", "-work-dir", t.TempDir(), "-execute"})
	if err == nil || !strings.Contains(err.Error(), "source path") && !strings.Contains(err.Error(), "resolve atoll workdir") {
		t.Fatalf("run(generate -execute) error = %v, want source preflight error", err)
	}
}

func TestRunRejectsExecuteOutsideGenerate(t *testing.T) {
	err := run([]string{"-execute"})
	if err == nil || !strings.Contains(err.Error(), "only supported with the generate command") {
		t.Fatalf("run(-execute) error = %v, want command boundary error", err)
	}
}

func TestRunRejectsUnknownDriftService(t *testing.T) {
	err := run([]string{"check-drift", "-manifest-dir", "../../manifests", "-service", "missing-service", "-workspace-root", t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "is not present in manifest directory") {
		t.Fatalf("run(check-drift -service missing-service) error = %v, want unknown service error", err)
	}
}

func TestRunRejectsServiceFilterOutsideDriftCheck(t *testing.T) {
	err := run([]string{"-manifest-dir", "../../manifests", "-service", "atoll"})
	if err == nil || !strings.Contains(err.Error(), "only supported with the check-drift command") {
		t.Fatalf("run(-service atoll) error = %v, want command boundary error", err)
	}
}
