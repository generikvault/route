// Package require defines generation-time contracts for resolved provider chains.
package require

import (
	"fmt"
	"go/token"
	"reflect"

	"github.com/generikvault/route"
	"github.com/generikvault/route/internal/generator"
	"github.com/generikvault/route/internal/routing"
)

// Selector identifies a provider binding by its delivered type, consuming
// argument name, or both. Use Type, Named, or NamedType to construct one.
type Selector struct {
	selector routing.ProviderSelector
	named    bool
}

// Type selects bindings delivering exactly T, rather than types assignable to T.
// Aliases match their target type. Generic providers match their instantiated type.
func Type[T any]() Selector {
	return Selector{selector: routing.ProviderSelector{Type: reflect.TypeFor[T]()}}
}

// Named selects bindings by the consuming argument name, normalized to kebab
// case as in route's ByName provider selection. Name must be a Go identifier
// other than _. For shared bindings, the first consuming argument defines the name.
func Named(name string) Selector {
	return Selector{selector: routing.ProviderSelector{Name: name}, named: true}
}

// NamedType selects bindings matching both the consuming argument name and T.
func NamedType[T any](name string) Selector {
	selector := Named(name)
	selector.selector.Type = reflect.TypeFor[T]()
	return selector
}

// Requirement describes the allowed alternatives for one provider binding.
// Construct a Requirement with ExactlyOne.
type Requirement struct {
	selectors []Selector
}

// ExactlyOne requires exactly one binding in the entire resolved provider chain
// to match any of the selectors. A binding matching multiple selectors counts
// once. Both a missing match and multiple matching bindings are errors.
func ExactlyOne(selectors ...Selector) Requirement {
	return Requirement{selectors: append([]Selector(nil), selectors...)}
}

// ProviderPrefix requires each handler's resolved provider chain to start with
// the requirements in the given order. Each requirement must also match exactly
// one binding across the entire chain, including bindings after the prefix.
//
// Dependencies precede their consumers, including method receivers. Shared
// bindings count once, just as they execute once. Context, request, query, and
// provider path inputs are not provider bindings and do not occupy positions.
// Further providers after the prefix are allowed if they match no requirement.
// Every ProviderPrefix option applies independently to every handler.
func ProviderPrefix(requirements ...Requirement) route.Option {
	prefix := make([]routing.ProviderRequirement, len(requirements))
	var problem error
	if len(requirements) == 0 {
		problem = fmt.Errorf("require.ProviderPrefix: expected at least one requirement")
	}
	for i, requirement := range requirements {
		if len(requirement.selectors) == 0 {
			problem = fmt.Errorf("require.ProviderPrefix: requirement %d: ExactlyOne needs at least one selector", i+1)
		}
		for _, selector := range requirement.selectors {
			s := selector.selector
			if s.Name == "" && s.Type == nil {
				problem = fmt.Errorf("require.ProviderPrefix: requirement %d: empty selector", i+1)
			} else if selector.named && (!token.IsIdentifier(s.Name) || s.Name == "_") {
				problem = fmt.Errorf("require.ProviderPrefix: requirement %d: invalid argument name %q", i+1, s.Name)
			}
			prefix[i].Selectors = append(prefix[i].Selectors, s)
		}
	}
	return func(cfg *generator.Config) error {
		if problem != nil {
			return problem
		}
		return routing.ProviderPrefix(cfg, prefix)
	}
}
