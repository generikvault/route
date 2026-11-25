package handlers

import (
	"context"
	"fmt"
	"net/http"

	"github.com/generikvault/route"
	first "github.com/generikvault/route/internal/fixture/model"
	second "github.com/generikvault/route/internal/fixture/other"
)

func PostNews(ctx context.Context, newsID int) error {
	if trace := first.From(ctx); trace != nil {
		trace.NewsID = newsID
	}
	return nil
}

// PostMonitor selects a monitor in a module.
func PostMonitor(module, monitor first.ID) string {
	return fmt.Sprintf("%d/%d", module, monitor)
}

func GetIt(hello route.Fixed) {}

func GetOptionalResult(result route.Fixed) any { return nil }

func GetGitlab(unrelated first.Gitlab) first.Gitlab {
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

func PostBody(body struct {
	Left   first.ID
	Right  second.ID
	Label  string `json:"tag"`
	Nested *second.Detail[int]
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

func PATCHWork(work route.Fixed, r first.Probe, err *first.Store, request *http.Request) (int, error) {
	first.Record(request.Context(), "handler")
	switch request.Header.Get("X-Fail") {
	case "handler", "swallow", "both":
		return 0, first.ErrHandler
	}
	return int(r), nil
}

func GetScoped(scoped route.Fixed, probe first.Probe, r *http.Request) int {
	first.Record(r.Context(), "handler")
	return int(probe)
}

func HeadStatus(status route.Fixed, r *http.Request) {
	first.Record(r.Context(), "explicit head")
}

func Getaway(_ complex128) {}
