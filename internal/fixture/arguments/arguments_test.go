package arguments_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/generikvault/route/internal/fixture/arguments"
)

func TestHandlerArguments(t *testing.T) {
	first := arguments.Handler(&arguments.Service{ID: "one"}, "first")
	second := arguments.Handler(&arguments.Service{ID: "two"}, "second")
	for _, tt := range []struct {
		handler http.Handler
		want    string
	}{
		{first, "\"first:one\"\n"},
		{second, "\"second:two\"\n"},
	} {
		w := httptest.NewRecorder()
		tt.handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/caller-owned", nil))
		if w.Code != http.StatusOK || w.Body.String() != tt.want {
			t.Errorf("GET /caller-owned: status %d, body %q, want 200, %q", w.Code, w.Body.String(), tt.want)
		}
	}
}
