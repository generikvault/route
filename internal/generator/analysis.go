package generator

import (
	"go/types"

	"github.com/generikvault/route/internal/project"
)

// Analysis is the completed route analysis supplied to additional emitters.
// Emitters must treat its contents as read-only.
type Analysis struct {
	Routes      []Route
	ServeResult project.Function

	// Plan carries the analyzer-specific emission plan. Matching emitters check
	// its concrete type; metadata-only emitters use Routes and ServeResult.
	// Like the shared metadata, the plan must be treated as read-only.
	Plan any
}

// Route describes an HTTP operation and its resolved inputs.
type Route struct {
	project.Function
	Method     string
	Path       []string
	PathParams []PathParameter
	Remainder  string
	Result     types.Type
	Query      []QueryParameter
	Providers  []ProviderBinding
}

// ProviderBinding identifies a resolved provider and its concrete value type.
type ProviderBinding struct {
	project.Function
	Type types.Type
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
