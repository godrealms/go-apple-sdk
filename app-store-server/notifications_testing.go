package AppStoreServer

import (
	"context"
	"errors"

	Apple "github.com/godrealms/go-apple-sdk/v2"
	AppStoreNotifications "github.com/godrealms/go-apple-sdk/v2/app-store-server-notifications"
	"github.com/godrealms/go-apple-sdk/v2/jws"
	"github.com/godrealms/go-apple-sdk/v2/types"
)

type SendTestNotificationResponse struct {
	TestNotificationToken string `json:"testNotificationToken"`
}

type SendAttemptItem struct {
	// The date the App Store server attempts to send the notification.
	AttemptDate types.Timestamp `json:"attemptDate"`
	// The success or error information the App Store server records when it attempts to send an App Store server notification to your server.
	SendAttemptResult string `json:"sendAttemptResult"`
}

type CheckTestNotificationResponse struct {
	// An array of information the App Store server records for its attempts to send the TEST notification to your server.
	// The array may contain a maximum of six sendAttemptItem objects.
	SendAttempts []SendAttemptItem `json:"sendAttempts"`
	// The signed payload, in JWS format,
	// that contains the TEST notification that the App Store server sent to your server.
	SignedPayload string `json:"signedPayload"`
}

// DecodePayload verifies and decodes SignedPayload using jws.DefaultVerifier.
func (r CheckTestNotificationResponse) DecodePayload() (*AppStoreNotifications.ResponseBodyV2DecodedPayload, error) {
	return AppStoreNotifications.SignedPayload(r.SignedPayload).DecodedPayload()
}

// DecodePayloadWith verifies and decodes SignedPayload using the supplied *jws.Verifier.
func (r CheckTestNotificationResponse) DecodePayloadWith(v *jws.Verifier) (*AppStoreNotifications.ResponseBodyV2DecodedPayload, error) {
	return AppStoreNotifications.SignedPayload(r.SignedPayload).DecodedPayloadWith(v)
}

// RequestTestNotification Ask App Store AppStoreServerAPI Notifications to send a test notification to your server.
func RequestTestNotification(ctx context.Context, client *Apple.Client) (*SendTestNotificationResponse, error) {
	if client == nil {
		return nil, errors.New("RequestTestNotification: client is nil")
	}
	result := new(SendTestNotificationResponse)
	params := Apple.RequestParams{
		Service: Apple.AppStoreServerClient,
		Ctx:     ctx,
		Method:  "POST",
		Path:    "/inApps/v1/notifications/test",
		Result:  result,
		Headers: map[string]string{
			"Accept": "application/json",
		},
	}
	if err := client.Request(params); err != nil {
		return nil, err
	}
	return result, nil
}

// GetTestNotificationStatus Check the status of the test App Store server notification sent to your server.
func GetTestNotificationStatus(ctx context.Context, client *Apple.Client, testNotificationToken string) (*CheckTestNotificationResponse, error) {
	if client == nil {
		return nil, errors.New("GetTestNotificationStatus: client is nil")
	}
	if isBlankID(testNotificationToken) {
		return nil, errors.New("GetTestNotificationStatus: testNotificationToken is required")
	}
	result := new(CheckTestNotificationResponse)
	params := Apple.RequestParams{
		Service: Apple.AppStoreServerClient,
		Ctx:     ctx,
		Method:  "GET",
		Path:    "/inApps/v1/notifications/test/{testNotificationToken}",
		Result:  result,
		Headers: map[string]string{
			"Accept": "application/json",
		},
		PathParams: map[string]string{
			"testNotificationToken": testNotificationToken,
		},
	}

	if err := client.Request(params); err != nil {
		return nil, err
	}
	return result, nil
}
