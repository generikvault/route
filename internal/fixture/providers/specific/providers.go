package providers

import (
	"encoding/json"
	"net/http"

	"github.com/generikvault/route/internal/fixture/model"
)

func BodyByName(r *http.Request) (int, error) {
	model.Record(r.Context(), "concrete body")
	var body int
	err := json.NewDecoder(r.Body).Decode(&body)
	return body, err
}
