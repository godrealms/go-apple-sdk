package jws

import (
	"crypto/x509"
	"encoding/asn1"
	"time"
)

// Verifier holds the trust anchors, required OIDs, and clock used
// by VerifyAndDecode. Construct with NewVerifier or grab the
// process-wide DefaultVerifier.
//
// Once constructed, a Verifier is safe for concurrent use by
// multiple goroutines. Its fields are not modified after
// construction.
type Verifier struct {
	roots                    *x509.CertPool
	requiredOIDs             []asn1.ObjectIdentifier
	requiredIntermediateOIDs []asn1.ObjectIdentifier
	clock                    func() time.Time
	strictClock              bool
}

// Option mutates a Verifier during NewVerifier.
type Option func(*Verifier)

// NewVerifier builds a Verifier. With no options it uses package
// defaults: an empty roots pool (callers MUST supply roots via
// WithRootCAs or use DefaultVerifier), DefaultRequiredOIDs as the
// required OID list, and time.Now as the clock.
//
// For production code, prefer DefaultVerifier(), which embeds
// Apple Root CA G3 automatically.
func NewVerifier(opts ...Option) *Verifier {
	v := &Verifier{
		roots:        x509.NewCertPool(),
		requiredOIDs: append([]asn1.ObjectIdentifier(nil), DefaultRequiredOIDs...),
		clock:        time.Now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(v)
		}
	}
	return v
}

// WithRootCAs replaces the trust anchor pool. The Verifier takes
// the pool as-is; do not mutate it after construction. Passing nil
// installs an empty pool (fail-closed) so Go's crypto/x509 never
// falls back to the host OS WebPKI trust store.
func WithRootCAs(pool *x509.CertPool) Option {
	return func(v *Verifier) {
		if pool == nil {
			v.roots = x509.NewCertPool()
			return
		}
		v.roots = pool
	}
}

// WithRequiredOIDs replaces the required OID list. A leaf cert
// passes if it carries ANY of the listed OIDs (logical OR).
func WithRequiredOIDs(oids ...asn1.ObjectIdentifier) Option {
	return func(v *Verifier) {
		v.requiredOIDs = append([]asn1.ObjectIdentifier(nil), oids...)
	}
}

// WithRequiredIntermediateOIDs requires at least one intermediate CA
// certificate in the verified chain to carry ANY of the listed OIDs
// (logical OR). DefaultVerifier sets OIDAppleWWDRIntermediate here to
// match Apple's official app-store-server-library.
func WithRequiredIntermediateOIDs(oids ...asn1.ObjectIdentifier) Option {
	return func(v *Verifier) {
		v.requiredIntermediateOIDs = append([]asn1.ObjectIdentifier(nil), oids...)
	}
}

// WithClock replaces the verification clock. Tests use this to
// exercise expired / not-yet-valid certificate paths
// deterministically; production code should not call it.
func WithClock(now func() time.Time) Option {
	return func(v *Verifier) {
		if now != nil {
			v.clock = now
		}
	}
}

// WithStrictClock disables falling back to the JWS payload's signedDate
// when a certificate has expired relative to the verification clock.
// By default (strict=false), historical transactions and notifications
// carrying a signedDate timestamp are validated at their signing instant
// (matching Apple's offline SignedDataVerifier behavior).
func WithStrictClock(strict bool) Option {
	return func(v *Verifier) { v.strictClock = strict }
}
