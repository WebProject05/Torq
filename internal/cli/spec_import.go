package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"

	"torq/internal/config"
)

var pathParamRe = regexp.MustCompile(`\{([^}]+)\}`)

// ImportSpecAuto detects whether a JSON file is an OpenAPI/Swagger spec or a Postman collection and parses it.
func ImportSpecAuto(path, baseURLOverride string) ([]config.TargetSpec, string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, "", fmt.Errorf("failed to read spec file %q: %w", path, err)
	}
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})

	var probe map[string]json.RawMessage
	if err := json.Unmarshal(data, &probe); err != nil {
		return nil, "", fmt.Errorf("invalid JSON in %q: %w", path, err)
	}

	if _, ok := probe["openapi"]; ok {
		targets, err := parseOpenAPIData(data, baseURLOverride)
		return targets, "OpenAPI", err
	}
	if _, ok := probe["swagger"]; ok {
		targets, err := parseOpenAPIData(data, baseURLOverride)
		return targets, "Swagger", err
	}
	if _, ok := probe["paths"]; ok {
		targets, err := parseOpenAPIData(data, baseURLOverride)
		return targets, "OpenAPI", err
	}
	if _, ok := probe["item"]; ok {
		targets, err := parsePostmanData(data, baseURLOverride)
		return targets, "Postman", err
	}

	return nil, "", fmt.Errorf("unrecognized spec format in %q (expected OpenAPI/Swagger or Postman v2 JSON)", path)
}

// ParseOpenAPI loads an OpenAPI 3.x or Swagger 2.0 JSON file into []config.TargetSpec.
func ParseOpenAPI(path, baseURLOverride string) ([]config.TargetSpec, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read OpenAPI spec %q: %w", path, err)
	}
	return parseOpenAPIData(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}), baseURLOverride)
}

func parseOpenAPIData(data []byte, baseURLOverride string) ([]config.TargetSpec, error) {
	var spec struct {
		Servers []struct {
			URL string `json:"url"`
		} `json:"servers"`
		Host     string   `json:"host"`
		BasePath string   `json:"basePath"`
		Schemes  []string `json:"schemes"`
		Paths    map[string]map[string]struct {
			Parameters []struct {
				Name    string          `json:"name"`
				In      string          `json:"in"`
				Example json.RawMessage `json:"example"`
				Schema  *struct {
					Example json.RawMessage `json:"example"`
				} `json:"schema"`
			} `json:"parameters"`
			RequestBody *struct {
				Content map[string]struct {
					Example json.RawMessage `json:"example"`
					Schema  *struct {
						Example json.RawMessage `json:"example"`
					} `json:"schema"`
				} `json:"content"`
			} `json:"requestBody"`
		} `json:"paths"`
	}

	if err := json.Unmarshal(data, &spec); err != nil {
		return nil, fmt.Errorf("failed to parse OpenAPI JSON: %w", err)
	}

	base := strings.TrimRight(strings.TrimSpace(baseURLOverride), "/")
	if base == "" {
		if len(spec.Servers) > 0 && spec.Servers[0].URL != "" {
			base = strings.TrimRight(spec.Servers[0].URL, "/")
		} else if spec.Host != "" {
			scheme := "https"
			if len(spec.Schemes) > 0 && spec.Schemes[0] != "" {
				scheme = spec.Schemes[0]
			}
			base = scheme + "://" + strings.TrimRight(spec.Host, "/") + strings.TrimRight(spec.BasePath, "/")
		}
	}
	if base == "" {
		return nil, fmt.Errorf("OpenAPI spec has no server/host URL; pass --base-url (e.g. --base-url http://localhost:3000)")
	}

	validMethods := map[string]bool{
		"GET": true, "POST": true, "PUT": true, "DELETE": true, "PATCH": true, "HEAD": true,
	}

	var targets []config.TargetSpec
	for rawPath, ops := range spec.Paths {
		for method, op := range ops {
			m := strings.ToUpper(method)
			if !validMethods[m] {
				continue
			}

			paramVals := make(map[string]string)
			for _, p := range op.Parameters {
				if p.In == "path" && p.Name != "" {
					if val := rawJSONToSample(p.Example); val != "" {
						paramVals[p.Name] = val
					} else if p.Schema != nil {
						if val := rawJSONToSample(p.Schema.Example); val != "" {
							paramVals[p.Name] = val
						}
					}
				}
			}

			resolvedPath := pathParamRe.ReplaceAllStringFunc(rawPath, func(match string) string {
				name := strings.TrimSuffix(strings.TrimPrefix(match, "{"), "}")
				if v, ok := paramVals[name]; ok {
					return v
				}
				return "1"
			})

			fullURL := base + "/" + strings.TrimLeft(resolvedPath, "/")
			var body []byte
			var headers []string

			if op.RequestBody != nil {
				if media, ok := op.RequestBody.Content["application/json"]; ok {
					if len(media.Example) > 0 {
						body = media.Example
					} else if media.Schema != nil && len(media.Schema.Example) > 0 {
						body = media.Schema.Example
					}
					headers = append(headers, "Content-Type: application/json")
				}
			}

			targets = append(targets, config.TargetSpec{
				URL:     fullURL,
				Method:  m,
				Headers: headers,
				Body:    body,
			})
		}
	}

	if len(targets) == 0 {
		return nil, fmt.Errorf("no HTTP endpoints found in OpenAPI spec")
	}
	return targets, nil
}

// ParsePostman loads a Postman Collection v2.x JSON file into []config.TargetSpec.
func ParsePostman(path, baseURLOverride string) ([]config.TargetSpec, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("failed to read Postman collection %q: %w", path, err)
	}
	return parsePostmanData(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}), baseURLOverride)
}

type postmanItem struct {
	Name    string        `json:"name"`
	Item    []postmanItem `json:"item"`
	Request *struct {
		Method string          `json:"method"`
		URL    json.RawMessage `json:"url"`
		Header []struct {
			Key      string `json:"key"`
			Value    string `json:"value"`
			Disabled bool   `json:"disabled"`
		} `json:"header"`
		Body *struct {
			Mode string `json:"mode"`
			Raw  string `json:"raw"`
		} `json:"body"`
	} `json:"request"`
}

func parsePostmanData(data []byte, baseURLOverride string) ([]config.TargetSpec, error) {
	var col struct {
		Item []postmanItem `json:"item"`
	}
	if err := json.Unmarshal(data, &col); err != nil {
		return nil, fmt.Errorf("failed to parse Postman JSON: %w", err)
	}

	base := strings.TrimRight(strings.TrimSpace(baseURLOverride), "/")
	var targets []config.TargetSpec

	var walk func(items []postmanItem)
	walk = func(items []postmanItem) {
		for _, it := range items {
			if len(it.Item) > 0 {
				walk(it.Item)
			}
			if it.Request == nil {
				continue
			}

			rawURL := extractPostmanURL(it.Request.URL)
			if rawURL == "" {
				continue
			}
			if base != "" {
				rawURL = applyBaseURLOverride(rawURL, base)
			}

			method := strings.ToUpper(strings.TrimSpace(it.Request.Method))
			if method == "" {
				method = "GET"
			}

			var headers []string
			hasContentType := false
			for _, h := range it.Request.Header {
				if h.Disabled || h.Key == "" {
					continue
				}
				if strings.EqualFold(h.Key, "Content-Type") {
					hasContentType = true
				}
				headers = append(headers, fmt.Sprintf("%s: %s", h.Key, h.Value))
			}

			var body []byte
			if it.Request.Body != nil && it.Request.Body.Raw != "" {
				body = []byte(it.Request.Body.Raw)
				if !hasContentType {
					headers = append(headers, "Content-Type: application/json")
				}
			}

			targets = append(targets, config.TargetSpec{
				URL:     rawURL,
				Method:  method,
				Headers: headers,
				Body:    body,
			})
		}
	}

	walk(col.Item)
	if len(targets) == 0 {
		return nil, fmt.Errorf("no requests found in Postman collection")
	}
	return targets, nil
}

func extractPostmanURL(raw json.RawMessage) string {
	var str string
	if err := json.Unmarshal(raw, &str); err == nil {
		return strings.TrimSpace(str)
	}
	var obj struct {
		Raw string `json:"raw"`
	}
	if err := json.Unmarshal(raw, &obj); err == nil {
		return strings.TrimSpace(obj.Raw)
	}
	return ""
}

func applyBaseURLOverride(rawURL, base string) string {
	for _, placeholder := range []string{"{{baseUrl}}", "{{base_url}}", "{{BASE_URL}}", "{{host}}"} {
		if strings.HasPrefix(rawURL, placeholder) {
			return base + "/" + strings.TrimLeft(strings.TrimPrefix(rawURL, placeholder), "/")
		}
	}
	if u, err := url.Parse(rawURL); err == nil && u.Host != "" {
		pathAndQuery := u.RequestURI()
		return base + "/" + strings.TrimLeft(pathAndQuery, "/")
	}
	return base + "/" + strings.TrimLeft(rawURL, "/")
}

func rawJSONToSample(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	return strings.TrimSpace(string(raw))
}
