// Package route generates typed HTTP adapters from Go handler and binding packages.
//
// Call Generate from an application's go:generate command, using Bindings and
// Handlers to select the source packages. The output package exposes
// Handler, which constructs a router.Router ready to serve requests.
package route
