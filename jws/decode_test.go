package jws

import (
	"crypto/x509"
	"encoding/asn1"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/godrealms/go-apple-sdk/v2/internal/testchain"
)

type tp struct {
	Foo string `json:"foo"`
	Bar int    `json:"bar"`
}

// newTestVerifier returns a Verifier configured to trust the
// chain's root and require the chain's stamped OID.
func newTestVerifier(tc *testchain.Chain) *Verifier {
	return NewVerifier(
		WithRootCAs(tc.RootPool),
		WithRequiredOIDs(OIDAppleReceiptSigning),
	)
}

// 1. Happy path
func TestVerifyAndDecode_Success(t *testing.T) {
	tc := testchain.New(t)
	raw := tc.SignJWS(t, tp{Foo: "hello", Bar: 42})
	out, err := VerifyAndDecode[tp](newTestVerifier(tc), raw)
	if err != nil {
		t.Fatalf("expected success, got %v", err)
	}
	if out.Foo != "hello" || out.Bar != 42 {
		t.Fatalf("decoded payload = %+v, want {hello 42}", out)
	}
}

// 2. Wrong root
func TestVerifyAndDecode_UnknownRoot(t *testing.T) {
	tc := testchain.New(t)
	raw := tc.SignJWS(t, tp{})
	v := NewVerifier(
		WithRootCAs(x509.NewCertPool()), // empty
		WithRequiredOIDs(OIDAppleReceiptSigning),
	)
	_, err := VerifyAndDecode[tp](v, raw)
	assertReason(t, err, ReasonChain)
}

// 3. Leaf expired (NotAfter in the past)
func TestVerifyAndDecode_LeafExpired(t *testing.T) {
	tc := testchain.New(t, testchain.WithLeafNotAfter(time.Now().Add(-time.Hour)))
	raw := tc.SignJWS(t, tp{})
	_, err := VerifyAndDecode[tp](newTestVerifier(tc), raw)
	assertReason(t, err, ReasonExpired)
}

// 4. Leaf not yet valid (NotBefore in the future)
func TestVerifyAndDecode_LeafNotYetValid(t *testing.T) {
	tc := testchain.New(t, testchain.WithLeafNotBefore(time.Now().Add(time.Hour)))
	raw := tc.SignJWS(t, tp{})
	_, err := VerifyAndDecode[tp](newTestVerifier(tc), raw)
	assertReason(t, err, ReasonExpired)
}

// 5. Leaf missing required OID
func TestVerifyAndDecode_MissingOID(t *testing.T) {
	tc := testchain.New(t, testchain.WithLeafOIDs(asn1.ObjectIdentifier{1, 2, 3, 4}))
	raw := tc.SignJWS(t, tp{})
	_, err := VerifyAndDecode[tp](newTestVerifier(tc), raw)
	assertReason(t, err, ReasonOID)
}

// 6. Tampered payload
func TestVerifyAndDecode_TamperedPayload(t *testing.T) {
	tc := testchain.New(t)
	raw := tc.SignJWS(t, tp{Foo: "x"})
	bits := strings.SplitN(raw, ".", 3)
	bits[1] = base64.RawURLEncoding.EncodeToString([]byte(`{"foo":"y"}`))
	tampered := strings.Join(bits, ".")
	_, err := VerifyAndDecode[tp](newTestVerifier(tc), tampered)
	assertReason(t, err, ReasonSignature)
}

// 7. Truncated signature
func TestVerifyAndDecode_TruncatedSignature(t *testing.T) {
	tc := testchain.New(t)
	raw := tc.SignJWS(t, tp{})
	bits := strings.SplitN(raw, ".", 3)
	sig, _ := base64.RawURLEncoding.DecodeString(bits[2])
	bits[2] = base64.RawURLEncoding.EncodeToString(sig[:60])
	mangled := strings.Join(bits, ".")
	_, err := VerifyAndDecode[tp](newTestVerifier(tc), mangled)
	assertReason(t, err, ReasonSignature)
}

// 8. alg != ES256
func TestVerifyAndDecode_WrongAlg(t *testing.T) {
	tc := testchain.New(t)
	raw := tc.SignJWS(t, tp{})
	bits := strings.SplitN(raw, ".", 3)
	hdr, _ := base64.RawURLEncoding.DecodeString(bits[0])
	var hh map[string]any
	_ = json.Unmarshal(hdr, &hh)
	hh["alg"] = "RS256"
	newHdr, _ := json.Marshal(hh)
	bits[0] = base64.RawURLEncoding.EncodeToString(newHdr)
	mangled := strings.Join(bits, ".")
	_, err := VerifyAndDecode[tp](newTestVerifier(tc), mangled)
	assertReason(t, err, ReasonStructure)
}

// 9. Wrong segment count
func TestVerifyAndDecode_TwoSegments(t *testing.T) {
	_, err := VerifyAndDecode[tp](NewVerifier(), "abc.def")
	assertReason(t, err, ReasonStructure)
}

// 10. Empty x5c
func TestVerifyAndDecode_EmptyX5c(t *testing.T) {
	hdr, _ := json.Marshal(Header{Alg: "ES256", X5c: X5c{}})
	payload, _ := json.Marshal(tp{})
	raw := base64.RawURLEncoding.EncodeToString(hdr) + "." +
		base64.RawURLEncoding.EncodeToString(payload) + "." +
		base64.RawURLEncoding.EncodeToString(make([]byte, 64))
	_, err := VerifyAndDecode[tp](NewVerifier(), raw)
	assertReason(t, err, ReasonStructure)
}

// 11. Bad base64 inside x5c
func TestVerifyAndDecode_BadX5cBase64(t *testing.T) {
	hdr, _ := json.Marshal(Header{Alg: "ES256", X5c: X5c{"!!!not-b64!!!"}})
	payload, _ := json.Marshal(tp{})
	raw := base64.RawURLEncoding.EncodeToString(hdr) + "." +
		base64.RawURLEncoding.EncodeToString(payload) + "." +
		base64.RawURLEncoding.EncodeToString(make([]byte, 64))
	_, err := VerifyAndDecode[tp](NewVerifier(), raw)
	assertReason(t, err, ReasonStructure)
}

// 12. Malformed JSON header
func TestVerifyAndDecode_MalformedHeaderJSON(t *testing.T) {
	mangled := base64.RawURLEncoding.EncodeToString([]byte("not json")) + ".aa.bb"
	_, err := VerifyAndDecode[tp](NewVerifier(), mangled)
	assertReason(t, err, ReasonStructure)
}

// 13. JSON payload that won't unmarshal into target type. The
// signature verifies (testchain signed over the bytes), but
// json.Unmarshal into *tp fails because "bar" is a string here.
func TestVerifyAndDecode_PayloadTypeMismatch(t *testing.T) {
	tc := testchain.New(t)
	raw := tc.SignJWS(t, map[string]any{
		"foo": "x",
		"bar": "not a number", // tp.Bar is int → unmarshal fails
	})
	_, err := VerifyAndDecode[tp](newTestVerifier(tc), raw)
	assertReason(t, err, ReasonStructure)
}

type historicalPayload struct {
	TxID       string `json:"txId"`
	SignedDate int64  `json:"signedDate"`
}

func TestVerifyAndDecode_HistoricalSignedDateAccepted(t *testing.T) {
	// Simulate a transaction signed 180 days ago by a leaf cert that expired 90 days ago.
	signedAt := time.Now().Add(-180 * 24 * time.Hour)
	tc := testchain.New(t,
		testchain.WithLeafNotBefore(signedAt.Add(-24*time.Hour)),
		testchain.WithLeafNotAfter(signedAt.Add(90*24*time.Hour)),
		testchain.WithLeafExtKeyUsages(x509.ExtKeyUsageCodeSigning),
	)
	raw := tc.SignJWS(t, historicalPayload{
		TxID:       "hist-tx-1",
		SignedDate: signedAt.UnixMilli(),
	})

	v := NewVerifier(
		WithRootCAs(tc.RootPool),
		WithRequiredOIDs(OIDAppleReceiptSigning),
		WithRequiredIntermediateOIDs(OIDAppleWWDRIntermediate),
	)
	out, err := VerifyAndDecode[historicalPayload](v, raw)
	if err != nil {
		t.Fatalf("expected historical JWS to pass at signedDate, got %v", err)
	}
	if out.TxID != "hist-tx-1" {
		t.Fatalf("txId = %q, want hist-tx-1", out.TxID)
	}

	// WithStrictClock(true) must reject the same historical JWS with ReasonExpired.
	strictV := NewVerifier(
		WithRootCAs(tc.RootPool),
		WithRequiredOIDs(OIDAppleReceiptSigning),
		WithStrictClock(true),
	)
	_, err = VerifyAndDecode[historicalPayload](strictV, raw)
	assertReason(t, err, ReasonExpired)
}

func TestVerifyAndDecode_HistoricalSignedDateOutsideCertWindowRejected(t *testing.T) {
	certStart := time.Now().Add(-180 * 24 * time.Hour)
	tc := testchain.New(t,
		testchain.WithLeafNotBefore(certStart),
		testchain.WithLeafNotAfter(certStart.Add(30*24*time.Hour)),
	)
	// signedDate is AFTER the leaf cert expired -> still ReasonExpired.
	raw := tc.SignJWS(t, historicalPayload{
		TxID:       "bad-hist",
		SignedDate: certStart.Add(60 * 24 * time.Hour).UnixMilli(),
	})
	_, err := VerifyAndDecode[historicalPayload](newTestVerifier(tc), raw)
	assertReason(t, err, ReasonExpired)
}

func TestVerifyAndDecode_MissingIntermediateOID(t *testing.T) {
	tc := testchain.New(t, testchain.WithIntermediateOIDs(asn1.ObjectIdentifier{1, 2, 3}))
	raw := tc.SignJWS(t, tp{Foo: "ok"})
	v := NewVerifier(
		WithRootCAs(tc.RootPool),
		WithRequiredOIDs(OIDAppleReceiptSigning),
		WithRequiredIntermediateOIDs(OIDAppleWWDRIntermediate),
	)
	_, err := VerifyAndDecode[tp](v, raw)
	assertReason(t, err, ReasonOID)
}

func TestVerifyAndDecode_FourSegmentsRejectedAsStructure(t *testing.T) {
	_, err := VerifyAndDecode[tp](NewVerifier(), "a.b.c.d")
	assertReason(t, err, ReasonStructure)
}

func TestVerifyAndDecode_NilVerifierRejected(t *testing.T) {
	_, err := VerifyAndDecode[tp](nil, "a.b.c")
	assertReason(t, err, ReasonStructure)
}

func TestVerifyAndDecode_EmptyRequiredOIDsDisablesLeafOIDCheck(t *testing.T) {
	tc := testchain.New(t, testchain.WithLeafOIDs())
	raw := tc.SignJWS(t, tp{Foo: "custom-leaf", Bar: 9})
	v := NewVerifier(
		WithRootCAs(tc.RootPool),
		WithRequiredOIDs(), // explicitly disable leaf OID enforcement
	)
	got, err := VerifyAndDecode[tp](v, raw)
	if err != nil {
		t.Fatalf("expected empty WithRequiredOIDs() to skip leaf OID check, got %v", err)
	}
	if got.Foo != "custom-leaf" || got.Bar != 9 {
		t.Fatalf("decoded payload = %+v", got)
	}
}

func TestVerifyAndDecode_ForgedExpiredCertReturnsReasonChain(t *testing.T) {
	trustedTC := testchain.New(t)

	// Attacker mints an independent untrusted certificate chain whose leaf has
	// already expired, and embeds a valid-looking signedDate inside that leaf's
	// historical validity window.
	forgedStart := time.Now().Add(-60 * 24 * time.Hour)
	attackerTC := testchain.New(t,
		testchain.WithLeafNotBefore(forgedStart),
		testchain.WithLeafNotAfter(forgedStart.Add(7*24*time.Hour)),
	)
	forgedJWS := attackerTC.SignJWS(t, historicalPayload{
		TxID:       "forged-tx",
		SignedDate: forgedStart.Add(24 * time.Hour).UnixMilli(),
	})

	// Must report ReasonChain (not ReasonExpired, and never succeed) in both
	// default and strict-clock modes.
	vDefault := NewVerifier(WithRootCAs(trustedTC.RootPool))
	_, err := VerifyAndDecode[historicalPayload](vDefault, forgedJWS)
	assertReason(t, err, ReasonChain)

	vStrict := NewVerifier(WithRootCAs(trustedTC.RootPool), WithStrictClock(true))
	_, err = VerifyAndDecode[historicalPayload](vStrict, forgedJWS)
	assertReason(t, err, ReasonChain)
}

func TestVerifyAndDecode_HistoricalExpiredCertMissingOIDReturnsReasonOID(t *testing.T) {
	signedAt := time.Now().Add(-90 * 24 * time.Hour)
	tc := testchain.New(t,
		testchain.WithLeafNotBefore(signedAt.Add(-24*time.Hour)),
		testchain.WithLeafNotAfter(signedAt.Add(30*24*time.Hour)),
		testchain.WithLeafOIDs(), // missing required Apple leaf OID
	)
	raw := tc.SignJWS(t, historicalPayload{
		TxID:       "missing-oid",
		SignedDate: signedAt.UnixMilli(),
	})
	v := NewVerifier(
		WithRootCAs(tc.RootPool),
		WithRequiredOIDs(OIDAppleReceiptSigning),
	)
	_, err := VerifyAndDecode[historicalPayload](v, raw)
	assertReason(t, err, ReasonOID)
}

func TestVerifyAndDecode_HistoricalReceiptCreationDateAccepted(t *testing.T) {
	createdAt := time.Now().Add(-120 * 24 * time.Hour)
	tc := testchain.New(t,
		testchain.WithLeafNotBefore(createdAt.Add(-24*time.Hour)),
		testchain.WithLeafNotAfter(createdAt.Add(30*24*time.Hour)),
	)
	type appTxPayload struct {
		AppAppleID          int64 `json:"appAppleId"`
		ReceiptCreationDate int64 `json:"receiptCreationDate"`
	}
	raw := tc.SignJWS(t, appTxPayload{
		AppAppleID:          42,
		ReceiptCreationDate: createdAt.UnixMilli(),
	})
	got, err := VerifyAndDecode[appTxPayload](newTestVerifier(tc), raw)
	if err != nil {
		t.Fatalf("expected receiptCreationDate historical JWS to pass, got %v", err)
	}
	if got.AppAppleID != 42 {
		t.Fatalf("AppAppleID = %d, want 42", got.AppAppleID)
	}
}

func TestVerifyAndDecode_ZeroValueVerifierAndNilRootPoolFailClosed(t *testing.T) {
	tc := testchain.New(t)
	raw := tc.SignJWS(t, tp{Foo: "x", Bar: 1})

	// 1. Zero-value &Verifier{} has clock == nil and roots == nil; must fail
	// closed with ReasonChain (never panicking and never loading OS roots).
	_, err := VerifyAndDecode[tp](&Verifier{}, raw)
	assertReason(t, err, ReasonChain)

	// 2. WithRootCAs(nil) must install an empty non-nil pool and fail closed.
	vNilPool := NewVerifier(WithRootCAs(nil), WithRequiredOIDs())
	if vNilPool.roots == nil {
		t.Fatal("WithRootCAs(nil) must not leave v.roots == nil")
	}
	_, err = VerifyAndDecode[tp](vNilPool, raw)
	assertReason(t, err, ReasonChain)
}

func TestVerifyAndDecode_RejectsCritHeaderExtension(t *testing.T) {
	tc := testchain.New(t)
	raw := tc.SignJWS(t, tp{Foo: "ok", Bar: 1})
	bits := strings.SplitN(raw, ".", 3)
	hdrBytes, _ := base64.RawURLEncoding.DecodeString(bits[0])

	for _, critVal := range []any{[]string{"b64"}, []string{}} {
		var hdrMap map[string]any
		_ = json.Unmarshal(hdrBytes, &hdrMap)
		hdrMap["crit"] = critVal
		newHdr, _ := json.Marshal(hdrMap)
		mangled := base64.RawURLEncoding.EncodeToString(newHdr) + "." + bits[1] + "." + bits[2]
		_, err := VerifyAndDecode[tp](newTestVerifier(tc), mangled)
		assertReason(t, err, ReasonStructure)
	}
}

func TestVerifyAndDecode_RejectsSignedNullPayloadAndNilVerificationError(t *testing.T) {
	tc := testchain.New(t)
	// Sign literal JSON null (`null`). VerifyAndDecode must reject it with
	// ReasonStructure instead of returning a zero-valued *tp with err == nil.
	rawNull := tc.SignJWS(t, nil)
	out, err := VerifyAndDecode[tp](newTestVerifier(tc), rawNull)
	if out != nil {
		t.Fatalf("expected nil output for signed null payload, got %+v", out)
	}
	assertReason(t, err, ReasonStructure)

	var nilVE *VerificationError
	if nilVE.Error() != "<nil>" || nilVE.Unwrap() != nil {
		t.Fatalf("nil VerificationError methods misbehaved: %q / %v", nilVE.Error(), nilVE.Unwrap())
	}
}
