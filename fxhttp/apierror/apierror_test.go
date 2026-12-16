package apierror

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

var (
	ErrThingNotFound = NewType(NotFound, "things/not-found", "The thing is not found.", "The thing does not exist.")
	ErrThingLocked   = NewType(Conflict, "things/locked", "The thing is locked.", "The thing can not be modified right now.")
)

func TestTypes(t *testing.T) {
	require.Equal(t, "#/problems/things/not-found", ErrThingNotFound.ID())
	require.Equal(t, 404, ErrThingNotFound.Status(), "service types take the status of their parent")
	require.Equal(t, 400, InvalidRequest.Status())
}

func TestNewType(t *testing.T) {
	for name, tc := range map[string]struct {
		declare func()
		err     string
	}{
		"slug without namespace": {
			func() { _ = NewType(Conflict, "locked", "Locked", "Locked.") },
			`error type "locked": the slug must be <service>/<name>, in kebab-case`,
		},
		"slug not in kebab-case": {
			func() { _ = NewType(Conflict, "things/Locked", "Locked", "Locked.") },
			`error type "things/Locked": the slug must be <service>/<name>, in kebab-case`,
		},
		"another namespace": {
			func() { _ = NewType(Conflict, "other/locked", "Locked", "Locked.") },
			`error type "other/locked": every type of the service must be under the namespace "things"`,
		},
		"declared twice": {
			func() { _ = NewType(Conflict, "things/locked", "Locked", "Locked.") },
			`error type "things/locked" is declared twice`,
		},
		"no parent": {
			func() { _ = NewType(nil, "things/stuck", "Stuck", "Stuck.") },
			`error type "things/stuck": its parent must be a shared type, eg apierror.Conflict`,
		},
		"parent not from the table": {
			func() { _ = NewType(&SharedType{}, "things/stuck", "Stuck", "Stuck.") },
			`error type "things/stuck": its parent must be a shared type, eg apierror.Conflict`,
		},
		"no title": {
			func() { _ = NewType(Conflict, "things/stuck", "", "Stuck.") },
			`error type "things/stuck" requires a title and a description`,
		},
		"no description": {
			func() { _ = NewType(Conflict, "things/stuck", "Stuck", "") },
			`error type "things/stuck" requires a title and a description`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			require.PanicsWithError(t, tc.err, tc.declare)
		})
	}
	require.Equal(t, []*Type{ErrThingNotFound, ErrThingLocked}, Types(), "only the valid types are registered")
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
		require.Equal(t, "The thing is not found: store unavailable: connection refused", err.Error())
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
	require.False(t, Code{}.Known())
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
