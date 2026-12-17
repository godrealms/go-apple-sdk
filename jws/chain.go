package jws

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/sha256"
	"crypto/x509"
	"encoding/asn1"
	"errors"
	"math/big"
	"time"
)

// verifyChain runs RFC 5280 path validation on a JWS x5c chain.
//
// chain[0] must be the leaf; chain[1:] are intermediates (in any
// order — the pool deduplicates). roots is the trust anchor pool.
// now is the verification clock; passing time.Now() is normal,
// passing a fixed instant is for tests.
//
// Returns nil on success, or *VerificationError with one of:
//
//	ReasonExpired — when the chain is rejected for time-window
//	                reasons (NotBefore in the future, NotAfter in
//	                the past)
//	ReasonChain   — for any other path-validation failure (unknown
//	                authority, name mismatch, key usage, etc.)
func verifyChain(chain []*x509.Certificate, roots *x509.CertPool, now time.Time) error {
	_, err := verifyChainChains(chain, roots, now)
	return err
}

func verifyChainChains(chain []*x509.Certificate, roots *x509.CertPool, now time.Time) ([][]*x509.Certificate, error) {
	if len(chain) == 0 {
		return nil, &VerificationError{
			Reason: ReasonStructure,
			Cause:  errors.New("chain: empty"),
		}
	}
	// Never pass Roots == nil to x509.VerifyOptions: Go's crypto/x509 treats a
	// nil Roots pool as "load the host operating system's WebPKI root store".
	if roots == nil {
		return nil, &VerificationError{
			Reason: ReasonChain,
			Cause:  errors.New("chain: root CA pool is nil"),
		}
	}
	if chain[0].NotBefore.After(chain[0].NotAfter) {
		return nil, &VerificationError{
			Reason: ReasonChain,
			Cause:  errors.New("chain: leaf certificate has inverted validity window"),
		}
	}
	intermediates := x509.NewCertPool()
	for _, c := range chain[1:] {
		intermediates.AddCert(c)
	}
	// ExtKeyUsageAny is mandatory for non-TLS JWS signing certificates:
	// Go's crypto/x509 defaults an empty KeyUsages slice to
	// ExtKeyUsageServerAuth, which rejects signing certificates that
	// carry non-TLS Extended Key Usage extensions.
	verifiedChains, err := chain[0].Verify(x509.VerifyOptions{
		Roots:         roots,
		Intermediates: intermediates,
		CurrentTime:   now,
		KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageAny},
	})
	if err == nil {
		return verifiedChains, nil
	}
	// Map x509.CertificateInvalidError{Expired} to ReasonExpired only after
	// probing that the chain actually anchors to roots within the leaf's own
	// validity window. Probe chain[0].NotBefore first so extraneous unused
	// certificates in x5c cannot interfere with a valid primary chain.
	var invErr x509.CertificateInvalidError
	if errors.As(err, &invErr) && invErr.Reason == x509.Expired {
		candidates := []time.Time{chain[0].NotBefore}
		for _, c := range chain[1:] {
			if c.NotBefore.After(chain[0].NotBefore) && !c.NotBefore.After(chain[0].NotAfter) {
				candidates = append(candidates, c.NotBefore)
			}
		}
		var (
			probeChains [][]*x509.Certificate
			probeErr    error
		)
		for _, pt := range candidates {
			probeChains, probeErr = chain[0].Verify(x509.VerifyOptions{
				Roots:         roots,
				Intermediates: intermediates,
				CurrentTime:   pt,
				KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageAny},
			})
			if probeErr == nil {
				break
			}
			var probeInv x509.CertificateInvalidError
			if !errors.As(probeErr, &probeInv) || probeInv.Reason != x509.Expired {
				return nil, &VerificationError{Reason: ReasonChain, Cause: probeErr}
			}
		}
		if len(probeChains) == 0 {
			cause := probeErr
			if cause == nil {
				cause = err
			}
			return nil, &VerificationError{Reason: ReasonChain, Cause: cause}
		}
		return probeChains, &VerificationError{Reason: ReasonExpired, Cause: err}
	}
	return nil, &VerificationError{Reason: ReasonChain, Cause: err}
}

// matchIntermediateOID reports whether any verified path contains an
// intermediate CA certificate (between leaf vc[0] and root vc[len-1])
// carrying at least one of the required OIDs.
func matchIntermediateOID(verifiedChains [][]*x509.Certificate, required []asn1.ObjectIdentifier) bool {
	for _, vc := range verifiedChains {
		if len(vc) < 3 {
			continue
		}
		for _, inter := range vc[1 : len(vc)-1] {
			if matchOID(inter.Extensions, required) {
				return true
			}
		}
	}
	return false
}

// verifySignature verifies a JWS ES256 signature using the leaf
// cert's public key.
//
// sig must be exactly 64 bytes (IEEE P1363 raw r ‖ s, each 32
// bytes). The leaf's PublicKey must be *ecdsa.PublicKey on a
// P-256 curve. Any other shape fails with ReasonSignature.
func verifySignature(leaf *x509.Certificate, headerB64, payloadB64 string, sig []byte) error {
	if len(sig) != 64 {
		return &VerificationError{
			Reason: ReasonSignature,
			Cause:  errors.New("signature: expected 64 bytes (ES256 IEEE P1363)"),
		}
	}
	pub, ok := leaf.PublicKey.(*ecdsa.PublicKey)
	if !ok {
		return &VerificationError{
			Reason: ReasonSignature,
			Cause:  errors.New("signature: leaf public key is not ECDSA"),
		}
	}
	if pub.Curve != elliptic.P256() {
		return &VerificationError{
			Reason: ReasonSignature,
			Cause:  errors.New("signature: leaf ECDSA key is not on P-256 curve"),
		}
	}
	hash := sha256.Sum256([]byte(headerB64 + "." + payloadB64))
	r := new(big.Int).SetBytes(sig[:32])
	s := new(big.Int).SetBytes(sig[32:])
	if !ecdsa.Verify(pub, hash[:], r, s) {
		return &VerificationError{
			Reason: ReasonSignature,
			Cause:  errors.New("signature: ECDSA verify failed"),
		}
	}
	return nil
}
