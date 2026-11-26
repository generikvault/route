package providers

import (
	"encoding/json"
	"log"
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

// FilesByName supplies location segments for a file lookup.
//
// Path: files/{tail...}
func FilesByName(tail []string) []string {
	return tail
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

func ServeResult(w http.ResponseWriter, r *http.Request, run func() (any, error)) {
	ctx := r.Context()
	value, err := run()
	if err != nil {
		model.Record(ctx, "error")
		if trace := model.From(ctx); trace != nil {
			trace.Error = err
		}
		http.Error(w, err.Error(), http.StatusUnprocessableEntity)
		return
	}
	if value == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	model.Record(ctx, "encode")
	response, err := json.Marshal(value)
	if r.Header.Get("X-Fail") == "encode" {
		_, err = json.Marshal(make(chan int))
	}
	if err != nil {
		http.Error(w, "encoding failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if _, err := w.Write(append(response, '\n')); err != nil {
		log.Printf("writing response: %v", err)
	}
}
