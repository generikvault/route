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

func GetStatus(status route.Fixed, id string, count int, enabled bool, ratio float64) error {
	if id != "a/b" || count != 12 || !enabled || ratio != 1.5 {
		return fmt.Errorf("unexpected values: %q, %d, %t, %g", id, count, enabled, ratio)
	}
	return nil
}

func GetExternal(resource, again *Resource, check Check) error {
	if resource.ID != "42" || again != resource || check.City != "Berlin" {
		return fmt.Errorf("unexpected resources: %+v, %+v, %+v", resource, again, check)
	}
	return nil
}
