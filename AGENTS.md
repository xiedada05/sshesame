# AGENTS.md

## Build & verify

```bash
go build                                    # build binary
go test -race -timeout 1m ./...             # all tests with race detector
go test -run TestName ./...                 # single test
```

CI runs `golangci-lint` via `golangci/golangci-lint-action@v6` before tests. No local lint config file exists; defaults are used.

## Package structure

Everything is in `package main` at the repo root — no sub-packages. `testproxy/` is a standalone `package main` helper (no tests, not imported by the main package).

## Architecture (non-obvious wiring)

- `main.go` → parses `-config` / `-data_dir` flags → `config.load()` → `sshutils.Listen` → accept loop → `handleConnection` per conn
- `config.load()` order matters: defaults → YAML parse → host key setup → SSH server config → logging setup
- Auto-generated host keys (RSA 3072, ECDSA P-256, Ed25519) stored in `-data_dir` if none provided
- SIGHUP triggers config reload at runtime

## Test quirks

- `TestReplay` reads JSON fixtures from `replay_tests/`; it connects to a real SSH server started in-process and replays recorded sessions, comparing events and logs
- `testutils.go` holds static host keys (avoids key generation overhead in tests) — `writeTestKeys` writes them to a temp data dir
- `testproxy/` is used to *generate* replay fixtures, not run assertions
- Tests bind to random loopback ports; no external services needed
- `go test -race` is required (CI enforces it)

## Conventions

- Single `package main`, no internal packages — all `.go` files share one namespace
- Config uses `gopkg.in/yaml.v2` (not v3)
- Logging: `logEntry` interface with `String()` (human) + `eventType()` (machine); debug events prefixed `debug_` only logged when `logging.debug: true`
- No `golangci-lint` config file in repo — relies on action defaults
