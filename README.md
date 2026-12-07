# route

Write ordinary Go handlers instead of hand-writing HTTP registration and
argument parsing. `route.Generate` turns handlers and providers into Go code
that binds request inputs and calls your functions directly.

## Quick start

In a Go module, run `go get github.com/generikvault/route`.

Create a handler in `pkg/handlers/news.go`:

```go
package handlers

func PostNews(newsID int) error {
    // Use newsID.
    return nil
}
```

Create `cmd/generate-route/main.go`:

```go
package main

import (
    "log"

    "github.com/generikvault/route"
)

func main() {
    if err := route.Generate(
        route.Bindings("github.com/generikvault/route"),
        route.Handlers("./internal/handlers/**"),
    ); err != nil {
        log.Fatal(err)
    }
}
```

Add `pkg/routes/generated.go`:

```go
package routes

//go:generate go run ../../cmd/generate-route/main.go
```

Run `go generate ./pkg/routes` and use `routes.Handler()` like any
other `http.Handler`:

```go
log.Fatal(http.ListenAndServe(":8080", routes.Handler()))
```

`POST /news-id/42` calls `PostNews(42)`; the default `int` provider parses the
path segment, and a nil error returns HTTP 200.

## Packages

- [`route`](https://pkg.go.dev/github.com/generikvault/route) — generate handlers and configure providers, request binding, and response handling.
- [`openapi`](https://pkg.go.dev/github.com/generikvault/route/openapi) — optionally emit `openapi.yaml` (OpenAPI 3.1) with path and query parameters and supported responses; request bodies are not inferred.
- [`require`](https://pkg.go.dev/github.com/generikvault/route/require) — validate provider-chain requirements at generation time.
- [`router`](https://pkg.go.dev/github.com/generikvault/route/router) — runtime for generated code; applications do not need to import it to serve requests.
