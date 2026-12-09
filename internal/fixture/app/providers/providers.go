package providers

import (
	"encoding/json/v2"
	"log"
	"net/http"
	"strconv"

	"github.com/generikvault/route/internal/fixture/app/handlers/receiver"
	"github.com/generikvault/route/internal/fixture/app/model"
)

// IntID parses the ID from the request path.
//
// Path: {argname}/{id}
func IntID(id string) (model.ID, error) {
	value, err := strconv.Atoi(id)
	return model.ID(value), err
}

// FilesByName supplies location segments for a file lookup.
//
// Path: files/{tail...}
func FilesByName(tail []string) []string {
	return tail
}

// Path: gitlab
func Gitlab(r *http.Request) (model.Gitlab, error) {
	return model.Gitlab(r.Header.Get("X-Gitlab")), nil
}

func BodyByName[T any](r *http.Request) (T, error) {
	model.Record(r.Context(), "generic body")
	var body T
	err := json.UnmarshalRead(r.Body, &body)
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

// Path: database/{id}
func Database(id string, r *http.Request, use func(*model.Database) error) error {
	model.Record(r.Context(), "open database")
	defer model.Record(r.Context(), "close database")
	if r.Header.Get("X-Fail") == "skip" {
		return nil
	}
	err := use(&model.Database{ID: id})
	if r.Header.Get("X-Fail") == "close" {
		return model.ErrClose
	}
	return err
}

func User(database *model.Database, r *http.Request) (*model.User, error) {
	model.Record(r.Context(), "user")
	if r.Header.Get("X-Fail") == "getter" {
		return nil, model.ErrGetter
	}
	return &model.User{Database: database}, nil
}

func Action(db *model.Database, user *model.User, r *http.Request, use func(*model.Action) error) error {
	model.Record(r.Context(), "open action")
	defer model.Record(r.Context(), "close action")
	return use(&model.Action{Database: db, User: user})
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
