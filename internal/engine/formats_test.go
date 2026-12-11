package engine

import (
	"testing"
)

func TestStripJSONC(t *testing.T) {
	src := `{
  // line comment
  "msg": "a, ] // keep",
  /* block comment */
  "arr": [1, 2,],
}`
	cleaned := StripJSONC(src)
	if cleaned == "" || cleaned == src {
		t.Fatalf("expected JSONC comments and trailing commas to be stripped: %s", cleaned)
	}
	simple := StripJSONC(`{"msg": "a, ] b", "arr": [1, 2,],}`)
	if simple != `{"msg": "a, ] b", "arr": [1, 2]}` {
		t.Fatalf("StripJSONC corrupted string or commas: %s", simple)
	}
}

func TestParseSimpleYAML(t *testing.T) {
	y, err := ParseSimpleYAML("items:\n  - one\n  - two\n  - three\nurl: https://example.com:8080/a\nserver:\n  port: 8080\n  tls: true\n")
	if err != nil {
		t.Fatal(err)
	}
	m := y.(map[string]any)
	if items, ok := m["items"].([]any); !ok || len(items) != 3 {
		t.Fatalf("expected 3 YAML list items, got %#v", m["items"])
	}
	if m["url"] != "https://example.com:8080/a" {
		t.Fatalf("URL mangled: %#v", m["url"])
	}
	srv := m["server"].(map[string]any)
	if srv["port"] != float64(8080) || srv["tls"] != true {
		t.Fatalf("unexpected nested server map: %#v", srv)
	}
}

func TestParseSimpleTOMLEnvAndCSV(t *testing.T) {
	tomlData, err := ParseSimpleTOML("[package]\nname = \"demo\"\nedition = \"2021\"\n")
	if err != nil {
		t.Fatal(err)
	}
	pkg := tomlData.(map[string]any)["package"].(map[string]any)
	if pkg["name"] != "demo" || pkg["edition"] != "2021" {
		t.Fatalf("unexpected TOML package: %#v", pkg)
	}

	envData, err := ParseEnvOrINI("APP_ENV=production\nPORT=3000\n")
	if err != nil {
		t.Fatal(err)
	}
	envMap := envData.(map[string]any)
	if envMap["APP_ENV"] != "production" {
		t.Fatalf("unexpected env map: %#v", envMap)
	}

	csvData, err := ParseCSVAsStructured("name,score\nalice,95\nbob,88\n")
	if err != nil {
		t.Fatal(err)
	}
	rows := csvData.(map[string]any)["rows"].([]any)
	if len(rows) != 2 || rows[0].(map[string]any)["name"] != "alice" {
		t.Fatalf("unexpected CSV rows: %#v", rows)
	}
}

func TestValidateSimpleJSONSchema(t *testing.T) {
	schema := map[string]any{
		"type":     "object",
		"required": []any{"name", "count"},
		"properties": map[string]any{
			"name":  map[string]any{"type": "string"},
			"count": map[string]any{"type": "number"},
		},
	}
	good := map[string]any{"name": "nut", "count": float64(3)}
	if errs := ValidateSimpleJSONSchema(good, schema, "$"); len(errs) != 0 {
		t.Fatalf("expected 0 schema errors, got %v", errs)
	}
	bad := map[string]any{"name": float64(123)}
	if errs := ValidateSimpleJSONSchema(bad, schema, "$"); len(errs) < 2 {
		t.Fatalf("expected required and type errors, got %v", errs)
	}
}
