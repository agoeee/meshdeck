<script setup lang="ts">
// Packet table after RepeaterTastic's (GPL-3.0) and openHop's PacketTable (MIT, © Lloyd Newton).
import { ArrowDownLeft, ArrowUpRight, Lock } from '@lucide/vue'
import type { Packet } from '@/api/types'
import KindChip from '@/components/ui/KindChip.vue'
import { nodeLabel } from '@/store/live'
import { BROADCAST, clock, portLabel, snrClass } from '@/lib/format'

withDefaults(defineProps<{ packets: Packet[]; compact?: boolean; flashSeq?: number }>(), { compact: false, flashSeq: 0 })
const emit = defineEmits<{ select: [p: Packet] }>()
const hops = (p: Packet) => (p.hop_start && p.hop_start >= p.hop_limit ? p.hop_start - p.hop_limit : null)
</script>

<template>
  <div class="scroll-thin overflow-x-auto">
    <table class="tbl">
      <thead>
        <tr>
          <th>Time</th>
          <th>Kind</th>
          <th>From → To</th>
          <th>Port</th>
          <th class="max-md:hidden">Channel</th>
          <th class="num">Hops</th>
          <th class="num">SNR</th>
          <th class="num max-sm:hidden">RSSI</th>
          <th v-if="!compact" class="num max-lg:hidden">Size</th>
          <th class="max-xl:hidden">Summary</th>
        </tr>
      </thead>
      <tbody>
        <tr
          v-for="p in packets"
          :key="`${p.device}-${p.seq}`"
          :class="['row-link', p.seq > flashSeq && flashSeq > 0 ? 'flash-in' : '']"
          @click="emit('select', p)"
        >
          <td class="whitespace-nowrap tabular-nums text-ink-2">
            <span class="inline-flex items-center gap-1.5">
              <ArrowUpRight v-if="p.direction === 'tx'" class="size-3.5 text-brand" aria-label="sent" />
              <ArrowDownLeft v-else class="size-3.5 text-info" aria-label="received" />
              {{ clock(p.time) }}
            </span>
          </td>
          <td><KindChip :kind="p.kind" /></td>
          <td class="whitespace-nowrap">
            <span :class="['font-medium', nodeLabel(p.from).local ? 'text-brand' : '']" :title="`${nodeLabel(p.from).long} ${p.from}`">{{ nodeLabel(p.from).short }}</span>
            <span class="px-1 text-ink-3">→</span>
            <span :class="[p.to === BROADCAST ? 'text-ink-3' : nodeLabel(p.to).local ? 'font-medium text-brand' : 'font-medium']" :title="`${nodeLabel(p.to).long} ${p.to}`">
              {{ nodeLabel(p.to).short }}
            </span>
            <Lock v-if="p.pki" class="ml-1 inline size-3 text-ink-3" aria-label="PKI" />
          </td>
          <td class="whitespace-nowrap text-ink-2">{{ portLabel(p.port) }}</td>
          <td class="whitespace-nowrap text-ink-2 max-md:hidden">{{ p.channel_name || p.channel }}</td>
          <td class="num text-ink-2">
            <template v-if="hops(p) !== null">{{ hops(p) }}<span class="text-ink-3">/{{ p.hop_start }}</span></template>
            <span v-else class="text-ink-3">—</span>
          </td>
          <td :class="['num', snrClass(p.snr)]">{{ p.snr == null ? '—' : p.snr.toFixed(1) }}</td>
          <td class="num text-ink-2 max-sm:hidden">{{ p.rssi ?? '—' }}</td>
          <td v-if="!compact" class="num text-ink-3 max-lg:hidden">{{ p.size }} B</td>
          <td class="max-w-[22rem] truncate text-ink-2 max-xl:hidden" :title="p.summary">{{ p.summary }}</td>
        </tr>
      </tbody>
    </table>
    <div v-if="!packets.length" class="empty">No packets yet.</div>
  </div>
</template>
