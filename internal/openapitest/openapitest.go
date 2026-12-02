// Package openapitest gives contract tests the product API contract. They
// load the bundle that the Web client's types come from (api.Bundle), so a
// server that passes them answers what the Web client compiles against. The
// split source would need kin-openapi to resolve references across files the
// way Redocly CLI does; the bundle has none, and `make check` keeps it equal
// to the source.
package openapitest

import (
	"context"
	"maps"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	legacyrouter "github.com/getkin/kin-openapi/routers/legacy"

	"github.com/zhongwater123/A-NAS/api"
)

// The contract is parsed and validated once per test binary: tests only read
// it, and kin-openapi keeps its compiled patterns in a sync.Map.
var (
	contract = sync.OnceValues(func() (*openapi3.T, error) {
		document, err := openapi3.NewLoader().LoadFromData(api.Bundle)
		if err != nil {
			return nil, err
		}
		return document, document.Validate(context.Background())
	})
	router = sync.OnceValues(func() (routers.Router, error) {
		document, err := contract()
		if err != nil {
			return nil, err
		}
		return legacyrouter.NewRouter(document)
	})
)

// Document returns the contract, validated.
func Document(t testing.TB) *openapi3.T {
	t.Helper()
	document, err := contract()
	if err != nil {
		t.Fatalf("load OpenAPI document: %v", err)
	}
	return document
}

// Router returns a router that finds the contract's operation for a request.
func Router(t testing.TB) routers.Router {
	t.Helper()
	found, err := router()
	if err != nil {
		t.Fatalf("create OpenAPI router: %v", err)
	}
	return found
}

// Check fails the test unless request and the response it got keep to the
// contract. Serving consumes a request's body, so request is a second one
// made the same way.
func Check(t testing.TB, request *http.Request, recorder *httptest.ResponseRecorder) {
	t.Helper()
	route, params, err := Router(t).FindRoute(request)
	if err != nil {
		t.Fatalf("find OpenAPI route for %s %s: %v", request.Method, request.URL.Path, err)
	}
	input := &openapi3filter.RequestValidationInput{Request: request, PathParams: params, Route: route, Options: &openapi3filter.Options{
		AuthenticationFunc: func(context.Context, *openapi3filter.AuthenticationInput) error { return nil },
	}}
	if err := openapi3filter.ValidateRequest(context.Background(), input); err != nil {
		t.Fatalf("validate %s %s request: %v", request.Method, request.URL.Path, err)
	}
	// A status the contract does not declare for the operation fails too.
	response := &openapi3filter.ResponseValidationInput{RequestValidationInput: input, Status: recorder.Code, Header: recorder.Header(),
		Options: &openapi3filter.Options{IncludeResponseStatus: true}}
	response.SetBodyBytes(recorder.Body.Bytes())
	if err := openapi3filter.ValidateResponse(context.Background(), response); err != nil {
		t.Fatalf("validate %s %s response: %v", request.Method, request.URL.Path, err)
	}
	Record(route, recorder.Code)
}

// The ways an answer a tool got can leave the contract (Answer).
const (
	// UndeclaredStatus: the contract declares no such status for the operation.
	UndeclaredStatus = "undeclared status"
	// WrongBody: the status is declared, and the body or the headers are not
	// what the contract says of it.
	WrongBody = "wrong body"
)

// Answer checks the answer to a request that a tool made from the contract
// (internal/httpapi runs one over every operation): the status has to be one
// the contract declares for the operation, and the body what it says of that
// status. It returns the operation, as WithoutSuccess names it, and, for an
// answer that leaves the contract, in which way and the validator's words.
// An answer that keeps to it is recorded as one Check accepted is. The request
// is not checked: the tool made it from the contract, and how the server
// takes what the contract allows is what is asked here.
func Answer(method, target string, status int, header http.Header, body []byte) (operation, kind, detail string, err error) {
	request, route, params, err := find(method, target)
	if err != nil {
		return "", "", "", err
	}
	operation = route.Method + " " + route.Path
	if route.Operation.Responses.Status(status) == nil && route.Operation.Responses.Default() == nil {
		return operation, UndeclaredStatus, "", nil
	}
	response := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{Request: request, PathParams: params, Route: route},
		Status:                 status, Header: header, Options: &openapi3filter.Options{IncludeResponseStatus: true},
	}
	response.SetBodyBytes(body)
	if err := openapi3filter.ValidateResponse(context.Background(), response); err != nil {
		return operation, WrongBody, err.Error(), nil
	}
	Record(route, status)
	return operation, "", "", nil
}

// OperationOf names the contract's operation that a request for target (a
// path and its query) is for, as WithoutSuccess names it.
func OperationOf(method, target string) (string, error) {
	_, route, _, err := find(method, target)
	if err != nil {
		return "", err
	}
	return route.Method + " " + route.Path, nil
}

func find(method, target string) (*http.Request, *routers.Route, map[string]string, error) {
	document, err := contract()
	if err != nil {
		return nil, nil, nil, err
	}
	// The router matches a request against the address of the contract's
	// server, wherever the Product Service that answered listens.
	if len(document.Servers) > 0 {
		target = strings.TrimSuffix(document.Servers[0].URL, "/") + target
	}
	request, err := http.NewRequest(method, target, nil)
	if err != nil {
		return nil, nil, nil, err
	}
	found, err := router()
	if err != nil {
		return nil, nil, nil, err
	}
	route, params, err := found.FindRoute(request)
	return request, route, params, err
}

// Operations lists every operation of the contract, as WithoutSuccess names
// them.
func Operations() ([]string, error) {
	document, err := contract()
	if err != nil {
		return nil, err
	}
	var operations []string
	for path, item := range document.Paths.Map() {
		for method := range item.Operations() {
			operations = append(operations, method+" "+path)
		}
	}
	slices.Sort(operations)
	return operations, nil
}

// declaresSuccess tells whether the contract has a 2xx answer for the
// operation. An upgrade to a WebSocket (101) has none, nor has an endpoint
// whose successful answers a protocol of its own describes: there is no
// success to check against the contract.
func declaresSuccess(operation *openapi3.Operation) bool {
	for status := range operation.Responses.Map() {
		if strings.HasPrefix(status, "2") {
			return true
		}
	}
	return false
}

// checked holds, per operation, the statuses of the exchanges checked
// against the contract in this test binary.
var checked = struct {
	sync.Mutex
	statuses map[string]map[int]bool
}{statuses: map[string]map[int]bool{}}

// Record notes that an exchange on route answered status and kept to the
// contract.
func Record(route *routers.Route, status int) {
	operation := route.Method + " " + route.Path
	checked.Lock()
	defer checked.Unlock()
	if checked.statuses[operation] == nil {
		checked.statuses[operation] = map[int]bool{}
	}
	checked.statuses[operation][status] = true
}

// WithoutSuccess lists, sorted by path, the contract's operations that no
// checked exchange answered with a 2xx status (#273), of those the contract
// declares one for.
func WithoutSuccess() ([]string, error) {
	document, err := contract()
	if err != nil {
		return nil, err
	}
	checked.Lock()
	defer checked.Unlock()
	var missing []string
	for path, item := range document.Paths.Map() {
		for method, declared := range item.Operations() {
			operation := method + " " + path
			if !declaresSuccess(declared) {
				continue
			}
			if !slices.ContainsFunc(slices.Collect(maps.Keys(checked.statuses[operation])), func(status int) bool { return status >= 200 && status < 300 }) {
				missing = append(missing, operation)
			}
		}
	}
	slices.SortFunc(missing, func(a, b string) int {
		return strings.Compare(a[strings.IndexByte(a, ' '):], b[strings.IndexByte(b, ' '):])
	})
	return missing, nil
}
