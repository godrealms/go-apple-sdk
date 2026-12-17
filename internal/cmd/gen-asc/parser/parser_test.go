package parser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/godrealms/go-apple-sdk/v2/internal/cmd/gen-asc/ir"
	"github.com/godrealms/go-apple-sdk/v2/internal/cmd/gen-asc/skip"
	"github.com/godrealms/go-apple-sdk/v2/internal/cmd/gen-asc/spec"
)

func TestParse_MinimalFixture(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "minimal_spec.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	doc, err := Parse(data)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}

	// Metadata is populated by main.go in Task 10; Parse itself only
	// deals with spec contents.

	if got, want := len(doc.Resources), 2; got != want {
		t.Fatalf("resources = %d, want %d (names: %v)", got, want, resourceNames(doc.Resources))
	}

	apps := findResource(t, doc.Resources, "apps")
	if got, want := apps.Name, "Apps"; got != want {
		t.Errorf("apps.Name = %q, want %q", got, want)
	}
	if got, want := len(apps.Operations), 5; got != want {
		t.Errorf("apps ops = %d, want %d", got, want)
	}

	// Assert each operation's name/verb/path so a regression in
	// operationName cannot silently pass.
	wantOps := []struct {
		Name, HTTPMethod, PathTemplate string
	}{
		{"List", "GET", "/v1/apps"},
		{"Delete", "DELETE", "/v1/apps/{id}"},
		{"Get", "GET", "/v1/apps/{id}"},
		{"Update", "PATCH", "/v1/apps/{id}"},
		{"GetRelationshipsAppInfos", "GET", "/v1/apps/{id}/relationships/appInfos"},
	}
	if len(apps.Operations) == len(wantOps) {
		for i, w := range wantOps {
			got := apps.Operations[i]
			if got.Name != w.Name || got.HTTPMethod != w.HTTPMethod || got.PathTemplate != w.PathTemplate {
				t.Errorf("apps.Operations[%d] = (%q,%q,%q), want (%q,%q,%q)",
					i, got.Name, got.HTTPMethod, got.PathTemplate, w.Name, w.HTTPMethod, w.PathTemplate)
			}
		}
	}

	reports := findResource(t, doc.Resources, "analyticsReports")
	if got, want := reports.Name, "AnalyticsReports"; got != want {
		t.Errorf("reports.Name = %q, want %q", got, want)
	}
	if got, want := len(reports.Operations), 1; got != want {
		t.Errorf("reports ops = %d, want %d", got, want)
	}
}

// helpers

func findResource(t *testing.T, rs []ir.Resource, apiName string) ir.Resource {
	t.Helper()
	for _, r := range rs {
		if r.APIName == apiName {
			return r
		}
	}
	t.Fatalf("resource %q not found, have %v", apiName, resourceNames(rs))
	return ir.Resource{}
}

func resourceNames(rs []ir.Resource) []string {
	out := make([]string, len(rs))
	for i, r := range rs {
		out[i] = r.APIName
	}
	return out
}

// TestParse_SkipsHandWrittenResources verifies the WithSkipSet
// option drops resources whose API name appears in the skip set.
func TestParse_SkipsHandWrittenResources(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "minimal_spec.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	skipSet, err := skip.Load(filepath.Join("testdata", "skip_apps.txt"))
	if err != nil {
		t.Fatalf("skip.Load: %v", err)
	}
	doc, err := Parse(data, WithSkipSet(skipSet))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	// "apps" should be filtered; only "analyticsReports" survives.
	if got, want := len(doc.Resources), 1; got != want {
		t.Fatalf("resources = %d, want %d (names: %v)", got, want, resourceNames(doc.Resources))
	}
	if doc.Resources[0].APIName != "analyticsReports" {
		t.Errorf("surviving resource = %q, want analyticsReports", doc.Resources[0].APIName)
	}
}

// TestParse_NilSkipSet confirms WithSkipSet(nil) is a no-op so
// callers can pass conditional options without branching.
func TestParse_NilSkipSet(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "minimal_spec.json"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	doc, err := Parse(data, WithSkipSet(nil))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if got, want := len(doc.Resources), 2; got != want {
		t.Errorf("resources = %d, want %d (nil skip set should not filter)", got, want)
	}
}

// TestParse_MissingOpenAPI exercises the decodeRaw guard for a spec
// that lacks the top-level "openapi" key.
func TestParse_MissingOpenAPI(t *testing.T) {
	_, err := Parse([]byte(`{"paths": {"/v1/foo": {}}}`))
	if err == nil {
		t.Fatal("expected error for missing openapi version")
	}
	if !strings.Contains(err.Error(), "openapi") {
		t.Errorf("err = %v, want it to mention 'openapi'", err)
	}
}

// TestParse_NoPaths exercises the decodeRaw guard for a spec with
// an empty paths map.
func TestParse_NoPaths(t *testing.T) {
	_, err := Parse([]byte(`{"openapi": "3.0.1", "paths": {}}`))
	if err == nil {
		t.Fatal("expected error for empty paths")
	}
	if !strings.Contains(err.Error(), "paths") {
		t.Errorf("err = %v, want it to mention 'paths'", err)
	}
}

// TestParse_MalformedJSON triggers the json.Unmarshal failure path
// in decodeRaw.
func TestParse_MalformedJSON(t *testing.T) {
	_, err := Parse([]byte(`{not json`))
	if err == nil {
		t.Fatal("expected error for malformed JSON")
	}
}

// TestOperationName_VerbCoverage exercises every branch of
// operationName + verbPrefix on a synthetic resource so a
// regression in the canonical-name table cannot pass silently.
func TestOperationName_VerbCoverage(t *testing.T) {
	cases := []struct {
		path, verb, want string
	}{
		// Canonical fast paths
		{"/v1/widgets", "GET", "List"},
		{"/v1/widgets", "POST", "Create"},
		{"/v1/widgets/{id}", "GET", "Get"},
		{"/v1/widgets/{id}", "PATCH", "Update"},
		{"/v1/widgets/{id}", "PUT", "Replace"},
		{"/v1/widgets/{id}", "DELETE", "Delete"},
		// Fallback paths exercise verbPrefix for every verb
		{"/v1/widgets/{id}/actions/refresh", "GET", "GetActionsRefresh"},
		{"/v1/widgets/{id}/actions/refresh", "POST", "CreateActionsRefresh"},
		{"/v1/widgets/{id}/actions/refresh", "PATCH", "UpdateActionsRefresh"},
		{"/v1/widgets/{id}/actions/refresh", "PUT", "ReplaceActionsRefresh"},
		{"/v1/widgets/{id}/actions/refresh", "DELETE", "DeleteActionsRefresh"},
		// verbPrefix default branch (unknown verb)
		{"/v1/widgets/{id}/actions/refresh", "OPTIONS", "OptionsActionsRefresh"},
	}
	for _, c := range cases {
		got := operationName("widgets", pathOp{Path: c.path, Verb: c.verb, Op: &rawOperation{}})
		if got != c.want {
			t.Errorf("operationName(%q, %q) = %q, want %q", c.path, c.verb, got, c.want)
		}
	}
}

func TestParse_MultiVersionAndVendoredSpecNoMethodCollisions(t *testing.T) {
	multiSpec := []byte(`{
		"openapi": "3.0.1",
		"paths": {
			"/v1/inAppPurchases/{id}": {"get": {"deprecated": true}},
			"/v2/inAppPurchases": {"post": {}},
			"/v2/inAppPurchases/{id}": {"get": {}, "patch": {}, "delete": {}},
			"/v3/appPricePoints/{id}": {"get": {}}
		}
	}`)
	doc, err := Parse(multiSpec)
	if err != nil {
		t.Fatalf("Parse multiSpec: %v", err)
	}
	iap := findResource(t, doc.Resources, "inAppPurchases")
	names := make(map[string]string)
	for _, op := range iap.Operations {
		if prev, dup := names[op.Name]; dup {
			t.Fatalf("duplicate method name %q for %s and %s", op.Name, prev, op.PathTemplate)
		}
		names[op.Name] = op.PathTemplate
	}
	if names["Get"] != "/v2/inAppPurchases/{id}" || names["GetV1"] != "/v1/inAppPurchases/{id}" {
		t.Errorf("unexpected v1/v2 disambiguation: %+v", names)
	}

	// Ensure multi-digit versions compare numerically ("v10" > "v2").
	v10Spec := []byte(`{
		"openapi": "3.0.1",
		"info": {"title": "t", "version": "1"},
		"paths": {
			"/v2/widgets/{id}": {"get": {}},
			"/v10/widgets/{id}": {"get": {}}
		}
	}`)
	v10Doc, err := Parse(v10Spec)
	if err != nil {
		t.Fatalf("Parse v10Spec: %v", err)
	}
	widgets := findResource(t, v10Doc.Resources, "widgets")
	wNames := make(map[string]string)
	for _, op := range widgets.Operations {
		wNames[op.Name] = op.PathTemplate
	}
	if wNames["Get"] != "/v10/widgets/{id}" || wNames["GetV2"] != "/v2/widgets/{id}" {
		t.Errorf("numeric version comparison failed: %+v", wNames)
	}
	pp := findResource(t, doc.Resources, "appPricePoints")
	if len(pp.Operations) != 1 || pp.Operations[0].Name != "Get" || pp.Operations[0].APIVersion != "v3" {
		t.Errorf("unexpected v3 appPricePoints ops: %+v", pp.Operations)
	}

	// Verify real vendored OpenAPI 4.3 spec parses v2/v3 endpoints and produces zero intra-resource collisions.
	realDoc, err := Parse(spec.File)
	if err != nil {
		t.Fatalf("Parse vendored spec: %v", err)
	}
	sawV2, sawV3 := false, false
	for _, r := range realDoc.Resources {
		seen := make(map[string]string, len(r.Operations))
		for _, op := range r.Operations {
			if op.APIVersion == "v2" {
				sawV2 = true
			}
			if op.APIVersion == "v3" {
				sawV3 = true
			}
			if prev, dup := seen[op.Name]; dup {
				t.Errorf("resource %q duplicate method %q (%s vs %s)", r.APIName, op.Name, prev, op.PathTemplate)
			}
			seen[op.Name] = op.HTTPMethod + " " + op.PathTemplate
		}
	}
	if !sawV2 || !sawV3 {
		t.Errorf("expected both v2 and v3 operations in vendored spec (sawV2=%v, sawV3=%v)", sawV2, sawV3)
	}

	// All-deprecated multi-digit version collision must still prefer v10 over v2.
	depSpec := []byte(`{
		"openapi": "3.0.1",
		"paths": {
			"/v2/legacyItems/{id}": {"get": {"deprecated": true}},
			"/v10/legacyItems/{id}": {"get": {"deprecated": true}},
			"/v1/legacyItems/{id}/children": {"get": {}},
			"/v1/legacyItems/{id}/children/{childId}": {"get": {}}
		}
	}`)
	depDoc, err := Parse(depSpec)
	if err != nil {
		t.Fatalf("Parse depSpec: %v", err)
	}
	legacy := findResource(t, depDoc.Resources, "legacyItems")
	lNames := make(map[string]string)
	for _, op := range legacy.Operations {
		if prev, dup := lNames[op.Name]; dup {
			t.Fatalf("duplicate method %q (%s vs %s)", op.Name, prev, op.PathTemplate)
		}
		lNames[op.Name] = op.PathTemplate
	}
	if lNames["Get"] != "/v10/legacyItems/{id}" || lNames["GetV2"] != "/v2/legacyItems/{id}" {
		t.Errorf("all-deprecated version disambiguation failed: %+v", lNames)
	}

	// Cross-bucket collision: disambiguating Get -> GetV1 must not collide with
	// an existing sub-resource operation already named GetV1.
	crossSpec := []byte(`{
		"openapi": "3.0.1",
		"paths": {
			"/v1/widgets/{id}": {"get": {"deprecated": true}},
			"/v2/widgets/{id}": {"get": {}},
			"/v2/widgets/{id}/v1": {"get": {}}
		}
	}`)
	crossDoc, err := Parse(crossSpec)
	if err != nil {
		t.Fatalf("Parse crossSpec: %v", err)
	}
	cw := findResource(t, crossDoc.Resources, "widgets")
	cNames := make(map[string]string, len(cw.Operations))
	for _, op := range cw.Operations {
		if prev, dup := cNames[op.Name]; dup {
			t.Fatalf("cross-bucket duplicate method %q (%s vs %s)", op.Name, prev, op.PathTemplate)
		}
		cNames[op.Name] = op.PathTemplate
	}
	if cNames["Get"] != "/v2/widgets/{id}" ||
		cNames["GetV1"] != "/v2/widgets/{id}/v1" ||
		cNames["GetV1_2"] != "/v1/widgets/{id}" {
		t.Errorf("unexpected cross-bucket disambiguation: %+v", cNames)
	}
}
