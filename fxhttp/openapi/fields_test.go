package openapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/exoscale/stelling/fxhttp"
	"github.com/exoscale/stelling/fxhttp/apierror"
	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/stretchr/testify/require"
)

const fieldsSpec = `
openapi: 3.0.0
info: {title: rules, version: "1"}
servers:
  - url: /
paths:
  /rules:
    put:
      operationId: put-rules
      parameters:
        - {name: scope, in: query, required: true, schema: {type: string, enum: [read, write]}}
      requestBody:
        required: true
        content:
          application/json:
            schema:
              type: object
              additionalProperties: false
              required: [coordinate, rules]
              properties:
                coordinate: {type: string}
                disk-size: {type: integer, maximum: 100}
                rules:
                  type: array
                  items:
                    type: object
                    properties:
                      action: {type: string, enum: [download, upload]}
      responses:
        '204': {description: Stored}
`

func TestRequestFields(t *testing.T) {
	h, err := NewHandler([]*Surface{{
		Name: "rules",
		Spec: mustLoadSpec(t, fieldsSpec, nil),
		Mount: func(MountOptions) http.Handler {
			return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
		},
	}})
	require.NoError(t, err)

	t.Run("Should name every faulty field as the client sent it, without its value", func(t *testing.T) {
		rec := serve(t, h, http.MethodPut, "/rules?scope=admin", `{"disk-size": 512, "rules": [{"action": "delete"}], "colour": "red"}`)
		e := requireError(t, rec, http.StatusBadRequest)
		require.ElementsMatch(t, []apierror.Field{
			apierror.FIn("query", "scope", apierror.CodeUnknownValue),
			apierror.F("coordinate", apierror.CodeRequired),
			apierror.F("disk-size", apierror.CodeTooLarge),
			apierror.F("rules[0].action", apierror.CodeUnknownValue),
			apierror.F("colour", apierror.CodeUnknownField),
		}, e.Errors)
		require.NotContains(t, rec.Body.String(), "admin")
		require.NotContains(t, rec.Body.String(), "512")
	})

	t.Run("Should keep the cause for the logs, without the values the client sent", func(t *testing.T) {
		req := httptest.NewRequestWithContext(fxhttp.ContextWithErrorRecorder(context.Background()), http.MethodPut, "/rules?scope=read",
			strings.NewReader(`{"coordinate": "s3cr3t-coordinate", "rules": [{"action": "s3cr3t-action"}], "colour": "s3cr3t-colour"}`))
		req.Header.Set("Content-Type", "application/json")
		h.ServeHTTP(httptest.NewRecorder(), req)

		cause := fxhttp.RecordedError(req.Context()).Cause
		require.ErrorContains(t, cause, "colour")
		require.NotContains(t, cause.Error(), "s3cr3t")
	})

	t.Run("Should drop the value of a parameter which can't be parsed", func(t *testing.T) {
		err := &openapi3filter.RequestError{
			Parameter: &openapi3.Parameter{Name: "x-api-key", In: "header"},
			Err:       &openapi3filter.ParseError{Kind: openapi3filter.KindInvalidFormat, Value: "s3cr3t", Reason: "an invalid integer"},
		}
		require.Equal(t, []apierror.Field{apierror.FIn("header", "x-api-key", apierror.CodeInvalidFormat)}, RequestFields(err))
		require.ErrorContains(t, err, "an invalid integer")
		require.NotContains(t, err.Error(), "s3cr3t")
	})

	t.Run("Should report a null for a non-nullable field as a bad format", func(t *testing.T) {
		e := requireError(t, serve(t, h, http.MethodPut, "/rules?scope=read", `{"coordinate": null, "rules": []}`), http.StatusBadRequest)
		require.Equal(t, []apierror.Field{apierror.F("coordinate", apierror.CodeInvalidFormat)}, e.Errors)
	})

	t.Run("Should cap the number of field errors", func(t *testing.T) {
		body := `{"coordinate": "c", "rules": [` + strings.Repeat(`{"action": "x"},`, maxFields) + `{"action": "x"}]}`
		e := requireError(t, serve(t, h, http.MethodPut, "/rules?scope=read", body), http.StatusBadRequest)
		require.Len(t, e.Errors, maxFields)
	})

	t.Run("Should report a malformed body as a problem with the whole request", func(t *testing.T) {
		e := requireError(t, serve(t, h, http.MethodPut, "/rules?scope=read", `{`), http.StatusBadRequest)
		require.Equal(t, []apierror.Field{apierror.F("", apierror.CodeInvalidFormat)}, e.Errors)
	})
}
