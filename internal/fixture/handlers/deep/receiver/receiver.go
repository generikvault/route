package receiver

import (
	"net/http"

	"github.com/generikvault/route"
	"github.com/generikvault/route/internal/fixture/model"
)

type Service struct{}

func (svc *Service) DeleteResource(remove route.Fixed, r *http.Request) {
	model.Record(r.Context(), "receiver")
}
