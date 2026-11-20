# Concept: moving route to code generation

Status: strategic proposal. API names in the example are illustrative unless
already agreed.

## Strategic changes

Replace the module's reflection-based handler discovery and request binding with
generated Go code. The goal is to make routing behavior easier to understand,
debug, and review, while detecting invalid configurations before the application
runs. This includes query binding currently provided by `getter`.

Separate the module into three responsibilities:

- `route`: the public `route.Generate(...)` entry point and routing configuration,
  including binding and handler package selection.
- A reusable generation core without routing-specific knowledge; its internal
  organization is outside this concept.
- `router`: runtime routing, with behavior broadly similar to the current router.

The internal option model and generator architecture are outside this concept.

Applications configure generation in `generate-route/main.go`. Binding packages
are selected through `route.Bindings` and handler packages through
`route.Handlers`. Paths use glob syntax, including `**` for recursive
selection, and always start at the application's Go module root. An optional
leading `./` has the same meaning. Public functions and methods are discovered using
HTTP prefixes such as `GET` and `POST`; receiver-method selection is enabled by
`route.ReceiverByHttpPrefix()`. Handlers are no longer individually registered as
options.

Application-owned binding packages contain value providers, response encoders,
and error handlers. These functions replace the binding and runtime functions
that were previously configured individually through options. Their function
names and signatures describe how handler arguments are obtained and how
responses and errors are handled. Explicit generator options remain available
for cases that these conventions cannot describe.

In the long term, these functions may themselves request arguments supplied by
other providers. A single handler argument can therefore trigger a chain of
dependencies, request bindings, and resource scopes. Generation resolves that
chain into direct calls. "Provider" describes the value-producing functions.
Response encoders and error handlers retain their distinct roles within the same
binding package.

Inside a provider chain, names refer to the immediate consumer's arguments:
an `id` argument supplied through a string path provider contributes `/id/<string>`.
Shared dependencies are reused within a request. A scoped resource remains alive
until all consumers requiring it have finished.

Handler arguments and return values are read from source. The current requirement
to wrap inputs and outputs in structs is removed. Structs remain usable where
they fit the application's API.

Generation runs from the package containing the `go:generate` directive and writes
the generated code into that package. No output path is configured. By convention,
the handwritten entry file matches its directory name; its directive identifies
the generator's `main.go`. The module root is discovered automatically.

The generated package exposes `Handler() *router.Router`. Application startup
uses `generated.Handler()` instead of assembling or registering handlers again.

The generator also reads its configuration source so that named functions passed
through options can be referenced in generated code. Closures are not allowed
in these options. Runtime callbacks must be accessible from the generated
package, rather than defined exclusively in the generator's `main` package.

## Tradeoffs compared with the current design

- **Visibility and earlier feedback:** generated calls and bindings replace
  indirect reflection-based behavior. This adds generated source files to
  maintain and review.
- **An additional development step:** handler and configuration changes require
  regeneration. Projects must keep generated code synchronized with their source.
- **More flexible handler signatures:** source analysis exposes parameter names
  and removes the struct-wrapper requirement. Provider conventions reduce explicit
  configuration, but renaming parameters or provider functions may change bindings
  or routes.
- **Indirect dependencies:** providers can hide several required bindings behind
  one handler argument. Diagnostics must explain dependency chains and cycles.
- **Less dynamic configuration:** handler selection happens during generation.
  Runtime-dependent registration and callback closures from the old API cannot
  be carried over directly.
- **Migration cost:** existing handler registration and option usage must be
  adapted. Routing semantics should remain familiar, but API compatibility is
  not assumed.

## Configuration example

An application's `cmd/generate-route/main.go` could contain:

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

For example, `internal/generated/generated.go` contains:

```go
package generated

//go:generate go run ../../cmd/generate-route/main.go
```

Additional routing options belong in the same generator configuration, including
`route.ReceiverByHttpPrefix()` when receiver-method discovery is needed.

## Binding package conventions

Providers are selected in this order:

1. Argument name (`ByName`) and type.
2. Argument name (`ByName`).
3. Type.

Two equally applicable providers at the highest matching priority are a generation
error. `ByName` uses the provider's base name to match the handler argument; for
example, `BodyByName` supplies an argument named `body`.

The following signatures illustrate the providers and special roles in a binding
package:

```go
func Int(namedPath string) (int, error)
func String(namedPath string) string
func FixedNamedPath() route.Fixed
func GitlabHookEventPath(r *http.Request) (gitlab.HookEvent, error)
func GitlabPath(r *http.Request) (gitlab.General, error)
func Monitor(r *http.Request) (*monitor.Monitor, error)
func BodyByName[T any](r *http.Request) (T, error)
func ResponseEncoder(ctx context.Context, w http.ResponseWriter, r *http.Request, v any) error
func HandleError(ctx context.Context, w http.ResponseWriter, err error)
func MonitorProbe(r *http.Request, use func(monitor.Probe) error) error
func MonitorStore(r *http.Request, use func(*monitordb.Store) error) error
```

Scalar providers convert a path value into the required handler argument type,
with an optional error result. A provider argument named `namedPath` contributes
the handler argument's name in kebab-case as a fixed segment, followed by its
variable value. `FixedNamedPath` contributes only the handler argument's name
as a fixed segment:

| Provider | Handler | Path |
| --- | --- | --- |
| `Int(namedPath string) (int, error)` | `PostNews(newsID int) error` | `/news-id/<int>` |
| `FixedNamedPath() route.Fixed` | `GetIt(hello route.Fixed)` | `/hello` |

`BodyByName[T]` supplies an argument named `body`, using its concrete declared
type as `T`. An anonymous struct body is supported without an `any` cast.

Providers with the `Path` suffix contribute a fixed path derived from the provider's
base name, independently of the handler argument's name: `GitlabPath` contributes
`/gitlab`. The `NamedPath` suffix instead refers to the handler argument's name.

Request-based providers can also supply application services or domain values.
`ResponseEncoder` and `HandleError` configure response and error behavior through
the binding package.

Callback-based providers can supply a value for the duration of a handler call,
allowing resource lifetime management around that call. `MonitorProbe` supplies
a probe and `MonitorStore` supplies a store through their respective callbacks.
Callbacks are expected to be invoked synchronously and at most once; strict
runtime enforcement is not required. Response encoding happens outside the
callback's resource scope, after the provider has returned successfully.
The proposed paths `probe-api/v1` and `api/monitor` still need a way to be expressed.

Binding the remaining path to `[]string` requires an explicit option in
`generate-route/main.go`; the slice type alone does not imply that behavior.

## Open conceptual questions

- **Recursive dependencies:** does argument resolution also extend to encoders
  and error handlers?
- **Multi-segment paths:** how are paths such as `probe-api/v1` and `api/monitor`
  expressed?
- **OpenAPI:** confirm how handler argument names and provider-derived paths appear
  in the specification. For scalar path values, the proposed parameter name is
  the handler argument's name, rather than the converter's generic `namedPath`.
- **Receiver dependencies:** how are stateful receivers supplied while keeping
  `Handler()` parameterless?
- **Signature and configuration coverage:** which argument/result combinations
  and reusable configuration helpers are supported?
- **Migration and behavior:** should the old API coexist temporarily, and which
  existing HTTP behaviors must be preserved exactly?
