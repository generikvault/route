package defaults_test

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/generikvault/route/internal/fixture/defaults"
)

func TestDefaultProviders(t *testing.T) {
	handler := defaults.Handler()
	for _, tt := range []struct {
		path      string
		status    int
		errorText string
	}{
		{"/external/42/check", 200, ""},
		{"/status/id/a%2Fb/count/12/enabled/true/ratio/1.5", 200, ""},
		{"/status/id/a%2Fb/count/invalid/enabled/true/ratio/1.5", 500, "Atoi"},
		{"/status/id/a%2Fb/count/12/enabled/invalid/ratio/1.5", 500, "ParseBool"},
		{"/status/id/a%2Fb/count/12/enabled/true/ratio/invalid", 500, "ParseFloat"},
	} {
		t.Run(tt.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, httptest.NewRequest("GET", tt.path, nil))
			if w.Code != tt.status || !strings.Contains(w.Body.String(), tt.errorText) {
				t.Fatalf("status %d, body %q", w.Code, w.Body)
			}
		})
	}
}
