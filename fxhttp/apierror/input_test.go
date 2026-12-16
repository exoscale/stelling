package apierror

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

var (
	errNameTaken = NewInputError("name taken")
	errTooBig    = NewInputError("too big")
)

func TestInvalidRequestIfInputError(t *testing.T) {
	fields := InputFields{
		errNameTaken: {F("name", CodeNotAllowed)},
		errTooBig:    {F("size", CodeTooLarge)},
	}

	t.Run("Should name the fields of an input error", func(t *testing.T) {
		err := fmt.Errorf("create: %w", errNameTaken.WithDetail("thing is taken"))
		require.True(t, IsInputError(err))
		e := From(fields.InvalidRequestIfInputError(err))
		require.Equal(t, InvalidRequest.ID(), e.Type.ID())
		require.Equal(t, []Field{F("name", CodeNotAllowed)}, e.Fields)
		require.Equal(t, "thing is taken", e.Detail)
		require.ErrorIs(t, e, errNameTaken)
	})

	t.Run("Should report joined input errors at once", func(t *testing.T) {
		err := errors.Join(errNameTaken.WithDetail("thing is taken"), errTooBig.WithDetail("at most 10"))
		e := From(fields.InvalidRequestIfInputError(err))
		require.Equal(t, []Field{F("name", CodeNotAllowed), F("size", CodeTooLarge)}, e.Fields)
		require.Equal(t, "thing is taken; at most 10", e.Detail)
	})

	t.Run("Should return other errors as is", func(t *testing.T) {
		plain := errors.New("store down")
		require.Same(t, plain, fields.InvalidRequestIfInputError(plain))
		require.Nil(t, fields.InvalidRequestIfInputError(nil))
	})

	t.Run("Should let an API error win over input errors", func(t *testing.T) {
		masked := InternalError(errNameTaken)
		require.False(t, IsInputError(masked))
		require.Same(t, masked, fields.InvalidRequestIfInputError(masked))

		joined := errors.Join(errTooBig, ErrThingNotFound)
		require.Same(t, joined, fields.InvalidRequestIfInputError(joined))
	})

	t.Run("Should be an internal error when the handler doesn't name an input error", func(t *testing.T) {
		err := InputFields{errNameTaken: {F("name", CodeNotAllowed)}}.InvalidRequestIfInputError(errTooBig)
		require.Equal(t, Internal.ID(), TypeOf(err).ID())
	})
}
