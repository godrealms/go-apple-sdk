package types

import "github.com/godrealms/go-apple-sdk/v2/jws"

// Currency is the three-letter ISO 4217 currency code for the price of the product.
type Currency string

// IsUpgraded indicates whether the customer upgraded to another subscription.
type IsUpgraded bool

// OfferDiscountType is the payment mode for subscription offers on an auto-renewable subscription.
type OfferDiscountType string

const (
	OfferDiscountTypeFreeTrial  OfferDiscountType = "FREE_TRIAL"
	OfferDiscountTypePayAsYouGo OfferDiscountType = "PAY_AS_YOU_GO"
	OfferDiscountTypePayUpFront OfferDiscountType = "PAY_UP_FRONT"
)

// OfferIdentifier is the string identifier of a subscription offer created in App Store Connect.
type OfferIdentifier string

// OfferType represents the type of subscription offer.
type OfferType int32

const (
	OfferTypeIntroductory          OfferType = 1
	OfferTypePromotional           OfferType = 2
	OfferTypeSubscriptionOfferCode OfferType = 3
	OfferTypeWinBack               OfferType = 4
)

// Price is the price, in milliunits, of the In-App Purchase recorded in the transaction.
type Price int64

// Quantity is the number of purchased consumable products.
type Quantity int32

// RevocationType describes the kind of refund or Family Sharing revocation applied to a transaction.
type RevocationType string

const (
	RevocationTypeRefundFull     RevocationType = "REFUND_FULL"
	RevocationTypeRefundProrated RevocationType = "REFUND_PRORATED"
	RevocationTypeFamilyRevoke   RevocationType = "FAMILY_REVOKE"
)

// RevocationReason is the reason for a refunded or revoked transaction.
type RevocationReason int32

const (
	RevocationReasonOther    RevocationReason = 0
	RevocationReasonAppIssue RevocationReason = 1
)

// Storefront is the three-letter code representing the App Store storefront country or region.
type Storefront string

// StorefrontId is an Apple-defined value uniquely identifying an App Store storefront.
type StorefrontId string

// TransactionReason indicates whether a purchase was customer-initiated or an automatic renewal.
type TransactionReason string

const (
	TransactionReasonPurchase TransactionReason = "PURCHASE"
	TransactionReasonRenewal  TransactionReason = "RENEWAL"
)

// TransactionType values reported in JWSTransactionDecodedPayload.Type.
const (
	TransactionTypeAutoRenewable = "Auto-Renewable Subscription"
	TransactionTypeNonConsumable = "Non-Consumable"
	TransactionTypeConsumable    = "Consumable"
	TransactionTypeNonRenewing   = "Non-Renewing Subscription"
)

type JWSTransactionDecodedPayload struct {
	// A UUID you create at the time of purchase that associates the transaction with a customer on your own service.
	// If your app doesn’t provide an appAccountToken, this string is empty. For more information, see appAccountToken(_:).
	AppAccountToken UUID `json:"appAccountToken"`

	// The unique identifier of the app download transaction.
	AppTransactionId string `json:"appTransactionId,omitempty"`

	// The bundle identifier of the app.
	BundleId BundleId `json:"bundleId"`

	// The three-letter ISO 4217 currency code associated with the price parameter. This value is present only if price is present.
	Currency Currency `json:"currency"`

	// The server environment, either sandbox or production.
	Environment Environment `json:"environment"`

	// The UNIX time, in milliseconds, that the subscription expires or renews.
	ExpiresDate Timestamp `json:"expiresDate"`

	// A string that describes whether the transaction was purchased by the customer, or is available to them through Family Sharing.
	InAppOwnershipType InAppOwnershipType `json:"inAppOwnershipType"`

	// A Boolean value that indicates whether the customer upgraded to another subscription.
	IsUpgraded IsUpgraded `json:"isUpgraded"`

	// The payment mode you configure for the subscription offer, such as Free Trial, Pay As You Go, or Pay Up Front.
	OfferDiscountType OfferDiscountType `json:"offerDiscountType"`

	// The identifier that contains the offer code or the promotional offer identifier.
	OfferIdentifier OfferIdentifier `json:"offerIdentifier"`

	// The duration of the offer, formatted as an ISO 8601 duration string.
	OfferPeriod string `json:"offerPeriod,omitempty"`

	// A value that represents the promotional offer type.
	OfferType OfferType `json:"offerType"`

	// The UNIX time, in milliseconds, that represents the purchase date of the original transaction identifier.
	OriginalPurchaseDate Timestamp `json:"originalPurchaseDate"`

	// The transaction identifier of the original purchase.
	OriginalTransactionId OriginalTransactionId `json:"originalTransactionId"`

	// An integer value that represents the price multiplied by 1000 of the in-app purchase or subscription offer
	// you configured in App Store AppStoreConnectAPI and that the system records at the time of the purchase. For more information,
	// see price. The currency parameter indicates the currency of this price.
	Price Price `json:"price"`

	// The unique identifier of the product.
	ProductId ProductId `json:"productId"`

	// The UNIX time, in milliseconds, that the App Store charged the customer’s account for a purchase, restored product,
	// subscription, or subscription renewal after a lapse.
	PurchaseDate Timestamp `json:"purchaseDate"`

	// The number of consumable products the customer purchased.
	Quantity Quantity `json:"quantity"`

	// The UNIX time, in milliseconds, that the App Store refunded the transaction or revoked it from Family Sharing.
	RevocationDate Timestamp `json:"revocationDate"`

	// The percentage, in milliunits (0–100000), of the transaction price refunded by the App Store.
	RevocationPercentage int32 `json:"revocationPercentage,omitempty"`

	// The reason that the App Store refunded the transaction or revoked it from Family Sharing.
	RevocationReason RevocationReason `json:"revocationReason"`

	// The type of refund or revocation that applies to the transaction (REFUND_FULL, REFUND_PRORATED, FAMILY_REVOKE).
	RevocationType RevocationType `json:"revocationType,omitempty"`

	// The UNIX time, in milliseconds, that the App Store signed the JSON Web Signature (JWS) data.
	SignedDate Timestamp `json:"signedDate"`

	// The three-letter code that represents the country or region associated with the App Store storefront for the purchase.
	Storefront Storefront `json:"storefront"`

	// An Apple-defined value that uniquely identifies the App Store storefront associated with the purchase.
	StorefrontId StorefrontId `json:"storefrontId"`

	// The identifier of the subscription group to which the subscription belongs.
	SubscriptionGroupIdentifier SubscriptionGroupIdentifier `json:"subscriptionGroupIdentifier"`

	// The unique identifier of the transaction.
	TransactionId TransactionId `json:"transactionId"`

	// The reason for the purchase transaction, which indicates whether it’s a customer’s purchase or a renewal for an auto-renewable subscription that the system initates.
	TransactionReason TransactionReason `json:"transactionReason"`

	// The type of the in-app purchase.
	Type string `json:"type"`

	// The unique identifier of subscription purchase events across devices, including subscription renewals.
	WebOrderLineItemId WebOrderLineItemId `json:"webOrderLineItemId"`
}

// JWSTransaction is the JWS-Compact-Serialized transaction Apple
// returns from App Store Server API endpoints. Decrypt verifies
// and decodes it using the package-default Verifier (Apple Root
// CA G3 + Apple receipt-signing OID required). To override the
// trust anchors (for tests or future Apple cert rotation), use
// DecryptWith with a custom *jws.Verifier.
type JWSTransaction string

// Decrypt verifies the JWS chain + signature and returns the
// decoded payload. Returns *jws.VerificationError on failure;
// inspect VerificationError.Reason to distinguish chain failure
// from OID mismatch from signature mismatch from malformed input.
func (j JWSTransaction) Decrypt() (*JWSTransactionDecodedPayload, error) {
	return jws.VerifyAndDecode[JWSTransactionDecodedPayload](jws.DefaultVerifier(), string(j))
}

// DecryptWith verifies using the supplied Verifier instead of the
// package default. Use this when you need a custom root CA pool
// (e.g. integration tests that mint their own chain).
func (j JWSTransaction) DecryptWith(v *jws.Verifier) (*JWSTransactionDecodedPayload, error) {
	return jws.VerifyAndDecode[JWSTransactionDecodedPayload](v, string(j))
}
