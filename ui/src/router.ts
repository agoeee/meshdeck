import { createRouter, createWebHistory } from 'vue-router'
import AppShell from '@/components/layout/AppShell.vue'

declare module 'vue-router' {
  interface RouteMeta {
    title?: string
  }
}

export const router = createRouter({
  history: createWebHistory(),
  scrollBehavior: () => ({ top: 0 }),
  routes: [
    {
      path: '/',
      component: AppShell,
      children: [
        { path: '', name: 'dashboard', component: () => import('@/views/Dashboard.vue'), meta: { title: 'Dashboard' } },
        { path: 'chat/:conversation?', name: 'chat', component: () => import('@/views/Chat.vue'), meta: { title: 'Chat' } },
        { path: 'nodes', name: 'nodes', component: () => import('@/views/Nodes.vue'), meta: { title: 'Nodes & map' } },
        { path: 'discovery', name: 'discovery', component: () => import('@/views/Discovery.vue'), meta: { title: 'Mesh discovery' } },
        { path: 'channels', name: 'channels', component: () => import('@/views/Channels.vue'), meta: { title: 'Channels' } },
        { path: 'packets', name: 'packets', component: () => import('@/views/Packets.vue'), meta: { title: 'Packets' } },
        { path: 'statistics', name: 'statistics', component: () => import('@/views/Statistics.vue'), meta: { title: 'Statistics' } },
        { path: 'devices', name: 'devices', component: () => import('@/views/Devices.vue'), meta: { title: 'Devices' } },
        { path: 'config/:section?', name: 'config', component: () => import('@/views/Configuration.vue'), meta: { title: 'Configuration' } },
        { path: 'logs', name: 'logs', component: () => import('@/views/Logs.vue'), meta: { title: 'Logs' } },
      ],
    },
    { path: '/:pathMatch(.*)*', redirect: '/' },
  ],
})

router.afterEach((to) => {
  document.title = to.meta.title ? `${to.meta.title} · MeshDeck` : 'MeshDeck'
})
