package Apple

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"math/rand/v2"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-resty/resty/v2"
	AppStoreConnect "github.com/godrealms/go-apple-sdk/v2/app-store-connect"
	"github.com/godrealms/go-apple-sdk/v2/types"
	"github.com/golang-jwt/jwt/v5"
)

// AppleClient defines the type of Apple service client
type AppleClient string

const (
	AppStoreConnectClient             AppleClient = "AppStoreConnectAPI"
	AppStoreServerClient              AppleClient = "AppStoreServerAPI"
	AppStoreServerNotificationsClient AppleClient = "AppStoreServerNotifications"

	defaultRestyMaxResponseBytes = 64 << 20 // 64 MiB response body cap
)

// ClientOption defines function type for client configuration
type ClientOption func(*Client)

// Middleware defines function type for request middleware
type Middleware func(*resty.Request) error

// RequestOption defines function type for request configuration
type RequestOption func(*resty.Request)

// Client represents the main client structure for Apple services.
//
// A Client holds one pre-built, immutable resty client per Apple service
// (App Store Connect / Server / Server Notifications), each with its own base
// URL and JWT auth middleware. SetService only records which service the
// legacy Request path should target; it never rebuilds transports, so the
// connection pools are never thrown away.
//
// The per-service clients are safe for concurrent use. SetService and Request
// synchronize access to the current-service selector, so calling them from
// multiple goroutines will not corrupt state. Note, however, that SetService
// mutates a single shared selector: if one goroutine needs service A while
// another needs service B, give each goroutine its own Client (or use the
// stateless AppStoreConnect service via [Client.AppStoreConnect]).
type Client struct {
	sandbox          bool
	config           *Config
	mu               sync.RWMutex
	service          AppleClient
	clients          map[AppleClient]*resty.Client // built once in NewClient; read-only thereafter
	baseURLOverrides map[AppleClient]string        // optional per-service base URL overrides
	middlewares      []Middleware
	hasCustomTimeout bool
	debugLogging     bool
	errorLogger      func(string)
	ascLogger        AppStoreConnect.Logger
	ascMaxRetries    int
	ascRetryDelay    time.Duration

	ascOnce    sync.Once
	ascService *AppStoreConnect.Service

	authMu           sync.Mutex
	cachedKeyRaw     string
	cachedKey        *ecdsa.PrivateKey
	serverToken      string
	serverTokenKeyID string
	serverTokenExp   time.Time
	ascToken         string
	ascTokenKeyID    string
	ascTokenExp      time.Time
}

// WithServiceBaseURL overrides the base URL used for a specific service. This
// is useful for pointing the client at a mock/proxy server or a non-default
// Apple host in tests. Apply it via [NewClient].
func WithServiceBaseURL(service AppleClient, baseURL string) ClientOption {
	return func(c *Client) {
		if c.baseURLOverrides == nil {
			c.baseURLOverrides = make(map[AppleClient]string)
		}
		c.baseURLOverrides[service] = baseURL
	}
}

// WithTimeout configures the HTTP request timeout on the client's underlying
// transports (both App Store Server and App Store Connect). Passing 0 disables
// the client-wide hard timeout so per-request context deadlines govern long
// uploads or streaming downloads.
func WithTimeout(timeout time.Duration) ClientOption {
	return func(c *Client) {
		if timeout < 0 {
			timeout = 0
		}
		c.config.Timeout = timeout
		c.hasCustomTimeout = true
	}
}

// WithRetry configures retry count and wait durations for transient transport
// and rate-limit retries on the resty-backed services.
func WithRetry(count int, waitTime, maxWaitTime time.Duration) ClientOption {
	return func(c *Client) {
		if count < 0 {
			count = 0
		}
		c.config.RetryCount = count
		if waitTime > 0 {
			c.config.RetryWaitTime = waitTime
			if maxWaitTime <= 0 && c.config.RetryMaxWaitTime > 0 && c.config.RetryMaxWaitTime < waitTime {
				c.config.RetryMaxWaitTime = waitTime
			}
		}
		if maxWaitTime > 0 {
			c.config.RetryMaxWaitTime = maxWaitTime
			if waitTime <= 0 && c.config.RetryWaitTime > maxWaitTime {
				c.config.RetryWaitTime = maxWaitTime
			}
		}
	}
}

// WithDebugLogging enables or disables diagnostic error dumps via the standard
// log package when non-2xx HTTP responses are received. Disabled by default so
// library calls do not pollute structured production logs.
func WithDebugLogging(enabled bool) ClientOption {
	return func(c *Client) {
		c.debugLogging = enabled
	}
}

// WithErrorLogger installs a custom callback that receives redacted diagnostic
// HTTP error summaries on non-2xx responses from [Client.Request].
func WithErrorLogger(fn func(string)) ClientOption {
	return func(c *Client) {
		c.errorLogger = fn
	}
}

// WithASCLogger attaches a structured [AppStoreConnect.Logger] hook to the
// [AppStoreConnect.Service] returned by [Client.AppStoreConnect].
func WithASCLogger(logger AppStoreConnect.Logger) ClientOption {
	return func(c *Client) {
		c.ascLogger = logger
	}
}

// WithASCRetry configures automatic 429/5xx retries with Retry-After and
// exponential backoff + jitter on the [AppStoreConnect.Service] returned by
// [Client.AppStoreConnect].
func WithASCRetry(maxRetries int, baseDelay time.Duration) ClientOption {
	return func(c *Client) {
		c.ascMaxRetries = maxRetries
		c.ascRetryDelay = baseDelay
	}
}

// WithMiddleware registers one or more request middlewares executed in order
// before every outgoing [Client.Request] call.
func WithMiddleware(middlewares ...Middleware) ClientOption {
	return func(c *Client) {
		for _, mw := range middlewares {
			if mw != nil {
				c.middlewares = append(c.middlewares, mw)
			}
		}
	}
}

// RequestParams contains all possible parameters for making a request
type RequestParams struct {
	Service     AppleClient       // Target Apple service (stateless). Falls back to SetService selector when empty.
	Ctx         context.Context   // Optional request context (timeout / cancellation). nil → context.Background.
	Method      string            // HTTP method (GET, POST, etc.)
	Path        string            // Request path
	Body        any               // Request body
	Result      any               // Response result
	QueryParams map[string]any    // URL query parameters
	Headers     map[string]string // HTTP headers
	PathParams  map[string]string // URL path parameters
	FormData    map[string]string // Form data
	Files       map[string]string // Files to upload (key: field name, value: file path)
}

// NewClient creates a new instance of the Apple service client.
//
// The returned client is fully initialized: it has a working
// resty.Client with sane defaults (timeout, retries from
// [Config]) and any caller-supplied [ClientOption]s applied.
// Service-specific configuration (base URL, JWT middleware) is
// installed on demand via [Client.SetService].
func NewClient(sandbox bool, kid, iss, bid, privateKey string, opts ...ClientOption) *Client {
	client := &Client{
		sandbox:     sandbox,
		config:      NewConfig(kid, iss, bid, privateKey),
		middlewares: make([]Middleware, 0),
	}
	// Apply caller options first (they may adjust config), then build the
	// per-service resty clients from the final config exactly once.
	for _, opt := range opts {
		if opt != nil {
			opt(client)
		}
	}
	client.clients = client.buildClients()
	return client
}

// baseURLFor returns the correct base URL for the given service, honoring the
// client's sandbox flag for the storekit-hosted services.
func (client *Client) baseURLFor(service AppleClient) string {
	if u, ok := client.baseURLOverrides[service]; ok && u != "" {
		return u
	}
	switch service {
	case AppStoreConnectClient:
		// App Store Connect API shares a single host for production and sandbox.
		// See https://developer.apple.com/documentation/appstoreconnectapi
		return "https://api.appstoreconnect.apple.com"
	case AppStoreServerClient, AppStoreServerNotificationsClient:
		// App Store Server API and Server Notifications V2 use the same host
		// family (storekit.itunes.apple.com / storekit-sandbox).
		if client.sandbox {
			return "https://api.storekit-sandbox.itunes.apple.com"
		}
		return "https://api.storekit.itunes.apple.com"
	default:
		return ""
	}
}

// buildClients constructs one resty client per service, each pinned to its
// own base URL and JWT auth middleware. Called once from NewClient; the
// returned map is treated as read-only afterwards so it needs no locking.
func (client *Client) buildClients() map[AppleClient]*resty.Client {
	newServiceClient := func(service AppleClient, handler func(*resty.Request) error) *resty.Client {
		retryCount := client.config.RetryCount
		if retryCount < 0 {
			retryCount = 0
		}
		waitTime := client.config.RetryWaitTime
		if waitTime <= 0 {
			waitTime = 100 * time.Millisecond
		}
		maxWaitTime := client.config.RetryMaxWaitTime
		maxWait := maxWaitTime
		if maxWait <= 0 {
			maxWait = 60 * time.Second
		}
		if waitTime > maxWait {
			waitTime = maxWait
		}
		// Set Resty's internal min wait floor to 1ns and compute default jittered
		// backoff in SetRetryAfter so explicit short Retry-After headers (e.g. 0 or
		// 1s) are never clamped up to waitTime (3s default).
		rc := resty.New().
			SetBaseURL(client.baseURLFor(service)).
			SetTimeout(client.config.Timeout).
			SetRetryCount(retryCount).
			SetRetryWaitTime(time.Nanosecond).
			SetRetryMaxWaitTime(maxWait).
			SetRetryResetReaders(true).
			SetResponseBodyLimit(defaultRestyMaxResponseBytes).
			SetDisableWarn(true).
			SetLogger(noopRestyLogger{}).
			SetRedirectPolicy(safeRestyRedirectPolicy())
		rc.SetRetryAfter(func(_ *resty.Client, r *resty.Response) (time.Duration, error) {
			attempt := 0
			if r != nil && r.Request != nil && r.Request.Attempt > 1 {
				attempt = r.Request.Attempt - 1
			}
			if r != nil {
				if wait, hasRA, withinCap := parseRestyRetryAfter(r.Header().Get("Retry-After"), maxWait); hasRA && withinCap {
					if wait <= 0 {
						return time.Nanosecond, nil
					}
					return wait, nil
				}
			}
			return restyJitterBackoff(waitTime, maxWait, attempt), nil
		})
		rc.AddRetryCondition(func(r *resty.Response, err error) bool {
			if r == nil || r.Request == nil {
				return false
			}
			if !isIdempotentHTTPMethod(r.Request.Method) {
				return false
			}
			if err != nil {
				if !isRetryableTransportError(err) {
					return false
				}
				if ctx := r.Request.Context(); ctx != nil {
					if deadline, ok := ctx.Deadline(); ok && time.Now().Add(waitTime).After(deadline) {
						return false
					}
				}
				return true
			}
			switch r.StatusCode() {
			case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
				if wait, hasRA, withinCap := parseRestyRetryAfter(r.Header().Get("Retry-After"), maxWait); hasRA {
					if !withinCap {
						return false
					}
					if ctx := r.Request.Context(); ctx != nil {
						if deadline, ok := ctx.Deadline(); ok && time.Now().Add(wait).After(deadline) {
							return false
						}
					}
					return true
				}
				if ctx := r.Request.Context(); ctx != nil {
					if deadline, ok := ctx.Deadline(); ok && time.Now().Add(waitTime).After(deadline) {
						return false
					}
				}
				return true
			}
			return false
		})
		rc.OnBeforeRequest(func(_ *resty.Client, req *resty.Request) error {
			return handler(req)
		})
		return rc
	}
	return map[AppleClient]*resty.Client{
		AppStoreConnectClient:             newServiceClient(AppStoreConnectClient, client.handleAppStoreConnect),
		AppStoreServerClient:              newServiceClient(AppStoreServerClient, client.handleAppStoreServer),
		AppStoreServerNotificationsClient: newServiceClient(AppStoreServerNotificationsClient, client.handleAppStoreNotifications),
	}
}

// SetService records which service the legacy [Client.Request] path targets.
// It no longer rebuilds transports (the per-service clients are pre-built in
// NewClient); it only updates a mutex-guarded selector, so it is safe to call
// concurrently. See the [Client] doc comment for the cross-service caveat.
func (client *Client) SetService(service AppleClient) *Client {
	client.mu.Lock()
	client.service = service
	client.mu.Unlock()
	return client
}

func isIdempotentHTTPMethod(method string) bool {
	switch strings.ToUpper(strings.TrimSpace(method)) {
	case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodPut, http.MethodDelete:
		return true
	default:
		return false
	}
}

func parseRestyRetryAfter(retryAfter string, maxWait time.Duration) (time.Duration, bool, bool) {
	ra := strings.TrimSpace(retryAfter)
	if ra == "" {
		return 0, false, false
	}
	const maxDurationSeconds = math.MaxInt64 / int64(time.Second)
	secs, err := strconv.ParseInt(ra, 10, 64)
	if err == nil {
		if secs < 0 {
			return 0, false, false
		}
		if secs > maxDurationSeconds {
			return 0, true, false
		}
		d := time.Duration(secs) * time.Second
		if d > maxWait {
			return 0, true, false
		}
		return d, true, true
	}
	if errors.Is(err, strconv.ErrRange) && !strings.HasPrefix(ra, "-") {
		return 0, true, false
	}
	if t, err := http.ParseTime(ra); err == nil {
		d := time.Until(t)
		if d <= 0 {
			return 0, true, true
		}
		if d > maxWait {
			return 0, true, false
		}
		return d, true, true
	}
	return 0, false, false
}

func restyJitterBackoff(minWait, maxWait time.Duration, attempt int) time.Duration {
	if minWait <= 0 {
		return time.Nanosecond
	}
	if maxWait < minWait {
		maxWait = minWait
	}
	if attempt < 0 {
		attempt = 0
	}
	if attempt > 30 {
		attempt = 30
	}
	temp := math.Min(float64(maxWait), float64(minWait)*math.Exp2(float64(attempt)))
	half := int64(time.Duration(temp / 2))
	if half <= 0 {
		return minWait
	}
	result := time.Duration(half + rand.Int64N(half))
	if result < minWait {
		return minWait
	}
	if result > maxWait {
		return maxWait
	}
	return result
}

func isTypedNil(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	for rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return true
		}
		rv = rv.Elem()
	}
	return false
}

type noopRestyLogger struct{}

func (noopRestyLogger) Errorf(string, ...any) {}
func (noopRestyLogger) Warnf(string, ...any)  {}
func (noopRestyLogger) Debugf(string, ...any) {}

var errRedirectBlocked = errors.New("redirect blocked by policy")

func isRetryableTransportError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, errRedirectBlocked) {
		return false
	}
	// Only retry genuine net/http transport errors (*url.Error), never local
	// OnBeforeRequest JWT signing failures.
	var urlErr *url.Error
	if !errors.As(err, &urlErr) {
		return false
	}
	var (
		tlsCertErr  *tls.CertificateVerificationError
		x509InvErr  x509.CertificateInvalidError
		x509AuthErr x509.UnknownAuthorityError
		x509HostErr x509.HostnameError
		x509SysErr  x509.SystemRootsError
	)
	if errors.As(err, &tlsCertErr) ||
		errors.As(err, &x509InvErr) ||
		errors.As(err, &x509AuthErr) ||
		errors.As(err, &x509HostErr) ||
		errors.As(err, &x509SysErr) {
		return false
	}
	return true
}

// isDotPathSegment reports whether seg (raw or percent-encoded) resolves to
// a standalone "." or ".." dot-segment that HTTP servers/proxies normalize as
// directory traversal (url.PathEscape leaves "." unescaped per RFC 3986).
func isDotPathSegment(seg string) bool {
	if seg == "." || seg == ".." {
		return true
	}
	if unescaped, err := url.PathUnescape(seg); err == nil {
		return unescaped == "." || unescaped == ".."
	}
	return false
}

func hasURISchemePrefix(s string) bool {
	colon := strings.IndexByte(s, ':')
	if colon <= 0 {
		return false
	}
	for i := 0; i < colon; i++ {
		c := s[i]
		isAlpha := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		isDigit := c >= '0' && c <= '9'
		if i == 0 && !isAlpha {
			return false
		}
		if !isAlpha && !isDigit && c != '+' && c != '-' && c != '.' {
			return false
		}
	}
	return true
}

func validateRequestPath(baseURL, reqPath string) error {
	if strings.Contains(reqPath, "#") {
		return fmt.Errorf("invalid URL fragment in request path: %q", reqPath)
	}
	if strings.HasPrefix(reqPath, "//") || hasURISchemePrefix(reqPath) {
		base, err := url.Parse(baseURL)
		if err != nil || base.Scheme == "" || base.Host == "" {
			return fmt.Errorf("cross-origin request path rejected: %q", reqPath)
		}
		u, err := url.Parse(reqPath)
		if err != nil || u.Scheme == "" || u.Host == "" || u.User != nil ||
			!strings.EqualFold(u.Scheme, base.Scheme) || !strings.EqualFold(u.Host, base.Host) {
			return fmt.Errorf("cross-origin or downgraded request path rejected: %q", reqPath)
		}
		basePrefix := strings.TrimRight(base.Path, "/")
		if basePrefix != "" && u.Path != basePrefix && !strings.HasPrefix(u.Path, basePrefix+"/") {
			return fmt.Errorf("request path escapes base URL prefix: %q", reqPath)
		}
		for _, seg := range strings.Split(u.EscapedPath(), "/") {
			if isDotPathSegment(seg) {
				return fmt.Errorf("dot-segment traversal in request path rejected: %q", reqPath)
			}
		}
		return nil
	}
	pathOnly := reqPath
	if qIdx := strings.IndexByte(pathOnly, '?'); qIdx >= 0 {
		pathOnly = pathOnly[:qIdx]
	}
	for _, seg := range strings.Split(pathOnly, "/") {
		if isDotPathSegment(seg) {
			return fmt.Errorf("dot-segment traversal in request path rejected: %q", reqPath)
		}
	}
	return nil
}

// safeRestyRedirectPolicy mirrors AppStoreConnect.NewSafeHTTPClient: it blocks
// HTTPS-to-HTTP scheme downgrades across every hop, strips credential headers
// across host or scheme changes, and caps redirect hops at 10.
func safeRestyRedirectPolicy() resty.RedirectPolicy {
	return resty.RedirectPolicyFunc(func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return fmt.Errorf("%w: stopped after 10 redirects", errRedirectBlocked)
		}
		origin := via[0].URL
		prev := via[len(via)-1].URL
		if (strings.EqualFold(origin.Scheme, "https") || strings.EqualFold(prev.Scheme, "https")) &&
			!strings.EqualFold(req.URL.Scheme, "https") {
			return fmt.Errorf("%w: refusing HTTPS to HTTP redirect downgrade", errRedirectBlocked)
		}
		if !strings.EqualFold(req.URL.Host, origin.Host) || !strings.EqualFold(req.URL.Scheme, origin.Scheme) ||
			!strings.EqualFold(req.URL.Host, prev.Host) || !strings.EqualFold(req.URL.Scheme, prev.Scheme) {
			req.Header.Del("Authorization")
			req.Header.Del("Cookie")
			req.Header.Del("Proxy-Authorization")
		}
		return nil
	})
}

// Service-specific handlers
func (client *Client) handleAppStoreConnect(req *resty.Request) error {
	token, err := client.signAppStoreConnectToken()
	if err != nil {
		return fmt.Errorf("appstoreconnect authorization: %w", err)
	}
	req.SetHeader("Authorization", "Bearer "+token)
	return nil
}

func (client *Client) handleAppStoreServer(req *resty.Request) error {
	auth, err := client.GenerateAppStoreServerAuthorizationJWT()
	if err != nil {
		return fmt.Errorf("appstoreserver authorization: %w", err)
	}
	req.SetHeader("Authorization", auth)
	return nil
}

func (client *Client) handleAppStoreNotifications(req *resty.Request) error {
	auth, err := client.GenerateAppStoreServerAuthorizationJWT()
	if err != nil {
		return fmt.Errorf("appstoreservernotifications authorization: %w", err)
	}
	req.SetHeader("Authorization", auth)
	return nil
}

// parsedPrivateKey parses and caches the configured ECDSA private key so
// PEM/PKCS#8 decoding runs once instead of on every outgoing HTTP request.
func (client *Client) parsedPrivateKey() (*ecdsa.PrivateKey, error) {
	raw := client.config.PrivateKey
	if client.cachedKey != nil && client.cachedKeyRaw == raw {
		return client.cachedKey, nil
	}
	pk, err := types.ParsePrivateKey(raw)
	if err != nil {
		return nil, err
	}
	client.cachedKeyRaw = raw
	client.cachedKey = pk
	return pk, nil
}

// GenerateAppStoreServerAuthorizationJWT builds an "Bearer …" JWT
// header value for App Store Server API + Server Notifications
// requests. Valid tokens are cached in memory and refreshed 60 seconds
// before expiry to avoid redundant ECDSA signing on burst traffic.
func (client *Client) GenerateAppStoreServerAuthorizationJWT() (string, error) {
	if client == nil {
		return "", errors.New("apple client is nil")
	}
	client.authMu.Lock()
	defer client.authMu.Unlock()

	now := time.Now()
	cacheKey := client.config.Kid + "|" + client.config.Iss + "|" + client.config.Bid + "|" + client.config.PrivateKey
	if client.serverToken != "" && client.serverTokenKeyID == cacheKey && now.Before(client.serverTokenExp) {
		return client.serverToken, nil
	}

	privateKey, err := client.parsedPrivateKey()
	if err != nil {
		return "", fmt.Errorf("parse private key: %w", err)
	}
	exp := now.Add(5 * time.Minute)
	claims := jwt.MapClaims{
		"iss": client.config.Iss,
		"iat": now.Unix(),
		"exp": exp.Unix(),
		"aud": "appstoreconnect-v1",
		"bid": client.config.Bid,
	}
	token := jwt.NewWithClaims(jwt.SigningMethodES256, claims)
	token.Header["kid"] = client.config.Kid
	signedToken, err := token.SignedString(privateKey)
	if err != nil {
		return "", fmt.Errorf("sign token: %w", err)
	}
	bearer := fmt.Sprintf("Bearer %s", signedToken)
	client.serverToken = bearer
	client.serverTokenKeyID = cacheKey
	client.serverTokenExp = exp.Add(-1 * time.Minute)
	return bearer, nil
}

// GenerateAppStoreConnectAuthorizationJWT builds a "Bearer …" JWT
// header value scoped to a single (method, endpoint) pair. Returns
// a wrapped error rather than an empty string on failure.
//
// Most callers should use [Client.AppStoreConnect] instead, which
// goes through the new App Store Connect [Service] with an
// unscoped JWT — Apple permits 20-minute unscoped tokens, and the
// scoped variant produced here can cause unexpected 401s when
// callers pass the URL with query parameters that Apple's
// authoriser does not normalise the same way the SDK does.
func (client *Client) GenerateAppStoreConnectAuthorizationJWT(method string, endpoint string) (string, error) {
	if client == nil {
		return "", errors.New("apple client is nil")
	}
	client.authMu.Lock()
	privateKey, err := client.parsedPrivateKey()
	client.authMu.Unlock()
	if err != nil {
		return "", fmt.Errorf("parse private key: %w", err)
	}
	normalizedMethod := strings.ToUpper(strings.TrimSpace(method))
	scopeTarget := strings.TrimSpace(endpoint)
	if strings.Contains(scopeTarget, "://") {
		if u, parseErr := url.Parse(scopeTarget); parseErr == nil && u.Host != "" {
			scopeTarget = u.RequestURI()
		}
	} else if scopeTarget != "" && !strings.HasPrefix(scopeTarget, "/") {
		scopeTarget = "/" + scopeTarget
	}
	now := time.Now()
	claims := jwt.MapClaims{
		"iss": client.config.Iss,
		"iat": now.Unix(),
		"exp": now.Add(5 * time.Minute).Unix(),
		"aud": "appstoreconnect-v1",
		"scope": []string{
			fmt.Sprintf("%s %s", normalizedMethod, scopeTarget),
		},
	}
	token := jwt.NewWithClaims(jwt.SigningMethodES256, claims)
	token.Header["kid"] = client.config.Kid
	signedToken, err := token.SignedString(privateKey)
	if err != nil {
		return "", fmt.Errorf("sign token: %w", err)
	}
	return fmt.Sprintf("Bearer %s", signedToken), nil
}

// Request is the main method for making HTTP requests
func (client *Client) Request(params RequestParams, opts ...RequestOption) error {
	if client == nil {
		return errors.New("apple client is nil")
	}
	method := strings.ToUpper(strings.TrimSpace(params.Method))
	if method == "" {
		return errors.New("http method is required")
	}
	targetService := params.Service
	if targetService == "" {
		client.mu.RLock()
		targetService = client.service
		client.mu.RUnlock()
	}
	httpclient := client.clients[targetService]
	if httpclient == nil {
		return fmt.Errorf("no service selected: specify RequestParams.Service or call SetService before Request")
	}
	req := httpclient.R()

	// Attach context for timeout / cancellation propagation.
	// Defaults to context.Background when callers leave Ctx nil.
	if params.Ctx != nil {
		req.SetContext(params.Ctx)
	}

	// Set request body and response result (guarding typed-nil pointers, which
	// otherwise panic inside Resty's reflection helpers).
	if !isTypedNil(params.Body) {
		req.SetBody(params.Body)
	}
	if !isTypedNil(params.Result) {
		req.SetResult(params.Result)
	}

	// Set query parameters (supports primitive types, SDK named types such as
	// types.Sort / types.Revision / types.Timestamp, fmt.Stringer, and slices
	// of any element type without wrapping strings in JSON quotes).
	if len(params.QueryParams) > 0 {
		for k, v := range params.QueryParams {
			addQueryParamValue(req, k, v, false)
		}
	}

	// Set headers
	if len(params.Headers) > 0 {
		req.SetHeaders(params.Headers)
	}

	// Set path parameters (resty v2.17+ escapes each parameter via url.PathEscape;
	// locked down by TestRequest_PathParamEscapingAndStatelessService).
	if len(params.PathParams) > 0 {
		req.SetPathParams(params.PathParams)
	}

	// Set form data
	if len(params.FormData) > 0 {
		req.SetFormData(params.FormData)
	}

	// Set files for upload
	if len(params.Files) > 0 {
		for field, filePath := range params.Files {
			req.SetFile(field, filePath)
		}
	}

	// Apply custom request options
	for _, opt := range opts {
		if opt != nil {
			opt(req)
		}
	}

	// Execute middlewares
	for _, middleware := range client.middlewares {
		if err := middleware(req); err != nil {
			return err
		}
	}

	if err := validateRequestPath(httpclient.BaseURL, params.Path); err != nil {
		return err
	}
	// Reject standalone "." or ".." dot-segments in path parameters (and slashes
	// in unescaped RawPathParams), which HTTP servers/proxies normalize as traversal.
	for k, v := range req.PathParams {
		if isDotPathSegment(v) {
			return fmt.Errorf("invalid path parameter %q: dot-segment %q is not allowed", k, v)
		}
	}
	for k, v := range req.RawPathParams {
		lower := strings.ToLower(v)
		if isDotPathSegment(v) || strings.ContainsAny(v, `/\?#`) ||
			strings.Contains(lower, "%2f") || strings.Contains(lower, "%5c") {
			return fmt.Errorf("invalid raw path parameter %q: %q is not allowed", k, v)
		}
	}

	// Buffer raw io.Reader bodies into []byte so idempotent PUT retries and
	// 307/308 redirects replay the complete payload instead of sending 0 bytes.
	if isTypedNil(req.Body) {
		req.Body = nil
	} else if reader, ok := req.Body.(io.Reader); ok && reader != http.NoBody {
		rawBody, readErr := io.ReadAll(reader)
		if readErr != nil {
			return fmt.Errorf("read request body: %w", readErr)
		}
		req.SetBody(rawBody)
	}
	if isTypedNil(req.Result) {
		req.Result = nil
	}

	// Execute request
	resp, err := req.Execute(method, params.Path)
	if err != nil {
		return err
	}

	if !resp.IsSuccess() {
		return client.handleError(resp)
	}

	// Resty silently skips unmarshaling 2xx responses whose Content-Type is
	// neither JSON nor XML (leaving req.Result zero-valued with nil error).
	if req.Result != nil && resp.StatusCode() != http.StatusNoContent {
		ct := resp.Header().Get("Content-Type")
		if !resty.IsJSONType(ct) && !resty.IsXMLType(ct) {
			if strings.HasPrefix(strings.ToLower(strings.TrimSpace(ct)), "text/html") {
				return fmt.Errorf("unexpected response Content-Type %q for JSON result", ct)
			}
			if body := bytes.TrimSpace(resp.Body()); len(body) > 0 {
				if err := json.Unmarshal(body, req.Result); err != nil {
					return fmt.Errorf("decode response body (Content-Type %q): %w", ct, err)
				}
			}
		}
	}

	return nil
}

func addQueryParamValue(req *resty.Request, key string, val any, appendMode bool) {
	if val == nil {
		return
	}
	setOrAdd := func(s string) {
		if appendMode {
			req.QueryParam.Add(key, s)
		} else {
			req.SetQueryParam(key, s)
		}
	}

	switch v := val.(type) {
	case string:
		setOrAdd(v)
		return
	case bool:
		setOrAdd(strconv.FormatBool(v))
		return
	case []string:
		for _, item := range v {
			req.QueryParam.Add(key, item)
		}
		return
	case fmt.Stringer:
		rv := reflect.ValueOf(val)
		if rv.Kind() == reflect.Pointer && rv.IsNil() {
			return
		}
		setOrAdd(v.String())
		return
	}

	rv := reflect.ValueOf(val)
	for rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return
		}
		rv = rv.Elem()
	}

	switch rv.Kind() {
	case reflect.String:
		setOrAdd(rv.String())
	case reflect.Bool:
		setOrAdd(strconv.FormatBool(rv.Bool()))
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		setOrAdd(strconv.FormatInt(rv.Int(), 10))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr:
		setOrAdd(strconv.FormatUint(rv.Uint(), 10))
	case reflect.Float32:
		setOrAdd(strconv.FormatFloat(rv.Float(), 'f', -1, 32))
	case reflect.Float64:
		setOrAdd(strconv.FormatFloat(rv.Float(), 'f', -1, 64))
	case reflect.Slice:
		if rv.Type().Elem().Kind() == reflect.Uint8 {
			setOrAdd(string(rv.Bytes()))
			return
		}
		for i := 0; i < rv.Len(); i++ {
			addQueryParamValue(req, key, rv.Index(i).Interface(), true)
		}
	case reflect.Array:
		if rv.Type().Elem().Kind() == reflect.Uint8 {
			buf := make([]byte, rv.Len())
			for i := 0; i < rv.Len(); i++ {
				buf[i] = byte(rv.Index(i).Uint())
			}
			setOrAdd(string(buf))
			return
		}
		for i := 0; i < rv.Len(); i++ {
			addQueryParamValue(req, key, rv.Index(i).Interface(), true)
		}
	default:
		if jsonBytes, err := json.Marshal(val); err == nil {
			setOrAdd(string(jsonBytes))
		}
	}
}

// Request option helpers
func WithHeader(key, value string) RequestOption {
	return func(req *resty.Request) {
		req.SetHeader(key, value)
	}
}

func WithQueryParam(key, value string) RequestOption {
	return func(req *resty.Request) {
		req.SetQueryParam(key, value)
	}
}

func WithPathParam(key, value string) RequestOption {
	return func(req *resty.Request) {
		req.SetPathParam(key, value)
	}
}

// Convenience methods for common HTTP operations
func (client *Client) Get(path string, result interface{}, queryParams map[string]any) error {
	return client.Request(RequestParams{
		Method:      "GET",
		Path:        path,
		Result:      result,
		QueryParams: queryParams,
	})
}

func (client *Client) Post(path string, body interface{}, result interface{}) error {
	return client.Request(RequestParams{
		Method: "POST",
		Path:   path,
		Body:   body,
		Result: result,
	})
}

func (client *Client) Put(path string, body interface{}, result interface{}) error {
	return client.Request(RequestParams{
		Method: "PUT",
		Path:   path,
		Body:   body,
		Result: result,
	})
}

func (client *Client) Delete(path string) error {
	return client.Request(RequestParams{
		Method: "DELETE",
		Path:   path,
	})
}

// ServerAPIError represents an HTTP error response returned by Apple's
// App Store Server API (typically {"errorCode": 4040010, "errorMessage": "..."}).
// Use errors.As to inspect StatusCode, ErrorCode, or RawBody.
type ServerAPIError struct {
	StatusCode   int
	ErrorCode    int64
	RawErrorCode string
	ErrorMessage string
	Details      any
	RawBody      []byte
}

// Error implements the error interface.
func (e *ServerAPIError) Error() string {
	if e == nil {
		return "<nil>"
	}
	code := e.RawErrorCode
	if code == "" && e.ErrorCode != 0 {
		code = fmt.Sprintf("%d", e.ErrorCode)
	}
	if code == "" && e.ErrorMessage == "" {
		return fmt.Sprintf("HTTP %d: %s", e.StatusCode, strings.TrimSpace(string(e.RawBody)))
	}
	if e.Details != nil {
		return fmt.Sprintf("API Error (HTTP %d) - Code: %s, Message: %s, Details: %+v",
			e.StatusCode, code, e.ErrorMessage, e.Details)
	}
	return fmt.Sprintf("API Error (HTTP %d) - Code: %s, Message: %s",
		e.StatusCode, code, e.ErrorMessage)
}

func parseFlexibleErrorCode(raw json.RawMessage) (int64, string) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return 0, ""
	}
	var n int64
	if err := json.Unmarshal(raw, &n); err == nil {
		return n, fmt.Sprintf("%d", n)
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		if parsed, parseErr := strconv.ParseInt(strings.TrimSpace(s), 10, 64); parseErr == nil {
			return parsed, s
		}
		return 0, s
	}
	return 0, trimmed
}

// handleError processes request errors
func (client *Client) handleError(resp *resty.Response) error {
	if client.debugLogging || client.errorLogger != nil {
		formatted := formatDiagnosticError(resp)
		if client.errorLogger != nil {
			client.errorLogger(formatted)
		}
		if client.debugLogging {
			log.Println(formatted)
		}
	}

	// 如果响应包含错误信息，尝试解析并返回结构化错误
	if resp.IsError() {
		var wireErr struct {
			ErrorCode       json.RawMessage `json:"errorCode"`
			LegacyErrorCode json.RawMessage `json:"ErrorCode"`
			ErrorMessage    string          `json:"errorMessage"`
			Details         any             `json:"details,omitempty"`
		}

		if err := json.Unmarshal(resp.Body(), &wireErr); err == nil {
			codeNum, codeStr := parseFlexibleErrorCode(wireErr.ErrorCode)
			if codeStr == "" {
				codeNum, codeStr = parseFlexibleErrorCode(wireErr.LegacyErrorCode)
			}
			if codeStr != "" || wireErr.ErrorMessage != "" {
				return &ServerAPIError{
					StatusCode:   resp.StatusCode(),
					ErrorCode:    codeNum,
					RawErrorCode: codeStr,
					ErrorMessage: wireErr.ErrorMessage,
					Details:      wireErr.Details,
					RawBody:      append([]byte(nil), resp.Body()...),
				}
			}
		}

		// 如果无法解析为标准错误格式，返回结构化 ServerAPIError 保留状态码和原始响应
		return &ServerAPIError{
			StatusCode: resp.StatusCode(),
			RawBody:    append([]byte(nil), resp.Body()...),
		}
	}

	// Any non-2xx status that is not a >=400 error (e.g. an unexpected 3xx
	// from a proxy or misconfigured redirect) still reached here because
	// Request only calls handleError when IsSuccess() is false. Return a
	// structured *ServerAPIError so callers using errors.As always inspect
	// StatusCode and RawBody consistently.
	return &ServerAPIError{
		StatusCode: resp.StatusCode(),
		RawBody:    append([]byte(nil), resp.Body()...),
	}
}

func formatDiagnosticError(resp *resty.Response) string {
	if resp == nil {
		return ""
	}
	var (
		reqURL     string
		reqMethod  string
		reqHeaders http.Header
	)
	if resp.Request != nil {
		if raw := resp.Request.RawRequest; raw != nil {
			if raw.URL != nil {
				reqURL = raw.URL.String()
			}
			reqMethod = raw.Method
			reqHeaders = redactSensitiveHeaders(raw.Header)
		} else {
			reqURL = resp.Request.URL
			reqMethod = resp.Request.Method
			reqHeaders = redactSensitiveHeaders(resp.Request.Header)
		}
	}
	logInfo := []struct {
		Key   string
		Value any
	}{
		{"Status Code", resp.StatusCode()},
		{"Request URL", reqURL},
		{"Request Method", reqMethod},
		{"Request Headers", reqHeaders},
		{"Response Time", resp.Time()},
		{"Response Headers", redactSensitiveHeaders(resp.Header())},
		{"Response Size", len(resp.Body())},
	}

	var logMsg strings.Builder
	logMsg.WriteString("\n=== Error Response Details ===\n")
	for _, info := range logInfo {
		fmt.Fprintf(&logMsg, "%-20s: %v\n", info.Key, info.Value)
	}

	var prettyJSON bytes.Buffer
	if json.Valid(resp.Body()) {
		if err := json.Indent(&prettyJSON, resp.Body(), "", "  "); err == nil {
			logMsg.WriteString("\nResponse Body (JSON):\n")
			logMsg.Write(prettyJSON.Bytes())
		} else {
			logMsg.WriteString("\nResponse Body (Raw):\n")
			logMsg.Write(resp.Body())
		}
	} else {
		logMsg.WriteString("\nResponse Body (Raw):\n")
		logMsg.WriteString(string(resp.Body()))
	}
	logMsg.WriteString("\n=== End Error Response ===\n")
	return logMsg.String()
}

// redactSensitiveHeaders returns a copy of h with credential-bearing headers
// masked, so diagnostic logging never writes bearer tokens or cookies to the
// process log.
func redactSensitiveHeaders(h http.Header) http.Header {
	clone := h.Clone()
	if clone == nil {
		return h
	}
	for k := range clone {
		switch strings.ToLower(k) {
		case "authorization", "cookie", "proxy-authorization", "set-cookie":
			clone[k] = []string{"[REDACTED]"}
		}
	}
	return clone
}

// AppStoreConnect returns a shared service for calling the App Store Connect API.
// It honors [WithServiceBaseURL], [Config.Timeout], and [WithASCLogger], and
// reuses the underlying HTTP connection pool across calls. Safe for concurrent use.
//
// Example:
//
//	svc := client.AppStoreConnect()
//	apps, err := svc.Apps().List(ctx, AppStoreConnect.NewQuery().Limit(200))
//
// See https://developer.apple.com/documentation/appstoreconnectapi for
// a full catalog of available endpoints.
func (client *Client) AppStoreConnect() *AppStoreConnect.Service {
	client.ascOnce.Do(func() {
		timeout := 30 * time.Second
		if client.hasCustomTimeout {
			timeout = client.config.Timeout
		}
		client.ascService = AppStoreConnect.New(AppStoreConnect.Config{
			BaseURL:        client.baseURLFor(AppStoreConnectClient),
			HTTPClient:     AppStoreConnect.NewSafeHTTPClient(timeout),
			UserAgent:      "go-apple-sdk",
			Logger:         client.ascLogger,
			MaxRetries:     client.ascMaxRetries,
			RetryBaseDelay: client.ascRetryDelay,
			Authorizer: AppStoreConnect.AuthorizerFunc(func(req *http.Request) error {
				token, err := client.signAppStoreConnectToken()
				if err != nil {
					return err
				}
				req.Header.Set("Authorization", "Bearer "+token)
				return nil
			}),
		})
	})
	return client.ascService
}

// signAppStoreConnectToken builds an unscoped App Store Connect JWT that
// is valid for any endpoint. Apple permits tokens up to 20 minutes old;
// we cache the signed token in memory for 18 minutes and refresh before
// expiry so concurrent callers avoid redundant ECDSA signing work.
func (client *Client) signAppStoreConnectToken() (string, error) {
	client.authMu.Lock()
	defer client.authMu.Unlock()

	now := time.Now()
	cacheKey := client.config.Kid + "|" + client.config.Iss + "|" + client.config.PrivateKey
	if client.ascToken != "" && client.ascTokenKeyID == cacheKey && now.Before(client.ascTokenExp) {
		return client.ascToken, nil
	}

	privateKey, err := client.parsedPrivateKey()
	if err != nil {
		return "", fmt.Errorf("parse private key: %w", err)
	}
	exp := now.Add(20 * time.Minute)
	claims := jwt.MapClaims{
		"iss": client.config.Iss,
		"iat": now.Unix(),
		"exp": exp.Unix(),
		"aud": "appstoreconnect-v1",
	}
	token := jwt.NewWithClaims(jwt.SigningMethodES256, claims)
	token.Header["kid"] = client.config.Kid
	signed, err := token.SignedString(privateKey)
	if err != nil {
		return "", fmt.Errorf("sign token: %w", err)
	}
	client.ascToken = signed
	client.ascTokenKeyID = cacheKey
	client.ascTokenExp = exp.Add(-2 * time.Minute)
	return signed, nil
}
