// Package route generates typed HTTP adapters from Go handler and getter packages.
//
// Call Generate from an application's go:generate command, using Getter and
// HandlerPackages to select the source packages. The output package exposes
// Handler, which constructs a router.Router ready to serve requests.
package route
