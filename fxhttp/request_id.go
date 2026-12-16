package fxhttp

import (
	"context"
	"net/http"

	"github.com/google/uuid"
)

// RequestIDHeader is the header carrying the id used to correlate a request across services
const RequestIDHeader = "x-request-id"

type requestIDContextKey struct{}

var requestIDCtxKey = &requestIDContextKey{}

// maxRequestIDLength bounds the incoming request ids: they are logged with every request
const maxRequestIDLength = 128

// NewRequestIDMiddleware ensures every request carries a request id, the instance of its error responses
// The id of the incoming RequestIDHeader is used, or a new one is generated when it is absent or invalid
// The id is set on the request header, so it is picked up by components reading the header, and stored in the context
// The openapi module installs it; other servers add it to the http_middleware group
func NewRequestIDMiddleware() *Middleware {
	return &Middleware{
		Handler: requestIDHandler,
		// The request id must be known to the logging and tracing middleware
		Weight: 15,
	}
}

func requestIDHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestID := r.Header.Get(RequestIDHeader)
		if !validRequestID(requestID) {
			requestID = uuid.NewString()
			r.Header.Set(RequestIDHeader, requestID)
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestIDCtxKey, requestID)))
	})
}

// validRequestID reports whether id is a non empty, bounded, printable ascii string
func validRequestID(id string) bool {
	if id == "" || len(id) > maxRequestIDLength {
		return false
	}
	for i := range len(id) {
		if id[i] < 0x21 || id[i] > 0x7e {
			return false
		}
	}
	return true
}

func RequestIDFromContext(ctx context.Context) string {
	requestID, ok := ctx.Value(requestIDCtxKey).(string)
	if !ok {
		return ""
	}
	return requestID
}
