# Farmhand

Farmhand is a Go-based IPMI companion container for [FastFarm](https://github.com/svyourmom/FastFarm). It profiles node BMC health, serves a small dashboard, and exposes FastFarm-compatible power, virtual-media, and one-time PXE actions.

## Quick start

```sh
docker build -t farmhand:local .
docker run -d --name farmhand --restart unless-stopped \
  -p 127.0.0.1:8081:8081 \
  -e FASTFARM_URL=http://host.docker.internal:8080 \
  -e PLUGIN_CALLBACK_URL=http://127.0.0.1:8081 \
  --add-host=host.docker.internal:host-gateway \
  farmhand:local
```

Open <http://127.0.0.1:8081/> for the dashboard or <http://127.0.0.1:8081/docs/> for the usage guide. Farmhand registers with FastFarm every 30 seconds when `FASTFARM_URL` is set.

## CLI

```sh
go run ./cmd/farmhand help
go run ./cmd/farmhand profile \
  --node-id node-aabbccddeeff --host 192.168.10.150 --username root \
  --password-stdin --json
```

The CLI also provides `dashboard`, `serve`, `register`, and `version` commands. See the [usage guide](documents/website/usage.md) for API examples and credential-handling notes.

## Documentation and development

- [Technical contract](documents/docs/technical-contract.md) — normative plugin, API, health, container, and CI requirements.
- [Operator website](documents/website/index.html) — installation, capabilities, API examples, and troubleshooting.
- `make test` — run the Go test suite with the race detector.
- `make docker` — build the local container.

GitHub Actions runs formatting, vetting, tests, a container health-check smoke test, and publishes multi-architecture images to GHCR on `main` and version tags.

> Farmhand follows FastFarm's trusted-lab-network security model. Do not expose its HTTP API or BMC credentials to untrusted networks.
