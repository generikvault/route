package require_test

import (
	"fmt"
	"os"

	"github.com/generikvault/route/require"
	"github.com/generikvault/route/routetest"
)

// A dependency can fulfill a prefix requirement even when it is absent from
// the handler signature. Repeated dependencies count only once.
func ExampleProviderPrefix() {
	err := (routetest.Env{
		Bindings: []string{`
type User struct{}
type V2 struct{}
type Resource struct{}
func CurrentUser() User
// Path: api/v2
func Version() V2
func NewResource(user User, api V2) Resource
`},
		Handlers:    []string{`func Get(resource Resource, user User, again Resource)`},
		OutputGo:    os.Stdout,
		GoFunctions: []string{"serveGet"},
	}).Synthetic(require.ProviderPrefix(
		require.ExactlyOne(require.Named("user")),
		require.ExactlyOne(require.Named("api")),
	))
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
	err := (routetest.Env{
		Bindings: []string{`// Path: {argname}/{value}
func Int(value string) int`},
		Handlers:    []string{`func GetNews(newsID int)`},
		OutputGo:    os.Stdout,
		GoFunctions: []string{"Handler"},
	}).Synthetic(require.ProviderPrefix(require.ExactlyOne(require.Type[string]())))
	fmt.Println(err)
	// Output:
	// route.example.GetNews at handlers_2.go:2:6: provider prefix requirement 1: expected exactly one binding matching string, found 0
}
