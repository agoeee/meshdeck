<script setup lang="ts">
import { ref } from 'vue'
import { Network, Plus } from '@lucide/vue'
import AddDeviceModal from '@/components/devices/AddDeviceModal.vue'
import Logo from '@/components/ui/Logo.vue'

const adding = ref(false)
</script>

<template>
  <section class="card mx-auto mt-6 max-w-2xl px-6 py-10 text-center sm:px-10">
    <div class="flex justify-center"><Logo :size="56" /></div>
    <h2 class="mt-4 text-xl font-semibold tracking-tight">Welcome to MeshDeck</h2>
    <p class="mx-auto mt-2 max-w-md text-[13.5px] leading-relaxed text-ink-2">
      Add a Meshtastic node that's on your network. MeshDeck keeps a connection to it, records the mesh traffic
      it hears and lets you chat, browse nodes and change its settings from here.
    </p>
    <button type="button" class="btn btn-primary mt-6" @click="adding = true"><Plus class="size-4" />Add a network device</button>
    <div class="mx-auto mt-8 max-w-md rounded-xl border border-line-soft bg-raised px-4 py-3 text-left text-xs leading-relaxed text-ink-2">
      <div class="mb-1 flex items-center gap-1.5 font-medium text-ink"><Network class="size-3.5 text-brand" />What counts as a network device?</div>
      A node with WiFi or Ethernet enabled (for example a Heltec V3, Station G2 or RAK with the Ethernet module), or a
      <span class="mono">meshtasticd</span> instance. They listen for apps on TCP port <span class="mono">4403</span>.
      Enable <em>Network → WiFi</em> in the node's settings and note the IP address it gets.
    </div>
    <AddDeviceModal :open="adding" @close="adding = false" />
  </section>
</template>
