package AppStoreConnect

import (
	"bytes"
	"context"
	"crypto/md5"
	"encoding/hex"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// AppScreenshotsService manages /v1/appScreenshots — Apple's per-image
// resources under an [AppScreenshotSet]. Uploading an image is a
// three-step flow:
//
//  1. Reserve: POST /v1/appScreenshots with the intended filename +
//     byte length. Apple responds with one or more "uploadOperations"
//     telling the client exactly which URL to PUT to, at what offset,
//     with which headers.
//  2. Execute: iterate every upload operation and PUT the relevant
//     byte slice of the source file. Apple streams to Amazon S3, so
//     these requests do NOT carry App Store Connect auth.
//  3. Commit: PATCH /v1/appScreenshots/{id} with uploaded=true and
//     an MD5 checksum of the full source file.
//
// Most callers want [AppScreenshotsService.Upload], which performs
// all three steps inline from an in-memory byte slice. The finer-grained
// [Reserve], [ExecuteUploadOperations], and [Commit] entry points are
// exported for callers that stream from disk or retry individual steps.
//
// See https://developer.apple.com/documentation/appstoreconnectapi/uploading_assets_to_app_store_connect
type AppScreenshotsService struct {
	svc *Service
}

// AppScreenshot is a typed alias for a JSON:API appScreenshots resource.
type AppScreenshot = Resource[AppScreenshotAttributes]

// AppScreenshotAttributes models an appScreenshots resource. The
// UploadOperations array is only populated on the reservation response.
type AppScreenshotAttributes struct {
	FileSize           int64       `json:"fileSize,omitempty"`
	FileName           string      `json:"fileName,omitempty"`
	SourceFileChecksum string      `json:"sourceFileChecksum,omitempty"`
	ImageAsset         *ImageAsset `json:"imageAsset,omitempty"`
	AssetToken         string      `json:"assetToken,omitempty"`
	AssetDeliveryState *struct {
		State    string `json:"state,omitempty"`
		Warnings []struct {
			Code        string `json:"code,omitempty"`
			Description string `json:"description,omitempty"`
		} `json:"warnings,omitempty"`
		Errors []struct {
			Code        string `json:"code,omitempty"`
			Description string `json:"description,omitempty"`
		} `json:"errors,omitempty"`
	} `json:"assetDeliveryState,omitempty"`
	Uploaded         *bool             `json:"uploaded,omitempty"`
	UploadOperations []UploadOperation `json:"uploadOperations,omitempty"`
}

// ImageAsset is the delivered asset reference that Apple returns after
// processing completes.
type ImageAsset struct {
	TemplateURL string `json:"templateUrl,omitempty"`
	Width       int    `json:"width,omitempty"`
	Height      int    `json:"height,omitempty"`
}

// UploadOperation describes one byte range to PUT to Apple's upload
// endpoint. Apple may split a single screenshot across several
// operations; each request must include every header in Headers.
type UploadOperation struct {
	Method  string                  `json:"method,omitempty"`
	URL     string                  `json:"url,omitempty"`
	Length  int64                   `json:"length,omitempty"`
	Offset  int64                   `json:"offset,omitempty"`
	Headers []UploadOperationHeader `json:"requestHeaders,omitempty"`
}

// UploadOperationHeader is one name/value pair Apple wants on the PUT.
type UploadOperationHeader struct {
	Name  string `json:"name,omitempty"`
	Value string `json:"value,omitempty"`
}

// ReserveAppScreenshotRequest describes the reservation metadata. All
// three fields are required.
type ReserveAppScreenshotRequest struct {
	ScreenshotSetID string // required — parent appScreenshotSets id
	FileName        string // required — e.g. "marketing-1.png"
	FileSize        int64  // required — total byte length of the source file
}

// ListAppScreenshotsResponse is the decoded response for
// [AppScreenshotsService.ListForSet].
type ListAppScreenshotsResponse struct {
	Data     []AppScreenshot `json:"data"`
	Included []Resource[any] `json:"included,omitempty"`
	Links    *Links          `json:"links,omitempty"`
}

// ListForSet returns a page of screenshots belonging to screenshotSetID.
func (s *AppScreenshotsService) ListForSet(ctx context.Context, screenshotSetID string, query *Query) (*ListAppScreenshotsResponse, error) {
	if isBlank(screenshotSetID) {
		return nil, &ClientError{Message: "AppScreenshots.ListForSet: screenshotSetID is required"}
	}
	var doc Document[AppScreenshotAttributes]
	path := buildPath("/v1/appScreenshotSets", screenshotSetID, "appScreenshots")
	if err := s.svc.do(ctx, "GET", path, query, nil, &doc); err != nil {
		return nil, err
	}
	data, err := doc.AsCollection()
	if err != nil {
		return nil, err
	}
	return &ListAppScreenshotsResponse{Data: data, Included: doc.Included, Links: doc.Links}, nil
}

// ListForSetIterator returns a paginator over screenshots in screenshotSetID.
func (s *AppScreenshotsService) ListForSetIterator(screenshotSetID string, query *Query) *Paginator[AppScreenshotAttributes] {
	if isBlank(screenshotSetID) {
		return newErrorPaginator[AppScreenshotAttributes](&ClientError{Message: "AppScreenshots.ListForSetIterator: screenshotSetID is required"})
	}
	return newPaginator[AppScreenshotAttributes](s.svc, buildPath("/v1/appScreenshotSets", screenshotSetID, "appScreenshots"), query)
}

// ListForSetAll fetches every screenshot in screenshotSetID across all pages.
func (s *AppScreenshotsService) ListForSetAll(ctx context.Context, screenshotSetID string, query *Query) ([]AppScreenshot, error) {
	if isBlank(screenshotSetID) {
		return nil, &ClientError{Message: "AppScreenshots.ListForSetAll: screenshotSetID is required"}
	}
	return s.ListForSetIterator(screenshotSetID, query).All(ctx)
}

// Reserve is the first step of the upload flow. Apple responds with
// the created appScreenshots resource plus its uploadOperations array.
func (s *AppScreenshotsService) Reserve(ctx context.Context, req ReserveAppScreenshotRequest) (*AppScreenshot, error) {
	if isBlank(req.ScreenshotSetID) || isBlank(req.FileName) || req.FileSize <= 0 {
		return nil, &ClientError{Message: "AppScreenshots.Reserve: ScreenshotSetID, FileName, and positive FileSize are required"}
	}
	body := map[string]any{
		"data": map[string]any{
			"type": "appScreenshots",
			"attributes": map[string]any{
				"fileName": req.FileName,
				"fileSize": req.FileSize,
			},
			"relationships": map[string]any{
				"appScreenshotSet": map[string]any{
					"data": map[string]any{"type": "appScreenshotSets", "id": req.ScreenshotSetID},
				},
			},
		},
	}
	var doc Document[AppScreenshotAttributes]
	if err := s.svc.do(ctx, "POST", "/v1/appScreenshots", nil, body, &doc); err != nil {
		return nil, err
	}
	return doc.AsResource()
}

// Get fetches a single screenshot by resource id.
func (s *AppScreenshotsService) Get(ctx context.Context, id string, query *Query) (*AppScreenshot, error) {
	if isBlank(id) {
		return nil, &ClientError{Message: "AppScreenshots.Get: id is required"}
	}
	var doc Document[AppScreenshotAttributes]
	if err := s.svc.do(ctx, "GET", buildPath("/v1/appScreenshots", id), query, nil, &doc); err != nil {
		return nil, err
	}
	return doc.AsResource()
}

// ExecuteUploadOperations runs every [UploadOperation] from a reservation
// against the caller's source bytes. Apple streams to S3, so these
// requests use an unauthenticated [http.Client] — the auth is already
// embedded in each operation's URL + headers.
//
// The source slice must be at least long enough to cover the greatest
// offset+length pair Apple asked for.
func (s *AppScreenshotsService) ExecuteUploadOperations(ctx context.Context, ops []UploadOperation, source []byte) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(ops) == 0 {
		return &ClientError{Message: "AppScreenshots.ExecuteUploadOperations: no upload operations"}
	}
	for i, op := range ops {
		srcLen := int64(len(source))
		if op.Offset < 0 || op.Length <= 0 || op.Offset > srcLen || op.Length > srcLen-op.Offset {
			return &ClientError{Message: "AppScreenshots.ExecuteUploadOperations: upload operation out of bounds"}
		}
		slice := source[op.Offset : op.Offset+op.Length]
		method := op.Method
		if method == "" {
			method = "PUT"
		}
		opURL, err := url.Parse(op.URL)
		if err != nil || opURL.Host == "" {
			return &ClientError{Message: "AppScreenshots.ExecuteUploadOperations: invalid upload URL", Cause: err}
		}
		svcIsHTTPS := strings.HasPrefix(strings.ToLower(s.svc.baseURL), "https://")
		if svcIsHTTPS && !strings.EqualFold(opURL.Scheme, "https") {
			return &ClientError{Message: "AppScreenshots.ExecuteUploadOperations: upload URL must use https"}
		}
		if !strings.EqualFold(opURL.Scheme, "https") && !strings.EqualFold(opURL.Scheme, "http") {
			return &ClientError{Message: "AppScreenshots.ExecuteUploadOperations: unsupported upload URL scheme"}
		}
		req, err := http.NewRequestWithContext(ctx, method, op.URL, bytes.NewReader(slice))
		if err != nil {
			return &ClientError{Message: "AppScreenshots.ExecuteUploadOperations: build request", Cause: err}
		}
		for _, h := range op.Headers {
			req.Header.Set(h.Name, h.Value)
		}
		// Apple's docs state the upload target is authenticated via the
		// URL / Headers Apple gave us; do not attach App Store Connect
		// JWT here.
		resp, err := s.svc.httpClient.Do(req)
		if err != nil {
			return &ClientError{Message: "AppScreenshots.ExecuteUploadOperations: execute upload", Cause: err}
		}
		uploadRespLimit := s.svc.maxResponseBytes
		if uploadRespLimit <= 0 {
			uploadRespLimit = defaultMaxJSONResponseBytes
		}
		body, readErr := readBounded(resp.Body, uploadRespLimit)
		resp.Body.Close()
		if readErr != nil {
			return &ClientError{Message: "AppScreenshots.ExecuteUploadOperations: read upload response", Cause: readErr}
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return &ClientError{
				Message: "AppScreenshots.ExecuteUploadOperations: upload rejected",
				Cause: &APIError{
					StatusCode: resp.StatusCode,
					RawBody:    body,
					Errors: []Error{{
						Status: resp.Status,
						Title:  "upload operation " + strconv.Itoa(i) + " failed",
						Detail: string(body),
					}},
				},
			}
		}
	}
	return nil
}

// Commit is the final step of the upload flow. It marks the
// reservation as complete by setting uploaded=true and attaching the
// MD5 checksum of the full source file so Apple can verify integrity.
func (s *AppScreenshotsService) Commit(ctx context.Context, id string, checksum string) (*AppScreenshot, error) {
	if isBlank(id) {
		return nil, &ClientError{Message: "AppScreenshots.Commit: id is required"}
	}
	if isBlank(checksum) {
		return nil, &ClientError{Message: "AppScreenshots.Commit: checksum is required"}
	}
	body := map[string]any{
		"data": map[string]any{
			"type": "appScreenshots",
			"id":   id,
			"attributes": map[string]any{
				"uploaded":           true,
				"sourceFileChecksum": checksum,
			},
		},
	}
	var doc Document[AppScreenshotAttributes]
	if err := s.svc.do(ctx, "PATCH", buildPath("/v1/appScreenshots", id), nil, body, &doc); err != nil {
		return nil, err
	}
	return doc.AsResource()
}

// Delete removes a screenshot by resource id.
func (s *AppScreenshotsService) Delete(ctx context.Context, id string) error {
	if isBlank(id) {
		return &ClientError{Message: "AppScreenshots.Delete: id is required"}
	}
	err := s.svc.do(ctx, "DELETE", buildPath("/v1/appScreenshots", id), nil, nil, nil)
	return err
}

// Upload runs the full reserve → execute → commit flow for a single
// in-memory image. It is the convenience path for callers that already
// have the image bytes and a filename.
//
// Returns the committed screenshot resource. On any step failure Apple
// leaves the reservation in a "pending" state; callers may want to
// Delete the returned id to clean up.
func (s *AppScreenshotsService) Upload(ctx context.Context, screenshotSetID, fileName string, data []byte) (*AppScreenshot, error) {
	if isBlank(screenshotSetID) || isBlank(fileName) {
		return nil, &ClientError{Message: "AppScreenshots.Upload: screenshotSetID and fileName are required"}
	}
	if len(data) == 0 {
		return nil, &ClientError{Message: "AppScreenshots.Upload: data is empty"}
	}
	reservation, err := s.Reserve(ctx, ReserveAppScreenshotRequest{
		ScreenshotSetID: screenshotSetID,
		FileName:        fileName,
		FileSize:        int64(len(data)),
	})
	if err != nil {
		return nil, err
	}
	if err := s.ExecuteUploadOperations(ctx, reservation.Attributes.UploadOperations, data); err != nil {
		return reservation, err
	}
	sum := md5.Sum(data)
	committed, err := s.Commit(ctx, reservation.Id, hex.EncodeToString(sum[:]))
	if err != nil {
		return reservation, err
	}
	return committed, nil
}
