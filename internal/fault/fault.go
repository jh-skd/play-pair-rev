// Package fault defines error identities shared across business boundaries.
package fault

import "errors"

var (
	Invalid         = errors.New("invalid input")
	Unauthenticated = errors.New("authentication required")
	NotFound        = errors.New("not found")
	Conflict        = errors.New("conflict")
	Forbidden       = errors.New("forbidden")
	QuotaExceeded   = errors.New("quota exceeded")
	Disabled        = errors.New("feature disabled")
	PoWRequired     = errors.New("proof of work required")
	PoWInvalid      = errors.New("invalid proof of work")
	Unavailable     = errors.New("dependency unavailable")
	RateLimited     = errors.New("rate limited")
)
