package openapi

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/exoscale/stelling/fxhttp"
	"github.com/exoscale/stelling/fxhttp/apierror"
	"github.com/getkin/kin-openapi/openapi3"
)

// ErrorsExtension is the operation extension listing the error types an operation can return
// Each entry is the slug of a shared type or of a type of the service, or an object with the slug and a description
// specific to the operation:
//
//	x-errors:
//	  - kms/key-not-found
//	  - type: kms/key-disabled
//	    description: The key is disabled, enable it first
//
// The rendered specification declares the matching error responses, see Spec.Render
const ErrorsExtension = "x-errors"

// ProblemsExtension is the member of the rendered specification listing every error type the service can return,
// shared and its own, and the codes of the field errors. public-api checks it against its table
const ProblemsExtension = "x-problems"

const (
	problemSchemaName    = "Problem"
	fieldErrorSchemaName = "ProblemFieldError"
)

type declaredErrorType struct {
	typ         *apierror.Type
	description string // of the operation, from x-errors
}

type errorCatalog map[string]*apierror.Type

func newErrorCatalog(types []*apierror.Type) (errorCatalog, error) {
	if err := apierror.Validate(types...); err != nil {
		return nil, err
	}
	c := errorCatalog{}
	for _, t := range append(apierror.SharedTypes(), types...) {
		c[t.Slug] = t
	}
	return c, nil
}

func takesInput(item *openapi3.PathItem, op *openapi3.Operation) bool {
	return len(item.Parameters) > 0 || len(op.Parameters) > 0 || op.RequestBody != nil
}

// declared returns the error types declared by op, and whether op uses x-errors at all
func (c errorCatalog) declared(item *openapi3.PathItem, op *openapi3.Operation) ([]declaredErrorType, bool, error) {
	raw, ok := op.Extensions[ErrorsExtension]
	if !ok {
		return nil, false, nil
	}
	entries, ok := raw.([]any)
	if !ok {
		return nil, true, fmt.Errorf("%s must be a list", ErrorsExtension)
	}

	var declared []declaredErrorType
	seen := map[string]bool{}
	add := func(slug, description string) error {
		t, ok := c[slug]
		if !ok {
			return fmt.Errorf("unknown error type %q", slug)
		}
		if seen[slug] {
			return fmt.Errorf("error type %q is declared twice", slug)
		}
		seen[slug] = true
		if description == "" {
			description = t.Description
		}
		declared = append(declared, declaredErrorType{typ: t, description: description})
		return nil
	}

	// Requests which do not match the specification are rejected before reaching the handler
	if takesInput(item, op) {
		if err := add(apierror.InvalidRequest.Slug(), "The request does not match the specification of the operation, see the errors member."); err != nil {
			return nil, true, err
		}
	}
	for _, entry := range entries {
		var err error
		switch e := entry.(type) {
		case string:
			err = add(e, "")
		case map[string]any:
			slug, _ := e["type"].(string)
			description, _ := e["description"].(string)
			err = add(slug, description)
		default:
			err = fmt.Errorf("%s entries must be an error type slug or an object with a type", ErrorsExtension)
		}
		if err != nil {
			return nil, true, err
		}
	}
	return declared, true, nil
}

func (c errorCatalog) declaredByOperation(doc *openapi3.T) (map[*openapi3.Operation][]declaredErrorType, error) {
	declared := map[*openapi3.Operation][]declaredErrorType{}
	for path, item := range doc.Paths.Map() {
		for method, op := range item.Operations() {
			types, ok, err := c.declared(item, op)
			if err != nil {
				return nil, fmt.Errorf("%s %s (%s): %w", method, path, op.OperationID, err)
			}
			if ok {
				declared[op] = types
			}
		}
	}
	return declared, nil
}

func (c errorCatalog) problems() map[string]any {
	types := make(map[string]any, len(c))
	for slug, t := range c {
		entry := map[string]any{"status": t.Status(), "title": t.Title}
		if t.Parent != nil {
			entry["parent"] = t.Parent.Slug()
		}
		if t.Description != "" {
			entry["description"] = t.Description
		}
		types[slug] = entry
	}
	codes := map[string]any{}
	for code, message := range apierror.Codes() {
		codes[string(code)] = message
	}
	return map[string]any{"types": types, "codes": codes}
}

func problemSchemas() (problem, fieldError *openapi3.Schema) {
	fieldError = openapi3.NewObjectSchema()
	fieldError.Description = "A problem with one field of the request."
	fieldError.Required = []string{"code"}
	// Other members are allowed without additionalProperties, which client generators such as egoscale's turn into maps
	fieldError.Properties = openapi3.Schemas{
		"name":   openapi3.NewSchemaRef("", describe(openapi3.NewStringSchema(), "The path of the field, eg rules[0].action. Absent for a problem with the whole request.")),
		"in":     openapi3.NewSchemaRef("", describe(openapi3.NewStringSchema().WithEnum("body", "query", "path", "header", "cookie").WithDefault("body"), "Where the field is.")),
		"code":   openapi3.NewSchemaRef("", describe(openapi3.NewStringSchema(), "A stable token identifying the problem, see x-problems.")),
		"reason": openapi3.NewSchemaRef("", describe(openapi3.NewStringSchema(), "The default message of the code.")),
	}

	fieldErrors := openapi3.NewArraySchema()
	fieldErrors.Items = &openapi3.SchemaRef{Ref: "#/components/schemas/" + fieldErrorSchemaName, Value: fieldError}

	problem = openapi3.NewObjectSchema()
	problem.Description = "RFC 9457 problem details."
	problem.Required = []string{"type", "title", "status"}
	problem.Properties = openapi3.Schemas{
		"type":     openapi3.NewSchemaRef("", describe(openapi3.NewStringSchema().WithFormat("uri-reference"), "The problem type, see the description of the response for the possible values.")),
		"title":    openapi3.NewSchemaRef("", describe(openapi3.NewStringSchema(), "The summary of the problem type, the same for every occurrence.")),
		"status":   openapi3.NewSchemaRef("", describe(openapi3.NewIntegerSchema().WithMin(100).WithMax(599), "The http status code of the response.")),
		"detail":   openapi3.NewSchemaRef("", describe(openapi3.NewStringSchema(), "An explanation specific to this occurrence of the problem.")),
		"instance": openapi3.NewSchemaRef("", describe(openapi3.NewStringSchema().WithFormat("uri-reference"), "The request id.")),
		"errors":   openapi3.NewSchemaRef("", describe(fieldErrors, "The problems with the fields of the request.")),
	}
	return problem, fieldError
}

func describe(s *openapi3.Schema, description string) *openapi3.Schema {
	s.Description = description
	return s
}

// renderErrorResponses replaces x-errors by the error responses of each operation, described by the Problem schema
// generated from fxhttp.Error, and lists the error types of the service in x-problems
func renderErrorResponses(doc *openapi3.T, catalog errorCatalog) error {
	usesErrors := false
	for _, item := range doc.Paths.Map() {
		for _, op := range item.Operations() {
			if _, ok := op.Extensions[ErrorsExtension]; ok {
				usesErrors = true
			}
		}
	}
	if doc.Components == nil {
		doc.Components = &openapi3.Components{}
	}
	_, hasSchema := doc.Components.Schemas[problemSchemaName]
	if !usesErrors && !hasSchema {
		return nil
	}

	// The schemas are always the ones of fxhttp.Error, even when the spec describes them itself
	problem, fieldError := problemSchemas()
	if doc.Components.Schemas == nil {
		doc.Components.Schemas = openapi3.Schemas{}
	}
	doc.Components.Schemas[problemSchemaName] = openapi3.NewSchemaRef("", problem)
	doc.Components.Schemas[fieldErrorSchemaName] = openapi3.NewSchemaRef("", fieldError)
	schemaRef := &openapi3.SchemaRef{Ref: "#/components/schemas/" + problemSchemaName, Value: problem}
	if doc.Extensions == nil {
		doc.Extensions = map[string]any{}
	}
	doc.Extensions[ProblemsExtension] = catalog.problems()

	for path, item := range doc.Paths.Map() {
		for method, op := range item.Operations() {
			declared, ok, err := catalog.declared(item, op)
			if err != nil {
				return fmt.Errorf("%s %s (%s): %w", method, path, op.OperationID, err)
			}
			if !ok {
				continue
			}
			delete(op.Extensions, ErrorsExtension)

			byStatus := map[int][]declaredErrorType{}
			for _, p := range declared {
				byStatus[p.typ.Status()] = append(byStatus[p.typ.Status()], p)
			}
			for _, status := range slices.Sorted(maps.Keys(byStatus)) {
				code := strconv.Itoa(status)
				if op.Responses.Value(code) != nil {
					return fmt.Errorf("%s %s (%s): the %s response is declared both in responses and in %s", method, path, op.OperationID, code, ErrorsExtension)
				}
				op.Responses.Set(code, &openapi3.ResponseRef{Value: errorResponse(byStatus[status], schemaRef)})
			}
		}
	}
	return nil
}

func errorResponse(declared []declaredErrorType, schema *openapi3.SchemaRef) *openapi3.Response {
	slices.SortFunc(declared, func(a, b declaredErrorType) int { return cmp.Compare(a.typ.ID(), b.typ.ID()) })

	lines := make([]string, 0, len(declared))
	examples := openapi3.Examples{}
	for _, p := range declared {
		line := fmt.Sprintf("- `%s` (%s)", p.typ.ID(), p.typ.Title)
		if p.description != "" {
			line += ": " + p.description
		}
		lines = append(lines, line)
		examples[p.typ.Slug] = &openapi3.ExampleRef{Value: &openapi3.Example{
			Summary: p.typ.Title,
			Value:   map[string]any{"type": p.typ.ID(), "title": p.typ.Title, "status": p.typ.Status()},
		}}
	}

	description := "Possible error types:\n\n" + strings.Join(lines, "\n")
	media := openapi3.NewMediaType().WithSchemaRef(schema)
	media.Examples = examples
	return &openapi3.Response{
		Description: &description,
		Content:     openapi3.Content{fxhttp.ContentType: media},
	}
}
