package router_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/generikvault/route/router"
)

func TestHeadPrefersMatchingHeadRoute(t *testing.T) {
	var routes router.Router
	path := []string{"status"}
	routes.Register(http.MethodGet, path, false, func(router.Context) {
		t.Error("GET handler ran despite a matching HEAD route")
	})

	request := httptest.NewRequest(http.MethodHead, "/STATUS", nil)
	response := httptest.NewRecorder()
	routes.Register(http.MethodHead, path, false, func(ctx router.Context) {
		if ctx.Request != request || ctx.Writer != response {
			t.Error("router did not pass the original request and writer")
		}
		if segment := ctx.PathSegment(0); segment != "STATUS" {
			t.Errorf("segment = %q, want STATUS", segment)
		}
		ctx.Writer.WriteHeader(http.StatusNoContent)
	})

	routes.ServeHTTP(response, request)
	if response.Code != http.StatusNoContent || response.Body.Len() != 0 {
		t.Fatalf("status = %d, body = %q", response.Code, response.Body)
	}
}
