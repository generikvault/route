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

## Multi-segment paths

Provide a concise way to express fixed paths such as `/probe-api/v1` and
`/api/monitor`. Today, each fixed segment requires a separate marker argument.
The syntax and where it belongs in handler or binding configuration are open.

## Direct passing of matched path segments

Pass matched variable segments and any trailing segments directly from the
router to the generated handler adapter. This removes the request-context lookup
currently used for path binding. The shape of the adapter interface is open.

## Provider composition

Allow providers to obtain arguments from other providers. Define how generation
reports dependency cycles, when consumers share a value within a request, and
how long scoped resources stay open. Decide whether response encoders and error
handlers can also use provider dependencies.

## OpenAPI

Decide whether the generator should emit an OpenAPI specification. If it does,
define which parts can be derived from handlers and bindings and which require
explicit metadata.

## HTTP compatibility

Define which HTTP behaviors applications can rely on when migrating from
`route.New`, including path matching, HEAD fallback, and error responses.
