package types

// RefundPreference is the V1 integer enum indicating your preferred outcome for the refund request.
// 0: The refund preference is undeclared. Use this value to avoid providing information for this field.
// 1: You prefer that Apple grants the refund.
// 2: You prefer that Apple declines the refund.
// 3: You have no preference whether Apple grants or declines the refund.
//
// Deprecated: Use RefundPreferenceV2 with SendConsumptionInformationV2.
type RefundPreference int32

// RefundPreferenceV2 indicates your preferred outcome for a refund request
// in the Send Consumption Information V2 endpoint.
type RefundPreferenceV2 string

const (
	RefundPreferenceV2Decline       RefundPreferenceV2 = "DECLINE"
	RefundPreferenceV2GrantFull     RefundPreferenceV2 = "GRANT_FULL"
	RefundPreferenceV2GrantProrated RefundPreferenceV2 = "GRANT_PRORATED"
)

func (r RefundPreferenceV2) String() string {
	return string(r)
}
