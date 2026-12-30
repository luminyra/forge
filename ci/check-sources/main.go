package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/luminyra/sdk-generator/internal/manifest"
)

func main() {
	if len(os.Args) != 3 {
		fail("usage: check-sources <manifest-dir> <workspace-root>")
	}
	manifests, err := manifest.LoadDir(os.Args[1])
	if err != nil {
		fail("load manifests: %v", err)
	}
	workspace, err := filepath.Abs(os.Args[2])
	if err != nil {
		fail("resolve workspace root: %v", err)
	}
	for _, item := range manifests {
		serviceRoot := filepath.Join(workspace, item.Service)
		if err := requireDirectory(serviceRoot); err != nil {
			fail("%s: %v", item.Service, err)
		}
		sources := make([]manifest.Source, 0, len(item.Sources)+1)
		if item.Source != nil {
			sources = append(sources, *item.Source)
		}
		sources = append(sources, item.Sources...)
		for _, source := range sources {
			if err := requireSource(serviceRoot, source.Path); err != nil {
				fail("%s %s: %v", item.Service, source.Path, err)
			}
		}
	}
	fmt.Printf("SDK source path check passed: %d manifests\n", len(manifests))
}

func requireDirectory(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("service directory unavailable: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("service path is not a directory")
	}
	return nil
}

func requireSource(serviceRoot, sourcePath string) error {
	if strings.TrimSpace(sourcePath) == "" || filepath.IsAbs(sourcePath) {
		return fmt.Errorf("source path must be relative")
	}
	root, err := filepath.Abs(serviceRoot)
	if err != nil {
		return fmt.Errorf("resolve service root: %w", err)
	}
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return fmt.Errorf("resolve service root symlinks: %w", err)
	}
	target, err := filepath.Abs(filepath.Join(root, filepath.FromSlash(sourcePath)))
	if err != nil {
		return fmt.Errorf("resolve source path: %w", err)
	}
	rel, err := filepath.Rel(root, target)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("source path escapes service directory")
	}
	resolvedTarget, err := filepath.EvalSymlinks(target)
	if err != nil {
		return fmt.Errorf("source path unavailable: %w", err)
	}
	resolvedRel, err := filepath.Rel(resolvedRoot, resolvedTarget)
	if err != nil || resolvedRel == ".." || strings.HasPrefix(resolvedRel, ".."+string(filepath.Separator)) {
		return fmt.Errorf("source path symlink escapes service directory")
	}
	if _, err := os.Stat(resolvedTarget); err != nil {
		return fmt.Errorf("source path unavailable: %w", err)
	}
	return nil
}

func fail(format string, args ...any) {
	fmt.Fprintf(os.Stderr, "SDK source path check failed: "+format+"\n", args...)
	os.Exit(1)
}
