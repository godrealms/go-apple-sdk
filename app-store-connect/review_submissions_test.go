package AppStoreConnect

import (
	"context"
	"net/http"
	"testing"
)

func TestReviewSubmissions_FullWorkflow(t *testing.T) {
	var seen []string
	svc, _ := newTestService(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r.Method+" "+r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == "POST" && r.URL.Path == "/v1/reviewSubmissions":
			body := readBodyAsMap(t, r)
			data, _ := body["data"].(map[string]any)
			attrs, _ := data["attributes"].(map[string]any)
			if attrs["platform"] != "IOS" {
				t.Errorf("platform = %v", attrs["platform"])
			}
			_, _ = w.Write([]byte(`{"data":{"type":"reviewSubmissions","id":"rs-1","attributes":{"platform":"IOS","state":"READY_FOR_REVIEW"}}}`))
		case r.Method == "POST" && r.URL.Path == "/v1/reviewSubmissionItems":
			body := readBodyAsMap(t, r)
			data, _ := body["data"].(map[string]any)
			rels, _ := data["relationships"].(map[string]any)
			if rels["reviewSubmission"] == nil || rels["appStoreVersion"] == nil {
				t.Errorf("missing item relationships: %+v", rels)
			}
			_, _ = w.Write([]byte(`{"data":{"type":"reviewSubmissionItems","id":"item-1","attributes":{"state":"READY_FOR_REVIEW"}}}`))
		case r.Method == "PATCH" && r.URL.Path == "/v1/reviewSubmissions/rs-1":
			body := readBodyAsMap(t, r)
			data, _ := body["data"].(map[string]any)
			attrs, _ := data["attributes"].(map[string]any)
			if attrs["submitted"] == true {
				_, _ = w.Write([]byte(`{"data":{"type":"reviewSubmissions","id":"rs-1","attributes":{"platform":"IOS","state":"WAITING_FOR_REVIEW"}}}`))
				return
			}
			if attrs["canceled"] == true {
				_, _ = w.Write([]byte(`{"data":{"type":"reviewSubmissions","id":"rs-1","attributes":{"platform":"IOS","state":"CANCELING"}}}`))
				return
			}
			t.Errorf("unexpected PATCH attributes: %+v", attrs)
		case r.Method == "GET" && r.URL.Path == "/v1/reviewSubmissions":
			_, _ = w.Write([]byte(`{"data":[{"type":"reviewSubmissions","id":"rs-1","attributes":{"state":"WAITING_FOR_REVIEW"}}]}`))
		case r.Method == "GET" && r.URL.Path == "/v1/apps/app-1/reviewSubmissions":
			_, _ = w.Write([]byte(`{"data":[{"type":"reviewSubmissions","id":"rs-1","attributes":{"state":"WAITING_FOR_REVIEW"}}]}`))
		case r.Method == "GET" && r.URL.Path == "/v1/reviewSubmissions/rs-1":
			_, _ = w.Write([]byte(`{"data":{"type":"reviewSubmissions","id":"rs-1","attributes":{"state":"WAITING_FOR_REVIEW"}}}`))
		case r.Method == "DELETE" && r.URL.Path == "/v1/reviewSubmissionItems/item-1":
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	}))

	ctx := context.Background()
	sub, err := svc.ReviewSubmissions().SubmitVersion(ctx, SubmitVersionRequest{
		AppID:     "app-1",
		VersionID: "ver-1",
		Platform:  "IOS",
	})
	if err != nil {
		t.Fatalf("SubmitVersion: %v", err)
	}
	if sub.Id != "rs-1" || sub.Attributes.State != "WAITING_FOR_REVIEW" {
		t.Fatalf("unexpected submission: %+v", sub)
	}

	if _, err := svc.ReviewSubmissions().List(ctx, nil); err != nil {
		t.Fatalf("List: %v", err)
	}
	if all, err := svc.ReviewSubmissions().ListAll(ctx, nil); err != nil || len(all) != 1 {
		t.Fatalf("ListAll: len=%d err=%v", len(all), err)
	}
	if _, err := svc.ReviewSubmissions().ListForApp(ctx, "app-1", nil); err != nil {
		t.Fatalf("ListForApp: %v", err)
	}
	if all, err := svc.ReviewSubmissions().ListForAppAll(ctx, "app-1", nil); err != nil || len(all) != 1 {
		t.Fatalf("ListForAppAll: len=%d err=%v", len(all), err)
	}
	if _, err := svc.ReviewSubmissions().Get(ctx, "rs-1", nil); err != nil {
		t.Fatalf("Get: %v", err)
	}
	if err := svc.ReviewSubmissions().DeleteItem(ctx, "item-1"); err != nil {
		t.Fatalf("DeleteItem: %v", err)
	}
	canceled, err := svc.ReviewSubmissions().Cancel(ctx, "rs-1")
	if err != nil || canceled.Attributes.State != "CANCELING" {
		t.Fatalf("Cancel: state=%v err=%v", canceled, err)
	}
	if len(seen) != 10 {
		t.Errorf("seen = %v", seen)
	}
}

func TestReviewSubmissions_Validation(t *testing.T) {
	svc := New(Config{BaseURL: "http://example", Authorizer: noopAuthorizer})
	ctx := context.Background()

	if _, err := svc.ReviewSubmissions().Create(ctx, CreateReviewSubmissionRequest{}); err == nil {
		t.Error("expected error for empty Create")
	}
	if _, err := svc.ReviewSubmissions().Get(ctx, "", nil); err == nil {
		t.Error("expected error for empty Get")
	}
	if _, err := svc.ReviewSubmissions().ListForApp(ctx, "", nil); err == nil {
		t.Error("expected error for empty ListForApp")
	}
	if _, err := svc.ReviewSubmissions().ListForAppAll(ctx, "", nil); err == nil {
		t.Error("expected error for empty ListForAppAll")
	}
	if _, err := svc.ReviewSubmissions().AddVersionItem(ctx, "", "v"); err == nil {
		t.Error("expected error for empty AddVersionItem submissionID")
	}
	if err := svc.ReviewSubmissions().DeleteItem(ctx, ""); err == nil {
		t.Error("expected error for empty DeleteItem")
	}
	if _, err := svc.ReviewSubmissions().Confirm(ctx, ""); err == nil {
		t.Error("expected error for empty Confirm")
	}
	if _, err := svc.ReviewSubmissions().Cancel(ctx, ""); err == nil {
		t.Error("expected error for empty Cancel")
	}
	if _, err := svc.ReviewSubmissions().SubmitVersion(ctx, SubmitVersionRequest{}); err == nil {
		t.Error("expected error for empty SubmitVersion")
	}
}
