package AppStoreServer

import (
	"context"
	"errors"

	Apple "github.com/godrealms/go-apple-sdk/v2"
	"github.com/godrealms/go-apple-sdk/v2/types"
)

// ExtendRenewalDateRequest The request body that contains subscription-renewal-extension data for an individual subscription.
type ExtendRenewalDateRequest struct {
	// Required. The number of days to extend the subscription renewal date.
	// Maximum: 90
	ExtendByDays types.ExtendByDays `json:"extendByDays"`
	// Required. The reason code for the subscription date extension.
	ExtendReasonCode types.ExtendReasonCode `json:"extendReasonCode"`
	// Required. A string that contains a value you provide to uniquely identify this renewal-date extension request.
	// Maximum length: 128
	RequestIdentifier types.RequestIdentifier `json:"requestIdentifier"`
}

// ExtendRenewalDateResponse A response that indicates whether an individual renewal-date extension succeeded, and related details.
type ExtendRenewalDateResponse struct {
	// The new subscription expiration date of a successful subscription-renewal-date extension.
	EffectiveDate types.EffectiveDate `json:"effectiveDate"`

	// The original transaction identifier of the subscription that experienced a service interruption.
	OriginalTransactionId types.OriginalTransactionId `json:"originalTransactionId"`

	// A Boolean value that indicates whether the subscription-renewal-date extension succeeded.
	Success types.Success `json:"success"`

	// A unique ID that identifies subscription-purchase events, including subscription renewals, across devices.
	WebOrderLineItemId types.WebOrderLineItemId `json:"webOrderLineItemId"`
}

// MassExtendRenewalDateRequest The request body that contains subscription-renewal-extension data to apply for all eligible active subscribers.
type MassExtendRenewalDateRequest struct {
	// Required. A string that contains a one-time UUID value you provide to identify this subscription-renewal-date extension request.
	// Maximum length: 128
	RequestIdentifier types.RequestIdentifier `json:"requestIdentifier"`
	// Required. The number of days to extend the subscription renewal date.
	// Maximum: 90
	ExtendByDays types.ExtendByDays `json:"extendByDays"`
	// Required. The reason code for the subscription-renewal-date extension.
	ExtendReasonCode types.ExtendReasonCode `json:"extendReasonCode"`
	// Required. The product identifier of the auto-renewable subscription that you’re requesting the renewal-date extension for.
	ProductId types.ProductId `json:"productId"`
	// A list of storefront country codes you provide to limit the storefronts that are eligible to receive the subscription-renewal-date extension.
	// Omit this list to request the subscription-renewal-date extension in all storefronts.
	StorefrontCountryCodes types.StorefrontCountryCodes `json:"storefrontCountryCodes,omitempty"`
}

// MassExtendRenewalDateResponse A response that indicates the server successfully received the subscription-renewal-date extension request.
type MassExtendRenewalDateResponse struct {
	// A string that contains the UUID that identifies the subscription-renewal-date extension request.
	// Maximum length: 128
	RequestIdentifier types.RequestIdentifier `json:"requestIdentifier"`
}

// MassExtendRenewalDateStatusResponse A response that indicates the current status of a request to extend the subscription renewal date to all eligible subscribers.
type MassExtendRenewalDateStatusResponse struct {
	// The UUID that represents your request for a subscription-renewal-date extension.
	// Maximum length: 128
	RequestIdentifier types.RequestIdentifier `json:"requestIdentifier"`

	// A Boolean value that’s TRUE to indicate that the App Store completed your request to extend a subscription renewal date for all eligible subscribers.
	// The value is FALSE if the request is in progress.
	Complete types.Complete `json:"complete"`

	// The date that the App Store completes the request.
	// Appears only if complete is TRUE.
	CompleteDate types.Timestamp `json:"completeDate"`

	// The final count of subscribers that fail to receive a subscription-renewal-date extension.
	// Appears only if complete is TRUE.
	FailedCount types.FailedCount `json:"failedCount"`

	// The final count of subscribers that successfully receive a subscription-renewal-date extension.
	// Appears only if complete is TRUE.
	SucceededCount types.SucceededCount `json:"succeededCount"`
}

// ExtendSubscriptionRenewalDate Extends the renewal date of a customer’s active subscription using the original transaction identifier.
func ExtendSubscriptionRenewalDate(ctx context.Context, client *Apple.Client, originalTransactionId string, body *ExtendRenewalDateRequest) (*ExtendRenewalDateResponse, error) {
	if client == nil {
		return nil, errors.New("ExtendSubscriptionRenewalDate: client is nil")
	}
	if isBlankID(originalTransactionId) {
		return nil, errors.New("ExtendSubscriptionRenewalDate: originalTransactionId is required")
	}
	if body == nil {
		return nil, errors.New("ExtendSubscriptionRenewalDate: body is required")
	}
	result := new(ExtendRenewalDateResponse)
	params := Apple.RequestParams{
		Service: Apple.AppStoreServerClient,
		Ctx:     ctx,
		Method:  "PUT",
		Path:    "/inApps/v1/subscriptions/extend/{originalTransactionId}",
		Result:  result,
		Body:    body,
		Headers: map[string]string{
			"Content-Type": "application/json",
			"Accept":       "application/json",
		},
		PathParams: map[string]string{
			"originalTransactionId": originalTransactionId,
		},
	}
	if err := client.Request(params); err != nil {
		return nil, err
	}
	return result, nil
}

// ExtendSubscriptionRenewalDatesForAllActiveSubscribers Uses a subscription’s product identifier to extend the renewal date for all of its eligible active subscribers.
func ExtendSubscriptionRenewalDatesForAllActiveSubscribers(ctx context.Context, client *Apple.Client, body *MassExtendRenewalDateRequest) (*MassExtendRenewalDateResponse, error) {
	if client == nil {
		return nil, errors.New("ExtendSubscriptionRenewalDatesForAllActiveSubscribers: client is nil")
	}
	if body == nil {
		return nil, errors.New("ExtendSubscriptionRenewalDatesForAllActiveSubscribers: body is required")
	}
	result := new(MassExtendRenewalDateResponse)
	params := Apple.RequestParams{
		Service: Apple.AppStoreServerClient,
		Ctx:     ctx,
		Method:  "POST",
		Path:    "/inApps/v1/subscriptions/extend/mass",
		Result:  result,
		Body:    body,
		Headers: map[string]string{
			"Content-Type": "application/json",
			"Accept":       "application/json",
		},
	}
	if err := client.Request(params); err != nil {
		return nil, err
	}
	return result, nil
}

// GetStatusOfSubscriptionRenewalDateExtensions Checks whether a renewal date extension request completed, and provides the final count of successful or failed extensions.
//
// Per Apple's documentation this endpoint is GET, not PUT — the
// previous PUT was a transcription error and would have produced
// a 405 Method Not Allowed from Apple if anyone had ever called it.
func GetStatusOfSubscriptionRenewalDateExtensions(ctx context.Context, client *Apple.Client, productId string, requestIdentifier string) (*MassExtendRenewalDateStatusResponse, error) {
	if client == nil {
		return nil, errors.New("GetStatusOfSubscriptionRenewalDateExtensions: client is nil")
	}
	if isBlankID(productId) || isBlankID(requestIdentifier) {
		return nil, errors.New("GetStatusOfSubscriptionRenewalDateExtensions: productId and requestIdentifier are required")
	}
	result := new(MassExtendRenewalDateStatusResponse)
	params := Apple.RequestParams{
		Service: Apple.AppStoreServerClient,
		Ctx:     ctx,
		Method:  "GET",
		Path:    "/inApps/v1/subscriptions/extend/mass/{productId}/{requestIdentifier}",
		Result:  result,
		Headers: map[string]string{
			"Accept": "application/json",
		},
		PathParams: map[string]string{
			"productId":         productId,
			"requestIdentifier": requestIdentifier,
		},
	}
	if err := client.Request(params); err != nil {
		return nil, err
	}
	return result, nil
}
