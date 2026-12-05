package handlers

import (
	"context"
	"fmt"
	"net/http"

	"github.com/generikvault/route"
	"github.com/generikvault/route/internal/fixture/app/model"
	other "github.com/generikvault/route/internal/fixture/app/model/other"
)

func PostNews(ctx context.Context, newsID int) error {
	if trace := model.From(ctx); trace != nil {
		trace.NewsID = newsID
	}
	return nil
}

// PostMonitor selects a monitor in a module.
func PostMonitor(module, monitor model.ID) string {
	return fmt.Sprintf("%d/%d", module, monitor)
}

func GetIt(hello route.Fixed) {}

func GetOptionalResult(result route.Fixed) any { return nil }

func GetGitlab(unrelated model.Gitlab) model.Gitlab {
	return unrelated
}

func GetValue(id string) string {
	return id
}

func GetSpecial(id, featured route.Fixed) string {
	return "fixed"
}

func GetFiles(files []string) []string {
	return files
}

func GetFileIndex(files, index route.Fixed) string {
	return "index"
}

// GetReport returns a report with nested response types from two model packages.
func GetReport(report route.Fixed) model.Report {
	owner := model.Profile{
		Name:    "Ada",
		Address: other.Address{City: "Berlin", Country: "DE"},
	}
	return model.Report{Owner: owner, Detail: other.Detail[model.Profile]{Value: owner}}
}

// GetPreview returns an inline report preview with a named profile.
func GetPreview(preview route.Fixed) (response struct {
	Profile  model.Profile `json:"profile"`
	Metadata struct {
		Source string `json:"source"`
		Count  int    `json:"count"`
	} `json:"metadata"`
}) {
	response.Profile = model.Profile{Name: "Ada", Address: other.Address{City: "Berlin", Country: "DE"}}
	response.Metadata.Source = "reports"
	response.Metadata.Count = 1
	return
}

func PostBody(body struct {
	Left   model.ID
	Right  other.ID
	Label  string `json:"tag"`
	Nested *other.Detail[int]
}) (struct{ Total int }, error) {
	return struct{ Total int }{int(body.Left) + int(body.Right) + body.Nested.Value}, nil
}

func PutBody(body int) int {
	return body
}

func GetFilters(params *struct {
	UserID   int
	Enabled  *bool    `getter:"on"`
	Labels   []string `getter:"label"`
	Optional *int
}, filters route.Fixed) string {
	return fmt.Sprintf("%d:%t:%v:%v", params.UserID, params.Enabled != nil && *params.Enabled, params.Labels, params.Optional == nil)
}

func PATCHWork(work route.Fixed, r model.Probe, err *model.Store, request *http.Request) (int, error) {
	model.Record(request.Context(), "handler")
	switch request.Header.Get("X-Fail") {
	case "handler", "swallow", "both":
		return 0, model.ErrHandler
	}
	return int(r), nil
}

func GetScoped(scoped route.Fixed, probe model.Probe, r *http.Request) int {
	model.Record(r.Context(), "handler")
	return int(probe)
}

func HeadStatus(status route.Fixed, r *http.Request) {
	model.Record(r.Context(), "explicit head")
}

func GetDependencies(user *model.User, action *model.Action, database *model.Database, again *model.User, r *http.Request) (string, error) {
	model.Record(r.Context(), "handler")
	if r.Header.Get("X-Fail") == "handler" {
		return "", model.ErrHandler
	}
	return fmt.Sprintf("%s:%t:%t:%t", database.ID, user.Database == database, action.Database == database, user == again && action.User == user), nil
}

func Getaway(_ complex128) {}
