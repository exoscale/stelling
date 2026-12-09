package apierror

import "strings"

// InputError is an input the domain rejects, for a reason only the domain can check, eg a plaintext too long for the
// key. The domain doesn't know which fields of the request the input comes from: the handler names them, see
// InputFields
// Declare its kinds as sentinels with NewInputError, return occurrences with WithDetail, and match them with
// errors.Is. Join independent input errors with errors.Join to report them at once
type InputError struct {
	kind   *InputError // nil for a kind
	msg    string
	Detail string
}

func NewInputError(msg string) *InputError {
	return &InputError{msg: msg}
}

// WithDetail returns an occurrence of the kind of e, explained to the client by detail
func (e *InputError) WithDetail(detail string) *InputError {
	return &InputError{kind: e.kindOf(), msg: e.msg, Detail: detail}
}

func (e *InputError) Error() string {
	if e.Detail != "" {
		return e.msg + ": " + e.Detail
	}
	return e.msg
}

func (e *InputError) Is(target error) bool {
	t, ok := target.(*InputError)
	return ok && t.kindOf() == e.kindOf()
}

func (e *InputError) kindOf() *InputError {
	if e.kind != nil {
		return e.kind
	}
	return e
}

// InputFields names, for each kind of InputError, the fields of the request its input comes from
type InputFields map[*InputError][]Field

// InvalidRequestIfInputError returns err as one invalid request naming the fields of all its input errors, or err as
// is when it has none. An input error whose kind f doesn't name is a bug: err is then an internal error
func (f InputFields) InvalidRequestIfInputError(err error) error {
	inputs := inputErrors(err)
	if len(inputs) == 0 {
		return err
	}
	var fields []Field
	var details []string
	for _, in := range inputs {
		named := f[in.kindOf()]
		if len(named) == 0 {
			return InternalError(err)
		}
		fields = append(fields, named...)
		if in.Detail != "" {
			details = append(details, in.Detail)
		}
	}
	return InvalidRequest.WithFields(fields...).WithDetail(strings.Join(details, "; ")).WithCause(err)
}

// IsInputError reports whether err has input errors, see inputErrors
func IsInputError(err error) bool {
	return len(inputErrors(err)) > 0
}

// inputErrors returns the input errors of err, or none when it has an API error: an API error wins over the input
// errors, eg an InternalError masking those of an inner layer
func inputErrors(err error) []*InputError {
	if From(err) != nil {
		return nil
	}
	var inputs []*InputError
	var walk func(error)
	walk = func(err error) {
		switch e := err.(type) {
		case *InputError:
			inputs = append(inputs, e)
		case interface{ Unwrap() []error }:
			for _, err := range e.Unwrap() {
				walk(err)
			}
		case interface{ Unwrap() error }:
			walk(e.Unwrap())
		}
	}
	walk(err)
	return inputs
}
