package generated

import "net/http"

//go:generate go run ../../generate.go app

var _ func() http.Handler = Handler
