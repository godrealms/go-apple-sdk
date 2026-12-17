package AppStoreServer

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/godrealms/go-apple-sdk/v2/types"
)

func TestAppStoreServer_AllEndpoints(t *testing.T) {
	client := newServerTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == "GET" && r.URL.Path == "/inApps/v1/transactions/tx-100":
			_, _ = w.Write([]byte(`{"signedTransactionInfo":"jws-tx-100"}`))

		case r.Method == "GET" && r.URL.Path == "/inApps/v2/history/tx-100":
			if r.URL.Query().Get("sort") != "DESCENDING" {
				t.Errorf("sort = %q, want DESCENDING", r.URL.Query().Get("sort"))
			}
			_, _ = w.Write([]byte(`{"appAppleId":123,"bundleId":"com.acme.app","environment":"Sandbox","hasMore":true,"revision":"rev-2","signedTransactions":["jws-1"]}`))

		case r.Method == "GET" && r.URL.Path == "/inApps/v1/subscriptions/tx-100":
			statuses := r.URL.Query()["status"]
			if len(statuses) != 2 || statuses[0] != "1" || statuses[1] != "4" {
				t.Errorf("status filter = %v, want [1 4]", statuses)
			}
			_, _ = w.Write([]byte(`{"environment":"Sandbox","appAppleId":123,"bundleId":"com.acme.app","data":[{"subscriptionGroupIdentifier":"grp-1","lastTransactions":[{"originalTransactionId":"orig-1","status":1,"signedRenewalInfo":"jws-ren","signedTransactionInfo":"jws-tx"}]}]}`))

		case r.Method == "GET" && r.URL.Path == "/inApps/v2/refund/lookup/tx-100":
			rev := r.URL.Query().Get("revision")
			if rev == "rev-next" {
				_, _ = w.Write([]byte(`{"hasMore":false,"revision":"","signedTransactions":["jws-ref-2"]}`))
				return
			}
			_, _ = w.Write([]byte(`{"hasMore":true,"revision":"rev-next","signedTransactions":["jws-ref-1"]}`))

		case r.Method == "PUT" && r.URL.Path == "/inApps/v1/subscriptions/extend/orig-1":
			// Verify Apple's actual wire types: integer effectiveDate (Unix ms) and boolean success!
			_, _ = w.Write([]byte(`{"effectiveDate":1700000000000,"originalTransactionId":"orig-1","success":true,"webOrderLineItemId":"woli-1"}`))

		case r.Method == "POST" && r.URL.Path == "/inApps/v1/subscriptions/extend/mass":
			raw, _ := io.ReadAll(r.Body)
			var payload map[string]any
			_ = json.Unmarshal(raw, &payload)
			if _, exists := payload["storefrontCountryCodes"]; exists {
				t.Errorf("empty StorefrontCountryCodes must be omitted, got body: %s", string(raw))
			}
			_, _ = w.Write([]byte(`{"requestIdentifier":"req-uuid-1"}`))

		case r.Method == "GET" && r.URL.Path == "/inApps/v1/subscriptions/extend/mass/prod.pro/req-uuid-1":
			_, _ = w.Write([]byte(`{"requestIdentifier":"req-uuid-1","complete":true,"completeDate":1700000005000,"failedCount":0,"succeededCount":42}`))

		case r.Method == "POST" && r.URL.Path == "/inApps/v1/notifications/test":
			_, _ = w.Write([]byte(`{"testNotificationToken":"tok-test-1"}`))

		case r.Method == "GET" && r.URL.Path == "/inApps/v1/notifications/test/tok-test-1":
			_, _ = w.Write([]byte(`{"signedPayload":"jws-notif","sendAttempts":[{"attemptDate":1700000000000,"sendAttemptResult":"SUCCESS"}]}`))

		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"errorCode":4040010,"errorMessage":"Not found."}`))
		}
	}))
	ctx := context.Background()

	// 1. GetTransactionInfo
	txInfo, err := GetTransactionInfo(ctx, client, "tx-100")
	if err != nil || txInfo.SignedTransactionInfo != "jws-tx-100" {
		t.Fatalf("GetTransactionInfo: resp=%+v err=%v", txInfo, err)
	}

	// 2. GetTransactionHistory
	hist, err := GetTransactionHistory(ctx, client, "tx-100", map[string]any{"sort": "DESCENDING"})
	if err != nil || !bool(hist.HasMore) || hist.Revision != "rev-2" {
		t.Fatalf("GetTransactionHistory: resp=%+v err=%v", hist, err)
	}

	// 3. GetAllSubscriptionStatuses with status filter
	subs, err := GetAllSubscriptionStatuses(ctx, client, "tx-100", types.StatusActive, types.StatusGracePeriod)
	if err != nil || len(subs.Data) != 1 {
		t.Fatalf("GetAllSubscriptionStatuses: resp=%+v err=%v", subs, err)
	}

	// 4. GetRefundHistory page 1 + page 2 via revision token
	ref1, err := GetRefundHistory(ctx, client, "tx-100")
	if err != nil || !bool(ref1.HasMore) || ref1.Revision != "rev-next" {
		t.Fatalf("GetRefundHistory page 1: resp=%+v err=%v", ref1, err)
	}
	ref2, err := GetRefundHistory(ctx, client, "tx-100", string(ref1.Revision))
	if err != nil || bool(ref2.HasMore) || len(ref2.SignedTransactions) != 1 {
		t.Fatalf("GetRefundHistory page 2: resp=%+v err=%v", ref2, err)
	}

	// 5. ExtendSubscriptionRenewalDate (verifies numeric effectiveDate & boolean success)
	extResp, err := ExtendSubscriptionRenewalDate(ctx, client, "orig-1", &ExtendRenewalDateRequest{
		ExtendByDays:      7,
		ExtendReasonCode:  1,
		RequestIdentifier: "req-1",
	})
	if err != nil {
		t.Fatalf("ExtendSubscriptionRenewalDate: %v", err)
	}
	if !bool(extResp.Success) || extResp.EffectiveDate.Time().UnixMilli() != 1700000000000 {
		t.Fatalf("unexpected ExtendRenewalDateResponse: %+v", extResp)
	}

	// 6. ExtendSubscriptionRenewalDatesForAllActiveSubscribers (no trailing slash + omitempty)
	massResp, err := ExtendSubscriptionRenewalDatesForAllActiveSubscribers(ctx, client, &MassExtendRenewalDateRequest{
		RequestIdentifier: "req-uuid-1",
		ExtendByDays:      7,
		ExtendReasonCode:  3,
		ProductId:         "prod.pro",
	})
	if err != nil || massResp.RequestIdentifier != "req-uuid-1" {
		t.Fatalf("ExtendSubscriptionRenewalDatesForAllActiveSubscribers: resp=%+v err=%v", massResp, err)
	}

	// 7. GetStatusOfSubscriptionRenewalDateExtensions
	massStatus, err := GetStatusOfSubscriptionRenewalDateExtensions(ctx, client, "prod.pro", "req-uuid-1")
	if err != nil || !bool(massStatus.Complete) || massStatus.SucceededCount.Int64() != 42 {
		t.Fatalf("GetStatusOfSubscriptionRenewalDateExtensions: resp=%+v err=%v", massStatus, err)
	}

	// 8. RequestTestNotification & GetTestNotificationStatus
	testNotif, err := RequestTestNotification(ctx, client)
	if err != nil || testNotif.TestNotificationToken != "tok-test-1" {
		t.Fatalf("RequestTestNotification: resp=%+v err=%v", testNotif, err)
	}
	checkResp, err := GetTestNotificationStatus(ctx, client, testNotif.TestNotificationToken)
	if err != nil || len(checkResp.SendAttempts) != 1 {
		t.Fatalf("GetTestNotificationStatus: resp=%+v err=%v", checkResp, err)
	}

	// 9. Error branches across endpoints (404 returns error cleanly)
	if _, err := GetTransactionInfo(ctx, client, "missing"); err == nil {
		t.Error("expected error for missing transaction")
	}
	if _, err := GetTransactionHistory(ctx, client, "missing"); err == nil {
		t.Error("expected error for missing history")
	}
	if _, err := GetAllSubscriptionStatuses(ctx, client, "missing"); err == nil {
		t.Error("expected error for missing subscription status")
	}
	if _, err := GetRefundHistory(ctx, client, "missing"); err == nil {
		t.Error("expected error for missing refund history")
	}
	if _, err := ExtendSubscriptionRenewalDate(ctx, client, "missing", &ExtendRenewalDateRequest{}); err == nil {
		t.Error("expected error for missing extend renewal")
	}
	if _, err := GetStatusOfSubscriptionRenewalDateExtensions(ctx, client, "missing", "req"); err == nil {
		t.Error("expected error for missing mass extend status")
	}
	if _, err := GetTestNotificationStatus(ctx, client, "missing"); err == nil {
		t.Error("expected error for missing test notification status")
	}
	if _, err := LookUpOrderID(ctx, client, "missing"); err == nil {
		t.Error("expected error for missing order lookup")
	}
}

func TestAppStoreServer_InputValidationAndVariadicMerge(t *testing.T) {
	calls := 0
	var gotQuery string
	client := newServerTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		gotQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"hasMore":false}`))
	}))
	ctx := context.Background()

	// All local validation errors must short-circuit before making HTTP calls.
	if _, err := GetTransactionInfo(ctx, nil, "tx1"); err == nil {
		t.Error("expected nil client error")
	}
	if _, err := GetTransactionInfo(ctx, client, ""); err == nil {
		t.Error("expected empty transactionId error")
	}
	if _, err := LookUpOrderID(ctx, client, ""); err == nil {
		t.Error("expected empty orderId error")
	}
	if _, err := GetRefundHistory(ctx, client, ""); err == nil {
		t.Error("expected empty transactionId error")
	}
	if _, err := GetAllSubscriptionStatuses(ctx, client, ""); err == nil {
		t.Error("expected empty transactionId error")
	}
	if _, err := GetTransactionHistory(ctx, client, ""); err == nil {
		t.Error("expected empty transactionId error")
	}
	if err := SendConsumptionInformationV2(ctx, client, "", &ConsumptionRequestV2{}); err == nil {
		t.Error("expected empty transactionId error")
	}
	if err := SendConsumptionInformationV2(ctx, client, "tx1", nil); err == nil {
		t.Error("expected nil body error")
	}
	if _, err := ExtendSubscriptionRenewalDate(ctx, client, "", &ExtendRenewalDateRequest{}); err == nil {
		t.Error("expected empty originalTransactionId error")
	}
	if _, err := ExtendSubscriptionRenewalDate(ctx, client, "orig1", nil); err == nil {
		t.Error("expected nil body error")
	}
	if _, err := ExtendSubscriptionRenewalDatesForAllActiveSubscribers(ctx, client, nil); err == nil {
		t.Error("expected nil body error")
	}
	if _, err := GetStatusOfSubscriptionRenewalDateExtensions(ctx, client, "", "req1"); err == nil {
		t.Error("expected empty productId error")
	}
	if _, err := GetTestNotificationStatus(ctx, client, ""); err == nil {
		t.Error("expected empty testNotificationToken error")
	}
	if _, err := GetTransactionInfo(ctx, client, "   "); err == nil {
		t.Error("expected whitespace-only transactionId error")
	}
	if calls != 0 {
		t.Fatalf("expected 0 HTTP calls during invalid input checks, got %d", calls)
	}

	// Variadic queryParams maps must all be merged into a fresh copy.
	m1 := map[string]any{"sort": types.SORT_DESCENDING}
	m2 := map[string]any{"revoked": true}
	if _, err := GetTransactionHistory(ctx, client, "tx-merge", m1, m2); err != nil {
		t.Fatalf("GetTransactionHistory merged: %v", err)
	}
	if _, mutated := m1["revoked"]; mutated {
		t.Error("caller map m1 must not be mutated")
	}
	if gotQuery != "revoked=true&sort=DESCENDING" && gotQuery != "sort=DESCENDING&revoked=true" {
		t.Errorf("merged query = %q", gotQuery)
	}
}
