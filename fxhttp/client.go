package fxhttp

import (
	"crypto/tls"
	"net/http"
	"slices"
)

// ClientMiddleware wraps the transport of http clients, to process the requests they send
// Modules add them to the http_client_middleware value group. Middleware with a higher weight are closer to the network
// The http server has its own middleware, see Middleware
type ClientMiddleware struct {
	RoundTripper func(http.RoundTripper) http.RoundTripper
	Weight       int
}

// NewTransport returns a transport based on http.DefaultTransport with the given tls configuration,
// which is also able to reach servers listening on a unix domain socket, see UnixSocketURL
func NewTransport(tlsConf *tls.Config) *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.TLSClientConfig = tlsConf
	registerUnixSocketProtocol(t)
	return t
}

func WrapTransport(rt http.RoundTripper, middleware []*ClientMiddleware) http.RoundTripper {
	middleware = slices.DeleteFunc(slices.Clone(middleware), func(m *ClientMiddleware) bool { return m == nil })
	slices.SortFunc(middleware, func(a, b *ClientMiddleware) int { return b.Weight - a.Weight })
	for _, m := range middleware {
		rt = m.RoundTripper(rt)
	}
	return rt
}
