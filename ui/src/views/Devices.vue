<script setup lang="ts">
import { ref } from 'vue'
import { useRouter } from 'vue-router'
import { MessagesSquare, Pencil, Plus, RefreshCw, Settings2, Trash } from '@lucide/vue'
import { api, dev } from '@/api/client'
import type { DeviceStatus } from '@/api/types'
import AddDeviceModal from '@/components/devices/AddDeviceModal.vue'
import NodeAvatar from '@/components/ui/NodeAvatar.vue'
import Toggle from '@/components/ui/Toggle.vue'
import { current, live, refreshDevices, selectDevice } from '@/store/live'
import { confirmDialog } from '@/composables/confirm'
import { toast, toastError } from '@/composables/toast'
import { now } from '@/composables/now'
import { hwLabel, num, relTime, roleLabel, uptime } from '@/lib/format'

const router = useRouter()
const adding = ref(false)
const editing = ref<DeviceStatus | null>(null)

async function setEnabled(d: DeviceStatus, on: boolean) {
  try {
    await api.patch(dev(d.id), { enabled: on })
    await refreshDevices()
    toast(on ? `${d.name} enabled` : `${d.name} disconnected and disabled`)
  } catch (e) {
    toastError(e)
  }
}
async function reconnect(d: DeviceStatus) {
  try {
    await api.post(dev(d.id, '/reconnect'))
    toast('Reconnecting…')
  } catch (e) {
    toastError(e)
  }
}
async function remove(d: DeviceStatus) {
  const ok = await confirmDialog({
    title: `Remove ${d.name}?`,
    body: 'MeshDeck disconnects and deletes the chat history, packets and statistics it recorded for this device. The device itself is not changed.',
    confirm: 'Remove device',
    danger: true,
  })
  if (!ok) return
  try {
    await api.del(dev(d.id))
    await refreshDevices()
    toast(`${d.name} removed`)
  } catch (e) {
    toastError(e)
  }
}
function open(d: DeviceStatus, name: string) {
  selectDevice(d.id)
  router.push({ name })
}
const stateChip: Record<string, string> = {
  connected: 'bg-ok/14 text-ok',
  connecting: 'bg-warn/14 text-warn',
  disconnected: 'bg-bad/12 text-bad',
  disabled: 'bg-ink-3/14 text-ink-3',
}
</script>

<template>
  <div>
    <div class="page-head">
      <div>
        <h2 class="page-title">Devices</h2>
        <p class="page-sub">Meshtastic nodes MeshDeck keeps a TCP connection to · {{ live.devices.filter((d) => d.connected).length }} of {{ live.devices.length }} connected</p>
      </div>
      <button type="button" class="btn btn-primary" @click="adding = true"><Plus class="size-4" />Add device</button>
    </div>

    <div class="grid gap-4 xl:grid-cols-2">
      <section v-for="d in live.devices" :key="d.id" :class="['card p-4 sm:p-5', current?.id === d.id ? 'ring-2 ring-brand/30' : '']">
        <div class="flex items-start gap-3">
          <NodeAvatar :id="d.node?.node_id ?? d.id" :short="d.node?.short_name ?? '?'" size="lg" />
          <div class="min-w-0 flex-1">
            <div class="flex flex-wrap items-center gap-2">
              <h3 class="truncate text-[15px] font-semibold tracking-tight">{{ d.node?.long_name ?? d.name }}</h3>
              <span :class="['chip', stateChip[d.state]]">{{ d.state }}</span>
              <span v-if="current?.id === d.id" class="chip bg-brand/14 text-brand">shown</span>
            </div>
            <div class="mono mt-0.5 truncate text-xs text-ink-3">{{ d.address }}<template v-if="d.node"> · {{ d.node.node_id }}</template></div>
            <div v-if="d.name !== (d.node?.long_name ?? d.name)" class="text-xs text-ink-3">saved as “{{ d.name }}”</div>
          </div>
          <Toggle :model-value="d.enabled" label="Enabled" @update:model-value="setEnabled(d, $event)" />
        </div>

        <p v-if="d.error && !d.connected" class="mt-3 rounded-lg bg-bad/10 px-3 py-2 text-xs text-bad">{{ d.error }}</p>

        <dl v-if="d.node" class="kv mt-4">
          <dt>Hardware</dt>
          <dd>{{ hwLabel(d.node.hw_model) }} · firmware {{ d.node.firmware || '—' }}</dd>
          <dt>Role</dt>
          <dd>{{ roleLabel(d.node.role) }}</dd>
          <template v-if="d.lora">
            <dt>Radio</dt>
            <dd>{{ d.lora.region }} · {{ d.lora.preset_name }} · {{ d.lora.frequency_mhz.toFixed(3) }} MHz</dd>
          </template>
          <dt>Mesh</dt>
          <dd>{{ d.online }} of {{ d.nodes }} nodes heard in 2 h<template v-if="d.stats?.channel_util != null"> · channel util {{ num(d.stats.channel_util, 1) }}%</template></dd>
          <dt>Connection</dt>
          <dd>{{ d.state }} {{ relTime(d.since, now) }}<template v-if="d.reconnects"> · {{ d.reconnects }} reconnects</template><template v-if="d.stats?.uptime_s"> · device up {{ uptime(d.stats.uptime_s) }}</template></dd>
        </dl>
        <p v-else-if="d.state === 'connecting'" class="mt-4 text-xs text-ink-3">Waiting for the device to send its configuration… a node with a large node database can take a minute.</p>

        <div class="mt-4 flex flex-wrap gap-2 border-t border-line-soft pt-3">
          <button type="button" class="btn btn-sm" @click="open(d, 'chat')"><MessagesSquare class="size-3.5" />Chat<span v-if="d.unread" class="badge">{{ d.unread }}</span></button>
          <button type="button" class="btn btn-sm" :disabled="!d.connected" @click="open(d, 'config')"><Settings2 class="size-3.5" />Configure</button>
          <button type="button" class="btn btn-sm" :disabled="!d.enabled" @click="reconnect(d)"><RefreshCw class="size-3.5" />Reconnect</button>
          <button type="button" class="btn btn-sm btn-ghost" @click="editing = d"><Pencil class="size-3.5" />Edit</button>
          <button type="button" class="btn btn-sm btn-ghost ml-auto hover:!text-bad" @click="remove(d)"><Trash class="size-3.5" />Remove</button>
        </div>
      </section>

      <button
        type="button"
        class="card flex min-h-48 flex-col items-center justify-center gap-2 border-dashed p-6 text-[13px] text-ink-3 transition-colors hover:text-ink"
        @click="adding = true"
      >
        <Plus class="size-6" />Add a network device
        <span class="text-xs">host or IP, port 4403 by default</span>
      </button>
    </div>

    <AddDeviceModal :open="adding" @close="adding = false" />
    <AddDeviceModal :open="!!editing" :edit="editing" @close="editing = null" />
  </div>
</template>
