package arguments

import (
	"fmt"

	"github.com/generikvault/route"
)

//go:generate go run ../generate.go arguments

type Service struct{ ID string }
type Namespace string
type serviceBinding struct {
	service   *Service
	namespace Namespace
}

// Path: fallback-service
func ProvideService() *Service { return &Service{ID: "fallback"} }

func BindService(service *Service, namespace Namespace) serviceBinding {
	return serviceBinding{service: service, namespace: namespace}
}

func (service *Service) GetService(callerOwned route.Fixed, other *Service, binding serviceBinding) (any, error) {
	if service != other || service != binding.service {
		return nil, fmt.Errorf("expected the same service as receiver, argument, and provider input")
	}
	return nil, fmt.Errorf("%s:%s", binding.namespace, service.ID)
}

func PostService(callerOwned route.Fixed, service *Service) (any, error) {
	return nil, fmt.Errorf("%s", service.ID)
}
