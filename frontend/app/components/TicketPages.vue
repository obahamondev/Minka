<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { ChevronLeft, ChevronRight } from 'lucide-vue-next'
import type { TicketRow } from '../types'
import Button from './ui/button/Button.vue'

const props = defineProps<{ rows: TicketRow[]; lang: 'en' | 'es'; label: string; filter: string }>()
const tr = (en: string, es: string) => (props.lang === 'es' ? es : en)
const size = 32
const page = ref(0)
const pages = computed(() => Math.max(1, Math.ceil(props.rows.length / size)))
watch(
  () => props.filter,
  () => {
    page.value = 0
  },
  { flush: 'sync' },
)
watch(
  pages,
  (n) => {
    page.value = Math.min(n - 1, page.value)
  },
  { flush: 'sync' },
)
const offset = computed(() => page.value * size)
const visible = computed(() => props.rows.slice(offset.value, offset.value + size))
</script>
<template>
  <div
    class="ticket-pages"
    v-if="pages > 1"
    role="group"
    :aria-label="tr('Ticket pages', 'Páginas de tickets') + ' · ' + label"
  >
    <span role="status"
      >{{ offset + 1 }}–{{ offset + visible.length }} {{ tr('of', 'de') }} {{ rows.length }}</span
    >
    <div>
      <Button
        variant="ghost"
        size="sm"
        :disabled="page === 0"
        :aria-label="tr('Previous ticket page', 'Página anterior de tickets')"
        @click="page--"
        ><ChevronLeft :size="16" aria-hidden="true"
      /></Button>
      <select :aria-label="tr('Ticket page', 'Página de tickets')" v-model.number="page">
        <option v-for="p in pages" :value="p - 1" :key="p">{{ p }}</option>
      </select>
      <Button
        variant="ghost"
        size="sm"
        :disabled="page === pages - 1"
        :aria-label="tr('Next ticket page', 'Página siguiente de tickets')"
        @click="page++"
        ><ChevronRight :size="16" aria-hidden="true"
      /></Button>
    </div>
  </div>
  <slot :rows="visible" />
</template>
<style scoped>
.ticket-pages,
.ticket-pages > div {
  display: flex;
  align-items: center;
  gap: 4px;
}
.ticket-pages {
  flex-wrap: wrap;
  justify-content: space-between;
  color: var(--muted);
  font-size: 0.8rem;
  margin: 0.5rem 0;
  min-width: 0;
}
.ticket-pages select {
  min-width: 3.7rem;
  width: auto;
  padding: 0.35rem;
  font-size: 0.825rem;
}
.ticket-pages span {
  font-variant-numeric: tabular-nums;
}
.ticket-pages button {
  padding: 5px;
  min-width: 30px;
  min-height: 30px;
}
</style>
