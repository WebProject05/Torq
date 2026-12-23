# `internal/cli` — Flag Parsing, Config Profiles & Spec Importers

`internal/cli` handles command-line parsing, validation, JSON profile persistence, and importing external API definitions.

See [FLAGS.md](FLAGS.md) for the complete CLI flag reference.

## Files
- `flags.go`: Defines all CLI flags, allows positional URLs before or after flags, loads `--config`, and expands `--urls`, `--urls-file`, `--openapi`, and `--postman`.
- `validate.go`: Validates `Config` (`Validate`, `ValidateForRun`), parses `--stages` (`ParseStages`), and parses `--thresholds` (`ParseThresholds`).
- `config_file.go`: Loads (`LoadConfigInto`) and saves (`SaveConfigFile`) JSON config profiles while allowing CLI flags to override profile defaults.
- `curl.go`: Parses pasted `curl` commands (`ParseCurl`), extracting URL, method (`-X`/`--request`), headers (`-H`), body (`-d`/`--data`/`--data-raw`), and `-k`/`--insecure`.
- `spec_import.go`: Parses OpenAPI 3.x / Swagger 2.0 JSON (`ParseOpenAPI`) and Postman Collection v2.x JSON (`ParsePostman`) into `[]config.TargetSpec`, resolving path parameters, sample JSON bodies, and `--base-url` overrides.
