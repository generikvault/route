package route_test

import (
	"os"

	"github.com/generikvault/route"
	"github.com/generikvault/route/routetest"
)

// Generate runs in the destination package, just as go generate does.
// Use the existing fixture application's providers, handlers and output package.
func ExampleGenerate() {
	dir, err := os.Getwd()
	if err != nil {
		panic(err)
	}
	if err := os.Chdir("internal/fixture/api"); err != nil {
		panic(err)
	}
	defer func() {
		if err := os.Chdir(dir); err != nil {
			panic(err)
		}
	}()

	err = route.Generate(
		route.Bindings("github.com/generikvault/route", "./internal/fixture/providers/**"),
		route.Handlers("./internal/fixture/handlers/**"),
		route.QueryByName("params"),
		routetest.OutputGo(os.Stdout, "Handler"),
	)
	if err != nil {
		panic(err)
	}
	// Output:
	// func Handler() *router.Router {
	// 	routes := &router.Router{}
	// 	routes.Register("GET", []string{"database", ""}, false, http.HandlerFunc(serveGetDependencies))
	// 	routes.Register("GET", []string{"files", "index"}, false, http.HandlerFunc(serveGetFileIndex))
	// 	routes.Register("GET", []string{"files"}, true, http.HandlerFunc(serveGetFiles))
	// 	routes.Register("GET", []string{"filters"}, false, http.HandlerFunc(serveGetFilters))
	// 	routes.Register("GET", []string{"gitlab"}, false, http.HandlerFunc(serveGetGitlab))
	// 	routes.Register("GET", []string{"hello"}, false, http.HandlerFunc(serveGetIt))
	// 	routes.Register("GET", []string{"result"}, false, http.HandlerFunc(serveGetOptionalResult))
	// 	routes.Register("GET", []string{"preview"}, false, http.HandlerFunc(serveGetPreview))
	// 	routes.Register("GET", []string{"report"}, false, http.HandlerFunc(serveGetReport))
	// 	routes.Register("GET", []string{"scoped"}, false, http.HandlerFunc(serveGetScoped))
	// 	routes.Register("GET", []string{"id", "featured"}, false, http.HandlerFunc(serveGetSpecial))
	// 	routes.Register("GET", []string{"id", ""}, false, http.HandlerFunc(serveGetValue))
	// 	routes.Register("HEAD", []string{"status"}, false, http.HandlerFunc(serveHeadStatus))
	// 	routes.Register("PATCH", []string{"work"}, false, http.HandlerFunc(servePATCHWork))
	// 	routes.Register("POST", []string{}, false, http.HandlerFunc(servePostBody))
	// 	routes.Register("POST", []string{"module", "", "monitor", ""}, false, http.HandlerFunc(servePostMonitor))
	// 	routes.Register("POST", []string{"news-id", ""}, false, http.HandlerFunc(servePostNews))
	// 	routes.Register("PUT", []string{}, false, http.HandlerFunc(servePutBody))
	// 	routes.Register("DELETE", []string{"remove"}, false, http.HandlerFunc(serveDeleteResource))
	// 	return routes
	// }
}

func ExampleFixed() {
	err := route.Generate(
		route.Bindings("github.com/generikvault/route"),
		routetest.Handlers(`
import "github.com/generikvault/route"
func GetStatus(probeAPI, v1 route.Fixed)
`),
		routetest.OutputGo(os.Stdout, "Handler"),
	)
	if err != nil {
		panic(err)
	}
	// Output:
	// func Handler() *router.Router {
	// 	routes := &router.Router{}
	// 	routes.Register("GET", []string{"probe-api", "v1"}, false, http.HandlerFunc(serveGetStatus))
	// 	return routes
	// }
}

// Name-specific providers take priority over type-only providers. A generic
// provider can supply a body whose anonymous type is declared by the handler.
func ExampleBindings_byName() {
	err := route.Generate(
		routetest.Bindings(`
func String() string
func TokenByName() string
func BodyByName[T any]() T
`),
		routetest.Handlers(`func Post(token string, label string, body struct{ Name string })`),
		routetest.OutputGo(os.Stdout, "servePost"),
	)
	if err != nil {
		panic(err)
	}
	// Output:
	// func servePost(w http.ResponseWriter, r *http.Request) {
	// 	if err := func() error {
	// 		token := example.TokenByName()
	// 		label := example.String()
	// 		body := example.BodyByName[struct{ Name string }]()
	// 		example.Post(token, label, body)
	// 		return nil
	// 	}(); err != nil {
	// 		http.Error(w, err.Error(), http.StatusInternalServerError)
	// 	}
	// }
}

// Dependencies precede their consumers. Direct arguments and repeated uses
// share the same resolved provider value within a request.
func ExampleBindings_dependencies() {
	err := route.Generate(
		routetest.Bindings(`
type DB struct{}
type User struct{}
func Database() *DB
func CurrentUser(db *DB) User
`),
		routetest.Handlers(`func Get(user User, db *DB, again User)`),
		routetest.OutputGo(os.Stdout, "serveGet"),
	)
	if err != nil {
		panic(err)
	}
	// Output:
	// func serveGet(w http.ResponseWriter, r *http.Request) {
	// 	if err := func() error {
	// 		db := example.Database()
	// 		user := example.CurrentUser(db)
	// 		example.Get(user, db, user)
	// 		return nil
	// 	}(); err != nil {
	// 		http.Error(w, err.Error(), http.StatusInternalServerError)
	// 	}
	// }
}

// Callback providers keep their scope open while downstream providers and
// the handler run. Implementations perform cleanup after their callback returns.
func ExampleBindings_scopes() {
	err := route.Generate(
		routetest.Bindings(`
type DB struct{}
type Tx struct{}
func Database(use func(*DB) error) error
func Transaction(db *DB, use func(*Tx) error) error
`),
		routetest.Handlers(`func Post(db *DB, tx *Tx) error`),
		routetest.OutputGo(os.Stdout, "servePost"),
	)
	if err != nil {
		panic(err)
	}
	// Output:
	// func servePost(w http.ResponseWriter, r *http.Request) {
	// 	if err := func() error {
	// 		return example.Database(func(db *example.DB) error {
	// 			return example.Transaction(db, func(tx *example.Tx) error {
	// 				return example.Post(db, tx)
	// 			})
	// 		})
	// 	}(); err != nil {
	// 		http.Error(w, err.Error(), http.StatusInternalServerError)
	// 	}
	// }
}

// Path directives compose in dependency order. A remaining-path input must
// make the final path contribution and receives all remaining decoded segments.
func ExampleBindings_paths() {
	err := route.Generate(
		routetest.Bindings(`
type API struct{}
// Path: api/v1
func Version() API
// Path: {argname}/{tail...}
func FilesByName(tail []string) []string
`),
		routetest.Handlers(`func Get(api API, files []string)`),
		routetest.OutputGo(os.Stdout, "Handler", "serveGet"),
	)
	if err != nil {
		panic(err)
	}
	// Output:
	// func Handler() *router.Router {
	// 	routes := &router.Router{}
	// 	routes.Register("GET", []string{"api", "v1", "files"}, true, http.HandlerFunc(serveGet))
	// 	return routes
	// }
	//
	// func serveGet(w http.ResponseWriter, r *http.Request) {
	// 	if err := func() error {
	// 		api := example.Version()
	// 		files := example.FilesByName(router.RemainingPath(r))
	// 		example.Get(api, files)
	// 		return nil
	// 	}(); err != nil {
	// 		http.Error(w, err.Error(), http.StatusInternalServerError)
	// 	}
	// }
}

// ServeResult wraps argument binding and the handler call. Its implementation
// handles the returned error and serializes the value after provider cleanup.
func ExampleBindings_results() {
	err := route.Generate(
		routetest.Bindings(`
import "net/http"
type News struct { Title string }
func ServeResult(w http.ResponseWriter, r *http.Request, run func() (any, error))
`),
		routetest.Handlers(`func GetNews() (News, error)`),
		routetest.OutputGo(os.Stdout, "serveGetNews"),
	)
	if err != nil {
		panic(err)
	}
	// Output:
	// func serveGetNews(w http.ResponseWriter, r *http.Request) {
	// 	example.ServeResult(w, r, func() (any, error) {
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
	err := route.Generate(
		routetest.Bindings(`
type Controller struct{}
func NewController() *Controller
`),
		routetest.Handlers(`
import "context"
import "net/http"
func (controller *Controller) Get(ctx context.Context, request *http.Request)
`),
		routetest.OutputGo(os.Stdout, "serveGet"),
	)
	if err != nil {
		panic(err)
	}
	// Output:
	// func serveGet(w http.ResponseWriter, r *http.Request) {
	// 	if err := func() error {
	// 		controller := example.NewController()
	// 		controller.Get(r.Context(), r)
	// 		return nil
	// 	}(); err != nil {
	// 		http.Error(w, err.Error(), http.StatusInternalServerError)
	// 	}
	// }
}

// Pointer fields are optional; slices collect repeated query values.
func ExampleQueryByName() {
	err := route.Generate(
		route.QueryByName("filter"),
		routetest.Handlers(`func Get(filter struct { Limit *int; Labels []string })`),
		routetest.OutputGo(os.Stdout, "serveGet"),
	)
	if err != nil {
		panic(err)
	}
	// Output:
	// func serveGet(w http.ResponseWriter, r *http.Request) {
	// 	if err := func() error {
	// 		var filter struct {
	// 			Limit  *int
	// 			Labels []string
	// 		}
	// 		query := r.URL.Query()
	// 		{
	// 			values := query["limit"]
	// 			if len(values) != 0 {
	// 				if len(values) != 1 {
	// 					return fmt.Errorf("%s: expected 1 value, got %d", "query field Limit", len(values))
	// 				}
	// 				parsed, err := strconv.Atoi(values[0])
	// 				if err != nil {
	// 					return err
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
	// 		return nil
	// 	}(); err != nil {
	// 		http.Error(w, err.Error(), http.StatusInternalServerError)
	// 	}
	// }
}

// Handler documentation and query declarations become OpenAPI documentation.
func ExampleOpenAPI() {
	err := route.Generate(
		route.OpenAPI(),
		route.QueryByName("filter"),
		routetest.Handlers(`
// GetStatus reports service health.
func GetStatus(filter struct{ Verbose *bool })
`),
		routetest.OutputOpenAPI(os.Stdout),
	)
	if err != nil {
		panic(err)
	}
	// Output:
	// # Code generated by route.Generate. DO NOT EDIT.
	// openapi: 3.1.0
	// info:
	//   title: github.com/generikvault/route
	//   version: 0.0.0
	// paths:
	//   /:
	//     get:
	//       summary: GetStatus reports service health.
	//       parameters:
	//         - name: verbose
	//           in: query
	//           schema:
	//             type: boolean
	//       responses:
	//         "200":
	//           description: OK
	//         "500":
	//           $ref: '#/components/responses/Error500'
	// components:
	//   responses:
	//     Error500:
	//       description: Internal Server Error
	//       content:
	//         text/plain; charset=utf-8:
	//           schema:
	//             type: string
}

// The existing fixture model declares Database with an ID string field.
// The prefix rule changes its schema name from ModelDatabase to APIDatabase.
func ExampleOpenAPIPackagePrefix() {
	err := route.Generate(
		route.OpenAPI(),
		route.OpenAPIPackagePrefix("github.com/generikvault/route/internal/fixture/model", "API"),
		routetest.Bindings(`
import "encoding/json"
import "net/http"
func ServeResult(w http.ResponseWriter, r *http.Request, run func() (any, error)) {
    value, err := run()
    if err != nil {
        http.Error(w, err.Error(), http.StatusInternalServerError)
        return
    }
    w.Header().Set("Content-Type", "application/json")
    json.NewEncoder(w).Encode(value)
}
`),
		routetest.Handlers(`
import "github.com/generikvault/route/internal/fixture/model"
func GetDatabase() model.Database
`),
		routetest.OutputOpenAPI(os.Stdout),
	)
	if err != nil {
		panic(err)
	}
	// Output:
	// # Code generated by route.Generate. DO NOT EDIT.
	// openapi: 3.1.0
	// info:
	//   title: github.com/generikvault/route
	//   version: 0.0.0
	// paths:
	//   /:
	//     get:
	//       responses:
	//         "200":
	//           description: OK
	//           content:
	//             application/json:
	//               schema:
	//                 $ref: '#/components/schemas/APIDatabase'
	//         "500":
	//           $ref: '#/components/responses/Error500'
	// components:
	//   schemas:
	//     APIDatabase:
	//       type: object
	//       properties:
	//         ID:
	//           type: string
	//       required:
	//         - ID
	//   responses:
	//     Error500:
	//       description: Internal Server Error
	//       content:
	//         text/plain; charset=utf-8:
	//           schema:
	//             type: string
}
