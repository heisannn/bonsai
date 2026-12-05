package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
)

func writeFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestBundleRewritesRefsAndRenamesCollidingResponse(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"openapi.yaml": `openapi: 3.0.3
info: {title: t, version: "1"}
paths:
  /:
    $ref: "./paths/root.yaml#/root"
components:
  schemas:
    Item:
      $ref: "./components/schemas.yaml#/Item"
    ValidationError:
      $ref: "./components/schemas.yaml#/ValidationError"
  responses:
    ValidationError:
      $ref: "./components/responses.yaml#/ValidationError"
`,
		"paths/root.yaml": `root:
  get:
    operationId: getRoot
    responses:
      "200":
        description: ok
        content:
          application/json:
            schema:
              $ref: "../components/schemas.yaml#/Item"
      "422":
        $ref: "../components/responses.yaml#/ValidationError"
`,
		"components/schemas.yaml": `Item:
  type: object
  properties:
    child:
      $ref: "#/Unregistered"
Unregistered:
  type: string
ValidationError:
  type: object
  properties:
    msg: {type: string}
`,
		"components/responses.yaml": `ValidationError:
  description: bad
  content:
    application/json:
      schema:
        $ref: "./schemas.yaml#/ValidationError"
`,
	})

	data, err := Bundle(filepath.Join(dir, "openapi.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := openapi3.NewLoader().LoadFromData(data)
	if err != nil {
		t.Fatalf("bundled spec does not load: %v\n%s", err, data)
	}
	if s := string(data); strings.Contains(s, ".yaml#") {
		t.Fatalf("external ref left in bundle:\n%s", s)
	}

	resp := doc.Paths.Find("/").Get.Responses.Value("200").Value
	if got := resp.Content["application/json"].Schema.Ref; got != "#/components/schemas/Item" {
		t.Errorf("200 schema ref = %q", got)
	}
	if got := doc.Paths.Find("/").Get.Responses.Value("422").Ref; got != "#/components/responses/ValidationError" {
		t.Errorf("422 ref = %q", got)
	}
	item := doc.Components.Schemas["Item"]
	if item.Ref != "" || item.Value == nil || !item.Value.Type.Is("object") {
		t.Errorf("components.schemas.Item was not inlined: %+v", item)
	}
	if child := item.Value.Properties["child"]; child.Ref != "" || !child.Value.Type.Is("string") {
		t.Errorf("unregistered ref was not inlined: %+v", child)
	}
	if got := doc.Components.Responses["ValidationError"].Value.Extensions["x-go-name"]; got != "ValidationErrorResponse" {
		t.Errorf("x-go-name = %v", got)
	}
	if _, ok := doc.Components.Schemas["ValidationError"].Value.Extensions["x-go-name"]; ok {
		t.Errorf("schema must keep its name")
	}
}

func TestBundleRejectsUnregisteredCycle(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"openapi.yaml": `openapi: 3.0.3
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    A:
      $ref: "./s.yaml#/A"
`,
		"s.yaml": `A:
  type: object
  properties:
    b: {$ref: "#/B"}
B:
  type: object
  properties:
    b: {$ref: "#/B"}
`,
	})
	if _, err := Bundle(filepath.Join(dir, "openapi.yaml")); err == nil || !strings.Contains(err.Error(), "circular") {
		t.Fatalf("err = %v, want circular ref error", err)
	}
}

func TestBundleAllowsRegisteredCycle(t *testing.T) {
	dir := writeFiles(t, map[string]string{
		"openapi.yaml": `openapi: 3.0.3
info: {title: t, version: "1"}
paths: {}
components:
  schemas:
    Node:
      $ref: "./s.yaml#/Node"
`,
		"s.yaml": `Node:
  type: object
  properties:
    next: {$ref: "#/Node"}
`,
	})
	data, err := Bundle(filepath.Join(dir, "openapi.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "#/components/schemas/Node") {
		t.Fatalf("self ref not rewritten:\n%s", data)
	}
}

func TestGenerateRealSpecs(t *testing.T) {
	for _, name := range []string{"bancho", "osu", "beatmaps", "avatars", "assets"} {
		code, err := Generate(filepath.Join("..", "..", "docs", "api", name, "openapi.yaml"), name+"api")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if !strings.Contains(code, "type ServerInterface interface") {
			t.Errorf("%s: no ServerInterface in output", name)
		}
	}
}
