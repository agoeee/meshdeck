# How MeshDeck works

A Go server holds the connection to each Meshtastic node, keeps the history in SQLite and serves a Vue web page that is built into the same program.

```
node ── TCP 4403 ── mtclient ── core ──┬── store (SQLite)
                                       ├── web (REST and events) ── browser
                                       └── bus
```

## The server

| Package | What it does |
| --- | --- |
| `cmd/meshdeck` | Starts everything. Flags and environment variables are in the README |
| `cmd/fakenode` | A pretend node with two dozen neighbours, for trying things without a radio |
| `internal/mtclient` | Speaks Meshtastic's client protocol over TCP. Knows nothing about the web page |
| `internal/mtclient/mtclienttest` | A fake node for the tests |
| `internal/phy` | Works out frequency, slot and speed from region, preset and channel name, as the firmware does |
| `internal/core` | The app itself: devices, messages, packets, settings, discovery |
| `internal/store` | The database |
| `internal/web` | The API, and the built web page |
| `api/meshtastic` | Meshtastic's protobufs, copied in |

### The connection to a node

A frame on the wire is `0x94 0xC3`, a two-byte length and a protobuf of at most 512 bytes. `mtclient.Client` connects, asks the node for its whole configuration (`want_config`), keeps a copy of it, and reconnects by itself.

`Snapshot()` gives a copy of what the node last said. `Request()` sends a packet and waits for its answer. `Admin()` does the same for settings.

### Devices

`core.Manager` owns one `core.Device` for each node. `Device.onPacket` handles everything the node hears: it records the packet, updates the sender, then passes it on by type (text, routing, telemetry, traceroute, beacon).

Changing a setting writes it to the node and reconnects shortly after, so the page shows what the node really uses. Many changes also make the node restart.

### The settings pages

They are not written by hand. `core.Schema()` reads the protobuf definitions and lists every field, and the web page builds the forms from that. After updating the protobufs, new firmware settings appear by themselves. `skipSections` leaves out the few that make no sense there.

### Events

`core.Bus` sends changes to every open browser tab. A tab that cannot keep up loses events rather than slowing down the radio. After a reconnect the page therefore loads everything again (`resync` in `ui/src/store/live.ts`).

## Mesh discovery

This is the one feature that changes the radio's settings by itself, so it is the most careful code in the project (`internal/core/discovery.go`).

1. The node's own LoRa settings and primary channel are saved to the database **before** anything is changed.
2. For each preset, the node is retuned and listened to for at least a minute.
3. The saved settings are put back, also after a cancel or an error.
4. If MeshDeck stops halfway, they are put back the next time that node connects.

While a scan runs, other settings changes are refused (`ErrScanning`). Any new code that writes to the node must call `notScanning()` first.

Discovery offers only presets that the firmware allows in the node's region (`Allows` in `internal/phy`).

## The database

One file, `meshdeck.db`, in the data folder. Only one connection is used, because SQLite writes one at a time.

| Table | Contents | Kept |
| --- | --- | --- |
| `devices` | The nodes you added | Until removed |
| `messages` | Chat | Until the device is removed |
| `nodes` | Last known state of every node heard | Until removed |
| `packets` | Packet log | 7 days, at most 200,000 |
| `samples` | Readings for the charts | 30 days |
| `discoveries` | Scans, including settings still to be put back | Until deleted |
| `beacons` | Invitations to other meshes | Until forgotten |

Most rows keep their details as JSON, so a new field needs no change to the tables. There is no upgrade system: the tables are made with `CREATE TABLE IF NOT EXISTS`. A change to existing columns needs code that upgrades old files.

## The web page

Vue 3, TypeScript, Tailwind and Vite, in `ui/src`.

| Folder | Contents |
| --- | --- |
| `views` | One file per page. `router.ts` lists them |
| `components` | Parts, grouped by subject |
| `store/live.ts` | The shared live state, fed by the API and the event stream |
| `api` | Calls to the server (`client.ts`) and the shapes of its answers (`types.ts`) |
| `composables`, `lib` | Small helpers |

`types.ts` is kept in step with the Go structs by hand. Change both.

`npm run build` writes to `server/internal/web/dist`, which Go then builds into the program. Only a `.gitkeep` is committed there, so without building the page first, the server has no page to show.

## Changing things

| To change | Edit |
| --- | --- |
| How a packet type is handled | `onPacket` in `internal/core/device.go` |
| The one-line packet descriptions | `summarize` in `internal/core/records.go` |
| How long things are kept | The constants at the top of `internal/store/store.go` |
| Regions, presets, frequencies | `internal/phy/phy.go`. Compare with the firmware's `RadioInterface.cpp` and `MeshRadio.h` |
| A new page | A file in `ui/src/views`, a line in `router.ts`, and a link in `Sidebar.vue` |
| A new API address | `Handler()` in `internal/web/server.go`, and [API.md](API.md) |
