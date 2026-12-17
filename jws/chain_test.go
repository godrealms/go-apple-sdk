package jws

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/godrealms/go-apple-sdk/v2/internal/testchain"
)

// verifyChain tests

func TestVerifyChain_Success(t *testing.T) {
	tc := testchain.New(t)
	err := verifyChain(
		[]*x509.Certificate{tc.Leaf, tc.Intermediate, tc.Root},
		tc.RootPool,
		time.Now(),
	)
	if err != nil {
		t.Fatalf("expected nil, got %v", err)
	}
}

func TestVerifyChain_WrongRoot(t *testing.T) {
	tc := testchain.New(t)
	otherRoots := x509.NewCertPool() // empty
	err := verifyChain(
		[]*x509.Certificate{tc.Leaf, tc.Intermediate, tc.Root},
		otherRoots,
		time.Now(),
	)
	assertReason(t, err, ReasonChain)
}

func TestVerifyChain_LeafExpired(t *testing.T) {
	tc := testchain.New(t, testchain.WithLeafNotAfter(time.Now().Add(-time.Hour)))
	err := verifyChain(
		[]*x509.Certificate{tc.Leaf, tc.Intermediate, tc.Root},
		tc.RootPool,
		time.Now(),
	)
	assertReason(t, err, ReasonExpired)
}

func TestVerifyChain_LeafNotYetValid(t *testing.T) {
	tc := testchain.New(t, testchain.WithLeafNotBefore(time.Now().Add(time.Hour)))
	err := verifyChain(
		[]*x509.Certificate{tc.Leaf, tc.Intermediate, tc.Root},
		tc.RootPool,
		time.Now(),
	)
	assertReason(t, err, ReasonExpired)
}

func TestVerifyChain_EmptyChain(t *testing.T) {
	err := verifyChain(nil, x509.NewCertPool(), time.Now())
	assertReason(t, err, ReasonStructure)
}

// verifySignature tests

func TestVerifySignature_Success(t *testing.T) {
	tc := testchain.New(t)
	raw := tc.SignJWS(t, map[string]string{"hello": "world"})
	bits := strings.SplitN(raw, ".", 3)
	sig, err := base64.RawURLEncoding.DecodeString(bits[2])
	if err != nil {
		t.Fatalf("decode sig: %v", err)
	}
	if err := verifySignature(tc.Leaf, bits[0], bits[1], sig); err != nil {
		t.Fatalf("expected nil, got %v", err)
	}
}

func TestVerifySignature_TamperedSigningInput(t *testing.T) {
	tc := testchain.New(t)
	raw := tc.SignJWS(t, map[string]string{"hello": "world"})
	bits := strings.SplitN(raw, ".", 3)
	sig, _ := base64.RawURLEncoding.DecodeString(bits[2])
	// Substitute a different payloadB64 — same length, different content.
	otherPayload := base64.RawURLEncoding.EncodeToString([]byte(`{"hi":"x"}`))
	err := verifySignature(tc.Leaf, bits[0], otherPayload, sig)
	assertReason(t, err, ReasonSignature)
}

func TestVerifySignature_TruncatedSignature(t *testing.T) {
	tc := testchain.New(t)
	raw := tc.SignJWS(t, map[string]string{"hello": "world"})
	bits := strings.SplitN(raw, ".", 3)
	sig, _ := base64.RawURLEncoding.DecodeString(bits[2])
	err := verifySignature(tc.Leaf, bits[0], bits[1], sig[:60])
	assertReason(t, err, ReasonSignature)
}

func TestVerifySignature_NonECDSAKey(t *testing.T) {
	rsaKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("rsa keygen: %v", err)
	}
	cert := &x509.Certificate{PublicKey: &rsaKey.PublicKey}
	err = verifySignature(cert, "header", "payload", make([]byte, 64))
	assertReason(t, err, ReasonSignature)
}

func TestVerifySignature_WrongECDSACurve(t *testing.T) {
	p384Key, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatalf("p384 keygen: %v", err)
	}
	cert := &x509.Certificate{PublicKey: &p384Key.PublicKey}
	err = verifySignature(cert, "header", "payload", make([]byte, 64))
	assertReason(t, err, ReasonSignature)
}

func TestVerifyChain_NonServerAuthExtKeyUsageAllowed(t *testing.T) {
	tc := testchain.New(t, testchain.WithLeafExtKeyUsages(x509.ExtKeyUsageCodeSigning))
	err := verifyChain(
		[]*x509.Certificate{tc.Leaf, tc.Intermediate, tc.Root},
		tc.RootPool,
		time.Now(),
	)
	if err != nil {
		t.Fatalf("expected ExtKeyUsageCodeSigning leaf to pass with ExtKeyUsageAny, got %v", err)
	}
}

func TestVerifyChain_UntrustedDisjointExpiredChainReturnsReasonChain(t *testing.T) {
	trusted := testchain.New(t)
	now := time.Now()

	// Build an untrusted intermediate whose validity window [T-30d, T-20d]
	// does NOT overlap with its leaf's validity window [T-10d, T-5d].
	intKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	intTpl := &x509.Certificate{
		SerialNumber:          big.NewInt(100),
		Subject:               pkix.Name{CommonName: "untrusted disjoint intermediate"},
		NotBefore:             now.Add(-30 * 24 * time.Hour),
		NotAfter:              now.Add(-20 * 24 * time.Hour),
		IsCA:                  true,
		KeyUsage:              x509.KeyUsageCertSign,
		BasicConstraintsValid: true,
	}
	intDER, err := x509.CreateCertificate(rand.Reader, intTpl, intTpl, &intKey.PublicKey, intKey)
	if err != nil {
		t.Fatal(err)
	}
	inter, err := x509.ParseCertificate(intDER)
	if err != nil {
		t.Fatal(err)
	}

	leafKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	leafTpl := &x509.Certificate{
		SerialNumber: big.NewInt(101),
		Subject:      pkix.Name{CommonName: "untrusted disjoint leaf"},
		NotBefore:    now.Add(-10 * 24 * time.Hour),
		NotAfter:     now.Add(-5 * 24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
	}
	leafDER, err := x509.CreateCertificate(rand.Reader, leafTpl, inter, &leafKey.PublicKey, intKey)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(leafDER)
	if err != nil {
		t.Fatal(err)
	}

	// Because the chain never anchored to trusted.RootPool at any instant,
	// verifyChain must report ReasonChain rather than ReasonExpired.
	err = verifyChain([]*x509.Certificate{leaf, inter}, trusted.RootPool, now)
	assertReason(t, err, ReasonChain)
}
