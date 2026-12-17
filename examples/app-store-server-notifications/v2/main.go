package main

import (
	"errors"
	"log"

	AppStoreNotifications "github.com/godrealms/go-apple-sdk/v2/app-store-server-notifications"
	"github.com/godrealms/go-apple-sdk/v2/jws"
)

func main() {
	signedPayload := ""
	notifications, err := AppStoreNotifications.Notifications(signedPayload)
	if err != nil {
		// Distinguish JWS verification failures by Reason so ops
		// can alert / metric on each kind.
		var ve *jws.VerificationError
		if errors.As(err, &ve) {
			log.Printf("JWS verification failed: reason=%s, cause=%v", ve.Reason, ve.Cause)
			switch ve.Reason {
			case jws.ReasonChain, jws.ReasonExpired:
				log.Printf("  → cert chain problem; SDK may need an update")
			case jws.ReasonOID:
				log.Printf("  → leaf cert missing required Apple OID")
			case jws.ReasonSignature:
				log.Printf("  → signature mismatch (tampered payload?)")
			case jws.ReasonStructure:
				log.Printf("  → upstream payload malformed")
			}
		}
		log.Fatal(err)
	}
	log.Println("NotificationType: ", notifications.NotificationType)
	log.Println("Subtype: ", notifications.Subtype)
	log.Println("Version: ", notifications.Version)
	log.Println("SignedDate: ", notifications.SignedDate)
	log.Println("NotificationUUID: ", notifications.NotificationUUID)

	if notifications.HasSummary() {
		log.Printf("Summary: %+v\n", notifications.Summary)
	}

	if notifications.HasExternalPurchaseToken() {
		log.Println("ExternalPurchaseToken.ExternalPurchaseId: ", notifications.ExternalPurchaseToken.ExternalPurchaseId)
		log.Println("ExternalPurchaseToken.TokenCreationDate: ", notifications.ExternalPurchaseToken.TokenCreationDate)
		log.Println("ExternalPurchaseToken.AppAppleId: ", notifications.ExternalPurchaseToken.AppAppleId)
		log.Println("ExternalPurchaseToken.BundleId: ", notifications.ExternalPurchaseToken.BundleId)
	}

	if notifications.HasAppData() {
		log.Println("AppData.AppAppleId: ", notifications.AppData.AppAppleId)
		log.Println("AppData.BundleId: ", notifications.AppData.BundleId)
		log.Println("AppData.Environment: ", notifications.AppData.Environment)
		if notifications.AppData.SignedAppTransactionInfo != "" {
			appTx, appTxErr := notifications.AppData.SignedAppTransactionInfo.Decrypt()
			if appTxErr != nil {
				log.Fatal(appTxErr)
			}
			log.Printf("AppData.SignedAppTransactionInfo: %+v\n", appTx)
		}
	}

	if notifications.HasData() {
		log.Println("Data.AppAppleId: ", notifications.Data.AppAppleId)
		log.Println("Data.BundleId: ", notifications.Data.BundleId)
		log.Println("Data.BundleVersion: ", notifications.Data.BundleVersion)
		log.Println("Data.ConsumptionRequestReason: ", notifications.Data.ConsumptionRequestReason)
		log.Println("Data.Environment: ", notifications.Data.Environment)
		log.Println("Data.Status: ", notifications.Data.Status)

		if notifications.Data.SignedRenewalInfo != "" {
			renewalInfo, renewalInfoErr := notifications.Data.SignedRenewalInfo.Decrypt()
			if renewalInfoErr != nil {
				log.Fatal(renewalInfoErr)
			}
			log.Printf("Data.SignedRenewalInfo: %+v\n", renewalInfo)
		}

		if notifications.Data.SignedTransactionInfo != "" {
			transaction, transactionErr := notifications.Data.SignedTransactionInfo.Decrypt()
			if transactionErr != nil {
				log.Fatal(transactionErr)
			}
			log.Printf("Data.SignedTransactionInfo: %+v\n", transaction)
		}
	}
}
