// Package routetest supplies in-memory environments for the project's generation tests and examples.
// It checks generator output, not the behavior of a running HTTP handler.
package routetest

import "io"

// JSONResultPackage is the synthetic import path for JSONServeResult. Select
// it with route.Bindings alongside any packages that supply argument providers.
const JSONResultPackage = "route.test/testresult"

// JSONServeResult is Go source without a package clause. It sends HTTP 204
// for a nil result, JSON for other results, and HTTP 500 for callback or
// encoding errors. It can also be used as source for a custom binding package.
const JSONServeResult = `
import "encoding/json"
import "log"
import "net/http"

func ServeResult(w http.ResponseWriter, r *http.Request, run func() (any, error)) {
	value, err := run()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if value == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	response, err := json.Marshal(value)
	if err != nil {
		http.Error(w, "encoding failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if _, err := w.Write(append(response, '\n')); err != nil {
		log.Printf("writing response: %v", err)
	}
}
`

// Env defines the packages and outputs of a synthetic generation.
// Each run owns its parsed syntax and types; an Env can be reused.
type Env struct {
	// Packages maps import paths to Go source. A source may omit its package
	// clause, in which case its Go package name is example. These packages
	// extend or replace the standard-library stubs and JSONResultPackage.
	// Defaults are used only for import paths not present in Packages.
	// Pass route.Handlers and route.Bindings to Synthetic to select package roles.
	// The same package can be selected for both roles.
	Packages map[string]string
	// OutputGo receives generated Go.
	OutputGo io.Writer
	// GoFunctions restricts OutputGo to the named functions when non-empty.
	GoFunctions []string
	// OutputOpenAPI receives the specification when OpenAPI generation is enabled.
	// Both outputs may be configured. Generation errors leave them untouched.
	OutputOpenAPI io.Writer
}
