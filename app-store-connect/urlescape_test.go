package AppStoreConnect

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestService_PathSegmentEscaping guards the URL-injection bug: a caller-
// supplied ID containing URL metacharacters must be percent-encoded into the
// path, never interpreted as query parameters or a fragment.
func TestService_PathSegmentEscaping(t *testing.T) {
	var gotPath, gotRawQuery string
	svc, _ := newTestService(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.EscapedPath()
		gotRawQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"type":"apps","id":"x","attributes":{}}}`))
	}))

	// The "?injected=1" must not become a real query parameter.
	_, _ = svc.Apps().Get(context.Background(), "123?injected=1", nil)

	if strings.Contains(gotRawQuery, "injected") {
		t.Errorf("injected query parameter leaked from ID: rawQuery=%q", gotRawQuery)
	}
	if !strings.Contains(gotPath, "%3F") {
		t.Errorf("'?' in ID should be percent-encoded into the path, got path=%q", gotPath)
	}
}

func TestService_PathTraversalSlashEscaping(t *testing.T) {
	var gotEscapedPath string
	svc, _ := newTestService(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotEscapedPath = r.URL.EscapedPath()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"type":"apps","id":"x","attributes":{}}}`))
	}))

	_, err := svc.Apps().Get(context.Background(), "../users/victim", nil)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if gotEscapedPath != "/v1/apps/..%2Fusers%2Fvictim" {
		t.Errorf("slash in ID was not segment-escaped: got %q, want /v1/apps/..%%2Fusers%%2Fvictim", gotEscapedPath)
	}
}

func TestPaginator_RejectsCrossOriginAndDowngradedNextLink(t *testing.T) {
	var leakedAuth bool
	evilSrv := newTestServerOnly(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			leakedAuth = true
		}
		w.WriteHeader(http.StatusOK)
	}))

	svc, _ := newTestService(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"type":"apps","id":"1","attributes":{}}],"links":{"next":"` + evilSrv + `/steal"}}`))
	}))

	it := svc.Apps().ListIterator(nil)
	if !it.Next(context.Background()) {
		t.Fatalf("first page should succeed: %v", it.Err())
	}
	if it.Next(context.Background()) {
		t.Fatal("second page pointing to cross-origin host must be rejected")
	}
	if it.Err() == nil {
		t.Fatal("expected ClientError on cross-origin next link")
	}
	if leakedAuth {
		t.Fatal("Authorization header leaked to cross-origin pagination link!")
	}
}

func newTestServerOnly(t *testing.T, h http.Handler) string {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return srv.URL
}

func staticAuthorizer(tok string) Authorizer {
	return AuthorizerFunc(func(req *http.Request) error {
		req.Header.Set("Authorization", "Bearer "+tok)
		return nil
	})
}

func TestDownloadSalesReportStream_ExceedsMaxResponseBytesReturnsClientError(t *testing.T) {
	var gzBuf bytes.Buffer
	zw := gzip.NewWriter(&gzBuf)
	_, _ = zw.Write([]byte(strings.Repeat("A", 128)))
	_ = zw.Close()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/a-gzip")
		_, _ = w.Write(gzBuf.Bytes())
	}))
	t.Cleanup(srv.Close)

	svc := New(Config{
		BaseURL:          srv.URL,
		Authorizer:       staticAuthorizer("tok"),
		MaxResponseBytes: 32,
	})
	rc, err := svc.Reports().DownloadSalesReportStream(context.Background(), SalesReportRequest{
		VendorNumber:  "123456",
		ReportType:    "SALES",
		ReportSubType: "SUMMARY",
		Frequency:     "DAILY",
		ReportDate:    "2026-01-01",
	})
	if err != nil {
		t.Fatalf("DownloadSalesReportStream open: %v", err)
	}
	defer rc.Close()

	_, readErr := io.ReadAll(rc)
	if readErr == nil {
		t.Fatal("expected error when stream exceeds MaxResponseBytes, got nil (silent truncation)")
	}
	var ce *ClientError
	if !errors.As(readErr, &ce) {
		t.Fatalf("expected *ClientError, got %T (%v)", readErr, readErr)
	}
}

func TestPaginator_RejectsUppercaseSchemeProtocolRelativeAndNonHTTPNextLinks(t *testing.T) {
	badLinks := []string{
		"HTTPS://evil.example/v1/apps?cursor=2",
		"//evil.example/v1/apps?cursor=2",
		"ftp://api.appstoreconnect.apple.com/v1/apps",
	}
	for _, link := range badLinks {
		t.Run(link, func(t *testing.T) {
			svc, _ := newTestService(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(`{"data":[{"type":"apps","id":"1","attributes":{}}],"links":{"next":"` + link + `"}}`))
			}))
			it := svc.Apps().ListIterator(nil)
			if !it.Next(context.Background()) {
				t.Fatalf("page 1 failed: %v", it.Err())
			}
			if it.Next(context.Background()) {
				t.Fatalf("page 2 with link %q must fail", link)
			}
			var ce *ClientError
			if !errors.As(it.Err(), &ce) {
				t.Fatalf("expected *ClientError for %q, got %v", link, it.Err())
			}
		})
	}
}

func TestNewSafeHTTPClient_BlocksHTTPSDowngradeAndStripsCrossHostAuth(t *testing.T) {
	var plainHit bool
	plainSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		plainHit = true
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(plainSrv.Close)

	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, plainSrv.URL+"/downgraded", http.StatusFound)
	}))
	t.Cleanup(tlsSrv.Close)

	safeClient := NewSafeHTTPClient(5 * time.Second)
	safeClient.Transport = tlsSrv.Client().Transport

	req, _ := http.NewRequest("GET", tlsSrv.URL+"/start", nil)
	req.Header.Set("Authorization", "Bearer secret-jwt")
	resp, err := safeClient.Do(req)
	if resp != nil {
		_ = resp.Body.Close()
	}
	if err == nil {
		t.Fatal("expected error on HTTPS -> HTTP redirect downgrade")
	}
	if plainHit {
		t.Fatal("downgraded HTTP target should never be contacted")
	}
}

func TestExecuteUploadOperations_RejectsCleartextWhenServiceIsHTTPS(t *testing.T) {
	var hit bool
	plainUpload := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit = true
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(plainUpload.Close)

	svc := New(Config{
		BaseURL:    "https://api.appstoreconnect.apple.com",
		Authorizer: staticAuthorizer("tok"),
	})
	err := svc.AppScreenshots().ExecuteUploadOperations(context.Background(), []UploadOperation{
		{Method: "PUT", URL: plainUpload.URL + "/upload", Offset: 0, Length: 4},
	}, []byte("DATA"))
	var ce *ClientError
	if !errors.As(err, &ce) {
		t.Fatalf("expected *ClientError rejecting http upload URL, got %v", err)
	}
	if hit {
		t.Fatal("cleartext upload URL should not be called when Service uses https")
	}
}

func TestSendWithRetry_FailsFastWhenRetryAfterExceedsMaxRetryWait(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Retry-After", "3600")
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"errors":[{"status":"429","code":"RATE_LIMIT_EXCEEDED","title":"Too Many Requests"}]}`))
	}))
	t.Cleanup(srv.Close)

	svc := New(Config{
		BaseURL:        srv.URL,
		Authorizer:     staticAuthorizer("tok"),
		MaxRetries:     3,
		RetryBaseDelay: 10 * time.Millisecond,
		MaxRetryWait:   100 * time.Millisecond,
	})
	start := time.Now()
	_, err := svc.Apps().List(context.Background(), nil)
	elapsed := time.Since(start)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusTooManyRequests {
		t.Fatalf("expected 429 *APIError, got %v", err)
	}
	if calls != 1 {
		t.Errorf("calls = %d, want 1 (fail fast without retrying)", calls)
	}
	if elapsed > time.Second {
		t.Errorf("fail-fast took too long: %v", elapsed)
	}
}

func TestSubResourceIterators_RejectEmptyParentIDLocally(t *testing.T) {
	calls := 0
	svc, _ := newTestService(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(http.StatusOK)
	}))

	check := func(name string, next func(context.Context) bool, errFn func() error) {
		t.Helper()
		if next(context.Background()) {
			t.Errorf("%s: Next() returned true for empty parent ID", name)
		}
		var ce *ClientError
		if !errors.As(errFn(), &ce) {
			t.Errorf("%s: Err() = %v, want *ClientError", name, errFn())
		}
	}

	it1 := svc.AppStoreVersions().ListForAppIterator("", nil)
	check("AppStoreVersions", it1.Next, it1.Err)
	it2 := svc.AppStoreVersionLocalizations().ListForVersionIterator("", nil)
	check("AppStoreVersionLocalizations", it2.Next, it2.Err)
	it3 := svc.AppScreenshotSets().ListForLocalizationIterator("", nil)
	check("AppScreenshotSets", it3.Next, it3.Err)
	it4 := svc.CustomerReviews().ListForAppIterator("", nil)
	check("CustomerReviews", it4.Next, it4.Err)
	it5 := svc.InAppPurchases().ListForAppIterator("", nil)
	check("InAppPurchases", it5.Next, it5.Err)
	it6 := svc.SubscriptionGroups().ListForAppIterator("", nil)
	check("SubscriptionGroups", it6.Next, it6.Err)
	it7 := svc.ReviewSubmissions().ListForAppIterator("", nil)
	check("ReviewSubmissions", it7.Next, it7.Err)

	if calls != 0 {
		t.Fatalf("expected 0 HTTP requests for empty parent IDs, got %d", calls)
	}
}

func TestPaginator_SupportsRelativeNextLinkWithQueryAndDetectsLoops(t *testing.T) {
	calls := 0
	svc, _ := newTestService(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		if calls == 1 {
			// Relative pagination link carrying query parameters.
			_, _ = w.Write([]byte(`{"data":[{"type":"apps","id":"1","attributes":{}}],"links":{"next":"/v1/apps?cursor=page2"}}`))
			return
		}
		if r.URL.Path != "/v1/apps" || r.URL.Query().Get("cursor") != "page2" {
			t.Errorf("relative next link mangled: path=%q rawQuery=%q", r.URL.Path, r.URL.RawQuery)
		}
		// Return a self-referential next link to trigger loop detection.
		_, _ = w.Write([]byte(`{"data":[{"type":"apps","id":"2","attributes":{}}],"links":{"next":"/v1/apps?cursor=page2"}}`))
	}))

	_, err := svc.Apps().ListAll(context.Background(), nil)
	var ce *ClientError
	if !errors.As(err, &ce) || !strings.Contains(ce.Message, "pagination loop detected") {
		t.Fatalf("expected pagination loop *ClientError, got %v", err)
	}
	if calls != 2 {
		t.Fatalf("calls = %d, want 2 (stopped before 3rd duplicate fetch)", calls)
	}
}

func TestPaginator_RejectsUserInfoAndFragmentInNextLink(t *testing.T) {
	svc, srv := newTestService(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	host := strings.TrimPrefix(srv.URL, "http://")
	for _, bad := range []string{
		"http://user:pass@" + host + "/v1/apps",
		srv.URL + "/v1/apps#frag",
		"/v1/apps#frag",
	} {
		if _, err := svc.resolveURL(bad, nil); err == nil {
			t.Errorf("resolveURL(%q) should fail, got nil", bad)
		}
	}
}

func TestDownloadSalesReportStream_BoundsMalformedGzipHeader(t *testing.T) {
	// Malicious GZIP header: magic 0x1f 0x8b, deflate 0x08, FLG=0x08 (FNAME),
	// 6 header bytes, followed by 128 KiB of non-NUL bytes (unterminated FNAME).
	payload := append([]byte{0x1f, 0x8b, 0x08, 0x08, 0, 0, 0, 0, 0, 0xff}, bytes.Repeat([]byte{'X'}, 128<<10)...)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/a-gzip")
		_, _ = w.Write(payload)
	}))
	t.Cleanup(srv.Close)

	svc := New(Config{
		BaseURL:          srv.URL,
		Authorizer:       staticAuthorizer("tok"),
		MaxResponseBytes: 32,
	})
	rc, err := svc.Reports().DownloadSalesReportStream(context.Background(), SalesReportRequest{
		VendorNumber:  "123456",
		ReportType:    "SALES",
		ReportSubType: "SUMMARY",
		Frequency:     "DAILY",
		ReportDate:    "2026-01-01",
	})
	if rc != nil {
		_ = rc.Close()
	}
	var ce *ClientError
	if !errors.As(err, &ce) {
		t.Fatalf("expected *ClientError bounding oversized GZIP header, got %v", err)
	}
}

func TestService_NilContextZeroValueUpdatesAndBlankSliceIDs(t *testing.T) {
	svc, _ := newTestService(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"type":"apps","id":"1","attributes":{"primaryLocale":"en-US"}}}`))
	}))

	// Zero-value *AppUpdate and nil context must not panic.
	var zeroUpd AppUpdate
	zeroUpd.PrimaryLocale("en-US")
	if zeroUpd.IsEmpty() || (*AppUpdate)(nil).IsEmpty() != true {
		t.Fatal("unexpected IsEmpty state on AppUpdate")
	}
	//nolint:staticcheck // SA1012: intentionally verifying nil context resilience
	if _, err := svc.Apps().Update(nil, "1", &zeroUpd); err != nil {
		t.Fatalf("Apps.Update with nil ctx and zero-value AppUpdate: %v", err)
	}

	// Zero-value Paginator must fail cleanly rather than panicking.
	var zeroPag Paginator[AppAttributes]
	if zeroPag.Next(context.Background()) || zeroPag.Err() == nil {
		t.Fatal("expected zero-value Paginator to fail cleanly")
	}

	// Slice containing blank ID must be rejected locally.
	if err := svc.BetaGroups().AddBuilds(context.Background(), "grp-1", []string{"b1", ""}); err == nil {
		t.Error("expected error for blank buildID element")
	}
}

func TestSendWithRetry_OverflowRetryAfterFailsFast(t *testing.T) {
	for _, ra := range []string{"9223372037", "99999999999999999999999999"} {
		t.Run(ra, func(t *testing.T) {
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.Header().Set("Retry-After", ra)
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"errors":[{"code":"RATE_LIMIT_EXCEEDED"}]}`))
			}))
			t.Cleanup(srv.Close)

			svc := New(Config{
				BaseURL:        srv.URL,
				Authorizer:     staticAuthorizer("tok"),
				MaxRetries:     3,
				RetryBaseDelay: 5 * time.Millisecond,
				MaxRetryWait:   50 * time.Millisecond,
			})
			_, err := svc.Apps().List(context.Background(), nil)
			var apiErr *APIError
			if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusTooManyRequests {
				t.Fatalf("expected 429 *APIError, got %v", err)
			}
			if calls != 1 {
				t.Fatalf("Retry-After=%s must fail fast on attempt 1, got %d attempts", ra, calls)
			}
		})
	}
}

func TestDownloadSalesReport_SmallLimitGzipFramingSlackAndPlainCap(t *testing.T) {
	tsv := "A\tB\n1\t2\n" // 8 bytes decompressed, ~28 bytes gzipped
	var gzBuf bytes.Buffer
	zw := gzip.NewWriter(&gzBuf)
	_, _ = zw.Write([]byte(tsv))
	_ = zw.Close()

	mode := "gzip"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if mode == "gzip" {
			w.Header().Set("Content-Type", "application/a-gzip")
			_, _ = w.Write(gzBuf.Bytes())
			return
		}
		w.Header().Set("Content-Type", "text/tab-separated-values")
		_, _ = w.Write([]byte(strings.Repeat("P", 32)))
	}))
	t.Cleanup(srv.Close)

	svc := New(Config{
		BaseURL:          srv.URL,
		Authorizer:       staticAuthorizer("tok"),
		MaxResponseBytes: 16,
	})
	req := SalesReportRequest{
		VendorNumber:  "123",
		ReportType:    "SALES",
		ReportSubType: "SUMMARY",
		Frequency:     "DAILY",
		ReportDate:    "2026-01-01",
	}
	got, err := svc.Reports().DownloadSalesReport(context.Background(), req)
	if err != nil || string(got) != tsv {
		t.Fatalf("DownloadSalesReport gzip within decompressed limit: got=%q err=%v", string(got), err)
	}

	mode = "plain"
	if _, err := svc.Reports().DownloadSalesReport(context.Background(), req); err == nil {
		t.Fatal("expected plain uncompressed payload > MaxResponseBytes to fail")
	}
}

func TestSkippedServices_ComplementaryCRUDAndIterators(t *testing.T) {
	ctx := context.Background()
	svc, _ := newTestService(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == "GET" && r.URL.Path == "/v1/reviewSubmissions/sub-1/items":
			_, _ = w.Write([]byte(`{"data":[{"type":"reviewSubmissionItems","id":"item-1","attributes":{"state":"READY_FOR_REVIEW"}}]}`))
		case r.Method == "GET" && r.URL.Path == "/v1/appScreenshotSets/set-1/appScreenshots":
			_, _ = w.Write([]byte(`{"data":[{"type":"appScreenshots","id":"shot-1","attributes":{"fileName":"a.png"}}]}`))
		case r.Method == "GET" && r.URL.Path == "/v1/customerReviewResponses/resp-1":
			_, _ = w.Write([]byte(`{"data":{"type":"customerReviewResponses","id":"resp-1","attributes":{"responseBody":"Thanks"}}}`))
		case r.Method == "GET" && r.URL.Path == "/v1/customerReviews/rev-1/response":
			_, _ = w.Write([]byte(`{"data":{"type":"customerReviewResponses","id":"resp-1","attributes":{"responseBody":"Thanks"}}}`))
		case r.Method == "GET" && r.URL.Path == "/v1/userInvitations/inv-1":
			_, _ = w.Write([]byte(`{"data":{"type":"userInvitations","id":"inv-1","attributes":{"email":"dev@example.com"}}}`))
		case r.Method == "DELETE" && r.URL.Path == "/v1/betaGroups/grp-1/relationships/builds":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == "DELETE" && r.URL.Path == "/v1/betaGroups/grp-1/relationships/betaTesters":
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))

	items, err := svc.ReviewSubmissions().ListItemsAll(ctx, "sub-1", nil)
	if err != nil || len(items) != 1 || items[0].Id != "item-1" {
		t.Fatalf("ListItemsAll: items=%+v err=%v", items, err)
	}
	if it := svc.ReviewSubmissions().ListItemsIterator("", nil); it.Next(ctx) || it.Err() == nil {
		t.Fatal("expected empty submissionID ListItemsIterator to fail locally")
	}

	shots, err := svc.AppScreenshots().ListForSetAll(ctx, "set-1", nil)
	if err != nil || len(shots) != 1 || shots[0].Id != "shot-1" {
		t.Fatalf("ListForSetAll: shots=%+v err=%v", shots, err)
	}
	if it := svc.AppScreenshots().ListForSetIterator("", nil); it.Next(ctx) || it.Err() == nil {
		t.Fatal("expected empty screenshotSetID ListForSetIterator to fail locally")
	}

	r1, err := svc.CustomerReviews().GetResponse(ctx, "resp-1", nil)
	if err != nil || r1.Id != "resp-1" {
		t.Fatalf("GetResponse: %+v err=%v", r1, err)
	}
	r2, err := svc.CustomerReviews().GetResponseForReview(ctx, "rev-1", nil)
	if err != nil || r2.Id != "resp-1" {
		t.Fatalf("GetResponseForReview: %+v err=%v", r2, err)
	}

	inv, err := svc.UserInvitations().Get(ctx, "inv-1", nil)
	if err != nil || inv.Attributes.Email != "dev@example.com" {
		t.Fatalf("UserInvitations.Get: %+v err=%v", inv, err)
	}

	if err := svc.BetaGroups().RemoveBuilds(ctx, "grp-1", []string{"b-1"}); err != nil {
		t.Fatalf("RemoveBuilds: %v", err)
	}
	if err := svc.BetaGroups().RemoveBetaTesters(ctx, "grp-1", []string{"t-1"}); err != nil {
		t.Fatalf("RemoveBetaTesters: %v", err)
	}
}

func TestResolveURL_RejectsDotSegmentsAndEnforcesBasePathPrefix(t *testing.T) {
	ctx := context.Background()
	var leakedToOtherTenant bool
	var hitPaths []string
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hitPaths = append(hitPaths, r.URL.Path+"?"+r.URL.RawQuery)
		if strings.HasPrefix(r.URL.Path, "/other-tenant") {
			if r.Header.Get("Authorization") != "" {
				leakedToOtherTenant = true
			}
			w.WriteHeader(http.StatusOK)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/asc-proxy/v1/apps" && r.URL.Query().Get("cursor") == "":
			_, _ = w.Write([]byte(`{"data":[{"type":"apps","id":"1","attributes":{}}],"links":{"next":"/asc-proxy/v1/apps?cursor=p2"}}`))
		case r.URL.Path == "/asc-proxy/v1/apps" && r.URL.Query().Get("cursor") == "p2":
			_, _ = w.Write([]byte(`{"data":[{"type":"apps","id":"2","attributes":{}}],"links":{"next":"` + srv.URL + `/other-tenant/secret"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	svc := New(Config{
		BaseURL:    srv.URL + "/asc-proxy",
		Authorizer: staticAuthorizer("secret-asc-jwt"),
	})

	// 1. Standalone "." and ".." resource IDs must fail locally before any HTTP call.
	for _, dotID := range []string{".", ".."} {
		if _, err := svc.Apps().Get(ctx, dotID, nil); err == nil {
			t.Errorf("expected dot-segment ID %q to be rejected", dotID)
		}
	}
	if len(hitPaths) != 0 {
		t.Fatalf("expected 0 HTTP hits on dot-segment IDs, got %v", hitPaths)
	}

	// 2. Dot-segments inside pagination next links must be rejected.
	for _, badLink := range []string{
		srv.URL + "/asc-proxy/v1/apps/../users",
		srv.URL + "/asc-proxy/%2e%2e/other-tenant/secret",
		"/v1/apps/../users",
	} {
		if _, err := svc.resolveURL(badLink, nil); err == nil {
			t.Errorf("expected resolveURL(%q) to reject dot-segment traversal", badLink)
		}
	}

	// 3. Relative next link with proxy prefix ("/asc-proxy/v1/apps?cursor=p2") works without
	// doubling "/asc-proxy", while same-host escape to "/other-tenant/secret" is blocked!
	it := svc.Apps().ListIterator(nil)
	if !it.Next(ctx) {
		t.Fatalf("page 1 failed: %v", it.Err())
	}
	if !it.Next(ctx) {
		t.Fatalf("page 2 with proxy-prefixed relative link failed: %v", it.Err())
	}
	if it.Next(ctx) {
		t.Fatal("page 3 escaping /asc-proxy base path prefix must fail")
	}
	if leakedToOtherTenant {
		t.Fatal("Authorization token leaked outside BaseURL path prefix!")
	}
}

func TestUsersUpdate_VisibleAppsAndValidation(t *testing.T) {
	ctx := context.Background()
	var gotBody map[string]any
	svc, _ := newTestService(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotBody = readBodyAsMap(t, r)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":{"type":"users","id":"u-1","attributes":{"allAppsVisible":false}}}`))
	}))

	// Empty Roles() or blank VisibleApps("") must fail locally.
	if _, err := svc.Users().Update(ctx, "u-1", NewUserUpdate().Roles()); err == nil {
		t.Error("expected error for empty Roles()")
	}
	if _, err := svc.Users().Update(ctx, "u-1", NewUserUpdate().VisibleApps("app-1", "  ")); err == nil {
		t.Error("expected error for blank ID in VisibleApps")
	}
	if _, err := svc.Apps().Get(ctx, "   ", nil); err == nil {
		t.Error("expected error for whitespace-only ID")
	}
	if gotBody != nil {
		t.Fatal("invalid UserUpdate must not send HTTP request")
	}

	// Overwriting an initially empty Roles() call with a valid role must succeed (non-sticky validation).
	upd := NewUserUpdate().
		Roles().
		Roles("APP_MANAGER").
		AllAppsVisible(false).
		VisibleApps("app-1", "app-2")
	user, err := svc.Users().Update(ctx, "u-1", upd)
	if err != nil || user.Id != "u-1" {
		t.Fatalf("Users.Update with VisibleApps: user=%+v err=%v", user, err)
	}
	data, _ := gotBody["data"].(map[string]any)
	rels, _ := data["relationships"].(map[string]any)
	vis, _ := rels["visibleApps"].(map[string]any)
	items, _ := vis["data"].([]any)
	if len(items) != 2 {
		t.Fatalf("expected 2 visibleApps relationship items, got %+v", gotBody)
	}

	// Nil receiver guards on exported error, Document, and Paginator types.
	var nilAPI *APIError
	var nilCE *ClientError
	var nilDoc *Document[AppAttributes]
	var nilPag *Paginator[AppAttributes]
	if nilAPI.Error() != "<nil>" || nilAPI.HasCode("X") {
		t.Error("nil *APIError misbehaved")
	}
	if nilCE.Error() != "<nil>" || nilCE.Unwrap() != nil {
		t.Error("nil *ClientError misbehaved")
	}
	if _, err := nilDoc.AsResource(); err == nil {
		t.Error("nil *Document.AsResource() should return error")
	}
	if col, err := nilDoc.AsCollection(); err != nil || col != nil {
		t.Errorf("nil *Document.AsCollection() = (%v, %v)", col, err)
	}
	if nilPag.Next(ctx) || nilPag.Page() != nil || nilPag.Err() != nil {
		t.Error("nil *Paginator Next/Page/Err misbehaved")
	}
	if _, err := nilPag.All(ctx); err == nil {
		t.Error("nil *Paginator.All() should return error")
	}
	if NewSafeHTTPClient(0).Timeout != 0 {
		t.Error("NewSafeHTTPClient(0) must preserve Timeout == 0 for context-driven deadlines")
	}
}

type zeroProbeReader struct {
	data      []byte
	offset    int
	sentEmpty bool
}

func (z *zeroProbeReader) Read(p []byte) (int, error) {
	if z.offset >= len(z.data) {
		return 0, io.EOF
	}
	// Simulate an io.Reader returning (0, nil) once right at the cap boundary.
	if z.offset == 4 && !z.sentEmpty {
		z.sentEmpty = true
		return 0, nil
	}
	n := copy(p, z.data[z.offset:])
	z.offset += n
	return n, nil
}

type infiniteZeroReader struct{}

func (infiniteZeroReader) Read([]byte) (int, error) { return 0, nil }

func TestBoundedStreamReader_HandlesZeroByteNilErrorAtBoundary(t *testing.T) {
	br := &boundedStreamReader{
		r:     &zeroProbeReader{data: []byte("12345")},
		limit: 4,
	}
	got, err := io.ReadAll(br)
	var ce *ClientError
	if !errors.As(err, &ce) {
		t.Fatalf("expected *ClientError when stream exceeds limit after (0, nil) read, got data=%q err=%v", got, err)
	}

	brStuck := &boundedStreamReader{
		r:     infiniteZeroReader{},
		limit: 0,
	}
	var buf [4]byte
	if _, err := brStuck.Read(buf[:]); !errors.Is(err, io.ErrNoProgress) {
		t.Fatalf("expected io.ErrNoProgress on pathological (0, nil) reader, got %v", err)
	}
}
