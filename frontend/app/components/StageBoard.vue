<script setup lang="ts">
import { labelFor } from '../labels'
import { ref, nextTick, watch, onBeforeUnmount, onMounted, computed } from 'vue'
import { ArrowRightLeft, X, Columns3, List, ChevronLeft, ChevronRight } from 'lucide-vue-next'
import { ApiError, enc, type Client } from '../api'
import type { Obj, TicketRow } from '../types'
import Badge from './ui/badge/Badge.vue'
import Button from './ui/button/Button.vue'
import TicketPages from './TicketPages.vue'
import ChangeReview from './ChangeReview.vue'

const props = defineProps<{
  client: Client
  base: string
  actor: string
  lang: 'en' | 'es'
  fresh: boolean
  tickets: TicketRow[]
  filter: string
  stages: string[]
  labels: string[]
  tone: (v: any) => 'success' | 'warning' | 'danger' | 'neutral'
}>()
const emit = defineEmits<{ inspect: [row: TicketRow]; fail: [reason: unknown]; recorded: [] }>()
const wording = (value: unknown) => labelFor(value, props.lang)
const tr = (en: string, es: string) => (props.lang === 'en' ? en : es)
const modal = ref<HTMLDialogElement | null>(null)
const detail = ref<Obj | null>(null)
const target = ref(''),
  moving = ref(''),
  over = ref(''),
  loading = ref(false)
const board = ref<HTMLElement | null>(null)
const compact = ref(false)
const left = ref(false),
  right = ref(false)
const overflow = computed(() => !compact.value && (left.value || right.value))
let resize: ResizeObserver | undefined
function measure() {
  const box = board.value
  left.value = !!box && box.scrollLeft > 1
  right.value = !!box && box.scrollLeft + box.clientWidth < box.scrollWidth - 1
}
onMounted(() => {
  compact.value = window.matchMedia('(max-width:530px)').matches
  resize = new ResizeObserver(measure)
  if (board.value) resize.observe(board.value)
  measure()
})
watch(compact, async () => {
  await nextTick()
  board.value?.scrollTo({ left: 0, behavior: 'instant' })
  measure()
})
function pan(dir: number) {
  const box = board.value
  const lane = box?.querySelector<HTMLElement>('.kanban-col')
  if (!box || !lane) return
  const delta = lane.getBoundingClientRect().width + (parseFloat(getComputedStyle(box).columnGap) || 0)
  box.scrollBy({
    left: dir * delta,
    behavior: matchMedia('(prefers-reduced-motion:reduce)').matches ? 'instant' : 'smooth',
  })
}
function moveKeys(e: KeyboardEvent) {
  const box = board.value
  if (!box || e.target !== box || compact.value || e.altKey || e.metaKey || e.ctrlKey) return
  if (e.key === 'ArrowRight' || e.key === 'ArrowLeft') pan(e.key === 'ArrowLeft' ? -1 : 1)
  else if (e.key === 'Home' || e.key === 'End') box.scrollLeft = e.key === 'Home' ? 0 : box.scrollWidth
  else return
  e.preventDefault()
}
let seq = 0
const allowed = (r: TicketRow) =>
  !!r.can_preview_transition && !r.read_only && props.actor === r.creator && props.fresh
const group = (id: string) => props.tickets.filter((r) => r.phase === id)
const clearDrag = () => {
  over.value = ''
  moving.value = ''
}
function close() {
  seq++
  modal.value?.close()
  detail.value = null
  target.value = ''
  loading.value = false
  clearDrag()
}
function start(e: DragEvent, r: TicketRow) {
  if (!allowed(r) || !e.dataTransfer) {
    e.preventDefault()
    return
  }
  moving.value = r.ticket
  e.dataTransfer.effectAllowed = 'move'
  // Never put ticket text or access information in the public drag payload.
  e.dataTransfer.setData('application/x-minka-local', 'request')
}
function drag(e: DragEvent, to: string) {
  if (!moving.value) return
  e.preventDefault()
  over.value = to
}
async function request(row: TicketRow, to: string) {
  if (!allowed(row) || loading.value || !props.stages.includes(to)) return
  const n = ++seq
  loading.value = true
  target.value = to
  await nextTick()
  if (n !== seq) return
  modal.value?.showModal()
  try {
    const d = await props.client.get<Obj>(`${props.base}/tickets/${enc(row.ticket)}`)
    if (n !== seq) return
    if (
      d.ticket?.creator !== props.actor ||
      d.ticket.scope.revision !== row.revision ||
      d.phase !== row.phase ||
      d.run_version !== row.run_version ||
      d.plan?.digest !== row.policy_digest ||
      d.read_only
    )
      throw new ApiError(409, 'review_current_version')
    detail.value = d
  } catch (e) {
    if (n === seq) {
      close()
      emit('fail', e)
    }
  } finally {
    if (n === seq) loading.value = false
  }
}
function drop(to: string) {
  const row = props.tickets.find((v) => v.ticket === moving.value)
  clearDrag()
  if (row) void request(row, to)
}
watch(
  () => props.tickets,
  (rows) => {
    if (!detail.value) return
    const r = rows.find((v) => v.ticket === detail.value?.ticket.scope.ticket)
    if (
      !r ||
      r.creator !== props.actor ||
      !r.can_preview_transition ||
      r.run_version !== detail.value.run_version ||
      r.revision !== detail.value.ticket.scope.revision ||
      r.policy_digest !== detail.value.plan.digest
    )
      close()
  },
)
onBeforeUnmount(() => {
  resize?.disconnect()
  seq++
})
function recorded() {
  close()
  emit('recorded')
}
</script>
<template>
  <div class="lane-actions">
    <div class="switch" role="group" :aria-label="tr('Board layout', 'Vista del tablero')">
      <button type="button" :aria-pressed="!compact" @click="compact = false">
        <Columns3 :size="15" aria-hidden="true" />{{ tr('Columns', 'Columnas') }}
      </button>
      <button type="button" :aria-pressed="compact" @click="compact = true">
        <List :size="15" aria-hidden="true" />{{ tr('Stage list', 'Lista por etapas') }}
      </button>
    </div>
    <div v-if="overflow" class="switch">
      <button
        type="button"
        :disabled="!left"
        :aria-label="tr('Show previous stages', 'Mostrar etapas anteriores')"
        @click="pan(-1)"
      >
        <ChevronLeft :size="16" />
      </button>
      <button
        type="button"
        :disabled="!right"
        :aria-label="tr('Show next stages', 'Mostrar etapas siguientes')"
        @click="pan(1)"
      >
        <ChevronRight :size="16" />
      </button>
    </div>
  </div>
  <div
    ref="board"
    class="kanban"
    :class="{ 'stage-list': compact }"
    role="region"
    :aria-label="tr('Ticket stages', 'Etapas del ticket')"
    :tabindex="overflow ? 0 : undefined"
    @scroll.passive="measure"
    @keydown="moveKeys"
  >
    <section
      v-for="(s, i) in stages"
      :key="s"
      :aria-label="labels[i]"
      :class="['kanban-col', `phase-${i}`, { dropping: over === s }]"
      @dragover="drag($event, s)"
      @drop.prevent="drop(s)"
      @dragleave.self="over = ''"
    >
      <div class="col-heading">
        <span class="phase-dot" /><strong>{{ labels[i] }}</strong
        ><Badge>{{ group(s).length }}</Badge>
      </div>
      <div v-if="!group(s).length" class="column-empty">{{ tr('No tickets', 'Sin tickets') }}</div>
      <TicketPages
        v-else
        :rows="group(s)"
        :lang="lang"
        :label="labels[i] || s"
        :filter="filter"
        v-slot="{ rows }"
      >
        <article v-for="t in rows" :key="t.ticket" :class="{ moving: t.ticket === moving }">
          <button
            class="kanban-ticket"
            :draggable="allowed(t)"
            @dragstart="start($event, t)"
            @dragend="clearDrag"
            @click="emit('inspect', t)"
          >
            <strong>{{ t.title }}</strong>
            <span class="mono">r{{ t.revision }} · {{ t.ticket.slice(0, 9) }}</span>
            <Badge :tone="tone(t.run_state || t.admission)">{{ wording(t.run_state || t.admission) }}</Badge>
          </button>
          <button
            v-if="t.can_preview_transition && t.creator === actor && !t.read_only"
            class="ask-stage"
            :disabled="!allowed(t)"
            @click="request(t, t.phase)"
          >
            <ArrowRightLeft :size="13" />{{ tr('Review stage', 'Revisar etapa') }}
          </button>
          <small v-else-if="t.read_only">{{ tr('Read only', 'Solo lectura') }}</small>
        </article>
      </TicketPages>
    </section>
  </div>
  <p class="muted">
    {{
      tr(
        'Drag your ticket or choose Review stage to request a change. Only the engine can advance it.',
        'Arrastra tu ticket o elige Revisar etapa para solicitar un cambio. Solo el motor puede avanzar el ticket.',
      )
    }}
  </p>
  <dialog v-if="target" class="modal" ref="modal" aria-labelledby="stage-heading" @cancel.prevent="close">
    <div class="section-title">
      <h2 id="stage-heading">{{ tr('Stage change request', 'Solicitud de cambio de etapa') }}</h2>
      <Button size="sm" @click="close" :aria-label="tr('Close request', 'Cerrar solicitud')"
        ><X :size="18"
      /></Button>
    </div>
    <p v-if="loading" role="status">{{ tr('Checking current revision…', 'Consultando la revisión…') }}</p>
    <template v-else-if="detail">
      <p>
        <strong>{{ detail.ticket.draft.title }}</strong> · r{{ detail.ticket.scope.revision }}
      </p>
      <p class="muted">
        {{
          tr(
            'The current phase stays in place during review.',
            'La etapa actual se mantiene durante la revisión.',
          )
        }}
      </p>
      <ChangeReview
        :client="client"
        :base="base"
        :lang="lang"
        :actor="actor"
        :detail="detail"
        :target="target"
        :stages="stages"
        :labels="labels"
        :fresh="fresh"
        writable
        @fail="emit('fail', $event)"
        @recorded="recorded"
      />
    </template>
  </dialog>
</template>
<style scoped>
.lane-actions,
.switch,
.switch button {
  display: flex;
  align-items: center;
}
.lane-actions {
  justify-content: space-between;
  gap: 0.45rem;
  flex-wrap: wrap;
  margin: 0.8rem 0;
}
.switch {
  gap: 0.12rem;
  padding: 3px;
  border-radius: 0.7rem;
  background: var(--input);
  border: 1px solid var(--border);
}
.switch button {
  border: 0;
  background: transparent;
  color: var(--muted);
  font: inherit;
  font-size: 0.77rem;
  line-height: 1.3;
  min-height: 2rem;
  min-width: 2.1rem;
  justify-content: center;
  padding: 0.4rem 0.66rem;
  border-radius: 0.5rem;
  gap: 0.38rem;
}
.switch button:is(:hover, :focus-visible):not(:disabled) {
  color: var(--text);
}
.switch button[aria-pressed='true'] {
  background: var(--active);
  color: var(--brand);
  font-weight: 700;
}
.switch button:disabled {
  opacity: 0.45;
  cursor: default;
}
.kanban {
  overscroll-behavior-x: contain;
}
.kanban:focus-visible {
  outline-offset: 3px;
}
.kanban-col .col-heading strong {
  min-width: 0;
  overflow-wrap: anywhere;
}
.kanban-ticket .badge {
  justify-self: start;
}
.stage-list {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  overflow: visible;
  padding-bottom: 0;
  container-type: inline-size;
}
.stage-list .kanban-col {
  min-height: 0;
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  align-items: start;
  gap: 0.6rem;
  border: 1px solid var(--border);
  border-left: 3px solid var(--phase);
  padding: 0.65rem 0.8rem;
}
.stage-list .col-heading {
  margin: 0;
  min-width: 0;
}
.stage-list article {
  min-width: 0;
  display: flex;
  align-items: center;
  gap: 0.65rem;
  flex-wrap: wrap;
}
.stage-list .kanban-ticket {
  margin: 0;
  flex: 1 1 11rem;
  min-width: 0;
}
.stage-list .ask-stage {
  width: auto;
  padding: 0.45rem 0.72rem;
}
.stage-list .column-empty {
  padding: 0.45rem;
  border-style: none;
  text-align: left;
}
@container (min-width:540px) {
  .stage-list .kanban-col {
    grid-template-columns: minmax(130px, 22%) minmax(0, 1fr);
    column-gap: 1rem;
  }
  .stage-list article {
    grid-column: 2;
  }
  .stage-list .kanban-ticket {
    grid-template-columns: minmax(0, 1fr) auto;
    align-items: center;
  }
  .stage-list .kanban-ticket .badge {
    grid-row: 1 / 3;
    grid-column: 2;
  }
}
@media (max-width: 530px) {
  .switch button {
    min-height: 2.5rem;
    min-width: 2.5rem;
  }
}

.kanban-col {
  border-top: 3px solid var(--phase);
}
.dropping {
  outline: 2px solid var(--phase);
  outline-offset: -2px;
  background: var(--active);
}
.moving {
  opacity: 0.58;
}
.kanban-ticket[draggable='true'] {
  cursor: grab;
}
.ask-stage {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 5px;
  padding: 9px 2px;
  width: 100%;
  border: 1px solid var(--border);
  background: var(--surface);
  color: var(--brand);
  font-size: 11px;
  font-weight: 750;
  border-radius: 8px;
}
.ask-stage:hover {
  background: var(--active);
}
.kanban + p {
  font-size: 12px;
  margin: 14px 0 0;
}
</style>
