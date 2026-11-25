# Generator milestones

## Contracts for handler bindings

Let applications declare requirements for handlers and validate them during
generation. For example, an application can require each handler to pass
exactly one security check supplied through its bindings before the handler
runs. Generation should identify the affected handler when its bindings omit
the check or include it more than once. The contract declaration and how it
identifies a security check are open.

## Parameters for the generated `Handler` function

Let applications declare typed parameters for the generated `Handler` function.
Callers can then pass dependencies they already have, such as a service, when
constructing the router. How the parameters are declared and how bindings
refer to them are open.

## Direct passing of matched path segments

Pass matched variable segments and any trailing segments directly from the
router to the generated handler adapter. This removes the request-context lookup
currently used for path binding. The shape of the adapter interface is open.

## Provider composition

Allow providers to obtain arguments from other providers. Define how generation
reports dependency cycles, when consumers share a value within a request, and
how long scoped resources stay open. Decide whether `ServeResult` can also use
provider dependencies.

## OpenAPI metadata

Define how applications document request bodies, response bodies, media types,
and status codes for the generated OpenAPI specification.

## HTTP compatibility

Define which HTTP behaviors applications can rely on when migrating from
`route.New`, including path matching and error responses.

Decide whether HEAD requests should fall back to GET routes. If so, define
whether the GET handler runs, which response headers HEAD should include,
and how the response body is suppressed.
