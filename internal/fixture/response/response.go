// Package response defines the response policy shared by the routing fixtures.
package response

import (
	"encoding/json"
	"log"
	"net/http"
)

func ServeResult(w http.ResponseWriter, _ *http.Request, run func() (any, error)) {
	value, err := run()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if value == nil {
		return
	}
	body, err := json.Marshal(value)
	if err != nil {
		http.Error(w, "encoding failed", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if _, err := w.Write(append(body, '\n')); err != nil {
		log.Printf("writing response: %v", err)
	}
}
