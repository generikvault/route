package model

import (
	"context"
	"encoding/json"
	"errors"

	other "github.com/generikvault/route/internal/fixture/app/model/other"
)

type ID int
type Gitlab string

func (g Gitlab) MarshalJSON() ([]byte, error) {
	return json.Marshal(string(g))
}

type Probe int
type Store struct{}

type Database struct{ ID string }
type User struct{ Database *Database }
type Action struct {
	Database *Database
	User     *User
}

type Report struct {
	Owner    Profile               `json:"owner"`
	Detail   other.Detail[Profile] `json:"detail"`
	Optional *other.Detail[string] `json:"optional,omitempty"`
}

type Profile struct {
	Name    string        `json:"name"`
	Address other.Address `json:"address"`
}

var (
	ErrGetter  = errors.New("getter failed")
	ErrHandler = errors.New("handler failed")
	ErrClose   = errors.New("close failed")
)

type Trace struct {
	Events []string
	NewsID int
	Error  error
}

type traceKey struct{}

func WithTrace(ctx context.Context, trace *Trace) context.Context {
	return context.WithValue(ctx, traceKey{}, trace)
}

func From(ctx context.Context) *Trace {
	trace, _ := ctx.Value(traceKey{}).(*Trace)
	return trace
}

func Record(ctx context.Context, event string) {
	if trace := From(ctx); trace != nil {
		trace.Events = append(trace.Events, event)
	}
}
