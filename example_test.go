package route_test

import (
	"os"

	"github.com/generikvault/route"
	"github.com/generikvault/route/internal/routetest"
)

func ExampleFixed() {
	err := (routetest.Env{
		Packages: map[string]string{
			"github.com/generikvault/route": `package route
type Fixed struct{}
// Path: {argname}
func ProvideFixed() Fixed`,
			"route.example": `
import "github.com/generikvault/route"
func GetStatus(probeAPI, v1 route.Fixed)
`,
		},
		OutputGo:    os.Stdout,
		GoFunctions: []string{"Handler"},
	}).Synthetic(route.Handlers("route.example"), route.Bindings("github.com/generikvault/route", routetest.JSONResultPackage))
	if err != nil {
		panic(err)
	}
	// Output:
	// func Handler() http.Handler {
	// 	routes := &router.Router{}
	// 	routes.Register("GET", []string{"probe-api", "v1"}, false, serveGetStatus)
	// 	return routes
	// }
}

// Name-specific providers take priority over type-only providers. A generic
// provider can supply a body whose anonymous type is declared by the handler.
func ExampleBindings_byName() {
	err := (routetest.Env{
		Packages: map[string]string{"route.example": `
func String() string
func TokenByName() string
func BodyByName[T any]() T
func Post(token string, label string, body struct{ Name string })
`},
		OutputGo:    os.Stdout,
		GoFunctions: []string{"servePost"},
	}).Synthetic(route.Handlers("route.example"), route.Bindings("route.example", routetest.JSONResultPackage))
	if err != nil {
		panic(err)
	}
	// Output:
	// func servePost(ctx router.Context) {
	// 	testresult.ServeResult(ctx.Writer, ctx.Request, func() (any, error) {
	// 		token := example.TokenByName()
	// 		label := example.String()
	// 		body := example.BodyByName[struct{ Name string }]()
	// 		example.Post(token, label, body)
	// 		return nil, nil
	// 	})
	// }
}

// Dependencies precede their consumers. Direct arguments and repeated uses
// share the same resolved provider value within a request.
func ExampleBindings_dependencies() {
	err := (routetest.Env{
		Packages: map[string]string{"route.example": `
type DB struct{}
type User struct{}
func Database() *DB
func CurrentUser(db *DB) User
func Get(user User, db *DB, again User)
`},
		OutputGo:    os.Stdout,
		GoFunctions: []string{"serveGet"},
	}).Synthetic(route.Handlers("route.example"), route.Bindings("route.example", routetest.JSONResultPackage))
	if err != nil {
		panic(err)
	}
	// Output:
	// func serveGet(ctx router.Context) {
	// 	testresult.ServeResult(ctx.Writer, ctx.Request, func() (any, error) {
	// 		db := example.Database()
	// 		user := example.CurrentUser(db)
	// 		example.Get(user, db, user)
	// 		return nil, nil
	// 	})
	// }
}

// Callback providers keep their scope open while downstream providers and
// the handler run. Implementations perform cleanup after their callback returns.
func ExampleBindings_scopes() {
	err := (routetest.Env{
		Packages: map[string]string{"route.example": `
type DB struct{}
type Tx struct{}
func Database(use func(*DB) error) error
func Transaction(db *DB, use func(*Tx) error) error
func Post(db *DB, tx *Tx) error
`},
		OutputGo:    os.Stdout,
		GoFunctions: []string{"servePost"},
	}).Synthetic(route.Handlers("route.example"), route.Bindings("route.example", routetest.JSONResultPackage))
	if err != nil {
		panic(err)
	}
	// Output:
	// func servePost(ctx router.Context) {
	// 	testresult.ServeResult(ctx.Writer, ctx.Request, func() (any, error) {
	// 		return nil, example.Database(func(db *example.DB) error {
	// 			return example.Transaction(db, func(tx *example.Tx) error {
	// 				return example.Post(db, tx)
	// 			})
	// 		})
	// 	})
	// }
}

// Path directives compose in dependency order. A remaining-path input must
// make the final path contribution and receives all remaining decoded segments.
func ExampleBindings_paths() {
	err := (routetest.Env{
		Packages: map[string]string{"route.example": `
type API struct{}
// Path: api/v1
func Version() API
// Path: {argname}/{tail...}
func FilesByName(tail []string) []string
func Get(api API, files []string)
`},
		OutputGo:    os.Stdout,
		GoFunctions: []string{"Handler", "serveGet"},
	}).Synthetic(route.Handlers("route.example"), route.Bindings("route.example", routetest.JSONResultPackage))
	if err != nil {
		panic(err)
	}
	// Output:
	// func Handler() http.Handler {
	// 	routes := &router.Router{}
	// 	routes.Register("GET", []string{"api", "v1", "files"}, true, serveGet)
	// 	return routes
	// }
	//
	// func serveGet(ctx router.Context) {
	// 	testresult.ServeResult(ctx.Writer, ctx.Request, func() (any, error) {
	// 		api := example.Version()
	// 		files := example.FilesByName(ctx.RemainingFrom(3))
	// 		example.Get(api, files)
	// 		return nil, nil
	// 	})
	// }
}

// ServeResult wraps argument binding and the handler call. Its implementation
// handles the returned error and serializes the value after provider cleanup.
func ExampleBindings_results() {
	err := (routetest.Env{
		Packages: map[string]string{"route.example": routetest.JSONServeResult + `
type News struct { Title string }
func GetNews() (News, error)
`},
		OutputGo:    os.Stdout,
		GoFunctions: []string{"serveGetNews"},
	}).Synthetic(route.Handlers("route.example"), route.Bindings("route.example"))
	if err != nil {
		panic(err)
	}
	// Output:
	// func serveGetNews(ctx router.Context) {
	// 	example.ServeResult(ctx.Writer, ctx.Request, func() (any, error) {
	// 		response, err := example.GetNews()
	// 		if err != nil {
	// 			return nil, err
	// 		}
	// 		return response, nil
	// 	})
	// }
}

// A method's receiver is provided before its arguments. Context and request
// arguments come directly from the current request and need no providers.
func ExampleHandlers() {
	err := (routetest.Env{
		Packages: map[string]string{"route.example": `
import "context"
import "net/http"
type Controller struct{}
func NewController() *Controller
func (controller *Controller) Get(ctx context.Context, request *http.Request)
`},
		OutputGo:    os.Stdout,
		GoFunctions: []string{"serveGet"},
	}).Synthetic(route.Handlers("route.example"), route.Bindings("route.example", routetest.JSONResultPackage))
	if err != nil {
		panic(err)
	}
	// Output:
	// func serveGet(ctx router.Context) {
	// 	testresult.ServeResult(ctx.Writer, ctx.Request, func() (any, error) {
	// 		controller := example.NewController()
	// 		controller.Get(ctx.Request.Context(), ctx.Request)
	// 		return nil, nil
	// 	})
	// }
}

// Server is the caller-owned application service in ExampleHandlerArgument.
type Server struct{}

// The caller passes its server to Handler. The generated router reuses that
// instance as the method receiver and as a dependency of the status provider.
func ExampleHandlerArgument() {
	// Match the import path of the real type used in HandlerArgument.
	const app = "github.com/generikvault/route_test"
	err := (routetest.Env{
		Packages: map[string]string{app: `package app
type Server struct{}
type Status struct{ Healthy bool }
func ReadStatus(server *Server) Status
func (server *Server) GetStatus(status Status) Status
`},
		OutputGo:    os.Stdout,
		GoFunctions: []string{"Handler"},
	}).Synthetic(
		route.Handlers(app),
		route.Bindings(app, routetest.JSONResultPackage),
		route.HandlerArgument[*Server](),
	)
	if err != nil {
		panic(err)
	}
	// Output:
	// func Handler(dependency *app.Server) http.Handler {
	// 	routes := &router.Router{}
	// 	routes.Register("GET", []string{}, false, func(ctx router.Context) {
	// 		testresult.ServeResult(ctx.Writer, ctx.Request, func() (any, error) {
	// 			status := app.ReadStatus(dependency)
	// 			return dependency.GetStatus(status), nil
	// 		})
	// 	})
	// 	return routes
	// }
}

// Pointer fields are optional; slices collect repeated query values.
func ExampleQueryByName() {
	err := (routetest.Env{
		Packages:    map[string]string{"route.example": `func Get(filter struct { Limit *int; Labels []string })`},
		OutputGo:    os.Stdout,
		GoFunctions: []string{"serveGet"},
	}).Synthetic(route.Handlers("route.example"), route.Bindings(routetest.JSONResultPackage), route.QueryByName("filter"))
	if err != nil {
		panic(err)
	}
	// Output:
	// func serveGet(ctx router.Context) {
	// 	testresult.ServeResult(ctx.Writer, ctx.Request, func() (any, error) {
	// 		var filter struct {
	// 			Limit  *int
	// 			Labels []string
	// 		}
	// 		query := ctx.Request.URL.Query()
	// 		{
	// 			values := query["limit"]
	// 			if len(values) != 0 {
	// 				if len(values) != 1 {
	// 					return nil, fmt.Errorf("%s: expected 1 value, got %d", "query field Limit", len(values))
	// 				}
	// 				parsed, err := strconv.Atoi(values[0])
	// 				if err != nil {
	// 					return nil, err
	// 				}
	// 				item := parsed
	// 				filter.Limit = &item
	// 			}
	// 		}
	// 		{
	// 			values := query["labels"]
	// 			filter.Labels = make([]string, len(values))
	// 			for i, text := range values {
	// 				filter.Labels[i] = text
	// 			}
	// 		}
	// 		example.Get(filter)
	// 		return nil, nil
	// 	})
	// }
}
