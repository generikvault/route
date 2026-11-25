// Package route generates typed HTTP adapters from Go handler and binding packages.
//
// Call Generate from an application's go:generate command, using Bindings and
// Handlers to select the source packages. The output package exposes
// Handler, which constructs a router.Router ready to serve requests.
//
// # Value providers
//
// Providers are exported functions in binding packages. Their signatures
// supply handler arguments and method receivers. Providers can accept
// context.Context, *http.Request, and path inputs. They can return a typed
// value followed by an optional error.
//
// A ByName suffix restricts a provider to matching argument names in kebab
// case. A concrete name-and-type match takes priority over a generic name
// match, followed by a type-only match. The best match must be unique.
// Concrete matches use Go type identity. A generic provider must deliver its
// single type parameter directly. For example, BodyByName[T any] can supply an
// argument named body even when it has an anonymous struct type.
//
// An error-returning provider can supply the value by invoking a final
// func(T) error callback synchronously and at most once. The provider decides
// how to handle the error returned by the callback. Scopes open in handler
// argument order and unwind in reverse. Encoding starts after the providers
// return, so the response must remain usable after cleanup. If a provider
// returns nil without invoking its callback, a value-returning route supplies
// the zero value of the handler's result type to ServeResult.
//
// # Provider paths
//
// A string input named namedPath contributes the handler argument name in
// kebab case followed by a variable segment. A NamedPath suffix contributes
// just the argument name. A Path suffix contributes the provider name without
// the suffix, in kebab case.
//
// A Path paragraph in provider GoDoc declares the full path contribution.
// Literal segments can be combined, as in "Path: probe-api/v1". The
// {argname} placeholder contributes the handler argument name in kebab case.
// A placeholder such as {id} passes one decoded segment to a string input named
// id. OpenAPI names these parameters using the handler argument and provider
// input names in kebab case, for example module-id.
//
// A final placeholder such as {tail...} passes zero or more decoded segments
// to a []string input named tail. The provider must make the last path
// contribution for the handler. With "Path: files/{tail...}", /files supplies
// a nil slice and /files/a%2Fb/c supplies []string{"a/b", "c"}.
//
// # Responses and errors
//
// Value-returning handlers require a ServeResult function in a binding package.
// When present, the generated adapter uses it for every handler.
//
//	func ServeResult(w http.ResponseWriter, r *http.Request, run func() (any, error))
//
// ServeResult calls run once and synchronously. The callback binds arguments,
// invokes the handler, and runs provider cleanup before returning. ServeResult
// handles errors first and encodes a non-nil value on success. A typed nil
// stored in any can be encoded, for example as JSON null. ServeResult also
// handles serialization and write errors.
//
// On success, a nil result leaves the response empty. Without ServeResult,
// a successful handler without a value produces an empty HTTP 200 response
// and an error produces HTTP 500 with the error's message.
//
// HEAD requests require an explicit HEAD handler. A path with only a GET
// handler returns HTTP 404 for HEAD.
package route
