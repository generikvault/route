package generator

import (
	"go/types"
	"slices"

	"github.com/generikvault/route/internal/project"
)

// Analysis is the completed route analysis supplied to additional emitters.
// Emitters must treat its contents as read-only.
type Analysis struct {
	plan        routingPlan
	Routes      []Route
	ServeResult project.Function
}

// Route describes an HTTP operation and the values bound from its URL.
type Route struct {
	project.Function
	Method     string
	Path       []string
	PathParams []PathParameter
	Remainder  string
	Result     types.Type
	Query      []QueryParameter
}

// PathParameter describes a variable path segment.
type PathParameter struct {
	Name string
	Type types.Type
}

// QueryParameter describes a field bound from the URL query.
type QueryParameter struct {
	Name    string
	Kind    types.BasicKind
	Pointer bool
	Slice   bool
}

func (plan routingPlan) analysis() Analysis {
	result := Analysis{
		plan:        plan,
		Routes:      make([]Route, 0, len(plan.handlers)),
		ServeResult: plan.serveSource,
	}
	for _, handler := range plan.handlers {
		queryCount := 0
		for _, argument := range handler.arguments {
			queryCount += len(argument.query.fields)
		}
		route := Route{
			Function: handler.Function, Method: handler.method,
			Path: slices.Clone(handler.path), Remainder: handler.remainder,
			Result:     handler.result,
			PathParams: make([]PathParameter, 0, len(handler.pathParams)),
			Query:      make([]QueryParameter, 0, queryCount),
		}
		for _, param := range handler.pathParams {
			route.PathParams = append(route.PathParams, PathParameter{Name: param.name, Type: param.typ})
		}
		for _, argument := range handler.arguments {
			for _, field := range argument.query.fields {
				route.Query = append(route.Query, QueryParameter{
					Name: field.key, Kind: field.kind, Pointer: field.pointer, Slice: field.slice,
				})
			}
		}
		result.Routes = append(result.Routes, route)
	}
	return result
}
