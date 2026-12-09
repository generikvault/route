//go:build ignore

package main

import (
	"log"
	"os"

	"github.com/generikvault/route"
	"github.com/generikvault/route/internal/fixture/arguments"
	"github.com/generikvault/route/openapi"
)

// Run from the output package, as configured by go:generate.
func main() {
	if len(os.Args) != 2 {
		log.Fatal("usage: go run generate.go app|defaults|arguments")
	}
	options := []route.Option{route.Bindings("github.com/generikvault/route")}
	switch os.Args[1] {
	case "app":
		options = append(options,
			route.Bindings("./internal/fixture/app/providers", "./internal/fixture/app/handlers/receiver"),
			route.Handlers("./internal/fixture/app/handlers/**"),
			route.QueryByName("params"),
			openapi.Enable(),
			openapi.PackagePrefix("**/other", "Other"),
		)
	case "defaults":
		options = append(options,
			route.Bindings("github.com/generikvault/route/internal/fixture/defaults", "github.com/generikvault/route/internal/fixture/response"),
			route.Handlers("github.com/generikvault/route/internal/fixture/defaults"),
		)
	case "arguments":
		const fixture = "github.com/generikvault/route/internal/fixture/arguments"
		options = append(options,
			route.Bindings(fixture, "github.com/generikvault/route/internal/fixture/response"),
			route.Handlers(fixture),
			route.HandlerArgument[*arguments.Service](),
			route.HandlerArgument[arguments.Namespace](),
		)
	default:
		log.Fatalf("unknown fixture %q", os.Args[1])
	}
	if err := route.Generate(options...); err != nil {
		log.Fatal(err)
	}
}
