<script setup>
import { computed, ref, watch } from 'vue'
const props = defineProps({ items: { type: Array, default: () => [] } })
const count = ref(5)
watch(() => props.items, () => { count.value = 5 })
const visible = computed(() => props.items.slice(0, count.value))
const next = computed(() => Math.min(10, props.items.length - count.value))
</script>
<template>
  <div>
    <slot v-for="(item, index) in visible" :key="index" :item="item" />
    <button v-if="next > 0" type="button" class="quiet-button source-more" @click="count += next">
      Показать ещё {{ next }} ({{ visible.length }} из {{ items.length }})
    </button>
  </div>
</template>
<style scoped>
.source-more { margin: 8px 0; min-height: 40px; text-align: left; white-space: normal; }
</style>
