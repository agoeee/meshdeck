<script setup lang="ts">
// Channel and direct-message chat for the current device, live over SSE. Layout after
// RepeaterTastic's Chat view (GPL-3.0).
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ArrowLeft, Check, CheckCheck, CircleAlert, Hash, Lock, MessageCirclePlus, Reply, Search, Send, X } from '@lucide/vue'
import { api, dev, qs } from '@/api/client'
import type { Conversation, Message } from '@/api/types'
import { current, live, nodeLabel, on } from '@/store/live'
import NodeAvatar from '@/components/ui/NodeAvatar.vue'
import Modal from '@/components/ui/Modal.vue'
import Spinner from '@/components/ui/Spinner.vue'
import { toastError } from '@/composables/toast'
import { now } from '@/composables/now'
import { BROADCAST, clock, dayLabel, relTime, utf8Len } from '@/lib/format'

const route = useRoute()
const router = useRouter()
const d = computed(() => current.value)
const convKey = computed(() => (route.params.conversation as string | undefined) || '')

const conversations = ref<Conversation[]>([])
const loadingConvs = ref(false)
const messages = ref<Message[]>([])
const loadingMsgs = ref(false)
const hasOlder = ref(false)
const text = ref('')
const sending = ref(false)
const replyTo = ref<Message | null>(null)
const scroller = ref<HTMLElement | null>(null)
const composer = ref<HTMLTextAreaElement | null>(null)
const newDm = ref(false)
const dmSearch = ref('')

function openConv(key: string) {
  router.push({ name: 'chat', params: { conversation: key } })
}

function convQuery(key: string) {
  return key.startsWith('dm:') ? { peer: key.slice(3) } : { channel: Number(key.slice(3)) }
}

async function loadConversations() {
  const id = d.value?.id
  if (!id) return
  loadingConvs.value = !conversations.value.length
  try {
    const list = await api.get<Conversation[]>(dev(id, '/conversations'))
    if (d.value?.id === id) conversations.value = list
  } catch (e) {
    toastError(e)
  } finally {
    loadingConvs.value = false
  }
}

// Every enabled channel is a conversation, with or without messages; then DMs, newest first.
type ConvRow = { key: string; title: string; kind: 'channel' | 'dm'; unread: number; last: Message | null; peer?: string }
const convRows = computed<ConvRow[]>(() => {
  const byKey = new Map(conversations.value.map((c) => [c.key, c]))
  const rows: ConvRow[] = []
  for (const ch of d.value?.channels ?? []) {
    const c = byKey.get(`ch:${ch.index}`)
    rows.push({ key: `ch:${ch.index}`, title: ch.name, kind: 'channel', unread: c?.unread ?? 0, last: c?.last ?? null })
  }
  for (const c of conversations.value) {
    if (c.key.startsWith('ch:')) {
      if (!rows.some((r) => r.key === c.key)) rows.push({ key: c.key, title: `Channel ${c.channel}`, kind: 'channel', unread: c.unread, last: c.last })
      continue
    }
    rows.push({ key: c.key, title: nodeLabel(c.peer!).long, kind: 'dm', unread: c.unread, last: c.last, peer: c.peer })
  }
  if (convKey.value.startsWith('dm:') && !rows.some((r) => r.key === convKey.value)) {
    const peer = convKey.value.slice(3)
    rows.push({ key: convKey.value, title: nodeLabel(peer).long, kind: 'dm', unread: 0, last: null, peer })
  }
  const chans = rows.filter((r) => r.kind === 'channel')
  const dms = rows.filter((r) => r.kind === 'dm').sort((a, b) => (b.last?.time ?? Infinity) - (a.last?.time ?? Infinity))
  return [...chans, ...dms]
})

const PAGE = 60
async function loadMessages(older = false) {
  if (!d.value || !convKey.value) return
  const id = d.value.id
  const key = convKey.value
  const left = () => d.value?.id !== id || convKey.value !== key // another chat was opened meanwhile
  loadingMsgs.value = true
  const before = older && messages.value[0] ? messages.value[0].id : undefined
  try {
    const page = await api.get<Message[]>(dev(id, `/messages${qs({ ...convQuery(key), before, limit: PAGE })}`))
    if (left()) return
    hasOlder.value = page.length === PAGE
    if (older) {
      const el = scroller.value
      const h = el?.scrollHeight ?? 0
      messages.value = [...page, ...messages.value]
      await nextTick()
      if (el) el.scrollTop = el.scrollHeight - h
    } else {
      messages.value = page
      await scrollToEnd()
    }
  } catch (e) {
    if (!left()) toastError(e)
  } finally {
    if (!left()) loadingMsgs.value = false
  }
}

async function markRead() {
  if (!d.value || !convKey.value) return
  const c = conversations.value.find((x) => x.key === convKey.value)
  if (c && !c.unread) return
  if (c) {
    d.value.unread = Math.max(0, d.value.unread - c.unread)
    c.unread = 0
  }
  try {
    await api.post(dev(d.value.id, `/read${qs(convQuery(convKey.value))}`))
  } catch {
    /* non-fatal */
  }
}

async function scrollToEnd() {
  await nextTick()
  const el = scroller.value
  if (el) el.scrollTop = el.scrollHeight
}

watch(() => d.value?.id, () => {
  conversations.value = []
  loadConversations()
}, { immediate: true })
watch([() => d.value?.id, convKey], () => {
  messages.value = []
  text.value = ''
  replyTo.value = null
  loadMessages().then(markRead)
  if (convKey.value) nextTick(() => composer.value?.focus())
}, { immediate: true })

function keyFor(m: Message) {
  if (m.to === BROADCAST) return `ch:${m.channel}`
  return `dm:${m.direction === 'out' ? m.to : m.from}`
}

let convTimer: number | undefined
const offMsg = on('message', (m) => {
  if (m.device !== d.value?.id) return
  if (keyFor(m) === convKey.value) {
    const idx = messages.value.findIndex((x) => x.id === m.id)
    if (idx >= 0) messages.value.splice(idx, 1, m)
    else {
      const el = scroller.value
      const atEnd = !el || el.scrollHeight - el.scrollTop - el.clientHeight < 120
      messages.value.push(m)
      if (atEnd || m.direction === 'out') scrollToEnd()
    }
  }
  clearTimeout(convTimer)
  convTimer = window.setTimeout(async () => {
    await loadConversations()
    if (document.visibilityState === 'visible') markRead()
  }, 400)
})
// After a gap in the event stream, or the app was in the background.
const offResync = on('resync', () => {
  void loadConversations()
  void loadMessages().then(markRead)
})
onBeforeUnmount(() => {
  offMsg()
  offResync()
  clearTimeout(convTimer)
})

const current_ = computed(() => {
  const k = convKey.value
  if (!k) return null
  if (k.startsWith('ch:')) {
    const idx = Number(k.slice(3))
    const ch = d.value?.channels?.find((c) => c.index === idx)
    return { kind: 'channel' as const, title: ch?.name ?? `Channel ${idx}`, channel: idx, to: BROADCAST, sub: `channel ${idx} · ${ch?.role.toLowerCase() ?? 'unknown'}` }
  }
  const nodeId = k.slice(3)
  const n = live.nodes[nodeId]
  const sub = n ? (n.has_public_key ? `${nodeId} · end-to-end encrypted · heard ${relTime(n.last_heard * 1000, now.value)}` : `${nodeId} · no public key yet, uses the channel key`) : nodeId
  return { kind: 'dm' as const, title: n?.long_name ?? nodeId, channel: n?.channel ?? 0, to: nodeId, nodeId, sub }
})

type Row = { type: 'day'; label: string; key: string } | { type: 'msg'; m: Message; first: boolean; key: string }
const rows = computed<Row[]>(() => {
  const out: Row[] = []
  let lastDay = ''
  let lastFrom = ''
  let lastTime = 0
  for (const m of messages.value) {
    const day = new Date(m.time).toDateString()
    if (day !== lastDay) {
      out.push({ type: 'day', label: dayLabel(m.time), key: `d${day}` })
      lastDay = day
      lastFrom = ''
    }
    const first = m.from !== lastFrom || m.time - lastTime > 10 * 60_000
    out.push({ type: 'msg', m, first, key: `m${m.id}` })
    lastFrom = m.from
    lastTime = m.time
  }
  return out
})
const byPacket = computed(() => new Map(messages.value.map((m) => [m.packet_id, m])))

const bytes = computed(() => utf8Len(text.value))
const canSend = computed(() => !!text.value.trim() && bytes.value <= 200 && !sending.value && !!d.value?.connected)

async function send(body?: string, emoji = false) {
  const c = current_.value
  if (!c || !d.value) return
  const t = body ?? text.value.trim()
  if (!t) return
  sending.value = true
  try {
    const m = await api.post<Message>(dev(d.value.id, '/messages'), {
      to: c.kind === 'dm' ? c.to : '', channel: c.channel, text: t, reply_id: replyTo.value?.packet_id ?? 0, emoji,
    })
    if (m.device !== d.value?.id || keyFor(m) !== convKey.value) return // another chat was opened meanwhile
    if (!messages.value.some((x) => x.id === m.id)) messages.value.push(m)
    if (!body) text.value = ''
    replyTo.value = null
    scrollToEnd()
  } catch (e) {
    toastError(e)
  } finally {
    sending.value = false
    nextTick(() => composer.value?.focus())
  }
}

function onKey(e: KeyboardEvent) {
  if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
    e.preventDefault()
    if (canSend.value) send()
  }
}

const dmCandidates = computed(() => {
  const q = dmSearch.value.trim().toLowerCase()
  return Object.values(live.nodes)
    .filter((n) => !n.local)
    .filter((n) => !q || n.long_name.toLowerCase().includes(q) || n.short_name.toLowerCase().includes(q) || n.node_id.includes(q))
    .sort((a, b) => Number(b.favorite) - Number(a.favorite) || b.last_heard - a.last_heard)
    .slice(0, 80)
})
function startDm(id: string) {
  newDm.value = false
  dmSearch.value = ''
  openConv(`dm:${id}`)
}
const statusText: Record<string, string> = { sent: 'sent', acked: 'heard relayed', delivered: 'delivered', failed: '', received: '' }
function failText(e: string) {
  const map: Record<string, string> = { MAX_RETRANSMIT: 'no ACK', NO_RESPONSE: 'no response', NO_CHANNEL: 'no channel', TOO_LARGE: 'too large', PKI_FAILED: 'encryption failed', PKI_UNKNOWN_PUBKEY: 'unknown key', NO_ROUTE: 'no route', DUTY_CYCLE_LIMIT: 'duty cycle limit' }
  return map[e] ?? e.toLowerCase().replaceAll('_', ' ')
}
</script>

<template>
  <div>
    <div class="page-head">
      <div>
        <h2 class="page-title">Chat</h2>
        <p class="page-sub">Channels and direct messages through {{ d?.node?.long_name ?? d?.name }}</p>
      </div>
    </div>

    <div class="card flex h-[calc(100dvh-1.5rem)] min-h-[420px] overflow-hidden sm:h-[calc(100dvh-13rem)] lg:h-[calc(100dvh-10.5rem)]">
      <aside :class="['flex w-full shrink-0 flex-col border-line-soft md:w-80 md:border-r', convKey ? 'max-md:hidden' : '']">
        <div class="flex items-center justify-between gap-2 border-b border-line-soft p-3">
          <span class="eyebrow">Conversations</span>
          <button type="button" class="btn btn-sm" title="New direct message" @click="newDm = true"><MessageCirclePlus class="size-3.5" />New DM</button>
        </div>
        <div class="min-h-0 flex-1 overflow-y-auto p-1.5">
          <div v-if="loadingConvs" class="space-y-1.5 p-1.5">
            <div v-for="n in 5" :key="n" class="h-14 animate-pulse rounded-xl bg-sunken" />
          </div>
          <button
            v-for="c in convRows"
            type="button"
            :key="c.key"
            :class="['flex w-full items-center gap-3 rounded-xl px-2.5 py-2 text-left transition-colors', c.key === convKey ? 'bg-brand/10' : 'hover:bg-sunken']"
            @click="openConv(c.key)"
          >
            <span v-if="c.kind === 'channel'" class="flex h-8 min-w-11 items-center justify-center rounded-lg bg-brand/12 text-brand"><Hash class="size-4" /></span>
            <NodeAvatar v-else :id="c.peer!" :short="nodeLabel(c.peer!).short" />
            <span class="min-w-0 flex-1">
              <span class="flex items-baseline justify-between gap-2">
                <span :class="['truncate text-[13px]', c.unread ? 'font-semibold' : 'font-medium']">{{ c.title }}</span>
                <span class="shrink-0 text-2xs tabular-nums text-ink-3">{{ c.last ? relTime(c.last.time, now).replace(' ago', '') : '' }}</span>
              </span>
              <span class="flex items-center justify-between gap-2">
                <span :class="['truncate text-xs', c.unread ? 'text-ink-2' : 'text-ink-3']">
                  <template v-if="c.last">{{ c.last.direction === 'out' ? 'You: ' : c.kind === 'channel' ? `${nodeLabel(c.last.from).short}: ` : '' }}{{ c.last.text }}</template>
                  <template v-else>No messages yet</template>
                </span>
                <span v-if="c.unread" class="badge">{{ c.unread }}</span>
              </span>
            </span>
          </button>
          <p v-if="!loadingConvs && !convRows.length" class="empty">{{ d?.connected ? 'No channels.' : 'Connect the device to see its channels.' }}</p>
        </div>
      </aside>

      <section :class="['flex min-w-0 flex-1 flex-col', !convKey ? 'max-md:hidden' : '']">
        <template v-if="current_">
          <header class="flex items-center gap-3 border-b border-line-soft px-3 py-2.5 sm:px-4">
            <button type="button" class="icon-btn md:hidden" aria-label="Back to conversations" @click="router.push({ name: 'chat' })"><ArrowLeft class="size-4" /></button>
            <span v-if="current_.kind === 'channel'" class="flex h-8 min-w-11 items-center justify-center rounded-lg bg-brand/12 text-brand"><Hash class="size-4" /></span>
            <NodeAvatar v-else :id="current_.nodeId" :short="nodeLabel(current_.nodeId).short" />
            <div class="min-w-0">
              <div class="truncate text-[14px] font-semibold">{{ current_.title }}</div>
              <div class="truncate text-xs text-ink-3">{{ current_.sub }}</div>
            </div>
          </header>

          <div ref="scroller" class="min-h-0 flex-1 overflow-y-auto px-3 py-3 sm:px-5">
            <div v-if="hasOlder" class="mb-3 flex justify-center">
              <button type="button" class="btn btn-sm" :disabled="loadingMsgs" @click="loadMessages(true)"><Spinner v-if="loadingMsgs" />Load older</button>
            </div>
            <div v-if="loadingMsgs && !messages.length" class="flex justify-center py-10 text-ink-3"><Spinner /></div>
            <div v-else-if="!messages.length" class="empty h-full"><span class="text-[13px]">No messages yet. Say hello to {{ current_.title }}.</span></div>
            <template v-for="r in rows" :key="r.key">
              <div v-if="r.type === 'day'" class="my-3 flex items-center gap-3 text-2xs font-medium text-ink-3">
                <span class="h-px flex-1 bg-line-soft" />{{ r.label }}<span class="h-px flex-1 bg-line-soft" />
              </div>
              <div v-else :class="['group flex gap-2', r.m.direction === 'out' ? 'justify-end' : 'justify-start', r.first ? 'mt-3' : 'mt-0.5']">
                <div v-if="r.m.direction === 'in' && current_.kind === 'channel'" class="w-11 shrink-0">
                  <NodeAvatar v-if="r.first" :id="r.m.from" :short="nodeLabel(r.m.from).short" size="sm" />
                </div>
                <div :class="['flex max-w-[min(34rem,82%)] flex-col', r.m.direction === 'out' ? 'items-end' : 'items-start']">
                  <div v-if="r.first && r.m.direction === 'in' && current_.kind === 'channel'" class="mb-0.5 px-1 text-2xs font-medium text-ink-2">{{ nodeLabel(r.m.from).long }}</div>
                  <div v-if="r.m.reply_id && byPacket.get(r.m.reply_id)" class="mb-0.5 max-w-full truncate rounded-lg border-l-2 border-brand/50 bg-sunken px-2 py-0.5 text-2xs text-ink-3">
                    {{ r.m.emoji ? 'reacted to' : 'replying to' }} {{ nodeLabel(byPacket.get(r.m.reply_id)!.from).short }}: {{ byPacket.get(r.m.reply_id)!.text }}
                  </div>
                  <div class="flex items-center gap-1">
                    <button v-if="r.m.direction === 'out'" type="button" class="icon-btn size-6 opacity-0 transition-opacity group-hover:opacity-100" title="Reply" @click="replyTo = r.m"><Reply class="size-3.5" /></button>
                    <div
                      :class="[
                        'whitespace-pre-wrap break-words rounded-2xl px-3.5 py-2 leading-snug',
                        r.m.emoji ? 'text-2xl' : 'text-[13.5px]',
                        r.m.direction === 'out'
                          ? r.m.status === 'failed' ? 'rounded-br-md border border-bad/40 bg-bad/10 text-ink' : 'rounded-br-md bg-brand text-brand-ink'
                          : 'rounded-bl-md border border-line-soft bg-raised text-ink',
                      ]"
                    >{{ r.m.text }}</div>
                    <button v-if="r.m.direction === 'in'" type="button" class="icon-btn size-6 opacity-0 transition-opacity group-hover:opacity-100" title="Reply" @click="replyTo = r.m"><Reply class="size-3.5" /></button>
                  </div>
                  <div class="mt-0.5 flex items-center gap-1.5 px-1 text-2xs tabular-nums text-ink-3">
                    <Lock v-if="r.m.pki" class="size-2.5" />
                    <span>{{ clock(r.m.time, false) }}</span>
                    <template v-if="r.m.direction === 'in' && r.m.snr != null">
                      <span>· SNR {{ r.m.snr.toFixed(1) }}</span><span v-if="r.m.hops != null">· {{ r.m.hops === 0 ? 'direct' : `${r.m.hops} hop${r.m.hops === 1 ? '' : 's'}` }}</span>
                    </template>
                    <template v-if="r.m.direction === 'out'">
                      <Check v-if="r.m.status === 'sent'" class="size-3" aria-label="sent" />
                      <CheckCheck v-else-if="r.m.status === 'acked' || r.m.status === 'delivered'" :class="['size-3.5', r.m.status === 'delivered' ? 'text-brand' : '']" aria-label="acknowledged" />
                      <span v-else-if="r.m.status === 'failed'" class="inline-flex items-center gap-1 text-bad"><CircleAlert class="size-3" />{{ failText(r.m.error) }}</span>
                      <span class="max-sm:hidden">{{ statusText[r.m.status] }}</span>
                    </template>
                  </div>
                </div>
              </div>
            </template>
          </div>

          <form class="border-t border-line-soft p-2.5 sm:p-3" @submit.prevent="send()">
            <div v-if="d && !d.connected" class="mb-2 rounded-lg bg-warn/10 px-3 py-1.5 text-xs text-warn">{{ d.name }} is {{ d.state }}. Messages can be sent once it's connected.</div>
            <div v-if="replyTo" class="mb-2 flex items-center gap-2 rounded-lg bg-sunken px-3 py-1.5 text-xs text-ink-2">
              <Reply class="size-3.5 shrink-0" /><span class="truncate">Replying to {{ nodeLabel(replyTo.from).short }}: {{ replyTo.text }}</span>
              <span class="ml-auto flex shrink-0 gap-1">
                <button v-for="e in ['👍', '❤️', '😂', '👋']" :key="e" type="button" class="rounded px-1 hover:bg-raised" :title="`React ${e}`" :disabled="!d?.connected" @click="send(e, true)">{{ e }}</button>
                <button type="button" class="icon-btn size-6" aria-label="Cancel reply" @click="replyTo = null"><X class="size-3.5" /></button>
              </span>
            </div>
            <div class="flex items-end gap-2">
              <div class="relative min-w-0 flex-1">
                <textarea
                  id="chat-composer"
                  ref="composer"
                  aria-label="Message"
                  v-model="text"
                  rows="1"
                  class="input max-h-32 min-h-9 resize-none pr-14 leading-snug"
                  :placeholder="current_.kind === 'channel' ? `Message #${current_.title}` : `Message ${current_.title}`"
                  @keydown="onKey"
                />
                <span :class="['pointer-events-none absolute bottom-2.5 right-3 text-2xs tabular-nums', bytes > 200 ? 'text-bad' : 'text-ink-3']">{{ bytes }}/200</span>
              </div>
              <button type="submit" class="btn btn-primary h-9 shrink-0 px-3" :disabled="!canSend" aria-label="Send"><Spinner v-if="sending" /><Send v-else class="size-4" /></button>
            </div>
          </form>
        </template>
        <div v-else class="empty flex-1">
          <Hash class="size-8 text-ink-3/60" />
          <p>Pick a channel, or start a direct message.</p>
        </div>
      </section>
    </div>

    <Modal :open="newDm" title="New direct message" :subtitle="`from ${d?.node?.long_name ?? d?.name ?? ''}`" @close="newDm = false">
      <div class="relative mb-3">
        <Search class="pointer-events-none absolute left-3 top-2.5 size-4 text-ink-3" />
        <input id="dm-search" v-model="dmSearch" aria-label="Search nodes" class="input pl-9" placeholder="Search nodes by name or id" autofocus />
      </div>
      <div class="-mx-2 max-h-80 overflow-y-auto">
        <button v-for="n in dmCandidates" type="button" :key="n.node_id" class="flex w-full items-center gap-3 rounded-xl px-2 py-1.5 text-left hover:bg-sunken" @click="startDm(n.node_id)">
          <NodeAvatar :id="n.node_id" :short="n.short_name" size="sm" />
          <span class="min-w-0 flex-1">
            <span class="block truncate text-[13px] font-medium">{{ n.long_name }}</span>
            <span class="mono block text-2xs text-ink-3">{{ n.node_id }} · heard {{ relTime(n.last_heard * 1000, now) }}</span>
          </span>
          <Lock v-if="n.has_public_key" class="size-3.5 text-ink-3" aria-label="has public key" />
        </button>
        <p v-if="!dmCandidates.length" class="empty">No nodes found.</p>
      </div>
    </Modal>
  </div>
</template>
