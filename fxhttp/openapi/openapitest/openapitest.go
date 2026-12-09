package openapitest

import (
	"net/http"
	"testing"

	"github.com/exoscale/stelling/fxhttp"
)

// FailOnContractViolation fails tb on every contract violation, to pass to openapi.WithContractViolationHandler
func FailOnContractViolation(tb testing.TB) func(*http.Request, string, *fxhttp.Error, string) {
	tb.Helper()
	return func(r *http.Request, operationID string, e *fxhttp.Error, reason string) {
		tb.Errorf("%s %s (%s) wrote a %d %s: %s", r.Method, r.URL.Path, operationID, e.Status, e.Type, reason)
	}
}
