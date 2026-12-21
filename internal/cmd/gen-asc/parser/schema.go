package parser

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/godrealms/go-apple-sdk/v2/internal/cmd/gen-asc/ir"
	"github.com/godrealms/go-apple-sdk/v2/internal/cmd/gen-asc/naming"
)

// rawComponents models the subset of OpenAPI 3 components we parse.
type rawComponents struct {
	Schemas map[string]json.RawMessage `json:"schemas"`
}

// rawSchema models an OpenAPI 3 Schema Object.
type rawSchema struct {
	Ref                  string                `json:"$ref"`
	Type                 string                `json:"type"`
	Format               string                `json:"format"`
	Title                string                `json:"title"`
	Description          string                `json:"description"`
	Nullable             bool                  `json:"nullable"`
	Deprecated           bool                  `json:"deprecated"`
	Enum                 []any                 `json:"enum"`
	Required             []string              `json:"required"`
	Properties           map[string]*rawSchema `json:"properties"`
	Items                *rawSchema            `json:"items"`
	OneOf                []*rawSchema          `json:"oneOf"`
	AnyOf                []*rawSchema          `json:"anyOf"`
	AllOf                []*rawSchema          `json:"allOf"`
	AdditionalProperties json.RawMessage       `json:"additionalProperties"`
}

// handWrittenSchemaAliases maps OpenAPI component schema names that are
// already defined in hand-written app-store-connect/*.go files to their
// existing Go identifier. The generator skips emitting type declarations
// for these names and references the hand-written Go types directly.
var handWrittenSchemaAliases = map[string]string{
	"App":                         "App",
	"AppScreenshot":               "AppScreenshot",
	"AppScreenshotSet":            "AppScreenshotSet",
	"AppStoreVersion":             "AppStoreVersion",
	"AppStoreVersionLocalization": "AppStoreVersionLocalization",
	"AppStoreVersionSubmission":   "AppStoreVersionSubmission",
	"BetaGroup":                   "BetaGroup",
	"BetaTesterInvitation":        "BetaTesterInvitation",
	"Build":                       "Build",
	"BundleId":                    "BundleID",
	"Certificate":                 "Certificate",
	"CustomerReview":              "CustomerReview",
	"CustomerReviewResponse":      "CustomerReviewResponse",
	"ImageAsset":                  "ImageAsset",
	"InAppPurchase":               "InAppPurchase",
	"Profile":                     "Profile",
	"RelationshipLinks":           "RelationshipLinks",
	"ResourceLinks":               "ResourceLinks",
	"ReviewSubmission":            "ReviewSubmission",
	"ReviewSubmissionItem":        "ReviewSubmissionItem",
	"SubscriptionGroup":           "SubscriptionGroup",
	"UploadOperation":             "UploadOperation",
	"User":                        "User",
	"UserInvitation":              "UserInvitation",
}

// ignoredSchemas are error-only OpenAPI schemas replaced by the SDK's
// hand-written APIError / Error types.
var ignoredSchemas = map[string]bool{
	"ErrorResponse": true,
	"ErrorLinks":    true,
}

// handWrittenGoTypes lists every top-level exported Go type name already
// declared in hand-written app-store-connect/*.go files so hoisted inline
// structs can never collide with them.
var handWrittenGoTypes = map[string]bool{
	"APIError":                                 true,
	"App":                                      true,
	"AppAttributes":                            true,
	"AppScreenshot":                            true,
	"AppScreenshotAttributes":                  true,
	"AppScreenshotSet":                         true,
	"AppScreenshotSetAttributes":               true,
	"AppScreenshotSetsService":                 true,
	"AppScreenshotsService":                    true,
	"AppStoreVersion":                          true,
	"AppStoreVersionAttributes":                true,
	"AppStoreVersionLocalization":              true,
	"AppStoreVersionLocalizationAttributes":    true,
	"AppStoreVersionLocalizationUpdate":        true,
	"AppStoreVersionLocalizationsService":      true,
	"AppStoreVersionSubmission":                true,
	"AppStoreVersionSubmissionsService":        true,
	"AppStoreVersionUpdate":                    true,
	"AppStoreVersionsService":                  true,
	"AppUpdate":                                true,
	"AppsService":                              true,
	"Authorizer":                               true,
	"AuthorizerFunc":                           true,
	"BetaGroup":                                true,
	"BetaGroupAttributes":                      true,
	"BetaGroupsService":                        true,
	"BetaTesterInvitation":                     true,
	"BetaTesterInvitationsService":             true,
	"Build":                                    true,
	"BuildAttributes":                          true,
	"BuildUpdate":                              true,
	"BuildsService":                            true,
	"BundleID":                                 true,
	"BundleIDAttributes":                       true,
	"BundleIDsService":                         true,
	"Certificate":                              true,
	"CertificateAttributes":                    true,
	"CertificatesService":                      true,
	"ClientError":                              true,
	"Config":                                   true,
	"CreateAppScreenshotSetRequest":            true,
	"CreateAppStoreVersionLocalizationRequest": true,
	"CreateAppStoreVersionRequest":             true,
	"CreateBetaGroupRequest":                   true,
	"CreateBundleIDRequest":                    true,
	"CreateCertificateRequest":                 true,
	"CreateInAppPurchaseRequest":               true,
	"CreateProfileRequest":                     true,
	"CreateReviewSubmissionRequest":            true,
	"CreateSubscriptionGroupRequest":           true,
	"CreateUserInvitationRequest":              true,
	"CustomerReview":                           true,
	"CustomerReviewAttributes":                 true,
	"CustomerReviewResponse":                   true,
	"CustomerReviewResponseAttributes":         true,
	"CustomerReviewsService":                   true,
	"Document":                                 true,
	"Error":                                    true,
	"FinanceReportRequest":                     true,
	"ImageAsset":                               true,
	"InAppPurchase":                            true,
	"InAppPurchaseAttributes":                  true,
	"InAppPurchaseUpdate":                      true,
	"InAppPurchasesService":                    true,
	"Links":                                    true,
	"ListAppScreenshotSetsResponse":            true,
	"ListAppScreenshotsResponse":               true,
	"ListAppStoreVersionLocalizationsResponse": true,
	"ListAppStoreVersionsResponse":             true,
	"ListAppsResponse":                         true,
	"ListBetaGroupsResponse":                   true,
	"ListBuildsResponse":                       true,
	"ListBundleIDsResponse":                    true,
	"ListCertificatesResponse":                 true,
	"ListCustomerReviewsResponse":              true,
	"ListInAppPurchasesResponse":               true,
	"ListProfilesResponse":                     true,
	"ListReviewSubmissionItemsResponse":        true,
	"ListReviewSubmissionsResponse":            true,
	"ListSubscriptionGroupsResponse":           true,
	"ListUserInvitationsResponse":              true,
	"ListUsersResponse":                        true,
	"LogRecord":                                true,
	"Logger":                                   true,
	"LoggerFunc":                               true,
	"Page":                                     true,
	"Paginator":                                true,
	"Profile":                                  true,
	"ProfileAttributes":                        true,
	"ProfilesService":                          true,
	"Query":                                    true,
	"Relationship":                             true,
	"RelationshipLinks":                        true,
	"ReportsService":                           true,
	"ReserveAppScreenshotRequest":              true,
	"Resource":                                 true,
	"ResourceIdentifier":                       true,
	"ResourceLinks":                            true,
	"ReviewSubmission":                         true,
	"ReviewSubmissionItem":                     true,
	"ReviewSubmissionItemAttributes":           true,
	"ReviewSubmissionAttributes":               true,
	"ReviewSubmissionsService":                 true,
	"SalesReportRequest":                       true,
	"Service":                                  true,
	"SubmitVersionRequest":                     true,
	"SubscriptionGroup":                        true,
	"SubscriptionGroupAttributes":              true,
	"SubscriptionGroupsService":                true,
	"UploadOperation":                          true,
	"UploadOperationHeader":                    true,
	"User":                                     true,
	"UserAttributes":                           true,
	"UserInvitation":                           true,
	"UserInvitationAttributes":                 true,
	"UserInvitationsService":                   true,
	"UserUpdate":                               true,
	"UsersService":                             true,
}

type schemaBuilder struct {
	rawSchemas  map[string]*rawSchema
	goNameByAPI map[string]string
	kindByAPI   map[string]ir.SchemaKind
	usedNames   map[string]bool
	emitted     []ir.Schema
}

func extractSchemas(raw *rawSpec) ([]ir.Schema, map[string]string) {
	if len(raw.Components.Schemas) == 0 {
		return nil, nil
	}

	b := &schemaBuilder{
		rawSchemas:  make(map[string]*rawSchema, len(raw.Components.Schemas)),
		goNameByAPI: make(map[string]string, len(raw.Components.Schemas)),
		kindByAPI:   make(map[string]ir.SchemaKind, len(raw.Components.Schemas)),
		usedNames:   make(map[string]bool, len(raw.Components.Schemas)+len(handWrittenGoTypes)),
	}
	for name := range handWrittenGoTypes {
		b.usedNames[name] = true
	}

	keys := make([]string, 0, len(raw.Components.Schemas))
	for k := range raw.Components.Schemas {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	// Pass 1: decode raw schemas and assign deterministic Go names.
	for _, apiName := range keys {
		if ignoredSchemas[apiName] {
			continue
		}
		var sc rawSchema
		if err := json.Unmarshal(raw.Components.Schemas[apiName], &sc); err != nil {
			continue
		}
		b.rawSchemas[apiName] = &sc

		if alias, ok := handWrittenSchemaAliases[apiName]; ok {
			b.goNameByAPI[apiName] = alias
			b.kindByAPI[apiName] = ir.SchemaKindStruct
			continue
		}

		goName := b.reserveName(naming.PascalCase(apiName))
		b.goNameByAPI[apiName] = goName
		b.kindByAPI[apiName] = classifySchema(&sc)
	}

	// Pass 2: build ir.Schema definitions in sorted order.
	for _, apiName := range keys {
		if ignoredSchemas[apiName] {
			continue
		}
		if _, isHandWritten := handWrittenSchemaAliases[apiName]; isHandWritten {
			continue
		}
		sc, ok := b.rawSchemas[apiName]
		if !ok {
			continue
		}
		goName := b.goNameByAPI[apiName]
		b.buildTopLevel(apiName, goName, sc)
	}

	// Sort emitted schemas deterministically by Go Name.
	sort.Slice(b.emitted, func(i, j int) bool {
		return b.emitted[i].Name < b.emitted[j].Name
	})

	return b.emitted, b.goNameByAPI
}

func classifySchema(sc *rawSchema) ir.SchemaKind {
	if len(sc.Enum) > 0 && (sc.Type == "string" || sc.Type == "") {
		return ir.SchemaKindEnum
	}
	if sc.Type == "object" || len(sc.Properties) > 0 {
		if len(sc.Properties) == 0 && len(sc.AdditionalProperties) > 0 {
			return ir.SchemaKindAlias
		}
		return ir.SchemaKindStruct
	}
	return ir.SchemaKindAlias
}

func (b *schemaBuilder) reserveName(base string) string {
	if !b.usedNames[base] {
		b.usedNames[base] = true
		return base
	}
	for i := 2; ; i++ {
		cand := fmt.Sprintf("%s%d", base, i)
		if !b.usedNames[cand] {
			b.usedNames[cand] = true
			return cand
		}
	}
}

func (b *schemaBuilder) buildTopLevel(apiName, goName string, sc *rawSchema) {
	kind := b.kindByAPI[apiName]
	switch kind {
	case ir.SchemaKindEnum:
		b.emitted = append(b.emitted, ir.Schema{
			Name:       goName,
			APIName:    apiName,
			Kind:       ir.SchemaKindEnum,
			Underlying: "string",
			EnumValues: buildEnumValues(goName, sc.Enum),
			Comment:    sanitizeComment(sc.Description),
		})
	case ir.SchemaKindAlias:
		underlying := b.resolveType(goName, sc, true, "")
		if underlying == "" || underlying == goName {
			underlying = "any"
		}
		b.emitted = append(b.emitted, ir.Schema{
			Name:       goName,
			APIName:    apiName,
			Kind:       ir.SchemaKindAlias,
			Underlying: underlying,
			Comment:    sanitizeComment(sc.Description),
		})
	default:
		fields := b.buildStructFields(goName, sc)
		b.emitted = append(b.emitted, ir.Schema{
			Name:    goName,
			APIName: apiName,
			Kind:    ir.SchemaKindStruct,
			Fields:  fields,
			Comment: sanitizeComment(sc.Description),
		})
	}
}

func (b *schemaBuilder) buildStructFields(parentGoName string, sc *rawSchema) []ir.Field {
	if len(sc.Properties) == 0 {
		return nil
	}
	reqSet := make(map[string]bool, len(sc.Required))
	for _, r := range sc.Required {
		reqSet[r] = true
	}

	propNames := make([]string, 0, len(sc.Properties))
	for k := range sc.Properties {
		propNames = append(propNames, k)
	}
	sort.Strings(propNames)

	usedFieldNames := make(map[string]bool, len(propNames))
	fields := make([]ir.Field, 0, len(propNames))
	for _, jsonName := range propNames {
		prop := sc.Properties[jsonName]
		if prop == nil {
			continue
		}
		fieldGoName := naming.PascalCase(jsonName)
		if fieldGoName == "" {
			fieldGoName = "Field"
		}
		if usedFieldNames[fieldGoName] {
			for i := 2; ; i++ {
				cand := fmt.Sprintf("%s%d", fieldGoName, i)
				if !usedFieldNames[cand] {
					fieldGoName = cand
					break
				}
			}
		}
		usedFieldNames[fieldGoName] = true

		required := reqSet[jsonName] && !prop.Nullable
		hintName := parentGoName + fieldGoName
		goType := b.resolveType(hintName, prop, required, jsonName)
		fields = append(fields, ir.Field{
			Name:     fieldGoName,
			JSONName: jsonName,
			GoType:   goType,
			Required: required,
			Comment:  sanitizeComment(prop.Description),
		})
	}
	return fields
}

func (b *schemaBuilder) resolveType(hintName string, sc *rawSchema, required bool, jsonFieldName string) string {
	if sc == nil {
		return "any"
	}

	// $ref resolution
	if sc.Ref != "" {
		refAPI := refName(sc.Ref)
		if ignoredSchemas[refAPI] {
			return "json.RawMessage"
		}
		goName, ok := b.goNameByAPI[refAPI]
		if !ok {
			return "json.RawMessage"
		}
		kind := b.kindByAPI[refAPI]
		if kind == ir.SchemaKindStruct {
			// Always use pointer for struct refs to break potential cycles and
			// allow clean omitempty serialization.
			return "*" + goName
		}
		if sc.Nullable && kind == ir.SchemaKindEnum {
			return "*" + goName
		}
		return goName
	}

	// oneOf / anyOf / allOf
	if len(sc.OneOf) > 0 || len(sc.AnyOf) > 0 || len(sc.AllOf) > 0 {
		if jsonFieldName == "included" {
			return "Resource[any]"
		}
		return "json.RawMessage"
	}

	switch sc.Type {
	case "string":
		if sc.Format == "date-time" {
			if required {
				return "time.Time"
			}
			return "*time.Time"
		}
		if sc.Nullable {
			return "*string"
		}
		return "string"
	case "integer":
		base := "int"
		if sc.Format == "int64" {
			base = "int64"
		}
		if !required || sc.Nullable {
			return "*" + base
		}
		return base
	case "number":
		if !required || sc.Nullable {
			return "*float64"
		}
		return "float64"
	case "boolean":
		if !required || sc.Nullable {
			return "*bool"
		}
		return "bool"
	case "array":
		if sc.Items == nil {
			return "[]any"
		}
		elemHint := hintName + "Item"
		if jsonFieldName == "included" && (len(sc.Items.OneOf) > 0 || len(sc.Items.AnyOf) > 0) {
			return "[]Resource[any]"
		}
		elemType := b.resolveArrayElement(elemHint, sc.Items)
		return "[]" + elemType
	case "object":
		// Map via additionalProperties
		if len(sc.Properties) == 0 && len(sc.AdditionalProperties) > 0 {
			return b.resolveAdditionalProperties(hintName, sc.AdditionalProperties)
		}
		if len(sc.Properties) == 0 {
			return "map[string]any"
		}
		// Hoist nested object to a named struct so callers can construct it cleanly.
		hoistedName := b.reserveName(hintName)
		fields := b.buildStructFields(hoistedName, sc)
		b.emitted = append(b.emitted, ir.Schema{
			Name:    hoistedName,
			APIName: hoistedName,
			Kind:    ir.SchemaKindStruct,
			Fields:  fields,
		})
		return "*" + hoistedName
	default:
		if len(sc.Properties) > 0 {
			hoistedName := b.reserveName(hintName)
			fields := b.buildStructFields(hoistedName, sc)
			b.emitted = append(b.emitted, ir.Schema{
				Name:    hoistedName,
				APIName: hoistedName,
				Kind:    ir.SchemaKindStruct,
				Fields:  fields,
			})
			return "*" + hoistedName
		}
		if len(sc.AdditionalProperties) > 0 {
			return b.resolveAdditionalProperties(hintName, sc.AdditionalProperties)
		}
		return "json.RawMessage"
	}
}

func (b *schemaBuilder) resolveArrayElement(elemHint string, item *rawSchema) string {
	if item.Ref != "" {
		refAPI := refName(item.Ref)
		if ignoredSchemas[refAPI] {
			return "json.RawMessage"
		}
		if goName, ok := b.goNameByAPI[refAPI]; ok {
			return goName
		}
		return "json.RawMessage"
	}
	if len(item.OneOf) > 0 || len(item.AnyOf) > 0 {
		return "json.RawMessage"
	}
	if item.Type == "object" && len(item.Properties) > 0 {
		hoistedName := b.reserveName(elemHint)
		fields := b.buildStructFields(hoistedName, item)
		b.emitted = append(b.emitted, ir.Schema{
			Name:    hoistedName,
			APIName: hoistedName,
			Kind:    ir.SchemaKindStruct,
			Fields:  fields,
		})
		return hoistedName
	}
	return b.resolveType(elemHint, item, true, "")
}

func (b *schemaBuilder) resolveAdditionalProperties(hintName string, raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "true" || trimmed == "{}" {
		return "map[string]any"
	}
	if trimmed == "false" {
		return "map[string]any"
	}
	var valSchema rawSchema
	if err := json.Unmarshal(raw, &valSchema); err != nil {
		return "map[string]any"
	}
	valType := b.resolveType(hintName+"Value", &valSchema, true, "")
	return "map[string]" + valType
}

func buildEnumValues(typeName string, rawVals []any) []ir.EnumValue {
	used := make(map[string]bool, len(rawVals))
	out := make([]ir.EnumValue, 0, len(rawVals))
	for _, v := range rawVals {
		str := fmt.Sprint(v)
		constName := naming.EnumConstName(typeName, str)
		if used[constName] {
			for i := 2; ; i++ {
				cand := fmt.Sprintf("%s_%d", constName, i)
				if !used[cand] {
					constName = cand
					break
				}
			}
		}
		used[constName] = true
		out = append(out, ir.EnumValue{
			Name:  constName,
			Value: str,
		})
	}
	return out
}

func refName(ref string) string {
	const prefix = "#/components/schemas/"
	if strings.HasPrefix(ref, prefix) {
		return strings.TrimPrefix(ref, prefix)
	}
	if i := strings.LastIndexByte(ref, '/'); i >= 0 {
		return ref[i+1:]
	}
	return ref
}

func sanitizeComment(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	// Collapse multi-line descriptions into a single clean sentence line.
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return strings.Join(strings.Fields(s), " ")
}

// extractOperationParams collects path parameters (in path-template order)
// and query parameters from both path-item and operation definitions.
func extractOperationParams(po pathOp) (pathParams []ir.Field, queryParams []ir.Field) {
	all := make([]rawParameter, 0, len(po.PathParams)+len(po.Op.Parameters))
	all = append(all, po.PathParams...)
	all = append(all, po.Op.Parameters...)

	byPathName := make(map[string]rawParameter)
	seenQuery := make(map[string]bool)
	for _, p := range all {
		switch p.In {
		case "path":
			byPathName[p.Name] = p
		case "query":
			if seenQuery[p.Name] {
				continue
			}
			seenQuery[p.Name] = true
			queryParams = append(queryParams, ir.Field{
				Name:     naming.PascalCase(p.Name),
				JSONName: p.Name,
				GoType:   "string",
				Required: p.Required,
				Comment:  sanitizeComment(p.Description),
			})
		}
	}

	// Preserve exact path-template parameter order.
	for _, seg := range strings.Split(po.Path, "/") {
		if len(seg) > 2 && seg[0] == '{' && seg[len(seg)-1] == '}' {
			rawName := seg[1 : len(seg)-1]
			p := byPathName[rawName]
			pathParams = append(pathParams, ir.Field{
				Name:     naming.SafeParamName(rawName),
				JSONName: rawName,
				GoType:   "string",
				Required: true,
				Comment:  sanitizeComment(p.Description),
			})
		}
	}

	sort.Slice(queryParams, func(i, j int) bool {
		return queryParams[i].JSONName < queryParams[j].JSONName
	})
	return pathParams, queryParams
}

func extractRequestBody(op *rawOperation, schemaGoNames map[string]string) *ir.Type {
	if op == nil || op.RequestBody == nil {
		return nil
	}
	media, ok := op.RequestBody.Content["application/json"]
	if !ok || media.Schema == nil || media.Schema.Ref == "" {
		return nil
	}
	apiName := refName(media.Schema.Ref)
	goName, ok := schemaGoNames[apiName]
	if !ok {
		goName = naming.PascalCase(apiName)
	}
	return &ir.Type{Name: goName}
}

func extractResponseBody(op *rawOperation, schemaGoNames map[string]string) (resp *ir.Type, rawResp bool, noContent bool) {
	if op == nil || len(op.Responses) == 0 {
		return nil, false, true
	}
	// Check 2xx response codes in canonical preference order.
	for _, code := range []string{"200", "201", "202", "204"} {
		r, ok := op.Responses[code]
		if !ok {
			continue
		}
		if code == "204" || len(r.Content) == 0 {
			return nil, false, true
		}
		// Prefer application/json or +json vendor types.
		for _, ct := range []string{
			"application/json",
			"application/vnd.apple.xcode-metrics+json",
			"application/vnd.apple.diagnostic-logs+json",
		} {
			if media, ok := r.Content[ct]; ok && media.Schema != nil && media.Schema.Ref != "" {
				apiName := refName(media.Schema.Ref)
				goName, ok := schemaGoNames[apiName]
				if !ok {
					goName = naming.PascalCase(apiName)
				}
				return &ir.Type{Name: goName}, false, false
			}
		}
		// Non-JSON 2xx payload (e.g. text/csv, application/a-gzip).
		return nil, true, false
	}
	return nil, false, true
}
