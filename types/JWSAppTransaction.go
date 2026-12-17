package types

import "github.com/godrealms/go-apple-sdk/v2/jws"

// JWSAppTransactionDecodedPayload models the decoded payload of an App Store
// signed app transaction (signedAppTransactionInfo).
type JWSAppTransactionDecodedPayload struct {
	// The unique identifier the App Store uses to identify the app.
	AppAppleId AppAppleId `json:"appAppleId"`

	// The unique identifier of the app download transaction.
	AppTransactionId string `json:"appTransactionId,omitempty"`

	// The app version that the app transaction applies to.
	ApplicationVersion string `json:"applicationVersion"`

	// The bundle identifier of the app.
	BundleId BundleId `json:"bundleId"`

	// The Base64-encoded device verification value for the app transaction.
	DeviceVerification string `json:"deviceVerification"`

	// The UUID used to compute the device verification value.
	DeviceVerificationNonce UUID `json:"deviceVerificationNonce"`

	// The app version that the user originally purchased from the App Store.
	OriginalApplicationVersion string `json:"originalApplicationVersion"`

	// The platform on which the customer originally purchased the app (iOS, macOS, tvOS, visionOS).
	OriginalPlatform string `json:"originalPlatform,omitempty"`

	// The date the user originally purchased the app from the App Store.
	OriginalPurchaseDate Timestamp `json:"originalPurchaseDate"`

	// The date the customer placed an order for the app before it was available for download.
	PreorderDate Timestamp `json:"preorderDate,omitempty"`

	// The date that the App Store signed the JWS app transaction.
	ReceiptCreationDate Timestamp `json:"receiptCreationDate"`

	// The server environment that signs the app transaction.
	ReceiptType Environment `json:"receiptType"`

	// The external version identifier of the app.
	VersionExternalIdentifier int64 `json:"versionExternalIdentifier"`
}

// JWSAppTransaction is a JWS-Compact-Serialized app transaction signed by Apple.
type JWSAppTransaction string

// Decrypt verifies the JWS certificate chain and ES256 signature using
// jws.DefaultVerifier and returns the decoded app transaction payload.
func (j JWSAppTransaction) Decrypt() (*JWSAppTransactionDecodedPayload, error) {
	return jws.VerifyAndDecode[JWSAppTransactionDecodedPayload](jws.DefaultVerifier(), string(j))
}

// DecryptWith verifies and decodes the app transaction using a custom *jws.Verifier.
func (j JWSAppTransaction) DecryptWith(v *jws.Verifier) (*JWSAppTransactionDecodedPayload, error) {
	return jws.VerifyAndDecode[JWSAppTransactionDecodedPayload](v, string(j))
}
