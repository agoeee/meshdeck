<script setup lang="ts">
import { computed } from 'vue'
import { ArrowDownLeft, ArrowUpRight, Lock } from '@lucide/vue'
import type { Packet } from '@/api/types'
import Drawer from '@/components/ui/Drawer.vue'
import KindChip from '@/components/ui/KindChip.vue'
import CopyButton from '@/components/ui/CopyButton.vue'
import { BROADCAST, dateTime, hex, num, portLabel } from '@/lib/format'
import { nodeByLastByte, nodeLabel } from '@/store/live'

const props = defineProps<{ packet: Packet | null }>()
const emit = defineEmits<{ close: [] }>()

const json = computed(() => (props.packet?.payload == null ? null : JSON.stringify(props.packet.payload, null, 2)))
const hops = computed(() => {
  const p = props.packet
  return p && p.hop_start && p.hop_start >= p.hop_limit ? p.hop_start - p.hop_limit : null
})
function lastByteName(b: number) {
  if (!b) return 'none'
  const n = nodeByLastByte(b)
  return n ? `${n.short_name} (${n.long_name})` : 'unknown'
}
</script>

<template>
  <Drawer :open="!!packet" wide @close="emit('close')">
    <template #header>
      <div v-if="packet" class="flex flex-wrap items-center gap-2">
        <ArrowUpRight v-if="packet.direction === 'tx'" class="size-4 text-brand" />
        <ArrowDownLeft v-else class="size-4 text-info" />
        <h2 class="text-[15px] font-semibold tracking-tight">{{ portLabel(packet.port) }}</h2>
        <KindChip :kind="packet.kind" />
        <span v-if="packet.pki" class="chip bg-sunken text-ink-2"><Lock class="size-3" />PKI</span>
        <span v-if="packet.via_mqtt" class="chip bg-sunken text-ink-2">MQTT</span>
      </div>
      <p v-if="packet" class="mt-0.5 text-[13px] text-ink-3">
        <span class="mono">{{ hex(packet.id) }}</span> · seq {{ packet.seq }} · {{ dateTime(packet.time) }}
      </p>
    </template>

    <div v-if="packet" class="space-y-6">
      <p v-if="packet.summary" class="rounded-xl border border-line-soft bg-raised px-3.5 py-2.5 text-[13px]">{{ packet.summary }}</p>

      <dl class="kv">
        <dt>From</dt>
        <dd><span class="font-medium">{{ nodeLabel(packet.from).long }}</span> <span class="mono text-ink-3">{{ packet.from }}</span></dd>
        <dt>To</dt>
        <dd>
          <span class="font-medium">{{ packet.to === BROADCAST ? 'Broadcast' : nodeLabel(packet.to).long }}</span>
          <span class="mono text-ink-3"> {{ packet.to }}</span>
        </dd>
        <dt>Channel</dt>
        <dd>{{ packet.channel_name }} <span class="text-ink-3">· index {{ packet.channel }}</span></dd>
        <dt>Hops</dt>
        <dd class="tabular-nums">
          <template v-if="hops !== null">{{ hops }} of {{ packet.hop_start }} used · {{ packet.hop_limit }} left</template>
          <span v-else class="text-ink-3">unknown (older firmware or sent by us)</span>
        </dd>
        <dt>Signal</dt>
        <dd class="tabular-nums">
          <template v-if="packet.direction === 'rx' && packet.snr != null">SNR {{ packet.snr.toFixed(2) }} dB · RSSI {{ num(packet.rssi, 0) }} dBm</template>
          <template v-else-if="packet.direction === 'tx'">sent through this device</template>
          <span v-else class="text-ink-3">not measured (local packet)</span>
        </dd>
        <dt>Flags</dt>
        <dd>{{ packet.want_ack ? 'wants ACK' : 'no ACK' }}<template v-if="packet.request_id"> · answers <span class="mono">{{ hex(packet.request_id) }}</span></template></dd>
        <dt>Payload size</dt>
        <dd class="tabular-nums">{{ packet.size }} bytes</dd>
        <template v-if="packet.relay_node">
          <dt>Relayed by</dt>
          <dd><span class="mono">0x{{ packet.relay_node.toString(16).padStart(2, '0') }}</span> <span class="text-ink-3">{{ lastByteName(packet.relay_node) }}</span></dd>
        </template>
        <template v-if="packet.next_hop">
          <dt>Next hop</dt>
          <dd><span class="mono">0x{{ packet.next_hop.toString(16).padStart(2, '0') }}</span> <span class="text-ink-3">{{ lastByteName(packet.next_hop) }}</span></dd>
        </template>
      </dl>

      <section>
        <div class="mb-2 flex items-center justify-between">
          <h3 class="eyebrow">Decoded payload</h3>
          <CopyButton v-if="json" :text="json" label="Payload JSON" />
        </div>
        <pre v-if="json" class="mono scroll-thin max-h-96 overflow-auto rounded-xl border border-line-soft bg-sunken p-3 text-[12px] leading-relaxed">{{ json }}</pre>
        <p v-else class="text-[13px] text-ink-3">The node could not decrypt this packet: it has no key for its channel.</p>
      </section>
    </div>
  </Drawer>
</template>
