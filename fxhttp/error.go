package fxhttp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"

	"github.com/exoscale/stelling/fxhttp/apierror"
)

const ContentType = "application/problem+json"

const typeBlank = "about:blank"

type Error struct {
	Status   int
	Type     string
	Title    string
	Detail   string
	Instance string
	Errors   []apierror.Field
	Cause    error

	remote bool // read from the response of another service, see ErrorFromResponse
}

func (e *Error) Error() string {
	msg := e.Title
	if e.Detail != "" {
		msg = fmt.Sprintf("%s: %s", msg, e.Detail)
	}
	if e.Cause != nil {
		msg = fmt.Sprintf("%s: %v", msg, e.Cause)
	}
	return msg
}

func (e *Error) Unwrap() error {
	return e.Cause
}

type problem struct {
	Type     string          `json:"type"`
	Title    string          `json:"title"`
	Status   int             `json:"status"`
	Detail   string          `json:"detail,omitempty"`
	Instance string          `json:"instance,omitempty"`
	Errors   json.RawMessage `json:"errors,omitempty"`
}

func (e Error) MarshalJSON() ([]byte, error) {
	d := e.withDefaults()
	p := problem{Type: d.Type, Title: d.Title, Status: d.Status, Detail: d.Detail, Instance: d.Instance}
	if len(d.Errors) > 0 {
		var err error
		if p.Errors, err = json.Marshal(d.Errors); err != nil {
			return nil, err
		}
	}
	return json.Marshal(p)
}

func (e *Error) UnmarshalJSON(data []byte) error {
	var p problem
	if err := json.Unmarshal(data, &p); err != nil {
		return err
	}
	*e = Error{Type: p.Type, Title: p.Title, Status: p.Status, Detail: p.Detail, Instance: p.Instance}
	// Services which do not use this format yet send errors: [{in, path, message}], which are left out
	var fields []apierror.Field
	if json.Unmarshal(p.Errors, &fields) == nil && !slices.ContainsFunc(fields, func(f apierror.Field) bool { return f.Code == apierror.Code{} }) {
		e.Errors = fields
	}
	return nil
}

// withDefaults returns a copy of e with its missing fields defaulted from its shared type, or from its status
func (e *Error) withDefaults() *Error {
	d := *e
	if d.Status == 0 {
		d.Status = http.StatusInternalServerError
	}
	for _, t := range apierror.SharedTypes() {
		if d.Type == t.ID() || (d.Type == "" && t.Status() == d.Status) {
			d.Type = t.ID()
			if d.Title == "" {
				d.Title = t.Title
			}
		}
	}
	if d.Type == "" {
		d.Type = typeBlank
	}
	if d.Title == "" {
		d.Title = http.StatusText(d.Status)
	}
	return &d
}

func ErrorFromAPIError(p *apierror.Error) *Error {
	t := apierror.TypeOf(p)
	return &Error{Status: t.Status(), Type: t.ID(), Title: t.Title, Detail: p.Detail, Errors: p.Fields, Cause: p}
}

func errorFrom(err error) *Error {
	// The response of another service must not be forwarded as is: it is only kept as the cause
	if e, ok := err.(*Error); ok && !e.remote {
		return e.withDefaults()
	}
	if p := apierror.From(err); p != nil {
		return ErrorFromAPIError(p)
	}
	// Its message can reveal internals, so it is only kept as the cause
	return (&Error{Status: http.StatusInternalServerError, Cause: err}).withDefaults()
}

// WriteError writes err to w as an RFC 9457 error response, with the request id as its instance
// If err is an *Error of this service, it is written as is. If it wraps an *apierror.Error, it is written with the
// status of its type. Any other error, including a wrapped *Error or one read by ErrorFromResponse, is written as a
// 500 without detail
// Its signature matches the error handler hooks of common http routers and code generators,
// so it can be passed to them as is
// The written error is recorded on the request, see ContextWithErrorRecorder
func WriteError(w http.ResponseWriter, r *http.Request, err error) {
	e := errorFrom(err)
	if e.Instance == "" {
		e.Instance = RequestIDFromContext(r.Context())
	}
	if rec, ok := r.Context().Value(errorRecorderCtxKey).(*errorRecorder); ok {
		rec.err = e
	}

	body, _ := json.Marshal(e) // its members are strings, numbers and field errors, which always marshal

	w.Header().Set("Content-Type", ContentType)
	w.Header().Set("Content-Language", "en")
	w.WriteHeader(e.Status)
	_, _ = w.Write(body)
}

type errorRecorderContextKey struct{}

var errorRecorderCtxKey = &errorRecorderContextKey{}

type errorRecorder struct {
	err *Error
}

// ContextWithErrorRecorder returns a context in which WriteError records the error response of the request, for the
// observability middleware. Each of them calls it, so an existing recorder is kept
func ContextWithErrorRecorder(ctx context.Context) context.Context {
	if _, ok := ctx.Value(errorRecorderCtxKey).(*errorRecorder); ok {
		return ctx
	}
	return context.WithValue(ctx, errorRecorderCtxKey, &errorRecorder{})
}

func RecordedError(ctx context.Context) *Error {
	if rec, ok := ctx.Value(errorRecorderCtxKey).(*errorRecorder); ok {
		return rec.err
	}
	return nil
}

const maxErrorBodySize = 64 << 10

// ErrorFromResponse returns the error response of resp, or nil if resp is not an error (status < 400)
// A body in the standard error shape is parsed as such. Any other body is used as the detail of an Error
// with the status of the response
// It reads the body, but does not close it
func ErrorFromResponse(resp *http.Response) *Error {
	if resp == nil || resp.StatusCode < http.StatusBadRequest {
		return nil
	}

	var body []byte
	if resp.Body != nil {
		body, _ = io.ReadAll(io.LimitReader(resp.Body, maxErrorBodySize))
	}

	e := &Error{}
	if err := json.Unmarshal(body, e); err != nil || e.Status == 0 {
		e = &Error{Detail: strings.TrimSpace(string(body))}
	}
	// The status line is authoritative
	e.Status = resp.StatusCode
	e.remote = true
	return e.withDefaults()
}
