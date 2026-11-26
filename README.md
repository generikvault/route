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

OpenAPI documents handler return values as `application/json`, assuming
`ServeResult` uses `encoding/json`. Response schemas include JSON field tags,
optional fields, and nested types. Interfaces and custom JSON marshalers have
unconstrained schemas; request bodies and error responses are unspecified.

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
