<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { useRouter } from 'vue-router'
import { BatteryMedium, CircleAlert, EyeOff, IdCard, Lock, MapPin, MessagesSquare, Route as RouteIcon, Star, Thermometer, Trash } from '@lucide/vue'
import { api, dev, enc } from '@/api/client'
import type { TracerouteEvent } from '@/api/types'
import Drawer from '@/components/ui/Drawer.vue'
import NodeAvatar from '@/components/ui/NodeAvatar.vue'
import CopyButton from '@/components/ui/CopyButton.vue'
import Spinner from '@/components/ui/Spinner.vue'
import { current, live, nodeLabel, on } from '@/store/live'
import { confirmDialog } from '@/composables/confirm'
import { toast, toastError } from '@/composables/toast'
import { now } from '@/composables/now'
import { dateTime, hwLabel, num, relTime, roleLabel, snrClass, uptime } from '@/lib/format'

const props = defineProps<{ nodeId: string | null }>()
const emit = defineEmits<{ close: [] }>()
const router = useRouter()

const node = computed(() => (props.nodeId ? live.nodes[props.nodeId] : undefined))
const traces = ref<TracerouteEvent[]>([])
const pending = ref(false)
const busy = ref('')
let timeout: number | undefined

watch(
  () => props.nodeId,
  () => {
    traces.value = []
    pending.value = false
    clearTimeout(timeout)
  },
)

const off = on('traceroute', (t) => {
  if (t.target !== props.nodeId) return
  pending.value = false
  clearTimeout(timeout)
  traces.value = [t, ...traces.value].slice(0, 5)
})
onBeforeUnmount(() => {
  off()
  clearTimeout(timeout)
})

const devId = computed(() => current.value?.id ?? '')
const online = computed(() => !!current.value?.connected)

async function traceroute() {
  if (!node.value) return
  pending.value = true
  try {
    await api.post(dev(devId.value, '/request'), { kind: 'traceroute', to: node.value.node_id, channel: node.value.channel })
    const target = node.value.node_id
    timeout = window.setTimeout(() => {
      if (!pending.value) return
      pending.value = false
      traces.value = [{ device: devId.value, target, request_id: 0, route: [], snr_towards: [], route_back: [], snr_back: [], error: 'no response within 90 s', time: Date.now() }, ...traces.value]
    }, 90_000)
  } catch (e) {
    pending.value = false
    toastError(e)
  }
}

async function request(kind: 'position' | 'nodeinfo' | 'telemetry', label: string) {
  if (!node.value) return
  busy.value = kind
  try {
    await api.post(dev(devId.value, '/request'), { kind, to: node.value.node_id, channel: node.value.channel })
    toast(`${label} requested from ${node.value.short_name}`)
  } catch (e) {
    toastError(e)
  } finally {
    busy.value = ''
  }
}

async function nodeAction(action: string, done: string) {
  const n = node.value
  if (!n) return
  if (action === 'remove') {
    const ok = await confirmDialog({ title: `Remove ${n.long_name}?`, body: 'The node is deleted from the device\'s node database. It comes back the next time it is heard.', confirm: 'Remove node', danger: true })
    if (!ok) return
  }
  busy.value = action
  try {
    await api.post(dev(devId.value, `/nodes/${enc(n.node_id)}/action`), { action })
    toast(done)
    if (action === 'remove') emit('close')
  } catch (e) {
    toastError(e)
  } finally {
    busy.value = ''
  }
}

function dm() {
  if (!node.value) return
  router.push({ name: 'chat', params: { conversation: `dm:${node.value.node_id}` } })
}

function hopChain(t: TracerouteEvent, back = false) {
  const me = current.value?.node?.node_id ?? ''
  const route = (back ? t.route_back : t.route) ?? []
  const snr = (back ? t.snr_back : t.snr_towards) ?? []
  const ends = back ? [t.target, me] : [me, t.target]
  const ids = [ends[0]!, ...route, ends[1]!]
  return ids.map((id, i) => ({ id, label: nodeLabel(id), snr: i === 0 ? null : (snr[i - 1] ?? null) }))
}
</script>

<template>
  <Drawer :open="!!node" @close="emit('close')">
    <template #header>
      <div v-if="node" class="flex items-center gap-3">
        <NodeAvatar :id="node.node_id" :short="node.short_name" size="lg" :local="node.local" />
        <div class="min-w-0">
          <h2 class="truncate text-[15px] font-semibold tracking-tight">{{ node.long_name }}</h2>
          <div class="flex flex-wrap items-center gap-1 text-[13px] text-ink-3">
            <span class="mono">{{ node.node_id }}</span><CopyButton :text="node.node_id" label="Node id" />
            <span v-if="node.local" class="chip bg-brand/14 text-brand">this device</span>
            <span v-if="node.favorite" class="chip bg-s4/14 text-s4">favourite</span>
            <span v-if="node.ignored" class="chip bg-ink-3/14 text-ink-3">ignored</span>
            <span v-if="node.via_mqtt" class="chip bg-ink-3/14 text-ink-3">MQTT</span>
            <span v-if="node.is_licensed" class="chip bg-info/12 text-info">licensed</span>
          </div>
        </div>
      </div>
    </template>

    <div v-if="node" class="space-y-6">
      <div class="grid grid-cols-3 gap-2">
        <div class="rounded-xl border border-line-soft bg-raised px-3 py-2">
          <div class="text-2xs text-ink-3">SNR</div>
          <div :class="['text-base font-semibold tabular-nums', snrClass(node.snr)]">{{ node.snr?.toFixed(1) ?? '—' }}<span class="text-xs font-normal text-ink-3"> dB</span></div>
        </div>
        <div class="rounded-xl border border-line-soft bg-raised px-3 py-2">
          <div class="text-2xs text-ink-3">RSSI</div>
          <div class="text-base font-semibold tabular-nums">{{ node.rssi ?? '—' }}<span class="text-xs font-normal text-ink-3"> dBm</span></div>
        </div>
        <div class="rounded-xl border border-line-soft bg-raised px-3 py-2">
          <div class="text-2xs text-ink-3">Hops away</div>
          <div class="text-base font-semibold tabular-nums">{{ node.hops_away ?? '—' }}</div>
        </div>
      </div>

      <dl class="kv">
        <dt>Last heard</dt>
        <dd :title="node.last_heard ? dateTime(node.last_heard * 1000) : ''">{{ node.local ? 'this device' : node.last_heard ? relTime(node.last_heard * 1000, now) : 'never' }}</dd>
        <dt>Role</dt>
        <dd>{{ roleLabel(node.role) }}</dd>
        <dt>Hardware</dt>
        <dd>{{ hwLabel(node.hw_model) }}</dd>
        <dt>Public key</dt>
        <dd>
          <span v-if="node.has_public_key" class="inline-flex items-center gap-1 text-ok"><Lock class="size-3.5" />known, DMs are end-to-end encrypted</span>
          <span v-else class="text-ink-3">not yet received</span>
        </dd>
        <template v-if="node.position">
          <dt>Position</dt>
          <dd>
            <a
              class="inline-flex items-center gap-1 text-brand hover:underline"
              :href="`https://www.openstreetmap.org/?mlat=${node.position.lat}&mlon=${node.position.lon}#map=14/${node.position.lat}/${node.position.lon}`"
              target="_blank"
              rel="noopener"
            ><MapPin class="size-3.5" />{{ node.position.lat.toFixed(5) }}, {{ node.position.lon.toFixed(5) }}</a>
            <span class="text-ink-3"> · {{ node.position.alt }} m<template v-if="node.position.time"> · {{ relTime(node.position.time * 1000, now) }}</template></span>
          </dd>
        </template>
        <template v-if="node.telemetry">
          <dt>Device</dt>
          <dd class="tabular-nums">
            <span class="inline-flex items-center gap-1"><BatteryMedium class="size-3.5 text-ink-3" />{{ node.telemetry.battery == null ? '—' : node.telemetry.battery > 100 ? 'powered' : `${node.telemetry.battery}%` }}</span>
            <template v-if="node.telemetry.voltage != null"> · {{ num(node.telemetry.voltage, 2) }} V</template>
            <template v-if="node.telemetry.uptime_s"> · up {{ uptime(node.telemetry.uptime_s) }}</template>
          </dd>
          <dt>Channel util</dt>
          <dd class="tabular-nums">{{ num(node.telemetry.channel_util, 1) }}% · air TX {{ num(node.telemetry.air_util_tx, 2) }}%</dd>
        </template>
        <template v-if="node.environment">
          <dt>Environment</dt>
          <dd class="tabular-nums">
            <Thermometer class="mr-1 inline size-3.5 text-ink-3" />
            <template v-if="node.environment.temperature != null">{{ num(node.environment.temperature, 1) }} °C</template>
            <template v-if="node.environment.humidity != null"> · {{ num(node.environment.humidity, 0) }}% RH</template>
            <template v-if="node.environment.pressure != null"> · {{ num(node.environment.pressure, 0) }} hPa</template>
          </dd>
        </template>
      </dl>

      <section v-if="!node.local" class="rounded-xl border border-line-soft p-3.5">
        <h3 class="eyebrow mb-2">Actions</h3>
        <div class="flex flex-wrap gap-2">
          <button type="button" class="btn btn-sm" @click="dm"><MessagesSquare class="size-3.5" />Message</button>
          <button type="button" class="btn btn-sm" :disabled="pending || !online" @click="traceroute"><Spinner v-if="pending" /><RouteIcon v-else class="size-3.5" />Traceroute</button>
          <button type="button" class="btn btn-sm" :disabled="!!busy || !online" @click="request('position', 'Position')"><Spinner v-if="busy === 'position'" /><MapPin v-else class="size-3.5" />Request position</button>
          <button type="button" class="btn btn-sm" :disabled="!!busy || !online" @click="request('nodeinfo', 'User info')"><Spinner v-if="busy === 'nodeinfo'" /><IdCard v-else class="size-3.5" />Exchange user info</button>
        </div>
        <div class="mt-2 flex flex-wrap gap-2">
          <button type="button" class="btn btn-sm btn-ghost" :disabled="!!busy || !online" @click="nodeAction(node.favorite ? 'unfavorite' : 'favorite', node.favorite ? 'Removed from favourites' : 'Added to favourites')">
            <Star :class="['size-3.5', node.favorite ? 'fill-s4 text-s4' : '']" />{{ node.favorite ? 'Unfavourite' : 'Favourite' }}
          </button>
          <button type="button" class="btn btn-sm btn-ghost" :disabled="!!busy || !online" @click="nodeAction(node.ignored ? 'unignore' : 'ignore', node.ignored ? 'No longer ignored' : 'Node ignored')">
            <EyeOff class="size-3.5" />{{ node.ignored ? 'Unignore' : 'Ignore' }}
          </button>
          <button type="button" class="btn btn-sm btn-ghost ml-auto hover:!text-bad" :disabled="!!busy || !online" @click="nodeAction('remove', 'Node removed')"><Trash class="size-3.5" />Remove</button>
        </div>

        <div v-if="pending" class="mt-3 flex items-center gap-2 text-xs text-ink-3"><Spinner />Waiting for the route reply…</div>
        <div v-for="t in traces" :key="t.time" class="mt-3 rounded-lg bg-raised p-3">
          <div class="mb-2 flex items-center justify-between text-2xs text-ink-3"><span>traceroute</span><span>{{ relTime(t.time, now) }}</span></div>
          <div v-if="t.error" class="flex items-center gap-1.5 text-[13px] text-bad"><CircleAlert class="size-4" />{{ t.error }}</div>
          <template v-else>
            <div v-for="dir in ['towards', 'back'] as const" :key="dir" class="mb-1.5 last:mb-0">
              <div class="mb-1 text-2xs font-medium text-ink-3">{{ dir === 'towards' ? 'Route there' : 'Route back' }}</div>
              <div class="flex flex-wrap items-center gap-y-1">
                <template v-for="(h, i) in hopChain(t, dir === 'back')" :key="i">
                  <span v-if="i" class="flex items-center px-1 text-2xs text-ink-3">
                    <span class="mx-0.5 h-px w-3 bg-line" /><span :class="snrClass(h.snr)">{{ h.snr?.toFixed(1) ?? '?' }}</span><span class="mx-0.5 h-px w-3 bg-line" />
                  </span>
                  <span :class="['chip h-6 text-xs', h.label.local ? 'bg-brand/14 text-brand' : 'bg-surface-solid text-ink']" :title="h.label.long">{{ h.label.short }}</span>
                </template>
              </div>
            </div>
          </template>
        </div>
      </section>
    </div>
  </Drawer>
</template>
