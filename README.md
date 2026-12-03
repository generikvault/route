# route

`route.Generate` builds an HTTP router from Go handlers and providers.
The generated package exposes `Handler() *router.Router` and calls the
application functions directly.

## Quick start

Create a handler in `internal/handlers/news.go`:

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

Add `internal/generated/generated.go`:

```go
package generated

//go:generate go run ../../cmd/generate-route/main.go
```

Run `go generate ./internal/generated` and install `generated.Handler()` as
your HTTP handler. `POST /news-id/42` now calls `PostNews(42)`.

See the [GoDoc](https://pkg.go.dev/github.com/generikvault/route) for providers,
path definitions, query binding, response handling, and OpenAPI generation.
