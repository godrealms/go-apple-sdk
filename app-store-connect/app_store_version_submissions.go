package AppStoreConnect

import "context"

// AppStoreVersionSubmissionsService provides access to legacy
// /v1/appStoreVersionSubmissions endpoints.
//
// Deprecated: Apple removed POST /v1/appStoreVersionSubmissions in App Store
// Connect API v4.3 and deprecated DELETE /v1/appStoreVersionSubmissions/{id}.
// Migrate to [Service.ReviewSubmissions] ([ReviewSubmissionsService.SubmitVersion]
// and [ReviewSubmissionsService.Cancel]).
type AppStoreVersionSubmissionsService struct {
	svc *Service
}

// AppStoreVersionSubmission is a typed alias for a JSON:API
// appStoreVersionSubmissions resource. The resource is
// relationship-only — there are no interesting attributes to model.
//
// Deprecated: Use [ReviewSubmission] via [Service.ReviewSubmissions] instead.
type AppStoreVersionSubmission = Resource[struct{}]

// Submit submits the given App Store version for review via the legacy endpoint.
//
// Deprecated: Apple removed POST /v1/appStoreVersionSubmissions in App Store
// Connect API v4.3. Use [ReviewSubmissionsService.SubmitVersion] instead.
func (s *AppStoreVersionSubmissionsService) Submit(ctx context.Context, versionID string) (*AppStoreVersionSubmission, error) {
	if isBlank(versionID) {
		return nil, &ClientError{Message: "AppStoreVersionSubmissions.Submit: versionID is required"}
	}
	body := map[string]any{
		"data": map[string]any{
			"type": "appStoreVersionSubmissions",
			"relationships": map[string]any{
				"appStoreVersion": map[string]any{
					"data": map[string]any{"type": "appStoreVersions", "id": versionID},
				},
			},
		},
	}
	var doc Document[struct{}]
	if err := s.svc.do(ctx, "POST", "/v1/appStoreVersionSubmissions", nil, body, &doc); err != nil {
		return nil, err
	}
	return doc.AsResource()
}

// Cancel withdraws a pending submission by its resource id.
// Apple rejects cancellation after review has started.
//
// Deprecated: DELETE /v1/appStoreVersionSubmissions/{id} is deprecated in App
// Store Connect API v4.3. Use [ReviewSubmissionsService.Cancel] instead.
func (s *AppStoreVersionSubmissionsService) Cancel(ctx context.Context, submissionID string) error {
	if isBlank(submissionID) {
		return &ClientError{Message: "AppStoreVersionSubmissions.Cancel: submissionID is required"}
	}
	err := s.svc.do(ctx, "DELETE", buildPath("/v1/appStoreVersionSubmissions", submissionID), nil, nil, nil)
	return err
}
