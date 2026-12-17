package types

// InAppOwnershipType A string that describes whether the transaction was purchased by the customer, or is available to them through Family Sharing.
type InAppOwnershipType string

const (
	InAppOwnershipTypePurchased    InAppOwnershipType = "PURCHASED"
	InAppOwnershipTypeFamilyShared InAppOwnershipType = "FAMILY_SHARED"
)
