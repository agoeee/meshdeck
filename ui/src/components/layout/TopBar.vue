<script setup lang="ts">
// After RepeaterTastic's TopBar (GPL-3.0): the device's link, LoRa settings, channel utilisation
// against the region's duty cycle, and its device role.
import { computed, ref } from 'vue'
import { useRoute } from 'vue-router'
import { Menu, Monitor, Moon, Radar, Sun } from '@lucide/vue'
import { api, dev } from '@/api/client'
import type { ConfigValues } from '@/api/types'
import { current, live } from '@/store/live'
import { cycleTheme, themeMode } from '@/composables/theme'
import { toast, toastError } from '@/composables/toast'
import { confirmDialog } from '@/composables/confirm'
import { hwLabel, num, roleLabel } from '@/lib/format'

const emit = defineEmits<{ menu: [] }>()
const route = useRoute()
const d = computed(() => current.value)
const busy = ref(false)

const ROLES = [
  { id: 'CLIENT', label: 'Client', title: 'Normal client: rebroadcasts and shows up in the app' },
  { id: 'CLIENT_BASE', label: 'Base', title: 'Client base: always rebroadcasts favourites first' },
  { id: 'CLIENT_MUTE', label: 'Mute', title: 'Client mute: never rebroadcasts' },
  { id: 'ROUTER', label: 'Router', title: 'Router: rebroadcasts first, for well-placed nodes' },
  { id: 'ROUTER_LATE', label: 'Late', title: 'Router late: rebroadcasts only when nobody else did' },
]

const utilPct = computed(() => d.value?.stats?.channel_util ?? null)
const airPct = computed(() => d.value?.stats?.air_util_tx ?? null)
function gauge() {
  const limit = d.value?.lora?.duty_limit_pct || 100
  const ratio = (airPct.value ?? 0) / limit
  const cls = ratio > 0.9 ? 'bg-bad' : ratio > 0.7 ? 'bg-warn' : 'bg-brand'
  return { pct: Math.min(100, (utilPct.value ?? 0)), cls }
}

async function setRole(role: string) {
  const st = d.value
  if (!st?.connected || busy.value || st.node?.role === role) return
  const ok = await confirmDialog({
    title: `Make ${st.node?.short_name ?? 'the node'} a ${roleLabel(role)}?`,
    body: 'The device saves its new role and reboots; MeshDeck reconnects by itself.',
    confirm: 'Change role',
  })
  if (!ok) return
  busy.value = true
  try {
    const cfg = await api.get<ConfigValues>(dev(st.id, '/config'))
    await api.put(dev(st.id, '/config/config/device'), { ...cfg.config.device, role })
    if (st.node) st.node.role = role
    toast(`Role set to ${roleLabel(role)}`)
  } catch (e) {
    toastError(e)
  } finally {
    busy.value = false
  }
}
const stateText = (s: string) => (s === 'connected' ? 'connected' : s === 'connecting' ? 'connecting…' : s)
</script>

<template>
  <header class="card relative z-30 mb-4 flex flex-wrap items-center gap-x-4 gap-y-2.5 px-3 py-2.5 sm:px-4">
    <div class="flex w-full min-w-0 items-center gap-2 lg:hidden">
      <button type="button" class="icon-btn" aria-label="Open menu" @click="emit('menu')"><Menu class="size-5" /></button>
      <h1 class="truncate text-[15px] font-semibold tracking-tight">{{ route.meta.title }}</h1>
      <button type="button" class="icon-btn ml-auto" :title="`Theme: ${themeMode}`" @click="cycleTheme">
        <Sun v-if="themeMode === 'light'" class="size-4" /><Moon v-else-if="themeMode === 'dark'" class="size-4" /><Monitor v-else class="size-4" />
      </button>
    </div>

    <div v-if="d" class="flex min-w-0 flex-1 flex-wrap items-center gap-x-5 gap-y-2">
      <div class="flex min-w-0 items-center gap-2.5" :title="d.error || `${d.reconnects} reconnects`">
        <span :class="['dot size-2.5', d.connected ? 'pulse-dot bg-ok text-ok' : d.state === 'connecting' ? 'bg-warn' : 'bg-bad']" />
        <div class="min-w-0 leading-tight">
          <div class="truncate text-[13px] font-semibold">
            {{ d.node ? hwLabel(d.node.hw_model) : d.name }} <span class="font-normal text-ink-3">· {{ stateText(d.state) }}</span>
          </div>
          <div class="mono truncate text-2xs text-ink-3 max-sm:hidden">tcp · {{ d.address }}<template v-if="d.node?.firmware"> · fw {{ d.node.firmware.split('.').slice(0, 3).join('.') }}</template></div>
        </div>
      </div>

      <template v-if="d.lora">
        <div class="hidden h-7 w-px bg-line-soft sm:block" />
        <div class="min-w-0 leading-tight" :title="`BW ${d.lora.bw_khz} kHz · SF${d.lora.sf} · CR 4/${d.lora.cr} · slot ${d.lora.slot + 1}/${d.lora.num_slots} · hop limit ${d.lora.hop_limit}`">
          <div class="truncate text-[13px] font-semibold">
            {{ d.lora.region }} <span class="text-ink-3">·</span> {{ d.lora.preset_name }} <span class="text-ink-3">·</span>
            <span class="tabular-nums">{{ d.lora.frequency_mhz.toFixed(3) }} MHz</span>
          </div>
          <div class="truncate text-2xs text-ink-3 max-sm:hidden">SF{{ d.lora.sf }} / {{ num(d.lora.bw_khz) }} kHz · {{ d.lora.tx_power_dbm }} dBm · {{ d.lora.hop_limit }} hops<span v-if="!d.lora.tx_enabled" class="text-bad"> · TX off</span></div>
        </div>
      </template>

      <template v-if="d.stats">
        <div class="hidden h-7 w-px bg-line-soft sm:block" />
        <div class="w-32 leading-tight sm:w-40" :title="`Channel utilisation; our own transmit airtime is ${num(airPct, 1)}% against a ${d.lora?.duty_limit_pct ?? 100}% duty cycle`">
          <div class="flex items-baseline justify-between text-2xs text-ink-3">
            <span>Channel util</span>
            <span class="text-[13px] font-semibold tabular-nums text-ink">{{ num(utilPct, 1) }}<span class="text-ink-3"> %</span></span>
          </div>
          <div class="mt-1 h-1.5 overflow-hidden rounded-full bg-ink-3/15">
            <div :class="['h-full rounded-full transition-all duration-500', gauge().cls]" :style="{ width: `${Math.max(gauge().pct, 1.5)}%` }" />
          </div>
        </div>
      </template>

      <RouterLink v-if="d.scanning" to="/discovery" class="chip bg-warn/15 text-warn" title="The node is retuned for a mesh discovery scan; its own settings come back when the scan ends">
        <Radar class="size-3.5" />Discovery scan running
      </RouterLink>

      <div class="ml-auto flex items-center gap-2">
        <template v-if="d.node">
          <span class="eyebrow hidden md:inline">Role</span>
          <fieldset class="seg">
            <legend class="sr-only">Device role</legend>
            <button
              v-for="r in ROLES"
              :key="r.id"
              type="button"
              :title="r.title"
              :aria-pressed="d.node.role === r.id"
              :disabled="busy || !d.connected"
              @click="setRole(r.id)"
            >
              <span :class="d.node.role === r.id ? 'text-brand' : ''">{{ r.label }}</span>
            </button>
          </fieldset>
          <span v-if="!ROLES.some((r) => r.id === d!.node!.role)" class="chip bg-brand/14 text-brand">{{ roleLabel(d.node.role) }}</span>
        </template>
        <button type="button" class="icon-btn max-lg:hidden" :title="`Theme: ${themeMode}`" @click="cycleTheme">
          <Sun v-if="themeMode === 'light'" class="size-4" /><Moon v-else-if="themeMode === 'dark'" class="size-4" /><Monitor v-else class="size-4" />
        </button>
      </div>
    </div>
    <div v-else-if="!live.loaded" class="h-9 flex-1 animate-pulse rounded-lg bg-sunken" />
    <div v-else class="flex flex-1 items-center justify-between gap-3">
      <span class="text-[13px] text-ink-3">No devices yet</span>
      <button type="button" class="icon-btn max-lg:hidden" :title="`Theme: ${themeMode}`" @click="cycleTheme">
        <Sun v-if="themeMode === 'light'" class="size-4" /><Moon v-else-if="themeMode === 'dark'" class="size-4" /><Monitor v-else class="size-4" />
      </button>
    </div>
  </header>
</template>
