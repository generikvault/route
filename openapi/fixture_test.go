package openapi

import (
	"bytes"
	"strings"
	"testing"

	"github.com/generikvault/route"
	"github.com/generikvault/route/internal/routetest"
	"gopkg.in/yaml.v3"
)

func generateOpenAPITestDocument(t *testing.T) []byte {
	t.Helper()
	var output bytes.Buffer
	env := routetest.Env{
		OutputOpenAPI: &output,
		Packages: map[string]string{
			"route.test/other": `package other
type Address struct {
	City string "json:\"city\""
	Country string "json:\"country\""
}
type Detail[T any] struct{ Value T }
`,
			"route.test/model": `package model
import "encoding/json"
import "route.test/other"
type ID int
type Gitlab string
func (g Gitlab) MarshalJSON() ([]byte, error) { return json.Marshal(string(g)) }
type Report struct {
	Owner Profile "json:\"owner\""
	Detail other.Detail[Profile] "json:\"detail\""
	Optional *other.Detail[string] "json:\"optional,omitempty\""
}
type Profile struct {
	Name string "json:\"name\""
	Address other.Address "json:\"address\""
}
`,
			"route.test/bindings": `package bindings
import "route.test/model"
` + strings.Replace(routetest.JSONServeResult, `"encoding/json"`, `json "encoding/json/v2"`, 1) + `
type Fixed struct{}

// Path: {argname}
func ProvideFixed() Fixed
// Path: {argname}/{id}
func IntID(id string) model.ID
// Path: files/{tail...}
func FilesByName(tail []string) []string
// Path: gitlab
func Gitlab() model.Gitlab

func BodyByName[T any](r *http.Request) (T, error) {
	var body T
	err := json.UnmarshalRead(r.Body, &body)
	return body, err
}
`,
			"route.test/endpoints": `package endpoints
import "route.test/bindings"
import "route.test/model"
import "route.test/other"
// PostMonitor selects a monitor in a module.
func PostMonitor(module, monitor model.ID) string
func GetFiles(files []string) []string
func GetGitlab(unrelated model.Gitlab) model.Gitlab
func PostBody(body struct {
	Left, Right model.ID
	Label string "json:\"tag\""
	Nested *other.Detail[int]
})
func PutBody(body int)
func GetReport(report bindings.Fixed) model.Report
func GetPreview(preview bindings.Fixed) struct {
	Profile model.Profile "json:\"profile\""
	Metadata struct {
		Source string "json:\"source\""
		Count int "json:\"count\""
	} "json:\"metadata\""
}
`,
		},
	}
	err := env.Synthetic(
		route.Handlers("route.test/endpoints"),
		route.Bindings("route.test/bindings"),
		Enable(),
		PackagePrefix("route.test/other", "Other"),
	)
	if err != nil {
		t.Fatal(err)
	}
	return output.Bytes()
}

func TestGeneratedOpenAPIPath(t *testing.T) {
	content := generateOpenAPITestDocument(t)
	var spec struct {
		Paths map[string]map[string]openAPIOperation `yaml:"paths"`
	}
	if err := yaml.Unmarshal(content, &spec); err != nil {
		t.Fatal(err)
	}
	op := spec.Paths["/module/{module-id}/monitor/{monitor-id}"]["post"]
	if op.Summary == "" || len(op.Parameters) != 2 {
		t.Fatalf("unexpected monitor operation: %+v", op)
	}
	for i, name := range []string{"module-id", "monitor-id"} {
		param := op.Parameters[i]
		if param.Name != name || param.In != "path" || !param.Required || param.Schema.Type != "integer" {
			t.Errorf("unexpected path parameter %d: %+v", i, param)
		}
	}
	remainder := spec.Paths["/files/{files-tail}"]["get"]
	if len(remainder.Parameters) != 1 {
		t.Fatalf("unexpected file path operation: %+v", remainder)
	}
	param := remainder.Parameters[0]
	if param.Name != "files-tail" || param.In != "path" || !param.Required || !param.Remainder || param.Schema.Type != "string" {
		t.Errorf("unexpected remainder parameter: %+v", param)
	}
	base, exists := spec.Paths["/files"]["get"]
	if !exists || len(base.Parameters) != 0 {
		t.Errorf("unexpected base operation: %+v", base)
	}
	for _, operation := range []openAPIOperation{base, remainder} {
		schema := operation.Responses["200"].Content["application/json"].Schema
		if schema.Type != "array" || schema.Items == nil || schema.Items.Type != "string" || len(schema.AnyOf) != 0 {
			t.Errorf("unexpected JSON v2 file response: %+v", schema)
		}
	}
	if op.RequestBody != nil || base.RequestBody != nil {
		t.Fatal("providers that do not decode the body must not add requestBody")
	}
	post := spec.Paths["/"]["post"]
	put := spec.Paths["/"]["put"]
	if post.RequestBody == nil || put.RequestBody == nil {
		t.Fatal("expected JSON request bodies for POST and PUT")
	}
	payload := post.RequestBody.Content["application/json"].Schema
	if payload.Type != "object" || payload.Properties["Left"].Type != "integer" ||
		payload.Properties["tag"].Type != "string" || strings.Join(payload.Required, ",") != "Left,Nested,Right,tag" {
		t.Errorf("unexpected generic JSON request schema: %+v", payload)
	}
	if alternatives := payload.Properties["Nested"].AnyOf; len(alternatives) != 2 ||
		alternatives[0].Ref != "#/components/schemas/OtherDetailInt" {
		t.Errorf("unexpected nested request component: %+v", alternatives)
	}
	if schema := put.RequestBody.Content["application/json"].Schema; schema.Type != "integer" {
		t.Errorf("unexpected concrete JSON request schema: %+v", schema)
	}
	gitlab := spec.Paths["/gitlab"]["get"].Responses["200"].Content["application/json"].Schema
	if gitlab.Type != "string" {
		t.Errorf("unexpected schema for marshaler in an imported model package: %+v", gitlab)
	}
}

func TestGeneratedOpenAPINestedResponse(t *testing.T) {
	content := generateOpenAPITestDocument(t)
	var spec struct {
		Paths      map[string]map[string]openAPIOperation `yaml:"paths"`
		Components struct {
			Schemas map[string]openAPISchema `yaml:"schemas"`
		} `yaml:"components"`
	}
	if err := yaml.Unmarshal(content, &spec); err != nil {
		t.Fatal(err)
	}
	resolve := func(schema openAPISchema) openAPISchema {
		t.Helper()
		name, ok := strings.CutPrefix(schema.Ref, "#/components/schemas/")
		if !ok {
			t.Fatalf("expected component reference, got %+v", schema)
		}
		definition, ok := spec.Components.Schemas[name]
		if !ok || definition.Type != "object" {
			t.Fatalf("missing object schema for %s: %+v", name, definition)
		}
		return definition
	}
	response := spec.Paths["/report"]["get"].Responses["200"].Content["application/json"].Schema
	if response.Ref != "#/components/schemas/ModelReport" {
		t.Errorf("unexpected report name: %s", response.Ref)
	}
	report := resolve(response)
	owner := resolve(report.Properties["owner"])
	address := resolve(owner.Properties["address"])
	if report.Properties["owner"].Ref != "#/components/schemas/ModelProfile" || owner.Properties["address"].Ref != "#/components/schemas/OtherAddress" {
		t.Errorf("unexpected package prefixes: %+v, %+v", report, owner)
	}
	if owner.Properties["name"].Type != "string" || address.Properties["city"].Type != "string" || address.Properties["country"].Type != "string" {
		t.Errorf("unexpected profile or address schema: %+v, %+v", owner, address)
	}
	detail := resolve(report.Properties["detail"])
	if detail.Properties["Value"].Ref != report.Properties["owner"].Ref {
		t.Errorf("generic detail does not reuse the profile schema: %+v", detail)
	}
	optional := report.Properties["optional"]
	if len(optional.AnyOf) != 2 || optional.AnyOf[1].Type != "null" {
		t.Fatalf("unexpected optional detail: %+v", optional)
	}
	if detail := resolve(optional.AnyOf[0]); detail.Properties["Value"].Type != "string" {
		t.Errorf("unexpected string detail: %+v", detail)
	}
	if strings.Join(report.Required, ",") != "detail,owner" {
		t.Errorf("unexpected required report fields: %v", report.Required)
	}
	anonymous := spec.Paths["/preview"]["get"].Responses["200"].Content["application/json"].Schema
	metadata := anonymous.Properties["metadata"]
	if anonymous.Ref != "" || anonymous.Type != "object" || metadata.Ref != "" || metadata.Type != "object" || metadata.Properties["source"].Type != "string" || metadata.Properties["count"].Type != "integer" {
		t.Errorf("anonymous structs must remain inline: %+v", anonymous)
	}
	if anonymous.Properties["profile"].Ref != report.Properties["owner"].Ref {
		t.Errorf("anonymous response does not reuse the profile schema: %+v", anonymous)
	}
}
