package fxhttp

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.uber.org/fx"
	"go.uber.org/fx/fxevent"
	"go.uber.org/fx/fxtest"
	"go.uber.org/zap"
)

func TestModuleDrain(t *testing.T) {
	var drain *DrainState

	app := fxtest.New(
		t,
		fx.WithLogger(func() fxevent.Logger { return fxevent.NopLogger }),
		NewModule(&Server{Address: "localhost:0"}),
		fx.Provide(
			zap.NewNop,
			func() http.Handler { return http.NotFoundHandler() },
		),
		fx.Invoke(StartHttpServer),
		fx.Populate(&drain),
	)
	app.RequireStart()
	require.False(t, drain.IsDraining())

	app.RequireStop()
	require.True(t, drain.IsDraining(), "stopping the server should enter draining")
}

func TestModuleDrainDelayWhateverTheStopOrder(t *testing.T) {
	const delay = 100 * time.Millisecond
	app := fxtest.New(
		t,
		fx.WithLogger(func() fxevent.Logger { return fxevent.NopLogger }),
		NewModule(&Server{Address: "localhost:0", DrainDelay: delay}),
		NewModule(&Server{Address: "localhost:0"}, WithServerModuleName("admin")),
		fx.Provide(
			zap.NewNop,
			func() http.Handler { return http.NotFoundHandler() },
			fx.Annotate(func() http.Handler { return http.NotFoundHandler() }, fx.ResultTags(`name:"admin"`)),
		),
		// The admin server starts last, so it stops first and enters draining before the main server
		fx.Invoke(StartHttpServer),
		fx.Invoke(fx.Annotate(StartHttpServer, fx.ParamTags(``, `name:"admin"`))),
	)
	app.RequireStart()

	start := time.Now()
	app.RequireStop()
	require.GreaterOrEqual(t, time.Since(start), delay, "the main server must wait its drain delay")
}
