package generated

import "github.com/generikvault/route/router"

//go:generate go run ../../generate.go app

var _ func() *router.Router = Handler
