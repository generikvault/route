# route

`route.Generate` builds an HTTP router from Go handler and binding packages.
The generated package exposes `Handler() *router.Router` and calls the
application functions directly.

## Set up generation

Create `cmd/generate-route/main.go` in your module:

```go
package main

import (
    "log"

    "github.com/generikvault/route"
)

func main() {
    if err := route.Generate(
        route.Bindings("web/bindings"),
        route.Handlers("./internal/handlers/**"),
    ); err != nil {
        log.Fatal(err)
    }
}
```

Add the directive to `internal/generated/generated.go`:

```go
package generated

//go:generate go run ../../cmd/generate-route/main.go
```

Run `go generate ./internal/generated`, then use `generated.Handler()` as
your application's `http.Handler`. Run generation again after changing
handler signatures, provider conventions, or generator options.

## Bind handler arguments

Put the handler and provider in the packages selected by `route.Handlers`
and `route.Bindings`, respectively.

```go
// In the handler package
func PostNews(newsID int) error {
    // Use newsID.
    return nil
}

// In the binding package
func Int(namedPath string) (int, error) {
    return strconv.Atoi(namedPath)
}
```

`POST /news-id/42` calls `PostNews(42)`. To define a path explicitly or
capture trailing segments, use a provider's `Path:` GoDoc paragraph.

```go
// In the handler package
func GetFiles(files []string) []string {
    return files
}

// FilesByName supplies the file path segments.
//
// Path: files/{tail...}
func FilesByName(tail []string) []string {
    return tail
}
```

`GET /files/a%2Fb/c` passes `[]string{"a/b", "c"}` to `GetFiles`.
Value-returning handlers use the binding package's `ServeResult` function.
See the package documentation for signatures and path conventions.
[Package GoDoc](https://pkg.go.dev/github.com/generikvault/route)

## Query parameters and OpenAPI

Add `route.QueryByName("params")` to bind a handler's `params` struct from
the URL query. Add `route.OpenAPI()` to generate `openapi.yaml` alongside
`route_generated.go`.

OpenAPI documents routes, parameters, and responses. The binding package's
`ServeResult` controls how handler results and errors become HTTP responses.
For example, with `json` imported from `encoding/json/v2`:

```go
func ServeResult(w http.ResponseWriter, r *http.Request, run func() (any, error)) {
    value, err := run()
    if err != nil {
        http.Error(w, err.Error(), http.StatusUnprocessableEntity)
        return
    }
    if value == nil {
        w.WriteHeader(http.StatusNoContent)
        return
    }
    data, err := json.Marshal(value)
    if err != nil {
        http.Error(w, "encoding failed", http.StatusInternalServerError)
        return
    }
    w.Header().Set("Content-Type", "application/json")
    if _, err := w.Write(data); err != nil {
        log.Printf("writing response: %v", err)
    }
}
```

This example returns JSON on success, an empty response without a result, and
text errors. See [OpenAPI](https://pkg.go.dev/github.com/generikvault/route#OpenAPI)
for supported response patterns and schema rules.

Use `route.OpenAPIPackagePrefix` to customize schema names:

```go
route.OpenAPIPackagePrefix("**/other", "Other"),
route.OpenAPIPackagePrefix("example.com/app/**", "App"),
```

See [OpenAPIPackagePrefix](https://pkg.go.dev/github.com/generikvault/route#OpenAPIPackagePrefix)
for matching and naming rules.

## Migrate from `route.New`

Move each registration into an exported HTTP-prefixed handler, bind its
arguments through providers, and install the generated `Handler()` in your
HTTP server. Use `QueryByName` for query structs previously bound with
`getter.IntoStruct`. Use `route.Fixed` with a `FixedNamedPath` provider
for literal path segments derived from argument names.
