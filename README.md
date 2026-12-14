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

1. Create a **public** GitHub repository named `meshdeck` under the `agoeee` account, then push this folder to it:

   ```sh
   cd ~/meshdeck
   git init -b main
   git add .
   git commit -m "MeshDeck 0.1.0"
   git remote add origin https://github.com/agoeee/meshdeck.git
   git push -u origin main
   git tag v0.1.0 && git push origin v0.1.0
   ```

2. Wait for the **Build image** workflow to finish under the repository's **Actions** tab. The tag builds `ghcr.io/agoeee/meshdeck:0.1.0` for amd64 and arm64.
3. Make the image public: on GitHub open **Packages → meshdeck → Package settings → Change visibility → Public**. Umbrel can't pull a private image.
4. In Umbrel open **App Store → ⋯ (top right) → Community App Stores**, paste `https://github.com/agoeee/meshdeck` and add it.
5. Install **MeshDeck** from the agoeee store and open it.
6. Click **Add device** and enter your node's IP address or hostname (for example `192.168.1.50`, or `node.local:4403`).
   The node needs WiFi or Ethernet turned on in its network settings.

MeshDeck runs behind Umbrel's login and has no login of its own.

### If you use another GitHub account or repository name

- Replace `agoeee` in `umbrel-app-store.yml`, in the folder name `agoeee-meshdeck`, and in the `id`, URLs and `APP_HOST` in that folder's two files.
- The image is always published as `ghcr.io/<owner>/meshdeck`. Change the `image:` line in `docker-compose.yml` to match.

### Releasing an update

1. Bump `version` in `agoeee-meshdeck/umbrel-app.yml`, the image tag in `agoeee-meshdeck/docker-compose.yml`, and `releaseNotes`.
2. Commit and push, then tag `vX.Y.Z` and push the tag.

Umbrel offers the update once it has refreshed the store and the new image exists.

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
