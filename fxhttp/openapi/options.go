package openapi

import (
	"net/http"

	"github.com/exoscale/stelling/fxhttp"
)

type options struct {
	contractViolation func(r *http.Request, operationID string, e *fxhttp.Error, reason string)
}

type Option func(*options)

// WithContractViolationHandler is called when an operation listing its error types in x-errors writes an
// error response with an error type it does not declare, with another status than the one of the error type, with
// a field error whose code is not one of apierror.Codes, or an invalid request which names no field
// reason says which. Server errors (5xx) are always allowed, and every operation taking input declares invalid-request
// Fail tests with openapitest.FailOnContractViolation, and log violations in production
func WithContractViolationHandler(h func(r *http.Request, operationID string, e *fxhttp.Error, reason string)) Option {
	return func(o *options) {
		o.contractViolation = h
	}
}

func newOptions(opts []Option) *options {
	o := &options{}
	for _, opt := range opts {
		opt(o)
	}
	return o
}
