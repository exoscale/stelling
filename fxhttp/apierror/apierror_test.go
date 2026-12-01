package apierror

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

var (
	ErrThingNotFound = &Type{Slug: "things/not-found", Parent: NotFound, Title: "The thing is not found.", Description: "The thing does not exist."}
	ErrThingLocked   = &Type{Slug: "things/locked", Parent: Conflict, Title: "The thing is locked."}
)

func TestTypes(t *testing.T) {
	require.Equal(t, "#/problems/things/not-found", ErrThingNotFound.ID())
	require.Equal(t, 404, ErrThingNotFound.Status(), "service types take the status of their parent")
	require.Equal(t, 400, InvalidRequest.Status())
}

func TestValidate(t *testing.T) {
	require.NoError(t, Validate(ErrThingNotFound, ErrThingLocked))

	for name, tc := range map[string]struct {
		types []*Type
		err   string
	}{
		"slug without namespace":    {[]*Type{{Slug: "locked", Parent: Conflict, Title: "Locked"}}, "<service>/<name>"},
		"slug not in kebab-case":    {[]*Type{{Slug: "things/Locked", Parent: Conflict, Title: "Locked"}}, "<service>/<name>"},
		"several namespaces":        {[]*Type{ErrThingLocked, {Slug: "other/locked", Parent: Conflict, Title: "Locked"}}, `under the namespace "things"`},
		"declared twice":            {[]*Type{ErrThingLocked, ErrThingLocked}, "declared twice"},
		"no parent":                 {[]*Type{{Slug: "things/locked", Title: "Locked"}}, "parent must be a shared type"},
		"parent not from the table": {[]*Type{{Slug: "things/stuck", Parent: &SharedType{}, Title: "Stuck"}}, "parent must be a shared type"},
		"no title":                  {[]*Type{{Slug: "things/locked", Parent: Conflict}}, "requires a title"},
	} {
		t.Run(name, func(t *testing.T) {
			require.ErrorContains(t, Validate(tc.types...), tc.err)
		})
	}
}

func TestSentinels(t *testing.T) {
	t.Run("Should match occurrences of the same type", func(t *testing.T) {
		err := fmt.Errorf("lookup: %w", ErrThingNotFound.New("thing 42"))
		require.ErrorIs(t, err, ErrThingNotFound)
		require.NotErrorIs(t, err, ErrThingLocked)
	})

	t.Run("Should format the detail", func(t *testing.T) {
		err := ErrThingLocked.Newf("locked by migration %d", 42)
		require.Equal(t, "locked by migration 42", err.Detail)
		require.ErrorIs(t, err, ErrThingLocked)
	})

	t.Run("Should match the shared type of the type", func(t *testing.T) {
		require.ErrorIs(t, ErrThingLocked.New(""), Conflict)
		require.ErrorIs(t, ErrThingLocked, Conflict)
		require.NotErrorIs(t, ErrThingLocked.New(""), NotFound)
		require.ErrorIs(t, InvalidRequest.WithFields(F("name", CodeRequired)), InvalidRequest)
	})

	t.Run("Should keep the cause in the chain", func(t *testing.T) {
		cause := errors.New("connection refused")
		err := ErrThingNotFound.New("store unavailable").WithCause(cause)
		require.ErrorIs(t, err, cause)
		require.Equal(t, "The thing is not found.: store unavailable: connection refused", err.Error())
	})
}

func TestFields(t *testing.T) {
	err := InvalidRequest.WithFields(F("rules[0].action", CodeNotAllowed), FIn("query", "scope", CodeUnknownValue))
	require.Equal(t, []Field{
		{Name: "rules[0].action", Code: CodeNotAllowed, Reason: "rules[0].action is not allowed here"},
		{Name: "scope", In: "query", Code: CodeUnknownValue, Reason: "scope holds an unsupported value"},
	}, err.Fields)
	require.Equal(t, "the request is not valid", CodeInvalidData.Reason(""), "form level errors have no name")
	require.True(t, CodeRequired.Known())
	require.False(t, Code("bad").Known())
}

func TestAccessors(t *testing.T) {
	err := fmt.Errorf("wrapped: %w", ErrThingLocked.New("migration running"))

	require.Equal(t, "migration running", From(err).Detail)
	require.Equal(t, ErrThingLocked, TypeOf(err))

	require.Equal(t, ErrThingLocked, TypeOf(fmt.Errorf("wrapped: %w", ErrThingLocked)), "a type can be returned on its own")
	require.Nil(t, From(errors.New("plain")))
	require.Equal(t, Internal, TypeOf(errors.New("plain")).Shared(), "errors which are not API errors are internal")
}

func TestErrorWithFields(t *testing.T) {
	err := ErrThingLocked.New("the name is taken").WithFields(F("name", CodeAlreadyExists))
	require.Equal(t, "the name is taken", err.Detail)
	require.Equal(t, []Field{F("name", CodeAlreadyExists)}, err.Fields)
}

func TestInternalError(t *testing.T) {
	cause := ErrThingLocked.New("the cause is an API error")
	err := InternalError(cause)
	require.Equal(t, Internal, TypeOf(err).Shared(), "the internal error is found before its cause")
	require.Empty(t, err.Detail)
	require.ErrorIs(t, err, ErrThingLocked)
}
