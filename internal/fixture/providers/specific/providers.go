package providers

import (
	"encoding/json/v2"
	"net/http"

	"github.com/generikvault/route/internal/fixture/model"
)

func BodyByName(r *http.Request) (int, error) {
	model.Record(r.Context(), "concrete body")
	var body int
	err := json.UnmarshalRead(r.Body, &body)
	return body, err
}
