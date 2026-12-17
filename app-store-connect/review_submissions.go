package AppStoreConnect

import (
	"context"
	"time"
)

// ReviewSubmissionsService manages /v1/reviewSubmissions and
// /v1/reviewSubmissionItems — Apple's modern review submission workflow
// that replaced the removed POST /v1/appStoreVersionSubmissions endpoint.
//
// Submitting an App Store version is a three-step flow:
//  1. Create a review submission container for the app ([ReviewSubmissionsService.Create]).
//  2. Attach the App Store version (or custom product page / experiment / event)
//     as a reviewSubmissionItems child ([ReviewSubmissionsService.AddVersionItem]).
//  3. Confirm submission by PATCHing submitted=true ([ReviewSubmissionsService.Confirm]).
//
// Most callers want [ReviewSubmissionsService.SubmitVersion], which executes
// all three steps in sequence.
//
// See https://developer.apple.com/documentation/appstoreconnectapi/review_submissions
type ReviewSubmissionsService struct {
	svc *Service
}

// ReviewSubmission is a typed alias for a JSON:API reviewSubmissions resource.
type ReviewSubmission = Resource[ReviewSubmissionAttributes]

// ReviewSubmissionAttributes models the attributes of a reviewSubmissions resource.
type ReviewSubmissionAttributes struct {
	Platform      string     `json:"platform,omitempty"`
	SubmittedDate *time.Time `json:"submittedDate,omitempty"`
	State         string     `json:"state,omitempty"`
}

// ReviewSubmissionItem is a typed alias for a JSON:API reviewSubmissionItems resource.
type ReviewSubmissionItem = Resource[ReviewSubmissionItemAttributes]

// ReviewSubmissionItemAttributes models the attributes of a reviewSubmissionItems resource.
type ReviewSubmissionItemAttributes struct {
	State string `json:"state,omitempty"`
}

// ListReviewSubmissionsResponse is the decoded response for
// [ReviewSubmissionsService.List] and [ReviewSubmissionsService.ListForApp].
type ListReviewSubmissionsResponse struct {
	Data     []ReviewSubmission `json:"data"`
	Included []Resource[any]    `json:"included,omitempty"`
	Links    *Links             `json:"links,omitempty"`
}

// ListReviewSubmissionItemsResponse is the decoded response for
// [ReviewSubmissionsService.ListItems].
type ListReviewSubmissionItemsResponse struct {
	Data     []ReviewSubmissionItem `json:"data"`
	Included []Resource[any]        `json:"included,omitempty"`
	Links    *Links                 `json:"links,omitempty"`
}

// List returns a page of review submissions matching query (typically filtered by filter[app]).
func (s *ReviewSubmissionsService) List(ctx context.Context, query *Query) (*ListReviewSubmissionsResponse, error) {
	var doc Document[ReviewSubmissionAttributes]
	if err := s.svc.do(ctx, "GET", "/v1/reviewSubmissions", query, nil, &doc); err != nil {
		return nil, err
	}
	data, err := doc.AsCollection()
	if err != nil {
		return nil, err
	}
	return &ListReviewSubmissionsResponse{Data: data, Included: doc.Included, Links: doc.Links}, nil
}

// ListIterator returns a paginator over /v1/reviewSubmissions.
func (s *ReviewSubmissionsService) ListIterator(query *Query) *Paginator[ReviewSubmissionAttributes] {
	return newPaginator[ReviewSubmissionAttributes](s.svc, "/v1/reviewSubmissions", query)
}

// ListAll fetches every page of review submissions matching query.
func (s *ReviewSubmissionsService) ListAll(ctx context.Context, query *Query) ([]ReviewSubmission, error) {
	return s.ListIterator(query).All(ctx)
}

// ListForApp returns a page of review submissions belonging to appID.
func (s *ReviewSubmissionsService) ListForApp(ctx context.Context, appID string, query *Query) (*ListReviewSubmissionsResponse, error) {
	if isBlank(appID) {
		return nil, &ClientError{Message: "ReviewSubmissions.ListForApp: appID is required"}
	}
	var doc Document[ReviewSubmissionAttributes]
	path := buildPath("/v1/apps", appID, "reviewSubmissions")
	if err := s.svc.do(ctx, "GET", path, query, nil, &doc); err != nil {
		return nil, err
	}
	data, err := doc.AsCollection()
	if err != nil {
		return nil, err
	}
	return &ListReviewSubmissionsResponse{Data: data, Included: doc.Included, Links: doc.Links}, nil
}

// ListForAppIterator returns a paginator over review submissions for appID.
func (s *ReviewSubmissionsService) ListForAppIterator(appID string, query *Query) *Paginator[ReviewSubmissionAttributes] {
	if isBlank(appID) {
		return newErrorPaginator[ReviewSubmissionAttributes](&ClientError{Message: "ReviewSubmissions.ListForAppIterator: appID is required"})
	}
	return newPaginator[ReviewSubmissionAttributes](s.svc, buildPath("/v1/apps", appID, "reviewSubmissions"), query)
}

// ListForAppAll fetches every review submission for appID.
func (s *ReviewSubmissionsService) ListForAppAll(ctx context.Context, appID string, query *Query) ([]ReviewSubmission, error) {
	if isBlank(appID) {
		return nil, &ClientError{Message: "ReviewSubmissions.ListForAppAll: appID is required"}
	}
	return s.ListForAppIterator(appID, query).All(ctx)
}

// Get fetches a single review submission by resource id.
func (s *ReviewSubmissionsService) Get(ctx context.Context, id string, query *Query) (*ReviewSubmission, error) {
	if isBlank(id) {
		return nil, &ClientError{Message: "ReviewSubmissions.Get: id is required"}
	}
	var doc Document[ReviewSubmissionAttributes]
	if err := s.svc.do(ctx, "GET", buildPath("/v1/reviewSubmissions", id), query, nil, &doc); err != nil {
		return nil, err
	}
	return doc.AsResource()
}

// CreateReviewSubmissionRequest describes a new review submission container.
type CreateReviewSubmissionRequest struct {
	AppID    string // required
	Platform string // optional — e.g. "IOS", "MAC_OS", "TV_OS", "VISION_OS"
}

// Create creates an empty review submission container for an app.
func (s *ReviewSubmissionsService) Create(ctx context.Context, req CreateReviewSubmissionRequest) (*ReviewSubmission, error) {
	if isBlank(req.AppID) {
		return nil, &ClientError{Message: "ReviewSubmissions.Create: AppID is required"}
	}
	data := map[string]any{
		"type": "reviewSubmissions",
		"relationships": map[string]any{
			"app": map[string]any{
				"data": map[string]any{"type": "apps", "id": req.AppID},
			},
		},
	}
	if req.Platform != "" {
		data["attributes"] = map[string]any{"platform": req.Platform}
	}
	var doc Document[ReviewSubmissionAttributes]
	if err := s.svc.do(ctx, "POST", "/v1/reviewSubmissions", nil, map[string]any{"data": data}, &doc); err != nil {
		return nil, err
	}
	return doc.AsResource()
}

// AddVersionItem attaches an appStoreVersions resource to a draft review submission.
func (s *ReviewSubmissionsService) AddVersionItem(ctx context.Context, submissionID, versionID string) (*ReviewSubmissionItem, error) {
	if isBlank(submissionID) || isBlank(versionID) {
		return nil, &ClientError{Message: "ReviewSubmissions.AddVersionItem: submissionID and versionID are required"}
	}
	body := map[string]any{
		"data": map[string]any{
			"type": "reviewSubmissionItems",
			"relationships": map[string]any{
				"reviewSubmission": map[string]any{
					"data": map[string]any{"type": "reviewSubmissions", "id": submissionID},
				},
				"appStoreVersion": map[string]any{
					"data": map[string]any{"type": "appStoreVersions", "id": versionID},
				},
			},
		},
	}
	var doc Document[ReviewSubmissionItemAttributes]
	if err := s.svc.do(ctx, "POST", "/v1/reviewSubmissionItems", nil, body, &doc); err != nil {
		return nil, err
	}
	return doc.AsResource()
}

// DeleteItem removes an item from a draft review submission.
func (s *ReviewSubmissionsService) DeleteItem(ctx context.Context, itemID string) error {
	if isBlank(itemID) {
		return &ClientError{Message: "ReviewSubmissions.DeleteItem: itemID is required"}
	}
	return s.svc.do(ctx, "DELETE", buildPath("/v1/reviewSubmissionItems", itemID), nil, nil, nil)
}

// ListItems returns a page of reviewSubmissionItems attached to submissionID.
func (s *ReviewSubmissionsService) ListItems(ctx context.Context, submissionID string, query *Query) (*ListReviewSubmissionItemsResponse, error) {
	if isBlank(submissionID) {
		return nil, &ClientError{Message: "ReviewSubmissions.ListItems: submissionID is required"}
	}
	var doc Document[ReviewSubmissionItemAttributes]
	path := buildPath("/v1/reviewSubmissions", submissionID, "items")
	if err := s.svc.do(ctx, "GET", path, query, nil, &doc); err != nil {
		return nil, err
	}
	data, err := doc.AsCollection()
	if err != nil {
		return nil, err
	}
	return &ListReviewSubmissionItemsResponse{Data: data, Included: doc.Included, Links: doc.Links}, nil
}

// ListItemsIterator returns a paginator over items attached to submissionID.
func (s *ReviewSubmissionsService) ListItemsIterator(submissionID string, query *Query) *Paginator[ReviewSubmissionItemAttributes] {
	if isBlank(submissionID) {
		return newErrorPaginator[ReviewSubmissionItemAttributes](&ClientError{Message: "ReviewSubmissions.ListItemsIterator: submissionID is required"})
	}
	return newPaginator[ReviewSubmissionItemAttributes](s.svc, buildPath("/v1/reviewSubmissions", submissionID, "items"), query)
}

// ListItemsAll fetches every item attached to submissionID across all pages.
func (s *ReviewSubmissionsService) ListItemsAll(ctx context.Context, submissionID string, query *Query) ([]ReviewSubmissionItem, error) {
	if isBlank(submissionID) {
		return nil, &ClientError{Message: "ReviewSubmissions.ListItemsAll: submissionID is required"}
	}
	return s.ListItemsIterator(submissionID, query).All(ctx)
}

// Confirm finalizes a draft review submission and places it in Apple's review queue.
func (s *ReviewSubmissionsService) Confirm(ctx context.Context, submissionID string) (*ReviewSubmission, error) {
	if isBlank(submissionID) {
		return nil, &ClientError{Message: "ReviewSubmissions.Confirm: submissionID is required"}
	}
	body := map[string]any{
		"data": map[string]any{
			"type":       "reviewSubmissions",
			"id":         submissionID,
			"attributes": map[string]any{"submitted": true},
		},
	}
	var doc Document[ReviewSubmissionAttributes]
	if err := s.svc.do(ctx, "PATCH", buildPath("/v1/reviewSubmissions", submissionID), nil, body, &doc); err != nil {
		return nil, err
	}
	return doc.AsResource()
}

// Cancel withdraws a review submission by PATCHing canceled=true.
func (s *ReviewSubmissionsService) Cancel(ctx context.Context, submissionID string) (*ReviewSubmission, error) {
	if isBlank(submissionID) {
		return nil, &ClientError{Message: "ReviewSubmissions.Cancel: submissionID is required"}
	}
	body := map[string]any{
		"data": map[string]any{
			"type":       "reviewSubmissions",
			"id":         submissionID,
			"attributes": map[string]any{"canceled": true},
		},
	}
	var doc Document[ReviewSubmissionAttributes]
	if err := s.svc.do(ctx, "PATCH", buildPath("/v1/reviewSubmissions", submissionID), nil, body, &doc); err != nil {
		return nil, err
	}
	return doc.AsResource()
}

// SubmitVersionRequest configures the one-shot [ReviewSubmissionsService.SubmitVersion] helper.
type SubmitVersionRequest struct {
	AppID     string // required
	VersionID string // required
	Platform  string // optional — e.g. "IOS"
}

// SubmitVersion executes the complete Create → AddVersionItem → Confirm flow
// to submit an App Store version for review. If AddVersionItem or Confirm fails
// after the draft ReviewSubmission has been created, both the draft submission
// and the error are returned so callers can inspect or cancel it.
func (s *ReviewSubmissionsService) SubmitVersion(ctx context.Context, req SubmitVersionRequest) (*ReviewSubmission, error) {
	if isBlank(req.AppID) || isBlank(req.VersionID) {
		return nil, &ClientError{Message: "ReviewSubmissions.SubmitVersion: AppID and VersionID are required"}
	}
	draft, err := s.Create(ctx, CreateReviewSubmissionRequest{
		AppID:    req.AppID,
		Platform: req.Platform,
	})
	if err != nil {
		return nil, err
	}
	if _, err := s.AddVersionItem(ctx, draft.Id, req.VersionID); err != nil {
		return draft, err
	}
	confirmed, err := s.Confirm(ctx, draft.Id)
	if err != nil {
		return draft, err
	}
	return confirmed, nil
}
