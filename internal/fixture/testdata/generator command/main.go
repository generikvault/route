package main

import (
	"log"

	routing "github.com/generikvault/route"
)

func main() {
	if err := routing.Generate(
		routing.Bindings("github.com/generikvault/route", "./internal/fixture/providers/**"),
		routing.Handlers("./internal/fixture/handlers/**", "./internal/fixture/handlers"),
		routing.QueryByName("params"),
		routing.OpenAPI(),
		routing.OpenAPIPackagePrefix("**/other", "Other"),
	); err != nil {
		log.Fatal(err)
	}
}
