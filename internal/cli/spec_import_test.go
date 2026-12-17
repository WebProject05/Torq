package cli

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseOpenAPIAndAutoImport(t *testing.T) {
	spec := `{
		"openapi": "3.0.0",
		"servers": [{"url": "https://api.example.com"}],
		"paths": {
			"/users/{id}": {
				"get": {
					"parameters": [{"name": "id", "in": "path", "example": "42"}]
				}
			},
			"/orders": {
				"post": {
					"requestBody": {
						"content": {
							"application/json": {
								"example": {"item": "book", "qty": 2}
							}
						}
					}
				}
			}
		}
	}`
	path := filepath.Join(t.TempDir(), "openapi.json")
	if err := os.WriteFile(path, []byte(spec), 0644); err != nil {
		t.Fatalf("failed to write openapi spec: %v", err)
	}

	targets, kind, err := ImportSpecAuto(path, "http://localhost:3000")
	if err != nil {
		t.Fatalf("ImportSpecAuto failed: %v", err)
	}
	if kind != "OpenAPI" {
		t.Errorf("expected OpenAPI kind, got %s", kind)
	}
	if len(targets) != 2 {
		t.Fatalf("expected 2 targets, got %d", len(targets))
	}

	foundGet, foundPost := false, false
	for _, tgt := range targets {
		if tgt.Method == "GET" && tgt.URL == "http://localhost:3000/users/42" {
			foundGet = true
		}
		if tgt.Method == "POST" && tgt.URL == "http://localhost:3000/orders" && len(tgt.Body) > 0 {
			foundPost = true
		}
	}
	if !foundGet || !foundPost {
		t.Errorf("unexpected parsed OpenAPI targets: %+v", targets)
	}
}

func TestParsePostmanCollection(t *testing.T) {
	col := `{
		"info": {"name": "Backend API", "schema": "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"},
		"item": [
			{
				"name": "Users",
				"item": [
					{
						"name": "List Users",
						"request": {
							"method": "GET",
							"url": {"raw": "{{baseUrl}}/api/users"},
							"header": [{"key": "Authorization", "value": "Bearer tok"}]
						}
					},
					{
						"name": "Create User",
						"request": {
							"method": "POST",
							"url": "{{baseUrl}}/api/users",
							"body": {"mode": "raw", "raw": "{\"name\":\"alice\"}"}
						}
					}
				]
			}
		]
	}`
	path := filepath.Join(t.TempDir(), "postman.json")
	if err := os.WriteFile(path, []byte(col), 0644); err != nil {
		t.Fatalf("failed to write postman collection: %v", err)
	}

	targets, kind, err := ImportSpecAuto(path, "http://localhost:8080")
	if err != nil {
		t.Fatalf("ImportSpecAuto failed: %v", err)
	}
	if kind != "Postman" {
		t.Errorf("expected Postman kind, got %s", kind)
	}
	if len(targets) != 2 {
		t.Fatalf("expected 2 targets, got %d", len(targets))
	}
	if targets[0].URL != "http://localhost:8080/api/users" || targets[0].Method != "GET" {
		t.Errorf("unexpected first postman target: %+v", targets[0])
	}
	if targets[1].Method != "POST" || string(targets[1].Body) != `{"name":"alice"}` {
		t.Errorf("unexpected second postman target: %+v", targets[1])
	}
}
