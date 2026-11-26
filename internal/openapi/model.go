// Package openapi builds OpenAPI documents from analyzed routes and Go types.
package openapi

import (
	"github.com/generikvault/route/internal/project"
	"go/types"
)

// Handler contains the route metadata needed to document an operation.
type Handler struct {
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

var (
	errorType  = types.Universe.Lookup("error").Type()
	anyType    = types.Universe.Lookup("any").Type()
	stringType = types.Typ[types.String]
)
