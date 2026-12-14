<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ArrowDownToLine, Pause, Play, Search } from '@lucide/vue'
import type { LogLevel, LogLine } from '@/api/types'
import { live, logs, refreshLogs } from '@/store/live'
import { clock } from '@/lib/format'

const LEVELS: LogLevel[] = ['debug', 'info', 'warn', 'error']
const enabled = ref<Record<LogLevel, boolean>>({ debug: false, info: true, warn: true, error: true })
const q = ref('')
const sourceFilter = ref('all')
const paused = ref(false)
const frozen = ref<LogLine[]>([])
const follow = ref(true)
const box = ref<HTMLElement | null>(null)

const sourceName = (s: string) => (s === 'meshdeck' ? 'MeshDeck' : (live.devices.find((d) => d.id === s)?.name ?? s))
const sources = computed(() => [...new Set(logs.value.map((l) => l.source))])
const src = computed(() => (paused.value ? frozen.value : logs.value))
const counts = computed(() => {
  const c: Record<LogLevel, number> = { debug: 0, info: 0, warn: 0, error: 0 }
  for (const l of src.value) c[l.level]++
  return c
})
const shown = computed(() => {
  const term = q.value.trim().toLowerCase()
  return src.value
    .filter((l) => enabled.value[l.level] && (sourceFilter.value === 'all' || l.source === sourceFilter.value) && (!term || l.message.toLowerCase().includes(term)))
    .slice(-1000)
})
function togglePause() {
  paused.value = !paused.value
  if (paused.value) frozen.value = [...logs.value]
}
async function toEnd() {
  await nextTick()
  if (box.value) box.value.scrollTop = box.value.scrollHeight
}
function onScroll() {
  const el = box.value
  if (el) follow.value = el.scrollHeight - el.scrollTop - el.clientHeight < 40
}
watch(shown, () => follow.value && toEnd())
onMounted(async () => {
  if (!logs.value.length) await refreshLogs().catch(() => {})
  toEnd()
})
onBeforeUnmount(() => (paused.value = false))
const levelCls: Record<LogLevel, string> = { debug: 'text-ink-3', info: 'text-info', warn: 'text-warn', error: 'text-bad' }
</script>

<template>
  <div>
    <div class="page-head">
      <div>
        <h2 class="page-title">Logs</h2>
        <p class="page-sub">MeshDeck's own log and the log lines connected devices send</p>
      </div>
      <div class="flex gap-2">
        <button type="button" class="btn btn-sm" @click="togglePause"><Play v-if="paused" class="size-3.5" /><Pause v-else class="size-3.5" />{{ paused ? 'Resume' : 'Pause' }}</button>
        <button type="button" class="btn btn-sm" @click="follow = true; toEnd()"><ArrowDownToLine class="size-3.5" />Latest</button>
      </div>
    </div>
    <div class="mb-3 flex flex-wrap items-center gap-2">
      <div class="relative w-full sm:w-72">
        <Search class="pointer-events-none absolute left-3 top-2.5 size-4 text-ink-3" />
        <input v-model="q" aria-label="Search logs" class="input pl-9" placeholder="Search" />
      </div>
      <div class="seg">
        <button v-for="l in LEVELS" :key="l" type="button" :aria-pressed="enabled[l]" @click="enabled[l] = !enabled[l]">{{ l }} <span class="tabular-nums text-ink-3">{{ counts[l] }}</span></button>
      </div>
      <select v-model="sourceFilter" class="input w-auto" aria-label="Source">
        <option value="all">All sources</option>
        <option v-for="s in sources" :key="s" :value="s">{{ sourceName(s) }}</option>
      </select>
    </div>
    <section class="card overflow-hidden">
      <div ref="box" class="mono scroll-thin h-[calc(100dvh-16rem)] min-h-[360px] overflow-auto p-3 text-[12px] leading-relaxed" @scroll="onScroll">
        <div v-for="l in shown" :key="l.seq" class="flex gap-3 whitespace-pre-wrap break-all">
          <span class="shrink-0 text-ink-3">{{ clock(l.time) }}</span>
          <span :class="['w-10 shrink-0 uppercase', levelCls[l.level]]">{{ l.level }}</span>
          <span class="w-28 shrink-0 truncate text-ink-3" :title="sourceName(l.source)">{{ sourceName(l.source) }}</span>
          <span class="min-w-0">{{ l.message }}</span>
        </div>
        <div v-if="!shown.length" class="empty">No log lines.</div>
      </div>
    </section>
  </div>
</template>
