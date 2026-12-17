package Apple

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-resty/resty/v2"
	"github.com/godrealms/go-apple-sdk/v2/types"
)

// testPrivateKeyPEM generates a fresh P-256 ES256 key in PKCS#8 PEM form,
// suitable for NewClient in tests that need JWT signing to succeed.
func testPrivateKeyPEM(t *testing.T) string {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}

// newTestClient returns a Client whose per-service resty clients all target an
// httptest server running handler, with AppStoreServer selected by default.
// The real JWT auth middleware runs (signing with the generated test key), so
// requests carry a genuine Authorization header.
func newTestClient(t *testing.T, handler http.Handler) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	c := NewClient(false, "KID123", "ISS456", "com.example.app", testPrivateKeyPEM(t))
	for svc := range c.clients {
		c.clients[svc].SetBaseURL(srv.URL)
	}
	c.SetService(AppStoreServerClient)
	return c
}

// TestRequest_MultiValueQueryParam guards the []string query-param bug: all
// values must reach the wire, not just the last one.
func TestRequest_MultiValueQueryParam(t *testing.T) {
	var got []string
	c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.Query()["status"]
		_, _ = w.Write([]byte(`{}`))
	}))
	err := c.Request(RequestParams{
		Method:      "GET",
		Path:        "/x",
		QueryParams: map[string]any{"status": []string{"1", "2", "3"}},
	})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if len(got) != 3 {
		t.Errorf("multi-value query lost: got %v, want 3 values [1 2 3]", got)
	}
}

// TestRequest_3xxReturnsError guards the silent-nil bug: a non-2xx (here a
// 304) response must surface an error rather than nil + empty result.
func TestRequest_3xxReturnsError(t *testing.T) {
	log.SetOutput(bytes.NewBuffer(nil))
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotModified) // 304, never auto-followed
	}))
	err := c.Request(RequestParams{Method: "GET", Path: "/x", Result: &struct{}{}})
	if err == nil {
		t.Fatal("3xx response should return an error, not nil")
	}
}

// TestHandleError_StatusMatrix locks down which status classes are errors.
func TestHandleError_StatusMatrix(t *testing.T) {
	log.SetOutput(bytes.NewBuffer(nil)) // silence handleError's diagnostic dump
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	cases := []struct {
		name    string
		status  int
		body    string
		wantErr bool
	}{
		{"200_ok", http.StatusOK, `{}`, false},
		{"304_not_modified", http.StatusNotModified, ``, true},
		{"400_json_error", http.StatusBadRequest, `{"errorMessage":"bad"}`, true},
		{"500_raw", http.StatusInternalServerError, `oops`, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.body != "" {
					w.Header().Set("Content-Type", "application/json")
				}
				w.WriteHeader(tc.status)
				if tc.body != "" {
					_, _ = w.Write([]byte(tc.body))
				}
			}))
			err := c.Request(RequestParams{Method: "GET", Path: "/x", Result: &struct{}{}})
			if (err != nil) != tc.wantErr {
				t.Errorf("status %d: err=%v, wantErr=%v", tc.status, err, tc.wantErr)
			}
		})
	}
}

// TestHandleError_RedactsAuthorization guards the credential-leak bug: the
// real signed Bearer token sent on the request must never appear in the
// diagnostic log output.
func TestHandleError_RedactsAuthorization(t *testing.T) {
	var buf bytes.Buffer
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })

	var seenAuth string
	c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenAuth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"errorMessage":"nope"}`))
	}))
	c.debugLogging = true
	_ = c.Request(RequestParams{Method: "GET", Path: "/x"})

	if !strings.HasPrefix(seenAuth, "Bearer ") {
		t.Fatalf("expected middleware to send a Bearer token, got %q", seenAuth)
	}
	token := strings.TrimPrefix(seenAuth, "Bearer ")
	if strings.Contains(buf.String(), token) {
		t.Error("Authorization token leaked into diagnostic log output")
	}
	if !strings.Contains(buf.String(), "[REDACTED]") {
		t.Error("expected diagnostic log output to contain [REDACTED]")
	}
}

func TestHandleError_NumericServerErrorCodeAndUnmatchedJSON(t *testing.T) {
	c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/numeric" {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"errorCode":4040010,"errorMessage":"Transaction id not found."}`))
			return
		}
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"errors":[{"code":"FORBIDDEN_ERROR","title":"Forbidden"}]}`))
	}))

	err := c.Request(RequestParams{Service: AppStoreServerClient, Method: "GET", Path: "/numeric"})
	var srvErr *ServerAPIError
	if !errors.As(err, &srvErr) {
		t.Fatalf("expected *ServerAPIError, got %T: %v", err, err)
	}
	if srvErr.ErrorCode != 4040010 || srvErr.StatusCode != http.StatusNotFound {
		t.Errorf("got code=%d status=%d, want 4040010 / 404", srvErr.ErrorCode, srvErr.StatusCode)
	}
	if !strings.Contains(err.Error(), "4040010") {
		t.Errorf("error string lost numeric errorCode: %v", err)
	}

	// Non-matching JSON must preserve raw body rather than blanking ErrorCode/Message.
	err2 := c.Request(RequestParams{Service: AppStoreServerClient, Method: "GET", Path: "/other"})
	if !errors.As(err2, &srvErr) || !strings.Contains(err2.Error(), "FORBIDDEN_ERROR") {
		t.Errorf("expected raw JSON body preserved in error, got: %v", err2)
	}
}

func TestRequest_PathParamEscapingAndStatelessService(t *testing.T) {
	var gotEscapedPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotEscapedPath = r.URL.EscapedPath()
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)

	c := NewClient(false, "KID", "ISS", "BID", testPrivateKeyPEM(t),
		WithServiceBaseURL(AppStoreServerClient, srv.URL),
		WithServiceBaseURL(AppStoreConnectClient, srv.URL))
	// Even with SetService pointing elsewhere, RequestParams.Service routes statelessly.
	c.SetService(AppStoreConnectClient)

	err := c.Request(RequestParams{
		Service:    AppStoreServerClient,
		Method:     "GET",
		Path:       "/inApps/v1/lookup/{orderId}",
		PathParams: map[string]string{"orderId": "../transactions/99?x=1"},
	})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if gotEscapedPath != "/inApps/v1/lookup/..%2Ftransactions%2F99%3Fx=1" {
		t.Errorf("unexpected escaped path: %q", gotEscapedPath)
	}
}

func TestClient_AppStoreConnectHonorsBaseURLAndCachesTokens(t *testing.T) {
	var hits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	t.Cleanup(srv.Close)

	c := NewClient(false, "KID", "ISS", "BID", testPrivateKeyPEM(t),
		WithServiceBaseURL(AppStoreConnectClient, srv.URL))

	svc1 := c.AppStoreConnect()
	svc2 := c.AppStoreConnect()
	if svc1 != svc2 {
		t.Error("expected Client.AppStoreConnect() to return cached shared *Service")
	}
	if _, err := c.AppStoreConnect().Apps().List(context.Background(), nil); err != nil {
		t.Fatalf("Apps().List: %v", err)
	}
	if hits != 1 {
		t.Errorf("expected mock ASC server to be hit once, got %d", hits)
	}

	tok1, err := c.GenerateAppStoreServerAuthorizationJWT()
	if err != nil {
		t.Fatal(err)
	}
	tok2, err := c.GenerateAppStoreServerAuthorizationJWT()
	if err != nil {
		t.Fatal(err)
	}
	if tok1 != tok2 {
		t.Error("expected server JWT to be cached across immediate calls")
	}
}

// TestWithServiceBaseURL verifies the option redirects a service's requests
// to a caller-supplied base URL (used by tests and proxy/mock setups).
func TestWithServiceBaseURL(t *testing.T) {
	var hit bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hit = true
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)

	c := NewClient(false, "KID", "ISS", "BID", testPrivateKeyPEM(t),
		WithServiceBaseURL(AppStoreServerClient, srv.URL))
	c.SetService(AppStoreServerClient)
	if err := c.Request(RequestParams{Method: "GET", Path: "/x", Result: &struct{}{}}); err != nil {
		t.Fatalf("Request: %v", err)
	}
	if !hit {
		t.Error("request did not reach the overridden base URL")
	}
}

// TestRedactSensitiveHeaders is a focused unit test for the redaction helper.
func TestRedactSensitiveHeaders(t *testing.T) {
	h := http.Header{}
	h.Set("Authorization", "Bearer secret")
	h.Set("Cookie", "session=abc")
	h.Set("Content-Type", "application/json")

	got := redactSensitiveHeaders(h)
	if got.Get("Authorization") != "[REDACTED]" {
		t.Errorf("Authorization not redacted: %q", got.Get("Authorization"))
	}
	if got.Get("Cookie") != "[REDACTED]" {
		t.Errorf("Cookie not redacted: %q", got.Get("Cookie"))
	}
	if got.Get("Content-Type") != "application/json" {
		t.Errorf("Content-Type should be untouched: %q", got.Get("Content-Type"))
	}
	// The original header must not be mutated.
	if h.Get("Authorization") != "Bearer secret" {
		t.Error("redactSensitiveHeaders mutated the original header")
	}
}

func TestRequest_QueryParamsNamedTypesAndSlices(t *testing.T) {
	var gotQuery map[string][]string
	c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.Query()
		_, _ = w.Write([]byte(`{}`))
	}))

	rev := types.Revision("rev-1")
	err := c.Request(RequestParams{
		Service: AppStoreServerClient,
		Method:  "GET",
		Path:    "/inApps/v2/history/tx1",
		QueryParams: map[string]any{
			"sort":        types.SORT_DESCENDING,
			"revision":    &rev,
			"startDate":   types.Timestamp(1700000000000),
			"productType": []types.ProductType{types.PRODUCT_TYPE_AUTO_RENEWABLE, types.PRODUCT_TYPE_CONSUMABLE},
			"count":       uint64(7),
			"nilPtr":      (*types.Revision)(nil),
		},
	})
	if err != nil {
		t.Fatalf("Request: %v", err)
	}
	if got := gotQuery["sort"]; len(got) != 1 || got[0] != "DESCENDING" {
		t.Errorf("sort = %v, want [DESCENDING] (without JSON quotes)", got)
	}
	if got := gotQuery["revision"]; len(got) != 1 || got[0] != "rev-1" {
		t.Errorf("revision = %v, want [rev-1]", got)
	}
	if got := gotQuery["startDate"]; len(got) != 1 || got[0] != "1700000000000" {
		t.Errorf("startDate = %v, want [1700000000000]", got)
	}
	if got := gotQuery["productType"]; len(got) != 2 || got[0] != "AUTO_RENEWABLE" || got[1] != "CONSUMABLE" {
		t.Errorf("productType = %v, want [AUTO_RENEWABLE CONSUMABLE]", got)
	}
	if got := gotQuery["count"]; len(got) != 1 || got[0] != "7" {
		t.Errorf("count = %v, want [7]", got)
	}
	if _, exists := gotQuery["nilPtr"]; exists {
		t.Errorf("nil pointer query param should be omitted, got %v", gotQuery["nilPtr"])
	}
}

func TestWithMiddleware_ExecutionAndErrorShortCircuit(t *testing.T) {
	var order []string
	var serverHit bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		serverHit = true
		if r.Header.Get("X-Trace") != "mw1-mw2" {
			t.Errorf("X-Trace = %q, want mw1-mw2", r.Header.Get("X-Trace"))
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)

	c := NewClient(false, "KID", "ISS", "BID", testPrivateKeyPEM(t),
		WithServiceBaseURL(AppStoreServerClient, srv.URL),
		WithMiddleware(
			func(req *resty.Request) error {
				order = append(order, "mw1")
				req.SetHeader("X-Trace", "mw1")
				return nil
			},
			nil, // nil middleware should be ignored safely
			func(req *resty.Request) error {
				order = append(order, "mw2")
				req.SetHeader("X-Trace", req.Header.Get("X-Trace")+"-mw2")
				return nil
			},
		),
	)
	if err := c.Request(RequestParams{Service: AppStoreServerClient, Method: "GET", Path: "/ok"}); err != nil {
		t.Fatalf("Request: %v", err)
	}
	if !serverHit || strings.Join(order, ",") != "mw1,mw2" {
		t.Fatalf("middleware order=%v serverHit=%v", order, serverHit)
	}

	// Short-circuiting middleware must abort before hitting the server.
	serverHit = false
	sentinel := errors.New("middleware abort")
	cAbort := NewClient(false, "KID", "ISS", "BID", testPrivateKeyPEM(t),
		WithServiceBaseURL(AppStoreServerClient, srv.URL),
		WithMiddleware(func(req *resty.Request) error { return sentinel }),
	)
	err := cAbort.Request(RequestParams{Service: AppStoreServerClient, Method: "GET", Path: "/blocked"})
	if !errors.Is(err, sentinel) {
		t.Fatalf("err = %v, want %v", err, sentinel)
	}
	if serverHit {
		t.Fatal("server should not be contacted when middleware returns an error")
	}
}

func TestRequest_AppStoreConnectClientUsesUnscopedCachedJWT(t *testing.T) {
	var authHeaders []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeaders = append(authHeaders, r.Header.Get("Authorization"))
		if r.URL.Path != "/v1/apps/app-42" || r.URL.Query().Get("fields[apps]") != "name" {
			t.Errorf("unexpected path/query: %s?%s", r.URL.Path, r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)

	c := NewClient(false, "KID", "ISS", "BID", testPrivateKeyPEM(t),
		WithServiceBaseURL(AppStoreConnectClient, srv.URL))

	for i := 0; i < 2; i++ {
		err := c.Request(RequestParams{
			Service:     AppStoreConnectClient,
			Method:      "GET",
			Path:        "/v1/apps/{id}",
			PathParams:  map[string]string{"id": "app-42"},
			QueryParams: map[string]any{"fields[apps]": "name"},
		})
		if err != nil {
			t.Fatalf("Request %d: %v", i, err)
		}
	}
	if len(authHeaders) != 2 || !strings.HasPrefix(authHeaders[0], "Bearer ") {
		t.Fatalf("authHeaders = %v", authHeaders)
	}
	if authHeaders[0] != authHeaders[1] {
		t.Errorf("expected cached unscoped ASC JWT across calls, got %q vs %q", authHeaders[0], authHeaders[1])
	}
}

func TestClient_RestyBlocksHTTPSDowngradeRedirect(t *testing.T) {
	var plainHit bool
	plainSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		plainHit = true
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(plainSrv.Close)

	tlsSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, plainSrv.URL+"/downgrade", http.StatusFound)
	}))
	t.Cleanup(tlsSrv.Close)

	c := NewClient(false, "KID", "ISS", "BID", testPrivateKeyPEM(t),
		WithServiceBaseURL(AppStoreServerClient, tlsSrv.URL))
	c.clients[AppStoreServerClient].SetTransport(tlsSrv.Client().Transport)

	err := c.Request(RequestParams{
		Service: AppStoreServerClient,
		Method:  "GET",
		Path:    "/inApps/v1/transactions/tx1",
	})
	if err == nil {
		t.Fatal("expected error when HTTPS server redirects to plaintext HTTP")
	}
	if plainHit {
		t.Fatal("plaintext redirect target must never be contacted")
	}
}

func TestParseFlexibleErrorCode_RejectsPartialNumericPrefix(t *testing.T) {
	num, str := parseFlexibleErrorCode([]byte(`"404_NOT_FOUND"`))
	if num != 0 || str != "404_NOT_FOUND" {
		t.Errorf("got (%d, %q), want (0, \"404_NOT_FOUND\")", num, str)
	}
	num2, str2 := parseFlexibleErrorCode([]byte(`"4040010"`))
	if num2 != 4040010 || str2 != "4040010" {
		t.Errorf("got (%d, %q), want (4040010, \"4040010\")", num2, str2)
	}
}

func TestClient_RestyRetryAfterFailFastOverflowAndLowercaseMethod(t *testing.T) {
	for _, ra := range []string{"3600", "9223372037"} {
		t.Run("fail_fast_"+ra, func(t *testing.T) {
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.Header().Set("Retry-After", ra)
				w.WriteHeader(http.StatusTooManyRequests)
				_, _ = w.Write([]byte(`{"errorCode":4290000,"errorMessage":"Rate limit"}`))
			}))
			t.Cleanup(srv.Close)

			c := NewClient(false, "KID", "ISS", "BID", testPrivateKeyPEM(t),
				WithServiceBaseURL(AppStoreServerClient, srv.URL),
				WithRetry(3, 5*time.Millisecond, 50*time.Millisecond))

			err := c.Request(RequestParams{
				Service: AppStoreServerClient,
				Method:  "GET",
				Path:    "/inApps/v1/transactions/tx1",
			})
			var apiErr *ServerAPIError
			if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusTooManyRequests {
				t.Fatalf("expected 429 *ServerAPIError, got %v", err)
			}
			if calls != 1 {
				t.Fatalf("Retry-After=%s must fail fast without retrying, got %d calls", ra, calls)
			}
		})
	}

	// Lowercase "get" with Retry-After: 0 must retry and succeed.
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)

	c := NewClient(false, "KID", "ISS", "BID", testPrivateKeyPEM(t),
		WithServiceBaseURL(AppStoreServerClient, srv.URL),
		WithRetry(2, 5*time.Millisecond, 50*time.Millisecond))
	if err := c.Request(RequestParams{Service: AppStoreServerClient, Method: "get", Path: "/ok"}); err != nil {
		t.Fatalf("lowercase get retry failed: %v", err)
	}
	if calls != 2 {
		t.Fatalf("calls = %d, want 2", calls)
	}

	// Nil receiver and empty method guards.
	var nilClient *Client
	if err := nilClient.Request(RequestParams{Method: "GET", Path: "/x"}); err == nil {
		t.Error("expected error on nil *Client receiver")
	}
	if err := c.Request(RequestParams{Service: AppStoreServerClient, Method: "   ", Path: "/x"}); err == nil {
		t.Error("expected error on empty HTTP method")
	}
}

func TestClient_TransientTransportRetryIdempotentOnly(t *testing.T) {
	// 1. Idempotent GET must retry a transient TCP connection drop and succeed.
	var getAttempts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if getAttempts.Add(1) == 1 {
			hj, ok := w.(http.Hijacker)
			if !ok {
				t.Error("ResponseWriter does not support Hijacker")
				return
			}
			conn, _, err := hj.Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			_ = conn.Close()
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)

	// Passing waitTime=0, maxWaitTime=20ms also exercises the RetryWaitTime <= RetryMaxWaitTime clamp.
	c := NewClient(false, "KID", "ISS", "BID", testPrivateKeyPEM(t),
		WithServiceBaseURL(AppStoreServerClient, srv.URL),
		WithRetry(2, 0, 20*time.Millisecond))

	start := time.Now()
	if err := c.Request(RequestParams{Service: AppStoreServerClient, Method: "GET", Path: "/ok"}); err != nil {
		t.Fatalf("expected GET transient connection drop to retry and succeed, got %v", err)
	}
	if got := getAttempts.Load(); got != 2 {
		t.Fatalf("getAttempts = %d, want 2", got)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("WithRetry maxWaitTime clamp ignored (slept %v)", elapsed)
	}

	// 2. Non-idempotent POST must NOT retry on a dropped connection.
	var postAttempts atomic.Int32
	postSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		postAttempts.Add(1)
		hj := w.(http.Hijacker)
		conn, _, _ := hj.Hijack()
		_ = conn.Close()
	}))
	t.Cleanup(postSrv.Close)

	cPost := NewClient(false, "KID", "ISS", "BID", testPrivateKeyPEM(t),
		WithServiceBaseURL(AppStoreServerClient, postSrv.URL),
		WithRetry(3, 5*time.Millisecond, 20*time.Millisecond))
	if err := cPost.Request(RequestParams{Service: AppStoreServerClient, Method: "POST", Path: "/mutate"}); err == nil {
		t.Fatal("expected POST connection drop to return error")
	}
	if got := postAttempts.Load(); got != 1 {
		t.Fatalf("non-idempotent POST must not retry transport errors: attempts=%d, want 1", got)
	}

	// 3. Local JWT signing errors (invalid private key) must fail fast without retrying.
	var badHits atomic.Int32
	badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		badHits.Add(1)
	}))
	t.Cleanup(badSrv.Close)
	cBadKey := NewClient(false, "KID", "ISS", "BID", "not-a-valid-key",
		WithServiceBaseURL(AppStoreServerClient, badSrv.URL),
		WithRetry(3, 5*time.Millisecond, 20*time.Millisecond))
	if err := cBadKey.Request(RequestParams{Service: AppStoreServerClient, Method: "GET", Path: "/x"}); err == nil {
		t.Fatal("expected error for invalid private key")
	}
	if got := badHits.Load(); got != 0 {
		t.Fatalf("server should not be contacted on auth failure, got %d hits", got)
	}
}

func TestClient_MidChainHTTPSDowngradeAndDotSegmentPathParams(t *testing.T) {
	// 1. Mid-chain http -> https -> http downgrade must be blocked and never retried.
	var finalPlainHit atomic.Bool
	finalPlain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		finalPlainHit.Store(true)
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(finalPlain.Close)

	midTLS := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, finalPlain.URL+"/leak", http.StatusFound)
	}))
	t.Cleanup(midTLS.Close)

	var entryHops atomic.Int32
	entryPlain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		entryHops.Add(1)
		http.Redirect(w, r, midTLS.URL+"/secure", http.StatusFound)
	}))
	t.Cleanup(entryPlain.Close)

	c := NewClient(false, "KID", "ISS", "BID", testPrivateKeyPEM(t),
		WithServiceBaseURL(AppStoreServerClient, entryPlain.URL),
		WithRetry(2, 5*time.Millisecond, 20*time.Millisecond))
	c.clients[AppStoreServerClient].SetTransport(midTLS.Client().Transport)

	if err := c.Request(RequestParams{Service: AppStoreServerClient, Method: "GET", Path: "/start"}); err == nil {
		t.Fatal("expected mid-chain HTTPS -> HTTP redirect downgrade to fail")
	}
	if finalPlainHit.Load() {
		t.Fatal("downgraded final HTTP server must not be contacted")
	}
	if got := entryHops.Load(); got != 1 {
		t.Fatalf("blocked redirect must not be retried: entryHops=%d, want 1", got)
	}

	// 2. Standalone "." / ".." / "%2e%2e" path params must be rejected locally.
	for _, bad := range []string{".", "..", "%2e", "%2E%2E"} {
		err := c.Request(RequestParams{
			Service:    AppStoreServerClient,
			Method:     "GET",
			Path:       "/inApps/v1/transactions/{transactionId}",
			PathParams: map[string]string{"transactionId": bad},
		})
		if err == nil {
			t.Errorf("expected dot-segment path param %q to be rejected", bad)
		}
	}
	if err := c.Request(RequestParams{
		Service: AppStoreServerClient,
		Method:  "GET",
		Path:    "/inApps/v1/transactions/{transactionId}",
	}, WithPathParam("transactionId", "..")); err == nil {
		t.Error("expected WithPathParam(\"..\") to be rejected")
	}
	if err := c.Request(RequestParams{
		Service: AppStoreServerClient,
		Method:  "GET",
		Path:    "/inApps/v1/transactions/{transactionId}",
	}, func(req *resty.Request) {
		req.SetRawPathParam("transactionId", "a/b")
	}); err == nil {
		t.Error("expected RawPathParam containing slash to be rejected")
	}
}

func TestClient_RejectsCrossOriginRequestPathAndHonorsASCTimeouts(t *testing.T) {
	var evilHit atomic.Bool
	evilSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		evilHit.Store(true)
	}))
	t.Cleanup(evilSrv.Close)

	goodSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(goodSrv.Close)

	c := NewClient(false, "KID", "ISS", "BID", testPrivateKeyPEM(t),
		WithServiceBaseURL(AppStoreServerClient, goodSrv.URL))

	for _, badPath := range []string{
		evilSrv.URL + "/steal",
		"//evil.example/steal",
		"/inApps/v1/../admin",
		"/inApps/v1/transactions/1#frag",
	} {
		if err := c.Request(RequestParams{Service: AppStoreServerClient, Method: "GET", Path: badPath}); err == nil {
			t.Errorf("expected bad request Path %q to be rejected", badPath)
		}
	}
	if evilHit.Load() {
		t.Fatal("cross-origin Path must never be contacted with Apple JWT")
	}

	// Same-origin absolute URL matching Service baseURL is allowed.
	if err := c.Request(RequestParams{Service: AppStoreServerClient, Method: "GET", Path: goodSrv.URL + "/inApps/v1/ok"}); err != nil {
		t.Fatalf("same-origin absolute Path should succeed: %v", err)
	}

	// WithTimeout(0) disables fixed client-wide timeout on AppStoreConnect too.
	cZeroTimeout := NewClient(false, "KID", "ISS", "BID", testPrivateKeyPEM(t), WithTimeout(0))
	if cZeroTimeout.config.Timeout != 0 || !cZeroTimeout.hasCustomTimeout {
		t.Fatalf("expected WithTimeout(0) to preserve 0 custom timeout, got %v", cZeroTimeout.config.Timeout)
	}
	_ = cZeroTimeout.AppStoreConnect()

	// Nil *ServerAPIError.Error() must not panic.
	var nilErr *ServerAPIError
	if nilErr.Error() != "<nil>" {
		t.Errorf("nil ServerAPIError.Error() = %q", nilErr.Error())
	}
}

func TestClient_Pass3EdgeCases(t *testing.T) {
	// 1. 200 OK with Content-Type: text/html must error when Result != nil instead
	//    of leaving Result silently zero-valued; 200 OK with text/plain + valid JSON
	//    must still unmarshal into Result.
	type payload struct {
		Status int `json:"status"`
	}
	contentSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/html":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`<html><body>Captive Portal</body></html>`))
		case "/plain-json":
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"status":1}`))
		case "/plain-garbage":
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`not-json`))
		}
	}))
	t.Cleanup(contentSrv.Close)

	cContent := NewClient(false, "KID", "ISS", "BID", testPrivateKeyPEM(t),
		WithServiceBaseURL(AppStoreServerClient, contentSrv.URL),
		nil) // nil ClientOption must be ignored safely
	var out payload
	if err := cContent.Request(RequestParams{Service: AppStoreServerClient, Method: "GET", Path: "/html", Result: &out}); err == nil {
		t.Fatal("expected 200 text/html response to fail when Result != nil")
	}
	if err := cContent.Request(RequestParams{Service: AppStoreServerClient, Method: "GET", Path: "/plain-garbage", Result: &out}); err == nil {
		t.Fatal("expected 200 text/plain invalid JSON response to fail when Result != nil")
	}
	if err := cContent.Request(RequestParams{Service: AppStoreServerClient, Method: "GET", Path: "/plain-json", Result: &out}); err != nil {
		t.Fatalf("expected 200 text/plain valid JSON to decode, got %v", err)
	}
	if out.Status != 1 {
		t.Fatalf("decoded out.Status = %d, want 1", out.Status)
	}

	// 2. Default client (RetryWaitTime=3s) receiving 429 + Retry-After: 0 under a
	//    1.5s context timeout must retry immediately instead of clamping sleep to 3s.
	var raCalls atomic.Int32
	raSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if raCalls.Add(1) == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":2}`))
	}))
	t.Cleanup(raSrv.Close)

	cDefaultRetry := NewClient(false, "KID", "ISS", "BID", testPrivateKeyPEM(t),
		WithServiceBaseURL(AppStoreServerClient, raSrv.URL))
	ctxShort, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	start := time.Now()
	var raOut payload
	if err := cDefaultRetry.Request(RequestParams{
		Service: AppStoreServerClient,
		Ctx:     ctxShort,
		Method:  "GET",
		Path:    "/fast-retry",
		Result:  &raOut,
	}); err != nil {
		t.Fatalf("Retry-After: 0 failed under 1.5s deadline: %v", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Errorf("Retry-After: 0 slept %v (clamped to default waitTime?)", elapsed)
	}
	if raCalls.Load() != 2 || raOut.Status != 2 {
		t.Fatalf("raCalls=%d status=%d, want 2 / 2", raCalls.Load(), raOut.Status)
	}

	// 3. Retried PUT with an io.Reader Body must replay the full payload on Attempt 2.
	var putBodies []string
	putSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		putBodies = append(putBodies, string(b))
		if len(putBodies) == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(putSrv.Close)

	cPut := NewClient(false, "KID", "ISS", "BID", testPrivateKeyPEM(t),
		WithServiceBaseURL(AppStoreServerClient, putSrv.URL),
		WithRetry(2, 5*time.Millisecond, 50*time.Millisecond))
	if err := cPut.Request(RequestParams{
		Service: AppStoreServerClient,
		Method:  "PUT",
		Path:    "/inApps/v1/transactions/consumption/tx-1",
		Headers: map[string]string{"Content-Type": "application/json"},
		Body:    strings.NewReader(`{"customerTenure":1}`),
	}); err != nil {
		t.Fatalf("retried PUT with io.Reader body failed: %v", err)
	}
	if len(putBodies) != 2 || putBodies[0] != `{"customerTenure":1}` || putBodies[1] != `{"customerTenure":1}` {
		t.Fatalf("retried PUT bodies = %q, want both attempts to carry full JSON payload", putBodies)
	}

	// 4. Typed-nil Body/Result pointers, [4]byte query parameter arrays, and
	//    RawPathParams containing '?' or '#' must not panic or inject query/fragments.
	var gotArrayParam string
	var loggedDiag string
	miscSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotArrayParam = r.URL.Query().Get("tag")
		if r.URL.Path == "/err" {
			w.Header().Set("Set-Cookie", "apple_session=super-secret-cookie")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"errorMessage":"bad"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(miscSrv.Close)

	cMisc := NewClient(false, "KID", "ISS", "BID", testPrivateKeyPEM(t),
		WithServiceBaseURL(AppStoreServerClient, miscSrv.URL),
		WithErrorLogger(func(msg string) { loggedDiag = msg }))

	var typedNilBody *payload
	var typedNilResult *payload
	if err := cMisc.Request(RequestParams{
		Service:     AppStoreServerClient,
		Method:      "POST",
		Path:        "/typed-nil",
		Body:        typedNilBody,
		Result:      typedNilResult,
		QueryParams: map[string]any{"tag": [4]byte{'A', 'B', 'C', 'D'}},
	}); err != nil {
		t.Fatalf("typed-nil Body/Result + [4]byte QueryParams failed: %v", err)
	}
	if gotArrayParam != "ABCD" {
		t.Errorf("gotArrayParam = %q, want ABCD", gotArrayParam)
	}

	for _, badRaw := range []string{"id?admin=1", "id#frag", `id\sub`, "id%5csub"} {
		err := cMisc.Request(RequestParams{
			Service: AppStoreServerClient,
			Method:  "GET",
			Path:    "/items/{id}",
		}, func(req *resty.Request) {
			req.SetRawPathParam("id", badRaw)
		})
		if err == nil {
			t.Errorf("expected RawPathParam %q to be rejected", badRaw)
		}
	}

	// 5. Response Set-Cookie and non-canonical lowercase header keys must be redacted.
	_ = cMisc.Request(RequestParams{Service: AppStoreServerClient, Method: "GET", Path: "/err"})
	if strings.Contains(loggedDiag, "super-secret-cookie") {
		t.Fatalf("Set-Cookie leaked into diagnostic error log: %s", loggedDiag)
	}
	lowerAuthKey := strings.ToLower("Authorization")
	nonCanonical := http.Header{lowerAuthKey: []string{"Bearer raw-lower-secret"}}
	redacted := redactSensitiveHeaders(nonCanonical)
	if strings.Contains(strings.Join(redacted[lowerAuthKey], ","), "raw-lower-secret") {
		t.Fatalf("lowercase non-canonical authorization key leaked: %v", redacted)
	}
	if formatDiagnosticError(nil) != "" {
		t.Error("formatDiagnosticError(nil) should return empty string")
	}
}
