// Package openapi provides route options for generating OpenAPI documents.
package openapi

import (
	"github.com/generikvault/route/internal/project"
	"go/types"
)

// handler contains the route metadata needed to document an operation.
type handler struct {
	project.Function
	Method     string
	Path       []string
	PathParams []pathParameter
	Remainder  string
	Result     types.Type
	Query      []queryParameter
}

// pathParameter describes a variable path segment.
type pathParameter struct {
	Name string
	Type types.Type
}

// queryParameter describes a field bound from the URL query.
type queryParameter struct {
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
