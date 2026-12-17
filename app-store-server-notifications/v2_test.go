package AppStoreNotifications

import (
	"errors"
	"testing"
	"time"

	"github.com/godrealms/go-apple-sdk/v2/internal/testchain"
	"github.com/godrealms/go-apple-sdk/v2/jws"
	"github.com/godrealms/go-apple-sdk/v2/types"
)

func TestSignedPayload_DecodedPayload_DefaultVerifierRejectsTestChain(t *testing.T) {
	tc := testchain.New(t)
	raw := tc.SignJWS(t, ResponseBodyV2DecodedPayload{NotificationUUID: "u-1"})
	_, err := SignedPayload(raw).DecodedPayload()
	var ve *jws.VerificationError
	if !errors.As(err, &ve) || ve.Reason != jws.ReasonChain {
		t.Fatalf("expected ReasonChain, got %v", err)
	}
}

func TestSignedPayload_DecodedPayloadWith_AcceptsTestVerifier(t *testing.T) {
	tc := testchain.New(t)
	raw := tc.SignJWS(t, ResponseBodyV2DecodedPayload{NotificationUUID: "u-42"})
	v := jws.NewVerifier(
		jws.WithRootCAs(tc.RootPool),
		jws.WithRequiredOIDs(jws.OIDAppleReceiptSigning),
	)
	out, err := SignedPayload(raw).DecodedPayloadWith(v)
	if err != nil {
		t.Fatalf("expected success, got %v", err)
	}
	if string(out.NotificationUUID) != "u-42" {
		t.Fatalf("notification uuid = %q, want u-42", out.NotificationUUID)
	}
}

func TestNotifications_DelegatesToDefaultVerifier(t *testing.T) {
	// Notifications() is a thin wrapper that calls
	// SignedPayload.DecodedPayload internally. Make sure the
	// helper actually uses the verifier path (rather than
	// regressing back to the unsafe legacy logic).
	tc := testchain.New(t)
	raw := tc.SignJWS(t, ResponseBodyV2DecodedPayload{NotificationUUID: "u-x"})
	_, err := Notifications(raw)
	var ve *jws.VerificationError
	if !errors.As(err, &ve) || ve.Reason != jws.ReasonChain {
		t.Fatalf("expected ReasonChain via Notifications, got %v", err)
	}
}

func TestResponseBodyV2DecodedPayload_Helpers(t *testing.T) {
	var nilPayload *ResponseBodyV2DecodedPayload
	if nilPayload.HasData() || nilPayload.HasSummary() || nilPayload.HasExternalPurchaseToken() {
		t.Fatal("nil payload helpers must return false")
	}

	withData := &ResponseBodyV2DecodedPayload{Data: Data{BundleId: "com.acme.app"}}
	if !withData.HasData() || withData.HasSummary() || withData.HasExternalPurchaseToken() {
		t.Fatal("expected only HasData() true")
	}

	withSummary := &ResponseBodyV2DecodedPayload{}
	withSummary.Summary.RequestIdentifier = "req-1"
	if !withSummary.HasSummary() || withSummary.HasData() {
		t.Fatal("expected only HasSummary() true")
	}

	withToken := &ResponseBodyV2DecodedPayload{
		ExternalPurchaseToken: ExternalPurchaseToken{ExternalPurchaseId: "ext-1"},
	}
	if !withToken.HasExternalPurchaseToken() || withToken.HasData() || withToken.HasAppData() {
		t.Fatal("expected only HasExternalPurchaseToken() true")
	}

	if nilPayload.HasAppData() {
		t.Fatal("nil HasAppData must return false")
	}
}

func TestSignedPayload_AppDataAndJWSAppTransaction(t *testing.T) {
	tc := testchain.New(t)
	now := time.Now().UnixMilli()
	signedAppTx := tc.SignJWS(t, types.JWSAppTransactionDecodedPayload{
		AppAppleId:          999,
		AppTransactionId:    "apptx-1",
		BundleId:            "com.acme.app",
		ApplicationVersion:  "2.1.0",
		OriginalPlatform:    "iOS",
		ReceiptCreationDate: types.Timestamp(now),
		ReceiptType:         types.EnvironmentProduction,
	})
	notifRaw := tc.SignJWS(t, ResponseBodyV2DecodedPayload{
		NotificationType: types.NOTIFICATION_TYPE_RESCIND_CONSENT,
		NotificationUUID: "u-appdata-1",
		SignedDate:       types.Timestamp(now),
		Version:          "2.0",
		AppData: AppData{
			AppAppleId:               999,
			BundleId:                 "com.acme.app",
			Environment:              types.EnvironmentProduction,
			SignedAppTransactionInfo: types.JWSAppTransaction(signedAppTx),
		},
	})

	v := jws.NewVerifier(
		jws.WithRootCAs(tc.RootPool),
		jws.WithRequiredOIDs(jws.OIDAppleReceiptSigning),
	)
	notif, err := SignedPayload(notifRaw).DecodedPayloadWith(v)
	if err != nil {
		t.Fatalf("DecodedPayloadWith: %v", err)
	}
	if !notif.HasAppData() || notif.HasData() || notif.HasSummary() || notif.HasExternalPurchaseToken() {
		t.Fatalf("expected only HasAppData() true on RESCIND_CONSENT payload: %+v", notif)
	}
	appTx, err := notif.AppData.SignedAppTransactionInfo.DecryptWith(v)
	if err != nil {
		t.Fatalf("SignedAppTransactionInfo.DecryptWith: %v", err)
	}
	if appTx.AppTransactionId != "apptx-1" || appTx.OriginalPlatform != "iOS" {
		t.Fatalf("unexpected decoded AppTransaction: %+v", appTx)
	}
}
