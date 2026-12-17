package types

import "time"

// EffectiveDate is the new subscription expiration date of a successful
// subscription-renewal-date extension, represented by Apple as a UNIX
// timestamp in milliseconds.
type EffectiveDate int64

// Time returns the effective date as a UTC time.Time.
func (e EffectiveDate) Time() time.Time {
	return time.UnixMilli(int64(e)).UTC()
}
