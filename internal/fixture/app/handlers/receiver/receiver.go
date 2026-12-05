package receiver

import (
	"encoding/json/v2"
	"net/http"

	"github.com/generikvault/route"
	"github.com/generikvault/route/internal/fixture/app/model"
)

type Service struct{}

func (svc *Service) DeleteResource(remove route.Fixed, r *http.Request) {
	model.Record(r.Context(), "receiver")
}

func BodyByName(r *http.Request) (int, error) {
	model.Record(r.Context(), "concrete body")
	var body int
	err := json.UnmarshalRead(r.Body, &body)
	return body, err
}
