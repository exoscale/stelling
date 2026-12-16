// Package apierror defines the errors a service returns to its clients, independently of the transport
//
// The types shared by every service, and the codes of the field errors, are generated from problems.json, a copy of
// the table public-api publishes in its specification. A service declares its own types as refinements of a shared
// one, and returns occurrences of them from any layer. fxhttp writes them as RFC 9457 Problem Details, and the
// openapi package documents them in the specifications
// The package has no dependencies, so it can be used in the domain layer of a service
package apierror

//go:generate go run ./gen problems.json problems_gen.go

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// Type is an error type. The types of a service are its sentinels, matched with errors.Is. Declare them with NewType
type Type struct { //nolint:errname // the type is its own sentinel, like egoscale's ProblemType
	// Slug identifies the type: clients receive it as the type "#/problems/<slug>", so it must be stable
	Slug        string
	Parent      *SharedType
	Title       string
	Description string

	status int
	shared *SharedType // set on the types of SharedType
}

func (t *Type) ID() string {
	return "#/problems/" + t.Slug
}

func (t *Type) Status() int {
	if t.Parent != nil {
		return t.Parent.t.status
	}
	return t.status
}

func (t *Type) Shared() *SharedType {
	if t.Parent != nil {
		return t.Parent
	}
	return t.shared
}

func (t *Type) Error() string {
	return t.Title
}

// Is matches the shared type t refines, so that errors.Is(err, apierror.Conflict) matches every conflict
func (t *Type) Is(target error) bool {
	s, ok := target.(*SharedType)
	return ok && t.Shared() == s
}

func (t *Type) New(detail string) *Error {
	return &Error{Type: t, Detail: detail}
}

func (t *Type) Newf(format string, args ...any) *Error {
	return t.New(fmt.Sprintf(format, args...))
}

func (t *Type) WithFields(fields ...Field) *Error {
	return &Error{Type: t, Fields: fields}
}

func (t *Type) apiType() *Type { return t }

// SharedType wraps the Type, so that only the shared types can be the parent of a type
type SharedType struct { //nolint:errname // a target of errors.Is, like Type
	t Type
}

func newShared(slug string, status int, title string) *SharedType {
	s := &SharedType{t: Type{Slug: slug, status: status, Title: title}}
	s.t.shared = s
	return s
}

func (s *SharedType) Slug() string  { return s.t.Slug }
func (s *SharedType) ID() string    { return s.t.ID() }
func (s *SharedType) Status() int   { return s.t.status }
func (s *SharedType) Title() string { return s.t.Title }
func (s *SharedType) Error() string { return s.t.Title }

func (s *SharedType) WithFields(fields ...Field) *Error {
	return s.t.WithFields(fields...)
}

func (s *SharedType) apiType() *Type { return &s.t }

func InternalError(cause error) *Error {
	return &Error{Type: &Internal.t, Cause: cause}
}

func SharedTypes() []*Type {
	return slices.Clone(sharedTypes)
}

const slugSegment = `[a-z0-9]+(-[a-z0-9]+)*`

var serviceSlug = regexp.MustCompile(`^` + slugSegment + `/` + slugSegment + `$`)

var registry struct {
	sync.Mutex
	types []*Type
}

// NewType declares an error type of the service and registers it, see Types. Declare the types as package variables:
//
//	var ErrKeyDisabled = apierror.NewType(apierror.Conflict, "kms/key-disabled", "Key is disabled", "The operation is not allowed on a disabled key.")
//
// It panics, so a mistake stops the service when it starts, unless the slug is <service>/<name> in kebab-case, under
// the namespace of the types declared before, and not declared yet, the parent is a shared type, and the title and
// description are set
func NewType(parent *SharedType, slug, title, description string) *Type {
	t := &Type{Slug: slug, Parent: parent, Title: title, Description: description}
	registry.Lock()
	defer registry.Unlock()
	if err := validate(t, registry.types); err != nil {
		panic(err)
	}
	registry.types = append(registry.types, t)
	return t
}

// Types returns the error types declared with NewType, in their order of declaration
func Types() []*Type {
	registry.Lock()
	defer registry.Unlock()
	return slices.Clone(registry.types)
}

func validate(t *Type, declared []*Type) error {
	if !serviceSlug.MatchString(t.Slug) {
		return fmt.Errorf("error type %q: the slug must be <service>/<name>, in kebab-case", t.Slug)
	}
	ns, _, _ := strings.Cut(t.Slug, "/")
	for _, d := range declared {
		if d.Slug == t.Slug {
			return fmt.Errorf("error type %q is declared twice", t.Slug)
		}
		if dns, _, _ := strings.Cut(d.Slug, "/"); dns != ns {
			return fmt.Errorf("error type %q: every type of the service must be under the namespace %q", t.Slug, dns)
		}
	}
	if t.Parent == nil || t.Parent.t.shared != t.Parent {
		return fmt.Errorf("error type %q: its parent must be a shared type, eg apierror.Conflict", t.Slug)
	}
	if t.Title == "" || t.Description == "" {
		return fmt.Errorf("error type %q requires a title and a description", t.Slug)
	}
	return nil
}

// Code is the code of a field error. Its value is unexported, so a call site can only use the codes of the table
type Code struct{ s string }

func (c Code) String() string { return c.s }

func (c Code) MarshalText() ([]byte, error) { return []byte(c.s), nil }

// UnmarshalText accepts any code, so that the field errors of other services can be read
func (c *Code) UnmarshalText(text []byte) error {
	c.s = string(text)
	return nil
}

func (c Code) Known() bool {
	_, ok := codeMessages[c]
	return ok
}

func (c Code) Reason(name string) string {
	if name == "" {
		name = "the request"
	}
	return strings.ReplaceAll(codeMessages[c], "{name}", name)
}

func Codes() map[Code]string {
	return maps.Clone(codeMessages)
}

type Field struct {
	Name   string `json:"name,omitempty"`
	In     string `json:"in,omitempty"`
	Code   Code   `json:"code"`
	Reason string `json:"reason,omitempty"`
}

func F(name string, code Code) Field {
	return FIn("", name, code)
}

func FIn(in, name string, code Code) Field {
	return Field{Name: name, In: in, Code: code, Reason: code.Reason(name)}
}

type FieldName struct {
	in, name string
}

// NewFieldName is exported for the generated vocabularies only: elsewhere, take the name from the vocabulary
func NewFieldName(in, name string) FieldName {
	return FieldName{in: in, name: name}
}

func (n FieldName) fieldName() FieldName { return n }

func (n FieldName) Name() string { return n.name }

// FieldNamer's method is unexported so that only vocabularies implement it, and a misspelled field doesn't compile
type FieldNamer interface {
	fieldName() FieldName
}

func FieldOf(n FieldNamer, code Code) Field {
	f := n.fieldName()
	return FIn(f.in, f.name, code)
}

type Error struct {
	Type   *Type
	Detail string
	Fields []Field
	Cause  error
}

func (e *Error) Error() string {
	parts := []string{"error"}
	if e.Type != nil {
		parts[0] = e.Type.Title
	}
	if e.Detail != "" {
		parts = append(parts, e.Detail)
	}
	for _, f := range e.Fields {
		parts = append(parts, f.Reason)
	}
	if e.Cause != nil {
		parts = append(parts, e.Cause.Error())
	}
	if len(parts) > 1 {
		parts[0] = strings.TrimSuffix(parts[0], ".")
	}
	return strings.Join(parts, ": ")
}

func (e *Error) Unwrap() error {
	return e.Cause
}

func (e *Error) Is(target error) bool {
	return e.Type != nil && (target == error(e.Type) || e.Type.Is(target))
}

func (e *Error) WithDetail(detail string) *Error {
	c := *e
	c.Detail = detail
	return &c
}

func (e *Error) WithCause(cause error) *Error {
	c := *e
	c.Cause = cause
	return &c
}

func (e *Error) WithFields(fields ...Field) *Error {
	c := *e
	c.Fields = append(slices.Clone(e.Fields), fields...)
	return &c
}

// typed are the types, which can also be returned on their own
type typed interface {
	error
	apiType() *Type
}

func From(err error) *Error {
	if e, ok := errors.AsType[*Error](err); ok {
		return e
	}
	if t, ok := errors.AsType[typed](err); ok {
		return &Error{Type: t.apiType()}
	}
	return nil
}

func TypeOf(err error) *Type {
	if e := From(err); e != nil && e.Type != nil {
		return e.Type
	}
	return &Internal.t
}
