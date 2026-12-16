# API errors

This package defines the errors a service returns to its clients, independently of the transport.

Every service shares a small set of error types and field error codes. A service declares its own types, as
refinements of a shared one, in its domain layer. Any layer of the service can return them, and the transport modules
convert them to their wire format: `fxhttp` writes them as [RFC 9457 Problem Details](https://www.rfc-editor.org/rfc/rfc9457),
and the `fxhttp/openapi` package documents them in the rendered specifications.

The package has no dependencies, so the domain layer does not depend on any transport.

## Shared types and codes
The shared types (`InvalidRequest`, `NotFound`, `Conflict`, ...) and the codes of the field errors (`CodeRequired`,
`CodeTooLarge`, ...) are generated from `problems.json`, a copy of the table public-api publishes in its
specification as `x-problems`. public-api holds the reference: change the table there, not here.

Do not edit `problems.json` or `problems_gen.go` by hand. The `update-problems` workflow pulls the table from the
prod specification every day, regenerates the code and opens a PR when it changed, and CI fails when the generated
code does not match `problems.json`. To regenerate by hand:

```sh
curl -fsSL https://api-ch-gva-2.exoscale.com/v2/openapi.json | jq -S '."x-problems"' > fxhttp/apierror/problems.json
go generate ./fxhttp/apierror/...
```

Use `https://ppapi-ch-gva-2.exoscale.com/v2/openapi.json` to test a table deployed in preprod only, without
committing the result.

## Declaring error types

```go
var ErrKeyDisabled = apierror.NewType(apierror.Conflict, "kms/key-disabled",
	"The key is disabled.", "The operation is not allowed on a disabled key.")
```

* The parent is the shared type the type refines. It gives the status of its errors, and their meaning for the
  clients which do not know the service type
* The slug is returned to clients as the type `#/problems/kms/key-disabled`. It is `<service>/<name>` in kebab-case,
  with the same namespace for every type of the service, and must be stable
* The title is the summary of the type, the same for every occurrence. The description documents when it occurs

`NewType` registers the type, so the openapi package can document it, and `Types` returns the registered ones. It
panics when a type breaks these rules: declare the types as package variables, so the service doesn't start.

## Returning errors

The type can be returned as is, or used to create occurrences:

```go
return ErrKeyDisabled
return ErrKeyDisabled.Newf("key %q is disabled", id)
return ErrKeyDisabled.New("").WithCause(err) // the cause is never returned to clients

return apierror.InvalidRequest.WithFields(
	apierror.FieldOf(api.Fields.Coordinate, apierror.CodeRequired),
	apierror.FieldOf(api.Fields.Rules.At(i).Action, apierror.CodeUnknownValue),
)
```

Field errors name the field as the client sent it, eg `rules[0].action`, and never quote its value. Their reason is
the message of their code. A field error with an empty name is about the whole request.

Take the names from the vocabulary `apigen` generates from the specification (see the openapi package), so that a
misspelled or missing field can't compile. `F` and `FIn` remain for names which are not in a specification.

Shared types have no occurrence of their own: a service refines them with its types, or returns `InvalidRequest`
with the fields to fix. Add a detail for the client and a cause for the logs with `WithDetail` and `WithCause`:

```go
return apierror.InvalidRequest.WithFields(
	apierror.FieldOf(api.Fields.Usage, apierror.CodeNotAllowed),
	apierror.FieldOf(api.Fields.KeySpec, apierror.CodeNotAllowed),
).WithDetail("sign-verify usage is not supported with AES_256 key-spec").WithCause(err)
```

When an error is about a combination of fields, name each field of the request which takes part in it. Report every
independent problem of a request in one invalid request.

Errors which are not API errors are written as a 500 without detail. `InternalError(cause)` does the same while
keeping a recognizable API error at the top of the chain: clients never receive its cause.

`errors.Is(err, ErrKeyDisabled)` matches the type and any occurrence of it, and `errors.Is(err, apierror.Conflict)`
matches every type refining `Conflict`. `From` and `TypeOf` retrieve the API error of an error chain; errors which are
not API errors are `Internal`.

## Input errors

Some inputs can only be checked by the domain, eg a plaintext too long for the key, but the domain doesn't know which
fields of the request they come from. It returns an `InputError`, and the handler names the fields:

```go
// domain
var ErrPlaintextTooLong = apierror.NewInputError("plaintext too long for the key")

return ErrPlaintextTooLong.WithDetail("at most 4096 bytes")

// handler
return nil, apierror.InputFields{
	domain.ErrPlaintextTooLong: {apierror.FieldOf(api.Fields.Plaintext, apierror.CodeTooLong)},
}.InvalidRequestIfInputError(err)
```

`InvalidRequestIfInputError` returns other errors as is. Join independent input errors with `errors.Join`: they are
reported in one invalid request. An API error in the chain wins over the input errors, and an input error the handler
doesn't name is a bug, written as an internal error. `IsInputError` reports whether an error has input errors.

Responses have no service specific members, so that every service shares one Problem schema: put what the client
needs to know in the detail.
