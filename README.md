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
handler signatures, provider conventions, or generator options. The generator
validates the destination package before replacing `route_generated.go`
and skips the write when the content is unchanged.

The handwritten entry filename matches the destination directory name.
Its package declaration controls the generated package name. Use a direct
`go run` directive with one Go source file and a single direct
`route.Generate` call in that program. Quoted paths can contain spaces.
Binding and handler globs start at the module root, accept an optional
`./`, and use `**` as a complete component for zero or more directories.
Packages follow the active build constraints. Discovery excludes test files,
vendor trees, nested modules, and the destination package.

## Handler and binding conventions

Binding packages contain value providers alongside response encoders and error
handlers. Providers supply handler arguments; the other functions have distinct
roles within the same package.

Exported handlers use an HTTP verb prefix such as `POST`, `Post`, or
`Get`, followed by a capital letter, digit, underscore, or the end of the
name. The rest of the function name has no effect on the path. Handlers
accept named arguments and can return no result, `error`, a single value,
or a single value followed by `error`. A `context.Context` or
`*http.Request` argument comes from the current request.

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

`POST /news-id/42` calls `PostNews(42)`. Each path contribution follows the
order of the handler's arguments.

| Provider convention | Path contribution |
| --- | --- |
| `Int(namedPath string)` | The kebab-case argument name followed by a variable segment |
| `FixedNamedPath() route.Fixed` | The kebab-case argument name, such as `/hello` for `hello route.Fixed` |
| `GitlabPath(r *http.Request)` | A fixed segment from the provider's base name, here `/gitlab` |
| `Monitor(r *http.Request)` | None |

A fixed contribution is one segment. Use multiple marker arguments to compose
a fixed path. For example, `probeAPI, v1 route.Fixed` with
`FixedNamedPath` yields `/probe-api/v1`.

A provider can declare its full path contribution in a `Path:` paragraph in
GoDoc. Literal segments can be combined, as in `Path: probe-api/v1`.
`{argname}` adds the handler argument name in kebab-case as a fixed segment.
Any other placeholder names a `string` parameter of the provider and passes it
the decoded value of that segment.

```go
// IntID parses the ID from the request path.
//
// Path: {argname}/{id}
func IntID(id string) (int, error) { return strconv.Atoi(id) }
```

With this provider, `PostMonitor(module, monitor int) error` handles
`POST /module/12/monitor/34`. The parameter names in OpenAPI are `module-id`
and `monitor-id`, formed from the handler argument and provider parameter.

A `ByName` suffix restricts a provider to matching argument names. A
concrete name-and-type match takes priority over a generic name match,
followed by a type-only match. The best applicable match must be unique.
Concrete matching uses Go type identity. A generic provider with one type
parameter can return that parameter directly. For example,
`BodyByName[T any](r *http.Request) (T, error)` can supply an argument named
`body` with an anonymous struct type. Provider inputs can include
`context.Context`, `*http.Request`, and the `namedPath` string.

An optional final callback of type `func(T) error` lets an error-returning
provider supply a value within a resource scope. Invoke it synchronously
and at most once. Scopes open in argument order and unwind in reverse.
Encoding begins only once the handler has produced a response and all scopes
have returned successfully. Ensure the response remains usable after cleanup,
especially when it contains a reader or iterator.

Value-returning handlers require
`ResponseEncoder(context.Context, http.ResponseWriter, *http.Request, any) error`
in a binding package. Successful handlers without a value produce an empty 200
response. An optional `HandleError(context.Context, http.ResponseWriter, error)`
receives execution and encoding errors with their original identities preserved
through wrapping. The default is HTTP 500. After an encoder commits headers
or body bytes, the error handler still receives the error and its writes
are discarded. Use `http.ResponseController` for optional writer operations
inside an encoder.

## Explicit bindings and middleware

- `route.RemainingPathByName("tail")` binds any trailing segments to an
  argument named `tail` of type `[]string`. Place it after other
  path-contributing arguments.
- `route.QueryByName("params")` binds a struct or pointer to a struct.
  Exported, non-embedded fields use kebab-case keys or a `getter` tag.
  Supported scalar types are `string`, `int`, and `bool`, including
  defined types with those underlying types. Scalars require exactly one
  value. Pointers can be nil when omitted, and slices receive repeated
  values, with an empty slice for an omitted key. Invalid conversions fail
  the binding.
- `route.ReceiverByHttpPrefix()` enables discovery of exported receiver
methods. The same provider rules supply the declared receiver type before
  binding the method's arguments. An unnamed receiver uses the name
  `receiver` for matching.
- `route.UseMiddleware(web.Auth, web.Log)` wraps each adapter in argument
  order. The last middleware is outermost. Pass named, accessible,
  non-generic package functions in this option inside `route.Generate`. Middleware
  should preserve the request context when forwarding the request.

## OpenAPI

Add `route.OpenAPI()` to `route.Generate` to write OpenAPI 3.1 as
`openapi.yaml` next to `route_generated.go`. The document uses the same route
plan and includes handler GoDoc, path parameters, and parameters from
`QueryByName`. Media types and body schemas depend on application providers
and encoders and are left unspecified. The `x-route-remainder` extension marks
a path parameter that can capture multiple trailing segments.

## Runtime and migration

Fixed segments match case-insensitively and take precedence over variable
segments. Path segments are split before decoding, so an encoded slash can
belong to one value. A miss returns 404. An explicit HEAD route takes
priority over a GET fallback. For the fallback, the router binds the request
and runs provider cleanup, then returns without invoking the GET handler or
encoding its response.

To migrate from `route.New`, move each registration into an exported
HTTP-prefixed function and bind its typed arguments through providers. Use
`QueryByName` for query structs previously bound with `getter.IntoStruct`,
and install the generated `Handler()` in your HTTP server. The root
`route.Fixed` marker can be used with a `FixedNamedPath` provider.

Importing the root package brings in generator dependencies. The
`router` package has no source-analysis dependencies.

The integration fixture includes runnable generation, typed query and body
binding, and receiver methods. [Fixture](internal/fixture/api)
