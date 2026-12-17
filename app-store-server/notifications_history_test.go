package AppStoreServer

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	Apple "github.com/godrealms/go-apple-sdk/v2"
	"github.com/godrealms/go-apple-sdk/v2/jws"
	"github.com/godrealms/go-apple-sdk/v2/types"
)

func testKeyPEM(t *testing.T) string {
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

// newServerTestClient returns an *Apple.Client whose App Store Server requests
// are redirected to an httptest server, so legacy endpoints can be tested
// without contacting Apple.
func newServerTestClient(t *testing.T, handler http.Handler) *Apple.Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return Apple.NewClient(false, "KID", "ISS", "BID", testKeyPEM(t),
		Apple.WithServiceBaseURL(Apple.AppStoreServerClient, srv.URL))
}

// TestGetNotificationHistory_DecodesFieldsAndUsesQueryToken guards the empty-
// shell bug: the response must decode into real fields, the paginationToken
// must travel as a query parameter, and the filter criteria in the body.
func TestGetNotificationHistory_DecodesFieldsAndUsesQueryToken(t *testing.T) {
	var gotToken string
	var gotBody []byte
	c := newServerTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotToken = r.URL.Query().Get("paginationToken")
		gotBody, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"paginationToken":"NEXT",
			"hasMore":true,
			"notificationHistory":[
				{"signedPayload":"eyJ","sendAttempts":[{"attemptDate":1700000000123,"sendAttemptResult":"SUCCESS"}]}
			]
		}`))
	}))

	req := NotificationHistoryRequest{
		StartDate:        1600000000000,
		EndDate:          1600000100000,
		NotificationType: "SUBSCRIBED",
	}
	resp, err := GetNotificationHistory(context.Background(), c, req, "TOKEN")
	if err != nil {
		t.Fatalf("GetNotificationHistory: %v", err)
	}
	if gotToken != "TOKEN" {
		t.Errorf("paginationToken must be a query param, got query=%q", gotToken)
	}
	if !bytes.Contains(gotBody, []byte("startDate")) {
		t.Errorf("request body must carry filter fields, got %s", gotBody)
	}
	if resp.PaginationToken != "NEXT" {
		t.Errorf("PaginationToken not decoded: %q", resp.PaginationToken)
	}
	if !bool(resp.HasMore) {
		t.Error("HasMore not decoded")
	}
	if len(resp.NotificationHistory) != 1 {
		t.Fatalf("notificationHistory not decoded: %#v", resp.NotificationHistory)
	}
	if resp.NotificationHistory[0].SignedPayload != "eyJ" {
		t.Error("signedPayload not decoded")
	}
	if len(resp.NotificationHistory[0].SendAttempts) != 1 {
		t.Error("sendAttempts not decoded")
	}
}

func TestNotificationDecodePayloadWith(t *testing.T) {
	// Build a minimal self-signed P-256 test certificate chain and custom Verifier.
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber:          big.NewInt(1),
		Subject:               pkix.Name{CommonName: "Test Apple Signer"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	certDER, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(certDER)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)

	hdrJSON, _ := json.Marshal(map[string]any{
		"alg": "ES256",
		"x5c": []string{base64.StdEncoding.EncodeToString(certDER)},
	})
	payloadJSON, _ := json.Marshal(map[string]any{
		"notificationType": "TEST",
		"notificationUUID": "uuid-test-123",
		"version":          "2.0",
		"signedDate":       now.UnixMilli(),
	})
	signingInput := base64.RawURLEncoding.EncodeToString(hdrJSON) + "." +
		base64.RawURLEncoding.EncodeToString(payloadJSON)
	digest := sha256.Sum256([]byte(signingInput))
	r, s, err := ecdsa.Sign(rand.Reader, key, digest[:])
	if err != nil {
		t.Fatal(err)
	}
	rawSig := make([]byte, 64)
	r.FillBytes(rawSig[:32])
	s.FillBytes(rawSig[32:])
	signedJWS := signingInput + "." + base64.RawURLEncoding.EncodeToString(rawSig)

	verifier := jws.NewVerifier(
		jws.WithRootCAs(pool),
		jws.WithRequiredOIDs(),
	)

	histItem := NotificationHistoryResponseItem{SignedPayload: signedJWS}
	decoded, err := histItem.DecodePayloadWith(verifier)
	if err != nil {
		t.Fatalf("NotificationHistoryResponseItem.DecodePayloadWith: %v", err)
	}
	if decoded.NotificationUUID != "uuid-test-123" {
		t.Errorf("NotificationUUID = %q, want uuid-test-123", decoded.NotificationUUID)
	}

	testResp := CheckTestNotificationResponse{SignedPayload: signedJWS}
	decodedTest, err := testResp.DecodePayloadWith(verifier)
	if err != nil {
		t.Fatalf("CheckTestNotificationResponse.DecodePayloadWith: %v", err)
	}
	if decodedTest.NotificationUUID != "uuid-test-123" {
		t.Errorf("NotificationUUID = %q, want uuid-test-123", decodedTest.NotificationUUID)
	}

	// Also verify batch & single transaction/renewal decode helpers across responses.
	signCustom := func(claims map[string]any) string {
		pJSON, _ := json.Marshal(claims)
		in := base64.RawURLEncoding.EncodeToString(hdrJSON) + "." +
			base64.RawURLEncoding.EncodeToString(pJSON)
		d := sha256.Sum256([]byte(in))
		rr, ss, signErr := ecdsa.Sign(rand.Reader, key, d[:])
		if signErr != nil {
			t.Fatal(signErr)
		}
		sig := make([]byte, 64)
		rr.FillBytes(sig[:32])
		ss.FillBytes(sig[32:])
		return in + "." + base64.RawURLEncoding.EncodeToString(sig)
	}
	txJWS := types.JWSTransaction(signCustom(map[string]any{
		"transactionId": "tx-900",
		"productId":     "com.acme.pro",
		"signedDate":    now.UnixMilli(),
	}))
	renJWS := types.JWSRenewalInfo(signCustom(map[string]any{
		"originalTransactionId": "orig-900",
		"autoRenewProductId":    "com.acme.pro",
		"autoRenewStatus":       1,
		"signedDate":            now.UnixMilli(),
	}))

	txResp := &TransactionInfoResponse{SignedTransactionInfo: txJWS}
	if tx, decErr := txResp.DecodeTransactionWith(verifier); decErr != nil || tx.TransactionId != "tx-900" {
		t.Fatalf("TransactionInfoResponse.DecodeTransactionWith: tx=%+v err=%v", tx, decErr)
	}
	histResp := &HistoryResponse{SignedTransactions: []types.JWSTransaction{txJWS}}
	if txs, decErr := histResp.DecodeTransactionsWith(verifier); decErr != nil || len(txs) != 1 || txs[0].TransactionId != "tx-900" {
		t.Fatalf("HistoryResponse.DecodeTransactionsWith: txs=%+v err=%v", txs, decErr)
	}
	refResp := &RefundHistoryResponse{SignedTransactions: []types.JWSTransaction{txJWS}}
	if txs, decErr := refResp.DecodeTransactionsWith(verifier); decErr != nil || len(txs) != 1 {
		t.Fatalf("RefundHistoryResponse.DecodeTransactionsWith: err=%v", decErr)
	}
	ordResp := &OrderLookupResponse{SignedTransactions: []types.JWSTransaction{txJWS}}
	if txs, decErr := ordResp.DecodeTransactionsWith(verifier); decErr != nil || len(txs) != 1 {
		t.Fatalf("OrderLookupResponse.DecodeTransactionsWith: err=%v", decErr)
	}
	lastItem := LastTransactionsItem{SignedTransactionInfo: txJWS, SignedRenewalInfo: renJWS}
	if tx, decErr := lastItem.DecodeTransactionWith(verifier); decErr != nil || tx.TransactionId != "tx-900" {
		t.Fatalf("LastTransactionsItem.DecodeTransactionWith: err=%v", decErr)
	}
	if ren, decErr := lastItem.DecodeRenewalInfoWith(verifier); decErr != nil || ren.OriginalTransactionId != "orig-900" {
		t.Fatalf("LastTransactionsItem.DecodeRenewalInfoWith: err=%v", decErr)
	}
}
