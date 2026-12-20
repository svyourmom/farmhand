# Farmhand usage guide

Farmhand is a Go-based IPMI companion for FastFarm. Give it a node and BMC login, collect a health profile, and use the dashboard or API to reboot, power cycle, mount an image, or perform a one-time PXE boot.

> **Network safety:** Farmhand follows FastFarm's trusted-lab-network model. Do not expose its HTTP port or BMC credentials to an untrusted network. BMC passwords are write-only and are never included in Farmhand responses or logs.

## Quick start with Docker

Build the image locally:

```sh
docker build -t farmhand:local .
```

Run it beside FastFarm on the same host:

```sh
docker run -d --name farmhand --restart unless-stopped \
  -p 127.0.0.1:8081:8081 \
  -e FASTFARM_URL=http://host.docker.internal:8080 \
  -e PLUGIN_CALLBACK_URL=http://127.0.0.1:8081 \
  --add-host=host.docker.internal:host-gateway \
  farmhand:local
```

Open `http://127.0.0.1:8081/` for the node health dashboard. Operator documentation is available at `http://127.0.0.1:8081/docs/`.

For a remote management host, use addresses reachable from the container for both `FASTFARM_URL` and `PLUGIN_CALLBACK_URL`. The callback URL must not have a trailing slash.

## Configure FastFarm

Farmhand registers itself automatically when `FASTFARM_URL` is set. It sends a manifest on startup and refreshes its heartbeat every 30 seconds. The manifest declares these node capabilities:

| Capability | Action | Confirmation |
| --- | --- | --- |
| `node.profile` | Collect BMC and sensor health | No |
| `power.reboot` | Reboot the node | Yes |
| `power.poweroff` | Power off the node | Yes |
| `power.poweron` | Power on the node | No |
| `image.mount` | Mount a remote HTTP(S) image | Yes |
| `image.unmount` | Unmount virtual media | No |
| `boot.pxe_once` | One-time PXE boot and reset | Yes |

FastFarm supplies the node's `bmc.ip`, `bmc.username`, and `bmc.password` in each NodeContext request. Farmhand does not need a local credential file or database.

To register manually, set both URLs and run:

```sh
farmhand register
```

## Profile a node from the CLI

The one-shot profile command accepts a node ID, BMC address, and username. Pass the password through stdin to avoid putting it in shell history:

```sh
printf '%s' 'your-bmc-password' | farmhand profile \
  --node-id node-aabbccddeeff \
  --host 192.168.10.150 \
  --username root \
  --password-stdin \
  --json
```

The command prints normalized JSON containing reachability, health, power state, BMC information, sensors, and events. A failed connection returns a nonzero exit status and a redacted error.

Other CLI commands:

```sh
farmhand dashboard --listen 127.0.0.1:8081
farmhand serve --listen 0.0.0.0:8081
farmhand version
farmhand help
```

`dashboard` runs without FastFarm registration. `serve` runs the HTTP service and registration loop. The container uses `serve` by default.

## Use the dashboard

1. Open the Farmhand URL in a browser.
2. Select a node and choose **Profile node** to collect fresh IPMI data.
3. Review overall health, power state, BMC details, sensors, and recent events.
4. Use the action buttons for power, virtual media, or one-time PXE boot operations.

The dashboard only shows profiles collected during the current Farmhand process. It is a convenience view, not a replacement for FastFarm inventory. Restarting Farmhand clears the in-memory view. Enter BMC credentials for each operation; the password field is cleared after every request and is never saved to browser storage.

For a mount operation, provide an HTTP or HTTPS URL to an ISO or other BMC-supported image. The exact virtual-media format depends on the BMC vendor.

## HTTP API

### Health checks

```sh
curl http://127.0.0.1:8081/healthz
curl http://127.0.0.1:8081/readyz
```

Both return HTTP 200 when the service is running.

### Collect a profile

```sh
curl -X POST http://127.0.0.1:8081/api/v1/nodes/profile \
  -H 'Content-Type: application/json' \
  --data '{
    "node_id": "node-aabbccddeeff",
    "hostname": "gpu-01",
    "bmc": {
      "ip": "192.168.10.150",
      "username": "root",
      "password": "your-bmc-password"
    },
    "extra": {}
  }'
```

List the latest in-memory profiles:

```sh
curl http://127.0.0.1:8081/api/v1/nodes
```

### Invoke an action directly

FastFarm normally proxies actions to `/actions/{capability}`. The same endpoint can be called directly with a NodeContext body:

```sh
curl -X POST http://127.0.0.1:8081/actions/power.reboot \
  -H 'Content-Type: application/json' \
  --data '{
    "node_id": "node-aabbccddeeff",
    "bmc": {
      "ip": "192.168.10.150",
      "username": "root",
      "password": "your-bmc-password"
    },
    "extra": {}
  }'
```

For `image.mount`, put the image location in `extra`:

```json
{
  "node_id": "node-aabbccddeeff",
  "bmc": {
    "ip": "192.168.10.150",
    "username": "root",
    "password": "your-bmc-password"
  },
  "extra": {
    "url": "http://images.example.com/ubuntu-24.04.iso"
  }
}
```

Successful actions return `{"status":"ok","detail":"..."}`. Errors use an appropriate HTTP status and `{"detail":"..."}`.

## Configuration

| Variable | Default | Description |
| --- | --- | --- |
| `FARMHAND_LISTEN` | `0.0.0.0:8081` | HTTP listen address |
| `FASTFARM_URL` | empty | FastFarm base URL; empty disables registration |
| `PLUGIN_CALLBACK_URL` | `http://127.0.0.1:8081` | Reachable Farmhand callback URL |
| `FARMHAND_VERSION` | `0.1.0` | Version in the registration manifest |
| `IPMI_TIMEOUT` | `15s` | Timeout for each IPMI operation |
| `IPMITOOL_BIN` | `ipmitool` | Optional ipmitool executable override |

## Troubleshooting

- **BMC unreachable:** verify the BMC IP, network route, LANplus support, and `IPMI_TIMEOUT`.
- **Login failed:** verify the username and password in FastFarm's node record. Do not paste the password into logs or issues.
- **Registration offline:** verify `FASTFARM_URL`, network reachability, and that FastFarm is running. Farmhand keeps serving health checks if registration fails.
- **Virtual media unsupported:** check the BMC vendor's virtual-media documentation and image format.
- **Dashboard empty after restart:** profiles are intentionally ephemeral; collect a new profile.

See the [technical contract](../docs/technical-contract.md) for the normative API, health-state, container, and CI requirements.
