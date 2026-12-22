// Small reactive store fed by REST snapshots plus the SSE stream (/api/v1/events).
import { computed, markRaw, reactive, shallowRef, watch } from 'vue'
import { API_BASE, api, dev } from '@/api/client'
import { toast } from '@/composables/toast'
import type { Beacon, DeviceStatus, Discovery, LogLine, MeshNode, Message, Packet, Sample, TracerouteEvent } from '@/api/types'

const PACKET_BUFFER = 400
const LOG_BUFFER = 1500
const HISTORY = 120 // status samples (5 s apart) = 10 min

export interface StatusSample {
  time: number
  rx: number
  tx: number
  dupe: number
  relayed: number
  bad: number
  noise: number | null
  chUtil: number | null
  airTx: number | null
}

const CURRENT_KEY = 'md-device'
function storedDevice(): string {
  try {
    return localStorage.getItem(CURRENT_KEY) ?? ''
  } catch {
    return ''
  }
}

export const live = reactive({
  /** The event stream is open. */
  connected: false,
  loaded: false,
  version: '',
  /** Every device, in order. */
  devices: [] as DeviceStatus[],
  /** The device the GUI is showing. */
  currentId: storedDevice(),
  /** Nodes of the current device, by node id. */
  nodes: {} as Record<string, MeshNode>,
  /** Status samples by device id, for the live sparklines. */
  history: {} as Record<string, StatusSample[]>,
  lastEvent: 0,
})

export const current = computed<DeviceStatus | null>(() => live.devices.find((d) => d.id === live.currentId) ?? live.devices[0] ?? null)

export function selectDevice(id: string) {
  live.currentId = id
  try {
    localStorage.setItem(CURRENT_KEY, id)
  } catch {
    /* ignore */
  }
}

/** Newest first. Shallow so hundreds of packets don't become deep proxies. */
export const packets = shallowRef<Packet[]>([])
export const logs = shallowRef<LogLine[]>([])

type Handler<T> = (data: T) => void
const listeners = {
  packet: new Set<Handler<Packet>>(),
  message: new Set<Handler<Message>>(),
  traceroute: new Set<Handler<TracerouteEvent>>(),
  sample: new Set<Handler<{ device: string; sample: Sample }>>(),
  channels: new Set<Handler<{ device: string }>>(),
  discovery: new Set<Handler<{ device: string; session: Discovery }>>(),
  beacon: new Set<Handler<{ device: string; beacon: Beacon }>>(),
  /** The event stream reconnected after a pause: views that load their own data should reload. */
  resync: new Set<Handler<void>>(),
}
type Events = typeof listeners

export function on<K extends keyof Events>(event: K, fn: Events[K] extends Set<infer H> ? H : never): () => void {
  const set = listeners[event] as Set<typeof fn>
  set.add(fn)
  return () => set.delete(fn)
}

function sample(s: DeviceStatus) {
  if (!s.stats) return
  const hist = (live.history[s.id] ??= [])
  const st = s.stats
  const last = hist[hist.length - 1]
  if (last && last.time === st.time) return
  hist.push({
    time: st.time, rx: st.rx ?? 0, tx: st.tx ?? 0, dupe: st.rx_dupe ?? 0, relayed: st.tx_relay ?? 0, bad: st.rx_bad ?? 0,
    noise: st.noise_floor, chUtil: st.channel_util, airTx: st.air_util_tx,
  })
  if (hist.length > HISTORY) hist.splice(0, hist.length - HISTORY)
}

function upsertStatus(s: DeviceStatus) {
  const idx = live.devices.findIndex((d) => d.id === s.id)
  if (idx >= 0) live.devices[idx] = s
  else live.devices.push(s)
  sample(s)
}

export async function refreshDevices() {
  const list = await api.get<DeviceStatus[]>('/devices')
  live.devices = list
  list.forEach(sample)
  if (list.length && !list.some((d) => d.id === live.currentId)) selectDevice(list[0]!.id)
}

export async function refreshNodes() {
  const d = current.value
  if (!d) {
    live.nodes = {}
    return
  }
  const list = await api.get<MeshNode[]>(dev(d.id, '/nodes'))
  if (current.value?.id !== d.id) return
  const map: Record<string, MeshNode> = {}
  for (const n of list) map[n.node_id] = n
  live.nodes = map
}

export async function refreshPackets() {
  const d = current.value
  if (!d) return
  const list = await api.get<Packet[]>(`/packets?limit=150&device=${encodeURIComponent(d.id)}`)
  if (current.value?.id !== d.id) return
  packets.value = list.map((p) => markRaw(p))
}

export async function refreshLogs() {
  logs.value = await api.get<LogLine[]>('/logs?limit=1000')
}

let source: EventSource | null = null
let retryTimer: number | undefined

function parse<T>(e: Event): T | null {
  try {
    return JSON.parse((e as MessageEvent).data) as T
  } catch {
    return null
  }
}

let nodesTimer: number | undefined
function refreshNodesSoon() {
  clearTimeout(nodesTimer)
  nodesTimer = window.setTimeout(() => void refreshNodes().catch(() => {}), 300)
}

export function connect() {
  disconnect()
  const es = new EventSource(API_BASE + '/events')
  source = es
  let opened = false
  es.onopen = () => {
    live.connected = true
    // The browser reconnects by itself after a dropped connection, but what was sent meanwhile is lost.
    if (opened) void resync()
    opened = true
  }
  es.onerror = () => {
    live.connected = false
    if (es.readyState === EventSource.CLOSED) {
      clearTimeout(retryTimer)
      retryTimer = window.setTimeout(() => {
        connect()
        void resync()
      }, 4000)
    }
  }
  es.addEventListener('status', (e) => {
    const s = parse<DeviceStatus>(e)
    if (s) upsertStatus(s)
  })
  es.addEventListener('devices', () => void refreshDevices().catch(() => {}))
  es.addEventListener('packet', (e) => {
    const p = parse<Packet>(e)
    if (!p) return
    live.lastEvent = Date.now()
    if (p.device === current.value?.id) {
      const next = [markRaw(p), ...packets.value]
      if (next.length > PACKET_BUFFER) next.length = PACKET_BUFFER
      packets.value = next
    }
    listeners.packet.forEach((fn) => fn(p))
  })
  es.addEventListener('node', (e) => {
    const n = parse<MeshNode>(e)
    if (n && n.device === current.value?.id) live.nodes[n.node_id] = n
  })
  es.addEventListener('nodes', (e) => {
    const d = parse<{ device: string }>(e)
    if (d?.device === current.value?.id) refreshNodesSoon()
  })
  es.addEventListener('channels', (e) => {
    const d = parse<{ device: string }>(e)
    if (d) listeners.channels.forEach((fn) => fn(d))
  })
  es.addEventListener('discovery', (e) => {
    const d = parse<{ device: string; session: Discovery }>(e)
    if (d) listeners.discovery.forEach((fn) => fn(d))
  })
  es.addEventListener('beacon', (e) => {
    const d = parse<{ device: string; beacon: Beacon }>(e)
    if (!d) return
    listeners.beacon.forEach((fn) => fn(d))
    const b = d.beacon
    if (d.device === current.value?.id && (b.preset || b.channel_name)) {
      toast(`Mesh beacon from ${b.from_name || b.from}: ${b.channel_name ? `${b.preset_name} · ${b.channel_name}` : b.preset_name}`, 'info', 8000)
    }
  })
  es.addEventListener('message', (e) => {
    const m = parse<Message>(e)
    if (m) listeners.message.forEach((fn) => fn(m))
  })
  es.addEventListener('traceroute', (e) => {
    const t = parse<TracerouteEvent>(e)
    if (t) listeners.traceroute.forEach((fn) => fn(t))
  })
  es.addEventListener('sample', (e) => {
    const s = parse<{ device: string; sample: Sample }>(e)
    if (s) listeners.sample.forEach((fn) => fn(s))
  })
  es.addEventListener('notice', (e) => {
    const n = parse<{ device: string; level: string; message: string }>(e)
    if (n) toast(n.message, n.level === 'error' || n.level === 'warn' ? 'error' : 'info', 6000)
  })
  es.addEventListener('log', (e) => {
    const l = parse<LogLine>(e)
    if (!l) return
    const next = logs.value.length >= LOG_BUFFER ? logs.value.slice(1 - LOG_BUFFER) : logs.value.slice()
    next.push(l)
    logs.value = next
  })
}

export function disconnect() {
  clearTimeout(retryTimer)
  source?.close()
  source = null
  live.connected = false
}

async function resync() {
  await Promise.allSettled([refreshDevices(), refreshNodes(), refreshPackets(), refreshLogs()])
  listeners.resync.forEach((fn) => fn())
}

let started = false
export async function startLive() {
  if (started) return
  started = true
  connect()
  api.get<{ version: string }>('/info').then((i) => (live.version = i.version)).catch(() => {})
  await refreshDevices().catch(() => {})
  await Promise.allSettled([refreshNodes(), refreshPackets(), refreshLogs()])
  live.loaded = true
}

// Switching device reloads its nodes and packets.
watch(
  () => current.value?.id,
  (id, old) => {
    if (!started || id === old) return
    live.nodes = {}
    packets.value = []
    void Promise.allSettled([refreshNodes(), refreshPackets()])
  },
)

// A browser allows only six connections to one address and every open tab's event stream holds
// one: tabs in the background give their stream up after a while and catch up when shown again.
const HIDDEN_GRACE_MS = 15_000
let hiddenTimer: number | undefined
let pausedHidden = false
document.addEventListener('visibilitychange', () => {
  if (!started) return
  if (document.hidden) {
    clearTimeout(hiddenTimer)
    hiddenTimer = window.setTimeout(() => {
      if (document.hidden && started) {
        pausedHidden = true
        disconnect()
      }
    }, HIDDEN_GRACE_MS)
    return
  }
  clearTimeout(hiddenTimer)
  if (pausedHidden) {
    pausedHidden = false
    connect()
    void resync()
  }
})

// The same goes for a page the browser keeps for its Back button: a few of those, and nothing loads any more.
window.addEventListener('pagehide', () => {
  if (started) disconnect()
})
window.addEventListener('pageshow', (e) => {
  if (!e.persisted || !started) return
  connect()
  void resync()
})

// ---------------------------------------------------------------- lookups

export function nodeLabel(id: string): { short: string; long: string; local: boolean } {
  if (id === '!ffffffff') return { short: 'ALL', long: 'Broadcast', local: false }
  const n = live.nodes[id]
  if (n) return { short: n.short_name, long: n.long_name, local: n.local }
  if (current.value?.node?.node_id === id) return { short: current.value.node.short_name, long: current.value.node.long_name, local: true }
  return { short: id.slice(-4), long: id, local: false }
}

/** Resolve a last-byte (next_hop / relay_node) to a known node, if unambiguous. */
export function nodeByLastByte(b: number): MeshNode | undefined {
  const hits = Object.values(live.nodes).filter((n) => (n.node_num & 0xff) === b)
  return hits.length === 1 ? hits[0] : undefined
}
