package render

import (
	"fmt"
	"strings"

	"github.com/godrealms/go-apple-sdk/v2/internal/cmd/gen-asc/ir"
	"github.com/godrealms/go-apple-sdk/v2/internal/cmd/gen-asc/naming"
)

func renderServiceWiring(doc *ir.Document, resources []ir.Resource) ([]byte, error) {
	var b strings.Builder
	writeHeader(&b, doc.Metadata)

	var genResources []ir.Resource
	for _, r := range resources {
		if r.HandWrittenService {
			continue
		}
		genResources = append(genResources, r)
	}

	b.WriteString("// generatedServices holds sub-service instances generated from Apple's\n")
	b.WriteString("// OpenAPI specification and embedded on [Service].\n")
	b.WriteString("type generatedServices struct {\n")
	for _, r := range genResources {
		fmt.Fprintf(&b, "\t%s *%sService\n", fieldVarName(r.Name), r.Name)
	}
	b.WriteString("}\n\n")

	b.WriteString("func (s *Service) initGeneratedServices() {\n")
	for _, r := range genResources {
		fmt.Fprintf(&b, "\ts.%s = &%sService{svc: s}\n", fieldVarName(r.Name), r.Name)
	}
	b.WriteString("}\n\n")

	for _, r := range genResources {
		fmt.Fprintf(&b, "// %s returns the %sService sub-service for the %q resource.\n", r.Name, r.Name, r.APIName)
		fmt.Fprintf(&b, "func (s *Service) %s() *%sService { return s.%s }\n\n", r.Name, r.Name, fieldVarName(r.Name))
	}

	return formatGo("zz_generated_service_wiring.go", []byte(b.String()))
}

func fieldVarName(goName string) string {
	// Prefix with gen to guarantee zero field collisions with hand-written Service fields.
	return "gen" + goName
}

func renderResourceService(doc *ir.Document, r ir.Resource) ([]byte, error) {
	var b strings.Builder
	writeHeader(&b, doc.Metadata)

	if len(r.Operations) > 0 {
		b.WriteString("import \"context\"\n\n")
	}

	if !r.HandWrittenService {
		fmt.Fprintf(&b, "// %sService exposes the %q resource on App Store Connect.\n", r.Name, r.APIName)
		if r.DocURL != "" {
			fmt.Fprintf(&b, "//\n// See %s\n", r.DocURL)
		}
		fmt.Fprintf(&b, "type %sService struct {\n\tsvc *Service\n}\n\n", r.Name)
	}

	for _, op := range r.Operations {
		writeOperationMethod(&b, r, op)
		b.WriteByte('\n')
	}

	return formatGo("zz_generated_"+naming.SnakeCase(r.APIName)+".go", []byte(b.String()))
}

func writeOperationMethod(b *strings.Builder, r ir.Resource, op ir.Operation) {
	if op.Summary != "" {
		fmt.Fprintf(b, "// %s %s\n", op.Name, op.Summary)
	} else {
		fmt.Fprintf(b, "// %s calls %s %s.\n", op.Name, op.HTTPMethod, op.PathTemplate)
	}
	fmt.Fprintf(b, "//\n// %s %s\n", op.HTTPMethod, op.PathTemplate)
	if op.DocURL != "" {
		fmt.Fprintf(b, "// See %s\n", op.DocURL)
	}
	if op.Deprecated {
		fmt.Fprintf(b, "//\n// Deprecated: Apple marked %s %s as deprecated in the OpenAPI specification.\n", op.HTTPMethod, op.PathTemplate)
	}

	// Build parameter list: (ctx context.Context, [pathParams...], [body *Req], [query *Query])
	params := []string{"ctx context.Context"}
	for _, pp := range op.PathParams {
		params = append(params, fmt.Sprintf("%s %s", pp.Name, pp.GoType))
	}
	hasBody := op.RequestBody != nil && op.RequestBody.Name != ""
	if hasBody {
		params = append(params, fmt.Sprintf("body *%s", op.RequestBody.Name))
	}
	hasQuery := op.HTTPMethod == "GET" || len(op.QueryParams) > 0
	if hasQuery {
		params = append(params, "query *Query")
	}

	// Return signature
	var retSig string
	switch {
	case op.RawResponse:
		retSig = "([]byte, error)"
	case op.NoContent || op.ResponseBody == nil || op.ResponseBody.Name == "":
		retSig = "error"
	default:
		retSig = fmt.Sprintf("(*%s, error)", op.ResponseBody.Name)
	}

	fmt.Fprintf(b, "func (s *%sService) %s(%s) %s {\n",
		r.Name, op.Name, strings.Join(params, ", "), retSig)

	// Guard required path params and request body.
	for _, pp := range op.PathParams {
		fmt.Fprintf(b, "\tif isBlank(%s) {\n", pp.Name)
		if retSig == "error" {
			fmt.Fprintf(b, "\t\treturn &ClientError{Message: %q}\n", fmt.Sprintf("%s.%s: %s is required", r.Name, op.Name, pp.Name))
		} else {
			fmt.Fprintf(b, "\t\treturn nil, &ClientError{Message: %q}\n", fmt.Sprintf("%s.%s: %s is required", r.Name, op.Name, pp.Name))
		}
		b.WriteString("\t}\n")
	}
	if hasBody {
		b.WriteString("\tif body == nil {\n")
		if retSig == "error" {
			fmt.Fprintf(b, "\t\treturn &ClientError{Message: %q}\n", fmt.Sprintf("%s.%s: body is required", r.Name, op.Name))
		} else {
			fmt.Fprintf(b, "\t\treturn nil, &ClientError{Message: %q}\n", fmt.Sprintf("%s.%s: body is required", r.Name, op.Name))
		}
		b.WriteString("\t}\n")
	}

	pathExpr := buildPathExpr(op.PathTemplate, op.PathParams)
	queryExpr := "nil"
	if hasQuery {
		queryExpr = "query"
	}
	bodyExpr := "nil"
	if hasBody {
		bodyExpr = "body"
	}

	switch {
	case op.RawResponse:
		fmt.Fprintf(b, "\treturn s.svc.doRaw(ctx, %q, %s, %s)\n", op.HTTPMethod, pathExpr, queryExpr)
	case op.NoContent || op.ResponseBody == nil || op.ResponseBody.Name == "":
		fmt.Fprintf(b, "\treturn s.svc.do(ctx, %q, %s, %s, %s, nil)\n", op.HTTPMethod, pathExpr, queryExpr, bodyExpr)
	default:
		fmt.Fprintf(b, "\tvar out %s\n", op.ResponseBody.Name)
		fmt.Fprintf(b, "\tif err := s.svc.do(ctx, %q, %s, %s, %s, &out); err != nil {\n", op.HTTPMethod, pathExpr, queryExpr, bodyExpr)
		b.WriteString("\t\treturn nil, err\n")
		b.WriteString("\t}\n")
		b.WriteString("\treturn &out, nil\n")
	}
	b.WriteString("}\n")
}

// buildPathExpr turns "/v1/apps/{id}/relationships/appInfos" into
// `buildPath("/v1/apps", id, "relationships", "appInfos")`, or returns a
// literal string when the path contains no parameters.
func buildPathExpr(pathTemplate string, pathParams []ir.Field) string {
	if len(pathParams) == 0 {
		return fmt.Sprintf("%q", pathTemplate)
	}
	paramByRaw := make(map[string]string, len(pathParams))
	for _, pp := range pathParams {
		paramByRaw[pp.JSONName] = pp.Name
	}

	segs := strings.Split(strings.TrimPrefix(pathTemplate, "/"), "/")
	var staticPrefix []string
	var args []string
	inPrefix := true
	for _, seg := range segs {
		if len(seg) > 2 && seg[0] == '{' && seg[len(seg)-1] == '}' {
			inPrefix = false
			rawName := seg[1 : len(seg)-1]
			goVar := paramByRaw[rawName]
			if goVar == "" {
				goVar = naming.SafeParamName(rawName)
			}
			args = append(args, goVar)
		} else if inPrefix {
			staticPrefix = append(staticPrefix, seg)
		} else {
			args = append(args, fmt.Sprintf("%q", seg))
		}
	}
	prefix := "/" + strings.Join(staticPrefix, "/")
	allArgs := append([]string{fmt.Sprintf("%q", prefix)}, args...)
	return fmt.Sprintf("buildPath(%s)", strings.Join(allArgs, ", "))
}
