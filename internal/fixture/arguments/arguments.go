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

func BindService(service *Service, namespace Namespace) serviceBinding {
	return serviceBinding{service: service, namespace: namespace}
}

func (service *Service) GetService(callerOwned route.Fixed, other *Service, binding serviceBinding) (string, error) {
	if service != other || service != binding.service {
		return "", fmt.Errorf("expected the same service as receiver, argument, and provider input")
	}
	return string(binding.namespace) + ":" + service.ID, nil
}
