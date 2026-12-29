<script setup lang="ts">
import { labelFor } from '../labels'
import { ref, nextTick, watch, onBeforeUnmount } from 'vue'
import { ArrowRightLeft, X } from 'lucide-vue-next'
import { ApiError, enc, type Client } from '../api'
import type { Obj, TicketRow } from '../types'
import Badge from './ui/badge/Badge.vue'
import Button from './ui/button/Button.vue'
import ChangeReview from './ChangeReview.vue'

const props = defineProps<{
  client: Client
  base: string
  actor: string
  lang: 'en' | 'es'
  fresh: boolean
  tickets: TicketRow[]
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
  seq++
})
function recorded() {
  close()
  emit('recorded')
}
</script>
<template>
  <div class="kanban">
    <section
      v-for="(s, i) in stages"
      :key="s"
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
      <article v-for="t in group(s)" :key="t.ticket" :class="{ moving: t.ticket === moving }">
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
