<script setup lang="ts">
// Local mesh discovery, after the Meshtastic apps' feature: retune the node through modem presets,
// listen on each, and rank them by what was heard. The scan runs on the server, so this page can
// be closed while it runs.
import { computed, defineAsyncComponent, onBeforeUnmount, ref, watch } from 'vue'
import { Check, ChevronDown, ChevronRight, Download, Megaphone, Play, Radar, RotateCcw, Square, Trash2, Trophy, X } from '@lucide/vue'
import { api, dev, enc } from '@/api/client'
import type { Beacon, DiscResult, Discovery, DiscoveryPage, MeshNode, PresetOption } from '@/api/types'
import { current, on } from '@/store/live'
import Spinner from '@/components/ui/Spinner.vue'
import { toast, toastError } from '@/composables/toast'
import { confirmDialog } from '@/composables/confirm'
import { dateTime, num, relTime, snrClass } from '@/lib/format'

const NodeMap = defineAsyncComponent({ loader: () => import('@/components/nodes/NodeMap.vue'), loadingComponent: Spinner, delay: 150 })

const d = computed(() => current.value)
const presets = ref<PresetOption[]>([])
const beacons = ref<Beacon[]>([])
const active = ref<Discovery | null>(null)
const history = ref<Discovery[]>([])
const viewing = ref<string | null>(null) // id of the session shown in Results
const loading = ref(false)
const busy = ref(false)
const DEFAULT_PRESETS = ['LONG_FAST', 'LONG_MODERATE', 'MEDIUM_SLOW', 'MEDIUM_FAST', 'SHORT_FAST']
const DWELLS = [1, 2, 5, 10, 15, 30, 60]
const selected = ref(new Set<string>())
const beaconTargets = ref(new Set<string>())
const dwellMin = ref(5)

async function load() {
  if (!d.value) return
  const id = d.value.id
  loading.value = !presets.value.length && !history.value.length
  try {
    const p = await api.get<DiscoveryPage>(dev(id, '/discovery'))
    if (d.value?.id !== id) return
    presets.value = p.presets
    beacons.value = p.beacons
    active.value = p.active
    history.value = p.history
    if (!selected.value.size && p.presets.length) {
      selected.value = new Set(p.presets.filter((x) => DEFAULT_PRESETS.includes(x.preset)).map((x) => x.preset))
    }
    if (viewing.value && !history.value.some((s) => s.id === viewing.value) && active.value?.id !== viewing.value) viewing.value = null
  } catch (e) {
    toastError(e)
  } finally {
    loading.value = false
  }
}
watch(() => d.value?.id, () => {
  presets.value = []
  history.value = []
  beacons.value = []
  active.value = null
  selected.value = new Set()
  beaconTargets.value = new Set()
  viewing.value = null
  void load()
}, { immediate: true })
watch(() => d.value?.connected, (c, was) => c && !was && load())

const offs = [
  on('discovery', (e) => {
    if (e.device !== d.value?.id) return
    const s = e.session
    if (s.state === 'running' || s.state === 'restoring') {
      active.value = s
    } else {
      if (active.value?.id === s.id) {
        active.value = null
        viewing.value = s.id
        if (s.state === 'done') toast(s.mode === 'analyze' ? 'Analysis finished' : 'Discovery scan finished')
      }
      const i = history.value.findIndex((h) => h.id === s.id)
      if (i >= 0) history.value[i] = s
      else history.value.unshift(s)
    }
  }),
  on('beacon', (e) => e.device === d.value?.id && load()),
  on('resync', () => void load()),
]

const now = ref(Date.now())
const timer = setInterval(() => (now.value = Date.now()), 1000)
onBeforeUnmount(() => {
  offs.forEach((off) => off())
  clearInterval(timer)
})

// ------------------------------------------------------------------ setup
function toggle(set: Set<string>, key: string) {
  const next = new Set(set)
  if (next.has(key)) next.delete(key)
  else next.add(key)
  return next
}
const scannable = computed(() => beacons.value.filter((b) => b.region_ok && (b.preset || b.channel_name)))
const targetCount = computed(() => selected.value.size + [...beaconTargets.value].filter((k) => scannable.value.some((b) => b.key === k)).length)
const estimate = computed(() => targetCount.value * (dwellMin.value + 0.5))
function mins(m: number) {
  if (m < 60) return `${Math.round(m)} min`
  const h = Math.floor(m / 60)
  return `${h} h ${Math.round(m - h * 60)} min`
}

async function start(mode: 'scan' | 'analyze') {
  if (!d.value) return
  if (mode === 'scan') {
    const ok = await confirmDialog({
      title: 'Start a discovery scan?',
      body: `The node is retuned to ${targetCount.value} setting${targetCount.value === 1 ? '' : 's'}, about ${mins(estimate.value)} in all. It can't reach your own mesh until the scan ends, then its own LoRa settings and primary channel are put back. Most radios reboot at each step.`,
      confirm: 'Start scan',
    })
    if (!ok) return
  }
  busy.value = true
  try {
    const s = await api.post<Discovery>(dev(d.value.id, '/discovery'), mode === 'analyze'
      ? { mode }
      : { mode, presets: [...selected.value], beacons: [...beaconTargets.value], dwell_min: dwellMin.value })
    active.value = s
    viewing.value = s.id
  } catch (e) {
    toastError(e)
  } finally {
    busy.value = false
  }
}

async function cancel() {
  if (!d.value || !(await confirmDialog({ title: 'Cancel the scan?', body: 'What was measured so far is kept, and the node\'s own settings are put back.', confirm: 'Cancel scan', danger: true }))) return
  try {
    await api.del(dev(d.value.id, '/discovery'))
  } catch (e) {
    toastError(e)
  }
}

// ------------------------------------------------------------------ progress
const countdown = computed(() => {
  const ends = active.value?.stage_ends
  if (!ends) return ''
  const s = Math.max(0, Math.round((ends - now.value) / 1000))
  return `${Math.floor(s / 60)}:${String(s % 60).padStart(2, '0')}`
})
const dwellPct = computed(() => {
  const s = active.value
  if (!s?.stage_ends) return 0
  const total = s.dwell_s * 1000
  return Math.min(100, Math.max(0, 100 - ((s.stage_ends - now.value) / total) * 100))
})
const STATUS: Record<string, { label: string; cls: string }> = {
  pending: { label: 'waiting', cls: 'bg-ink-3/14 text-ink-3' },
  tuning: { label: 'retuning', cls: 'bg-warn/15 text-warn' },
  dwelling: { label: 'listening', cls: 'bg-brand/14 text-brand' },
  done: { label: 'done', cls: 'bg-ok/14 text-ok' },
  partial: { label: 'partial', cls: 'bg-info/12 text-info' },
  failed: { label: 'failed', cls: 'bg-bad/12 text-bad' },
  skipped: { label: 'skipped', cls: 'bg-ink-3/14 text-ink-3' },
}
const STATE: Record<string, { label: string; cls: string }> = {
  running: { label: 'running', cls: 'bg-brand/14 text-brand' },
  restoring: { label: 'restoring', cls: 'bg-warn/15 text-warn' },
  done: { label: 'finished', cls: 'bg-ok/14 text-ok' },
  cancelled: { label: 'cancelled', cls: 'bg-ink-3/14 text-ink-3' },
  failed: { label: 'failed', cls: 'bg-bad/12 text-bad' },
}
const label = (r: DiscResult) => (r.channel_name ? `${r.preset_name} · ${r.channel_name}` : r.preset_name)

// ------------------------------------------------------------------ results
const shown = computed<Discovery | null>(() => {
  if (viewing.value) {
    if (active.value?.id === viewing.value) return active.value
    const h = history.value.find((s) => s.id === viewing.value)
    if (h) return h
  }
  return active.value ?? history.value[0] ?? null
})
const ranked = computed(() => {
  const s = shown.value
  if (!s) return []
  return [...s.results].sort((a, b) => (a.rank || 99) - (b.rank || 99))
})
const best = computed(() => (shown.value && shown.value.best >= 0 ? shown.value.results[shown.value.best] : null))
const expanded = ref<string | null>(null)
const isCurrent = (r: DiscResult) => {
  const l = d.value?.lora
  return !!l && l.preset === r.preset && !r.channel_name && Math.abs(l.frequency_mhz - r.frequency_mhz) < 0.001
}
const finished = computed(() => !!shown.value && shown.value.state !== 'running' && shown.value.state !== 'restoring')

async function apply(r: DiscResult) {
  const s = shown.value
  if (!d.value || !s) return
  const ok = await confirmDialog({
    title: `Switch to ${label(r)}?`,
    body: `The node moves to ${r.preset_name} on ${r.frequency_mhz.toFixed(3)} MHz and will probably reboot.${r.channel_name ? ` The ${r.channel_name} channel is added as a secondary channel.` : ''} Your primary channel stays as it is.`,
    confirm: 'Switch',
  })
  if (!ok) return
  try {
    await api.post(dev(d.value.id, `/discovery/${enc(s.id)}/apply`), { key: r.key })
    toast(`Switching to ${label(r)}`)
  } catch (e) {
    toastError(e)
  }
}

async function remove(s: Discovery) {
  if (!d.value || !(await confirmDialog({ title: 'Delete this scan?', body: `The results from ${dateTime(s.started)} are removed.`, confirm: 'Delete', danger: true }))) return
  try {
    await api.del(dev(d.value.id, `/discovery/${enc(s.id)}`))
    history.value = history.value.filter((h) => h.id !== s.id)
    if (viewing.value === s.id) viewing.value = null
  } catch (e) {
    toastError(e)
  }
}

// Heard nodes with a known position, for the map (filterable by result).
const mapFilter = ref<string>('all')
watch(() => shown.value?.id, () => (mapFilter.value = 'all'))
const mapNodes = computed<MeshNode[]>(() => {
  const s = shown.value
  if (!s) return []
  const byId = new Map<string, MeshNode>()
  for (const r of s.results) {
    if (mapFilter.value !== 'all' && mapFilter.value !== r.key) continue
    for (const n of r.heard_nodes ?? []) {
      if (n.lat == null || n.lon == null || byId.has(n.node_id)) continue
      byId.set(n.node_id, {
        node_id: n.node_id, node_num: n.num, device: s.device, long_name: n.long_name || n.node_id, short_name: n.short_name || n.node_id.slice(-4),
        hw_model: '', role: '', is_licensed: false, has_public_key: false, last_heard: Math.round(n.last_heard / 1000), snr: n.snr, rssi: n.rssi,
        hops_away: n.hops, via_mqtt: false, local: false, favorite: false, ignored: false, channel: 0,
        position: { lat: n.lat, lon: n.lon, alt: 0, time: 0, precision_bits: 32 }, telemetry: null, environment: null,
      })
    }
  }
  return [...byId.values()]
})
const mapSelected = ref<string | null>(null)

function report(s: Discovery): string {
  const lines = [
    `MeshDeck local mesh discovery · ${d.value?.name ?? s.device}`,
    `${s.mode === 'analyze' ? 'Analysis' : 'Scan'} started ${dateTime(s.started)}, ${s.region}, ${s.dwell_s >= 60 ? `${Math.round(s.dwell_s / 60)} min` : `${s.dwell_s} s`} per setting`,
    s.home ? `Home: ${s.home.preset_name} · ${s.home.channel_name}, ${s.home.frequency_mhz.toFixed(3)} MHz${s.changed ? (s.restored ? ' (restored)' : ' (NOT restored yet)') : ''}` : '',
    `State: ${s.state}${s.error ? ` (${s.error})` : ''}`,
    '',
    s.summary,
    '',
  ]
  for (const r of [...s.results].sort((a, b) => (a.rank || 99) - (b.rank || 99))) {
    lines.push(`${r.rank ? '#' + r.rank : '–'}  ${label(r)}  ${r.frequency_mhz.toFixed(3)} MHz  [${r.status}${r.error ? ': ' + r.error : ''}]`)
    lines.push(`    nodes ${r.nodes} (direct ${r.direct}, relayed ${r.relayed}), neighbours ${r.neighbors}, packets ${r.unique} unique / ${r.packets} delivered, ${r.undecryptable} undecryptable`)
    lines.push(`    radio rx ${r.radio_rx ?? '–'}, bad ${r.radio_bad ?? '–'}, channel util ${num(r.channel_util)} %, airtime ${num(r.air_util_tx)} %, noise floor ${num(r.noise_floor, 0)} dBm, median SNR ${num(r.median_snr)} dB, RSSI ${num(r.median_rssi, 0)} dBm`)
    for (const n of r.heard_nodes ?? []) {
      lines.push(`      ${n.node_id}  ${(n.long_name || '').padEnd(24)} ${n.hops == null ? '?' : n.hops} hops  SNR ${num(n.snr)}  RSSI ${n.rssi ?? '–'}  ${n.packets} pkts${n.encrypted ? '  (encrypted)' : ''}`)
    }
  }
  return lines.filter((l, i) => l !== '' || lines[i - 1] !== '').join('\n') + '\n'
}
function download(s: Discovery) {
  const blob = new Blob([report(s)], { type: 'text/plain' })
  const a = document.createElement('a')
  a.href = URL.createObjectURL(blob)
  a.download = `meshdeck-discovery-${new Date(s.started).toISOString().slice(0, 16).replace(/[:T]/g, '-')}.txt`
  a.click()
  setTimeout(() => URL.revokeObjectURL(a.href), 1000)
}

// ------------------------------------------------------------------ beacons
async function join(b: Beacon) {
  if (!d.value) return
  const ok = await confirmDialog({
    title: `Add the ${b.channel_name} channel?`,
    body: `It goes into the first free channel slot. ${b.preset_name !== d.value.lora?.preset_name ? `That mesh uses ${b.preset_name}, so scan it or switch to it to hear it.` : ''}`,
    confirm: 'Add channel',
  })
  if (!ok) return
  try {
    const r = await api.post<{ slot: number }>(dev(d.value.id, `/beacons/${enc(b.key)}/join`))
    toast(`${b.channel_name} added as channel ${r.slot}`)
    b.joined = true
  } catch (e) {
    toastError(e)
  }
}
async function forget(b: Beacon) {
  if (!d.value) return
  try {
    await api.del(dev(d.value.id, `/beacons/${enc(b.key)}`))
    beacons.value = beacons.value.filter((x) => x.key !== b.key)
  } catch (e) {
    toastError(e)
  }
}
</script>

<template>
  <div>
    <div class="page-head">
      <div>
        <h2 class="page-title">Mesh discovery</h2>
        <p class="page-sub">Retune the node through the presets, listen on each and see which meshes are active around it</p>
      </div>
      <button v-if="!active" type="button" class="btn" :disabled="!d?.connected || busy" title="Listen for a minute on the current setting, without changing anything" @click="start('analyze')">
        <Radar class="size-4" />Analyse current preset
      </button>
    </div>

    <div v-if="loading" class="card space-y-2 p-4"><div v-for="n in 4" :key="n" class="h-12 animate-pulse rounded-xl bg-sunken" /></div>
    <div v-else-if="!d?.connected && !active && !history.length" class="card empty">The device isn't connected, so it can't scan.</div>

    <div v-else class="grid gap-4 xl:grid-cols-[minmax(0,1fr)_360px]">
      <div class="min-w-0 space-y-4">
        <!-- Scan in progress -->
        <section v-if="active" class="card overflow-hidden">
          <div class="card-head">
            <div class="min-w-0">
              <h3 class="card-title flex items-center gap-2"><span class="dot pulse-dot bg-brand text-brand" />{{ active.stage }}</h3>
              <p class="card-sub">
                <template v-if="active.mode === 'scan' && active.home">Home settings ({{ active.home.preset_name }} · {{ active.home.channel_name }}, {{ active.home.frequency_mhz.toFixed(3) }} MHz) come back when the scan ends. You can close this page: the scan runs on your Umbrel.</template>
                <template v-else>Nothing is changed on the node.</template>
              </p>
            </div>
            <div class="flex items-center gap-3">
              <span v-if="countdown" class="mono text-lg font-semibold tabular-nums">{{ countdown }}</span>
              <button v-if="active.state === 'running'" type="button" class="btn btn-sm btn-danger" @click="cancel"><Square class="size-3.5" />Cancel</button>
            </div>
          </div>
          <div class="h-1 bg-ink-3/10"><div class="h-full bg-brand transition-all duration-1000" :style="{ width: `${dwellPct}%` }" /></div>
          <ul class="divide-y divide-line-soft">
            <li v-for="(r, i) in active.results" :key="r.key" :class="['flex flex-wrap items-center gap-x-4 gap-y-1 px-4 py-2.5 sm:px-5', i === active.current ? 'bg-brand/5' : '']">
              <span class="w-5 text-xs tabular-nums text-ink-3">{{ i + 1 }}</span>
              <div class="min-w-40 flex-1">
                <div class="text-[13px] font-medium">{{ label(r) }}</div>
                <div class="mono text-2xs text-ink-3">{{ r.frequency_mhz.toFixed(3) }} MHz<span v-if="r.error" class="text-bad"> · {{ r.error }}</span></div>
              </div>
              <div v-if="r.status === 'dwelling' || r.status === 'done' || r.status === 'partial'" class="flex gap-4 text-xs text-ink-2 tabular-nums">
                <span><b class="text-ink">{{ r.nodes }}</b> nodes</span>
                <span class="max-sm:hidden"><b class="text-ink">{{ r.direct }}</b> direct</span>
                <span><b class="text-ink">{{ r.packets }}</b> packets</span>
                <span v-if="r.channel_util != null" class="max-md:hidden">{{ num(r.channel_util) }} % util</span>
              </div>
              <span :class="['chip', STATUS[r.status]?.cls]">{{ STATUS[r.status]?.label ?? r.status }}</span>
            </li>
          </ul>
        </section>

        <!-- Results -->
        <section v-if="shown && (finished || shown.results.some((r) => r.status === 'done' || r.status === 'partial'))" class="card overflow-hidden">
          <div class="card-head">
            <div class="min-w-0">
              <h3 class="card-title flex flex-wrap items-center gap-2">
                Results <span :class="['chip', STATE[shown.state]?.cls]">{{ STATE[shown.state]?.label }}</span>
                <span v-if="shown.changed && !shown.restored && finished" class="chip bg-bad/12 text-bad">settings not restored yet</span>
              </h3>
              <p class="card-sub">{{ shown.mode === 'analyze' ? 'Analysis' : 'Scan' }} of {{ dateTime(shown.started) }} · {{ shown.dwell_s >= 60 ? `${Math.round(shown.dwell_s / 60)} min` : `${shown.dwell_s} s` }} per setting</p>
            </div>
            <button type="button" class="btn btn-sm" @click="download(shown)"><Download class="size-3.5" />Report</button>
          </div>

          <div v-if="shown.summary || shown.error" class="mx-4 mb-3 flex items-start gap-3 rounded-xl bg-brand/8 px-3.5 py-3 sm:mx-5">
            <Trophy class="mt-0.5 size-4 shrink-0 text-brand" />
            <div class="min-w-0 flex-1 text-[13px]">
              <div>{{ shown.summary }}</div>
              <div v-if="shown.error" class="mt-1 text-bad">{{ shown.error }}</div>
            </div>
            <button v-if="best && finished && shown.mode === 'scan' && !isCurrent(best)" type="button" class="btn btn-sm btn-primary shrink-0" :disabled="!d?.connected || !!active" @click="apply(best)">
              Switch to {{ best.preset_name }}
            </button>
          </div>

          <div class="overflow-x-auto">
            <table class="tbl">
              <thead>
                <tr>
                  <th class="w-8">#</th><th>Setting</th><th class="text-right">Nodes</th>
                  <th class="text-right max-2xl:hidden" title="Distinct last hops: direct senders and relays">Neighbours</th>
                  <th class="text-right" title="Unique packets delivered (and everything the radio received)">Packets</th>
                  <th class="text-right max-md:hidden">Ch. util</th><th class="text-right max-lg:hidden">Noise</th><th class="text-right max-sm:hidden">SNR / RSSI</th><th />
                </tr>
              </thead>
              <tbody>
                <template v-for="r in ranked" :key="r.key">
                  <tr class="row-link" @click="expanded = expanded === r.key ? null : r.key">
                    <td class="tabular-nums">
                      <span v-if="r.rank === 1 && r.nodes" class="grid size-5 place-items-center rounded-full bg-brand text-2xs font-semibold text-white">1</span>
                      <span v-else class="text-ink-3">{{ r.rank || '–' }}</span>
                    </td>
                    <td>
                      <div class="flex items-center gap-1.5 font-medium">
                        <component :is="expanded === r.key ? ChevronDown : ChevronRight" class="size-3.5 text-ink-3" />{{ label(r) }}
                        <span v-if="isCurrent(r)" class="chip bg-brand/14 text-brand">current</span>
                        <span v-if="r.status !== 'done'" :class="['chip', STATUS[r.status]?.cls]">{{ STATUS[r.status]?.label }}</span>
                      </div>
                      <div class="mono pl-5 text-2xs text-ink-3">{{ r.frequency_mhz.toFixed(3) }} MHz<span v-if="r.error" class="text-bad"> · {{ r.error }}</span></div>
                    </td>
                    <td class="whitespace-nowrap text-right font-semibold tabular-nums">
                      {{ r.nodes }}
                      <div class="text-2xs font-normal text-ink-3">{{ r.direct }} direct · {{ r.relayed }} relayed<template v-if="r.recent_nodes"> · {{ r.recent_nodes }} in 2 h</template></div>
                    </td>
                    <td class="text-right tabular-nums text-ink-2 max-2xl:hidden">{{ r.neighbors }}</td>
                    <td class="text-right tabular-nums">
                      {{ r.unique }}<div class="text-2xs text-ink-3"><template v-if="r.undecryptable">{{ r.undecryptable }} encrypted · </template><template v-if="r.radio_rx != null">{{ r.radio_rx }} rx</template></div>
                    </td>
                    <td class="text-right tabular-nums text-ink-2 max-md:hidden">{{ r.channel_util != null ? `${num(r.channel_util)} %` : '–' }}</td>
                    <td class="text-right tabular-nums text-ink-2 max-lg:hidden">{{ r.noise_floor != null ? `${num(r.noise_floor, 0)} dBm` : '–' }}</td>
                    <td class="text-right tabular-nums max-sm:hidden">
                      <span :class="snrClass(r.median_snr)">{{ r.median_snr != null ? num(r.median_snr) : '–' }}</span>
                      <span class="text-ink-3"> / {{ r.median_rssi != null ? num(r.median_rssi, 0) : '–' }}</span>
                    </td>
                    <td class="text-right">
                      <button
                        v-if="finished && shown.mode === 'scan' && r.nodes && !isCurrent(r)"
                        type="button" class="btn btn-sm btn-ghost" :disabled="!d?.connected || !!active" @click.stop="apply(r)"
                      >Switch</button>
                    </td>
                  </tr>
                  <tr v-if="expanded === r.key">
                    <td colspan="9" class="bg-sunken/60 p-0">
                      <div v-if="!r.heard_nodes?.length" class="px-5 py-3 text-xs text-ink-3">No nodes heard.</div>
                      <table v-else class="tbl text-xs">
                        <thead><tr><th>Node</th><th class="text-right">Hops</th><th class="text-right">SNR</th><th class="text-right">RSSI</th><th class="text-right">Packets</th><th class="max-sm:hidden">Last heard</th></tr></thead>
                        <tbody>
                          <tr v-for="n in r.heard_nodes" :key="n.node_id">
                            <td><span class="font-medium">{{ n.long_name || n.node_id }}</span> <span class="mono text-ink-3">{{ n.node_id }}</span><span v-if="n.encrypted" class="chip ml-1.5 bg-ink-3/14 text-ink-3">encrypted</span></td>
                            <td class="text-right tabular-nums">{{ n.hops ?? '?' }}</td>
                            <td :class="['text-right tabular-nums', snrClass(n.snr)]">{{ n.snr != null ? num(n.snr) : '–' }}</td>
                            <td class="text-right tabular-nums">{{ n.rssi ?? '–' }}</td>
                            <td class="text-right tabular-nums">{{ n.packets }}</td>
                            <td class="text-ink-3 max-sm:hidden">{{ relTime(n.last_heard, now) }}</td>
                          </tr>
                        </tbody>
                      </table>
                    </td>
                  </tr>
                </template>
              </tbody>
            </table>
          </div>
        </section>

        <!-- Map -->
        <section v-if="shown && mapNodes.length + (mapFilter !== 'all' ? 1 : 0) > 0" class="card overflow-hidden">
          <div class="card-head">
            <div><h3 class="card-title">Discovery map</h3><p class="card-sub">Nodes heard during the scan that have shared a position</p></div>
            <fieldset class="seg max-w-full overflow-x-auto">
              <legend class="sr-only">Show nodes from</legend>
              <button type="button" :aria-pressed="mapFilter === 'all'" @click="mapFilter = 'all'">All</button>
              <button v-for="r in shown.results.filter((x) => x.heard_nodes?.length)" :key="r.key" type="button" :aria-pressed="mapFilter === r.key" @click="mapFilter = r.key">{{ label(r) }}</button>
            </fieldset>
          </div>
          <div class="h-[380px]"><NodeMap :nodes="mapNodes" :selected="mapSelected" @select="mapSelected = $event" /></div>
        </section>

        <!-- Setup -->
        <section v-if="!active" class="card">
          <div class="card-head">
            <div>
              <h3 class="card-title">New scan</h3>
              <p class="card-sub">Each preset is scanned on its default frequency slot in {{ d?.lora?.region ?? 'your region' }}, with the public default channel as primary</p>
            </div>
            <div class="flex gap-1.5">
              <button type="button" class="btn btn-sm btn-ghost" @click="selected = new Set(presets.map((p) => p.preset))">All</button>
              <button type="button" class="btn btn-sm btn-ghost" @click="selected = new Set()">None</button>
            </div>
          </div>
          <div class="grid gap-2 px-4 pb-4 sm:grid-cols-2 sm:px-5 lg:grid-cols-3 2xl:grid-cols-4">
            <button
              v-for="p in presets"
              :key="p.preset"
              type="button"
              :aria-pressed="selected.has(p.preset)"
              :class="['flex items-center gap-2.5 rounded-xl border px-3 py-2 text-left transition', selected.has(p.preset) ? 'border-brand/50 bg-brand/8' : 'border-line-soft hover:bg-sunken']"
              @click="selected = toggle(selected, p.preset)"
            >
              <span :class="['grid size-4.5 shrink-0 place-items-center rounded-md border', selected.has(p.preset) ? 'border-brand bg-brand text-white' : 'border-line']"><Check v-if="selected.has(p.preset)" class="size-3" /></span>
              <span class="min-w-0 flex-1">
                <span class="flex items-center gap-1.5 text-[13px] font-medium">{{ p.name }}<span v-if="p.current" class="chip bg-brand/14 text-brand">current</span></span>
                <span class="mono block text-2xs text-ink-3">{{ p.frequency_mhz.toFixed(3) }} MHz · SF{{ p.sf }} · {{ num(p.bw_khz) }} kHz</span>
              </span>
            </button>
          </div>

          <div v-if="scannable.length" class="border-t border-line-soft px-4 py-3 sm:px-5">
            <div class="eyebrow mb-2">Meshes advertised by beacons</div>
            <label v-for="b in scannable" :key="b.key" class="flex cursor-pointer items-center gap-2.5 py-1 text-[13px]">
              <input type="checkbox" class="size-4 accent-[var(--brand)]" :checked="beaconTargets.has(b.key)" @change="beaconTargets = toggle(beaconTargets, b.key)" />
              <span class="font-medium">{{ b.preset_name }}<template v-if="b.channel_name"> · {{ b.channel_name }}</template></span>
              <span class="mono text-2xs text-ink-3">{{ b.frequency_mhz.toFixed(3) }} MHz · from {{ b.from_name || b.from }}</span>
            </label>
          </div>

          <div class="flex flex-wrap items-center gap-x-4 gap-y-3 border-t border-line-soft px-4 py-3 sm:px-5">
            <div class="flex items-center gap-2">
              <span class="eyebrow">Listen</span>
              <fieldset class="seg">
                <legend class="sr-only">Minutes on each preset</legend>
                <button v-for="m in DWELLS" :key="m" type="button" :aria-pressed="dwellMin === m" @click="dwellMin = m">{{ m < 60 ? `${m}m` : '1h' }}</button>
              </fieldset>
              <span class="text-xs text-ink-3">on each</span>
            </div>
            <span class="text-xs text-ink-2">{{ targetCount }} setting{{ targetCount === 1 ? '' : 's' }} · about {{ mins(estimate) }}</span>
            <button type="button" class="btn btn-primary ml-auto" :disabled="!d?.connected || !targetCount || busy" @click="start('scan')"><Play class="size-4" />Start scan</button>
          </div>
          <p class="hint border-t border-line-soft px-4 py-3 sm:px-5">
            While it scans, the node can't reach your mesh. Its LoRa settings and primary channel are saved first and put back at the end, also if the
            scan is cancelled or MeshDeck restarts (then the next time the node connects). Busier presets rank first: distinct nodes, then neighbour
            diversity, then unique packets, then signal quality. Longer listening gives a fairer picture: many nodes only transmit every 15 minutes or so.
          </p>
        </section>
      </div>

      <!-- Side: beacons and history -->
      <div class="space-y-4">
        <section class="card">
          <div class="card-head">
            <div><h3 class="card-title flex items-center gap-2"><Megaphone class="size-4 text-brand" />Mesh invitations</h3><p class="card-sub">Mesh beacons the node has heard</p></div>
          </div>
          <div v-if="!beacons.length" class="px-4 pb-4 text-xs text-ink-3 sm:px-5">
            None yet. Nodes running firmware 2.8 or later can broadcast a beacon advertising their mesh's preset and channel.
          </div>
          <ul v-else class="divide-y divide-line-soft">
            <li v-for="b in beacons" :key="b.key" class="px-4 py-3 sm:px-5">
              <div class="flex items-start gap-2">
                <div class="min-w-0 flex-1">
                  <div class="text-[13px] font-medium">{{ b.preset_name }}<template v-if="b.channel_name"> · {{ b.channel_name }}</template></div>
                  <div class="mono text-2xs text-ink-3">{{ b.frequency_mhz ? `${b.frequency_mhz.toFixed(3)} MHz · ` : '' }}{{ b.region || d?.lora?.region }} · {{ relTime(b.time, now) }}</div>
                </div>
                <button type="button" class="icon-btn" title="Forget this beacon" @click="forget(b)"><X class="size-3.5" /></button>
              </div>
              <p v-if="b.message" class="mt-1.5 rounded-lg bg-sunken px-2.5 py-1.5 text-xs">“{{ b.message }}”</p>
              <div class="mt-1.5 flex flex-wrap items-center gap-2 text-2xs text-ink-3">
                <span>from {{ b.from_name || b.from }}</span>
                <span v-if="!b.region_ok" class="chip bg-bad/12 text-bad">other region</span>
                <span v-if="b.joined" class="chip bg-ok/14 text-ok">channel added</span>
                <button v-else-if="b.channel_name && b.region_ok" type="button" class="btn btn-sm ml-auto" :disabled="!d?.connected || !!active" @click="join(b)">Add channel</button>
              </div>
            </li>
          </ul>
        </section>

        <section class="card">
          <div class="card-head"><div><h3 class="card-title">History</h3><p class="card-sub">Past scans on this device</p></div></div>
          <div v-if="!history.length" class="px-4 pb-4 text-xs text-ink-3 sm:px-5">No scans yet.</div>
          <ul v-else class="divide-y divide-line-soft">
            <li
              v-for="s in history"
              :key="s.id"
              :class="['row-link flex cursor-pointer items-start gap-2 px-4 py-2.5 sm:px-5', shown?.id === s.id ? 'bg-brand/6' : '']"
              @click="viewing = s.id"
            >
              <div class="min-w-0 flex-1">
                <div class="flex items-center gap-1.5 text-[13px] font-medium">
                  {{ s.mode === 'analyze' ? 'Analysis' : `${s.results.length} setting${s.results.length === 1 ? '' : 's'}` }}
                  <span :class="['chip', STATE[s.state]?.cls]">{{ STATE[s.state]?.label }}</span>
                </div>
                <div class="text-2xs text-ink-3">{{ dateTime(s.started) }}</div>
                <div class="mt-0.5 line-clamp-2 text-xs text-ink-2">{{ s.summary }}</div>
              </div>
              <button v-if="s.state !== 'running' && s.state !== 'restoring' && (!s.changed || s.restored)" type="button" class="icon-btn" title="Delete" @click.stop="remove(s)"><Trash2 class="size-3.5" /></button>
              <RotateCcw v-else-if="s.changed && !s.restored && s.state !== 'running' && s.state !== 'restoring'" class="mt-1 size-3.5 text-warn" aria-label="settings not restored yet" />
            </li>
          </ul>
        </section>
      </div>
    </div>
  </div>
</template>
