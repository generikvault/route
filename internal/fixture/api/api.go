package generated

import "github.com/generikvault/route/router"

//go:generate go run "../testdata/generator command/main.go"

var _ func() *router.Router = Handler
