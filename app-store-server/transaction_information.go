package AppStoreServer

import (
	"context"
	"errors"
	"strings"

	Apple "github.com/godrealms/go-apple-sdk/v2"
	"github.com/godrealms/go-apple-sdk/v2/jws"
	"github.com/godrealms/go-apple-sdk/v2/types"
)

func isBlankID(s string) bool {
	return strings.TrimSpace(s) == ""
}

type TransactionInfoResponse struct {
	// A customer’s in-app purchase transaction, signed by Apple, in JSON Web Signature (JWS) format.
	SignedTransactionInfo types.JWSTransaction `json:"signedTransactionInfo"`
}

// DecodeTransaction verifies and decodes SignedTransactionInfo using jws.DefaultVerifier.
func (r *TransactionInfoResponse) DecodeTransaction() (*types.JWSTransactionDecodedPayload, error) {
	return r.DecodeTransactionWith(jws.DefaultVerifier())
}

// DecodeTransactionWith verifies and decodes SignedTransactionInfo using the supplied *jws.Verifier.
func (r *TransactionInfoResponse) DecodeTransactionWith(v *jws.Verifier) (*types.JWSTransactionDecodedPayload, error) {
	if r == nil {
		return nil, errors.New("TransactionInfoResponse is nil")
	}
	return r.SignedTransactionInfo.DecryptWith(v)
}

func GetTransactionInfo(ctx context.Context, client *Apple.Client, transactionId string) (*TransactionInfoResponse, error) {
	if client == nil {
		return nil, errors.New("GetTransactionInfo: client is nil")
	}
	if isBlankID(transactionId) {
		return nil, errors.New("GetTransactionInfo: transactionId is required")
	}
	result := new(TransactionInfoResponse)
	params := Apple.RequestParams{
		Service: Apple.AppStoreServerClient,
		Ctx:     ctx,
		Method:  "GET",
		Path:    "/inApps/v1/transactions/{transactionId}",
		Result:  result,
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
