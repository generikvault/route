package providers

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/generikvault/route"
	"github.com/generikvault/route/internal/fixture/handlers/deep/receiver"
	"github.com/generikvault/route/internal/fixture/model"
)

func Int(namedPath string) (int, error) {
	return strconv.Atoi(namedPath)
}

// IntID parses the ID from the request path.
//
// Path: {argname}/{id}
func IntID(id string) (model.ID, error) {
	value, err := strconv.Atoi(id)
	return model.ID(value), err
}

func String(namedPath string) string {
	return namedPath
}

func FixedNamedPath() route.Fixed {
	return route.Fixed{}
}

func GitlabPath(r *http.Request) (model.Gitlab, error) {
	return model.Gitlab(r.Header.Get("X-Gitlab")), nil
}

func BodyByName[T any](r *http.Request) (T, error) {
	model.Record(r.Context(), "generic body")
	var body T
	err := json.NewDecoder(r.Body).Decode(&body)
	return body, err
}

func MonitorProbe(r *http.Request, use func(model.Probe) error) error {
	model.Record(r.Context(), "open probe")
	if r.Header.Get("X-Fail") == "getter" {
		return model.ErrGetter
	}
	defer model.Record(r.Context(), "close probe")
	if r.Header.Get("X-Fail") == "skip" {
		return nil
	}
	err := use(42)
	if r.Header.Get("X-Fail") == "swallow" {
		return nil
	}
	return err
}

func MonitorStore(r *http.Request, use func(*model.Store) error) error {
	model.Record(r.Context(), "open store")
	defer model.Record(r.Context(), "close store")
	err := use(&model.Store{})
	if r.Header.Get("X-Fail") == "close" || r.Header.Get("X-Fail") == "both" {
		return model.ErrClose
	}
	return err
}

func Service(r *http.Request) *receiver.Service {
	model.Record(r.Context(), "service")
	return &receiver.Service{}
}

func ResponseEncoder(ctx context.Context, w http.ResponseWriter, r *http.Request, value any) error {
	model.Record(ctx, "encode")
	switch r.Header.Get("X-Fail") {
	case "encode":
		return model.ErrEncode
	case "partial":
		_, _ = w.Write([]byte("partial"))
		return model.ErrEncode
	}
	return json.NewEncoder(w).Encode(value)
}

func HandleError(ctx context.Context, w http.ResponseWriter, err error) {
	model.Record(ctx, "error")
	if trace := model.From(ctx); trace != nil {
		trace.Error = err
	}
	http.Error(w, err.Error(), http.StatusUnprocessableEntity)
}

func Inner(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		model.Record(r.Context(), "inner")
		h.ServeHTTP(w, r)
	})
}

func Outer(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		model.Record(r.Context(), "outer")
		h.ServeHTTP(w, r)
	})
}
