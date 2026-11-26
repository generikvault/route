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

OpenAPI scans `ServeResult` to determine response status codes, media types,
and body schemas. JSON schemas include JSON field tags, optional fields, and
nested types. Interfaces and custom JSON marshalers have unconstrained schemas;
request bodies are unspecified.

Use explicit, constant content types and statically known status codes. For example:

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

This documents `200` JSON responses, empty `204` responses where the handler
can return a nil interface, and `422`/`500` text errors. `204` is a choice made
by this `ServeResult`, not a generator default. A typed nil boxed in `any`
still reaches JSON encoding. Identical error responses live in
`components.responses`; operations reference them automatically with `$ref`.
No error declarations are needed on individual handlers.

Response analysis supports local declarations, assignments, `if`/`else`, and
early returns. Check `run()`'s error and handle the failure before using its
result, including a `value == nil` check. Ignoring that error fails generation.
Write responses directly in `ServeResult`; custom response
helpers, writer aliases, loops, `switch`, `defer`, and goroutines are unsupported.
Use nested `if` statements for unknown `&&`/`||` conditions.
Supported body writes are `json.Marshal` plus `w.Write` (optionally appending
a newline), `json.NewEncoder(w).Encode`, raw `w.Write`, `io.WriteString`, and
`fmt.Fprint`/`Fprintf`/`Fprintln`. JSON writes require `application/json` or
a `+json` content type; raw writes require a non-JSON type. `http.Error` supplies
its own text content type. Write each body once and log errors after committing
the response. Unsupported patterns fail generation with a source location.
These restrictions apply only with `route.OpenAPI()` enabled.

Named schema components use PascalCase package prefixes, such as `ModelProfile`.
The longest overlap between the end of a package prefix and the start of a type
name is merged: `profile.Profile` becomes `Profile`, and `OtherPart` +
`PartFactory` becomes `OtherPartFactory`. Boundaries are the start, end, and
positions before uppercase letters; `OtherPart` + `PartialFactory` therefore
keeps both parts. This also applies to configured prefixes. Generic arguments
are appended, for example `ModelDetailString`. Anonymous structs stay inline,
including nested anonymous fields.

Override prefixes with import-path globs; the first matching rule wins:

```go
route.OpenAPIPackagePrefix("**/other", "Other"),
route.OpenAPIPackagePrefix("example.com/app/**", "App"),
```

A rule may match several packages. An empty prefix omits the package prefix.
Schema name collisions fail generation and identify both Go types; configure
distinct prefixes to resolve them.

## Migrate from `route.New`

Move each registration into an exported HTTP-prefixed handler, bind its
arguments through providers, and install the generated `Handler()` in your
HTTP server. Use `QueryByName` for query structs previously bound with
`getter.IntoStruct`. Use `route.Fixed` with a `FixedNamedPath` provider
for literal path segments derived from argument names.

The integration fixture includes runnable generation, typed query and body
binding, and receiver methods. [Fixture](internal/fixture/api)
