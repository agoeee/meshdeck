<script setup lang="ts">
withDefaults(defineProps<{ size?: number }>(), { size: 36 })
</script>

<template>
  <svg :width="size" :height="size" viewBox="0 0 64 64" aria-hidden="true">
    <defs>
      <linearGradient id="md-logo-g" x1="0" y1="0" x2="1" y2="1">
        <stop offset="0" stop-color="#19b889" />
        <stop offset="1" stop-color="#0b6e74" />
      </linearGradient>
    </defs>
    <rect width="64" height="64" rx="15" fill="url(#md-logo-g)" />
    <g stroke="#fff" stroke-width="3" stroke-linecap="round" opacity=".7">
      <path d="M20 22 32 15l12 7M20 22v14M44 22v14M20 36l12 9 12-9M32 15v30" />
    </g>
    <g fill="#fff">
      <circle cx="32" cy="15" r="4.2" />
      <circle cx="20" cy="22" r="4.2" />
      <circle cx="44" cy="22" r="4.2" />
      <circle cx="20" cy="36" r="4.2" />
      <circle cx="44" cy="36" r="4.2" />
      <circle cx="32" cy="45" r="4.6" />
    </g>
    <rect x="18" y="50" width="28" height="4" rx="2" fill="#fff" opacity=".85" />
  </svg>
</template>
