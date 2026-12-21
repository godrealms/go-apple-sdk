package AppStoreConnect

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultBaseURL is the production host for the App Store Connect API.
	// Sandbox shares the same host; there is no separate sandbox endpoint.
	DefaultBaseURL = "https://api.appstoreconnect.apple.com"

	defaultMaxJSONResponseBytes   int64         = 64 << 20  // 64 MiB cap for JSON:API responses
	defaultMaxReportResponseBytes int64         = 512 << 20 // 512 MiB cap for decompressed TSV reports
	defaultMaxRetryWait           time.Duration = 60 * time.Second
)

// Config configures a [Service].
type Config struct {
	// BaseURL defaults to [DefaultBaseURL] when empty.
	BaseURL string
	// Authorizer signs outgoing requests. Required.
	Authorizer Authorizer
	// HTTPClient is used for transport. Defaults to a [http.Client]
	// with a 30 second timeout when nil.
	HTTPClient *http.Client
	// UserAgent, when non-empty, is set as the User-Agent request header.
	UserAgent string
	// Logger, when non-nil, receives a structured record for each
	// completed HTTP round trip. Leaving it nil silences the SDK.
	// See [Logger] for the field semantics.
	Logger Logger
	// MaxResponseBytes caps the maximum number of bytes read from a single
	// response body (and decompressed report payload) to guard against
	// unbounded memory growth. Defaults to 64 MiB for JSON and 512 MiB for
	// reports when <= 0.
	MaxResponseBytes int64
	// MaxRetries specifies how many times idempotent requests (GET, HEAD, PUT,
	// DELETE) should be retried on HTTP 429 Too Many Requests or 502/503/504
	// responses, honoring the Retry-After header with exponential backoff and
	// jitter. Defaults to 0 (no automatic retries).
	MaxRetries int
	// RetryBaseDelay sets the initial backoff delay before jitter when
	// MaxRetries > 0 and no Retry-After header is present. Defaults to 500ms.
	RetryBaseDelay time.Duration
	// MaxRetryWait caps how long a single automatic retry may sleep. When a
	// server sends a Retry-After value larger than MaxRetryWait (or past the
	// request context's deadline), the SDK fails fast and returns the *APIError
	// immediately instead of stalling the caller. Defaults to 60s when <= 0.
	MaxRetryWait time.Duration
}

// Logger is the minimal structured-logging hook exposed by the SDK.
// It is intentionally small so callers can adapt any logging library
// (slog, zap, logrus, stdlib log) without taking a hard dependency on
// this package.
//
// Implementations should be safe for concurrent use — the SDK may
// call Log from multiple goroutines when callers share a single
// [Service] across requests.
type Logger interface {
	// Log is invoked once per HTTP round trip, after the response is
	// read (or after a transport error). It receives a snapshot of
	// the request/response metadata plus the wall-clock duration. The
	// SDK never passes request or response bodies to the logger — if
	// deeper instrumentation is needed, wrap the [http.Client] in
	// [Config.HTTPClient] with a custom transport instead.
	Log(record LogRecord)
}

// LogRecord describes a single HTTP round trip. Zero-valued fields
// indicate "not available" — e.g. StatusCode is 0 when the transport
// layer failed before receiving a response.
type LogRecord struct {
	// Method is the HTTP verb (GET, POST, etc.).
	Method string
	// URL is the full request URL including any resolved query.
	// When the SDK fails to build the URL (e.g. malformed path passed
	// to a paginator), this field falls back to the raw input path so
	// operators still see *something* actionable in their logs.
	URL string
	// StatusCode is the HTTP status Apple returned. 0 on transport
	// failure.
	StatusCode int
	// Duration measures the wall-clock time spent on the round trip,
	// including body read.
	Duration time.Duration
	// Err is non-nil when the request failed — either a transport
	// error or a non-2xx status parsed into an [APIError].
	Err error
}

// LoggerFunc is an adapter that lets a plain function satisfy
// [Logger]. Useful for one-off wiring without defining a type.
//
//	svc := AppStoreConnect.New(AppStoreConnect.Config{
//	    Authorizer: auth,
//	    Logger: AppStoreConnect.LoggerFunc(func(r AppStoreConnect.LogRecord) {
//	        slog.Info("appstoreconnect",
//	            "method", r.Method, "url", r.URL,
//	            "status", r.StatusCode, "dur", r.Duration, "err", r.Err)
//	    }),
//	})
type LoggerFunc func(LogRecord)

// Log implements [Logger].
func (f LoggerFunc) Log(r LogRecord) { f(r) }

// Service is the entry point into App Store Connect API endpoints.
// Create one with [New], or obtain one from the root SDK client via
// Client.AppStoreConnect().
//
// Service is safe for concurrent use by multiple goroutines.
type Service struct {
	baseURL          string
	httpClient       *http.Client
	authorizer       Authorizer
	userAgent        string
	logger           Logger
	maxResponseBytes int64
	maxRetries       int
	retryBaseDelay   time.Duration
	maxRetryWait     time.Duration

	apps            *AppsService
	reports         *ReportsService
	customerReviews *CustomerReviewsService

	builds                *BuildsService
	betaGroups            *BetaGroupsService
	betaTesterInvitations *BetaTesterInvitationsService
	bundleIDs             *BundleIDsService
	certificates          *CertificatesService
	profiles              *ProfilesService
	users                 *UsersService
	userInvitations       *UserInvitationsService

	appStoreVersions             *AppStoreVersionsService
	appStoreVersionSubmissions   *AppStoreVersionSubmissionsService
	reviewSubmissions            *ReviewSubmissionsService
	appStoreVersionLocalizations *AppStoreVersionLocalizationsService
	appScreenshotSets            *AppScreenshotSetsService
	appScreenshots               *AppScreenshotsService
	inAppPurchases               *InAppPurchasesService
	subscriptionGroups           *SubscriptionGroupsService

	generatedServices
}

// NewSafeHTTPClient constructs an *http.Client with the given timeout and a
// redirect policy that refuses HTTPS-to-HTTP scheme downgrades across all hops
// and strips credential headers across any host or scheme boundary. Passing
// timeout == 0 disables the client-wide hard timeout so per-request context
// deadlines govern long uploads or streaming downloads; negative values
// default to 30 seconds.
func NewSafeHTTPClient(timeout time.Duration) *http.Client {
	if timeout < 0 {
		timeout = 30 * time.Second
	}
	return &http.Client{
		Timeout: timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return &ClientError{Message: "stopped after 10 redirects"}
			}
			origin := via[0].URL
			prev := via[len(via)-1].URL
			if (strings.EqualFold(origin.Scheme, "https") || strings.EqualFold(prev.Scheme, "https")) &&
				!strings.EqualFold(req.URL.Scheme, "https") {
				return &ClientError{Message: "refusing HTTPS to HTTP redirect downgrade"}
			}
			if !strings.EqualFold(req.URL.Host, origin.Host) || !strings.EqualFold(req.URL.Scheme, origin.Scheme) ||
				!strings.EqualFold(req.URL.Host, prev.Host) || !strings.EqualFold(req.URL.Scheme, prev.Scheme) {
				req.Header.Del("Authorization")
				req.Header.Del("Cookie")
				req.Header.Del("Proxy-Authorization")
			}
			return nil
		},
	}
}

// New constructs a [Service] with the given configuration.
// Authorizer must be non-nil.
func New(cfg Config) *Service {
	if cfg.Authorizer == nil {
		panic("AppStoreConnect.New: Authorizer is required")
	}
	baseURL := cfg.BaseURL
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = NewSafeHTTPClient(30 * time.Second)
	}
	retryDelay := cfg.RetryBaseDelay
	if retryDelay <= 0 {
		retryDelay = 500 * time.Millisecond
	}
	maxWait := cfg.MaxRetryWait
	if maxWait <= 0 {
		maxWait = defaultMaxRetryWait
	}
	s := &Service{
		baseURL:          strings.TrimRight(baseURL, "/"),
		httpClient:       httpClient,
		authorizer:       cfg.Authorizer,
		userAgent:        cfg.UserAgent,
		logger:           cfg.Logger,
		maxResponseBytes: cfg.MaxResponseBytes,
		maxRetries:       cfg.MaxRetries,
		retryBaseDelay:   retryDelay,
		maxRetryWait:     maxWait,
	}
	s.apps = &AppsService{svc: s}
	s.reports = &ReportsService{svc: s}
	s.customerReviews = &CustomerReviewsService{svc: s}
	s.builds = &BuildsService{svc: s}
	s.betaGroups = &BetaGroupsService{svc: s}
	s.betaTesterInvitations = &BetaTesterInvitationsService{svc: s}
	s.bundleIDs = &BundleIDsService{svc: s}
	s.certificates = &CertificatesService{svc: s}
	s.profiles = &ProfilesService{svc: s}
	s.users = &UsersService{svc: s}
	s.userInvitations = &UserInvitationsService{svc: s}
	s.appStoreVersions = &AppStoreVersionsService{svc: s}
	s.appStoreVersionSubmissions = &AppStoreVersionSubmissionsService{svc: s}
	s.reviewSubmissions = &ReviewSubmissionsService{svc: s}
	s.appStoreVersionLocalizations = &AppStoreVersionLocalizationsService{svc: s}
	s.appScreenshotSets = &AppScreenshotSetsService{svc: s}
	s.appScreenshots = &AppScreenshotsService{svc: s}
	s.inAppPurchases = &InAppPurchasesService{svc: s}
	s.subscriptionGroups = &SubscriptionGroupsService{svc: s}
	s.initGeneratedServices()
	return s
}

// Apps returns the Apps sub-service for managing apps on App Store Connect.
// See https://developer.apple.com/documentation/appstoreconnectapi/apps
func (s *Service) Apps() *AppsService { return s.apps }

// Reports returns the Reports sub-service for downloading sales and
// finance reports.
// See https://developer.apple.com/documentation/appstoreconnectapi/download_sales_and_trends_reports
func (s *Service) Reports() *ReportsService { return s.reports }

// CustomerReviews returns the CustomerReviews sub-service for reading
// customer reviews and posting developer responses.
// See https://developer.apple.com/documentation/appstoreconnectapi/customer_reviews
func (s *Service) CustomerReviews() *CustomerReviewsService { return s.customerReviews }

// Builds returns the Builds sub-service for TestFlight build management.
// See https://developer.apple.com/documentation/appstoreconnectapi/builds
func (s *Service) Builds() *BuildsService { return s.builds }

// BetaGroups returns the BetaGroups sub-service for managing TestFlight
// tester groups.
// See https://developer.apple.com/documentation/appstoreconnectapi/beta_groups
func (s *Service) BetaGroups() *BetaGroupsService { return s.betaGroups }

// BetaTesterInvitations returns the sub-service for sending TestFlight
// invitation emails.
// See https://developer.apple.com/documentation/appstoreconnectapi/beta_tester_invitations
func (s *Service) BetaTesterInvitations() *BetaTesterInvitationsService {
	return s.betaTesterInvitations
}

// BundleIDs returns the Bundle IDs sub-service.
// See https://developer.apple.com/documentation/appstoreconnectapi/bundle_ids
func (s *Service) BundleIDs() *BundleIDsService { return s.bundleIDs }

// Certificates returns the Certificates sub-service.
// See https://developer.apple.com/documentation/appstoreconnectapi/certificates
func (s *Service) Certificates() *CertificatesService { return s.certificates }

// Profiles returns the provisioning Profiles sub-service.
// See https://developer.apple.com/documentation/appstoreconnectapi/profiles
func (s *Service) Profiles() *ProfilesService { return s.profiles }

// Users returns the Users sub-service for managing team members.
// See https://developer.apple.com/documentation/appstoreconnectapi/users
func (s *Service) Users() *UsersService { return s.users }

// UserInvitations returns the UserInvitations sub-service for
// sending team invitations.
// See https://developer.apple.com/documentation/appstoreconnectapi/user_invitations
func (s *Service) UserInvitations() *UserInvitationsService { return s.userInvitations }

// AppStoreVersions returns the sub-service for App Store release
// catalog entries (one per shipping version of an app).
// See https://developer.apple.com/documentation/appstoreconnectapi/app_store_versions
func (s *Service) AppStoreVersions() *AppStoreVersionsService { return s.appStoreVersions }

// AppStoreVersionSubmissions returns the legacy sub-service for submitting
// App Store versions for review.
//
// Deprecated: Apple removed POST /v1/appStoreVersionSubmissions in App Store
// Connect API v4.3. Use [Service.ReviewSubmissions] instead.
func (s *Service) AppStoreVersionSubmissions() *AppStoreVersionSubmissionsService {
	return s.appStoreVersionSubmissions
}

// ReviewSubmissions returns the sub-service for managing modern App Store
// review submissions (/v1/reviewSubmissions and /v1/reviewSubmissionItems).
// See https://developer.apple.com/documentation/appstoreconnectapi/review_submissions
func (s *Service) ReviewSubmissions() *ReviewSubmissionsService {
	return s.reviewSubmissions
}

// AppStoreVersionLocalizations returns the sub-service for managing
// per-locale App Store metadata (description, keywords, what's new,
// marketing/support URLs, promotional text).
// See https://developer.apple.com/documentation/appstoreconnectapi/app_store_version_localizations
func (s *Service) AppStoreVersionLocalizations() *AppStoreVersionLocalizationsService {
	return s.appStoreVersionLocalizations
}

// AppScreenshotSets returns the sub-service for screenshot set
// containers (one per screenshotDisplayType per localization).
// See https://developer.apple.com/documentation/appstoreconnectapi/app_screenshot_sets
func (s *Service) AppScreenshotSets() *AppScreenshotSetsService { return s.appScreenshotSets }

// AppScreenshots returns the sub-service for uploading individual
// screenshots. Use [AppScreenshotsService.Upload] for the full
// reserve → PUT → commit flow from an in-memory buffer.
// See https://developer.apple.com/documentation/appstoreconnectapi/app_screenshots
func (s *Service) AppScreenshots() *AppScreenshotsService { return s.appScreenshots }

// InAppPurchases returns the sub-service for non-subscription in-app
// purchases (/v1/apps/{id}/inAppPurchasesV2 and /v2/inAppPurchases).
// See https://developer.apple.com/documentation/appstoreconnectapi/in-app_purchases_v2
func (s *Service) InAppPurchases() *InAppPurchasesService { return s.inAppPurchases }

// SubscriptionGroups returns the sub-service for auto-renewable
// subscription group management.
// See https://developer.apple.com/documentation/appstoreconnectapi/subscription_groups
func (s *Service) SubscriptionGroups() *SubscriptionGroupsService { return s.subscriptionGroups }

// BaseURL returns the service's base URL (without trailing slash).
func (s *Service) BaseURL() string { return s.baseURL }

// logRequest emits a [LogRecord] describing a completed round trip.
// It is a no-op when no [Logger] is configured so the hot path costs
// one nil check per request. The parameter is named reqURL rather
// than url to avoid shadowing the imported net/url package.
func (s *Service) logRequest(method, reqURL string, statusCode int, start time.Time, err error) {
	if s.logger == nil {
		return
	}
	s.logger.Log(LogRecord{
		Method:     method,
		URL:        reqURL,
		StatusCode: statusCode,
		Duration:   time.Since(start),
		Err:        err,
	})
}

// do performs an HTTP request and decodes a JSON response into out.
// If the server returns a non-2xx status, do returns an [*APIError] parsed
// from the response body.
//
// path may be either a path relative to the base URL (e.g. "/v1/apps")
// or an absolute URL (e.g. an Apple pagination "next" link); both are
// supported so paginators can follow cursor links verbatim.
func (s *Service) do(ctx context.Context, method, path string, query *Query, body any, out any) error {
	if ctx == nil {
		ctx = context.Background()
	}
	start := time.Now()
	reqURL, err := s.resolveURL(path, query)
	if err != nil {
		wrapped := &ClientError{Message: "invalid request URL", Cause: err}
		s.logRequest(method, path, 0, start, wrapped)
		return wrapped
	}

	var bodyBytes []byte
	if body != nil {
		buf, err := json.Marshal(body)
		if err != nil {
			wrapped := &ClientError{Message: "marshal request body", Cause: err}
			s.logRequest(method, reqURL, 0, start, wrapped)
			return wrapped
		}
		bodyBytes = buf
	}

	resp, err := s.sendWithRetry(ctx, method, reqURL, "application/json", bodyBytes, start)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	jsonLimit := s.maxResponseBytes
	if jsonLimit <= 0 {
		jsonLimit = defaultMaxJSONResponseBytes
	}
	respBody, err := readBounded(resp.Body, jsonLimit)
	if err != nil {
		wrapped := &ClientError{Message: "read response body", Cause: err}
		s.logRequest(method, reqURL, resp.StatusCode, start, wrapped)
		return wrapped
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		apiErr := parseErrorBody(resp.StatusCode, respBody)
		s.logRequest(method, reqURL, resp.StatusCode, start, apiErr)
		return apiErr
	}

	if out != nil && len(respBody) > 0 {
		if err := json.Unmarshal(respBody, out); err != nil {
			wrapped := &ClientError{Message: "decode response body", Cause: err}
			s.logRequest(method, reqURL, resp.StatusCode, start, wrapped)
			return wrapped
		}
	}
	s.logRequest(method, reqURL, resp.StatusCode, start, nil)
	return nil
}

// doRaw performs an HTTP request and returns the raw (optionally
// gunzipped) response body. It is used by endpoints that return binary
// or non-JSON payloads — notably the sales and finance report
// endpoints, which serve gzipped TSV under Content-Type
// "application/a-gzip".
//
// If the server responds with Content-Encoding: gzip, Go's http package
// already transparently decodes the stream. If the response is instead
// a gzip *payload* (Apple's reports) — identified by Content-Type —
// doRaw gunzips it before returning. Callers can therefore treat the
// returned bytes as plain TSV.
//
// Non-2xx responses are parsed via [parseErrorBody] into an [APIError].
// Report endpoints serve JSON error bodies on failure, not gzipped
// ones, so this treatment is correct.
func (s *Service) doRaw(ctx context.Context, method, path string, query *Query) ([]byte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	start := time.Now()
	reqURL, err := s.resolveURL(path, query)
	if err != nil {
		wrapped := &ClientError{Message: "invalid request URL", Cause: err}
		s.logRequest(method, path, 0, start, wrapped)
		return nil, wrapped
	}

	// Apple's report endpoints require this Accept header to serve
	// the gzipped TSV payload.
	resp, err := s.sendWithRetry(ctx, method, reqURL, "application/a-gzip, application/json", nil, start)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	rawLimit := s.maxResponseBytes
	if rawLimit <= 0 {
		rawLimit = defaultMaxReportResponseBytes
	}
	const gzipFramingSlack int64 = 64 << 10
	wireLimit := rawLimit
	if wireLimit <= math.MaxInt64-gzipFramingSlack {
		wireLimit += gzipFramingSlack
	}
	respBody, err := readBounded(resp.Body, wireLimit)
	if err != nil {
		wrapped := &ClientError{Message: "read response body", Cause: err}
		s.logRequest(method, reqURL, resp.StatusCode, start, wrapped)
		return nil, wrapped
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		apiErr := parseErrorBody(resp.StatusCode, respBody)
		s.logRequest(method, reqURL, resp.StatusCode, start, apiErr)
		return nil, apiErr
	}

	// Apple reports ship the gzip as the payload itself — not as
	// transport encoding — so http.Client will not decode it. Detect
	// via magic-number sniff or Content-Type (application/a-gzip), while
	// skipping redundant decompression if http.Transport already gunzipped
	// a Content-Encoding: gzip response (resp.Uncompressed == true).
	if shouldGunzipReport(resp, respBody) {
		zr, err := gzip.NewReader(bytes.NewReader(respBody))
		if err != nil {
			wrapped := &ClientError{Message: "open gzip stream", Cause: err}
			s.logRequest(method, reqURL, resp.StatusCode, start, wrapped)
			return nil, wrapped
		}
		defer zr.Close()
		decoded, err := readBounded(zr, rawLimit)
		if err != nil {
			wrapped := &ClientError{Message: "decompress gzip stream", Cause: err}
			s.logRequest(method, reqURL, resp.StatusCode, start, wrapped)
			return nil, wrapped
		}
		respBody = decoded
	} else if int64(len(respBody)) > rawLimit {
		wrapped := &ClientError{
			Message: "read response body",
			Cause:   fmt.Errorf("payload exceeds maximum size of %d bytes", rawLimit),
		}
		s.logRequest(method, reqURL, resp.StatusCode, start, wrapped)
		return nil, wrapped
	}
	s.logRequest(method, reqURL, resp.StatusCode, start, nil)
	return respBody, nil
}

type boundedStreamReader struct {
	r     io.Reader
	limit int64
	read  int64
}

func (b *boundedStreamReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	rem := b.limit - b.read
	if rem <= 0 {
		const maxEmptyProbes = 100
		var probe [1]byte
		for range maxEmptyProbes {
			n, err := b.r.Read(probe[:])
			if n > 0 {
				return 0, &ClientError{Message: fmt.Sprintf("stream exceeds maximum size of %d bytes", b.limit)}
			}
			if err != nil {
				return 0, err
			}
		}
		return 0, io.ErrNoProgress
	}
	if int64(len(p)) > rem {
		p = p[:rem]
	}
	n, err := b.r.Read(p)
	b.read += int64(n)
	return n, err
}

type compositeReadCloser struct {
	io.Reader
	closers []io.Closer
}

func (c *compositeReadCloser) Close() error {
	var firstErr error
	for _, cl := range c.closers {
		if err := cl.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// doStream performs an HTTP request and returns a streaming io.ReadCloser
// yielding the (transparently gunzipped) response payload without buffering
// the entire report in memory. Callers MUST close the returned ReadCloser.
func (s *Service) doStream(ctx context.Context, method, path string, query *Query) (io.ReadCloser, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	start := time.Now()
	reqURL, err := s.resolveURL(path, query)
	if err != nil {
		wrapped := &ClientError{Message: "invalid request URL", Cause: err}
		s.logRequest(method, path, 0, start, wrapped)
		return nil, wrapped
	}

	resp, err := s.sendWithRetry(ctx, method, reqURL, "application/a-gzip, application/json", nil, start)
	if err != nil {
		return nil, err
	}

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close()
		errLimit := s.maxResponseBytes
		if errLimit <= 0 {
			errLimit = defaultMaxJSONResponseBytes
		}
		errBody, readErr := readBounded(resp.Body, errLimit)
		if readErr != nil {
			wrapped := &ClientError{Message: "read response body", Cause: readErr}
			s.logRequest(method, reqURL, resp.StatusCode, start, wrapped)
			return nil, wrapped
		}
		apiErr := parseErrorBody(resp.StatusCode, errBody)
		s.logRequest(method, reqURL, resp.StatusCode, start, apiErr)
		return nil, apiErr
	}

	rawLimit := s.maxResponseBytes
	if rawLimit <= 0 {
		rawLimit = defaultMaxReportResponseBytes
	}
	const gzipFramingSlack int64 = 64 << 10 // 64 KiB allowance for GZIP header/CRC framing on tiny limits
	wireLimit := rawLimit
	if wireLimit <= (1<<63-1)-gzipFramingSlack {
		wireLimit += gzipFramingSlack
	}

	boundedWire := &boundedStreamReader{r: resp.Body, limit: wireLimit}
	br := bufio.NewReader(boundedWire)
	magic, _ := br.Peek(2)
	if shouldGunzipReport(resp, magic) {
		zr, err := gzip.NewReader(br)
		if err != nil {
			resp.Body.Close()
			wrapped := &ClientError{Message: "open gzip stream", Cause: err}
			s.logRequest(method, reqURL, resp.StatusCode, start, wrapped)
			return nil, wrapped
		}
		s.logRequest(method, reqURL, resp.StatusCode, start, nil)
		return &compositeReadCloser{
			Reader:  &boundedStreamReader{r: zr, limit: rawLimit},
			closers: []io.Closer{zr, resp.Body},
		}, nil
	}

	s.logRequest(method, reqURL, resp.StatusCode, start, nil)
	return &compositeReadCloser{
		Reader:  &boundedStreamReader{r: br, limit: rawLimit},
		closers: []io.Closer{resp.Body},
	}, nil
}

// sendWithRetry builds, signs, and dispatches an HTTP request, automatically
// retrying idempotent requests on 429 / 502 / 503 / 504 up to s.maxRetries
// times with Retry-After + exponential backoff + jitter.
func (s *Service) sendWithRetry(ctx context.Context, method, reqURL, accept string, bodyBytes []byte, start time.Time) (*http.Response, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	canRetry := s.maxRetries > 0 && isIdempotentMethod(method)
	maxAttempts := 1
	if canRetry {
		maxAttempts += s.maxRetries
	}

	for attempt := 0; attempt < maxAttempts; attempt++ {
		var bodyReader io.Reader
		if bodyBytes != nil {
			bodyReader = bytes.NewReader(bodyBytes)
		}
		req, err := http.NewRequestWithContext(ctx, method, reqURL, bodyReader)
		if err != nil {
			wrapped := &ClientError{Message: "build request", Cause: err}
			s.logRequest(method, reqURL, 0, start, wrapped)
			return nil, wrapped
		}
		req.Header.Set("Accept", accept)
		if bodyBytes != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if s.userAgent != "" {
			req.Header.Set("User-Agent", s.userAgent)
		}
		if err := s.authorizer.Authorize(req); err != nil {
			wrapped := &ClientError{Message: "authorize request", Cause: err}
			s.logRequest(method, reqURL, 0, start, wrapped)
			return nil, wrapped
		}

		resp, err := s.httpClient.Do(req)
		if err != nil {
			wrapped := &ClientError{Message: "execute request", Cause: err}
			s.logRequest(method, reqURL, 0, start, wrapped)
			return nil, wrapped
		}

		if attempt+1 < maxAttempts && isRetryableStatus(resp.StatusCode) {
			wait, shouldRetry := s.backoffDuration(ctx, attempt, resp.Header.Get("Retry-After"))
			if !shouldRetry {
				return resp, nil
			}
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
			resp.Body.Close()

			if err := ctx.Err(); err != nil {
				wrapped := &ClientError{Message: "execute request", Cause: err}
				s.logRequest(method, reqURL, 0, start, wrapped)
				return nil, wrapped
			}

			timer := time.NewTimer(wait)
			select {
			case <-ctx.Done():
				timer.Stop()
				wrapped := &ClientError{Message: "execute request", Cause: ctx.Err()}
				s.logRequest(method, reqURL, 0, start, wrapped)
				return nil, wrapped
			case <-timer.C:
				continue
			}
		}
		return resp, nil
	}
	return nil, &ClientError{Message: "exhausted request attempts"}
}

func isIdempotentMethod(method string) bool {
	switch strings.ToUpper(strings.TrimSpace(method)) {
	case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodPut, http.MethodDelete:
		return true
	default:
		return false
	}
}

func isRetryableStatus(code int) bool {
	switch code {
	case http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	default:
		return false
	}
}

func parseRetryAfterDuration(retryAfter string, maxWait time.Duration) (time.Duration, bool, bool) {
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

func (s *Service) backoffDuration(ctx context.Context, attempt int, retryAfter string) (time.Duration, bool) {
	maxWait := s.maxRetryWait
	if maxWait <= 0 {
		maxWait = defaultMaxRetryWait
	}
	checkAllowed := func(d time.Duration) (time.Duration, bool) {
		if d < 0 || d > maxWait {
			return 0, false
		}
		if deadline, ok := ctx.Deadline(); ok && time.Now().Add(d).After(deadline) {
			return 0, false
		}
		return d, true
	}

	if wait, hasRA, withinCap := parseRetryAfterDuration(retryAfter, maxWait); hasRA {
		if !withinCap {
			return 0, false
		}
		return checkAllowed(wait)
	}
	shift := min(attempt, 6)
	base := maxWait
	if s.retryBaseDelay <= 0 {
		base = 0
	} else if s.retryBaseDelay <= maxWait>>shift {
		base = s.retryBaseDelay << shift
	}
	// Full jitter between 50% and 100% of base delay.
	half := int64(base / 2)
	var wait time.Duration
	if half <= 0 {
		wait = base
	} else {
		wait = time.Duration(half + rand.Int64N(half))
	}
	return checkAllowed(wait)
}

// readBounded reads up to limit bytes from r. If r contains more than limit
// bytes, it returns an error so callers fail fast instead of exhausting memory.
func readBounded(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("payload exceeds maximum size of %d bytes", limit)
	}
	return data, nil
}

// isGzipped returns true if the given buffer begins with the gzip magic
// number (0x1f 0x8b). Used as a fallback when Content-Type is missing
// or lies about the payload format.
func isGzipped(b []byte) bool {
	return len(b) >= 2 && b[0] == 0x1f && b[1] == 0x8b
}

// shouldGunzipReport decides whether a report response stream/buffer needs
// application-level gzip decompression. When Go's net/http Transport already
// decompressed a Content-Encoding: gzip stream (resp.Uncompressed == true),
// Content-Type may still say "application/a-gzip" even though the bytes are now
// plain TSV; we avoid double-gunzipping unless the inner bytes still begin with
// gzip magic.
func shouldGunzipReport(resp *http.Response, sample []byte) bool {
	if isGzipped(sample) {
		return true
	}
	if resp == nil || resp.Uncompressed || len(sample) == 0 {
		return false
	}
	return strings.Contains(strings.ToLower(resp.Header.Get("Content-Type")), "gzip")
}

// hasDotSegment reports whether escapedPath contains any standalone "." or ".."
// path segment (raw or percent-encoded) that HTTP servers or proxies collapse.
func hasDotSegment(escapedPath string) bool {
	for _, seg := range strings.Split(escapedPath, "/") {
		if seg == "." || seg == ".." {
			return true
		}
		if unescaped, err := url.PathUnescape(seg); err == nil {
			if unescaped == "." || unescaped == ".." {
				return true
			}
		}
	}
	return false
}

// isBlank reports whether s is empty or contains only ASCII/Unicode whitespace.
func isBlank(s string) bool {
	return strings.TrimSpace(s) == ""
}

// buildPath joins a static base path prefix (such as "/v1/apps") with one or
// more single-segment path components, percent-encoding each component via
// url.PathEscape so caller-supplied IDs containing "/", "..", "?", or "#"
// cannot traverse paths or inject query parameters.
func buildPath(basePrefix string, segments ...string) string {
	var b strings.Builder
	b.WriteString(strings.TrimRight(basePrefix, "/"))
	for _, seg := range segments {
		b.WriteByte('/')
		b.WriteString(url.PathEscape(seg))
	}
	return b.String()
}

// hasURIScheme reports whether s starts with an RFC 3986 URI scheme ("scheme:").
func hasURIScheme(s string) bool {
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

// resolveURL converts a path plus optional query into an absolute URL.
// Accepts absolute URLs (for pagination link-following) only when their
// scheme, host, and base path prefix match s.baseURL, preventing Bearer token
// leakage, protocol-relative host confusion ("//evil.com"), dot-segment path
// traversal, or plaintext HTTP downgrade.
func (s *Service) resolveURL(path string, query *Query) (string, error) {
	base, err := url.Parse(s.baseURL)
	if err != nil {
		return "", err
	}
	basePrefix := strings.TrimRight(base.Path, "/")

	var u *url.URL
	if strings.HasPrefix(path, "//") || hasURIScheme(path) {
		u, err = url.Parse(path)
		if err != nil {
			return "", err
		}
		if u.Scheme == "" || u.Host == "" || u.User != nil || u.Fragment != "" ||
			!strings.EqualFold(u.Scheme, base.Scheme) || !strings.EqualFold(u.Host, base.Host) {
			return "", &ClientError{
				Message: "cross-origin or downgraded URL rejected: " + path,
			}
		}
		if hasDotSegment(u.EscapedPath()) {
			return "", &ClientError{
				Message: "dot-segment path traversal rejected: " + path,
			}
		}
		if basePrefix != "" && u.Path != basePrefix && !strings.HasPrefix(u.Path, basePrefix+"/") {
			return "", &ClientError{
				Message: "cross-origin or downgraded URL rejected: " + path,
			}
		}
	} else {
		if strings.Contains(path, "#") {
			return "", &ClientError{
				Message: "invalid URL fragment in path: " + path,
			}
		}
		u = base
		if !strings.HasPrefix(path, "/") {
			path = "/" + path
		}
		rel, relErr := url.Parse(path)
		if relErr != nil {
			return "", relErr
		}
		if rel.Scheme != "" || rel.Host != "" || rel.User != nil {
			return "", &ClientError{
				Message: "cross-origin or downgraded URL rejected: " + path,
			}
		}
		if hasDotSegment(rel.EscapedPath()) {
			return "", &ClientError{
				Message: "dot-segment path traversal rejected: " + path,
			}
		}
		baseEscaped := strings.TrimRight(u.EscapedPath(), "/")
		if basePrefix != "" && (rel.Path == basePrefix || strings.HasPrefix(rel.Path, basePrefix+"/")) {
			u.Path = rel.Path
			u.RawPath = rel.EscapedPath()
		} else {
			u.Path = basePrefix + rel.Path
			u.RawPath = baseEscaped + rel.EscapedPath()
		}
		if rel.RawQuery != "" {
			if u.RawQuery == "" {
				u.RawQuery = rel.RawQuery
			} else {
				u.RawQuery = u.RawQuery + "&" + rel.RawQuery
			}
		}
	}

	encoded := query.Encode()
	if encoded != "" {
		// Merge with any query already present on an absolute URL.
		if u.RawQuery == "" {
			u.RawQuery = encoded
		} else {
			u.RawQuery = u.RawQuery + "&" + encoded
		}
	}
	return u.String(), nil
}
