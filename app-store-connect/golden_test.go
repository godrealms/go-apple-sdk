package AppStoreConnect

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/godrealms/go-apple-sdk/v2/internal/cmd/gen-asc/spec"
)

type goldenManifestFile struct {
	SpecVersion string                       `json:"spec_version"`
	SpecSHA256  string                       `json:"spec_sha256"`
	Services    map[string]goldenServiceFile `json:"services"`
}

type goldenServiceFile struct {
	APIName            string                `json:"api_name"`
	HandWrittenService bool                  `json:"hand_written_service"`
	Operations         []goldenOperationFile `json:"operations"`
}

type goldenOperationFile struct {
	Name       string `json:"name"`
	Method     string `json:"method"`
	Path       string `json:"path"`
	Deprecated bool   `json:"deprecated"`
}

func loadGoldenManifest(t *testing.T) goldenManifestFile {
	t.Helper()
	data, err := os.ReadFile("zz_generated_golden.json")
	if err != nil {
		t.Fatalf("read zz_generated_golden.json: %v", err)
	}
	var m goldenManifestFile
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatalf("unmarshal zz_generated_golden.json: %v", err)
	}
	return m
}

// TestGoldenFreshness verifies that zz_generated_golden.json was generated
// from the exact vendored OpenAPI spec currently locked in spec/version.go.
func TestGoldenFreshness(t *testing.T) {
	m := loadGoldenManifest(t)
	if m.SpecVersion != spec.SpecVersion {
		t.Errorf("golden spec_version = %q, want %q (re-run `make gen`)", m.SpecVersion, spec.SpecVersion)
	}
	if m.SpecSHA256 != spec.SpecSHA256 {
		t.Errorf("golden spec_sha256 = %q, want %q (re-run `make gen`)", m.SpecSHA256, spec.SpecSHA256)
	}
	sum := sha256.Sum256(spec.File)
	actualSHA := hex.EncodeToString(sum[:])
	if m.SpecSHA256 != actualSHA {
		t.Errorf("golden spec_sha256 = %q, actual vendored spec sha256 = %q (re-run `make gen`)", m.SpecSHA256, actualSHA)
	}
}

// TestGoldenServiceMethodsExist checks via reflection that every service and
// operation recorded in zz_generated_golden.json is wired on *Service and
// exposes a callable method.
func TestGoldenServiceMethodsExist(t *testing.T) {
	m := loadGoldenManifest(t)
	if len(m.Services) == 0 {
		t.Fatal("golden manifest contains no services")
	}

	svc := New(Config{Authorizer: noopAuthorizer})
	svcVal := reflect.ValueOf(svc)

	for svcName, entry := range m.Services {
		accessorName := svcName[:len(svcName)-len("Service")]
		accessor := svcVal.MethodByName(accessorName)
		if !accessor.IsValid() {
			t.Errorf("Service.%s() accessor missing for %s (%s)", accessorName, svcName, entry.APIName)
			continue
		}
		res := accessor.Call(nil)
		if len(res) != 1 || res[0].IsNil() {
			t.Errorf("Service.%s() returned nil", accessorName)
			continue
		}
		subSvc := res[0]
		for _, op := range entry.Operations {
			method := subSvc.MethodByName(op.Name)
			if !method.IsValid() {
				t.Errorf("%s.%s missing (%s %s)", svcName, op.Name, op.Method, op.Path)
			}
		}
	}

	// Ensure zz_generated_types.go and zz_generated_service_wiring.go exist.
	for _, f := range []string{"zz_generated_types.go", "zz_generated_service_wiring.go"} {
		if _, err := os.Stat(filepath.Clean(f)); err != nil {
			t.Errorf("expected generated file %s: %v", f, err)
		}
	}
}
