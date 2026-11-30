<script setup>
defineProps({ name: { type: String, required: true } })

const shapes = {
  Сеть: 'M3 6l6-3 6 3 6-3v15l-6 3-6-3-6 3V6ZM9 3v15M15 6v15',
  Реестр: 'M4 21V8l8-4 8 4v13M2 21h20M9 21v-7h6v7M9 10h.01M15 10h.01',
  Учёт: 'M13 2 4 14h7l-1 8 10-12h-7l1-8Z',
  Аналитика: 'M4 4v16h16M8 15l4-4 3 2 5-6',
  Эксплуатация: 'M9 5H6a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7a2 2 0 0 0-2-2h-3M9 4a2 2 0 0 1 2-2h2a2 2 0 0 1 2 2v2H9V4ZM8 14l2 2 5-5',
  Администрирование: 'M12 22s7-3 7-9V5l-7-3-7 3v8c0 6 7 9 7 9ZM9 12l2 2 4-4',
}
</script>

<template>
  <svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="1.7"
       stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" focusable="false">
    <path :d="shapes[name]" />
  </svg>
</template>
