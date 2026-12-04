package require_test

import (
	"fmt"
	"os"

	"github.com/generikvault/route"
	"github.com/generikvault/route/require"
	"github.com/generikvault/route/routetest"
)

// A dependency can fulfill a prefix requirement even when it is absent from
// the handler signature. Repeated dependencies count only once.
func ExampleProviderPrefix() {
	err := route.Generate(
		routetest.Synthetic(),
		routetest.Bindings(`
type User struct{}
type V2 struct{}
type Resource struct{}
func CurrentUser() User
// Path: api/v2
func Version() V2
func NewResource(user User, api V2) Resource
`),
		routetest.Handlers(`func Get(resource Resource, user User, again Resource)`),
		require.ProviderPrefix(
			require.ExactlyOne(require.Named("user")),
			require.ExactlyOne(require.Named("api")),
		),
		routetest.OutputGo(os.Stdout, "serveGet"),
	)
	if err != nil {
		panic(err)
	}
	// Output:
	// func serveGet(w http.ResponseWriter, r *http.Request) {
	// 	if err := func() error {
	// 		user := example.CurrentUser()
	// 		api := example.Version()
	// 		resource := example.NewResource(user, api)
	// 		example.Get(resource, user, resource)
	// 		return nil
	// 	}(); err != nil {
	// 		http.Error(w, err.Error(), http.StatusInternalServerError)
	// 	}
	// }
}

func ExampleProviderPrefix_missing() {
	err := route.Generate(
		routetest.Synthetic(),
		routetest.Bindings(`// Path: {argname}/{value}
func Int(value string) int`),
		routetest.Handlers(`func GetNews(newsID int)`),
		require.ProviderPrefix(require.ExactlyOne(require.Type[string]())),
		routetest.OutputGo(os.Stdout, "Handler"),
	)
	fmt.Println(err)
	// Output:
	// route.example.GetNews at handlers_2.go:2:6: provider prefix requirement 1: expected exactly one binding matching string, found 0
}
