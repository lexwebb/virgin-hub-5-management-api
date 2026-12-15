// Package openapi loads and validates requests against the embedded Hub API spec.
package openapi

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/legacy"
)

//go:embed openapi.json
var specJSON []byte

// Endpoint describes one operation in the embedded OpenAPI document.
type Endpoint struct {
	Method      string
	Path        string
	OperationID string
	Summary     string
	Tags        []string
	Risk        string
}

type catalog struct {
	doc    *openapi3.T
	router routers.Router
}

var (
	loadOnce sync.Once
	loaded   *catalog
	loadErr  error
)

func load() (*catalog, error) {
	loadOnce.Do(func() {
		loader := openapi3.NewLoader()
		loader.IsExternalRefsAllowed = false
		doc, err := loader.LoadFromData(specJSON)
		if err != nil {
			loadErr = fmt.Errorf("parse embedded OpenAPI spec: %w", err)
			return
		}
		if err := doc.Validate(context.Background()); err != nil {
			loadErr = fmt.Errorf("validate embedded OpenAPI spec: %w", err)
			return
		}
		// Use a stable dummy host for matching so the spec's default LAN IP does
		// not constrain users who configure a different Hub address.
		doc.Servers = openapi3.Servers{&openapi3.Server{URL: "https://hub5.invalid/rest/v1"}}
		router, err := legacy.NewRouter(doc)
		if err != nil {
			loadErr = fmt.Errorf("build OpenAPI route table: %w", err)
			return
		}
		loaded = &catalog{doc: doc, router: router}
	})
	return loaded, loadErr
}

// Validate checks a method, path, query, path parameters, and JSON body against
// the embedded OpenAPI document before any request is sent to the Hub.
func Validate(method, path string, body []byte) (string, error) {
	c, err := load()
	if err != nil {
		return "", err
	}
	method = strings.ToUpper(method)
	if !strings.HasPrefix(path, "/") || strings.HasPrefix(path, "//") {
		return "", fmt.Errorf("API path must start with one slash")
	}
	u, err := url.Parse("https://hub5.invalid/rest/v1" + path)
	if err != nil || u.Host != "hub5.invalid" {
		return "", fmt.Errorf("invalid API path %q", path)
	}
	var bodyReader *bytes.Reader
	if body != nil {
		bodyReader = bytes.NewReader(body)
	}
	var request *http.Request
	if bodyReader == nil {
		request, err = http.NewRequest(method, u.String(), nil)
	} else {
		request, err = http.NewRequest(method, u.String(), bodyReader)
		request.Header.Set("Content-Type", "application/json")
	}
	if err != nil {
		return "", fmt.Errorf("build request for OpenAPI validation: %w", err)
	}
	route, pathParams, err := c.router.FindRoute(request)
	if err != nil {
		return "", fmt.Errorf("no documented %s operation for %s: %w", method, path, err)
	}
	input := &openapi3filter.RequestValidationInput{
		Request:    request,
		PathParams: pathParams,
		Route:      route,
		Options: &openapi3filter.Options{
			AuthenticationFunc:                openapi3filter.NoopAuthenticationFunc,
			RejectWhenRequestBodyNotSpecified: true,
			MultiError:                        true,
		},
	}
	if err := openapi3filter.ValidateRequest(context.Background(), input); err != nil {
		return "", fmt.Errorf("request does not match the OpenAPI spec: %w", err)
	}
	risk, ok := route.Operation.Extensions["x-risk"].(string)
	if !ok || (risk != "read-only" && risk != "normal" && risk != "disruptive" && risk != "destructive") {
		return "", fmt.Errorf("OpenAPI operation %s %s has no valid x-risk label", method, route.Path)
	}
	return risk, nil
}

// Endpoints returns the operations documented by the embedded OpenAPI file.
func Endpoints() ([]Endpoint, error) {
	c, err := load()
	if err != nil {
		return nil, err
	}
	var endpoints []Endpoint
	for path, item := range c.doc.Paths.Map() {
		for method, operation := range item.Operations() {
			endpoints = append(endpoints, Endpoint{
				Method:      strings.ToUpper(method),
				Path:        path,
				OperationID: operation.OperationID,
				Summary:     operation.Summary,
				Tags:        append([]string(nil), operation.Tags...),
				Risk:        riskLabel(operation),
			})
		}
	}
	return endpoints, nil
}

func riskLabel(operation *openapi3.Operation) string {
	if risk, ok := operation.Extensions["x-risk"].(string); ok {
		return risk
	}
	return "unlabeled"
}
