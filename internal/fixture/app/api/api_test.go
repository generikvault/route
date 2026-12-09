package generated_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	generated "github.com/generikvault/route/internal/fixture/app/api"
	"github.com/generikvault/route/internal/fixture/app/model"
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
		parseInput                         string
		contentType                        string
	}{
		{name: "named path", method: "POST", path: "/news-id/42", status: 204, newsID: 42},
		{name: "GoDoc path", method: "POST", path: "/module/12/monitor/34", status: 200, response: `"12/34"`, events: []string{"encode"}},
		{name: "fixed marker and no result", method: "GET", path: "/HELLO", status: 204},
		{name: "nil result", method: "GET", path: "/result", status: 204},
		{name: "getter path", method: "GET", path: "/gitlab", response: `"event"`, status: 200, events: []string{"encode"}},
		{name: "escaped slash", method: "GET", path: "/id/a%2Fb", response: `"a/b"`, status: 200, events: []string{"encode"}},
		{name: "fixed precedence", method: "GET", path: "/id/FEATURED", response: `"fixed"`, status: 200, events: []string{"encode"}},
		{name: "file path remainder", method: "GET", path: "/files/a%2Fb/c", response: `["a/b","c"]`, status: 200, events: []string{"encode"}},
		{name: "empty file path remainder", method: "GET", path: "/files", response: "[]", status: 200, events: []string{"encode"}},
		{name: "fixed before remainder", method: "GET", path: "/files/INDEX", response: `"index"`, status: 200, events: []string{"encode"}},
		{name: "nested response from other packages", method: "GET", path: "/report", response: `{"owner":{"name":"Ada","address":{"city":"Berlin","country":"DE"}},"detail":{"Value":{"name":"Ada","address":{"city":"Berlin","country":"DE"}}}}`, status: 200, events: []string{"encode"}},
		{name: "anonymous response and nested anonymous field", method: "GET", path: "/preview", response: `{"profile":{"name":"Ada","address":{"city":"Berlin","country":"DE"}},"metadata":{"source":"reports","count":1}}`, status: 200, events: []string{"encode"}},
		{name: "anonymous generic result", method: "POST", path: "/", body: `{"Left":4,"Right":2,"tag":"data","Nested":{"Value":6}}`, response: `{"Total":12}`, status: 200, events: []string{"generic body", "encode"}},
		{name: "concrete before generic and type only", method: "PUT", path: "/", body: "12", response: "12", status: 200, events: []string{"concrete body", "encode"}},
		{name: "typed query", method: "GET", path: "/filters?user-id=17&on=true&label=a&label=b", response: `"17:true:[a b]:true"`, status: 200, events: []string{"encode"}},
		{name: "query missing values", method: "GET", path: "/filters?user-id=1", response: `"1:false:[]:true"`, status: 200, events: []string{"encode"}},
		{name: "getter conversion", method: "POST", path: "/news-id/oops", status: 422, events: []string{"error"}, parseInput: "oops"},
		{name: "query conversion", method: "GET", path: "/filters?user-id=x", status: 422, events: []string{"error"}, parseInput: "x"},
		{name: "query required", method: "GET", path: "/filters", status: 422, events: []string{"error"}},
		{name: "query repeated scalar", method: "GET", path: "/filters?user-id=1&on=true&on=false", status: 422, events: []string{"error"}},
		{name: "receiver", method: "DELETE", path: "/remove", status: 204, events: []string{"service", "receiver"}},
		{name: "GET with scoped provider", method: "GET", path: "/scoped", status: 200, response: "42", events: []string{"open probe", "handler", "close probe", "encode"}},
		{name: "HEAD on a GET-only route", method: "HEAD", path: "/scoped", status: 200, events: []string{"open probe", "handler", "close probe", "encode"}, contentType: "application/json"},
		{name: "HEAD fallback with escaped slash", method: "HEAD", path: "/id/a%2Fb", status: 200, events: []string{"encode"}, contentType: "application/json"},
		{name: "HEAD fallback with binding error", method: "HEAD", path: "/filters?user-id=x", status: 422, events: []string{"error"}, parseInput: "x", contentType: "text/plain; charset=utf-8"},
		{name: "explicit HEAD", method: "HEAD", path: "/status", status: 204, events: []string{"explicit head"}},
		{name: "no method negotiation", method: "PUT", path: "/hello", status: 404, response: "not found"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			response, trace := serve(handler, tt.method, tt.path, tt.body, "")
			if response.Code != tt.status || trace.NewsID != tt.newsID {
				t.Fatalf("status %d, news ID %d, body %q", response.Code, trace.NewsID, response.Body)
			}
			if tt.method == http.MethodHead && response.Body.Len() != 0 {
				t.Fatalf("HEAD sent body %q", response.Body.String())
			}
			if tt.status != 422 && strings.TrimSpace(response.Body.String()) != tt.response {
				t.Fatalf("body %q, want %q", response.Body.String(), tt.response)
			}
			if got := response.Result().Header.Get("Content-Type"); tt.contentType != "" && got != tt.contentType {
				t.Errorf("Content-Type = %q, want %q", got, tt.contentType)
			}
			if tt.parseInput != "" {
				if err, ok := trace.Error.(*strconv.NumError); !ok || err.Num != tt.parseInput {
					t.Errorf("error = %T %v, want original parse error for %q", trace.Error, trace.Error, tt.parseInput)
				}
			}
			if !slices.Equal(trace.Events, tt.events) {
				t.Fatalf("events %v, want %v", trace.Events, tt.events)
			}
		})
	}
}

func TestCallbackScopes(t *testing.T) {
	handler := generated.Handler()
	for _, tt := range []struct {
		fail    string
		wantErr error
		body    string
		events  []string
	}{
		{body: "42\n", events: []string{"open probe", "open store", "handler", "close store", "close probe", "encode"}},
		{fail: "getter", wantErr: model.ErrGetter, events: []string{"open probe", "error"}},
		{fail: "handler", wantErr: model.ErrHandler, events: []string{"open probe", "open store", "handler", "close store", "close probe", "error"}},
		{fail: "close", wantErr: model.ErrClose, events: []string{"open probe", "open store", "handler", "close store", "close probe", "error"}},
		{fail: "both", wantErr: model.ErrClose, events: []string{"open probe", "open store", "handler", "close store", "close probe", "error"}},
		{fail: "swallow", body: "0\n", events: []string{"open probe", "open store", "handler", "close store", "close probe", "encode"}},
		{fail: "skip", body: "0\n", events: []string{"open probe", "close probe", "encode"}},
	} {
		t.Run(tt.fail, func(t *testing.T) {
			response, trace := serve(handler, "PATCH", "/work", "", tt.fail)
			if tt.wantErr == nil {
				if response.Code != 200 || response.Body.String() != tt.body {
					t.Fatalf("status %d, body %q", response.Code, response.Body)
				}
			} else if response.Code != 422 {
				t.Fatalf("status %d, body %q", response.Code, response.Body)
			}
			if trace.Error != tt.wantErr {
				t.Errorf("error = %v, want %v", trace.Error, tt.wantErr)
			}
			if !slices.Equal(trace.Events, tt.events) {
				t.Fatalf("events %v, want %v", trace.Events, tt.events)
			}
		})
	}
}

func TestEncoderHandlesSerializationError(t *testing.T) {
	response, trace := serve(generated.Handler(), "GET", "/id/value", "", "encode")
	if response.Code != http.StatusInternalServerError || response.Body.String() != "encoding failed\n" {
		t.Fatalf("status %d, body %q", response.Code, response.Body)
	}
	if trace.Error != nil || !slices.Equal(trace.Events, []string{"encode"}) {
		t.Fatalf("error %v, events %v", trace.Error, trace.Events)
	}
}

func TestSharedProviderDependencies(t *testing.T) {
	handler := generated.Handler()
	for _, tt := range []struct {
		fail    string
		wantErr error
		body    string
		events  []string
	}{
		{body: `"42:true:true:true"` + "\n", events: []string{"open database", "user", "open action", "handler", "close action", "close database", "encode"}},
		{fail: "getter", wantErr: model.ErrGetter, events: []string{"open database", "user", "close database", "error"}},
		{fail: "handler", wantErr: model.ErrHandler, events: []string{"open database", "user", "open action", "handler", "close action", "close database", "error"}},
		{fail: "close", wantErr: model.ErrClose, events: []string{"open database", "user", "open action", "handler", "close action", "close database", "error"}},
		{fail: "skip", body: `""` + "\n", events: []string{"open database", "close database", "encode"}},
	} {
		t.Run(tt.fail, func(t *testing.T) {
			// Reusing the router must still resolve fresh values for every request.
			for range 2 {
				response, trace := serve(handler, "GET", "/database/42", "", tt.fail)
				if tt.wantErr == nil {
					if response.Code != 200 || response.Body.String() != tt.body {
						t.Fatalf("status %d, body %q", response.Code, response.Body)
					}
				} else if response.Code != 422 {
					t.Fatalf("status %d, body %q", response.Code, response.Body)
				}
				if trace.Error != tt.wantErr || !slices.Equal(trace.Events, tt.events) {
					t.Fatalf("error %v, events %v; want %v, %v", trace.Error, trace.Events, tt.wantErr, tt.events)
				}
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
