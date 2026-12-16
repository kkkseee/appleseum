package applekit

import (
	"context"

	"github.com/hyperion-cs/appleseum/applekit/internal/storekit"
)

const (
	// AcquireStatusAcquired means Apple granted a new free license.
	AcquireStatusAcquired = storekit.AcquireStatusAcquired
	// AcquireStatusAlreadyOwned means the account already had the license.
	AcquireStatusAlreadyOwned = storekit.AcquireStatusAlreadyOwned
)

var (
	// ErrAppNotFree rejects acquiring an app whose App Store price is not zero.
	ErrAppNotFree = storekit.ErrAppNotFree
	// ErrAppPriceUnknown means the App Store lookup could not confirm a free price.
	ErrAppPriceUnknown = storekit.ErrAppPriceUnknown
)

// AcquireResult is the outcome of obtaining a free App Store license.
type AcquireResult = storekit.AcquireResult

// Acquire obtains a free license (buyProduct) for an app on the signed-in account.
// Paid apps and apps whose price cannot be verified are rejected before any request.
func (c *Client) Acquire(ctx context.Context, appId int64) (AcquireResult, error) {
	return c.s.Acquire(ctx, appId)
}
