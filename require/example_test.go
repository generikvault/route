package require_test

import (
	"fmt"
	"os"

	"github.com/generikvault/route"
	"github.com/generikvault/route/internal/routetest"
	"github.com/generikvault/route/require"
)

// A dependency can fulfill a prefix requirement even when it is absent from
// the handler signature. Repeated dependencies count only once.
func ExampleProviderPrefix() {
	err := (routetest.Env{
		Packages: map[string]string{"route.example": `
type User struct{}
type V2 struct{}
type Resource struct{}
func CurrentUser() User
// Path: api/v2
func Version() V2
func NewResource(user User, api V2) Resource
func Get(resource Resource, user User, again Resource) (string, error)
`},
		OutputGo:    os.Stdout,
		GoFunctions: []string{"serveGet"},
	}).Synthetic(route.Handlers("route.example"), route.Bindings("route.example", routetest.JSONResultPackage), require.ProviderPrefix(
		require.ExactlyOne(require.Named("user")),
		require.ExactlyOne(require.Named("api")),
	))
	if err != nil {
		panic(err)
	}
	// Output:
	// func serveGet(ctx router.Context) {
	// 	testresult.ServeResult(ctx.Writer, ctx.Request, func() (any, error) {
	// 		user := example.CurrentUser()
	// 		api := example.Version()
	// 		resource := example.NewResource(user, api)
	// 		response, err := example.Get(resource, user, resource)
	// 		if err != nil {
	// 			return nil, err
	// 		}
	// 		return response, nil
	// 	})
	// }
}

func ExampleProviderPrefix_missing() {
	err := (routetest.Env{
		Packages: map[string]string{"route.example": `
// Path: {argname}/{value}
func Int(value string) int
func GetNews(newsID int) (string, error)
`},
		OutputGo:    os.Stdout,
		GoFunctions: []string{"Handler"},
	}).Synthetic(route.Handlers("route.example"), route.Bindings("route.example"), require.ProviderPrefix(require.ExactlyOne(require.Type[string]())))
	fmt.Println(err)
	// Output:
	// route.example.GetNews at route.example.go:5:6: provider prefix requirement 1: expected exactly one binding matching string, found 0
}
