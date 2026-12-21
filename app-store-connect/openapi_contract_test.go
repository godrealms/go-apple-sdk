package AppStoreConnect

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/godrealms/go-apple-sdk/v2/internal/cmd/gen-asc/spec"
)

// TestHandWrittenEndpointsMatchVendoredOpenAPI walks the Go AST of every
// service file in app-store-connect/*.go, extracts all s.svc.do / doRaw /
// doStream calls, and verifies that each (HTTPMethod, PathTemplate) exists in
// Apple's vendored OpenAPI 4.3 spec and is not deprecated (except for the
// explicitly deprecated legacy app_store_version_submissions.go wrapper).
func TestHandWrittenEndpointsMatchVendoredOpenAPI(t *testing.T) {
	var parsed struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(spec.File, &parsed); err != nil {
		t.Fatalf("unmarshal vendored OpenAPI spec: %v", err)
	}

	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("glob: %v", err)
	}

	fset := token.NewFileSet()
	checked := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") || f == "service.go" || f == "paginator.go" {
			continue
		}
		if f == "app_store_version_submissions.go" {
			continue
		}

		astFile, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", f, err)
		}

		for _, decl := range astFile.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			localPaths := make(map[string]ast.Expr)
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if assign, ok := n.(*ast.AssignStmt); ok && len(assign.Lhs) == 1 && len(assign.Rhs) == 1 {
					if ident, ok := assign.Lhs[0].(*ast.Ident); ok {
						localPaths[ident.Name] = assign.Rhs[0]
					}
				}
				call, ok := n.(*ast.CallExpr)
				if !ok || len(call.Args) < 3 {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || (sel.Sel.Name != "do" && sel.Sel.Name != "doRaw" && sel.Sel.Name != "doStream") {
					return true
				}
				methodLit, ok := call.Args[1].(*ast.BasicLit)
				if !ok {
					return true
				}
				method, _ := strconv.Unquote(methodLit.Value)

				pathExpr := call.Args[2]
				if ident, ok := pathExpr.(*ast.Ident); ok {
					if resolved, found := localPaths[ident.Name]; found {
						pathExpr = resolved
					}
				}
				tmpl, ok := extractPathTemplate(pathExpr)
				if !ok {
					t.Fatalf("%s: unrecognized path AST expression in %s", f, fn.Name.Name)
				}

				checked++
				pathItem, ok := parsed.Paths[tmpl]
				if !ok {
					t.Errorf("%s (%s): endpoint path %q does not exist in vendored OpenAPI 4.3 spec", f, fn.Name.Name, tmpl)
					return true
				}
				opRaw, ok := pathItem[strings.ToLower(method)]
				if !ok {
					t.Errorf("%s (%s): HTTP method %s not defined on %q in OpenAPI 4.3 spec", f, fn.Name.Name, method, tmpl)
					return true
				}
				var opMeta struct {
					Deprecated bool `json:"deprecated"`
				}
				if !strings.HasPrefix(f, "zz_generated_") {
					if err := json.Unmarshal(opRaw, &opMeta); err == nil && opMeta.Deprecated {
						t.Errorf("%s (%s): endpoint %s %s is marked deprecated in OpenAPI 4.3", f, fn.Name.Name, method, tmpl)
					}
				}
				return true
			})
		}
	}

	if checked < 50 {
		t.Fatalf("expected to verify at least 50 endpoint calls, only matched %d", checked)
	}
}

func extractPathTemplate(expr ast.Expr) (string, bool) {
	if lit, ok := expr.(*ast.BasicLit); ok && lit.Kind == token.STRING {
		s, err := strconv.Unquote(lit.Value)
		return s, err == nil
	}
	call, ok := expr.(*ast.CallExpr)
	if !ok || len(call.Args) < 1 {
		return "", false
	}
	ident, ok := call.Fun.(*ast.Ident)
	if !ok || ident.Name != "buildPath" {
		return "", false
	}
	baseLit, ok := call.Args[0].(*ast.BasicLit)
	if !ok {
		return "", false
	}
	base, err := strconv.Unquote(baseLit.Value)
	if err != nil {
		return "", false
	}
	var b strings.Builder
	b.WriteString(strings.TrimRight(base, "/"))
	for _, arg := range call.Args[1:] {
		b.WriteByte('/')
		if lit, ok := arg.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			seg, _ := strconv.Unquote(lit.Value)
			b.WriteString(seg)
		} else {
			b.WriteString("{id}")
		}
	}
	return b.String(), true
}

func TestService_RetryOn429HonorsRetryAfter(t *testing.T) {
	var attempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := attempts.Add(1)
		if n == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"errors":[{"code":"RATE_LIMIT_EXCEEDED"}]}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"type":"apps","id":"1","attributes":{"name":"OK"}}]}`))
	}))
	t.Cleanup(srv.Close)

	svc := New(Config{
		BaseURL:        srv.URL,
		Authorizer:     noopAuthorizer,
		MaxRetries:     2,
		RetryBaseDelay: 5 * time.Millisecond,
	})
	resp, err := svc.Apps().List(context.Background(), nil)
	if err != nil {
		t.Fatalf("expected retry to succeed, got %v", err)
	}
	if len(resp.Data) != 1 || attempts.Load() != 2 {
		t.Fatalf("data=%d attempts=%d, want 1 and 2", len(resp.Data), attempts.Load())
	}
}

func TestService_MaxResponseBytesEnforced(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"type":"apps","id":"1","attributes":{"name":"` + strings.Repeat("x", 256) + `"}}]}`))
	}))
	t.Cleanup(srv.Close)

	svc := New(Config{
		BaseURL:          srv.URL,
		Authorizer:       noopAuthorizer,
		MaxResponseBytes: 64,
	})
	if _, err := svc.Apps().List(context.Background(), nil); err == nil {
		t.Fatal("expected error when response exceeds MaxResponseBytes")
	}
}

func TestReportsService_StreamingGzipAndPlain(t *testing.T) {
	var gzBuf bytes.Buffer
	zw := gzip.NewWriter(&gzBuf)
	_, _ = zw.Write([]byte("Provider\tSKU\nAPPLE\tSKU1\n"))
	_ = zw.Close()

	svc, _ := newTestService(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/salesReports" {
			w.Header().Set("Content-Type", "application/a-gzip")
			_, _ = w.Write(gzBuf.Bytes())
			return
		}
		w.Header().Set("Content-Type", "text/tab-separated-values")
		_, _ = w.Write([]byte("Region\tAmount\nUS\t9.99\n"))
	}))

	ctx := context.Background()
	rc, err := svc.Reports().DownloadSalesReportStream(ctx, SalesReportRequest{
		VendorNumber:  "85000001",
		ReportType:    "SALES",
		ReportSubType: "SUMMARY",
		Frequency:     "DAILY",
		ReportDate:    "2026-04-01",
	})
	if err != nil {
		t.Fatalf("DownloadSalesReportStream: %v", err)
	}
	data, err := io.ReadAll(rc)
	_ = rc.Close()
	if err != nil || !strings.Contains(string(data), "SKU1") {
		t.Fatalf("unexpected sales stream body=%q err=%v", string(data), err)
	}

	frc, err := svc.Reports().DownloadFinanceReportStream(ctx, FinanceReportRequest{
		VendorNumber: "85000001",
		RegionCode:   "US",
		ReportDate:   "2026-04",
	})
	if err != nil {
		t.Fatalf("DownloadFinanceReportStream: %v", err)
	}
	fdata, err := io.ReadAll(frc)
	_ = frc.Close()
	if err != nil || !strings.Contains(string(fdata), "9.99") {
		t.Fatalf("unexpected finance stream body=%q err=%v", string(fdata), err)
	}
}

func TestAppScreenshots_IntegerOverflowAndCommitFailurePreservesReservation(t *testing.T) {
	uploadSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(uploadSrv.Close)

	svc, _ := newTestService(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == "POST" && r.URL.Path == "/v1/appScreenshots" {
			fx := strings.ReplaceAll(string(loadFixture(t, "app_screenshot_reserved.json")), "{UPLOAD_URL}", uploadSrv.URL+"/upload")
			_, _ = w.Write([]byte(fx))
			return
		}
		// Fail Commit (PATCH) with 500
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte(`{"errors":[{"code":"INTERNAL_ERROR"}]}`))
	}))

	ctx := context.Background()
	// 1. Overflow check must return ClientError rather than panicking.
	overflowOps := []UploadOperation{{
		Method: "PUT",
		URL:    uploadSrv.URL,
		Offset: math.MaxInt64 - 2,
		Length: 10,
	}}
	if err := svc.AppScreenshots().ExecuteUploadOperations(ctx, overflowOps, []byte("hello,shot!!")); err == nil {
		t.Fatal("expected error on int64 overflow in UploadOperation")
	}

	// 2. Commit failure must still return the created reservation so callers can Delete it.
	res, err := svc.AppScreenshots().Upload(ctx, "set-1", "hero.png", []byte("hello,shot!!"))
	if err == nil {
		t.Fatal("expected Commit failure")
	}
	if res == nil || res.Id != "shot-1" {
		t.Fatalf("expected reservation 'shot-1' to be returned alongside Commit error, got %+v", res)
	}
}

// TestHandWrittenSchemasMatchVendoredOpenAPI reflects over every hand-written
// *Attributes struct in app-store-connect and verifies that every non-legacy
// JSON attribute tag exists on the corresponding OpenAPI 4.3 schema.
func TestHandWrittenSchemasMatchVendoredOpenAPI(t *testing.T) {
	var parsed struct {
		Components struct {
			Schemas map[string]struct {
				Properties struct {
					Attributes struct {
						Properties map[string]json.RawMessage `json:"properties"`
					} `json:"attributes"`
				} `json:"properties"`
			} `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(spec.File, &parsed); err != nil {
		t.Fatalf("unmarshal vendored OpenAPI spec: %v", err)
	}

	// Historical backwards-compatible or write-only fields retained on structs.
	legacyAllowed := map[string]map[string]bool{
		"App":             {"availableInNewTerritories": true, "createdDate": true},
		"Certificate":     {"csrContent": true},
		"AppScreenshot":   {"uploaded": true},
		"InAppPurchaseV2": {"availableInAllTerritories": true},
	}

	cases := []struct {
		schemaName string
		typ        reflect.Type
	}{
		{"App", reflect.TypeOf(AppAttributes{})},
		{"Build", reflect.TypeOf(BuildAttributes{})},
		{"BetaGroup", reflect.TypeOf(BetaGroupAttributes{})},
		{"BundleId", reflect.TypeOf(BundleIDAttributes{})},
		{"Certificate", reflect.TypeOf(CertificateAttributes{})},
		{"Profile", reflect.TypeOf(ProfileAttributes{})},
		{"User", reflect.TypeOf(UserAttributes{})},
		{"UserInvitation", reflect.TypeOf(UserInvitationAttributes{})},
		{"AppStoreVersion", reflect.TypeOf(AppStoreVersionAttributes{})},
		{"AppStoreVersionLocalization", reflect.TypeOf(AppStoreVersionLocalizationAttributes{})},
		{"AppScreenshotSet", reflect.TypeOf(AppScreenshotSetAttributes{})},
		{"AppScreenshot", reflect.TypeOf(AppScreenshotAttributes{})},
		{"CustomerReview", reflect.TypeOf(CustomerReviewAttributes{})},
		{"CustomerReviewResponseV1", reflect.TypeOf(CustomerReviewResponseAttributes{})},
		{"InAppPurchaseV2", reflect.TypeOf(InAppPurchaseAttributes{})},
		{"SubscriptionGroup", reflect.TypeOf(SubscriptionGroupAttributes{})},
		{"ReviewSubmission", reflect.TypeOf(ReviewSubmissionAttributes{})},
		{"ReviewSubmissionItem", reflect.TypeOf(ReviewSubmissionItemAttributes{})},
	}

	for _, tc := range cases {
		schema, ok := parsed.Components.Schemas[tc.schemaName]
		if !ok {
			t.Fatalf("OpenAPI schema %q not found", tc.schemaName)
		}
		oaProps := schema.Properties.Attributes.Properties
		for i := 0; i < tc.typ.NumField(); i++ {
			field := tc.typ.Field(i)
			tag := strings.Split(field.Tag.Get("json"), ",")[0]
			if tag == "" || tag == "-" {
				continue
			}
			if legacyAllowed[tc.schemaName][tag] {
				continue
			}
			if _, exists := oaProps[tag]; !exists {
				t.Errorf("%s.%s: json tag %q does not exist in OpenAPI 4.3 schema %s.attributes",
					tc.typ.Name(), field.Name, tag, tc.schemaName)
			}
		}
	}
}
