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
// returns nil without invoking its callback, a value-returning route encodes
// the zero value of the handler's result type.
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
// Value-returning handlers require a function in a binding package with this
// signature.
//
//	func ResponseEncoder(context.Context, http.ResponseWriter, *http.Request, any)
//
// The encoder writes the response and handles its own serialization and write
// errors. Serializing before writing lets it send an error response if
// serialization fails.
//
// A successful handler without a value produces an empty HTTP 200 response.
// A binding package can provide a custom error handler with this signature.
//
//	func HandleError(context.Context, http.ResponseWriter, error)
//
// It receives errors returned by bindings and handlers directly.
// Inside a provider scope, the provider's return value determines whether an
// error reaches the error handler. The default response is HTTP 500 with the
// error's message.
//
// When HEAD falls back to a GET route, the generated adapter binds arguments
// and runs provider cleanup. It skips the GET handler and response encoder.
package route
