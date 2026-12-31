<script setup lang="ts">
import { ChevronLeft, ChevronRight, Flag } from 'lucide-vue-next'
import type { ReviewIndex, ReviewRef, TicketRow } from '../types'
import { reviewTitle } from '../reviewQueue'
import { labelFor } from '../labels'
import Button from './ui/button/Button.vue'
import Badge from './ui/badge/Badge.vue'

const props = defineProps<{
  page: ReviewIndex
  titles: ReadonlyMap<string, TicketRow>
  lang: 'en' | 'es'
  busy: boolean
  fresh: boolean
}>()
const emit = defineEmits<{ open: [row: ReviewRef]; page: [offset: number] }>()
const tr = (en: string, es: string) => (props.lang === 'es' ? es : en)
const when = (n: number) =>
  new Date(n * 1000).toLocaleString(props.lang === 'es' ? 'es-PE' : 'en-US', {
    dateStyle: 'medium',
    timeStyle: 'short',
  })
const tone = (state: string) =>
  state === 'approved' || state === 'answered'
    ? 'success'
    : state === 'pending'
      ? 'warning'
      : ['expired', 'rejected'].includes(state)
        ? 'danger'
        : 'neutral'
</script>
<template>
  <section v-if="page.total" :aria-busy="busy" :aria-label="tr('Ticket requests', 'Solicitudes de tickets')">
    <p class="muted">
      {{
        tr(
          'Pending requests with recorded risks come first. The nearest deadlines appear first in each group.',
          'Primero aparecen las solicitudes pendientes con riesgos registrados. Cada grupo se ordena por vencimiento más próximo.',
        )
      }}
    </p>
    <div class="queue-nav" v-if="page.total > page.limit">
      <span role="status"
        >{{ page.offset + 1 }}–{{ page.offset + page.requests.length }} {{ tr('of', 'de') }}
        {{ page.total }}</span
      >
      <div class="actions">
        <Button
          size="sm"
          :disabled="!fresh || busy || !page.offset"
          @click="emit('page', page.offset - page.limit)"
          ><ChevronLeft :size="16" aria-hidden="true" />{{
            tr('Previous requests', 'Solicitudes anteriores')
          }}</Button
        >
        <Button
          size="sm"
          :disabled="!fresh || busy || page.offset + page.limit >= page.total"
          @click="emit('page', page.offset + page.limit)"
          >{{ tr('Next requests', 'Siguientes solicitudes') }}<ChevronRight :size="16" aria-hidden="true"
        /></Button>
      </div>
    </div>
    <ul class="flat-list">
      <li v-for="r in page.requests" :key="r.id">
        <button type="button" class="ticket-row" :disabled="busy || !fresh" @click="emit('open', r)">
          <div>
            <strong>{{ reviewTitle(r, titles) || labelFor(r.kind, lang) }}</strong>
            <small v-if="reviewTitle(r, titles)">{{ labelFor(r.kind, lang) }}</small>
            <small class="mono">{{ r.ticket.slice(0, 12) }} · r{{ r.revision }}</small>
            <small v-if="r.recorded_risk" class="risk"
              ><Flag :size="13" aria-hidden="true" /> {{ tr('Risk recorded', 'Riesgo registrado') }}</small
            >
          </div>
          <Badge :tone="tone(r.status)">{{ labelFor(r.status, lang) }}</Badge>
          <small
            >{{ tr('Deadline', 'Vencimiento')
            }}<time :datetime="new Date(r.expires * 1000).toISOString()">{{ when(r.expires) }}</time></small
          >
          <ChevronRight :size="16" aria-hidden="true" />
        </button>
      </li>
    </ul>
  </section>
</template>
<style scoped>
.queue-nav {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
  justify-content: space-between;
  align-items: center;
  font-size: 0.85rem;
}
time {
  display: block;
  color: var(--text);
}
.risk {
  margin-top: 0.25rem;
  color: var(--text);
}
.risk svg {
  vertical-align: middle;
}
</style>
