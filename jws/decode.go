package jws

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// maxSignedDateSkew caps how far ahead of the verification clock a
// payload's signedDate may be when used as the effective time for
// historical certificate validation.
const maxSignedDateSkew = 5 * time.Minute

// VerifyAndDecode is the single verification entry point. It
// splits the JWS, validates the certificate chain, checks the leaf
// (and optional intermediate) OIDs, verifies the ES256 signature,
// and only then decodes the payload as *T. Any failure returns
// *VerificationError; see ReasonCode for the categories.
//
// For historical transactions and notifications whose short-lived
// signing certificate has since expired relative to v.clock(),
// VerifyAndDecode first verifies the ES256 signature and then
// re-validates the chain at the payload's signedDate instant
// (matching Apple's official SignedDataVerifier behavior), unless
// WithStrictClock(true) was configured.
//
// The signature is always verified BEFORE any payload bytes are
// JSON-decoded so we never run a JSON parser on unverified bytes.
func VerifyAndDecode[T any](v *Verifier, raw string) (*T, error) {
	if v == nil {
		return nil, &VerificationError{
			Reason: ReasonStructure,
			Cause:  errors.New("verifier is nil"),
		}
	}

	// 1. Split into exactly 3 segments.
	segments := strings.SplitN(raw, ".", 4)
	if len(segments) != 3 {
		return nil, &VerificationError{
			Reason: ReasonStructure,
			Cause:  fmt.Errorf("expected 3 JWS segments, got %d", len(segments)),
		}
	}
	headerB64, payloadB64, sigB64 := segments[0], segments[1], segments[2]

	// 2. Decode header; enforce alg=ES256.
	headerBytes, err := base64.RawURLEncoding.DecodeString(headerB64)
	if err != nil {
		return nil, &VerificationError{
			Reason: ReasonStructure,
			Cause:  fmt.Errorf("header base64: %w", err),
		}
	}
	var header Header
	if err := json.Unmarshal(headerBytes, &header); err != nil {
		return nil, &VerificationError{
			Reason: ReasonStructure,
			Cause:  fmt.Errorf("header json: %w", err),
		}
	}
	if header.Alg != "ES256" {
		return nil, &VerificationError{
			Reason: ReasonStructure,
			Cause:  fmt.Errorf("unsupported alg %q (only ES256)", header.Alg),
		}
	}
	if len(header.Crit) > 0 {
		return nil, &VerificationError{
			Reason: ReasonStructure,
			Cause:  errors.New("unsupported critical header extension (crit)"),
		}
	}

	// 3. Parse x5c chain.
	chain, err := header.X5c.Parse() // already returns *VerificationError
	if err != nil {
		return nil, err
	}

	// 4. Chain validation at current clock, with signedDate fallback for
	// historical JWS payloads when strictClock is false.
	clock := v.clock
	if clock == nil {
		clock = time.Now
	}
	now := clock()
	var (
		sigVerified  bool
		payloadBytes []byte
	)
	verifiedChains, err := verifyChainChains(chain, v.roots, now)
	if err != nil {
		var ve *VerificationError
		// Only enter the historical signedDate fallback when verifyChainChains
		// already proved the x5c chain anchors to v.roots (len(verifiedChains) > 0),
		// AND after OID + ES256 signature checks succeed. This guarantees
		// json.Unmarshal never runs on unauthenticated or untrusted bytes.
		if !v.strictClock && errors.As(err, &ve) && ve.Reason == ReasonExpired && len(verifiedChains) > 0 {
			if len(v.requiredOIDs) > 0 && !matchOID(chain[0].Extensions, v.requiredOIDs) {
				return nil, &VerificationError{
					Reason: ReasonOID,
					Cause:  errors.New("leaf cert carries none of the required OIDs"),
				}
			}
			if len(v.requiredIntermediateOIDs) > 0 && !matchIntermediateOID(verifiedChains, v.requiredIntermediateOIDs) {
				return nil, &VerificationError{
					Reason: ReasonOID,
					Cause:  errors.New("intermediate cert carries none of the required OIDs"),
				}
			}

			sig, sigErr := base64.RawURLEncoding.DecodeString(sigB64)
			if sigErr != nil {
				return nil, &VerificationError{
					Reason: ReasonSignature,
					Cause:  fmt.Errorf("signature base64: %w", sigErr),
				}
			}
			if sigErr := verifySignature(chain[0], headerB64, payloadB64, sig); sigErr != nil {
				return nil, sigErr
			}
			sigVerified = true

			payloadBytes, sigErr = base64.RawURLEncoding.DecodeString(payloadB64)
			if sigErr != nil {
				return nil, &VerificationError{
					Reason: ReasonStructure,
					Cause:  fmt.Errorf("payload base64: %w", sigErr),
				}
			}
			var meta struct {
				SignedDate          *int64 `json:"signedDate"`
				ReceiptCreationDate *int64 `json:"receiptCreationDate"`
			}
			if jsonErr := json.Unmarshal(payloadBytes, &meta); jsonErr == nil {
				ts := meta.SignedDate
				if ts == nil {
					ts = meta.ReceiptCreationDate
				}
				if ts != nil && *ts > 0 {
					signedAt := time.UnixMilli(*ts).UTC()
					if !signedAt.After(now.Add(maxSignedDateSkew)) {
						verifiedChains, err = verifyChainChains(chain, v.roots, signedAt)
					}
				}
			}
		}
		if err != nil {
			return nil, err
		}
	}

	// 5. OID checks (leaf and optional WWDR intermediate).
	if len(v.requiredOIDs) > 0 && !matchOID(chain[0].Extensions, v.requiredOIDs) {
		return nil, &VerificationError{
			Reason: ReasonOID,
			Cause:  errors.New("leaf cert carries none of the required OIDs"),
		}
	}
	if len(v.requiredIntermediateOIDs) > 0 && !matchIntermediateOID(verifiedChains, v.requiredIntermediateOIDs) {
		return nil, &VerificationError{
			Reason: ReasonOID,
			Cause:  errors.New("intermediate cert carries none of the required OIDs"),
		}
	}

	// 6. Signature verification — BEFORE payload JSON decode so we
	// never run a JSON parser on untrusted bytes.
	if !sigVerified {
		sig, err := base64.RawURLEncoding.DecodeString(sigB64)
		if err != nil {
			return nil, &VerificationError{
				Reason: ReasonSignature,
				Cause:  fmt.Errorf("signature base64: %w", err),
			}
		}
		if err := verifySignature(chain[0], headerB64, payloadB64, sig); err != nil {
			return nil, err
		}
	}

	// 7. Decode payload (only after signature passes).
	if payloadBytes == nil {
		payloadBytes, err = base64.RawURLEncoding.DecodeString(payloadB64)
		if err != nil {
			return nil, &VerificationError{
				Reason: ReasonStructure,
				Cause:  fmt.Errorf("payload base64: %w", err),
			}
		}
	}
	trimmedPayload := bytes.TrimSpace(payloadBytes)
	if len(trimmedPayload) == 0 || bytes.Equal(trimmedPayload, []byte("null")) {
		return nil, &VerificationError{
			Reason: ReasonStructure,
			Cause:  errors.New("payload json: empty or null payload"),
		}
	}
	out := new(T)
	if err := json.Unmarshal(payloadBytes, out); err != nil {
		return nil, &VerificationError{
			Reason: ReasonStructure,
			Cause:  fmt.Errorf("payload json: %w", err),
		}
	}
	return out, nil
}
