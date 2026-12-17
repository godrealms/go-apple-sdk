package types

import "github.com/godrealms/go-apple-sdk/v2/jws"

// AutoRenewProductId is the identifier of the product that renews at the next billing period.
type AutoRenewProductId string

// AutoRenewStatus is the renewal status for an auto-renewable subscription.
type AutoRenewStatus int32

const (
	AutoRenewStatusOff AutoRenewStatus = 0
	AutoRenewStatusOn  AutoRenewStatus = 1
)

// EligibleWinBackOfferIds is an array of win-back offer identifiers that a customer is eligible to redeem.
type EligibleWinBackOfferIds []OfferIdentifier

// ExpirationIntent is the reason an auto-renewable subscription expired.
type ExpirationIntent int32

const (
	ExpirationIntentCustomerCancelled         ExpirationIntent = 1
	ExpirationIntentBillingError              ExpirationIntent = 2
	ExpirationIntentPriceIncreaseNotConsented ExpirationIntent = 3
	ExpirationIntentProductUnavailable        ExpirationIntent = 4
	ExpirationIntentOther                     ExpirationIntent = 5
)

// IsInBillingRetryPeriod indicates whether the App Store is attempting to automatically renew an expired subscription.
type IsInBillingRetryPeriod bool

// PriceIncreaseStatus indicates whether an auto-renewable subscription is subject to a price increase.
type PriceIncreaseStatus int32

const (
	PriceIncreaseStatusNoResponse          PriceIncreaseStatus = 0
	PriceIncreaseStatusConsentedOrNotified PriceIncreaseStatus = 1
)

// RenewalPrice is the renewal price, in milliunits, of the auto-renewable subscription that renews at the next billing period.
type RenewalPrice int64

// JWSRenewalInfoDecodedPayload A decoded payload containing subscription renewal information for an auto-renewable subscription.
type JWSRenewalInfoDecodedPayload struct {
	// A UUID created at purchase time associating the subscription with a customer account.
	AppAccountToken UUID `json:"appAccountToken,omitempty"`

	// The unique identifier of the app download transaction.
	AppTransactionId string `json:"appTransactionId,omitempty"`

	// The identifier of the product that renews at the next billing period.
	AutoRenewProductId AutoRenewProductId `json:"autoRenewProductId"`

	// The renewal status of the auto-renewable subscription.
	AutoRenewStatus AutoRenewStatus `json:"autoRenewStatus"`

	// The currency code for the renewalPrice of the subscription.
	Currency Currency `json:"currency"`

	// The list of win-back offer IDs that the customer is eligible for.
	EligibleWinBackOfferIds EligibleWinBackOfferIds `json:"eligibleWinBackOfferIds"`

	// The server environment, either sandbox or production.
	Environment Environment `json:"environment"`

	// The reason the subscription expired.
	ExpirationIntent ExpirationIntent `json:"expirationIntent"`

	// The time when the Billing Grace Period for subscription renewals expires.
	GracePeriodExpiresDate Timestamp `json:"gracePeriodExpiresDate"`

	// A Boolean value that indicates whether the App Store is attempting to automatically renew the expired subscription.
	IsInBillingRetryPeriod IsInBillingRetryPeriod `json:"isInBillingRetryPeriod"`

	// The payment mode of the discount offer.
	OfferDiscountType OfferDiscountType `json:"offerDiscountType"`

	// The offer code or the promotional offer identifier.
	OfferIdentifier OfferIdentifier `json:"offerIdentifier"`

	// The duration of the offer, formatted as an ISO 8601 duration string.
	OfferPeriod string `json:"offerPeriod,omitempty"`

	// The type of subscription offer.
	OfferType OfferType `json:"offerType"`

	// The transaction identifier of the original purchase associated with this transaction.
	OriginalTransactionId OriginalTransactionId `json:"originalTransactionId"`

	// The status that indicates whether the auto-renewable subscription is subject to a price increase.
	PriceIncreaseStatus PriceIncreaseStatus `json:"priceIncreaseStatus"`

	// The product identifier of the In-App Purchase.
	ProductId ProductId `json:"productId"`

	// The earliest start date of the auto-renewable subscription in a series of subscription purchases that ignores all lapses of paid service that are 60 days or fewer.
	RecentSubscriptionStartDate Timestamp `json:"recentSubscriptionStartDate"`

	// The UNIX time, in milliseconds, when the most recent auto-renewable subscription purchase expires.
	RenewalDate Timestamp `json:"renewalDate"`

	// The renewal price, in milliunits, of the auto-renewable subscription that renews at the next billing period.
	RenewalPrice RenewalPrice `json:"renewalPrice"`

	// The UNIX time, in milliseconds, that the App Store signed the JSON Web Signature (JWS) data.
	SignedDate Timestamp `json:"signedDate"`
}

// JWSRenewalInfo is JWS-encoded subscription renewal info from
// Apple. Decrypt verifies + decodes using DefaultVerifier; use
// DecryptWith for custom trust anchors.
type JWSRenewalInfo string

// Decrypt verifies the JWS chain + signature and returns the
// decoded payload. Returns *jws.VerificationError on failure.
func (j JWSRenewalInfo) Decrypt() (*JWSRenewalInfoDecodedPayload, error) {
	return jws.VerifyAndDecode[JWSRenewalInfoDecodedPayload](jws.DefaultVerifier(), string(j))
}

// DecryptWith verifies using the supplied Verifier.
func (j JWSRenewalInfo) DecryptWith(v *jws.Verifier) (*JWSRenewalInfoDecodedPayload, error) {
	return jws.VerifyAndDecode[JWSRenewalInfoDecodedPayload](v, string(j))
}
