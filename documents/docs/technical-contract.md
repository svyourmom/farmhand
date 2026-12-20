# Farmhand Technical Contract

**Status:** Implemented
**Plugin name:** `farmhand`  
**Upstream contract:** [FastFarm Plugin Architecture & Contract](https://github.com/svyourmom/FastFarm/blob/main/docs/PLUGINS.md)

## 1. Purpose and scope

Farmhand is a stateless Go companion container for FastFarm. It accepts a node and its BMC credentials, profiles the node's IPMI/BMC, retains only a short-lived in-memory view for its dashboard, and exposes FastFarm-compatible actions for power and virtual-media operations.

Farmhand does not replace FastFarm's node inventory or database. FastFarm remains authoritative for node identity, images, tags, clusters, and credentials. Farmhand must not require a mounted configuration file, secret volume, or local database.

The implementation is written in Go. The runtime image may contain `ipmitool`; all orchestration, API handling, parsing, health calculation, registration, and dashboard serving remain Farmhand responsibilities.

## 2. Normative terminology

The words **MUST**, **MUST NOT**, **SHOULD**, and **MAY** have their usual RFC 2119 meanings.

- **NodeContext:** the JSON payload defined by FastFarm section 5.2.
- **BMC:** the baseboard management controller used for IPMI.
- **Profile:** normalized BMC, power, sensor, and event-log information collected for one node.
- **Capability:** a FastFarm action descriptor and its corresponding `POST /actions/{id}` endpoint.
- **Action:** an operator-triggered operation invoked through FastFarm or the Farmhand API.

## 3. Functional requirements

### 3.1 CLI

The executable is named `farmhand` and supports these commands:

```text
farmhand profile --node-id NODE --host HOST --username USER \
  (--password PASSWORD | --password-stdin) [--json]
farmhand dashboard [--listen ADDRESS]
farmhand serve [--listen ADDRESS]
farmhand register
farmhand version
farmhand help
```

Requirements:

1. `profile` performs one IPMI profile operation and writes a JSON Profile to stdout. `--json` is accepted for explicitness; JSON is the default output format for this command.
2. `--password-stdin` reads the password from stdin without echoing it and must not appear in output or logs.
3. `dashboard` starts the HTTP server without FastFarm registration. It is useful for local development.
4. `serve` starts the HTTP server and, when `FASTFARM_URL` is set, registers and heartbeats with FastFarm.
5. `register` performs one registration when `FASTFARM_URL` and `PLUGIN_CALLBACK_URL` are configured.
6. `version` prints the semantic version and build commit when available.
7. Invalid arguments produce a nonzero exit status and a concise usage error. IPMI and HTTP failures produce a nonzero exit status and a redacted error on stderr.
8. The container default command is `farmhand serve`.

Global environment configuration:

| Variable | Default | Purpose |
| --- | --- | --- |
| `FARMHAND_LISTEN` | `0.0.0.0:8081` | HTTP listen address |
| `FASTFARM_URL` | empty | FastFarm base URL; empty disables registration |
| `PLUGIN_CALLBACK_URL` | `http://127.0.0.1:8081` | URL FastFarm uses to reach Farmhand |
| `FARMHAND_VERSION` | `0.1.0` | Version reported in the manifest |
| `IPMI_TIMEOUT` | `15s` | Timeout for each IPMI command |
| `IPMITOOL_BIN` | `ipmitool` | Optional ipmitool executable override |

### 3.2 FastFarm registration

On startup and every 30 seconds, `serve` MUST send:

```text
POST {FASTFARM_URL}/api/v1/plugins/register
Content-Type: application/json
```

The manifest MUST contain:

```json
{
  "name": "farmhand",
  "version": "0.1.0",
  "callback_url": "http://127.0.0.1:8081",
  "needs_bmc_creds": true,
  "capabilities": [
    {"id": "node.profile", "label": "Profile node health", "scope": "node", "confirm": false, "danger": false, "requires_tags": []},
    {"id": "power.reboot", "label": "Reboot node", "scope": "node", "confirm": true, "danger": true, "requires_tags": []},
    {"id": "power.poweroff", "label": "Power off node", "scope": "node", "confirm": true, "danger": true, "requires_tags": []},
    {"id": "power.poweron", "label": "Power on node", "scope": "node", "confirm": false, "danger": false, "requires_tags": []},
    {"id": "image.mount", "label": "Mount remote image", "scope": "node", "confirm": true, "danger": false, "requires_tags": []},
    {"id": "image.unmount", "label": "Unmount remote image", "scope": "node", "confirm": false, "danger": false, "requires_tags": []},
    {"id": "boot.pxe_once", "label": "PXE boot once", "scope": "node", "confirm": true, "danger": false, "requires_tags": []}
  ],
  "hooks": ["node.discovered", "node.updated", "node.online", "node.offline"]
}
```

The actual version MUST be the build version rather than a hard-coded value when a release version is supplied. Registration failures MUST be logged without credentials and MUST NOT terminate the HTTP server. A successful registration response is sufficient for liveness; Farmhand does not need to persist registration state.

### 3.3 NodeContext and credentials

Farmhand MUST accept the complete FastFarm `NodeContext` shape, including optional fields. Action handlers MUST use `NodeContext.bmc.ip`, `NodeContext.bmc.username`, and `NodeContext.bmc.password` for IPMI. They MUST NOT silently fall back to a different node or to credentials stored in the container.

A node-scoped action MUST return `400 Bad Request` with `{"detail":"..."}` when its required BMC fields are absent. Unknown or malformed JSON MUST return `400`. A node identifier is required for node-scoped operations, but the BMC address is the actual network destination.

Credentials MUST be write-only:

- never include `bmc.password` in API responses, dashboard data, stdout, stderr, or structured logs;
- never log complete NodeContext payloads;
- do not write credentials to disk;
- use argument-based `ipmitool` invocation without a shell, and avoid printing the command line on errors.

The trusted-lab-network assumption of the FastFarm contract applies. Farmhand MUST NOT claim authentication or encryption beyond what the deployment provides.

### 3.4 IPMI operations

The IPMI executor MUST support LANplus (`-I lanplus`) with host, username, and password supplied per operation. Every invocation MUST have a deadline/timeout. Commands MUST be executed without a shell.

| Operation | Required IPMI information | Farmhand behavior |
| --- | --- | --- |
| Profile | BMC address and credentials | Collect BMC inventory, chassis/power state, sensors, and system event log where supported |
| `power.reboot` | BMC address and credentials | Request a chassis reset |
| `power.poweroff` | BMC address and credentials | Request chassis power off |
| `power.poweron` | BMC address and credentials | Request chassis power on |
| `image.mount` | BMC address, credentials, and `extra.url` | Mount the remote HTTP(S) image as IPMI virtual media |
| `image.unmount` | BMC address and credentials | Unmount the current virtual-media image |
| `boot.pxe_once` | BMC address and credentials | Set one-time PXE boot and request a reset |

`image.mount` MUST reject missing or non-HTTP(S) URLs. `image.unmount` MUST NOT require an image URL. Farmhand SHOULD surface BMC-specific errors in `detail`, but MUST redact credentials and must not include raw command arguments.

A successful action returns HTTP 200:

```json
{"status":"ok","detail":"Node reboot requested"}
```

An unsuccessful action returns an appropriate 4xx or 5xx status:

```json
{"detail":"Reason for failure"}
```

### 3.5 Profile data and health

The normalized Profile JSON has this shape (optional fields may be null or omitted):

```json
{
  "node_id": "node-aabbccddeeff",
  "hostname": "gpu-01",
  "bmc_ip": "192.168.10.150",
  "collected_at": "2026-12-20T12:00:00Z",
  "reachable": true,
  "health": "ok",
  "power_state": "on",
  "bmc": {"manufacturer": "Dell", "model": "iDRAC", "firmware": "7.00.00.00"},
  "sensors": [
    {"name": "CPU Temperature", "reading": "45", "unit": "degrees C", "status": "ok"}
  ],
  "events": [
    {"id": "1", "timestamp": "2026-12-20T11:00:00Z", "description": "Example event", "severity": "info"}
  ],
  "detail": "Profile collected successfully"
}
```

Health states are normative:

- `unknown`: the BMC could not be reached or the profile could not be collected;
- `critical`: at least one critical sensor or critical system event was reported;
- `degraded`: at least one warning sensor/event was reported, or some required data was unavailable;
- `ok`: the BMC was reached and no warning or critical condition was found.

A failed collection MUST return a Profile with `reachable: false`, `health: "unknown"`, and a redacted `detail`; it MUST NOT expose credentials. Farmhand SHOULD treat unsupported optional IPMI commands as unavailable data rather than failing the entire profile.

### 3.6 HTTP API and dashboard

The HTTP server listens on `FARMHAND_LISTEN` and exposes:

| Method | Path | Purpose |
| --- | --- | --- |
| `GET` | `/healthz` | Liveness; returns `200` and `{"status":"ok"}` |
| `GET` | `/readyz` | Readiness; returns `200` once the HTTP server is initialized |
| `GET` | `/api/v1/nodes` | List the most recently collected in-memory profiles |
| `POST` | `/api/v1/nodes/profile` | Collect and cache a profile from a NodeContext body |
| `POST` | `/actions/{capability}` | FastFarm capability endpoint |
| `POST` | `/hooks/{event}` | FastFarm lifecycle hook endpoint |
| `GET` | `/` | Node health dashboard |
| `GET` | `/docs/` | Operator usage documentation |

`GET /api/v1/nodes` returns `{"nodes": [...]}`. The cache is ephemeral, bounded to 100 nodes, and is not authoritative inventory. A profile collected through the API replaces the previous profile for the same node ID. Profiles MUST NOT contain BMC passwords. `POST /api/v1/nodes/profile` returns the normalized profile with HTTP 200 even when the BMC is unreachable, so the dashboard can display `health: "unknown"`; malformed requests and missing credentials return HTTP 400.

The dashboard is a dependency-free HTML/CSS/JavaScript application served by the Go binary. It lists node health, power state, BMC address, collection time, and sensor/event details. It provides a profile refresh form and action controls for the capabilities above. It MUST NOT render or transmit stored passwords. The operator enters BMC credentials for each operation and the browser clears the password input after every request; credentials are never written to local storage or the profile cache. The dashboard may call Farmhand's own API; it does not need to call FastFarm directly.

Hooks MUST acknowledge quickly. `node.discovered`, `node.updated`, and `node.online` MAY schedule an asynchronous profile collection; `node.offline` MAY mark the cached node unavailable. Hook responses use HTTP 200 with `{"status":"ok"}`. Farmhand MUST NOT block FastFarm's 5-second hook timeout waiting for IPMI.

## 4. Container and deployment contract

The root `Dockerfile` MUST build a static Go binary and produce a non-root runtime image with `ipmitool`, CA certificates, and the embedded dashboard/documentation assets. It MUST expose TCP port 8081 and define a container health check against `/healthz`.

Example same-host launch:

```sh
docker run -d --name farmhand --restart unless-stopped \
  -p 127.0.0.1:8081:8081 \
  -e FASTFARM_URL=http://host.docker.internal:8080 \
  -e PLUGIN_CALLBACK_URL=http://127.0.0.1:8081 \
  --add-host=host.docker.internal:host-gateway \
  ghcr.io/svyourmom/farmhand:latest
```

The callback URL MUST have no trailing slash and use HTTP or HTTPS. For a remote deployment, both FastFarm and the callback URL must be reachable from the container. Binding the published port to loopback is recommended on a trusted same-host installation.

## 5. CI/CD and acceptance checks

GitHub Actions MUST:

1. check formatting, run `go vet`, and run tests (including race tests where supported);
2. validate that the documentation and embedded website assets are present;
3. build the container image on pull requests without pushing;
4. on pushes to `main` and version tags, build and publish a multi-architecture image to GHCR using the repository's `GITHUB_TOKEN`;
5. run a container smoke test that starts the image and verifies `/healthz` and `/readyz` return HTTP 200.

Minimum acceptance tests:

- CLI help/version and profile argument validation;
- FastFarm manifest shape and registration retry behavior;
- NodeContext decoding and missing-BMC errors;
- redacted errors and no password in JSON responses/logs;
- health classification for ok, degraded, critical, and unknown profiles;
- action dispatch for all seven capabilities;
- liveness/readiness endpoints and dashboard asset serving;
- container health check smoke test.

## 6. Explicit non-goals

Farmhand does not manage FastFarm's SQLite database, perform PXE serving, build operating-system images, provide multi-user authentication, or guarantee vendor-independent support for every BMC. Vendors with different IPMI virtual-media or SEL capabilities MAY require deployment-specific testing.
