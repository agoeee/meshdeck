// Types for the MeshDeck HTTP API (server/internal/web). Keep free of runtime imports.

export type PacketKind = 'ours' | 'delivered' | 'local' | 'undecryptable'
export type MessageStatus = 'sent' | 'acked' | 'delivered' | 'failed' | 'received'
export type LogLevel = 'debug' | 'info' | 'warn' | 'error'
export type DeviceState = 'disabled' | 'connecting' | 'connected' | 'disconnected'

export interface Sample {
  time: number
  channel_util: number | null
  air_util_tx: number | null
  noise_floor: number | null
  rx: number | null
  tx: number | null
  rx_bad: number | null
  rx_dupe: number | null
  tx_relay: number | null
  tx_relay_canceled: number | null
  tx_dropped: number | null
  online_nodes: number | null
  total_nodes: number | null
  uptime_s: number | null
  battery: number | null
  voltage: number | null
}

export interface LoRa {
  region: string
  preset: string
  preset_name: string
  use_preset: boolean
  frequency_mhz: number
  bw_khz: number
  sf: number
  cr: number
  slot: number
  num_slots: number
  tx_power_dbm: number
  tx_enabled: boolean
  hop_limit: number
  duty_limit_pct: number
}

export interface DeviceStatus {
  id: string
  name: string
  address: string
  enabled: boolean
  state: DeviceState
  connected: boolean
  error: string
  reconnects: number
  since: number
  node: {
    num: number
    node_id: string
    long_name: string
    short_name: string
    hw_model: string
    role: string
    firmware: string
    has_wifi: boolean
    has_bluetooth: boolean
    has_ethernet: boolean
    can_shutdown: boolean
    has_pkc: boolean
  } | null
  lora: LoRa | null
  stats: Sample | null
  /** A mesh discovery scan has the node retuned. */
  scanning: boolean
  counters: { rx: number; tx: number; msgs_in: number; msgs_out: number; ack_ok: number; ack_fail: number }
  unread: number
  nodes: number
  online: number
  channels: { index: number; name: string; role: string }[] | null
}

export interface MeshNode {
  node_id: string
  node_num: number
  device: string
  long_name: string
  short_name: string
  hw_model: string
  role: string
  is_licensed: boolean
  has_public_key: boolean
  public_key?: string
  /** unix seconds */
  last_heard: number
  snr: number | null
  rssi: number | null
  hops_away: number | null
  via_mqtt: boolean
  local: boolean
  favorite: boolean
  ignored: boolean
  channel: number
  position: { lat: number; lon: number; alt: number; time: number; precision_bits: number } | null
  telemetry: { battery: number | null; voltage: number | null; channel_util: number | null; air_util_tx: number | null; uptime_s: number | null } | null
  environment: { temperature: number | null; humidity: number | null; pressure: number | null; time: number } | null
}

export interface Packet {
  seq: number
  device: string
  time: number
  direction: 'rx' | 'tx'
  kind: PacketKind
  id: number
  from: string
  to: string
  channel: number
  channel_name: string
  port: string
  hop_limit: number
  hop_start: number
  want_ack: boolean
  via_mqtt: boolean
  next_hop: number
  relay_node: number
  rssi: number | null
  snr: number | null
  size: number
  pki: boolean
  summary: string
  payload: unknown
  request_id?: number
}

export interface Message {
  id: number
  device: string
  packet_id: number
  from: string
  to: string
  channel: number
  text: string
  time: number
  direction: 'in' | 'out'
  status: MessageStatus
  error: string
  rssi: number | null
  snr: number | null
  hops: number | null
  pki: boolean
  reply_id: number
  emoji: boolean
  read: boolean
}

export interface Conversation {
  key: string
  channel: number
  peer?: string
  unread: number
  last: Message | null
}

export interface ChannelSlot {
  index: number
  role: 'PRIMARY' | 'SECONDARY' | 'DISABLED'
  name: string
  display_name: string
  psk: string
  psk_kind: 'none' | 'default' | 'simple' | 'aes128' | 'aes256' | 'custom'
  uplink: boolean
  downlink: boolean
  position_precision: number
  muted: boolean
}

export interface TracerouteEvent {
  device: string
  target: string
  request_id: number
  route: string[] | null
  snr_towards: (number | null)[] | null
  route_back: string[] | null
  snr_back: (number | null)[] | null
  error?: string
  time: number
}

export interface LogLine {
  seq: number
  time: number
  level: LogLevel
  source: string
  message: string
}

export interface SchemaField {
  name: string
  kind: 'bool' | 'int' | 'uint' | 'float' | 'string' | 'enum' | 'bytes' | 'message'
  repeated?: boolean
  enum?: string[]
  fields?: SchemaField[]
  secret?: boolean
}

export interface SchemaSection {
  group: 'config' | 'module'
  key: string
  fields: SchemaField[]
}

export interface ConfigValues {
  config: Record<string, Record<string, unknown>>
  module: Record<string, Record<string, unknown>>
  owner: { long_name: string; short_name: string; is_licensed: boolean; is_unmessagable: boolean }
}

export interface Stats {
  window_s: number
  step_s: number
  ports: { port: string; rx: number; tx: number }[]
  buckets: { time: number; rx: number; tx: number }[]
  top_senders: { from: string; count: number }[]
  samples: Sample[]
}

// ------------------------------------------------------------------ local mesh discovery

export interface DiscNode {
  num: number
  node_id: string
  long_name: string
  short_name: string
  packets: number
  hops: number | null
  snr: number | null
  rssi: number | null
  lat: number | null
  lon: number | null
  last_heard: number
  encrypted: boolean
}

export type DiscStatus = 'pending' | 'tuning' | 'dwelling' | 'done' | 'partial' | 'failed' | 'skipped'

export interface DiscResult {
  key: string
  preset: string
  preset_name: string
  channel_name?: string
  beacon_key?: string
  frequency_mhz: number
  status: DiscStatus
  error?: string
  started: number
  ended: number
  nodes: number
  direct: number
  relayed: number
  neighbors: number
  packets: number
  unique: number
  undecryptable: number
  recent_nodes?: number
  radio_rx: number | null
  radio_bad: number | null
  radio_dupe: number | null
  channel_util: number | null
  air_util_tx: number | null
  noise_floor: number | null
  median_snr: number | null
  median_rssi: number | null
  heard_nodes: DiscNode[]
  rank: number
}

export interface Discovery {
  id: string
  device: string
  mode: 'scan' | 'analyze'
  state: 'running' | 'restoring' | 'done' | 'cancelled' | 'failed'
  stage: string
  error?: string
  started: number
  ended: number
  dwell_s: number
  current: number
  stage_ends: number
  region: string
  home: { preset_name: string; channel_name: string; frequency_mhz: number } | null
  changed: boolean
  restored: boolean
  results: DiscResult[]
  best: number
  summary: string
}

export interface PresetOption {
  preset: string
  name: string
  frequency_mhz: number
  bw_khz: number
  sf: number
  current: boolean
}

export interface Beacon {
  key: string
  from: string
  from_num: number
  from_name: string
  time: number
  message: string
  region?: string
  preset?: string
  preset_name: string
  channel_name?: string
  psk_kind?: string
  frequency_mhz: number
  region_ok: boolean
  joined: boolean
}

export interface DiscoveryPage {
  presets: PresetOption[]
  beacons: Beacon[]
  active: Discovery | null
  history: Discovery[]
}
