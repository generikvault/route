package generated_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	generated "github.com/generikvault/route/internal/fixture/api"
	"github.com/generikvault/route/internal/fixture/model"
)

func ExampleHandler() {
	request := httptest.NewRequest(http.MethodGet, "/id/hello%2Fworld", nil)
	response := httptest.NewRecorder()
	generated.Handler().ServeHTTP(response, request)
	fmt.Print(response.Body.String())
	// Output: "hello/world"
}

func TestGeneratedRoutes(t *testing.T) {
	handler := generated.Handler()
	for _, tt := range []struct {
		name, method, path, body, response string
		status                             int
		newsID                             int
		events                             []string
	}{
		{name: "named path", method: "POST", path: "/news-id/42", status: 200, newsID: 42},
		{name: "GoDoc path", method: "POST", path: "/module/12/monitor/34", status: 200, response: `"12/34"`, events: []string{"encode"}},
		{name: "fixed marker and no result", method: "GET", path: "/HELLO", status: 200},
		{name: "getter path", method: "GET", path: "/gitlab", response: `"event"`, status: 200, events: []string{"encode"}},
		{name: "escaped slash", method: "GET", path: "/id/a%2Fb", response: `"a/b"`, status: 200, events: []string{"encode"}},
		{name: "fixed precedence", method: "GET", path: "/id/FEATURED", response: `"fixed"`, status: 200, events: []string{"encode"}},
		{name: "remainder", method: "GET", path: "/files/a%2Fb/c", response: `["a/b","c"]`, status: 200, events: []string{"encode"}},
		{name: "empty remainder", method: "GET", path: "/files", response: "null", status: 200, events: []string{"encode"}},
		{name: "anonymous generic result", method: "POST", path: "/", body: `{"Left":4,"Right":2,"tag":"data","Nested":{"Value":6}}`, response: `{"Total":12}`, status: 200, events: []string{"generic body", "encode"}},
		{name: "concrete before generic and type only", method: "PUT", path: "/", body: "12", response: "12", status: 200, events: []string{"concrete body", "encode"}},
		{name: "typed query", method: "GET", path: "/filters?user-id=17&on=true&label=a&label=b", response: `"17:true:[a b]:true"`, status: 200, events: []string{"encode"}},
		{name: "query missing values", method: "GET", path: "/filters?user-id=1", response: `"1:false:[]:true"`, status: 200, events: []string{"encode"}},
		{name: "getter conversion", method: "POST", path: "/news-id/oops", status: 422, events: []string{"error"}},
		{name: "query conversion", method: "GET", path: "/filters?user-id=x", status: 422, events: []string{"error"}},
		{name: "query required", method: "GET", path: "/filters", status: 422, events: []string{"error"}},
		{name: "query repeated scalar", method: "GET", path: "/filters?user-id=1&on=true&on=false", status: 422, events: []string{"error"}},
		{name: "receiver", method: "DELETE", path: "/remove", status: 200, events: []string{"service", "receiver"}},
		{name: "HEAD fallback", method: "HEAD", path: "/fallback", status: 200, events: []string{"open probe", "close probe"}},
		{name: "explicit HEAD", method: "HEAD", path: "/status", status: 200, events: []string{"explicit head"}},
		{name: "no method negotiation", method: "PUT", path: "/hello", status: 404, response: "not found"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			response, trace := serve(handler, tt.method, tt.path, tt.body, "")
			if response.Code != tt.status || trace.NewsID != tt.newsID {
				t.Fatalf("status %d, news ID %d, body %q", response.Code, trace.NewsID, response.Body)
			}
			if tt.status != 422 && strings.TrimSpace(response.Body.String()) != tt.response {
				t.Fatalf("body %q, want %q", response.Body.String(), tt.response)
			}
			var events []string
			if tt.status != 404 {
				events = append([]string{"outer", "inner"}, tt.events...)
			}
			if !slices.Equal(trace.Events, events) {
				t.Fatalf("events %v, want %v", trace.Events, events)
			}
		})
	}
}

func TestCallbackScopes(t *testing.T) {
	handler := generated.Handler()
	for _, tt := range []struct {
		fail   string
		errors []error
		events []string
	}{
		{events: []string{"open probe", "open store", "handler", "close store", "close probe", "encode"}},
		{fail: "getter", errors: []error{model.ErrGetter}, events: []string{"open probe", "error"}},
		{fail: "handler", errors: []error{model.ErrHandler}, events: []string{"open probe", "open store", "handler", "close store", "close probe", "error"}},
		{fail: "close", errors: []error{model.ErrClose}, events: []string{"open probe", "open store", "handler", "close store", "close probe", "error"}},
		{fail: "both", errors: []error{model.ErrHandler, model.ErrClose}, events: []string{"open probe", "open store", "handler", "close store", "close probe", "error"}},
		{fail: "swallow", errors: []error{model.ErrHandler}, events: []string{"open probe", "open store", "handler", "close store", "close probe", "error"}},
		{fail: "skip", events: []string{"open probe", "close probe"}},
	} {
		t.Run(tt.fail, func(t *testing.T) {
			response, trace := serve(handler, "PATCH", "/work", "", tt.fail)
			if len(tt.errors) == 0 {
				expected := "42\n"
				if tt.fail == "skip" {
					expected = ""
				}
				if response.Code != 200 || response.Body.String() != expected {
					t.Fatalf("status %d, body %q", response.Code, response.Body)
				}
			} else if response.Code != 422 {
				t.Fatalf("status %d, body %q", response.Code, response.Body)
			}
			for _, wanted := range tt.errors {
				if !errors.Is(trace.Error, wanted) {
					t.Errorf("%v should wrap %v", trace.Error, wanted)
				}
			}
			if events := append([]string{"outer", "inner"}, tt.events...); !slices.Equal(trace.Events, events) {
				t.Fatalf("events %v, want %v", trace.Events, events)
			}
		})
	}
}

func TestEncoderErrors(t *testing.T) {
	handler := generated.Handler()
	for _, tt := range []struct {
		fail   string
		status int
		body   string
	}{
		{fail: "encode", status: 422},
		{fail: "partial", status: 200, body: "partial"},
	} {
		t.Run(tt.fail, func(t *testing.T) {
			response, trace := serve(handler, "GET", "/id/value", "", tt.fail)
			if response.Code != tt.status || (tt.body != "" && response.Body.String() != tt.body) {
				t.Fatalf("status %d, body %q", response.Code, response.Body)
			}
			if !errors.Is(trace.Error, model.ErrEncode) || !slices.Equal(trace.Events, []string{"outer", "inner", "encode", "error"}) {
				t.Fatalf("error %v, events %v", trace.Error, trace.Events)
			}
		})
	}
}

func serve(handler http.Handler, method, path, body, fail string) (*httptest.ResponseRecorder, *model.Trace) {
	trace := &model.Trace{}
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("X-Fail", fail)
	request.Header.Set("X-Gitlab", "event")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request.WithContext(model.WithTrace(request.Context(), trace)))
	return response, trace
}
