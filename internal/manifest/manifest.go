package manifest

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"
)

var (
	allowedContracts      = map[string]bool{"protobuf": true, "openapi": true, "mixed": true, "custom": true}
	allowedTransports     = map[string]bool{"connect": true, "grpc": true, "rest": true, "websocket": true, "tcp": true}
	allowedTargets        = map[string]bool{"go": true, "typescript": true, "swift": true, "kotlin": true}
	allowedSpecialTargets = map[string]bool{"react": true}
	allowedProtocols      = map[string]bool{"websocket": true, "tcp": true, "binary-frame": true}
)

// Manifest describes the public contract and generated SDK targets for one service.
// It intentionally contains policy only. Protobuf and transport generators remain
// owned by Buf and their standard plugins.
type Manifest struct {
	Service        string   `yaml:"service" json:"service"`
	Contract       string   `yaml:"contract" json:"contract"`
	Source         *Source  `yaml:"source,omitempty" json:"source,omitempty"`
	Sources        []Source `yaml:"sources,omitempty" json:"sources,omitempty"`
	Protocol       string   `yaml:"protocol,omitempty" json:"protocol,omitempty"`
	Transports     []string `yaml:"transports" json:"transports"`
	Targets        []string `yaml:"targets" json:"targets"`
	SpecialTargets []string `yaml:"special_targets,omitempty" json:"special_targets,omitempty"`
	PublicMethods  []string `yaml:"public_methods,omitempty" json:"public_methods,omitempty"`
	Auth           *Auth    `yaml:"auth,omitempty" json:"auth,omitempty"`
	REST           *REST    `yaml:"rest,omitempty" json:"rest,omitempty"`
	Runtime        *Runtime `yaml:"runtime,omitempty" json:"runtime,omitempty"`
	Package        *Package `yaml:"package,omitempty" json:"package,omitempty"`
}

// Source identifies the contract input consumed by a backend adapter. It is
// optional while manifests are being migrated, but when present it is fully
// validated so a generator job never has to guess the source kind or path.
type Source struct {
	Kind string `yaml:"kind" json:"kind"`
	Path string `yaml:"path" json:"path"`
}

type Auth struct {
	Mode        string `yaml:"mode" json:"mode"`
	AppIDHeader string `yaml:"app_id_header,omitempty" json:"app_id_header,omitempty"`
}

type REST struct {
	Generator string `yaml:"generator" json:"generator"`
	OpenAPI   string `yaml:"openapi,omitempty" json:"openapi,omitempty"`
}

// Runtime identifies the protocol/runtime package used by a generated client.
// It is metadata only. The runtime implementation remains owned by its
// upstream project.
type Runtime struct {
	Name    string `yaml:"name" json:"name"`
	Version string `yaml:"version,omitempty" json:"version,omitempty"`
}

// Package describes the publishable SDK artifact for one service.
type Package struct {
	Name     string `yaml:"name" json:"name"`
	Version  string `yaml:"version,omitempty" json:"version,omitempty"`
	Registry string `yaml:"registry,omitempty" json:"registry,omitempty"`
}

// LoadDir reads all YAML manifests in lexical filename order and validates them.
func LoadDir(dir string) ([]Manifest, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("read manifest directory: %w", err)
	}
	var paths []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		if ext == ".yaml" || ext == ".yml" {
			paths = append(paths, filepath.Join(dir, entry.Name()))
		}
	}
	sort.Strings(paths)
	manifests := make([]Manifest, 0, len(paths))
	seenServices := make(map[string]string, len(paths))
	for _, path := range paths {
		manifest, err := LoadFile(path)
		if err != nil {
			return nil, err
		}
		if previousPath, ok := seenServices[manifest.Service]; ok {
			return nil, fmt.Errorf("duplicate service %q in %s and %s", manifest.Service, previousPath, path)
		}
		seenServices[manifest.Service] = path
		manifests = append(manifests, manifest)
	}
	return manifests, nil
}

func LoadFile(path string) (Manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Manifest{}, fmt.Errorf("read %s: %w", path, err)
	}
	var manifest Manifest
	decoder := yaml.NewDecoder(strings.NewReader(string(data)))
	decoder.KnownFields(true)
	if err := decoder.Decode(&manifest); err != nil {
		return Manifest{}, fmt.Errorf("parse %s: %w", path, err)
	}
	if err := Validate(manifest); err != nil {
		return Manifest{}, fmt.Errorf("validate %s: %w", path, err)
	}
	return manifest, nil
}

func Validate(manifest Manifest) error {
	if strings.TrimSpace(manifest.Service) == "" {
		return errors.New("service is required")
	}
	if strings.IndexFunc(manifest.Service, unicode.IsSpace) >= 0 || strings.ContainsAny(manifest.Service, "/\\") {
		return fmt.Errorf("service %q contains whitespace or a path separator", manifest.Service)
	}
	if !allowedContracts[manifest.Contract] {
		return fmt.Errorf("unsupported contract %q", manifest.Contract)
	}
	if manifest.Source != nil {
		if err := validateSource(manifest.Contract, *manifest.Source, "source"); err != nil {
			return err
		}
	}
	if len(manifest.Sources) > 0 {
		seenSources := make(map[string]struct{}, len(manifest.Sources))
		hasProtobuf, hasOpenAPI := false, false
		for index, source := range manifest.Sources {
			field := fmt.Sprintf("sources[%d]", index)
			if err := validateSource(manifest.Contract, source, field); err != nil {
				return err
			}
			key := source.Kind + "\x00" + source.Path
			if _, exists := seenSources[key]; exists {
				return fmt.Errorf("duplicate %s kind/path %q:%q", field, source.Kind, source.Path)
			}
			seenSources[key] = struct{}{}
			hasProtobuf = hasProtobuf || source.Kind == "protobuf"
			hasOpenAPI = hasOpenAPI || source.Kind == "openapi"
		}
		if manifest.Contract == "mixed" {
			if len(manifest.Sources) < 2 {
				return errors.New("mixed contract sources requires at least two inputs")
			}
			if !hasProtobuf || !hasOpenAPI {
				return errors.New("mixed contract sources requires protobuf and openapi inputs")
			}
		}
	}
	if manifest.Protocol != "" && !allowedProtocols[manifest.Protocol] {
		return fmt.Errorf("unsupported protocol %q", manifest.Protocol)
	}
	if len(manifest.Transports) == 0 {
		return errors.New("at least one transport is required")
	}
	if len(manifest.Targets) == 0 {
		return errors.New("at least one target is required")
	}
	if err := validateUniqueAllowed("transport", manifest.Transports, allowedTransports); err != nil {
		return err
	}
	if err := validateUniqueAllowed("target", manifest.Targets, allowedTargets); err != nil {
		return err
	}
	if err := validateUniqueAllowed("special target", manifest.SpecialTargets, allowedSpecialTargets); err != nil {
		return err
	}
	for _, target := range manifest.SpecialTargets {
		if contains(manifest.Targets, target) {
			return fmt.Errorf("target %q must not be listed in both targets and special_targets", target)
		}
	}
	if manifest.Contract == "openapi" {
		for _, transport := range manifest.Transports {
			if transport != "rest" {
				return fmt.Errorf("openapi contract only supports rest transport, got %q", transport)
			}
		}
	}
	if manifest.Contract == "mixed" && len(manifest.Transports) < 2 {
		return errors.New("mixed contract requires at least two transports")
	}
	if manifest.Contract == "custom" && manifest.Protocol == "" {
		return errors.New("custom contract requires protocol")
	}
	if err := validateSpecialProtocol(manifest); err != nil {
		return err
	}
	if err := validatePublicMethods(manifest.PublicMethods); err != nil {
		return err
	}
	if manifest.REST != nil {
		if !contains(manifest.Transports, "rest") {
			return errors.New("rest configuration requires the rest transport")
		}
		if strings.TrimSpace(manifest.REST.Generator) == "" {
			return errors.New("rest.generator is required")
		}
		if strings.IndexFunc(manifest.REST.Generator, unicode.IsSpace) >= 0 {
			return errors.New("rest.generator cannot contain whitespace")
		}
	}
	if manifest.Auth != nil {
		if strings.TrimSpace(manifest.Auth.Mode) == "" {
			return errors.New("auth.mode is required when auth is configured")
		}
		if strings.IndexFunc(manifest.Auth.Mode, unicode.IsSpace) >= 0 {
			return errors.New("auth.mode cannot contain whitespace")
		}
	}
	if manifest.Runtime != nil {
		if err := validateMetadataName("runtime.name", manifest.Runtime.Name, true); err != nil {
			return err
		}
		if err := validateMetadataName("runtime.version", manifest.Runtime.Version, false); err != nil {
			return err
		}
	}
	if manifest.Package != nil {
		if err := validateMetadataName("package.name", manifest.Package.Name, true); err != nil {
			return err
		}
		if err := validateMetadataName("package.version", manifest.Package.Version, false); err != nil {
			return err
		}
		if err := validateMetadataName("package.registry", manifest.Package.Registry, false); err != nil {
			return err
		}
	}
	return nil
}

func validateSource(contract string, source Source, field string) error {
	if !allowedContracts[source.Kind] {
		return fmt.Errorf("unsupported %s.kind %q", field, source.Kind)
	}
	if strings.TrimSpace(source.Path) == "" {
		return fmt.Errorf("%s.path is required when source is configured", field)
	}
	if strings.IndexFunc(source.Path, unicode.IsSpace) >= 0 {
		return fmt.Errorf("%s.path cannot contain whitespace", field)
	}
	if contract != "mixed" && source.Kind != contract {
		return fmt.Errorf("%s.kind %q does not match contract %q", field, source.Kind, contract)
	}
	if contract == "mixed" && source.Kind != "mixed" && source.Kind != "protobuf" && source.Kind != "openapi" {
		return fmt.Errorf("mixed contract %s.kind must be protobuf, openapi, or mixed, got %q", field, source.Kind)
	}
	return nil
}

func validateSpecialProtocol(manifest Manifest) error {
	hasWebSocket := contains(manifest.Transports, "websocket")
	hasTCP := contains(manifest.Transports, "tcp")
	if (hasWebSocket || hasTCP) && manifest.Protocol == "" {
		return errors.New("websocket and tcp transports require protocol")
	}
	switch manifest.Protocol {
	case "websocket":
		if !hasWebSocket {
			return errors.New("protocol \"websocket\" requires websocket transport")
		}
		if hasTCP {
			return errors.New("protocol \"websocket\" cannot include tcp transport")
		}
	case "tcp":
		if !hasTCP {
			return errors.New("protocol \"tcp\" requires tcp transport")
		}
		if hasWebSocket {
			return errors.New("protocol \"tcp\" cannot include websocket transport")
		}
	case "binary-frame":
		if !hasWebSocket || !hasTCP {
			return errors.New("protocol \"binary-frame\" requires websocket and tcp transports")
		}
	}
	return nil
}

// validatePublicMethods requires a stable service/operation namespace. The
// namespace is deliberately represented as a string so manifests remain easy to
// review and compatible with existing JSON plan consumers.
func validatePublicMethods(values []string) error {
	if err := validateUniqueNames("public method", values); err != nil {
		return err
	}
	for _, value := range values {
		parts := strings.Split(value, "/")
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			return fmt.Errorf("public method %q must use service/operation namespace", value)
		}
		for _, part := range parts {
			if strings.ContainsAny(part, "\\\\") {
				return fmt.Errorf("public method %q contains a path separator", value)
			}
		}
	}
	return nil
}

func validateUniqueNames(kind string, values []string) error {
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		if strings.TrimSpace(value) == "" || strings.IndexFunc(value, unicode.IsSpace) >= 0 {
			return fmt.Errorf("%s %q cannot be blank or contain whitespace", kind, value)
		}
		if seen[value] {
			return fmt.Errorf("duplicate %s %q", kind, value)
		}
		seen[value] = true
	}
	return nil
}

func validateMetadataName(field, value string, required bool) error {
	if value == "" {
		if required {
			return fmt.Errorf("%s is required", field)
		}
		return nil
	}
	if strings.IndexFunc(value, unicode.IsSpace) >= 0 {
		return fmt.Errorf("%s cannot contain whitespace", field)
	}
	return nil
}

func validateUniqueAllowed(kind string, values []string, allowed map[string]bool) error {
	seen := make(map[string]bool, len(values))
	for _, value := range values {
		if !allowed[value] {
			return fmt.Errorf("unsupported %s %q", kind, value)
		}
		if seen[value] {
			return fmt.Errorf("duplicate %s %q", kind, value)
		}
		seen[value] = true
	}
	return nil
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
