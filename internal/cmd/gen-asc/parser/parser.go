// Package parser converts Apple's App Store Connect OpenAPI JSON into
// the generator's intermediate representation (ir.Document).
//
// Parse is the sole public entry point. It is split into private
// stages (decodeRaw, extractResources, buildOperations) so each
// stage can be unit-tested against the minimal fixture; the real
// Apple spec is exercised end-to-end in Task 11.
package parser

import (
	"encoding/json"
	"fmt"
	"log"
	"sort"
	"strconv"
	"strings"

	"github.com/godrealms/go-apple-sdk/v2/internal/cmd/gen-asc/ir"
	"github.com/godrealms/go-apple-sdk/v2/internal/cmd/gen-asc/naming"
	"github.com/godrealms/go-apple-sdk/v2/internal/cmd/gen-asc/skip"
)

// Option tunes Parse behavior. Options compose via successive calls.
type Option func(*options)

type options struct {
	skip *skip.Set
}

// WithSkipSet filters out resources whose API name appears in set.
// A nil set means "skip nothing", matching the default.
func WithSkipSet(set *skip.Set) Option {
	return func(o *options) { o.skip = set }
}

// Parse turns OpenAPI JSON bytes into an *ir.Document. See
// package-level docs for a description of each stage.
func Parse(data []byte, opts ...Option) (*ir.Document, error) {
	cfg := &options{}
	for _, opt := range opts {
		opt(cfg)
	}
	raw, err := decodeRaw(data)
	if err != nil {
		return nil, err
	}
	schemas, schemaGoNames := extractSchemas(raw)
	resources := extractResources(raw, schemaGoNames)
	if cfg.skip != nil {
		resources = filterSkipped(resources, cfg.skip)
	}
	return &ir.Document{
		Resources: resources,
		Schemas:   schemas,
	}, nil
}

func filterSkipped(rs []ir.Resource, set *skip.Set) []ir.Resource {
	// Allocate a fresh slice rather than reusing rs[:0] — the latter
	// silently mutates the caller's backing array if they ever keep
	// a reference, which is a well-known footgun in code review.
	out := make([]ir.Resource, 0, len(rs))
	for _, r := range rs {
		// Resource-level skip is the fast path: drops every op.
		if set.Contains(r.APIName) {
			continue
		}
		// Per-operation skip: keep only ops whose path template is
		// not in the resource's path-pattern skip list.
		keptOps := make([]ir.Operation, 0, len(r.Operations))
		for _, op := range r.Operations {
			if set.SkipOp(r.APIName, op.HTTPMethod, op.PathTemplate) {
				continue
			}
			keptOps = append(keptOps, op)
		}
		// A resource with every op filtered out is effectively
		// resource-level-skipped — drop it entirely so the IR
		// doesn't surface an empty Resource{Operations: []}.
		if len(keptOps) == 0 {
			continue
		}
		r.Operations = keptOps
		out = append(out, r)
	}
	return out
}

// rawSpec is a minimal-surface OpenAPI 3 document — only the fields
// we currently read. Unknown keys are ignored.
type rawSpec struct {
	OpenAPI    string                     `json:"openapi"`
	Info       rawInfo                    `json:"info"`
	Paths      map[string]json.RawMessage `json:"paths"`
	Components rawComponents              `json:"components"`
}

type rawInfo struct {
	Title   string `json:"title"`
	Version string `json:"version"`
}

// rawPathItem is an OpenAPI Path Item Object. We model each HTTP verb
// as an optional rawOperation, plus path-level parameters.
type rawPathItem struct {
	Parameters []rawParameter `json:"parameters,omitempty"`
	Get        *rawOperation  `json:"get,omitempty"`
	Put        *rawOperation  `json:"put,omitempty"`
	Post       *rawOperation  `json:"post,omitempty"`
	Delete     *rawOperation  `json:"delete,omitempty"`
	Patch      *rawOperation  `json:"patch,omitempty"`
}

type rawParameter struct {
	Name        string     `json:"name"`
	In          string     `json:"in"`
	Description string     `json:"description"`
	Required    bool       `json:"required"`
	Schema      *rawSchema `json:"schema"`
}

type rawRequestBody struct {
	Required bool                      `json:"required"`
	Content  map[string]rawMediaObject `json:"content"`
}

type rawResponse struct {
	Description string                    `json:"description"`
	Content     map[string]rawMediaObject `json:"content"`
}

type rawMediaObject struct {
	Schema *rawSchema `json:"schema"`
}

type rawOperation struct {
	OperationID  string                 `json:"operationId"`
	Summary      string                 `json:"summary"`
	Tags         []string               `json:"tags"`
	Deprecated   bool                   `json:"deprecated"`
	ExternalDocs rawExternalDocs        `json:"externalDocs"`
	Parameters   []rawParameter         `json:"parameters,omitempty"`
	RequestBody  *rawRequestBody        `json:"requestBody,omitempty"`
	Responses    map[string]rawResponse `json:"responses,omitempty"`
}

type rawExternalDocs struct {
	URL string `json:"url"`
}

// resourceGoNameOverrides maps OpenAPI resource names whose idiomatic Go
// Service prefix differs from naming.PascalCase (e.g. plural "IDs").
var resourceGoNameOverrides = map[string]string{
	"bundleIds": "BundleIDs",
}

// handWrittenServiceResources lists OpenAPI resource names whose Go
// <Name>Service struct and Service.<Name>() accessor already exist in
// hand-written app-store-connect/*.go files.
var handWrittenServiceResources = map[string]bool{
	"apps":                         true,
	"appStoreVersions":             true,
	"appStoreVersionSubmissions":   true,
	"appStoreVersionLocalizations": true,
	"reviewSubmissions":            true,
	"appScreenshotSets":            true,
	"appScreenshots":               true,
	"builds":                       true,
	"betaGroups":                   true,
	"betaTesterInvitations":        true,
	"bundleIds":                    true,
	"certificates":                 true,
	"profiles":                     true,
	"users":                        true,
	"userInvitations":              true,
	"customerReviews":              true,
	"inAppPurchases":               true,
	"subscriptionGroups":           true,
}

func decodeRaw(data []byte) (*rawSpec, error) {
	var r rawSpec
	if err := json.Unmarshal(data, &r); err != nil {
		return nil, fmt.Errorf("parser: unmarshal spec: %w", err)
	}
	if r.OpenAPI == "" {
		return nil, fmt.Errorf("parser: missing top-level 'openapi' version")
	}
	if len(r.Paths) == 0 {
		return nil, fmt.Errorf("parser: no paths found in spec")
	}
	return &r, nil
}

// extractResources groups paths by their first "/v1/<resource>"
// segment. Each group becomes one ir.Resource. Operations within the
// group are attached with canonical names derived from HTTP verb +
// path shape (List/Get/Create/Update/Replace/Delete) plus a
// verb+PascalCase(tail) fallback for sub-resource paths.
func extractResources(raw *rawSpec, schemaGoNames map[string]string) []ir.Resource {
	groups := make(map[string][]pathOp)
	for pathTmpl, rawItem := range raw.Paths {
		ver, apiName := parseVersionAndResource(pathTmpl)
		if apiName == "" {
			continue
		}
		var item rawPathItem
		if err := json.Unmarshal(rawItem, &item); err != nil {
			// Generator-grade input: log the malformed path so Task 11's
			// smoke run produces a visible signal, but keep going so a
			// single bad item doesn't tank the whole parse.
			log.Printf("parser: skipping malformed path item %q: %v", pathTmpl, err)
			continue
		}
		for verb, op := range verbOps(&item) {
			if op == nil {
				continue
			}
			groups[apiName] = append(groups[apiName], pathOp{
				Version:    ver,
				Path:       pathTmpl,
				Verb:       verb,
				PathParams: item.Parameters,
				Op:         op,
			})
		}
	}

	names := make([]string, 0, len(groups))
	for k := range groups {
		names = append(names, k)
	}
	sort.Strings(names)

	out := make([]ir.Resource, 0, len(names))
	for _, apiName := range names {
		ops := buildOperations(apiName, groups[apiName], schemaGoNames)
		goName := naming.PascalCase(apiName)
		if override, ok := resourceGoNameOverrides[apiName]; ok {
			goName = override
		}
		out = append(out, ir.Resource{
			Name:               goName,
			APIName:            apiName,
			HandWrittenService: handWrittenServiceResources[apiName],
			Operations:         ops,
		})
	}
	return out
}

// pathOp is a single HTTP verb + path template + raw operation body.
type pathOp struct {
	Version    string
	Path       string
	Verb       string
	PathParams []rawParameter
	Op         *rawOperation
}

func verbOps(item *rawPathItem) map[string]*rawOperation {
	return map[string]*rawOperation{
		"GET":    item.Get,
		"PUT":    item.Put,
		"POST":   item.Post,
		"DELETE": item.Delete,
		"PATCH":  item.Patch,
	}
}

func versionNumber(ver string) int {
	if !isVersionSegment(ver) {
		return 0
	}
	n, err := strconv.Atoi(ver[1:])
	if err != nil {
		return 0
	}
	return n
}

func isVersionSegment(seg string) bool {
	if len(seg) < 2 || seg[0] != 'v' {
		return false
	}
	for i := 1; i < len(seg); i++ {
		if seg[i] < '0' || seg[i] > '9' {
			return false
		}
	}
	return true
}

// parseVersionAndResource extracts ("v1"|"v2"|"v3", "<resource>") from an
// OpenAPI path template such as "/v2/inAppPurchases/{id}". Returns ("", "")
// for paths that do not begin with a versioned resource segment.
func parseVersionAndResource(p string) (string, string) {
	p = strings.TrimPrefix(p, "/")
	parts := strings.Split(p, "/")
	if len(parts) < 2 || !isVersionSegment(parts[0]) {
		return "", ""
	}
	name := parts[1]
	if name == "" || strings.HasPrefix(name, "{") {
		return "", ""
	}
	return parts[0], name
}

// buildOperations converts a grouped list of path+verb+raw-op into
// named ir.Operation entries, disambiguating cross-version collisions
// (e.g. /v1/foo/{id} deprecated vs /v2/foo/{id} active) so every
// operation within a Resource has a unique Go method name.
func buildOperations(apiName string, ops []pathOp, schemaGoNames map[string]string) []ir.Operation {
	sort.SliceStable(ops, func(i, j int) bool {
		if ops[i].Path != ops[j].Path {
			return ops[i].Path < ops[j].Path
		}
		return ops[i].Verb < ops[j].Verb
	})

	out := make([]ir.Operation, 0, len(ops))
	counts := make(map[string][]int)
	for i, po := range ops {
		ver := po.Version
		if ver == "" {
			ver, _ = parseVersionAndResource(po.Path)
		}
		name := operationName(apiName, po)
		pathParams, queryParams := extractOperationParams(po)
		reqBody := extractRequestBody(po.Op, schemaGoNames)
		respBody, rawResp, noContent := extractResponseBody(po.Op, schemaGoNames)
		out = append(out, ir.Operation{
			Name:         name,
			APIVersion:   ver,
			HTTPMethod:   po.Verb,
			PathTemplate: po.Path,
			PathParams:   pathParams,
			QueryParams:  queryParams,
			RequestBody:  reqBody,
			ResponseBody: respBody,
			RawResponse:  rawResp,
			NoContent:    noContent,
			Summary:      po.Op.Summary,
			Deprecated:   po.Op.Deprecated,
			DocURL:       po.Op.ExternalDocs.URL,
		})
		counts[name] = append(counts[name], i)
	}

	// Disambiguate colliding method names across API versions (/v1 vs /v2 vs /v3).
	// Prefer keeping the bare canonical name on the highest non-deprecated version
	// and suffixing older/deprecated variants with their uppercase version (e.g. GetV1).
	// Seed `used` with every non-colliding operation name and iterate collision
	// buckets in sorted order so cross-bucket disambiguation is deterministic and
	// can never collide with an existing sub-resource method name.
	used := make(map[string]bool, len(out))
	var collidingNames []string
	for name, idxs := range counts {
		if len(idxs) == 1 {
			used[name] = true
		} else {
			collidingNames = append(collidingNames, name)
		}
	}
	sort.Strings(collidingNames)

	preferredByBucket := make(map[string]int, len(collidingNames))
	for _, name := range collidingNames {
		idxs := counts[name]
		preferred := -1
		for _, idx := range idxs {
			if !out[idx].Deprecated {
				if preferred == -1 || versionNumber(out[idx].APIVersion) > versionNumber(out[preferred].APIVersion) {
					preferred = idx
				}
			}
		}
		if preferred == -1 {
			for _, idx := range idxs {
				if preferred == -1 || versionNumber(out[idx].APIVersion) > versionNumber(out[preferred].APIVersion) {
					preferred = idx
				}
			}
		}
		preferredByBucket[name] = preferred
		used[out[preferred].Name] = true
	}

	for _, name := range collidingNames {
		idxs := counts[name]
		preferred := preferredByBucket[name]
		for _, idx := range idxs {
			if idx == preferred {
				continue
			}
			baseCandidate := out[idx].Name + strings.ToUpper(out[idx].APIVersion)
			candidate := baseCandidate
			for suffix := 2; used[candidate]; suffix++ {
				candidate = fmt.Sprintf("%s_%d", baseCandidate, suffix)
			}
			used[candidate] = true
			out[idx].Name = candidate
		}
	}
	return out
}

// operationName chooses a Go method name from the verb + path.
//
//	GET  /v1/apps                 -> "List"
//	GET  /v2/inAppPurchases/{id}  -> "Get"
//	POST /v2/inAppPurchases       -> "Create"
//	PATCH /v1/apps/{id}           -> "Update"
//	DELETE /v1/apps/{id}          -> "Delete"
//	any sub-path                  -> verb + PascalCase(tail) fallback
func operationName(apiName string, po pathOp) string {
	ver := po.Version
	if ver == "" {
		ver, _ = parseVersionAndResource(po.Path)
	}
	if ver == "" {
		ver = "v1"
	}
	base := "/" + ver + "/" + apiName
	switch {
	case po.Path == base && po.Verb == "GET":
		return "List"
	case po.Path == base && po.Verb == "POST":
		return "Create"
	case po.Path == base+"/{id}" && po.Verb == "GET":
		return "Get"
	case po.Path == base+"/{id}" && po.Verb == "PATCH":
		return "Update"
	case po.Path == base+"/{id}" && po.Verb == "PUT":
		return "Replace"
	case po.Path == base+"/{id}" && po.Verb == "DELETE":
		return "Delete"
	}
	// Fallback: verb + PascalCase(tail) where tail excludes any path
	// parameter segments. {id} segments add no semantic value to a Go
	// method name — "modify the appInfos relationship for an app" should
	// be UpdateRelationshipsAppInfos, not UpdateIDRelationshipsAppInfos.
	tail := strings.TrimPrefix(po.Path, base)
	var words []string
	for _, seg := range strings.Split(tail, "/") {
		if seg == "" {
			continue
		}
		if strings.HasPrefix(seg, "{") && strings.HasSuffix(seg, "}") {
			continue // skip path-parameter segments
		}
		words = append(words, seg)
	}
	var b strings.Builder
	b.WriteString(verbPrefix(po.Verb))
	for _, w := range words {
		b.WriteString(naming.PascalCase(w))
	}
	return b.String()
}

func verbPrefix(verb string) string {
	switch verb {
	case "GET":
		return "Get"
	case "POST":
		return "Create"
	case "PATCH":
		return "Update"
	case "PUT":
		return "Replace"
	case "DELETE":
		return "Delete"
	default:
		return naming.PascalCase(strings.ToLower(verb))
	}
}
