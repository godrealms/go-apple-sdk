// Package ir defines the intermediate representation consumed by the
// code generator. Parsers read OpenAPI JSON and produce a *Document;
// renderers (Phase 6.2+) walk the Document and emit Go source.
//
// All fields use JSON struct tags so a Document can be serialized
// via `gen-asc -dump-ir` for human inspection and test fixtures.
package ir

// Document is the top-level IR produced by parsing one OpenAPI spec.
type Document struct {
	Metadata  Metadata   `json:"metadata"`
	Resources []Resource `json:"resources"`
	Schemas   []Schema   `json:"schemas,omitempty"`
}

// Metadata captures provenance for the document.
type Metadata struct {
	SpecVersion string `json:"spec_version"`
	SpecSHA256  string `json:"spec_sha256"`
	SpecSource  string `json:"spec_source"`
	GeneratedAt string `json:"generated_at"` // RFC3339
}

// Resource is one JSON:API resource type exposed by Apple, e.g.
// "apps" or "analyticsReports". It aggregates all operations that
// share a resource path prefix, plus the attribute/relationship
// schema used to decode or encode its documents.
type Resource struct {
	Name    string `json:"name"`     // Go: "AnalyticsReports"
	APIName string `json:"api_name"` // OpenAPI: "analyticsReports"
	DocURL  string `json:"doc_url,omitempty"`
	// HandWrittenService is true when <Name>Service and Service.<Name>()
	// are already declared in hand-written code. When set, the generator
	// appends only the non-skipped methods onto the existing struct and
	// omits struct declaration and Service wiring.
	HandWrittenService bool `json:"hand_written_service,omitempty"`
	// Operations enumerates every HTTP endpoint on this resource.
	// A Resource with no operations is a parser bug; we deliberately
	// omit the omitempty tag so dump-ir surfaces it as "null" instead
	// of silently dropping the key.
	Operations []Operation    `json:"operations"`
	Attrs      []Field        `json:"attrs,omitempty"`
	Rels       []Relationship `json:"rels,omitempty"`
}

// Operation is one HTTP endpoint on a resource.
type Operation struct {
	Name         string  `json:"name"` // Go method name, e.g. "List"
	APIVersion   string  `json:"api_version,omitempty"`
	HTTPMethod   string  `json:"http_method"`
	PathTemplate string  `json:"path_template"`
	PathParams   []Field `json:"path_params,omitempty"`
	QueryParams  []Field `json:"query_params,omitempty"`
	RequestBody  *Type   `json:"request_body,omitempty"`
	ResponseBody *Type   `json:"response_body,omitempty"`
	// RawResponse is true when the 2xx response is a non-JSON payload
	// (such as text/csv or application/a-gzip) returned via doRaw as []byte.
	RawResponse bool `json:"raw_response,omitempty"`
	// NoContent is true when the 2xx response has no body (HTTP 204).
	NoContent  bool   `json:"no_content,omitempty"`
	DocURL     string `json:"doc_url,omitempty"`
	Deprecated bool   `json:"deprecated,omitempty"`
	Summary    string `json:"summary,omitempty"`
}

// Field is a named, typed piece of data — attribute, path/query param,
// or body field.
type Field struct {
	Name     string `json:"name"`      // Go: "BundleID"
	JSONName string `json:"json_name"` // JSON: "bundleId"
	GoType   string `json:"go_type"`   // e.g. "string", "*time.Time", "[]string"
	Required bool   `json:"required,omitempty"`
	Comment  string `json:"comment,omitempty"`
}

// Type is a body schema (request or response) referenced by an
// Operation. Phase 6.1 may leave this nil for every operation — the
// parser populates it progressively as Phases 6.2/6.3 need richer
// information.
type Type struct {
	Name   string  `json:"name"`
	Fields []Field `json:"fields,omitempty"`
}

// Relationship is a JSON:API relationship entry on a Resource.
type Relationship struct {
	Name   string `json:"name"`   // Go: "App"
	Target string `json:"target"` // OpenAPI resource name of the target
	ToMany bool   `json:"to_many,omitempty"`
}

// SchemaKind classifies a generated Go type definition.
type SchemaKind string

const (
	// SchemaKindStruct represents a Go struct type.
	SchemaKindStruct SchemaKind = "struct"
	// SchemaKindEnum represents a typed string enum with const values.
	SchemaKindEnum SchemaKind = "enum"
	// SchemaKindAlias represents a named type wrapping an underlying Go type.
	SchemaKindAlias SchemaKind = "alias"
)

// Schema is a top-level (or hoisted nested) OpenAPI schema translated into a
// Go type declaration emitted into zz_generated_types.go.
type Schema struct {
	Name       string      `json:"name"`
	APIName    string      `json:"api_name"`
	Kind       SchemaKind  `json:"kind"`
	Underlying string      `json:"underlying,omitempty"`
	EnumValues []EnumValue `json:"enum_values,omitempty"`
	Fields     []Field     `json:"fields,omitempty"`
	Comment    string      `json:"comment,omitempty"`
}

// EnumValue is one named constant belonging to an enum Schema.
type EnumValue struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}
