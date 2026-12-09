package defaults

import (
	"fmt"

	"github.com/generikvault/route"
)

//go:generate go run ../generate.go defaults

type Resource struct{ ID string }
type Check struct{ City string }

// Path: external/{value}
func ProvideResource(value string) *Resource { return &Resource{ID: value} }

// Path: check
func ProvideCheck() Check { return Check{City: "Berlin"} }

func GetStatus(status route.Fixed, id string, count int, enabled bool, ratio float64) (any, error) {
	if id != "a/b" || count != 12 || !enabled || ratio != 1.5 {
		return nil, fmt.Errorf("unexpected values: %q, %d, %t, %g", id, count, enabled, ratio)
	}
	return nil, nil
}

func GetExternal(resource, again *Resource, check Check) (any, error) {
	if resource.ID != "42" || again != resource || check.City != "Berlin" {
		return nil, fmt.Errorf("unexpected resources: %+v, %+v, %+v", resource, again, check)
	}
	return nil, nil
}
