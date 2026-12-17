package AppStoreServer

import (
	"context"
	"errors"
	"strconv"

	Apple "github.com/godrealms/go-apple-sdk/v2"
	"github.com/godrealms/go-apple-sdk/v2/jws"
	"github.com/godrealms/go-apple-sdk/v2/types"
)

// LastTransactionsItem
// The most recent App Store-signed transaction information and App Store-signed renewal information for an auto-renewable subscription.
type LastTransactionsItem struct {
	// The original transaction identifier of the auto-renewable subscription.
	OriginalTransactionId types.OriginalTransactionId `json:"originalTransactionId"`
	// The status of the auto-renewable subscription.
	Status types.Status `json:"status"`
	// The subscription renewal information signed by the App Store, in JSON Web Signature (JWS) format.
	SignedRenewalInfo types.JWSRenewalInfo `json:"signedRenewalInfo"`
	// The transaction information signed by the App Store, in JWS format.
	SignedTransactionInfo types.JWSTransaction `json:"signedTransactionInfo"`
}

// DecodeTransaction verifies and decodes SignedTransactionInfo using jws.DefaultVerifier.
func (item LastTransactionsItem) DecodeTransaction() (*types.JWSTransactionDecodedPayload, error) {
	return item.SignedTransactionInfo.Decrypt()
}

// DecodeTransactionWith verifies and decodes SignedTransactionInfo using the supplied *jws.Verifier.
func (item LastTransactionsItem) DecodeTransactionWith(v *jws.Verifier) (*types.JWSTransactionDecodedPayload, error) {
	return item.SignedTransactionInfo.DecryptWith(v)
}

// DecodeRenewalInfo verifies and decodes SignedRenewalInfo using jws.DefaultVerifier.
func (item LastTransactionsItem) DecodeRenewalInfo() (*types.JWSRenewalInfoDecodedPayload, error) {
	return item.SignedRenewalInfo.Decrypt()
}

// DecodeRenewalInfoWith verifies and decodes SignedRenewalInfo using the supplied *jws.Verifier.
func (item LastTransactionsItem) DecodeRenewalInfoWith(v *jws.Verifier) (*types.JWSRenewalInfoDecodedPayload, error) {
	return item.SignedRenewalInfo.DecryptWith(v)
}

// SubscriptionGroupIdentifierItem
// Information for auto-renewable subscriptions,
// including signed transaction information and signed renewal information,
// for one subscription group.
type SubscriptionGroupIdentifierItem struct {
	// The subscription group identifier of the auto-renewable subscriptions in the lastTransactions array.
	SubscriptionGroupIdentifier types.SubscriptionGroupIdentifier `json:"subscriptionGroupIdentifier"`
	// An array of the most recent App Store-signed transaction information and App Store-signed renewal
	// information for all auto-renewable subscriptions in the subscription group.
	LastTransactions []LastTransactionsItem `json:"lastTransactions"`
}

// StatusResponse
// A response that contains status information for all of a customer’s auto-renewable subscriptions in your app.
type StatusResponse struct {
	// An array of information for auto-renewable subscriptions, including App Store-signed transaction information and App Store-signed renewal information.
	Data []SubscriptionGroupIdentifierItem `json:"data"`
	// The server environment, sandbox or production, in which the App Store generated the response.
	Environment types.Environment `json:"environment"`
	// Your app’s App Store identifier.
	AppAppleId types.AppAppleId `json:"appAppleId"`
	// Your app’s bundle identifier.
	BundleId types.BundleId `json:"bundleId"`
}

// GetAllSubscriptionStatuses gets the statuses for all of a customer's
// auto-renewable subscriptions in your app. Optional statuses filter the
// returned items by subscription state (e.g. types.StatusActive).
func GetAllSubscriptionStatuses(ctx context.Context, client *Apple.Client, transactionId string, statuses ...types.Status) (*StatusResponse, error) {
	if client == nil {
		return nil, errors.New("GetAllSubscriptionStatuses: client is nil")
	}
	if isBlankID(transactionId) {
		return nil, errors.New("GetAllSubscriptionStatuses: transactionId is required")
	}
	result := new(StatusResponse)
	var query map[string]any
	if len(statuses) > 0 {
		vals := make([]string, 0, len(statuses))
		for _, st := range statuses {
			vals = append(vals, strconv.FormatInt(int64(st), 10))
		}
		query = map[string]any{"status": vals}
	}
	params := Apple.RequestParams{
		Service:     Apple.AppStoreServerClient,
		Ctx:         ctx,
		Method:      "GET",
		Path:        "/inApps/v1/subscriptions/{transactionId}",
		Result:      result,
		QueryParams: query,
		Headers: map[string]string{
			"Accept": "application/json",
		},
		PathParams: map[string]string{
			"transactionId": transactionId,
		},
	}
	if err := client.Request(params); err != nil {
		return nil, err
	}
	return result, nil
}
