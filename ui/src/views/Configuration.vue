<script setup lang="ts">
import { computed, defineAsyncComponent, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { MapPin, Power, PowerOff, RotateCcw, Trash2, TriangleAlert, User } from '@lucide/vue'
import { api, dev } from '@/api/client'
import type { ConfigValues, SchemaSection } from '@/api/types'
import { current } from '@/store/live'
import ConfigField from '@/components/config/ConfigField.vue'
import Spinner from '@/components/ui/Spinner.vue'
import Toggle from '@/components/ui/Toggle.vue'
import { toast, toastError } from '@/composables/toast'
import { confirmDialog } from '@/composables/confirm'
import { REBOOTS, sectionLabel } from '@/lib/config'

const PositionPicker = defineAsyncComponent(() => import('@/components/nodes/PositionPicker.vue'))

const route = useRoute()
const router = useRouter()
const d = computed(() => current.value)

const schema = ref<SchemaSection[]>([])
const values = ref<ConfigValues | null>(null)
const draft = ref<Record<string, unknown>>({})
const loading = ref(false)
const saving = ref(false)

const section = computed(() => (route.params.section as string) || 'user')
function go(s: string) {
  router.replace({ name: 'config', params: { section: s } })
}

let loadedFor = ''
async function load() {
  const id = d.value?.id
  // Saving usually restarts the device: keep what's typed until it's back.
  if (!id || id !== loadedFor) values.value = null
  if (!id || !d.value?.connected) return
  loading.value = !values.value
  try {
    const [s, v] = await Promise.all([schema.value.length ? Promise.resolve(schema.value) : api.get<SchemaSection[]>('/schema'), api.get<ConfigValues>(dev(id, '/config'))])
    if (d.value?.id !== id) return
    const keep = !!values.value && dirty.value
    schema.value = s
    values.value = v
    loadedFor = id
    if (!keep) resetDraft()
  } catch (e) {
    toastError(e)
  } finally {
    loading.value = false
  }
}
watch([() => d.value?.id, () => d.value?.connected], load, { immediate: true })

const groups = computed(() => [
  { label: 'Device', items: [{ key: 'user', label: 'User' }, ...schema.value.filter((s) => s.group === 'config').map((s) => ({ key: s.key, label: sectionLabel(s.key) }))] },
  { label: 'Modules', items: schema.value.filter((s) => s.group === 'module').map((s) => ({ key: s.key, label: sectionLabel(s.key) })) },
  { label: 'Maintenance', items: [{ key: 'actions', label: 'Device actions' }] },
])
const sec = computed(() => schema.value.find((s) => s.key === section.value) ?? null)

function resetDraft() {
  const v = values.value
  if (!v) return
  if (section.value === 'user') draft.value = { ...v.owner }
  else if (sec.value) draft.value = JSON.parse(JSON.stringify((sec.value.group === 'config' ? v.config : v.module)[sec.value.key] ?? {}))
}
watch(section, resetDraft)

const original = computed(() => {
  const v = values.value
  if (!v) return '{}'
  if (section.value === 'user') return JSON.stringify(v.owner)
  if (!sec.value) return '{}'
  return JSON.stringify((sec.value.group === 'config' ? v.config : v.module)[sec.value.key] ?? {})
})
const dirty = computed(() => JSON.stringify(draft.value) !== original.value)

async function save() {
  if (!d.value || !values.value) return
  saving.value = true
  try {
    if (section.value === 'user') {
      await api.put(dev(d.value.id, '/owner'), draft.value)
      values.value.owner = { ...(draft.value as ConfigValues['owner']) }
    } else if (sec.value) {
      await api.put(dev(d.value.id, `/config/${sec.value.group}/${sec.value.key}`), draft.value)
      ;(sec.value.group === 'config' ? values.value.config : values.value.module)[sec.value.key] = JSON.parse(JSON.stringify(draft.value))
    }
    toast(REBOOTS.has(section.value) ? 'Saved · the device may reboot, MeshDeck reconnects by itself' : 'Saved')
  } catch (e) {
    toastError(e)
  } finally {
    saving.value = false
  }
}

// ------------------------------------------------------------------ fixed position
const fixLat = ref(0)
const fixLon = ref(0)
const fixAlt = ref(0)
const fixBusy = ref(false)
async function setFixed(clear = false) {
  if (!d.value) return
  fixBusy.value = true
  try {
    await api.put(dev(d.value.id, '/fixed-position'), clear ? {} : { lat: fixLat.value, lon: fixLon.value, alt: Math.round(fixAlt.value) })
    toast(clear ? 'Fixed position removed' : 'Fixed position set')
  } catch (e) {
    toastError(e)
  } finally {
    fixBusy.value = false
  }
}

// ------------------------------------------------------------------ actions
const ACTIONS = [
  { id: 'reboot', label: 'Reboot', icon: Power, body: 'The device restarts; MeshDeck reconnects when it is back.', danger: false },
  { id: 'shutdown', label: 'Shut down', icon: PowerOff, body: 'The device powers off and stays off until it is switched on again. MeshDeck can\'t wake it.', danger: true },
  { id: 'nodedb_reset', label: 'Reset node database', icon: Trash2, body: 'The device forgets every node it has heard. They come back as they are heard again.', danger: true },
  { id: 'factory_reset_config', label: 'Factory reset settings', icon: RotateCcw, body: 'Every setting returns to its default, including WiFi, so MeshDeck will lose the connection. Keys are kept.', danger: true },
]
async function action(a: (typeof ACTIONS)[number]) {
  if (!d.value) return
  if (!(await confirmDialog({ title: `${a.label}?`, body: a.body, confirm: a.label, danger: a.danger }))) return
  try {
    await api.post(dev(d.value.id, '/action'), { action: a.id })
    toast(`${a.label}: sent`)
  } catch (e) {
    toastError(e)
  }
}
</script>

<template>
  <div>
    <div class="page-head">
      <div>
        <h2 class="page-title">Configuration</h2>
        <p class="page-sub">Settings stored on {{ d?.node?.long_name ?? d?.name }} · saved straight to the device</p>
      </div>
    </div>

    <div v-if="!d?.connected" class="card empty">The device isn't connected, so its settings can't be read.</div>
    <div v-else class="grid gap-4 lg:grid-cols-[220px_minmax(0,1fr)]">
      <nav class="card h-fit p-2 max-lg:flex max-lg:gap-1 max-lg:overflow-x-auto">
        <div v-for="g in groups" :key="g.label" class="lg:mb-2">
          <div class="eyebrow px-2.5 pb-1 pt-1.5 max-lg:hidden">{{ g.label }}</div>
          <div class="max-lg:flex max-lg:gap-1">
            <button
              v-for="it in g.items"
              :key="it.key"
              type="button"
              :class="['flex h-8 w-full items-center rounded-lg px-2.5 text-left text-[13px] whitespace-nowrap transition-colors', section === it.key ? 'bg-brand/12 font-medium text-ink' : 'text-ink-2 hover:bg-sunken hover:text-ink']"
              @click="go(it.key)"
            >{{ it.label }}</button>
          </div>
        </div>
      </nav>

      <section class="card">
        <div v-if="loading && !values" class="space-y-3 p-5"><div v-for="n in 6" :key="n" class="h-10 animate-pulse rounded-xl bg-sunken" /></div>

        <template v-else-if="section === 'actions'">
          <div class="card-head"><div><h3 class="card-title">Device actions</h3><p class="card-sub">Sent to the device as admin commands</p></div></div>
          <div class="grid gap-3 p-4 sm:grid-cols-2 sm:p-5">
            <div v-for="a in ACTIONS" :key="a.id" class="flex flex-col gap-2 rounded-xl border border-line-soft p-3.5">
              <div class="flex items-center gap-2 text-[13px] font-semibold"><component :is="a.icon" :class="['size-4', a.danger ? 'text-bad' : 'text-ink-3']" />{{ a.label }}</div>
              <p class="flex-1 text-xs text-ink-3">{{ a.body }}</p>
              <button type="button" :class="['btn btn-sm self-start', a.danger ? 'btn-danger' : '']" :disabled="a.id === 'shutdown' && !d.node?.can_shutdown" @click="action(a)">{{ a.label }}</button>
            </div>
          </div>
        </template>

        <form v-else-if="values" @submit.prevent="save">
          <div class="card-head">
            <div>
              <h3 class="card-title inline-flex items-center gap-1.5"><User v-if="section === 'user'" class="size-4 text-ink-3" />{{ section === 'user' ? 'User' : sectionLabel(section) }}</h3>
              <p class="card-sub">{{ section === 'user' ? 'How this node is named on the mesh' : sec?.group === 'module' ? 'Module settings' : 'Device settings' }}</p>
            </div>
            <div class="flex items-center gap-2">
              <span v-if="dirty" class="text-xs text-warn">Unsaved changes</span>
              <button type="button" class="btn btn-sm btn-ghost" :disabled="!dirty || saving" @click="resetDraft">Reset</button>
              <button type="submit" class="btn btn-sm btn-primary" :disabled="!dirty || saving"><Spinner v-if="saving" />Save</button>
            </div>
          </div>

          <div v-if="REBOOTS.has(section) && dirty" class="mx-4 mb-2 flex items-center gap-2 rounded-lg bg-warn/10 px-3 py-2 text-xs text-warn sm:mx-5">
            <TriangleAlert class="size-3.5 shrink-0" />Saving reboots the device. Settings that cut its network link will disconnect MeshDeck.
          </div>

          <div v-if="section === 'user'" class="grid gap-x-5 gap-y-3 p-4 sm:grid-cols-2 sm:p-5">
            <div>
              <label class="label" for="own-long">Long name</label>
              <input id="own-long" v-model="draft.long_name" class="input" maxlength="39" />
            </div>
            <div>
              <label class="label" for="own-short">Short name</label>
              <input id="own-short" v-model="draft.short_name" class="input" maxlength="4" />
              <p class="hint">Up to 4 characters, shown on maps and screens.</p>
            </div>
            <label class="flex items-start justify-between gap-3 px-1 py-1">
              <span><span class="block text-[13px] font-medium">Licensed amateur radio operator</span><span class="block text-xs text-ink-3">Sends unencrypted with your call sign as long name.</span></span>
              <Toggle :model-value="!!draft.is_licensed" label="Licensed" @update:model-value="draft.is_licensed = $event" />
            </label>
            <label class="flex items-start justify-between gap-3 px-1 py-1">
              <span><span class="block text-[13px] font-medium">Unmessageable</span><span class="block text-xs text-ink-3">Tell others this node doesn't read messages (e.g. a router).</span></span>
              <Toggle :model-value="!!draft.is_unmessagable" label="Unmessageable" @update:model-value="draft.is_unmessagable = $event" />
            </label>
          </div>

          <div v-else-if="sec" class="grid gap-x-5 gap-y-3 p-4 sm:grid-cols-2 sm:p-5">
            <ConfigField v-for="f in sec.fields" :key="f.name" :field="f" :obj="draft" :section="sec.key" />
          </div>
        </form>

        <div v-if="section === 'position' && values" class="border-t border-line-soft p-4 sm:p-5">
          <h3 class="card-title inline-flex items-center gap-1.5"><MapPin class="size-4 text-ink-3" />Fixed position</h3>
          <p class="card-sub mb-3">For a node without GPS: click the map to place it, then set. Enables “fixed position” on the device.</p>
          <div class="h-72 overflow-hidden rounded-xl border border-line-soft"><PositionPicker v-model:latitude="fixLat" v-model:longitude="fixLon" /></div>
          <div class="mt-3 grid gap-3 sm:grid-cols-4">
            <div><label class="label" for="fx-lat">Latitude</label><input id="fx-lat" v-model.number="fixLat" type="number" step="any" class="input tabular-nums" /></div>
            <div><label class="label" for="fx-lon">Longitude</label><input id="fx-lon" v-model.number="fixLon" type="number" step="any" class="input tabular-nums" /></div>
            <div><label class="label" for="fx-alt">Altitude (m)</label><input id="fx-alt" v-model.number="fixAlt" type="number" class="input tabular-nums" /></div>
            <div class="flex items-end gap-2">
              <button type="button" class="btn btn-primary" :disabled="fixBusy || (!fixLat && !fixLon)" @click="setFixed()">Set</button>
              <button type="button" class="btn btn-ghost" :disabled="fixBusy" @click="setFixed(true)">Clear</button>
            </div>
          </div>
        </div>
      </section>
    </div>
  </div>
</template>
