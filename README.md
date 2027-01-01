# MeshDeck

A web dashboard and client for Meshtastic nodes reached over the network (TCP, port 4403), packaged as an Umbrel app.
This repository is also an Umbrel community app store.

![Dashboard](docs/1.png)

- **Several nodes.** Add as many TCP nodes as you like and switch between them in the sidebar.
- **Chat.** Channels and direct messages, with replies, reactions, delivery receipts and unread counts.
- **Nodes and map.** Every node heard, on a list and a map. From a node you can run a traceroute, request its position or user info, and mark it as favourite or ignored.
- **Local mesh discovery.** Retune the node through the modem presets, listen on each, and rank them by nodes heard, neighbour diversity, packets and signal, as the Meshtastic apps do. Meshes advertised by mesh beacons can be scanned too. The node's own LoRa settings and primary channel are saved first and put back afterwards, even if the scan is cancelled or MeshDeck restarts. There's also a one-minute check of the current preset that changes nothing.
- **Channels.** Edit the eight channel slots and their keys, share them as a QR code or link, and import a channel link.
- **Configuration.** Every radio and module setting, read from the device's own protobuf schema, plus owner, fixed position, reboot, shutdown and reset.
- **Packets, statistics and logs.** A live packet table with full decode, airtime and channel utilisation, noise floor, traffic by port and the top senders.
- **History.** Messages, packets, nodes and statistics are kept in SQLite on the server, so nothing is lost when the browser is closed.

The look follows [RepeaterTastic](https://github.com/ScotMesh/RepeaterTastic) and the features follow the [Meshtastic web client](https://github.com/meshtastic/web).
MeshDeck is GPL-3.0, like RepeaterTastic, whose UI and Meshtastic client code it builds on.

## Install on Umbrel

1. In Umbrel open **App Store → ⋯ (top right) → Community App Stores**, paste `https://github.com/agoeee/meshdeck` and add it.
2. Install **MeshDeck** from the agoeee store and open it.
3. Click **Add device** and enter your node's IP address or hostname (for example `192.168.1.50`, or `node.local:4403`).
   The node needs WiFi or Ethernet turned on in its network settings.

MeshDeck runs behind Umbrel's login and has no login of its own. Don't open its port to the internet.

## More documentation

- [How it works](docs/HOW-IT-WORKS.md): the server, the radio connection, discovery scans, and where to change things
- [API](docs/API.md): every address the server answers, and its live event stream
- [Building and releasing](docs/DEVELOPMENT.md): releases, updating the Meshtastic protobufs, and publishing under another account

## Development

Requirements: Go 1.26 or newer, and Node 22.

```sh
# UI (writes to server/internal/web/dist, which the Go binary embeds)
cd ui && npm ci && npm run build

# Server
cd server && go run ./cmd/meshdeck -listen :8080 -data ./data

# A simulated node with two dozen neighbours, for testing without a radio
cd server && go run ./cmd/fakenode -listen 127.0.0.1:4403

# UI with hot reload, proxying /api to the server
cd ui && MD_BACKEND=http://127.0.0.1:8080 npm run dev
```

Run the tests with `go test ./...` in `server/`.

| Setting | Flag | Environment | Default |
|---|---|---|---|
| Listen address | `-listen` | `MESHDECK_LISTEN` | `:8080` |
| Data directory | `-data` | `MESHDECK_DATA` | `./data` |

Data retention: packets are kept for 7 days (200,000 rows at most) and statistics samples for 30 days. Messages and nodes are kept until you remove them.

## Layout

```
server/            Go backend: Meshtastic TCP client, SQLite store, REST and SSE API, embedded UI
ui/                Vue 3 + Tailwind front end
Dockerfile         Builds the UI and a static Go binary into a scratch image
.github/workflows  Builds and pushes the multi-arch image to ghcr.io
umbrel-app-store.yml, agoeee-meshdeck/   Umbrel community app store
```
