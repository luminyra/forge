package manifest

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// CheckRPCDrift compares namespaced public_methods in manifests with the
// service-owned sdk/contract/rpc.json allowlist or OpenAPI operationIds. It is
// intentionally read-only and returns a single actionable error on drift.
func CheckRPCDrift(manifests []Manifest, workspaceRoot string) error {
	for _, item := range manifests {
		if len(item.PublicMethods) == 0 {
			continue
		}
		actual, err := DiscoverPublicMethods(item, workspaceRoot)
		if err != nil {
			return fmt.Errorf("%s public method source: %w", item.Service, err)
		}
		expected := sortedUnique(item.PublicMethods)
		if !sameStrings(expected, actual) {
			return fmt.Errorf("%s public_methods drift: manifest=%v source=%v", item.Service, expected, actual)
		}
	}
	return nil
}

// DiscoverPublicMethods reads the service-owned compatibility source and
// returns service/operation names in stable order. Protobuf services use
// sdk/contract/rpc.json, while OpenAPI services use the operationId field.
func DiscoverPublicMethods(item Manifest, workspaceRoot string) ([]string, error) {
	// OpenAPI-first services and mixed services without a public RPC allowlist
	// derive their methods from operationId. Mixed services may still provide a
	// sdk/contract/rpc.json file for a separate control-plane allowlist.
	if item.Contract == "openapi" {
		path, ok := sourcePath(item, "openapi")
		if !ok {
			return nil, fmt.Errorf("openapi source is required")
		}
		return discoverOpenAPIMethods(filepath.Join(workspaceRoot, item.Service, path))
	}
	rpcPath := filepath.Join(workspaceRoot, item.Service, "sdk", "contract", "rpc.json")
	data, err := os.ReadFile(rpcPath)
	if err != nil {
		if item.Contract == "mixed" {
			if path, ok := sourcePath(item, "openapi"); ok {
				return discoverOpenAPIMethods(filepath.Join(workspaceRoot, item.Service, path))
			}
		}
		return nil, fmt.Errorf("read %s: %w", rpcPath, err)
	}
	var value struct {
		Services map[string]map[string]string `json:"services"`
	}
	if err := json.Unmarshal(data, &value); err != nil {
		return nil, fmt.Errorf("parse %s: %w", rpcPath, err)
	}
	methods := make([]string, 0)
	for _, service := range value.Services {
		for name, list := range service {
			for _, operation := range strings.Fields(list) {
				methods = append(methods, name+"/"+operation)
			}
		}
	}
	if len(methods) == 0 && item.Contract == "mixed" {
		if path, ok := sourcePath(item, "openapi"); ok {
			return discoverOpenAPIMethods(filepath.Join(workspaceRoot, item.Service, path))
		}
	}
	if len(methods) == 0 {
		return nil, fmt.Errorf("%s contains no services allowlist", rpcPath)
	}
	return sortedUnique(methods), nil
}

func sourcePath(item Manifest, kind string) (string, bool) {
	for _, source := range item.Sources {
		if source.Kind == kind {
			return source.Path, true
		}
	}
	if item.Source != nil && item.Source.Kind == kind {
		return item.Source.Path, true
	}
	return "", false
}

func discoverOpenAPIMethods(path string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	var document struct {
		Paths map[string]map[string]struct {
			OperationID string `json:"operationId"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(data, &document); err != nil {
		return nil, fmt.Errorf("parse %s: %w", path, err)
	}
	methods := make([]string, 0)
	for _, pathItem := range document.Paths {
		for _, operation := range pathItem {
			if operation.OperationID != "" {
				methods = append(methods, "rest/"+operation.OperationID)
			}
		}
	}
	if len(methods) == 0 {
		return nil, fmt.Errorf("%s contains no operationId values", path)
	}
	return sortedUnique(methods), nil
}

func sortedUnique(values []string) []string {
	result := append([]string(nil), values...)
	sort.Strings(result)
	out := result[:0]
	for _, value := range result {
		if len(out) == 0 || out[len(out)-1] != value {
			out = append(out, value)
		}
	}
	return out
}

func sameStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}
