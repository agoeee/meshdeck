# MeshDeck API

The web page uses this API, and so can other programs, such as the Homelab Widgets app. All addresses start with `/api/v1`. Requests and answers are JSON.

- There is no login. On Umbrel, the app proxy asks for one before a request gets here. Other apps on the same Umbrel can reach it directly at `agoeee-meshdeck_web_1:8080`.
- Errors come back as `{"error": "what went wrong"}` with a 4xx or 5xx status.
- An answer without content has status 204.
- `{id}` is the device's ID from `GET /devices`.

## General

| Request | What it does |
| --- | --- |
| `GET /info` | Version, seconds since it started, and the longest allowed text. Good for checking that MeshDeck is up |
| `GET /events` | The live event stream, below |
| `GET /logs?limit=500` | The newest log lines |
| `GET /packets` | The packet log |
| `GET /schema` | Every editable setting, made from the protobufs |

## Devices

| Request | What it does |
| --- | --- |
| `GET /devices` | All devices with their status |
| `POST /devices` | Add one |
| `PATCH /devices/{id}` | Rename, change address, turn on or off |
| `DELETE /devices/{id}` | Remove it **and everything recorded for it** |
| `POST /devices/{id}/reconnect` | Connect again |
| `POST /devices/{id}/action` | `reboot`, `shutdown`, `nodedb_reset` (forget all nodes) or `factory_reset_config` |
| `GET /devices/{id}/stats` | Readings for the charts |

## Nodes

| Request | What it does |
| --- | --- |
| `GET /devices/{id}/nodes` | Every node heard |
| `POST /devices/{id}/nodes/{num}/action` | `favorite`, `unfavorite`, `ignore`, `unignore` or `remove` |
| `POST /devices/{id}/request` | Ask a node for a `traceroute`, `position`, `nodeinfo` or `telemetry`. The answer arrives as an event |

## Chat

| Request | What it does |
| --- | --- |
| `GET /devices/{id}/conversations` | Channels and direct chats, with unread counts |
| `GET /devices/{id}/messages` | Messages |
| `POST /devices/{id}/messages` | Send one. The text can be at most 200 bytes |
| `POST /devices/{id}/read` | Mark as read |

## Channels

| Request | What it does |
| --- | --- |
| `GET /devices/{id}/channels` | The eight slots, **including their keys** |
| `PUT /devices/{id}/channels/{index}` | Change one. The key is base64, or `default`, `none`, `random128` or `random256` |
| `GET /devices/{id}/channel-url` | The link for sharing, which contains the keys |
| `POST /devices/{id}/channels/import` | Add or replace channels from a link |

## Settings

| Request | What it does |
| --- | --- |
| `GET /devices/{id}/config` | Current settings |
| `PUT /devices/{id}/config/{group}/{key}` | Change one section. `{group}` is `config` or `module`, and `{key}` comes from `GET /schema` |
| `PUT /devices/{id}/owner` | Long and short name |
| `PUT /devices/{id}/fixed-position` | Set or clear a fixed position |

## Discovery

| Request | What it does |
| --- | --- |
| `GET /devices/{id}/discovery` | Presets, the running scan, past scans and beacons |
| `POST /devices/{id}/discovery` | Start a scan. **This retunes the radio** |
| `DELETE /devices/{id}/discovery` | Cancel, and put the node's settings back |
| `GET`, `DELETE /devices/{id}/discovery/{sid}` | One past scan |
| `POST /devices/{id}/discovery/{sid}/apply` | Use a result's settings on the node |
| `POST /devices/{id}/beacons/{key}/join` | Add the beacon's channel |
| `DELETE /devices/{id}/beacons/{key}` | Forget a beacon |

While a scan runs, requests that change the node's settings are refused.

## Events

`GET /events` is a standard server-sent event stream. The types are:

`status`, `devices`, `node`, `nodes`, `message`, `packet`, `sample`, `channels`, `traceroute`, `discovery`, `beacon`, `log`, `notice`

A slow reader loses events, and nothing is sent again. After reconnecting, load what you need with normal requests. The fields of each event are in `ui/src/api/types.ts`.
