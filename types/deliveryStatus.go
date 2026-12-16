package types

// DeliveryStatus is the V1 integer enum indicating whether the app successfully
// delivered an in-app purchase that works properly.
// 0: The app delivered the consumable in-app purchase and it’s working properly.
// 1: The app didn’t deliver the consumable in-app purchase due to a quality issue.
// 2: The app delivered the wrong item.
// 3: The app didn’t deliver the consumable in-app purchase due to a server outage.
// 4: The app didn’t deliver the consumable in-app purchase due to an in-game currency change.
// 5: The app didn’t deliver the consumable in-app purchase for other reasons.
//
// Deprecated: Use DeliveryStatusV2 with SendConsumptionInformationV2.
type DeliveryStatus int32

// DeliveryStatusV2 indicates whether the app successfully delivered a working
// in-app purchase for the Send Consumption Information V2 endpoint.
type DeliveryStatusV2 string

const (
	DeliveryStatusV2Delivered               DeliveryStatusV2 = "DELIVERED"
	DeliveryStatusV2UndeliveredQualityIssue DeliveryStatusV2 = "UNDELIVERED_QUALITY_ISSUE"
	DeliveryStatusV2UndeliveredWrongItem    DeliveryStatusV2 = "UNDELIVERED_WRONG_ITEM"
	DeliveryStatusV2UndeliveredServerOutage DeliveryStatusV2 = "UNDELIVERED_SERVER_OUTAGE"
	DeliveryStatusV2UndeliveredOther        DeliveryStatusV2 = "UNDELIVERED_OTHER"
)

func (d DeliveryStatusV2) String() string {
	return string(d)
}
