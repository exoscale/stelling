package fxhttp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/exoscale/stelling/fxhttp/apierror"
	"github.com/stretchr/testify/require"
)

func TestErrorMarshalJSON(t *testing.T) {
	t.Run("Should serialize the standard members", func(t *testing.T) {
		body, err := json.Marshal(&Error{Status: http.StatusConflict, Type: "#/problems/things/exists", Title: "The thing exists.", Detail: "thing 42", Instance: "req-1"})
		require.NoError(t, err)
		require.JSONEq(t, `{"type":"#/problems/things/exists","title":"The thing exists.","status":409,"detail":"thing 42","instance":"req-1"}`, string(body))
	})

	t.Run("Should default to the shared type of the status, and omit empty members", func(t *testing.T) {
		body, err := json.Marshal(&Error{Status: http.StatusNotFound})
		require.NoError(t, err)
		require.JSONEq(t, `{"type":"#/problems/not-found","title":"The resource is not found.","status":404}`, string(body))
	})

	t.Run("Should default to a 500", func(t *testing.T) {
		body, err := json.Marshal(&Error{Detail: "boom"})
		require.NoError(t, err)
		require.JSONEq(t, `{"type":"#/problems/internal","title":"Internal Server Error","status":500,"detail":"boom"}`, string(body))
	})

	t.Run("Should give a shared type its title", func(t *testing.T) {
		body, err := json.Marshal(&Error{Status: http.StatusConflict, Type: apierror.Conflict.ID()})
		require.NoError(t, err)
		require.JSONEq(t, `{"type":"#/problems/conflict","title":"The request conflicts with the current state.","status":409}`, string(body))
	})

	t.Run("Should use about:blank for statuses without a shared type", func(t *testing.T) {
		body, err := json.Marshal(&Error{Status: http.StatusTeapot})
		require.NoError(t, err)
		require.JSONEq(t, `{"type":"about:blank","title":"I'm a teapot","status":418}`, string(body))
	})

	t.Run("Should serialize field errors", func(t *testing.T) {
		body, err := json.Marshal(&Error{Status: http.StatusBadRequest, Errors: []apierror.Field{
			apierror.F("coordinate", apierror.CodeRequired),
			apierror.FIn("query", "scope", apierror.CodeUnknownValue),
		}})
		require.NoError(t, err)
		require.JSONEq(t, `{"type":"#/problems/invalid-request","title":"The request is not valid.","status":400,"errors":[
			{"name":"coordinate","code":"required","reason":"coordinate is required"},
			{"name":"scope","in":"query","code":"unknown-value","reason":"scope holds an unsupported value"}]}`, string(body))
	})

	t.Run("Should never serialize the cause", func(t *testing.T) {
		body, err := json.Marshal(&Error{Status: http.StatusBadRequest, Cause: errors.New("secret")})
		require.NoError(t, err)
		require.NotContains(t, string(body), "secret")
	})

	t.Run("Should serialize values in the wire format too", func(t *testing.T) {
		body, err := json.Marshal(Error{Status: http.StatusConflict, Detail: "thing 42"})
		require.NoError(t, err)
		require.JSONEq(t, `{"type":"#/problems/conflict","title":"The request conflicts with the current state.","status":409,"detail":"thing 42"}`, string(body))
	})
}

func TestErrorUnmarshalJSON(t *testing.T) {
	t.Run("Should round trip", func(t *testing.T) {
		in := &Error{Status: http.StatusConflict, Type: "#/problems/things/exists", Title: "The thing exists.", Detail: "thing 42", Instance: "req-1",
			Errors: []apierror.Field{apierror.F("name", apierror.CodeAlreadyExists)}}
		body, err := json.Marshal(in)
		require.NoError(t, err)

		out := &Error{}
		require.NoError(t, json.Unmarshal(body, out))
		require.Equal(t, in, out)
	})

	t.Run("Should leave out errors in other shapes, and other members", func(t *testing.T) {
		for _, errors := range []string{`[{"detail":"must be read","location":"$.scope"}]`, `["bad"]`} {
			out := &Error{}
			require.NoError(t, json.Unmarshal([]byte(`{"type":"#/x","title":"X","status":400,"thing-id":42,"errors":`+errors+`}`), out))
			require.Equal(t, &Error{Type: "#/x", Title: "X", Status: 400}, out)
		}
	})

	t.Run("Should fail on invalid standard members", func(t *testing.T) {
		require.Error(t, json.Unmarshal([]byte(`{"status":"400"}`), &Error{}))
	})
}

func TestErrorWrapping(t *testing.T) {
	cause := errors.New("cause")
	err := fmt.Errorf("wrapped: %w", &Error{Status: http.StatusBadRequest, Title: "Bad", Detail: "detail", Cause: cause})

	var e *Error
	require.ErrorAs(t, err, &e)
	require.ErrorIs(t, err, cause)
	require.Equal(t, "wrapped: Bad: detail: cause", err.Error())
}

func TestErrorFrom(t *testing.T) {
	t.Run("Should return an *Error with defaults applied", func(t *testing.T) {
		e := errorFrom(&Error{Status: http.StatusNotFound, Detail: "no thing"})
		require.Equal(t, &Error{Status: http.StatusNotFound, Type: apierror.NotFound.ID(), Title: apierror.NotFound.Title(), Detail: "no thing"}, e)
	})

	t.Run("Should not forward the response of another service", func(t *testing.T) {
		downstream := &Error{Status: http.StatusNotFound, Type: "#/problems/other/thing-not-found", Detail: "thing 42 not found"}

		wrapped := fmt.Errorf("replicate: %w", downstream)
		e := errorFrom(wrapped)
		require.Equal(t, http.StatusInternalServerError, e.Status)
		require.Empty(t, e.Detail)
		require.Equal(t, wrapped, e.Cause, "the downstream response is kept as the cause, for logs")

		remote := ErrorFromResponse(&http.Response{StatusCode: http.StatusNotFound, Body: io.NopCloser(strings.NewReader("<html>stack trace</html>"))})
		e = errorFrom(remote)
		require.Equal(t, http.StatusInternalServerError, e.Status, "even unwrapped")
		require.Empty(t, e.Detail)
		require.Equal(t, remote, e.Cause)

		notFound := &apierror.Type{Slug: "things/not-found", Parent: apierror.NotFound, Title: "The thing is not found."}
		e = errorFrom(notFound.New("").WithCause(downstream))
		require.Equal(t, "#/problems/things/not-found", e.Type, "an API error of the service wins over the response it wraps")
	})

	t.Run("Should not modify the original *Error", func(t *testing.T) {
		orig := &Error{Status: http.StatusNotFound}
		_ = errorFrom(orig)
		require.Equal(t, &Error{Status: http.StatusNotFound}, orig)
	})

	t.Run("Should map any other error to a 500 without exposing its message", func(t *testing.T) {
		cause := errors.New("database unavailable")
		e := errorFrom(cause)
		require.Equal(t, &Error{Status: http.StatusInternalServerError, Type: apierror.Internal.ID(), Title: apierror.Internal.Title(), Cause: cause}, e)
	})
}

func TestWriteError(t *testing.T) {
	t.Run("Should write the error as problem details with its status", func(t *testing.T) {
		rec := httptest.NewRecorder()
		WriteError(rec, newTestRequest(t), &Error{Status: http.StatusBadRequest, Detail: "invalid id"})

		require.Equal(t, http.StatusBadRequest, rec.Code)
		require.Equal(t, "application/problem+json", rec.Header().Get("Content-Type"))
		require.Equal(t, "en", rec.Header().Get("Content-Language"))
		require.JSONEq(t, `{"type":"#/problems/invalid-request","title":"The request is not valid.","status":400,"detail":"invalid id"}`, rec.Body.String())
	})

	t.Run("Should set the request id as the instance", func(t *testing.T) {
		rec := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(context.WithValue(context.Background(), requestIDCtxKey, "req-1"), http.MethodGet, "/", nil)
		WriteError(rec, req, &Error{Status: http.StatusNotFound})
		require.JSONEq(t, `{"type":"#/problems/not-found","title":"The resource is not found.","status":404,"instance":"req-1"}`, rec.Body.String())
	})

	t.Run("Should write a 500 without the message for regular errors", func(t *testing.T) {
		rec := httptest.NewRecorder()
		WriteError(rec, newTestRequest(t), errors.New("boom"))

		require.Equal(t, http.StatusInternalServerError, rec.Code)
		require.JSONEq(t, `{"type":"#/problems/internal","title":"Internal Server Error","status":500}`, rec.Body.String())
	})
}

func TestErrorFromAPIError(t *testing.T) {
	notFound := &apierror.Type{Slug: "things/not-found", Parent: apierror.NotFound, Title: "The thing is not found."}

	t.Run("Should convert API errors with the status of their type", func(t *testing.T) {
		err := fmt.Errorf("lookup: %w", notFound.New("thing 42"))
		e := errorFrom(err)
		require.Equal(t, http.StatusNotFound, e.Status)
		require.Equal(t, "#/problems/things/not-found", e.Type)
		require.Equal(t, "The thing is not found.", e.Title)
		require.Equal(t, "thing 42", e.Detail)
		require.ErrorIs(t, e, notFound, "the API error is the cause")
	})

	t.Run("Should convert a type returned on its own", func(t *testing.T) {
		e := errorFrom(fmt.Errorf("lookup: %w", notFound))
		require.Equal(t, http.StatusNotFound, e.Status)
		require.Equal(t, "#/problems/things/not-found", e.Type)
	})

	t.Run("Should write API errors with their fields", func(t *testing.T) {
		rec := httptest.NewRecorder()
		WriteError(rec, newTestRequest(t), apierror.InvalidRequest.WithFields(apierror.F("coordinate", apierror.CodeRequired)))
		require.Equal(t, http.StatusBadRequest, rec.Code)
		require.JSONEq(t, `{"type":"#/problems/invalid-request","title":"The request is not valid.","status":400,
			"errors":[{"name":"coordinate","code":"required","reason":"coordinate is required"}]}`, rec.Body.String())
	})
}

func TestErrorFromResponse(t *testing.T) {
	response := func(status int, body string) *http.Response {
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}
	}

	t.Run("Should return nil for successful responses", func(t *testing.T) {
		resp := response(http.StatusOK, "{}")
		defer func() { _ = resp.Body.Close() }()
		require.Nil(t, ErrorFromResponse(resp))
		require.Nil(t, ErrorFromResponse(nil))
	})

	t.Run("Should parse the standard error shape", func(t *testing.T) {
		resp := response(http.StatusConflict, `{"type":"#/thing/exists","title":"Thing exists","status":409,"detail":"thing 42","thing-id":42}`)
		defer func() { _ = resp.Body.Close() }()
		e := ErrorFromResponse(resp)
		require.Equal(t, http.StatusConflict, e.Status)
		require.Equal(t, "#/thing/exists", e.Type)
		require.Equal(t, "Thing exists", e.Title)
		require.Equal(t, "thing 42", e.Detail)
	})

	t.Run("Should use the body as detail when it is not an error response", func(t *testing.T) {
		resp := response(http.StatusBadGateway, "upstream down\n")
		defer func() { _ = resp.Body.Close() }()
		e := ErrorFromResponse(resp)
		require.Equal(t, &Error{Status: http.StatusBadGateway, Type: typeBlank, Title: "Bad Gateway", Detail: "upstream down", remote: true}, e)
	})

	t.Run("Should prefer the status of the response", func(t *testing.T) {
		resp := response(http.StatusInternalServerError, `{"type":"x","title":"y","status":400,"detail":"z"}`)
		defer func() { _ = resp.Body.Close() }()
		e := ErrorFromResponse(resp)
		require.Equal(t, http.StatusInternalServerError, e.Status)
	})
}
