package cli

import (
	"fmt"
	"strings"
	"unicode"

	"torq/internal/config"
)

// CurlSpec holds HTTP request parameters extracted from a cURL command.
type CurlSpec struct {
	URL      string
	Method   string
	Headers  []string
	Body     string
	Insecure bool
}

// ParseCurl parses a cURL command string (bash/zsh/PowerShell style) into a CurlSpec.
func ParseCurl(input string) (*CurlSpec, error) {
	tokens, err := splitShellArgs(input)
	if err != nil {
		return nil, err
	}
	if len(tokens) == 0 {
		return nil, fmt.Errorf("empty cURL command")
	}

	idx := 0
	first := strings.ToLower(tokens[0])
	if first == "curl" || first == "curl.exe" {
		idx = 1
	}

	spec := &CurlSpec{}
	methodExplicit := false

	for idx < len(tokens) {
		tok := tokens[idx]
		switch {
		case tok == "-X" || tok == "--request":
			if idx+1 >= len(tokens) {
				return nil, fmt.Errorf("missing method after %s", tok)
			}
			idx++
			spec.Method = strings.ToUpper(tokens[idx])
			methodExplicit = true
		case strings.HasPrefix(tok, "--request="):
			spec.Method = strings.ToUpper(strings.TrimPrefix(tok, "--request="))
			methodExplicit = true
		case strings.HasPrefix(tok, "-X") && len(tok) > 2:
			spec.Method = strings.ToUpper(tok[2:])
			methodExplicit = true

		case tok == "-H" || tok == "--header":
			if idx+1 >= len(tokens) {
				return nil, fmt.Errorf("missing header after %s", tok)
			}
			idx++
			spec.Headers = append(spec.Headers, tokens[idx])
		case strings.HasPrefix(tok, "--header="):
			spec.Headers = append(spec.Headers, strings.TrimPrefix(tok, "--header="))

		case tok == "-d" || tok == "--data" || tok == "--data-raw" || tok == "--data-binary" || tok == "--data-urlencode":
			if idx+1 >= len(tokens) {
				return nil, fmt.Errorf("missing body after %s", tok)
			}
			idx++
			spec.Body = tokens[idx]
			if !methodExplicit {
				spec.Method = "POST"
			}
		case strings.HasPrefix(tok, "--data="):
			spec.Body = strings.TrimPrefix(tok, "--data=")
			if !methodExplicit {
				spec.Method = "POST"
			}
		case strings.HasPrefix(tok, "--data-raw="):
			spec.Body = strings.TrimPrefix(tok, "--data-raw=")
			if !methodExplicit {
				spec.Method = "POST"
			}

		case tok == "--url":
			if idx+1 >= len(tokens) {
				return nil, fmt.Errorf("missing URL after --url")
			}
			idx++
			spec.URL = tokens[idx]
		case strings.HasPrefix(tok, "--url="):
			spec.URL = strings.TrimPrefix(tok, "--url=")

		case tok == "-k" || tok == "--insecure":
			spec.Insecure = true

		case strings.HasPrefix(tok, "http://") || strings.HasPrefix(tok, "https://"):
			spec.URL = tok
		}
		idx++
	}

	if spec.URL == "" {
		return nil, fmt.Errorf("no http/https URL found in cURL command")
	}
	if spec.Method == "" {
		spec.Method = "GET"
	}
	return spec, nil
}

// ApplyCurlToConfig updates a Config with values parsed from a cURL command.
func ApplyCurlToConfig(input string, cfg *config.Config) error {
	spec, err := ParseCurl(input)
	if err != nil {
		return err
	}
	cfg.URL = spec.URL
	cfg.Method = spec.Method
	cfg.Headers = spec.Headers
	cfg.Body = []byte(spec.Body)
	if spec.Insecure {
		cfg.Insecure = true
	}
	return nil
}

func splitShellArgs(input string) ([]string, error) {
	var args []string
	var cur strings.Builder
	inSingle := false
	inDouble := false
	hasToken := false

	runes := []rune(input)
	for i := 0; i < len(runes); i++ {
		r := runes[i]

		if inSingle {
			if r == '\'' {
				inSingle = false
			} else {
				cur.WriteRune(r)
			}
			continue
		}

		if inDouble {
			if r == '\\' && i+1 < len(runes) {
				next := runes[i+1]
				if next == '"' || next == '\\' || next == '$' {
					cur.WriteRune(next)
					i++
					continue
				}
			}
			if r == '"' {
				inDouble = false
			} else {
				cur.WriteRune(r)
			}
			continue
		}

		// Handle bash line continuation `\` or PowerShell `` ` ``
		if (r == '\\' || r == '`') && i+1 < len(runes) && (runes[i+1] == '\n' || runes[i+1] == '\r') {
			i++
			if i+1 < len(runes) && runes[i] == '\r' && runes[i+1] == '\n' {
				i++
			}
			continue
		}

		switch {
		case r == '\'':
			inSingle = true
			hasToken = true
		case r == '"':
			inDouble = true
			hasToken = true
		case unicode.IsSpace(r):
			if hasToken {
				args = append(args, cur.String())
				cur.Reset()
				hasToken = false
			}
		default:
			cur.WriteRune(r)
			hasToken = true
		}
	}

	if inSingle || inDouble {
		return nil, fmt.Errorf("unterminated quote in cURL command")
	}
	if hasToken {
		args = append(args, cur.String())
	}
	return args, nil
}
