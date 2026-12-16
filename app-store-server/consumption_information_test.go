package AppStoreServer

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/godrealms/go-apple-sdk/v2/types"
)

func TestSendConsumptionInformationV2(t *testing.T) {
	t.Run("non-renewing subscription with consumptionPercentage and refundPreference", func(t *testing.T) {
		var gotMethod, gotPath string
		var gotBody map[string]any
		c := newServerTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotMethod, gotPath = r.Method, r.URL.Path
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &gotBody)
			w.WriteHeader(http.StatusAccepted)
		}))

		pct := int32(50000)
		req := &ConsumptionRequestV2{
			CustomerConsented:     true,
			DeliveryStatus:        types.DeliveryStatusV2Delivered,
			SampleContentProvided: true,
			ConsumptionPercentage: &pct,
			RefundPreference:      types.RefundPreferenceV2Decline,
		}
		if err := SendConsumptionInformationV2(context.Background(), c, "590002964406592", req); err != nil {
			t.Fatalf("SendConsumptionInformationV2: %v", err)
		}
		if gotMethod != http.MethodPut {
			t.Errorf("method = %q, want PUT", gotMethod)
		}
		if gotPath != "/inApps/v2/transactions/consumption/590002964406592" {
			t.Errorf("path = %q, want /inApps/v2/transactions/consumption/590002964406592", gotPath)
		}
		if gotBody["customerConsented"] != true {
			t.Errorf("customerConsented = %v, want true", gotBody["customerConsented"])
		}
		if gotBody["deliveryStatus"] != "DELIVERED" {
			t.Errorf("deliveryStatus = %v, want DELIVERED", gotBody["deliveryStatus"])
		}
		if gotBody["sampleContentProvided"] != true {
			t.Errorf("sampleContentProvided = %v, want true", gotBody["sampleContentProvided"])
		}
		if gotBody["consumptionPercentage"] != float64(50000) {
			t.Errorf("consumptionPercentage = %v, want 50000", gotBody["consumptionPercentage"])
		}
		if gotBody["refundPreference"] != "DECLINE" {
			t.Errorf("refundPreference = %v, want DECLINE", gotBody["refundPreference"])
		}
	})

	t.Run("omits nil consumptionPercentage and empty refundPreference", func(t *testing.T) {
		var gotBody map[string]any
		c := newServerTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &gotBody)
			w.WriteHeader(http.StatusAccepted)
		}))

		req := &ConsumptionRequestV2{
			CustomerConsented:     true,
			DeliveryStatus:        types.DeliveryStatusV2Delivered,
			SampleContentProvided: false,
		}
		if err := SendConsumptionInformationV2(context.Background(), c, "10000001", req); err != nil {
			t.Fatalf("SendConsumptionInformationV2: %v", err)
		}
		if _, ok := gotBody["consumptionPercentage"]; ok {
			t.Errorf("expected consumptionPercentage to be omitted, got %v", gotBody["consumptionPercentage"])
		}
		if _, ok := gotBody["refundPreference"]; ok {
			t.Errorf("expected refundPreference to be omitted, got %v", gotBody["refundPreference"])
		}
	})

	t.Run("preserves explicit zero consumptionPercentage", func(t *testing.T) {
		var gotBody map[string]any
		c := newServerTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &gotBody)
			w.WriteHeader(http.StatusAccepted)
		}))

		zero := int32(0)
		req := &ConsumptionRequestV2{
			CustomerConsented:     true,
			DeliveryStatus:        types.DeliveryStatusV2UndeliveredServerOutage,
			SampleContentProvided: false,
			ConsumptionPercentage: &zero,
			RefundPreference:      types.RefundPreferenceV2GrantFull,
		}
		if err := SendConsumptionInformationV2(context.Background(), c, "10000002", req); err != nil {
			t.Fatalf("SendConsumptionInformationV2: %v", err)
		}
		v, ok := gotBody["consumptionPercentage"]
		if !ok || v != float64(0) {
			t.Errorf("expected consumptionPercentage=0, got ok=%v v=%v", ok, v)
		}
	})
}
