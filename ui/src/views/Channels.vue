<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { ArrowDownToLine, ArrowUpFromLine, KeyRound, Link2, MapPin, Pencil, VolumeX } from '@lucide/vue'
import { api, dev } from '@/api/client'
import type { ChannelSlot } from '@/api/types'
import { current, on } from '@/store/live'
import Modal from '@/components/ui/Modal.vue'
import QrCode from '@/components/ui/QrCode.vue'
import CopyButton from '@/components/ui/CopyButton.vue'
import Toggle from '@/components/ui/Toggle.vue'
import Spinner from '@/components/ui/Spinner.vue'
import { toast, toastError } from '@/composables/toast'
import { confirmDialog } from '@/composables/confirm'

const d = computed(() => current.value)
const slots = ref<ChannelSlot[]>([])
const loading = ref(false)
const shareAll = ref(true)
const url = ref('')

async function load() {
  if (!d.value?.connected) {
    slots.value = []
    url.value = ''
    return
  }
  const id = d.value.id
  loading.value = !slots.value.length
  try {
    const [s, u] = await Promise.all([api.get<ChannelSlot[]>(dev(id, '/channels')), api.get<{ url: string }>(dev(id, `/channel-url?all=${shareAll.value ? 1 : 0}`))])
    if (d.value?.id !== id) return
    slots.value = s
    url.value = u.url
  } catch (e) {
    toastError(e)
  } finally {
    loading.value = false
  }
}
watch([() => d.value?.id, () => d.value?.connected, shareAll], load, { immediate: true })
const off = on('channels', (e) => e.device === d.value?.id && load())
onBeforeUnmount(off)

const PSK_LABEL: Record<string, string> = { none: 'No encryption', default: 'Default key (public)', simple: 'Simple key', aes128: 'AES-128 private key', aes256: 'AES-256 private key', custom: 'Custom key' }
const PRECISIONS = [
  { v: 0, label: 'Don\'t share position' },
  { v: 32, label: 'Precise' },
  { v: 19, label: '~ 45 m' },
  { v: 17, label: '~ 180 m' },
  { v: 16, label: '~ 360 m' },
  { v: 15, label: '~ 730 m' },
  { v: 14, label: '~ 1.5 km' },
  { v: 13, label: '~ 2.9 km' },
  { v: 12, label: '~ 5.8 km' },
  { v: 11, label: '~ 12 km' },
  { v: 10, label: '~ 23 km' },
]
const precisionLabel = (v: number) => PRECISIONS.find((p) => p.v === v)?.label ?? `${v} bits`

// ------------------------------------------------------------------ editor
const editing = ref<ChannelSlot | null>(null)
const form = ref({ role: 'SECONDARY', name: '', pskMode: 'keep', psk: '', uplink: false, downlink: false, position_precision: 0, muted: false })
const saving = ref(false)

function edit(s: ChannelSlot) {
  editing.value = s
  form.value = {
    role: s.index === 0 ? 'PRIMARY' : s.role === 'DISABLED' ? 'SECONDARY' : s.role,
    name: s.name, pskMode: s.role === 'DISABLED' ? 'random256' : 'keep', psk: s.psk,
    uplink: s.uplink, downlink: s.downlink, position_precision: s.position_precision, muted: s.muted,
  }
}
async function save(disable = false) {
  const s = editing.value
  if (!s || !d.value) return
  if (disable && !(await confirmDialog({ title: `Disable channel ${s.index}?`, body: 'The device stops listening on it and its messages are no longer shown.', confirm: 'Disable', danger: true }))) return
  saving.value = true
  const f = form.value
  const psk = f.pskMode === 'keep' ? s.psk : f.pskMode === 'custom' ? f.psk : f.pskMode
  try {
    await api.put(dev(d.value.id, `/channels/${s.index}`), {
      role: disable ? 'DISABLED' : f.role, name: f.name, psk, uplink: f.uplink, downlink: f.downlink, position_precision: f.position_precision, muted: f.muted,
    })
    toast(disable ? `Channel ${s.index} disabled` : `Channel ${s.index} saved`)
    editing.value = null
  } catch (e) {
    toastError(e)
  } finally {
    saving.value = false
  }
}

// ------------------------------------------------------------------ import
const importing = ref(false)
const importUrl = ref('')
const importReplace = ref(false)
const importBusy = ref(false)
async function doImport() {
  if (!d.value || !importUrl.value.trim()) return
  if (importReplace.value && !(await confirmDialog({ title: 'Replace every channel?', body: 'All channels and the LoRa settings are replaced by the link\'s. The device may reboot.', confirm: 'Replace', danger: true }))) return
  importBusy.value = true
  try {
    await api.post(dev(d.value.id, '/channels/import'), { url: importUrl.value.trim(), replace: importReplace.value })
    toast('Channels imported')
    importing.value = false
    importUrl.value = ''
  } catch (e) {
    toastError(e)
  } finally {
    importBusy.value = false
  }
}
const roleChip: Record<string, string> = { PRIMARY: 'bg-brand/14 text-brand', SECONDARY: 'bg-info/12 text-info', DISABLED: 'bg-ink-3/14 text-ink-3' }
</script>

<template>
  <div>
    <div class="page-head">
      <div>
        <h2 class="page-title">Channels</h2>
        <p class="page-sub">The device's eight channel slots · names, keys and sharing</p>
      </div>
      <button type="button" class="btn" :disabled="!d?.connected" @click="importing = true"><Link2 class="size-4" />Import a channel link</button>
    </div>

    <div v-if="!d?.connected" class="card empty">The device isn't connected, so its channels can't be read.</div>
    <div v-else class="grid gap-4 xl:grid-cols-[minmax(0,1fr)_340px]">
      <section class="card overflow-hidden">
        <div v-if="loading" class="space-y-2 p-4"><div v-for="n in 4" :key="n" class="h-12 animate-pulse rounded-xl bg-sunken" /></div>
        <table v-else class="tbl">
          <thead>
            <tr><th>#</th><th>Channel</th><th>Role</th><th class="max-md:hidden">Encryption</th><th class="max-lg:hidden">Position</th><th class="max-sm:hidden">MQTT</th><th /></tr>
          </thead>
          <tbody>
            <tr v-for="s in slots" :key="s.index" :class="['row-link', s.role === 'DISABLED' ? 'text-ink-3' : '']" @click="edit(s)">
              <td class="tabular-nums text-ink-3">{{ s.index }}</td>
              <td class="font-medium">
                <span v-if="s.role !== 'DISABLED'" class="inline-flex items-center gap-1.5">{{ s.display_name }}<VolumeX v-if="s.muted" class="size-3.5 text-ink-3" aria-label="muted" /></span>
                <span v-else class="font-normal">empty slot</span>
              </td>
              <td><span :class="['chip', roleChip[s.role]]">{{ s.role.toLowerCase() }}</span></td>
              <td class="max-md:hidden"><span v-if="s.role !== 'DISABLED'" :class="['inline-flex items-center gap-1 text-xs', s.psk_kind === 'aes256' || s.psk_kind === 'aes128' ? 'text-ok' : s.psk_kind === 'none' ? 'text-bad' : 'text-ink-2']"><KeyRound class="size-3.5" />{{ PSK_LABEL[s.psk_kind] }}</span></td>
              <td class="text-xs text-ink-2 max-lg:hidden"><span v-if="s.role !== 'DISABLED'" class="inline-flex items-center gap-1"><MapPin class="size-3.5 text-ink-3" />{{ precisionLabel(s.position_precision) }}</span></td>
              <td class="text-xs text-ink-2 max-sm:hidden">
                <template v-if="s.role !== 'DISABLED'">
                  <ArrowUpFromLine v-if="s.uplink" class="inline size-3.5 text-brand" aria-label="uplink" />
                  <ArrowDownToLine v-if="s.downlink" class="ml-1 inline size-3.5 text-brand" aria-label="downlink" />
                  <span v-if="!s.uplink && !s.downlink" class="text-ink-3">off</span>
                </template>
              </td>
              <td class="text-right"><Pencil class="inline size-3.5 text-ink-3" /></td>
            </tr>
          </tbody>
        </table>
      </section>

      <section class="card p-4 sm:p-5">
        <h3 class="card-title">Share</h3>
        <p class="card-sub mt-0.5">Scan with the Meshtastic app, or send the link. It includes the keys and LoRa settings.</p>
        <div class="seg mt-3">
          <button type="button" :aria-pressed="shareAll" @click="shareAll = true">All channels</button>
          <button type="button" :aria-pressed="!shareAll" @click="shareAll = false">Primary only</button>
        </div>
        <div class="mt-4 flex justify-center"><QrCode v-if="url" :value="url" :size="240" /></div>
        <div class="mt-3 flex items-center gap-2 rounded-xl border border-line-soft bg-sunken px-3 py-2">
          <span class="mono min-w-0 flex-1 truncate text-2xs">{{ url }}</span>
          <CopyButton :text="url" label="Channel link" />
        </div>
      </section>
    </div>

    <Modal :open="!!editing" :title="editing ? `Channel ${editing.index}` : ''" :subtitle="editing?.index === 0 ? 'The primary channel also sets the LoRa frequency slot when it has a name' : 'Secondary channels share the primary\'s radio settings'" @close="editing = null">
      <form v-if="editing" class="space-y-4" @submit.prevent="save()">
        <div class="grid gap-3 sm:grid-cols-2">
          <div>
            <label class="label" for="ch-name">Name</label>
            <input id="ch-name" v-model="form.name" class="input" maxlength="11" :placeholder="editing.index === 0 ? 'blank = preset name' : 'e.g. Friends'" />
            <p class="hint">At most 11 characters.</p>
          </div>
          <div>
            <label class="label" for="ch-role">Role</label>
            <select id="ch-role" v-model="form.role" class="input" :disabled="editing.index === 0">
              <option v-if="editing.index === 0" value="PRIMARY">Primary</option>
              <option v-else value="SECONDARY">Secondary</option>
            </select>
          </div>
        </div>
        <div>
          <label class="label" for="ch-psk">Encryption key</label>
          <select id="ch-psk" v-model="form.pskMode" class="input">
            <option v-if="editing.role !== 'DISABLED'" value="keep">Keep the current key ({{ PSK_LABEL[editing.psk_kind] }})</option>
            <option value="random256">Generate a new AES-256 key</option>
            <option value="random128">Generate a new AES-128 key</option>
            <option value="default">Default public key (AQ==)</option>
            <option value="none">No encryption</option>
            <option value="custom">Enter a key (base64)</option>
          </select>
          <input v-if="form.pskMode === 'custom'" v-model="form.psk" class="input mono mt-2" placeholder="base64, 16 or 32 bytes" />
          <p v-if="form.pskMode === 'keep' && editing.psk" class="hint mono break-all">{{ editing.psk }}</p>
        </div>
        <div>
          <label class="label" for="ch-pos">Position sharing on this channel</label>
          <select id="ch-pos" v-model.number="form.position_precision" class="input">
            <option v-for="p in PRECISIONS" :key="p.v" :value="p.v">{{ p.label }}</option>
          </select>
        </div>
        <div class="grid gap-2 rounded-xl border border-line-soft p-3 text-[13px]">
          <label class="flex items-center justify-between gap-3">MQTT uplink <Toggle v-model="form.uplink" label="MQTT uplink" /></label>
          <label class="flex items-center justify-between gap-3">MQTT downlink <Toggle v-model="form.downlink" label="MQTT downlink" /></label>
          <label class="flex items-center justify-between gap-3">Mute notifications <Toggle v-model="form.muted" label="Mute" /></label>
        </div>
        <div class="flex items-center justify-between gap-2">
          <button v-if="editing.index !== 0 && editing.role !== 'DISABLED'" type="button" class="btn btn-danger" :disabled="saving" @click="save(true)">Disable</button>
          <span v-else />
          <div class="flex gap-2">
            <button type="button" class="btn btn-ghost" @click="editing = null">Cancel</button>
            <button type="submit" class="btn btn-primary" :disabled="saving"><Spinner v-if="saving" />{{ editing.role === 'DISABLED' ? 'Add channel' : 'Save' }}</button>
          </div>
        </div>
      </form>
    </Modal>

    <Modal :open="importing" title="Import a channel link" subtitle="A meshtastic.org/e/# link from the app or another node" @close="importing = false">
      <form class="space-y-4" @submit.prevent="doImport">
        <textarea v-model="importUrl" class="input mono" rows="3" placeholder="https://meshtastic.org/e/#…" />
        <div class="seg">
          <button type="button" :aria-pressed="!importReplace" @click="importReplace = false">Add to free slots</button>
          <button type="button" :aria-pressed="importReplace" @click="importReplace = true">Replace all</button>
        </div>
        <p class="hint">{{ importReplace ? 'Every channel and the LoRa settings become the link\'s.' : 'The link\'s channels are added as secondary channels; the radio settings stay as they are.' }}</p>
        <div class="flex justify-end gap-2">
          <button type="button" class="btn btn-ghost" @click="importing = false">Cancel</button>
          <button type="submit" class="btn btn-primary" :disabled="importBusy || !importUrl.trim()"><Spinner v-if="importBusy" />Import</button>
        </div>
      </form>
    </Modal>
  </div>
</template>
