package manifest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func validManifest() Manifest {
	return Manifest{
		Service:    "bell",
		Contract:   "protobuf",
		Transports: []string{"connect", "grpc", "rest"},
		Targets:    []string{"go", "typescript", "swift", "kotlin"},
		REST:       &REST{Generator: "grpc-gateway", OpenAPI: "v2"},
	}
}

func TestValidate(t *testing.T) {
	tests := []struct {
		name string
		edit func(*Manifest)
	}{
		{name: "valid", edit: func(*Manifest) {}},
		{name: "missing service", edit: func(m *Manifest) { m.Service = "" }},
		{name: "service whitespace", edit: func(m *Manifest) { m.Service = "bell service" }},
		{name: "unknown contract", edit: func(m *Manifest) { m.Contract = "graphql" }},
		{name: "source metadata", edit: func(m *Manifest) {
			m.Source = &Source{Kind: "protobuf", Path: "proto/bell/v1/bell.proto"}
		}},
		{name: "source missing kind", edit: func(m *Manifest) {
			m.Source = &Source{Path: "proto/bell/v1/bell.proto"}
		}},
		{name: "source missing path", edit: func(m *Manifest) {
			m.Source = &Source{Kind: "protobuf"}
		}},
		{name: "source kind mismatch", edit: func(m *Manifest) {
			m.Source = &Source{Kind: "openapi", Path: "openapi/bell.yaml"}
		}},
		{name: "openapi rpc", edit: func(m *Manifest) { m.Contract, m.Transports = "openapi", []string{"connect"} }},
		{name: "mixed contract", edit: func(m *Manifest) { m.Contract, m.Transports, m.REST = "mixed", []string{"connect", "grpc"}, nil }},
		{name: "mixed contract requires two transports", edit: func(m *Manifest) { m.Contract, m.Transports, m.REST = "mixed", []string{"grpc"}, nil }},
		{name: "custom contract with protocol", edit: func(m *Manifest) {
			m.Contract, m.Protocol, m.Transports = "custom", "binary-frame", []string{"tcp", "websocket"}
			m.REST = nil
		}},
		{name: "binary-frame mixed with ordinary transports", edit: func(m *Manifest) {
			m.Protocol, m.Transports = "binary-frame", []string{"connect", "tcp", "websocket"}
			m.REST = nil
		}},
		{name: "binary-frame missing tcp", edit: func(m *Manifest) {
			m.Protocol, m.Transports = "binary-frame", []string{"websocket"}
			m.REST = nil
		}},
		{name: "custom contract requires protocol", edit: func(m *Manifest) { m.Contract = "custom" }},
		{name: "special target", edit: func(m *Manifest) { m.SpecialTargets = []string{"react"} }},
		{name: "duplicate special target", edit: func(m *Manifest) { m.SpecialTargets = []string{"react", "react"} }},
		{name: "special target overlaps standard target", edit: func(m *Manifest) { m.SpecialTargets = []string{"typescript"} }},
		{name: "duplicate target", edit: func(m *Manifest) { m.Targets = append(m.Targets, "go") }},
		{name: "rest config without transport", edit: func(m *Manifest) { m.Transports = []string{"connect"} }},
		{name: "blank rest generator", edit: func(m *Manifest) { m.REST.Generator = "  " }},
		{name: "blank auth mode", edit: func(m *Manifest) { m.Auth = &Auth{} }},
		{name: "websocket protocol", edit: func(m *Manifest) {
			m.Protocol = "websocket"
			m.Transports = []string{"websocket"}
			m.REST = nil
		}},
		{name: "tcp protocol", edit: func(m *Manifest) {
			m.Protocol = "tcp"
			m.Transports = []string{"tcp"}
			m.REST = nil
		}},
		{name: "websocket mixed with ordinary transports", edit: func(m *Manifest) {
			m.Protocol = "websocket"
			m.Transports = []string{"connect", "rest", "websocket"}
		}},
		{name: "special transport without protocol", edit: func(m *Manifest) {
			m.Transports = []string{"websocket"}
			m.REST = nil
		}},
		{name: "protocol transport mismatch", edit: func(m *Manifest) {
			m.Protocol = "websocket"
			m.Transports = []string{"tcp"}
			m.REST = nil
		}},
		{name: "two special transports", edit: func(m *Manifest) {
			m.Protocol = "websocket"
			m.Transports = []string{"websocket", "tcp"}
			m.REST = nil
		}},
		{name: "runtime and package metadata", edit: func(m *Manifest) {
			m.Runtime = &Runtime{Name: "connect-go", Version: "v1.0.0"}
			m.Package = &Package{Name: "github.com/luminyra/bell-sdk", Version: "v0.1.0", Registry: "go"}
		}},
		{name: "runtime missing name", edit: func(m *Manifest) {
			m.Runtime = &Runtime{Version: "v1.0.0"}
		}},
		{name: "package missing name", edit: func(m *Manifest) {
			m.Package = &Package{Version: "v0.1.0", Registry: "npm"}
		}},
		{name: "duplicate public method", edit: func(m *Manifest) {
			m.PublicMethods = []string{"GetBell", "GetBell"}
		}},
		{name: "blank public method", edit: func(m *Manifest) {
			m.PublicMethods = []string{"Get Bell"}
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			manifest := validManifest()
			test.edit(&manifest)
			err := Validate(manifest)
			valid := test.name == "valid" || test.name == "source metadata" || test.name == "special target" || test.name == "websocket protocol" || test.name == "tcp protocol" || test.name == "websocket mixed with ordinary transports" || test.name == "runtime and package metadata" || test.name == "mixed contract" || test.name == "custom contract with protocol" || test.name == "binary-frame mixed with ordinary transports"
			if valid && err != nil {
				t.Fatalf("Validate() error = %v", err)
			}
			if !valid && err == nil {
				t.Fatal("Validate() error = nil, want an error")
			}
		})
	}
}

func TestValidateMixedSources(t *testing.T) {
	item := Manifest{
		Service:    "mast",
		Contract:   "mixed",
		Sources:    []Source{{Kind: "openapi", Path: "sdk/contract/openapi.json"}, {Kind: "protobuf", Path: "api/proto/mast/v1"}},
		Transports: []string{"connect", "grpc", "rest"},
		Targets:    []string{"go"},
	}
	if err := Validate(item); err != nil {
		t.Fatalf("Validate(mixed sources) error = %v", err)
	}

	item.Sources = []Source{{Kind: "protobuf", Path: "api/proto/mast/v1"}, {Kind: "protobuf", Path: "api/proto/mast/extra"}}
	if err := Validate(item); err == nil {
		t.Fatal("Validate(mixed sources without openapi) error = nil")
	}

	item.Sources = []Source{{Kind: "protobuf", Path: "api/proto/mast/v1"}}
	if err := Validate(item); err == nil {
		t.Fatal("Validate(mixed with one source) error = nil")
	}

	item.Sources = []Source{{Kind: "protobuf", Path: "api/proto/mast/v1"}, {Kind: "protobuf", Path: "api/proto/mast/v1"}, {Kind: "openapi", Path: "sdk/contract/openapi.json"}}
	if err := Validate(item); err == nil {
		t.Fatal("Validate(mixed duplicate sources) error = nil")
	}
}

func TestSchemaMatchesManifestSurface(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "schemas", "manifest.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(data, &schema); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"service", "contract", "source", "sources", "protocol", "transports", "targets", "special_targets", "public_methods", "auth", "rest", "runtime", "package"} {
		if _, ok := schema.Properties[field]; !ok {
			t.Errorf("schema missing %q property", field)
		}
	}
	var contract struct {
		Enum []string `json:"enum"`
	}
	if err := json.Unmarshal(schema.Properties["contract"], &contract); err != nil {
		t.Fatal(err)
	}
	for _, value := range []string{"protobuf", "openapi", "mixed", "custom"} {
		found := false
		for _, candidate := range contract.Enum {
			if candidate == value {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("schema contract enum missing %q", value)
		}
	}
	var source struct {
		Required []string `json:"required"`
	}
	if err := json.Unmarshal(schema.Properties["source"], &source); err != nil {
		t.Fatal(err)
	}
	if len(source.Required) != 2 || source.Required[0] != "kind" || source.Required[1] != "path" {
		t.Fatalf("schema source required = %v, want kind and path", source.Required)
	}
	if !strings.Contains(string(data), `"binary-frame"`) || !strings.Contains(string(data), `"contains"`) {
		t.Fatal("schema must describe binary-frame and conditional transport rules")
	}
}

func TestLoadFileRejectsUnknownField(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "bell.yaml")
	contents := "service: bell\ncontract: protobuf\ntransports: [grpc]\ntargets: [go]\nextra: true\n"
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadFile(path); err == nil {
		t.Fatal("LoadFile() error = nil, want unknown field error")
	}
}

func TestLoadDirSortsByFilename(t *testing.T) {
	dir := t.TempDir()
	manifest := "contract: protobuf\ntransports: [grpc]\ntargets: [go]\n"
	for name, service := range map[string]string{"02.yaml": "zebra", "01.yaml": "alpha"} {
		contents := "service: " + service + "\n" + manifest
		if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	loaded, err := LoadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded) != 2 || loaded[0].Service != "alpha" || loaded[1].Service != "zebra" {
		t.Fatalf("LoadDir() = %#v, want filename order", loaded)
	}
}

func TestLoadDirRejectsDuplicateServices(t *testing.T) {
	dir := t.TempDir()
	contents := "service: bell\ncontract: protobuf\ntransports: [grpc]\ntargets: [go]\n"
	for _, name := range []string{"first.yaml", "second.yaml"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := LoadDir(dir); err == nil {
		t.Fatal("LoadDir() error = nil, want duplicate service error")
	}
}

func TestValidateNamespacedPublicMethod(t *testing.T) {
	item := validManifest()
	item.PublicMethods = []string{"InboxService/ListInbox", "InboxService/GetUnreadCount"}
	if err := Validate(item); err != nil {
		t.Fatalf("Validate(namespaced public methods) error = %v", err)
	}
	item.PublicMethods = []string{"ListInbox"}
	if err := Validate(item); err == nil {
		t.Fatal("Validate(unnamespaced public method) error = nil")
	}
}

func TestDiscoverPublicMethodsFromRPC(t *testing.T) {
	root := t.TempDir()
	serviceDir := filepath.Join(root, "bell", "sdk", "contract")
	if err := os.MkdirAll(serviceDir, 0o700); err != nil {
		t.Fatal(err)
	}
	data := `{"services":{"v1/bell":{"InboxService":"ListInbox GetUnreadCount"}}}`
	if err := os.WriteFile(filepath.Join(serviceDir, "rpc.json"), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	item := Manifest{Service: "bell", Contract: "protobuf"}
	methods, err := DiscoverPublicMethods(item, root)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"InboxService/GetUnreadCount", "InboxService/ListInbox"}
	if !sameStrings(methods, want) {
		t.Fatalf("DiscoverPublicMethods() = %v, want %v", methods, want)
	}
}

func TestCheckRPCDrift(t *testing.T) {
	root := t.TempDir()
	serviceDir := filepath.Join(root, "bell", "sdk", "contract")
	if err := os.MkdirAll(serviceDir, 0o700); err != nil {
		t.Fatal(err)
	}
	data := `{"services":{"v1/bell":{"InboxService":"ListInbox GetUnreadCount"}}}`
	if err := os.WriteFile(filepath.Join(serviceDir, "rpc.json"), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	item := Manifest{Service: "bell", Contract: "protobuf", PublicMethods: []string{"InboxService/ListInbox", "InboxService/GetUnreadCount"}}
	if err := CheckRPCDrift([]Manifest{item}, root); err != nil {
		t.Fatalf("CheckRPCDrift() error = %v", err)
	}
	item.PublicMethods = []string{"InboxService/ListInbox"}
	if err := CheckRPCDrift([]Manifest{item}, root); err == nil {
		t.Fatal("CheckRPCDrift() error = nil, want drift")
	}
}

func TestDiscoverOpenAPIMethods(t *testing.T) {
	root := t.TempDir()
	serviceDir := filepath.Join(root, "atoll", "sdk", "contract")
	if err := os.MkdirAll(serviceDir, 0o700); err != nil {
		t.Fatal(err)
	}
	data := `{"paths":{"/offers":{"get":{"operationId":"listOffers"}},"/offers/{id}":{"get":{"operationId":"getOffer"}}}}`
	if err := os.WriteFile(filepath.Join(serviceDir, "openapi.json"), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	item := Manifest{Service: "atoll", Contract: "openapi", Source: &Source{Kind: "openapi", Path: "sdk/contract/openapi.json"}}
	methods, err := DiscoverPublicMethods(item, root)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"rest/getOffer", "rest/listOffers"}
	if !sameStrings(methods, want) {
		t.Fatalf("DiscoverPublicMethods() = %v, want %v", methods, want)
	}
}

func TestDiscoverPublicMethodsFromMixedOpenAPI(t *testing.T) {
	root := t.TempDir()
	serviceDir := filepath.Join(root, "mast", "sdk", "contract")
	if err := os.MkdirAll(serviceDir, 0o700); err != nil {
		t.Fatal(err)
	}
	data := `{"paths":{"/snapshot":{"get":{"operationId":"snapshot"}}}}`
	if err := os.WriteFile(filepath.Join(serviceDir, "openapi.json"), []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	item := Manifest{Service: "mast", Contract: "mixed", Sources: []Source{{Kind: "protobuf", Path: "api/proto/mast/v1"}, {Kind: "openapi", Path: "sdk/contract/openapi.json"}}}
	methods, err := DiscoverPublicMethods(item, root)
	if err != nil {
		t.Fatal(err)
	}
	if !sameStrings(methods, []string{"rest/snapshot"}) {
		t.Fatalf("DiscoverPublicMethods() = %v", methods)
	}
}
