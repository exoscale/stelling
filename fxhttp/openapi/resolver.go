package openapi

import (
	"net/http"
	"slices"
	"strings"
)

const unmatchedOperationID = "unmatched"

// OperationResolver maps requests to the id of the OpenAPI operation they call
// Use its Resolve method as an fxhttp.RPCMethodMapper, to label the observability data with it
// Unlike the url path, the operation id has a bounded cardinality
type OperationResolver struct {
	surfaces  []*Surface
	specPaths map[string]string
}

func NewOperationResolver(surfaces []*Surface) (*OperationResolver, error) {
	r := &OperationResolver{specPaths: map[string]string{}}
	for _, s := range surfaces {
		if err := s.validate(); err != nil {
			return nil, err
		}
		if _, err := s.operationRouter(); err != nil {
			return nil, err
		}
		r.surfaces = append(r.surfaces, s)
		if s.ServeSpec {
			for _, p := range append([]string{s.basePath() + "/", s.specPath()}, s.SpecAliases...) {
				r.specPaths[p] = s.specOperationID()
			}
		}
	}
	// The most specific base path wins
	slices.SortFunc(r.surfaces, func(a, b *Surface) int {
		return len(b.basePath()) - len(a.basePath())
	})
	return r, nil
}

func (r *OperationResolver) Resolve(req *http.Request) string {
	if opID, ok := r.specPaths[req.URL.Path]; ok && (req.Method == http.MethodGet || req.Method == http.MethodHead) {
		return opID
	}

	for _, s := range r.surfaces {
		if base := s.basePath(); base != "" && !strings.HasPrefix(req.URL.Path, base+"/") {
			continue
		}
		router, _ := s.operationRouter() // built without error in NewOperationResolver
		route, _, err := router.FindRoute(req)
		if err != nil || route.Operation.OperationID == "" {
			return unmatchedOperationID
		}
		return route.Operation.OperationID
	}

	return unmatchedOperationID
}
