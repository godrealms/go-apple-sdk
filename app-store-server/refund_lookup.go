package AppStoreServer

import (
	"context"
	"errors"

	Apple "github.com/godrealms/go-apple-sdk/v2"
	"github.com/godrealms/go-apple-sdk/v2/jws"
	"github.com/godrealms/go-apple-sdk/v2/types"
)

// RefundHistoryResponse A response that contains an array of signed JSON Web Signature (JWS) refunded transactions,
// and paging information.
type RefundHistoryResponse struct {
	// A Boolean value that indicates whether the App Store has more transactions than it returns in signedTransactions.
	// If the value is true, use the revision token to request the next set of transactions by calling Get Refund History.
	HasMore types.HasMore `json:"hasMore"`

	// A token you provide in a query to request the next set of transactions from the Get Refund History endpoint.
	Revision types.Revision `json:"revision"`

	// A list of up to 20 JWS transactions, or an empty array if the customer hasn’t received any refunds in your app.
	// The transactions are sorted in ascending order by revocationDate.
	SignedTransactions []types.JWSTransaction `json:"signedTransactions"`
}

// DecodeTransactions verifies and decodes every JWS in SignedTransactions using jws.DefaultVerifier.
func (r *RefundHistoryResponse) DecodeTransactions() ([]*types.JWSTransactionDecodedPayload, error) {
	return r.DecodeTransactionsWith(jws.DefaultVerifier())
}

// DecodeTransactionsWith verifies and decodes every JWS in SignedTransactions using the supplied *jws.Verifier.
func (r *RefundHistoryResponse) DecodeTransactionsWith(v *jws.Verifier) ([]*types.JWSTransactionDecodedPayload, error) {
	if r == nil {
		return nil, errors.New("RefundHistoryResponse is nil")
	}
	return decodeJWSTransactions(r.SignedTransactions, v)
}

// GetRefundHistory gets a paginated list of all of a customer's refunded
// in-app purchases for your app. Pass an optional non-empty revision token
// (from a previous RefundHistoryResponse.Revision) to fetch subsequent pages.
func GetRefundHistory(ctx context.Context, client *Apple.Client, transactionId string, revision ...string) (*RefundHistoryResponse, error) {
	if client == nil {
		return nil, errors.New("GetRefundHistory: client is nil")
	}
	if isBlankID(transactionId) {
		return nil, errors.New("GetRefundHistory: transactionId is required")
	}
	result := new(RefundHistoryResponse)
	var query map[string]any
	if len(revision) > 0 && revision[0] != "" {
		query = map[string]any{"revision": revision[0]}
	}
	params := Apple.RequestParams{
		Service:     Apple.AppStoreServerClient,
		Ctx:         ctx,
		Method:      "GET",
		Path:        "/inApps/v2/refund/lookup/{transactionId}",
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
