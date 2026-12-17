package AppStoreServer

import (
	"context"
	"errors"

	Apple "github.com/godrealms/go-apple-sdk/v2"
	"github.com/godrealms/go-apple-sdk/v2/jws"
	"github.com/godrealms/go-apple-sdk/v2/types"
)

type OrderLookupResponse struct {
	// The status that indicates whether the order ID is valid.
	Status types.OrderLookupStatus `json:"status"`
	// An array of in-app purchase transactions that are part of order, signed by Apple, in JSON Web Signature format.
	SignedTransactions []types.JWSTransaction `json:"signedTransactions"`
}

// DecodeTransactions verifies and decodes every JWS in SignedTransactions using jws.DefaultVerifier.
func (r *OrderLookupResponse) DecodeTransactions() ([]*types.JWSTransactionDecodedPayload, error) {
	return r.DecodeTransactionsWith(jws.DefaultVerifier())
}

// DecodeTransactionsWith verifies and decodes every JWS in SignedTransactions using the supplied *jws.Verifier.
func (r *OrderLookupResponse) DecodeTransactionsWith(v *jws.Verifier) ([]*types.JWSTransactionDecodedPayload, error) {
	if r == nil {
		return nil, errors.New("OrderLookupResponse is nil")
	}
	return decodeJWSTransactions(r.SignedTransactions, v)
}

// LookUpOrderID Get a customer’s in-app purchases from a receipt using the order ID.
func LookUpOrderID(ctx context.Context, client *Apple.Client, orderId string) (*OrderLookupResponse, error) {
	if client == nil {
		return nil, errors.New("LookUpOrderID: client is nil")
	}
	if isBlankID(orderId) {
		return nil, errors.New("LookUpOrderID: orderId is required")
	}
	result := new(OrderLookupResponse)
	params := Apple.RequestParams{
		Service: Apple.AppStoreServerClient,
		Ctx:     ctx,
		Method:  "GET",
		Path:    "/inApps/v1/lookup/{orderId}",
		Result:  result,
		Headers: map[string]string{
			"Accept": "application/json",
		},
		PathParams: map[string]string{
			"orderId": orderId,
		},
	}
	if err := client.Request(params); err != nil {
		return nil, err
	}
	return result, nil
}
