package openapi

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/exoscale/stelling/fxhttp"
	"github.com/exoscale/stelling/fxhttp/apierror"
	"github.com/stretchr/testify/require"
)

func TestProblemSchemasDescribeFxhttpError(t *testing.T) {
	// Every member is set by reflection, so that a member added to fxhttp.Error or apierror.Field is checked too
	var fill func(v reflect.Value)
	fill = func(v reflect.Value) {
		for i := range v.NumField() {
			f := v.Field(i)
			switch {
			case !f.CanSet():
			case f.Type() == reflect.TypeFor[apierror.Code]():
				f.Set(reflect.ValueOf(apierror.CodeRequired))
			case f.Kind() == reflect.String:
				f.SetString("x")
			case f.Kind() == reflect.Int:
				f.SetInt(400)
			case f.Kind() == reflect.Slice:
				item := reflect.New(f.Type().Elem()).Elem()
				fill(item)
				f.Set(reflect.Append(f, item))
			}
		}
	}
	var e fxhttp.Error
	fill(reflect.ValueOf(&e).Elem())
	e.Errors[0].In = "query"

	data, err := json.Marshal(e)
	require.NoError(t, err)
	var body map[string]any
	require.NoError(t, json.Unmarshal(data, &body))

	problem, fieldError := problemSchemas()
	for member := range body {
		require.Contains(t, problem.Properties, member, "fxhttp.Error writes %q, which the %s schema doesn't describe", member, problemSchemaName)
	}
	errs, ok := body["errors"].([]any)
	require.True(t, ok, "the errors member must be written")
	for member := range errs[0].(map[string]any) {
		require.Contains(t, fieldError.Properties, member, "a field error has %q, which the %s schema doesn't describe", member, fieldErrorSchemaName)
	}
	require.NoError(t, problem.VisitJSON(body))
}
