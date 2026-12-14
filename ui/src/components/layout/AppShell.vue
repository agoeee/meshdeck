<script setup lang="ts">
// Layout after RepeaterTastic's (GPL-3.0) and openHop's DashboardLayout (MIT, © Lloyd Newton):
// floating sidebar card + top bar + scrolling content.
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { useRoute } from 'vue-router'
import Sidebar from './Sidebar.vue'
import TopBar from './TopBar.vue'
import { live, startLive, disconnect } from '@/store/live'
import Welcome from '@/components/layout/Welcome.vue'

const drawer = ref(false)
const route = useRoute()
watch(() => route.fullPath, () => (drawer.value = false))

onMounted(() => startLive())
onBeforeUnmount(() => disconnect())
</script>

<template>
  <div class="app-bg flex h-dvh overflow-hidden">
    <Sidebar :open="drawer" @close="drawer = false" />
    <main class="min-w-0 flex-1 overflow-y-auto overscroll-contain px-3 pb-6 pt-3 sm:px-4 lg:py-[14px] lg:pl-0 lg:pr-[14px]">
      <TopBar @menu="drawer = true" />
      <Welcome v-if="live.loaded && !live.devices.length && route.name !== 'devices' && route.name !== 'logs'" />
      <RouterView v-else v-slot="{ Component }">
        <component :is="Component" />
      </RouterView>
    </main>
  </div>
</template>
