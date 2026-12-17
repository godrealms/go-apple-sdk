package main

import (
	"context"
	"log"

	Apple "github.com/godrealms/go-apple-sdk/v2"
	AppStoreServer "github.com/godrealms/go-apple-sdk/v2/app-store-server"
	"github.com/godrealms/go-apple-sdk/v2/types"
)

func main() {
	kid := ""           // Your private key ID from App Store Connect (Ex: 2X9R4HXF34)
	iss := ""           // Your issuer ID from the Keys page in App Store Connect
	bid := ""           // Your app's bundle ID (Ex: "com.example.testbundleid")
	privateKey := ""    // Your ES256 private key (.p8 PEM)
	transactionID := "" // Transaction ID from CONSUMPTION_REQUEST notification

	client := Apple.NewClient(true, kid, iss, bid, privateKey)
	consumptionPct := int32(50000) // 50% consumed (0–100000 milliunits; omit/nil for auto-renewable subscriptions)

	err := AppStoreServer.SendConsumptionInformationV2(
		context.Background(),
		client,
		transactionID,
		&AppStoreServer.ConsumptionRequestV2{
			CustomerConsented:     true,
			DeliveryStatus:        types.DeliveryStatusV2Delivered,
			SampleContentProvided: false,
			ConsumptionPercentage: &consumptionPct,
			RefundPreference:      types.RefundPreferenceV2Decline,
		},
	)
	if err != nil {
		log.Fatal(err)
	}
}
