<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Pause, Play } from '@lucide/vue'
import { api, dev } from '@/api/client'
import type { Packet, Stats } from '@/api/types'
import { current, live, on, packets } from '@/store/live'
import StatCard from '@/components/ui/StatCard.vue'
import TimeChart from '@/components/charts/TimeChart.vue'
import Sparkline from '@/components/charts/Sparkline.vue'
import HBars from '@/components/charts/HBars.vue'
import PacketTable from '@/components/packets/PacketTable.vue'
import PacketDrawer from '@/components/packets/PacketDrawer.vue'
import { compact, num, portLabel, relTime } from '@/lib/format'
import { now } from '@/composables/now'

type Span = '1h' | '24h' | '7d'
const SPANS: { value: Span; label: string }[] = [
  { value: '1h', label: '1 hour' },
  { value: '24h', label: '24 hours' },
  { value: '7d', label: '7 days' },
]
function storedSpan(): Span {
  try {
    const v = localStorage.getItem('md-dash-span')
    return v === '1h' || v === '7d' ? v : '24h'
  } catch {
    return '24h'
  }
}
const span = ref<Span>(storedSpan())
watch(span, (v) => {
  try {
    localStorage.setItem('md-dash-span', v)
  } catch {
    /* ignore */
  }
  load()
})

const d = computed(() => current.value)
const stats = ref<Stats | null>(null)
const selected = ref<Packet | null>(null)
const paused = ref(false)
const frozen = ref<Packet[]>([])
const flashSeq = ref(0)

async function load() {
  const id = d.value?.id
  if (!id) return
  try {
    const w = span.value
    const s = await api.get<Stats>(dev(id, `/stats?window=${w}`))
    if (d.value?.id === id && span.value === w) stats.value = s
  } catch {
    /* keep the last */
  }
}
let timer: number | undefined
onMounted(() => {
  load()
  timer = window.setInterval(load, 60_000)
})
const offSample = on('sample', (s) => {
  if (s.device === d.value?.id && stats.value) stats.value = { ...stats.value, samples: [...stats.value.samples, s.sample] }
})
onBeforeUnmount(() => {
  clearInterval(timer)
  offSample()
})
watch(() => d.value?.id, () => {
  stats.value = null
  load()
})

watch(packets, (_list, old) => {
  flashSeq.value = old?.length ? (old[0]?.seq ?? 0) : 0
})
const visiblePackets = computed(() => (paused.value ? frozen.value : packets.value).slice(0, 40))
function togglePause() {
  paused.value = !paused.value
  if (paused.value) frozen.value = packets.value
}

const st = computed(() => d.value?.stats ?? null)
const has = computed(() => !!st.value)
const hist = computed(() => (d.value ? (live.history[d.value.id] ?? []) : []))
const trend = (key: 'rx' | 'tx' | 'dupe' | 'relayed' | 'bad') =>
  computed(() => {
    const h = hist.value
    const out: number[] = []
    for (let i = 1; i < h.length; i++) out.push(Math.max(0, h[i]![key] - h[i - 1]![key]))
    return out
  })
const rxTrend = trend('rx')
const txTrend = trend('tx')
const dupeTrend = trend('dupe')
const relayTrend = trend('relayed')

const ackPct = computed(() => {
  const c = d.value?.counters
  if (!c || c.ack_ok + c.ack_fail === 0) return null
  return (c.ack_ok / (c.ack_ok + c.ack_fail)) * 100
})

const nodesActive = computed(() => Object.values(live.nodes).filter((n) => !n.local && now.value / 1000 - n.last_heard < 7200).length)
const nodesTotal = computed(() => Object.values(live.nodes).filter((n) => !n.local).length)

const airChart = computed(() => {
  const s = stats.value?.samples.filter((x) => x.channel_util != null || x.air_util_tx != null) ?? []
  if (s.length < 2) return null
  return {
    times: s.map((x) => x.time),
    series: [
      { name: 'Channel util', color: 'var(--s1)', values: s.map((x) => x.channel_util ?? 0) },
      { name: 'Our TX', color: 'var(--s3)', values: s.map((x) => x.air_util_tx ?? 0), area: true },
    ],
  }
})
const noiseSeries = computed(() => {
  const fromStats = (stats.value?.samples ?? []).map((x) => x.noise_floor).filter((v): v is number => v != null)
  return fromStats.slice(-80)
})
const portRows = computed(() =>
  [...(stats.value?.ports ?? [])].sort((a, b) => b.rx + b.tx - (a.rx + a.tx)).slice(0, 7).map((p) => ({ label: portLabel(p.port), values: [p.rx, p.tx] })),
)
const lastPacket = computed(() => packets.value[0])
const spanLabel = computed(() => SPANS.find((s) => s.value === span.value)?.label)
</script>

<template>
  <div>
    <div class="page-head">
      <div>
        <h2 class="page-title">Dashboard</h2>
        <p class="page-sub">
          {{ d?.node?.long_name ?? d?.name }} · {{ nodesActive }} of {{ nodesTotal }} nodes heard in 2 h · last packet
          {{ lastPacket ? relTime(lastPacket.time, now) : '—' }}
        </p>
      </div>
      <div>
        <label class="sr-only" for="dash-span">Time span</label>
        <select id="dash-span" v-model="span" class="input h-8 py-0 text-xs">
          <option v-for="s in SPANS" :key="s.value" :value="s.value">{{ s.label }}</option>
        </select>
      </div>
    </div>

    <div class="mb-4 grid grid-cols-2 gap-3 sm:grid-cols-3 xl:grid-cols-6">
      <StatCard label="Received" :value="has ? compact(st!.rx ?? 0) : '—'" :sub="has ? `${st!.rx_bad ?? 0} bad` : ''" :trend="rxTrend" color="var(--s1)" />
      <StatCard label="Transmitted" :value="has ? compact(st!.tx ?? 0) : '—'" :sub="has ? `${st!.tx_dropped ?? 0} dropped` : ''" :trend="txTrend" color="var(--s3)" />
      <StatCard
        label="Duplicates"
        :value="has ? compact(st!.rx_dupe ?? 0) : '—'"
        :sub="has && st!.rx ? `${(((st!.rx_dupe ?? 0) / st!.rx) * 100).toFixed(0)}% of RX` : ''"
        :trend="dupeTrend"
        color="var(--ink-3)"
      />
      <StatCard label="Relayed" :value="has ? compact(st!.tx_relay ?? 0) : '—'" :sub="has ? `${st!.tx_relay_canceled ?? 0} cancelled` : ''" :trend="relayTrend" color="var(--s4)" />
      <StatCard
        label="ACK success"
        :value="ackPct === null ? '—' : `${ackPct.toFixed(0)}%`"
        :sub="d ? `${d.counters.ack_ok} ok · ${d.counters.ack_fail} failed` : ''"
        :tone="ackPct !== null && ackPct < 80 ? 'warn' : ''"
      />
      <StatCard
        label="Nodes online"
        :value="has && st!.online_nodes != null ? String(st!.online_nodes) : String(nodesActive)"
        :sub="has && st!.total_nodes != null ? `of ${st!.total_nodes} known` : `of ${nodesTotal} known`"
      />
    </div>

    <div class="mb-4 grid gap-4 xl:grid-cols-3">
      <section class="card xl:col-span-2">
        <div class="card-head">
          <div>
            <h3 class="card-title">Airtime · last {{ spanLabel }}</h3>
            <p class="card-sub">How busy the channel is and how much of it this node transmits, against the region duty cycle</p>
          </div>
          <div class="flex flex-wrap gap-x-4 gap-y-1 text-xs text-ink-2">
            <span class="inline-flex items-center gap-1.5"><span class="h-0.5 w-3 rounded bg-s3" />Our TX</span>
            <span class="inline-flex items-center gap-1.5"><span class="h-0.5 w-3 rounded bg-s1" />Channel util</span>
            <span v-if="d?.lora && d.lora.duty_limit_pct < 100" class="inline-flex items-center gap-1.5"><span class="h-0.5 w-3 rounded bg-bad" />Duty limit</span>
          </div>
        </div>
        <div class="px-2 pb-3 sm:px-3">
          <TimeChart
            v-if="airChart"
            :times="airChart.times"
            :series="airChart.series"
            :height="240"
            :format="(v: number) => `${v.toFixed(0)}%`"
            :ref-line="d?.lora && d.lora.duty_limit_pct < 100 ? { value: d.lora.duty_limit_pct, label: `${d.lora.duty_limit_pct}% duty cycle` } : undefined"
          />
          <div v-else class="empty h-[240px]">
            <span>Collecting airtime samples… the node reports its local stats about once a minute.</span>
          </div>
        </div>
      </section>

      <div class="grid gap-4">
        <section class="card">
          <div class="card-head">
            <h3 class="card-title">Noise floor</h3>
            <span class="text-2xs text-ink-3">last {{ spanLabel }}</span>
          </div>
          <div class="px-4 pb-4 sm:px-5">
            <div class="flex items-end gap-4">
              <div>
                <div class="text-[26px] font-semibold leading-none tracking-tight tabular-nums">
                  {{ st?.noise_floor ?? '—' }}<span class="ml-1 text-sm font-normal text-ink-3">dBm</span>
                </div>
                <div class="mt-1.5 text-xs text-ink-3">channel util {{ num(st?.channel_util, 1) }}%</div>
              </div>
              <Sparkline v-if="noiseSeries.length > 2" class="flex-1" :data="noiseSeries" :height="52" color="var(--info)" />
              <div v-else class="flex-1 text-right text-2xs text-ink-3">{{ st?.noise_floor != null ? 'collecting samples…' : 'not reported by this firmware' }}</div>
            </div>
          </div>
        </section>
        <section class="card">
          <div class="card-head">
            <h3 class="card-title">Packets by port</h3>
            <span class="text-2xs text-ink-3">{{ span }}</span>
          </div>
          <div class="px-4 pb-4 sm:px-5">
            <HBars v-if="portRows.length" :rows="portRows" :series="[{ name: 'RX', color: 'var(--s1)' }, { name: 'TX', color: 'var(--s3)' }]" />
            <div v-else class="empty h-40">No packets yet.</div>
          </div>
        </section>
      </div>
    </div>

    <section class="card overflow-hidden">
      <div class="card-head">
        <div>
          <h3 class="card-title">Live packets</h3>
          <p class="card-sub">Newest first · everything the node passes to apps · click a row for the decoded payload</p>
        </div>
        <div class="flex items-center gap-2">
          <span v-if="paused" class="text-xs text-warn">Paused</span>
          <button type="button" class="btn btn-sm" @click="togglePause">
            <Play v-if="paused" class="size-3.5" /><Pause v-else class="size-3.5" />{{ paused ? 'Resume' : 'Pause' }}
          </button>
          <RouterLink to="/packets" class="btn btn-sm btn-ghost">Archive</RouterLink>
        </div>
      </div>
      <div class="max-h-[560px] overflow-y-auto">
        <PacketTable :packets="visiblePackets" compact :flash-seq="paused ? 0 : flashSeq" @select="selected = $event" />
      </div>
    </section>

    <PacketDrawer :packet="selected" @close="selected = null" />
  </div>
</template>
