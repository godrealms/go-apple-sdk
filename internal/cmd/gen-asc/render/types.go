package render

import (
	"fmt"
	"strings"

	"github.com/godrealms/go-apple-sdk/v2/internal/cmd/gen-asc/ir"
)

func renderTypes(doc *ir.Document) ([]byte, error) {
	var body strings.Builder

	needsJSON := false
	needsTime := false
	for _, sc := range doc.Schemas {
		if strings.Contains(sc.Underlying, "json.RawMessage") {
			needsJSON = true
		}
		if strings.Contains(sc.Underlying, "time.Time") {
			needsTime = true
		}
		for _, f := range sc.Fields {
			if strings.Contains(f.GoType, "json.RawMessage") {
				needsJSON = true
			}
			if strings.Contains(f.GoType, "time.Time") {
				needsTime = true
			}
		}
	}

	writeHeader(&body, doc.Metadata)
	if needsJSON || needsTime {
		body.WriteString("import (\n")
		if needsJSON {
			body.WriteString("\t\"encoding/json\"\n")
		}
		if needsTime {
			body.WriteString("\t\"time\"\n")
		}
		body.WriteString(")\n\n")
	}

	for _, sc := range doc.Schemas {
		switch sc.Kind {
		case ir.SchemaKindEnum:
			writeEnumSchema(&body, sc)
		case ir.SchemaKindAlias:
			writeAliasSchema(&body, sc)
		default:
			writeStructSchema(&body, sc)
		}
		body.WriteByte('\n')
	}

	return formatGo("zz_generated_types.go", []byte(body.String()))
}

func writeEnumSchema(b *strings.Builder, sc ir.Schema) {
	if sc.Comment != "" {
		fmt.Fprintf(b, "// %s %s\n", sc.Name, sc.Comment)
	} else {
		fmt.Fprintf(b, "// %s represents the %q OpenAPI enum.\n", sc.Name, sc.APIName)
	}
	underlying := sc.Underlying
	if underlying == "" {
		underlying = "string"
	}
	fmt.Fprintf(b, "type %s %s\n", sc.Name, underlying)
	if len(sc.EnumValues) == 0 {
		return
	}
	fmt.Fprintf(b, "\n// %s enum values.\nconst (\n", sc.Name)
	for _, ev := range sc.EnumValues {
		fmt.Fprintf(b, "\t%s %s = %q\n", ev.Name, sc.Name, ev.Value)
	}
	b.WriteString(")\n")
}

func writeAliasSchema(b *strings.Builder, sc ir.Schema) {
	if sc.Comment != "" {
		fmt.Fprintf(b, "// %s %s\n", sc.Name, sc.Comment)
	} else {
		fmt.Fprintf(b, "// %s represents the %q OpenAPI schema.\n", sc.Name, sc.APIName)
	}
	underlying := sc.Underlying
	if underlying == "" {
		underlying = "any"
	}
	fmt.Fprintf(b, "type %s %s\n", sc.Name, underlying)
}

func writeStructSchema(b *strings.Builder, sc ir.Schema) {
	if sc.Comment != "" {
		fmt.Fprintf(b, "// %s %s\n", sc.Name, sc.Comment)
	} else {
		fmt.Fprintf(b, "// %s represents the %q OpenAPI schema.\n", sc.Name, sc.APIName)
	}
	if len(sc.Fields) == 0 {
		fmt.Fprintf(b, "type %s struct{}\n", sc.Name)
		return
	}
	fmt.Fprintf(b, "type %s struct {\n", sc.Name)
	for _, f := range sc.Fields {
		if f.Comment != "" {
			fmt.Fprintf(b, "\t// %s\n", f.Comment)
		}
		tag := f.JSONName
		if !f.Required {
			tag += ",omitempty"
		}
		fmt.Fprintf(b, "\t%s %s `json:%q`\n", f.Name, f.GoType, tag)
	}
	b.WriteString("}\n")
}
