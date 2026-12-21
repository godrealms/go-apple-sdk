package render

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/godrealms/go-apple-sdk/v2/internal/cmd/gen-asc/ir"
	"github.com/godrealms/go-apple-sdk/v2/internal/cmd/gen-asc/naming"
)

func renderResourceSmokeTest(doc *ir.Document, r ir.Resource) ([]byte, error) {
	var b strings.Builder
	writeHeader(&b, doc.Metadata)

	if len(r.Operations) == 0 {
		return formatGo("zz_generated_"+naming.SnakeCase(r.APIName)+"_test.go", []byte(b.String()))
	}

	needsIO := false
	needsJSON := false
	for _, op := range r.Operations {
		if op.RequestBody != nil && op.RequestBody.Name != "" {
			needsIO = true
			needsJSON = true
			break
		}
	}

	b.WriteString("import (\n")
	b.WriteString("\t\"context\"\n")
	if needsJSON {
		b.WriteString("\t\"encoding/json\"\n")
	}
	if needsIO {
		b.WriteString("\t\"io\"\n")
	}
	b.WriteString("\t\"net/http\"\n")
	b.WriteString("\t\"testing\"\n")
	b.WriteString(")\n\n")

	for _, op := range r.Operations {
		writeSmokeTestFunc(&b, r, op)
		b.WriteByte('\n')
	}

	return formatGo("zz_generated_"+naming.SnakeCase(r.APIName)+"_test.go", []byte(b.String()))
}

func writeSmokeTestFunc(b *strings.Builder, r ir.Resource, op ir.Operation) {
	wantPath := op.PathTemplate
	for _, pp := range op.PathParams {
		wantPath = strings.ReplaceAll(wantPath, "{"+pp.JSONName+"}", "test-"+pp.JSONName)
	}

	hasBody := op.RequestBody != nil && op.RequestBody.Name != ""
	hasQuery := op.HTTPMethod == "GET" || len(op.QueryParams) > 0

	fmt.Fprintf(b, "func Test%sService_%s_Generated(t *testing.T) {\n", r.Name, op.Name)
	b.WriteString("\tsvc, _ := newTestService(t, http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {\n")
	fmt.Fprintf(b, "\t\tif req.Method != %q {\n", op.HTTPMethod)
	fmt.Fprintf(b, "\t\t\tt.Errorf(\"method = %%q, want %s\", req.Method)\n", op.HTTPMethod)
	b.WriteString("\t\t}\n")
	fmt.Fprintf(b, "\t\tif req.URL.Path != %q {\n", wantPath)
	fmt.Fprintf(b, "\t\t\tt.Errorf(\"path = %%q, want %s\", req.URL.Path)\n", wantPath)
	b.WriteString("\t\t}\n")

	if hasBody {
		b.WriteString("\t\tpayload, err := io.ReadAll(req.Body)\n")
		b.WriteString("\t\tif err != nil || !json.Valid(payload) {\n")
		b.WriteString("\t\t\tt.Errorf(\"invalid request body: err=%v body=%q\", err, string(payload))\n")
		b.WriteString("\t\t}\n")
	}

	switch {
	case op.RawResponse:
		b.WriteString("\t\tw.Header().Set(\"Content-Type\", \"text/csv\")\n")
		b.WriteString("\t\t_, _ = w.Write([]byte(\"ok\"))\n")
	case op.NoContent || op.ResponseBody == nil || op.ResponseBody.Name == "":
		b.WriteString("\t\tw.WriteHeader(http.StatusNoContent)\n")
	default:
		b.WriteString("\t\tw.Header().Set(\"Content-Type\", \"application/json\")\n")
		b.WriteString("\t\t_, _ = w.Write([]byte(`{}`))\n")
	}
	b.WriteString("\t}))\n\n")

	// Build call arguments.
	callArgs := []string{"context.Background()"}
	for _, pp := range op.PathParams {
		callArgs = append(callArgs, fmt.Sprintf("%q", "test-"+pp.JSONName))
	}
	if hasBody {
		callArgs = append(callArgs, fmt.Sprintf("&%s{}", op.RequestBody.Name))
	}
	if hasQuery {
		callArgs = append(callArgs, "nil")
	}

	accessor := fmt.Sprintf("svc.%s().%s(%s)", r.Name, op.Name, strings.Join(callArgs, ", "))
	switch {
	case op.RawResponse:
		fmt.Fprintf(b, "\tgot, err := %s\n", accessor)
		b.WriteString("\tif err != nil {\n")
		fmt.Fprintf(b, "\t\tt.Fatalf(\"%s.%s: %%v\", err)\n", r.Name, op.Name)
		b.WriteString("\t}\n")
		b.WriteString("\tif len(got) == 0 {\n")
		b.WriteString("\t\tt.Fatal(\"expected non-empty raw response\")\n")
		b.WriteString("\t}\n")
	case op.NoContent || op.ResponseBody == nil || op.ResponseBody.Name == "":
		fmt.Fprintf(b, "\tif err := %s; err != nil {\n", accessor)
		fmt.Fprintf(b, "\t\tt.Fatalf(\"%s.%s: %%v\", err)\n", r.Name, op.Name)
		b.WriteString("\t}\n")
	default:
		fmt.Fprintf(b, "\tgot, err := %s\n", accessor)
		b.WriteString("\tif err != nil {\n")
		fmt.Fprintf(b, "\t\tt.Fatalf(\"%s.%s: %%v\", err)\n", r.Name, op.Name)
		b.WriteString("\t}\n")
		b.WriteString("\tif got == nil {\n")
		b.WriteString("\t\tt.Fatal(\"expected non-nil response\")\n")
		b.WriteString("\t}\n")
	}

	b.WriteString("}\n")
}

// goldenManifest is serialized into app-store-connect/zz_generated_golden.json.
type goldenManifest struct {
	SpecVersion string                   `json:"spec_version"`
	SpecSHA256  string                   `json:"spec_sha256"`
	Services    map[string]goldenService `json:"services"`
}

type goldenService struct {
	APIName            string            `json:"api_name"`
	HandWrittenService bool              `json:"hand_written_service,omitempty"`
	Operations         []goldenOperation `json:"operations"`
}

type goldenOperation struct {
	Name       string `json:"name"`
	Method     string `json:"method"`
	Path       string `json:"path"`
	Deprecated bool   `json:"deprecated,omitempty"`
}

func renderGolden(doc *ir.Document, resources []ir.Resource) ([]byte, error) {
	m := goldenManifest{
		SpecVersion: doc.Metadata.SpecVersion,
		SpecSHA256:  doc.Metadata.SpecSHA256,
		Services:    make(map[string]goldenService, len(resources)),
	}
	for _, r := range resources {
		ops := make([]goldenOperation, 0, len(r.Operations))
		for _, op := range r.Operations {
			ops = append(ops, goldenOperation{
				Name:       op.Name,
				Method:     op.HTTPMethod,
				Path:       op.PathTemplate,
				Deprecated: op.Deprecated,
			})
		}
		m.Services[r.Name+"Service"] = goldenService{
			APIName:            r.APIName,
			HandWrittenService: r.HandWrittenService,
			Operations:         ops,
		}
	}
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}
