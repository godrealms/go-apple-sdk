package AppStoreServer

import (
	"context"
	"errors"

	Apple "github.com/godrealms/go-apple-sdk/v2"
	"github.com/godrealms/go-apple-sdk/v2/jws"
	"github.com/godrealms/go-apple-sdk/v2/types"
)

type HistoryResponse struct {
	// The app’s identifier in the App Store.
	AppAppleId types.AppAppleId `json:"appAppleId"`
	// The bundle identifier of the app.
	BundleId types.BundleId `json:"bundleId"`
	// The server environment in which you’re making the request, whether sandbox or production.
	Environment types.Environment `json:"environment"`
	// A Boolean value that indicates whether the App Store has more transactions than it returns in this response.
	// If the value is true, use the revision token to request the next set of transactions.
	HasMore types.HasMore `json:"hasMore"`
	// A token you use in a query to request the next set of transactions from the endpoint.
	Revision types.Revision `json:"revision"`
	// An array of in-app purchase transactions for the customer, signed by Apple, in JSON Web Signature (JWS) format.
	SignedTransactions []types.JWSTransaction `json:"signedTransactions"`
}

// DecodeTransactions verifies and decodes every JWS in SignedTransactions using jws.DefaultVerifier.
func (r *HistoryResponse) DecodeTransactions() ([]*types.JWSTransactionDecodedPayload, error) {
	return r.DecodeTransactionsWith(jws.DefaultVerifier())
}

// DecodeTransactionsWith verifies and decodes every JWS in SignedTransactions using the supplied *jws.Verifier.
func (r *HistoryResponse) DecodeTransactionsWith(v *jws.Verifier) ([]*types.JWSTransactionDecodedPayload, error) {
	if r == nil {
		return nil, errors.New("HistoryResponse is nil")
	}
	return decodeJWSTransactions(r.SignedTransactions, v)
}

func decodeJWSTransactions(signed []types.JWSTransaction, v *jws.Verifier) ([]*types.JWSTransactionDecodedPayload, error) {
	out := make([]*types.JWSTransactionDecodedPayload, 0, len(signed))
	for _, item := range signed {
		decoded, err := item.DecryptWith(v)
		if err != nil {
			return nil, err
		}
		out = append(out, decoded)
	}
	return out, nil
}

// GetTransactionHistory Get a customer’s in-app purchase transaction history for your app.
func GetTransactionHistory(ctx context.Context, client *Apple.Client, transactionId string, queryParams ...map[string]any) (*HistoryResponse, error) {
	if client == nil {
		return nil, errors.New("GetTransactionHistory: client is nil")
	}
	if isBlankID(transactionId) {
		return nil, errors.New("GetTransactionHistory: transactionId is required")
	}
	result := new(HistoryResponse)
	params := Apple.RequestParams{
		Service: Apple.AppStoreServerClient,
		Ctx:     ctx,
		Method:  "GET",
		Path:    "/inApps/v2/history/{transactionId}",
		Result:  result,
		Headers: map[string]string{
			"Accept": "application/json",
		},
		PathParams: map[string]string{
			"transactionId": transactionId,
		},
	}

	if len(queryParams) > 0 {
		merged := make(map[string]any)
		for _, qp := range queryParams {
			for k, v := range qp {
				merged[k] = v
			}
		}
		if len(merged) > 0 {
			params.QueryParams = merged
		}
	}

	if err := client.Request(params); err != nil {
		return nil, err
	}
	return result, nil
}
