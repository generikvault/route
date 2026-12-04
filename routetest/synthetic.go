package routetest

import (
	"maps"

	"github.com/generikvault/route"
	"github.com/generikvault/route/internal/generator"
	"github.com/generikvault/route/internal/project"
)

// Synthetic runs generation entirely in memory, without a Go command or module.
// It requires a test output option and rejects real Bindings/Handlers packages.
// Only the small context, net/http and time signature packages below are supplied.
// Tests requiring other packages should use normal generation for now.
// This mode tests generation behavior, not compatibility with the real APIs.
func Synthetic() route.Option {
	return func(cfg *generator.Config) error {
		cfg.LoadOptions.Synthetic = &project.SyntheticOptions{
			Path: "route.test/generated", Name: "generated", Packages: maps.Clone(syntheticPackages),
		}
		return nil
	}
}

var syntheticPackages = map[string]string{
	"time": `package time
type Time struct{}
`,
	"context": `package context
import "time"
type Context interface {
 Deadline() (time.Time, bool)
 Done() <-chan struct{}
 Err() error
 Value(key any) any
}
`,
	"net/http": `package http
import "context"
type Header map[string][]string
type ResponseWriter interface {
 Header() Header
 Write([]byte) (int, error)
 WriteHeader(statusCode int)
}
type Request struct{}
func (*Request) Context() context.Context
`,
}
