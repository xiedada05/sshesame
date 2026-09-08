# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project overview

`sshesame` is an SSH honeypot — a fake SSH server that accepts all connections and logs attacker activity without executing anything on the host. Written in Go, single binary, configured via YAML.

## Build, test, and lint

```bash
go build                              # build the binary
go test -race -timeout 1m ./...       # run all tests with race detector
go test -run TestName ./...           # run a single test
```

CI (`.github/workflows/pr-check.yml`) also runs `golangci-lint` via `golangci/golangci-lint-action@v6`.

## Architecture

Everything lives in the root `main` package — no sub-packages besides `testproxy/`.

**Entry point** (`main.go`):
- Parses `-config` and `-data_dir` flags
- Loads YAML config into a `config` struct (supports `SIGHUP` reload)
- Starts the SSH listener via `github.com/jaksi/sshutils`
- Optionally serves Prometheus `/metrics` on a separate HTTP port
- Accepts connections in a loop, spawning `handleConnection` per connection

**Config** (`config.go`):
- `config` struct holds all settings: server, logging, auth, ssh_proto
- `config.load()` applies defaults → parses YAML → sets up host keys → configures SSH server → sets up logging
- Host keys: if none provided, RSA 3072 + ECDSA P-256 + Ed25519 are generated and stored under `-data_dir`
- MongoDB support: `logging.mongodb.connstring` triggers a Mongo client connection; connection logs are written to the specified collection asynchronously

**Connection handling** (`connection.go`):
- `handleConnection` receives a `*sshutils.Conn` and `*config`
- Sends `hostkeys-00@openssh.com` to announce host keys
- Multiplexes global requests and new channels via `select` on `conn.Requests` / `conn.NewChannels`
- Channel types: `session` → `handleSessionChannel`, `direct-tcpip` → `handleDirectTCPIPChannel`

**Session channels** (`session.go`):
- `handleSessionChannel` accepts the channel, then loops on requests + stdin input
- Request types: `pty-req`, `shell`, `exec`, `subsystem`, `env`, `x11-req`, `window-change`
- When a program starts (shell/exec/subsystem), `handleProgram` runs it with either PTY (terminal mode) or raw I/O

**Commands** (`commands.go`):
- Fake shell (`sh`) with a prompt, `exit` command, and basic commands: `true`, `false`, `echo`, `cat`, `su`
- `commands` map dispatches by program name; unknown commands print "command not found" (exit 127)

**Global requests** (`request.go`):
- Handles `tcpip-forward`, `cancel-tcpip-forward`, `no-more-sessions@openssh.com`, `hostkeys-prove-00@openssh.com`
- Each request type has a parser, reply, and log entry

**TCP/IP forwarding** (`tcpip.go`):
- Handles `direct-tcpip` channels (SSH port forwarding via `-L`)
- Fake service implementations: HTTP (returns 404), SMTP (basic handshake), POP3 (minimal responses)
- Port-to-service mapping configured in `server.tcpip_services`

**Auth** (`auth.go`):
- Configurable password, public key, and keyboard-interactive auth
- Each method can be independently enabled and set to always-accept or always-reject
- Auth log callback emits Prometheus metrics and logs every auth attempt

**Logging** (`logging.go`):
- `logEntry` interface with `String()` (human-readable) and `eventType()` methods
- `connContext.logEvent()` writes to stdout/file (human-readable or JSON) and optionally MongoDB
- Debug events (prefixed `debug_`) are only logged when `logging.debug: true`
- The `logging.split_host_port` option controls whether addresses are logged as `"host:port"` strings or `{host, port}` objects

## Dependencies

- `golang.org/x/crypto/ssh` — core SSH protocol implementation
- `github.com/jaksi/sshutils` — helper wrapper for accepting SSH connections (same org, wraps `crypto/ssh`)
- `github.com/adrg/xdg` — XDG base directory paths (default `-data_dir`)
- `github.com/prometheus/client_golang` — Prometheus metrics
- `go.mongodb.org/mongo-driver/v2` — MongoDB logging backend
- `gopkg.in/yaml.v2` — YAML config parsing
- `golang.org/x/term` — PTY terminal emulation
