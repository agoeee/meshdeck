<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { Pause, Play, Search } from '@lucide/vue'
import { api, qs } from '@/api/client'
import type { Packet } from '@/api/types'
import { current, on } from '@/store/live'
import PacketTable from '@/components/packets/PacketTable.vue'
import PacketDrawer from '@/components/packets/PacketDrawer.vue'
import Spinner from '@/components/ui/Spinner.vue'
import { nodeLabel } from '@/store/live'
import { toastError } from '@/composables/toast'
import { portLabel } from '@/lib/format'

const PORTS = ['TEXT_MESSAGE', 'POSITION', 'NODEINFO', 'TELEMETRY', 'ROUTING', 'TRACEROUTE', 'NEIGHBORINFO', 'WAYPOINT', 'RANGE_TEST', 'STORE_FORWARD', 'PAXCOUNTER', 'ENCRYPTED']
const port = ref('')
const q = ref('')
const list = ref<Packet[]>([])
const loading = ref(false)
const more = ref(true)
const paused = ref(false)
const selected = ref<Packet | null>(null)
const PAGE = 200

async function load(older = false) {
  const d = current.value
  if (!d) return
  const wanted = port.value
  const left = () => current.value?.id !== d.id || port.value !== wanted
  loading.value = true
  try {
    const before = older ? list.value[list.value.length - 1]?.seq : undefined
    const page = await api.get<Packet[]>(`/packets${qs({ device: d.id, port: port.value, before, limit: PAGE })}`)
    if (left()) return
    list.value = older ? [...list.value, ...page] : page
    more.value = page.length === PAGE
  } catch (e) {
    if (!left()) toastError(e)
  } finally {
    if (!left()) loading.value = false
  }
}
onMounted(() => load())
watch([port, () => current.value?.id], () => load())

const off = on('packet', (p) => {
  if (paused.value || p.device !== current.value?.id) return
  if (port.value && p.port !== port.value) return
  list.value = [p, ...list.value].slice(0, 2000)
})
const offResync = on('resync', () => void load())
onBeforeUnmount(() => {
  off()
  offResync()
})

const shown = computed(() => {
  const term = q.value.trim().toLowerCase()
  if (!term) return list.value
  return list.value.filter(
    (p) =>
      p.summary.toLowerCase().includes(term) ||
      p.from.includes(term) ||
      p.to.includes(term) ||
      nodeLabel(p.from).long.toLowerCase().includes(term) ||
      nodeLabel(p.from).short.toLowerCase().includes(term),
  )
})
</script>

<template>
  <div>
    <div class="page-head">
      <div>
        <h2 class="page-title">Packets</h2>
        <p class="page-sub">Every packet the node passed to MeshDeck, kept for 7 days</p>
      </div>
      <button type="button" class="btn btn-sm" @click="paused = !paused">
        <Play v-if="paused" class="size-3.5" /><Pause v-else class="size-3.5" />{{ paused ? 'Resume live' : 'Pause live' }}
      </button>
    </div>
    <div class="mb-3 flex flex-wrap items-center gap-2">
      <div class="relative w-full sm:w-72">
        <Search class="pointer-events-none absolute left-3 top-2.5 size-4 text-ink-3" />
        <input v-model="q" aria-label="Search packets" class="input pl-9" placeholder="Search node or summary" />
      </div>
      <label class="sr-only" for="pk-port">Port</label>
      <select id="pk-port" v-model="port" class="input w-auto">
        <option value="">All ports</option>
        <option v-for="p in PORTS" :key="p" :value="p">{{ portLabel(p) }}</option>
      </select>
    </div>
    <section class="card overflow-hidden">
      <PacketTable :packets="shown" @select="selected = $event" />
      <div v-if="more && list.length" class="flex justify-center border-t border-line-soft p-3">
        <button type="button" class="btn btn-sm" :disabled="loading" @click="load(true)"><Spinner v-if="loading" />Load older</button>
      </div>
    </section>
    <PacketDrawer :packet="selected" @close="selected = null" />
  </div>
</template>
