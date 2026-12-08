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
		method  string
		want    string
	}{
		{first, "GET", "first:one\n"},
		{second, "GET", "second:two\n"},
		{first, "POST", "one\n"},
	} {
		w := httptest.NewRecorder()
		tt.handler.ServeHTTP(w, httptest.NewRequest(tt.method, "/caller-owned", nil))
		if w.Code != http.StatusInternalServerError || w.Body.String() != tt.want {
			t.Errorf("%s /caller-owned: status %d, body %q, want 500, %q", tt.method, w.Code, w.Body.String(), tt.want)
		}
	}
}
