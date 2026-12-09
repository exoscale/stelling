package openapi

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
)

type Spec struct {
	doc  *openapi3.T
	data []byte
	refs map[string][]byte
}

// LoadSpec loads the OpenAPI specification in data
// External references are resolved from refs, which maps a path suffix to the content of the referenced file,
// eg: {"publicapi/api.yaml": publicSpec} for `$ref: '../publicapi/api.yaml#/components/schemas/key-rotation-config'`
// This allows loading specifications embedded in the binary, without access to the filesystem
func LoadSpec(data []byte, refs map[string][]byte) (*Spec, error) {
	s := &Spec{data: data, refs: refs}
	doc, err := s.load()
	if err != nil {
		return nil, err
	}
	if err := doc.Validate(context.Background()); err != nil {
		return nil, fmt.Errorf("invalid OpenAPI spec: %w", err)
	}
	s.doc = doc
	return s, nil
}

func (s *Spec) load() (*openapi3.T, error) {
	loader := openapi3.NewLoader()
	if len(s.refs) > 0 {
		loader.IsExternalRefsAllowed = true
		loader.ReadFromURIFunc = func(_ *openapi3.Loader, uri *url.URL) ([]byte, error) {
			for suffix, data := range s.refs {
				if strings.HasSuffix(uri.Path, suffix) {
					return data, nil
				}
			}
			return nil, fmt.Errorf("unexpected external ref: %s", uri.String())
		}
	}
	return loader.LoadFromData(s.data)
}

// Document returns the loaded OpenAPI document
// It must not be modified
func (s *Spec) Document() *openapi3.T {
	return s.doc
}

// selfContainedDocument returns a fresh copy of the document in which every external reference is inlined
// An inlined component is named after its file and name, eg publicapi_api_success-response, so names never collide
func (s *Spec) selfContainedDocument() (*openapi3.T, error) {
	doc, err := s.load()
	if err != nil {
		return nil, err
	}
	doc.InternalizeRefs(context.Background(), openapi3.DefaultRefNameResolver)
	return doc, nil
}
