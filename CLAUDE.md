# CLAUDE.md

MeshDeck: a web dashboard and client for Meshtastic nodes over TCP, packaged as an Umbrel app. Go server with SQLite, Vue 3 front end. The repo is also an Umbrel community app store.

Read [docs/HOW-IT-WORKS.md](docs/HOW-IT-WORKS.md) before changing code. Also: [docs/API.md](docs/API.md) and [docs/DEVELOPMENT.md](docs/DEVELOPMENT.md).

## Commands

```sh
cd ui && npm ci && npm run build                      # first: the server embeds the result
cd server && go vet ./... && go test ./...
cd server && go run ./cmd/fakenode -listen 127.0.0.1:4403
cd server && go run ./cmd/meshdeck -listen :8080 -data ./data
cd ui && MD_BACKEND=http://127.0.0.1:8080 npm run dev
```

## Where things are

- `server/internal/mtclient`: the Meshtastic protocol. `internal/core`: the app. `internal/web`: the API. `internal/store`: SQLite
- `ui/src/views`: pages. `ui/src/store/live.ts`: live state
- `agoeee-meshdeck/`, `umbrel-app-store.yml`: the Umbrel package

## Watch out for

- **Discovery changes a real radio's settings.** They must be saved before, and put back after, every scan, cancel, error and restart. Any new code that writes to the node calls `notScanning()` first.
- Do not edit `*.pb.go`. They are generated, and `PATCHES.md` lists the one local change to the `.proto` files.
- `ui/src/api/types.ts` mirrors the Go structs by hand. Change both.
- Existing databases must keep working. There is no migration system.
- `internal/phy` copies the firmware's math. Check changes against the firmware source, not against memory.
- Do not log or publish channel keys.
- A release needs the version in `umbrel-app.yml`, the image tag in `docker-compose.yml`, and a matching git tag.
- There is no login in the app itself; Umbrel provides it. Do not assume requests are trusted input.
