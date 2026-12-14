<script setup lang="ts">
// One protobuf field as a form control; messages recurse into a group.
import { computed, ref } from 'vue'
import { Eye, EyeOff } from '@lucide/vue'
import type { SchemaField } from '@/api/types'
import Toggle from '@/components/ui/Toggle.vue'
import { fieldHint, fieldLabel, enumLabel } from '@/lib/config'

const props = defineProps<{ field: SchemaField; obj: Record<string, unknown>; section: string }>()
const f = computed(() => props.field)
const reveal = ref(false)

const value = computed({
  get: () => props.obj[f.value.name],
  set: (v) => {
    props.obj[f.value.name] = v
  },
})
const listText = computed({
  get: () => (Array.isArray(value.value) ? (value.value as unknown[]).join(', ') : ''),
  set: (s: string) => {
    const parts = s.split(/[\s,]+/).filter(Boolean)
    value.value = f.value.kind === 'string' || f.value.kind === 'enum' || f.value.kind === 'bytes' ? parts : parts.map((p) => Number(p)).filter((n) => Number.isFinite(n))
  },
})
const numberValue = computed({
  get: () => (value.value === undefined || value.value === null ? '' : Number(value.value)),
  set: (v: number | string) => {
    value.value = v === '' ? 0 : Number(v)
  },
})
const nested = computed(() => {
  if (f.value.kind !== 'message') return null
  if (!props.obj[f.value.name] || typeof props.obj[f.value.name] !== 'object') props.obj[f.value.name] = {}
  return props.obj[f.value.name] as Record<string, unknown>
})
const id = computed(() => `cf-${props.section}-${f.value.name}`)
const hint = computed(() => fieldHint(props.section, f.value.name))
</script>

<template>
  <fieldset v-if="f.kind === 'message' && nested && !f.repeated" class="col-span-full rounded-xl border border-line-soft p-3">
    <legend class="eyebrow px-1">{{ fieldLabel(f.name) }}</legend>
    <div class="grid gap-x-5 gap-y-3 sm:grid-cols-2">
      <ConfigField v-for="sub in f.fields" :key="sub.name" :field="sub" :obj="nested" :section="`${section}.${f.name}`" />
    </div>
  </fieldset>

  <div v-else-if="f.kind === 'bool' && !f.repeated" class="flex items-start justify-between gap-3 rounded-xl px-1 py-1">
    <label :for="id" class="min-w-0">
      <span class="block text-[13px] font-medium text-ink">{{ fieldLabel(f.name) }}</span>
      <span v-if="hint" class="block text-xs text-ink-3">{{ hint }}</span>
    </label>
    <Toggle :id="id" :model-value="!!value" :label="fieldLabel(f.name)" @update:model-value="value = $event" />
  </div>

  <div v-else>
    <label :for="id" class="label">{{ fieldLabel(f.name) }}</label>
    <select v-if="f.kind === 'enum' && !f.repeated" :id="id" v-model="value" class="input">
      <option v-for="e in f.enum" :key="e" :value="e">{{ enumLabel(e) }}</option>
    </select>
    <input v-else-if="(f.kind === 'int' || f.kind === 'uint' || f.kind === 'float') && !f.repeated" :id="id" v-model="numberValue" class="input tabular-nums" type="number" :step="f.kind === 'float' ? 'any' : 1" :min="f.kind === 'uint' ? 0 : undefined" />
    <div v-else-if="f.kind === 'bytes' && !f.repeated" class="relative">
      <input :id="id" :value="f.secret && !reveal ? '••••••••••••••••••••••••••••••••' : String(value ?? '')" class="input mono pr-9 text-xs" readonly />
      <button v-if="f.secret" type="button" class="icon-btn absolute right-0.5 top-0.5" :aria-label="reveal ? 'Hide' : 'Show'" @click="reveal = !reveal">
        <EyeOff v-if="reveal" class="size-3.5" /><Eye v-else class="size-3.5" />
      </button>
    </div>
    <input v-else-if="f.repeated" :id="id" v-model="listText" class="input mono text-xs" :readonly="f.kind === 'bytes' || f.kind === 'message'" />
    <input v-else :id="id" v-model="value" class="input" type="text" />
    <p v-if="hint" class="hint">{{ hint }}</p>
    <p v-else-if="f.repeated" class="hint">Comma-separated list</p>
  </div>
</template>
