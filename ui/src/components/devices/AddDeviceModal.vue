<script setup lang="ts">
import { ref, watch } from 'vue'
import { api } from '@/api/client'
import type { DeviceStatus } from '@/api/types'
import Modal from '@/components/ui/Modal.vue'
import Spinner from '@/components/ui/Spinner.vue'
import { refreshDevices, selectDevice } from '@/store/live'
import { toast } from '@/composables/toast'

const props = defineProps<{ open: boolean; edit?: DeviceStatus | null }>()
const emit = defineEmits<{ close: [] }>()

const name = ref('')
const address = ref('')
const busy = ref(false)
const error = ref('')

watch(
  () => props.open,
  (o) => {
    if (!o) return
    name.value = props.edit?.name ?? ''
    address.value = props.edit?.address ?? ''
    error.value = ''
  },
)

async function save() {
  if (!address.value.trim()) {
    error.value = 'Enter the device address'
    return
  }
  busy.value = true
  error.value = ''
  try {
    if (props.edit) {
      await api.patch(`/devices/${encodeURIComponent(props.edit.id)}`, { name: name.value, address: address.value })
      toast('Device saved')
    } else {
      const d = await api.post<DeviceStatus>('/devices', { name: name.value, address: address.value })
      selectDevice(d.id)
      toast(`Connecting to ${d.address}…`)
    }
    await refreshDevices()
    emit('close')
  } catch (e) {
    error.value = e instanceof Error ? e.message : String(e)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <Modal :open="open" :title="edit ? 'Edit device' : 'Add a network device'" subtitle="A Meshtastic node reachable over WiFi or Ethernet (TCP API, port 4403)" @close="emit('close')">
    <form class="space-y-4" @submit.prevent="save">
      <div>
        <label class="label" for="dev-address">Address</label>
        <input id="dev-address" v-model="address" class="input mono" placeholder="192.168.1.50 or meshtastic.local:4403" autocomplete="off" autofocus />
        <p class="hint">Host name or IP, with <span class="mono">:port</span> if it isn't 4403.</p>
      </div>
      <div>
        <label class="label" for="dev-name">Name <span class="font-normal text-ink-3">(optional)</span></label>
        <input id="dev-name" v-model="name" class="input" placeholder="Roof node" maxlength="60" />
      </div>
      <p v-if="error" class="rounded-lg bg-bad/10 px-3 py-2 text-xs text-bad">{{ error }}</p>
      <div class="flex justify-end gap-2">
        <button type="button" class="btn btn-ghost" @click="emit('close')">Cancel</button>
        <button type="submit" class="btn btn-primary" :disabled="busy"><Spinner v-if="busy" />{{ edit ? 'Save' : 'Add device' }}</button>
      </div>
    </form>
  </Modal>
</template>
