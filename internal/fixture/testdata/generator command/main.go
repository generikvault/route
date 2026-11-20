package main

import (
	"log"

	routing "github.com/generikvault/route"
	web "github.com/generikvault/route/internal/fixture/providers"
)

func main() {
	if err := routing.Generate(
		routing.Bindings("internal/fixture/providers/**"),
		routing.Handlers("./internal/fixture/handlers/**", "internal/fixture/handlers"),
		routing.ReceiverByHttpPrefix(),
		routing.RemainingPathByName("tail"),
		routing.QueryByName("params"),
		routing.OpenAPI(),
		routing.UseMiddleware(web.Inner, web.Outer),
	); err != nil {
		log.Fatal(err)
	}
}
