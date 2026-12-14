<script setup lang="ts">
// Structure after RepeaterTastic's Sidebar (GPL-3.0) and openHop's (MIT, © Lloyd Newton):
// brand, a card for the devices (here: network nodes), then the navigation.
import { computed } from 'vue'
import {
  Activity, ChartColumn, Layers, LayoutDashboard, MapPinned, MessagesSquare, Plus, RadioTower, Radar, ScrollText, Settings2, X,
} from '@lucide/vue'
import Logo from '@/components/ui/Logo.vue'
import Sparkline from '@/components/charts/Sparkline.vue'
import AppFooter from '@/components/layout/AppFooter.vue'
import { current, live, selectDevice } from '@/store/live'
import { num } from '@/lib/format'

defineProps<{ open: boolean }>()
const emit = defineEmits<{ close: [] }>()

const nodeCount = computed(() => Object.values(live.nodes).filter((n) => !n.local).length)

const groups = computed(() => [
  {
    label: 'Mesh',
    items: [
      { to: '/', name: 'dashboard', label: 'Dashboard', icon: LayoutDashboard },
      { to: '/chat', name: 'chat', label: 'Chat', icon: MessagesSquare, badge: current.value?.unread || undefined },
      { to: '/nodes', name: 'nodes', label: 'Nodes & map', icon: MapPinned, count: nodeCount.value || undefined },
      { to: '/channels', name: 'channels', label: 'Channels', icon: Layers },
      { to: '/discovery', name: 'discovery', label: 'Mesh discovery', icon: Radar, badge: current.value?.scanning ? '•' : undefined },
    ],
  },
  {
    label: 'Traffic',
    items: [
      { to: '/packets', name: 'packets', label: 'Packets', icon: Activity },
      { to: '/statistics', name: 'statistics', label: 'Statistics', icon: ChartColumn },
    ],
  },
  {
    label: 'System',
    items: [
      { to: '/devices', name: 'devices', label: 'Devices', icon: RadioTower, count: live.devices.length || undefined },
      { to: '/config', name: 'config', label: 'Configuration', icon: Settings2 },
      { to: '/logs', name: 'logs', label: 'Logs', icon: ScrollText },
    ],
  },
])

function stateDot(state: string) {
  if (state === 'connected') return 'pulse-dot bg-ok text-ok'
  if (state === 'connecting') return 'bg-warn'
  if (state === 'disabled') return 'bg-ink-3'
  return 'bg-bad'
}
const noise = (id: string) => (live.history[id] ?? []).map((h) => h.noise).filter((v): v is number => v != null).slice(-60)
</script>

<template>
  <Transition name="fade">
    <div v-if="open" class="fixed inset-0 z-[249] bg-black/30 backdrop-blur-[2px] lg:hidden" @click="emit('close')" />
  </Transition>
  <aside
    :class="[
      'fixed inset-y-0 left-0 z-[250] w-[272px] p-3 transition-transform duration-300 lg:static lg:z-auto lg:w-[264px] lg:shrink-0 lg:translate-x-0 lg:p-[14px]',
      open ? 'translate-x-0' : '-translate-x-full',
    ]"
  >
    <div class="card flex h-full flex-col overflow-hidden !bg-surface-solid lg:!bg-surface">
      <div class="flex items-center gap-3 px-4 pb-3 pt-4">
        <Logo :size="38" />
        <div class="min-w-0 flex-1 leading-tight">
          <div class="text-[15px] font-bold tracking-tight">Mesh<span class="text-brand">Deck</span></div>
          <div class="text-2xs text-ink-3">Meshtastic over the network</div>
        </div>
        <button type="button" class="icon-btn lg:hidden" aria-label="Close menu" @click="emit('close')"><X class="size-4" /></button>
      </div>

      <div class="mx-3 rounded-xl border border-line-soft bg-raised/70 p-3">
        <div class="flex items-center justify-between gap-2">
          <span class="eyebrow">{{ live.devices.length > 1 ? 'Devices' : 'Device' }}</span>
          <span :class="['inline-flex items-center gap-1.5 text-2xs font-medium', live.connected ? 'text-ok' : 'text-ink-3']">
            <span :class="['dot', live.connected ? 'pulse-dot bg-ok text-ok' : 'bg-ink-3']" />{{ live.connected ? 'Live' : 'Offline' }}
          </span>
        </div>
        <div v-if="!live.loaded" class="mt-2 h-16 animate-pulse rounded-lg bg-sunken" />
        <RouterLink v-else-if="!live.devices.length" to="/devices" class="btn btn-sm mt-2 w-full"><Plus class="size-3.5" />Add a device</RouterLink>
        <template v-else>
          <button
            v-for="d in live.devices"
            :key="d.id"
            type="button"
            :class="[
              'mt-1.5 block w-full rounded-lg px-2 py-1.5 text-left transition-colors first-of-type:mt-1',
              live.devices.length > 1 ? (current?.id === d.id ? 'bg-brand/12' : 'hover:bg-sunken') : 'cursor-default px-0',
            ]"
            :aria-pressed="current?.id === d.id"
            @click="selectDevice(d.id)"
          >
            <div class="flex items-center justify-between gap-2">
              <span class="truncate text-[13px] font-semibold" :title="d.node?.long_name ?? d.name">{{ d.node?.long_name ?? d.name }}</span>
              <span v-if="d.unread" class="badge">{{ d.unread }}</span>
              <span v-else-if="d.stats?.noise_floor != null" class="shrink-0 text-2xs tabular-nums text-ink-3">{{ num(d.stats.noise_floor, 0) }} dBm</span>
            </div>
            <div class="flex items-center gap-1.5 text-2xs text-ink-3">
              <span :class="['dot size-1.5', stateDot(d.state)]" />
              <span class="truncate">{{ d.state === 'connected' ? d.address : d.state }}</span>
              <span class="mono ml-auto shrink-0">{{ d.node?.node_id ?? '' }}</span>
            </div>
            <Sparkline v-if="live.devices.length === 1 && noise(d.id).length > 2" class="mt-1.5" :data="noise(d.id)" :height="22" color="var(--info)" />
          </button>
        </template>
      </div>

      <nav class="mt-3 min-h-0 flex-1 overflow-y-auto px-3 pb-3">
        <div v-for="g in groups" :key="g.label" class="mb-3">
          <div class="eyebrow px-2.5 pb-1 pt-1">{{ g.label }}</div>
          <RouterLink v-for="item in g.items" :key="item.name" v-slot="{ href, navigate, isActive, isExactActive }" :to="item.to" custom>
            <a
              :href="href"
              :class="[
                'group relative flex h-9 items-center gap-2.5 rounded-xl px-2.5 text-[13px] font-medium transition-colors',
                (item.to === '/' ? isExactActive : isActive) ? 'bg-brand/12 text-ink' : 'text-ink-2 hover:bg-sunken hover:text-ink',
              ]"
              @click="navigate"
            >
              <span v-if="item.to === '/' ? isExactActive : isActive" class="absolute inset-y-2 left-0 w-[3px] rounded-full bg-brand" />
              <component
                :is="item.icon"
                :class="['size-[17px] shrink-0', (item.to === '/' ? isExactActive : isActive) ? 'text-brand' : 'text-ink-3 group-hover:text-ink-2']"
              />
              <span class="flex-1 truncate">{{ item.label }}</span>
              <span v-if="'badge' in item && item.badge" class="badge">{{ item.badge }}</span>
              <span v-else-if="'count' in item && item.count" class="text-2xs tabular-nums text-ink-3">{{ item.count }}</span>
            </a>
          </RouterLink>
        </div>
      </nav>

      <div class="border-t border-line-soft px-4 py-3">
        <div class="text-2xs leading-snug text-ink-3">MeshDeck <span class="tabular-nums">{{ /^v?\d/.test(live.version) ? `v${live.version.replace(/^v/, '')}` : live.version }}</span></div>
        <AppFooter class="mt-1.5" />
      </div>
    </div>
  </aside>
</template>
