# v1.0 milestones

v1.0 generates an HTTP handler from Go functions and providers. Compatibility
with pre-v1 APIs such as `route.New` is not a release requirement.

## Open decisions for v1.0

The items below are under review, not committed features or deferrals. For each,
decide whether v1.0 needs a change or should document the current behavior.

### Public API freeze

The package review has narrowed the API (see below). Finish the freeze once the
open behavior and feature decisions are made; check that each remaining export
serves applications or generated code.

### Caller-owned dependencies

The generated `Handler()` takes no arguments; providers supply dependencies.
Decide whether v1.0 also needs typed constructor arguments for values the
caller already owns, such as a service instance. If so, define how callers
declare them and how handlers and providers receive them.

### Path values in generated adapters

Generated adapters already receive decoded path values and trailing segments
via router lookups on the request. Decide whether direct argument passing is
needed for v1.0 or whether the current runtime interface is sufficient.

### OpenAPI request bodies

OpenAPI already describes supported response schemas, media types, and status
codes, as well as path and query parameters. Providers can read request bodies
at runtime, but the spec does not describe them. Decide whether v1.0 needs a way
to declare the request body schema, media type, and whether it is required.

### Default HTTP behavior

Method misses currently return HTTP 404; HEAD needs an explicit route. Those
behaviors are documented and tested. Without `ServeResult`, binding and handler
errors return HTTP 500 with the error text. Decide whether to keep that default
or distinguish invalid request input from application failures. Review this as
the new API's behavior, not for parity with `route.New`.

## API decisions already made

- **Core:** `route` exposes `Generate`, `Option`, `Handlers`, `Bindings`,
  `QueryByName`, and the default path bindings (`Fixed`, `ProvideFixed`,
  `String`, `Int`, `Bool`, `Float64`). Applications mount the generated
  `Handler() http.Handler`.
- **Optional:** `openapi.Enable` and `openapi.PackagePrefix` configure
  `openapi.yaml` generation. It covers handler descriptions, path and query
  parameters, and supported responses. The filename is documented, not
  exported. `require` exposes `ProviderPrefix`, `Requirement`, `ExactlyOne`,
  `Selector`, `Type`, `Named`, and `NamedType` for generation-time checks.
- **Generated code and tests:** `router` stays importable by generated code
  (`Router`, `Register`, `ServeHTTP`, `PathValue`, `RemainingPath`). Applications
  need not import it. The test helper is internal.

## Definition of done

- Each open item has a scope decision. Items included in v1.0 are implemented
  with no unresolved API or behavior decisions.
- Tests cover the affected public behavior. Release verification includes `go test ./...`,
  regenerated fixtures, and the README quick start in a separate Go module.
- Public packages and exports have GoDoc, including behavioral limits. The README
  states the core promise, shows a runnable quick start, and links to the package docs.
- Go files pass `gofmt`; fixtures, examples, and docs agree with the frozen API.
  Every export has a caller-facing or generated-code purpose.
