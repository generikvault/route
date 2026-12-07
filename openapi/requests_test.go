package openapi

import (
	"go/types"
	"strings"
	"testing"

	"github.com/generikvault/route/internal/generator"
)

func TestProviderPayload(t *testing.T) {
	tests := []struct {
		name, body string
		want       types.Type
		v2         bool
		conflict   bool
	}{
		{name: "decoder alias", body: `
			var payload string
			decoder := json.NewDecoder(r.Body)
			decoder.Decode(&payload)
		`, want: types.Typ[types.String]},
		{name: "buffered JSON", body: `
			var payload int
			data, err := io.ReadAll(r.Body)
			if err != nil { return }
			json.Unmarshal(data, &payload)
		`, want: types.Typ[types.Int]},
		{name: "v2 streaming", body: `
			var payload bool
			jsonv2.UnmarshalDecode(jsontext.NewDecoder(r.Body), &payload)
		`, want: types.Typ[types.Bool], v2: true},
		{name: "unrelated JSON", body: `
			var payload int
			json.Unmarshal([]byte(r.Header.Get("X-Data")), &payload)
			jsonv2.UnmarshalRead((&http.Request{}).Body, &payload)
		`},
		{name: "reassigned decoder", body: `
			var payload int
			decoder := json.NewDecoder(r.Body)
			decoder = json.NewDecoder(nil)
			decoder.Decode(&payload)
		`},
		{name: "conflicting targets", body: `
			var first int
			var second string
			json.NewDecoder(r.Body).Decode(&first)
			json.NewDecoder(r.Body).Decode(&second)
		`, conflict: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// Reuse the type-checked test source; only the request parameter matters.
			source := responseTestFunction(t, tt.body)
			payload, err := providerPayload(generator.ProviderBinding{Function: source})
			if tt.conflict {
				if err == nil || !strings.Contains(err.Error(), "conflicting JSON request decode targets") {
					t.Fatalf("expected conflicting decode targets, got %v", err)
				}
				return
			}
			if err != nil || payload.typ != tt.want || payload.v2 != tt.v2 {
				t.Fatalf("payload = %+v, error = %v; want type %v and v2=%v", payload, err, tt.want, tt.v2)
			}
		})
	}
}

func TestRequestBodyRejectsCustomJSONMethods(t *testing.T) {
	for _, tt := range []struct {
		body, method string
	}{
		{`var input struct{ Field CustomInput }; json.NewDecoder(r.Body).Decode(&input)`, "UnmarshalJSON"},
		{`var input CustomStreamingInput; jsonv2.UnmarshalRead(r.Body, &input)`, "UnmarshalJSONFrom"},
		{`var input CustomOutput; json.NewDecoder(r.Body).Decode(&input)`, "MarshalJSON"},
	} {
		t.Run(tt.method, func(t *testing.T) {
			source := responseTestFunction(t, tt.body)
			body, err := requestBody([]generator.ProviderBinding{{Function: source}}, newJSONSchemas())
			if body != nil || err == nil || !strings.Contains(err.Error(), "custom "+tt.method) {
				t.Fatalf("body = %+v, error = %v; want a custom %s error", body, err, tt.method)
			}
		})
	}
}

func TestRequestAndResponseReuseNamedSchema(t *testing.T) {
	provider := responseTestFunction(t, `var input Problem; jsonv2.UnmarshalRead(r.Body, &input)`)
	response := responseTestFunction(t, `
		value, err := run()
		if err != nil { return }
		w.Header().Set("Content-Type", "application/json")
		jsonv2.MarshalWrite(w, value)
	`)
	schemas := newJSONSchemas()
	typ := provider.Func.Pkg().Scope().Lookup("Problem").Type()
	responses, err := serveResponses(response, typ, schemas)
	if err != nil {
		t.Fatal(err)
	}
	body, err := requestBody([]generator.ProviderBinding{{Function: provider}}, schemas)
	if err != nil {
		t.Fatal(err)
	}
	got := body.Content["application/json"].Schema.Ref
	want := responses["200"].Content["application/json"].Schema.Ref
	if got == "" || got != want || len(schemas.definitions) != 1 {
		t.Fatalf("request schema = %q, response schema = %q, definitions = %v", got, want, schemas.definitions)
	}
}
