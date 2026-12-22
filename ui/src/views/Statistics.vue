<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { api, dev } from '@/api/client'
import type { Stats } from '@/api/types'
import { current, nodeLabel } from '@/store/live'
import StackedBars from '@/components/charts/StackedBars.vue'
import TimeChart from '@/components/charts/TimeChart.vue'
import HBars from '@/components/charts/HBars.vue'
import NodeAvatar from '@/components/ui/NodeAvatar.vue'
import { portLabel } from '@/lib/format'

type Win = '1h' | '24h' | '7d'
const win = ref<Win>('24h')
const stats = ref<Stats | null>(null)
const d = computed(() => current.value)

async function load() {
  const id = d.value?.id
  if (!id) return
  try {
    const w = win.value
    const s = await api.get<Stats>(dev(id, `/stats?window=${w}`))
    if (d.value?.id === id && win.value === w) stats.value = s
  } catch {
    /* keep */
  }
}
let timer: number | undefined
onMounted(() => {
  load()
  timer = window.setInterval(load, 60_000)
})
onBeforeUnmount(() => clearInterval(timer))
watch(win, load)
watch(() => d.value?.id, () => {
  stats.value = null
  load()
})

// Fill empty buckets so the bars are evenly spaced in time.
const buckets = computed(() => {
  const s = stats.value
  if (!s) return null
  const step = s.step_s * 1000
  const end = Math.floor(Date.now() / step) * step
  const start = end - s.window_s * 1000 + step
  const by = new Map(s.buckets.map((b) => [b.time, b]))
  const times: number[] = []
  const rx: number[] = []
  const tx: number[] = []
  for (let t = start; t <= end; t += step) {
    times.push(t)
    rx.push(by.get(t)?.rx ?? 0)
    tx.push(by.get(t)?.tx ?? 0)
  }
  return { times, series: [{ name: 'Received', color: 'var(--s1)', values: rx }, { name: 'Sent', color: 'var(--s3)', values: tx }] }
})
const totals = computed(() => (stats.value?.buckets ?? []).reduce((a, b) => ({ rx: a.rx + b.rx, tx: a.tx + b.tx }), { rx: 0, tx: 0 }))

function series<K extends keyof Stats['samples'][number]>(key: K) {
  return computed(() => (stats.value?.samples ?? []).filter((s) => s[key] != null))
}
const util = series('channel_util')
const noise = series('noise_floor')
const online = series('online_nodes')
const battery = series('battery')

const utilChart = computed(() =>
  util.value.length > 1
    ? { times: util.value.map((s) => s.time), series: [
        { name: 'Channel util', color: 'var(--s1)', values: util.value.map((s) => s.channel_util ?? 0) },
        { name: 'Air util TX', color: 'var(--s3)', values: util.value.map((s) => s.air_util_tx ?? 0), area: true },
      ] }
    : null,
)
const noiseChart = computed(() => (noise.value.length > 1 ? { times: noise.value.map((s) => s.time), series: [{ name: 'Noise floor', color: 'var(--info)', values: noise.value.map((s) => s.noise_floor ?? 0) }] } : null))
const onlineChart = computed(() =>
  online.value.length > 1
    ? { times: online.value.map((s) => s.time), series: [{ name: 'Online', color: 'var(--s7)', values: online.value.map((s) => s.online_nodes ?? 0), area: true }, { name: 'Known', color: 'var(--ink-3)', values: online.value.map((s) => s.total_nodes ?? 0) }] }
    : null,
)
const batteryChart = computed(() => (battery.value.length > 1 ? { times: battery.value.map((s) => s.time), series: [{ name: 'Battery', color: 'var(--s4)', values: battery.value.map((s) => Math.min(100, s.battery ?? 0)), area: true }] } : null))
const portRows = computed(() => [...(stats.value?.ports ?? [])].sort((a, b) => b.rx + b.tx - (a.rx + a.tx)).map((p) => ({ label: portLabel(p.port), values: [p.rx, p.tx] })))
const noiseRange = computed(() => {
  const v = noise.value.map((s) => s.noise_floor ?? 0)
  return v.length ? { min: Math.min(...v) - 3, max: Math.max(...v) + 3 } : { min: -130, max: -90 }
})
</script>

<template>
  <div>
    <div class="page-head">
      <div>
        <h2 class="page-title">Statistics</h2>
        <p class="page-sub">{{ totals.rx.toLocaleString() }} packets received and {{ totals.tx.toLocaleString() }} sent in the window</p>
      </div>
      <fieldset class="seg">
        <legend class="sr-only">Window</legend>
        <button v-for="w in (['1h', '24h', '7d'] as const)" :key="w" type="button" :aria-pressed="win === w" @click="win = w">{{ w }}</button>
      </fieldset>
    </div>

    <section class="card mb-4">
      <div class="card-head"><div><h3 class="card-title">Packets over time</h3><p class="card-sub">Per {{ stats ? Math.round(stats.step_s / 60) : '' }} minutes, as passed to MeshDeck</p></div></div>
      <div class="px-2 pb-3 sm:px-3">
        <StackedBars v-if="buckets" :times="buckets.times" :series="buckets.series" :height="220" />
        <div v-else class="mx-3 h-[220px] animate-pulse rounded-xl bg-sunken" />
      </div>
    </section>

    <div class="mb-4 grid gap-4 xl:grid-cols-2">
      <section class="card">
        <div class="card-head"><div><h3 class="card-title">Channel &amp; air utilisation</h3><p class="card-sub">Reported by the device itself</p></div></div>
        <div class="px-2 pb-3 sm:px-3">
          <TimeChart v-if="utilChart" :times="utilChart.times" :series="utilChart.series" :height="200" :format="(v: number) => `${v.toFixed(0)}%`" />
          <div v-else class="empty h-[200px]">No samples in this window yet.</div>
        </div>
      </section>
      <section class="card">
        <div class="card-head"><div><h3 class="card-title">Noise floor</h3><p class="card-sub">dBm · lower is quieter</p></div></div>
        <div class="px-2 pb-3 sm:px-3">
          <TimeChart v-if="noiseChart" :times="noiseChart.times" :series="noiseChart.series" :height="200" :y-min="noiseRange.min" :y-max="noiseRange.max" :format="(v: number) => v.toFixed(0)" />
          <div v-else class="empty h-[200px]">The device hasn't reported a noise floor (firmware 2.7 or newer does).</div>
        </div>
      </section>
      <section class="card">
        <div class="card-head"><div><h3 class="card-title">Nodes online</h3><p class="card-sub">Heard recently vs. in the node database</p></div></div>
        <div class="px-2 pb-3 sm:px-3">
          <TimeChart v-if="onlineChart" :times="onlineChart.times" :series="onlineChart.series" :height="200" :format="(v: number) => v.toFixed(0)" />
          <div v-else class="empty h-[200px]">No samples in this window yet.</div>
        </div>
      </section>
      <section class="card">
        <div class="card-head"><div><h3 class="card-title">Battery</h3><p class="card-sub">This device</p></div></div>
        <div class="px-2 pb-3 sm:px-3">
          <TimeChart v-if="batteryChart" :times="batteryChart.times" :series="batteryChart.series" :height="200" :y-min="0" :y-max="100" :format="(v: number) => `${v.toFixed(0)}%`" />
          <div v-else class="empty h-[200px]">No battery readings (mains-powered, or none reported yet).</div>
        </div>
      </section>
    </div>

    <div class="grid gap-4 xl:grid-cols-2">
      <section class="card">
        <div class="card-head"><h3 class="card-title">Most heard nodes</h3><span class="text-2xs text-ink-3">{{ win }}</span></div>
        <ul class="px-4 pb-4 sm:px-5">
          <li v-for="t in stats?.top_senders ?? []" :key="t.from" class="flex items-center gap-3 border-b border-line-soft py-2 last:border-0">
            <NodeAvatar :id="t.from" :short="nodeLabel(t.from).short" size="sm" :local="nodeLabel(t.from).local" />
            <span class="min-w-0 flex-1 truncate text-[13px]">{{ nodeLabel(t.from).long }}</span>
            <span class="tabular-nums text-[13px] font-medium">{{ t.count.toLocaleString() }}</span>
          </li>
          <li v-if="!stats?.top_senders.length" class="empty">Nothing heard in this window.</li>
        </ul>
      </section>
      <section class="card">
        <div class="card-head"><h3 class="card-title">Packets by port</h3><span class="text-2xs text-ink-3">{{ win }}</span></div>
        <div class="px-4 pb-4 sm:px-5">
          <HBars v-if="portRows.length" :rows="portRows" :series="[{ name: 'RX', color: 'var(--s1)' }, { name: 'TX', color: 'var(--s3)' }]" />
          <div v-else class="empty">No packets in this window.</div>
        </div>
      </section>
    </div>
  </div>
</template>
