package render

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/godrealms/go-apple-sdk/v2/internal/cmd/gen-asc/ir"
)

func TestRenderAll_DryRunAndDeterministic(t *testing.T) {
	doc := &ir.Document{
		Metadata: ir.Metadata{
			SpecVersion: "4.3",
			SpecSHA256:  "deadbeef",
			SpecSource:  "https://example.test/spec.zip",
		},
		Schemas: []ir.Schema{
			{
				Name:       "WidgetState",
				APIName:    "WidgetState",
				Kind:       ir.SchemaKindEnum,
				Underlying: "string",
				EnumValues: []ir.EnumValue{
					{Name: "WidgetStateActive", Value: "ACTIVE"},
					{Name: "WidgetStateInactive", Value: "INACTIVE"},
				},
			},
			{
				Name:    "WidgetResponse",
				APIName: "WidgetResponse",
				Kind:    ir.SchemaKindStruct,
				Fields: []ir.Field{
					{Name: "ID", JSONName: "id", GoType: "string", Required: true},
					{Name: "State", JSONName: "state", GoType: "WidgetState"},
					{Name: "CreatedAt", JSONName: "createdAt", GoType: "*time.Time"},
				},
			},
			{
				Name:    "WidgetCreateRequest",
				APIName: "WidgetCreateRequest",
				Kind:    ir.SchemaKindStruct,
				Fields: []ir.Field{
					{Name: "Name", JSONName: "name", GoType: "string", Required: true},
				},
			},
		},
		Resources: []ir.Resource{
			{
				Name:    "Widgets",
				APIName: "widgets",
				Operations: []ir.Operation{
					{
						Name:         "List",
						HTTPMethod:   "GET",
						PathTemplate: "/v1/widgets",
						ResponseBody: &ir.Type{Name: "WidgetResponse"},
					},
					{
						Name:         "Get",
						HTTPMethod:   "GET",
						PathTemplate: "/v1/widgets/{id}",
						PathParams:   []ir.Field{{Name: "id", JSONName: "id", GoType: "string", Required: true}},
						ResponseBody: &ir.Type{Name: "WidgetResponse"},
					},
					{
						Name:         "Create",
						HTTPMethod:   "POST",
						PathTemplate: "/v1/widgets",
						RequestBody:  &ir.Type{Name: "WidgetCreateRequest"},
						ResponseBody: &ir.Type{Name: "WidgetResponse"},
					},
					{
						Name:         "Delete",
						HTTPMethod:   "DELETE",
						PathTemplate: "/v1/widgets/{id}",
						PathParams:   []ir.Field{{Name: "id", JSONName: "id", GoType: "string", Required: true}},
						NoContent:    true,
					},
					{
						Name:         "GetValues",
						HTTPMethod:   "GET",
						PathTemplate: "/v1/widgets/{id}/values",
						PathParams:   []ir.Field{{Name: "id", JSONName: "id", GoType: "string", Required: true}},
						RawResponse:  true,
					},
				},
			},
		},
	}

	files1, err := RenderAll(doc, Config{DryRun: true})
	if err != nil {
		t.Fatalf("RenderAll #1: %v", err)
	}
	files2, err := RenderAll(doc, Config{DryRun: true})
	if err != nil {
		t.Fatalf("RenderAll #2: %v", err)
	}
	if len(files1) != 5 {
		t.Fatalf("got %d files, want 5", len(files1))
	}
	for i := range files1 {
		if files1[i].Name != files2[i].Name || !bytes.Equal(files1[i].Content, files2[i].Content) {
			t.Errorf("non-deterministic output for %s", files1[i].Name)
		}
	}

	byName := make(map[string]string, len(files1))
	for _, f := range files1 {
		byName[f.Name] = string(f.Content)
	}
	if !strings.Contains(byName["zz_generated_types.go"], `WidgetStateActive`) || !strings.Contains(byName["zz_generated_types.go"], `"ACTIVE"`) {
		t.Errorf("missing enum const in zz_generated_types.go")
	}
	if !strings.Contains(byName["zz_generated_service_wiring.go"], "func (s *Service) Widgets() *WidgetsService") {
		t.Errorf("missing accessor in zz_generated_service_wiring.go")
	}
	if !strings.Contains(byName["zz_generated_widgets.go"], "s.svc.doRaw(ctx, \"GET\"") {
		t.Errorf("missing doRaw call in zz_generated_widgets.go")
	}
	if !strings.Contains(byName["zz_generated_widgets_test.go"], "TestWidgetsService_GetValues_Generated") {
		t.Errorf("missing smoke test in zz_generated_widgets_test.go")
	}
	var gm goldenManifest
	if err := json.Unmarshal([]byte(byName["zz_generated_golden.json"]), &gm); err != nil {
		t.Fatalf("invalid golden json: %v", err)
	}
	if gm.SpecSHA256 != "deadbeef" || len(gm.Services["WidgetsService"].Operations) != 5 {
		t.Errorf("unexpected golden manifest: %+v", gm)
	}
}
