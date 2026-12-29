<script setup lang="ts">
import { computed, ref, watch, onBeforeUnmount, nextTick } from 'vue'
import { MessagesSquare, GitBranch, History, Link2, ChevronRight } from 'lucide-vue-next'
import { ApiError, enc, scoped, type Client } from '../api'
import { revisionHref } from '../revision'
import { labelFor } from '../labels'
import type { Obj, Snapshot, ReviewRef } from '../types'
import ChangeReview from './ChangeReview.vue'
import ExecutionEvidence from './ExecutionEvidence.vue'
import Button from './ui/button/Button.vue'
import Card from './ui/card/Card.vue'
import Badge from './ui/badge/Badge.vue'

const props = defineProps<{
  base: string
  client: Client
  snapshot: Snapshot
  detail: Obj
  revisions: Obj[]
  activity: Obj | null
  lang: 'en' | 'es'
  fresh: boolean
  writable: boolean
  actor: string
}>()
const emit = defineEmits<{
  fail: [error: unknown]
  recorded: []
  revision: [id: string, version: number]
  review: [request: ReviewRef]
}>()
const tr = (en: string, es: string) => (props.lang === 'en' ? en : es)
const wording = (value: unknown) => labelFor(value, props.lang)
const stamp = (n: number) => new Date(n * 1000).toLocaleString(tr('en-US', 'es-PE'))
const ticket = computed(() => props.detail.ticket)
const scope = computed(() => ticket.value.scope)
const current = computed(
  () => props.writable && !props.detail.read_only && props.revisions[0]?.revision === scope.value.revision,
)
const feed = ref<Obj[]>([]),
  before = ref(0),
  loading = ref(false),
  missing = ref(false),
  stage = ref('')
const entries = computed(() => feed.value.filter((v) => !stage.value || v.phase === stage.value))
const attempts = computed<Obj[]>(() => props.activity?.attempts || [])
const group = computed(() =>
  props.snapshot.phases
    .map((phase) => ({ phase, attempts: attempts.value.filter((a) => a.phase === phase) }))
    .filter((x) => x.attempts.length || feed.value.some((e) => e.phase === x.phase)),
)
const attempt = ref('')
const evidence = ref<HTMLElement | null>(null)
const editor = ref<HTMLElement | null>(null)
const seed = ref<Obj | null>(null)
const focus = computed(() =>
  attempt.value && props.activity
    ? {
        ...props.activity,
        attempts: attempts.value.filter((a) => a.node + ':' + a.attempt === attempt.value),
      }
    : props.activity,
)
function openAttempt(key: string) {
  attempt.value = key
  void nextTick(() => {
    evidence.value?.focus({ preventScroll: true })
    evidence.value?.scrollIntoView({ block: 'start' })
  })
}
function compose(draft?: Obj) {
  if (!current.value || !props.fresh || seed.value) return
  if (
    draft &&
    (draft.revision !== scope.value.revision ||
      draft.revision_digest !== ticket.value.revision_digest ||
      ticket.value.creator !== props.actor)
  )
    return
  seed.value = draft || {}
  void nextTick(() => {
    editor.value?.scrollIntoView({ block: 'start' })
    editor.value?.querySelector('textarea')?.focus({ preventScroll: true })
  })
}
function review(entry: Obj): ReviewRef | null {
  if (entry.action !== 'review_requested' || !entry.review_id || !entry.subject) return null
  return {
    id: entry.review_id,
    subject: entry.subject,
    ticket: scope.value.ticket,
    revision: scope.value.revision,
  }
}
function viewRequest(entry: Obj) {
  const item = review(entry)
  if (item) emit('review', item)
}
let generation = 0
function reset() {
  generation++
  before.value = 0
  feed.value = []
  missing.value = false
  loading.value = false
}
async function read(older = false) {
  if (loading.value || !props.fresh || (older && !before.value)) return
  const { ticket: id, revision: r } = scope.value
  const g = generation,
    cursor = props.snapshot.cursor,
    base = props.base
  const edge = older ? before.value : 0
  loading.value = true
  missing.value = false
  try {
    const value = await props.client.get<Obj>(
      `${base}/tickets/${enc(id)}/thread?revision=${r}&at=${enc(cursor)}` + (edge ? '&before=' + edge : ''),
    )
    if (g !== generation) return
    const s = value.scope
    if (
      !s ||
      scoped(s.workspace, s.project) !== base ||
      s.ticket !== id ||
      s.revision !== r ||
      value.through !== cursor ||
      value.policy_digest !== props.detail.plan.digest ||
      value.revision_digest !== ticket.value.revision_digest ||
      value.execution_authorized !== false ||
      !Array.isArray(value.entries) ||
      value.entries.length > 32 ||
      !Number.isSafeInteger(value.before) ||
      value.before < 0 ||
      (value.before && value.entries[0]?.sequence !== value.before)
    )
      throw new ApiError(410, 'reload_snapshot')
    let last = 0
    for (const item of value.entries) {
      if (
        !Number.isSafeInteger(item.sequence) ||
        item.sequence <= last ||
        item.sequence > props.snapshot.sequence ||
        (edge && item.sequence >= edge)
      )
        throw new ApiError(410, 'reload_snapshot')
      last = item.sequence
    }
    feed.value = older ? [...value.entries, ...feed.value] : value.entries
    before.value = value.before
  } catch (e) {
    if (g !== generation) return
    missing.value = true
    if (e instanceof ApiError && [401, 403, 404].includes(e.status)) emit('fail', e)
  } finally {
    if (g === generation) loading.value = false
  }
}
watch(
  [() => props.snapshot.cursor, () => props.fresh, () => ticket.value.revision_digest],
  () => {
    reset()
    if (props.fresh) void read()
  },
  { immediate: true },
)
watch(current, (enabled) => {
  if (!enabled) seed.value = null
})
onBeforeUnmount(reset)
</script>
<template>
  <Card class="conversation">
    <div class="section-title">
      <h2>{{ tr('Ticket conversation', 'Conversación del ticket') }}</h2>
      <a class="pin" :href="revisionHref(ticket, 'threads')"
        ><Link2 :size="14" />{{ tr('Thread link', 'Enlace al hilo') }} · r{{ scope.revision }}</a
      >
    </div>
    <div class="layout">
      <nav class="outline" :aria-label="tr('Revisions and runs', 'Revisiones y ejecuciones')">
        <strong><History :size="15" />{{ tr('Revisions', 'Revisiones') }}</strong>
        <button
          v-for="r in revisions"
          :key="r.revision"
          :aria-current="r.revision === scope.revision ? 'page' : undefined"
          @click="emit('revision', scope.ticket, r.revision)"
        >
          r{{ r.revision }} · {{ wording(r.admission) }}
        </button>
        <strong><GitBranch :size="15" />{{ tr('Stages and runs', 'Etapas y ejecuciones') }}</strong>
        <button :aria-pressed="!stage" @click="stage = ''">
          {{ tr('All events', 'Todos los eventos') }}
        </button>
        <div v-for="g in group" :key="g.phase">
          <button :aria-pressed="stage === g.phase" @click="stage = g.phase">{{ wording(g.phase) }}</button>
          <button
            v-for="a in g.attempts"
            :key="a.node + ':' + a.attempt"
            class="attempt-child"
            @click="openAttempt(a.node + ':' + a.attempt)"
          >
            <ChevronRight :size="12" /><span
              >{{ a.node }} · #{{ a.attempt
              }}<small>{{ a.model || a.provider }} · {{ wording(a.state) }}</small></span
            >
          </button>
        </div>
      </nav>
      <div class="stack" :aria-busy="loading">
        <p class="muted">
          {{
            tr(
              'Public actions and review messages from the project log. Private agent reasoning and prompts are excluded.',
              'Acciones públicas y mensajes de revisión del registro del proyecto. Se excluyen las instrucciones privadas y el razonamiento de los agentes.',
            )
          }}
        </p>
        <span v-if="!fresh" role="status">{{
          tr('Waiting for a fresh snapshot…', 'Esperando una actualización…')
        }}</span>
        <p v-else-if="missing" role="alert">
          {{
            tr(
              'Conversation unavailable. Refresh the project.',
              'Conversación no disponible. Actualiza el proyecto.',
            )
          }}
          <Button size="sm" @click="read()">{{ tr('Retry', 'Reintentar') }}</Button>
        </p>
        <Button v-if="before" :disabled="loading" size="sm" @click="read(true)">{{
          tr('Earlier records', 'Registros anteriores')
        }}</Button>
        <p v-if="loading" role="status">{{ tr('Reading events…', 'Consultando eventos…') }}</p>
        <p v-else-if="fresh && !entries.length && !missing">
          {{ tr('No recorded entries for this filter.', 'Sin registros para este filtro.') }}
        </p>
        <ol class="records" aria-live="polite" aria-relevant="additions">
          <li
            v-for="e in entries"
            :key="e.sequence"
            :class="['record', { human: e.review_id, own: e.yours }]"
            :data-seq="e.sequence"
          >
            <div class="byline">
              <strong>{{ wording(e.source) }}{{ e.yours ? tr(' · You', ' · Tú') : '' }}</strong>
              <span>{{ wording(e.phase) }}</span>
              <time :title="new Date(e.occurred * 1000).toISOString()">{{ stamp(e.occurred) }}</time>
            </div>
            <div class="actions">
              <span>{{ wording(e.action) }}</span
              ><Badge>{{ wording(e.state) }}</Badge>
            </div>
            <p v-if="e.message">{{ e.message }}</p>
            <p v-if="e.reason">
              <strong>{{ tr('Reason', 'Motivo') }}</strong> · {{ e.reason }}
            </p>
            <div class="question" v-if="e.question">
              <strong>{{ tr('Scope check', 'Validación de alcance') }}</strong>
              <p>{{ wording(e.question) }}</p>
              <div class="actions">
                <Badge v-for="v in e.options" :key="v">{{ wording(v) }}</Badge>
              </div>
            </div>
            <div class="actions">
              <Button v-if="review(e)" :disabled="!fresh" size="sm" @click="viewRequest(e)">{{
                tr('View request', 'Ver solicitud')
              }}</Button>
              <Button
                v-if="current && e.draft_guidance"
                size="sm"
                :disabled="!!seed || !fresh"
                @click="compose(e.draft_guidance)"
                >{{ tr('Resume draft', 'Retomar borrador') }}</Button
              >
              <details>
                <summary>{{ tr('Event', 'Evento') }} #{{ e.sequence }}</summary>
                <code class="break">{{ e.subject }}</code>
              </details>
            </div>
          </li>
        </ol>
        <Button v-if="current && !seed" :disabled="!fresh || missing || loading" @click="compose()"
          ><MessagesSquare :size="16" />{{
            tr('Ask or propose a change', 'Preguntar o proponer un cambio')
          }}</Button
        >
        <div v-if="current && seed" ref="editor" class="composer stack">
          <div class="section-title">
            <strong>{{ tr('Draft for', 'Borrador para') }} r{{ scope.revision }}</strong
            ><Button variant="ghost" size="sm" @click="seed = null">{{
              tr('Discard draft', 'Descartar borrador')
            }}</Button>
          </div>
          <small class="muted">{{
            tr(
              'This preview runs locally against the current policy. It cannot start an agent.',
              'La vista previa evalúa la política vigente de forma local. No puede iniciar un agente.',
            )
          }}</small>
          <ChangeReview
            :client="client"
            :base="base"
            :lang="lang"
            :detail="detail"
            :actor="actor"
            :fresh="fresh && !loading && !missing"
            :writable="current"
            :draft="seed"
            @fail="emit('fail', $event)"
            @recorded="emit('recorded')"
          />
        </div>
      </div>
    </div>
  </Card>
  <Card>
    <div tabindex="-1" ref="evidence" class="attempt-wrapper">
      <div class="section-title">
        <h2>{{ tr('Authorized attempt evidence', 'Evidencia autorizada de intentos') }}</h2>
        <Button v-if="attempt" size="sm" @click="openAttempt('')">{{
          tr('All attempts', 'Todos los intentos')
        }}</Button>
        <Badge v-else>{{ wording(activity?.source) }}</Badge>
      </div>
      <ExecutionEvidence :key="attempt" :detail="detail" :activity="focus" :lang="lang" thread-view />
    </div>
  </Card>
</template>
<style scoped>
.layout {
  display: grid;
  grid-template-columns: minmax(150px, 22%) minmax(0, 1fr);
  gap: 22px;
  margin-top: 16px;
}
.outline {
  display: flex;
  flex-direction: column;
  align-items: stretch;
  gap: 4px;
  border-right: 1px solid var(--border);
  padding-right: 12px;
  overflow-wrap: anywhere;
}
.outline strong,
.pin,
.byline {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  font-size: 12px;
}
.outline strong {
  margin: 8px 0 4px;
  color: var(--muted);
}
.outline button {
  display: flex;
  text-align: start;
  gap: 4px;
  align-items: center;
  width: 100%;
  padding: 8px 10px;
  background: none;
  border: 0;
  border-radius: 8px;
  color: var(--text);
  font-size: 13px;
}
.outline button:hover,
.outline button[aria-pressed='true'],
.outline button[aria-current='page'] {
  background: var(--active);
  color: var(--brand);
}
.outline .attempt-child {
  padding-left: 15px;
}
.attempt-child small {
  display: block;
  color: var(--muted);
}
.records {
  list-style: none;
  margin: 0;
  padding: 0;
  display: grid;
  gap: 14px;
}
.record {
  display: grid;
  gap: 5px;
  border-left: 2px solid var(--border);
  padding: 7px 14px;
  min-width: 0;
  overflow-wrap: anywhere;
}
.record.human {
  border: 1px solid var(--border);
  border-radius: 14px 14px 14px 3px;
  background: var(--input);
  padding: 14px;
}
.record.own {
  background: var(--active);
  border-radius: 14px 14px 3px 14px;
}
.record p {
  margin: 3px 0;
}
.byline,
.record summary {
  color: var(--muted);
  font-size: 12px;
}
.byline strong {
  color: var(--text);
}
.byline time {
  margin-inline-start: auto;
}
.record summary {
  cursor: pointer;
}
.record .actions {
  font-size: 13px;
}
.question {
  border-inline-start: 2px solid var(--brand);
  padding-inline-start: 12px;
}
.composer,
.attempt-wrapper {
  scroll-margin-top: 90px;
}
.composer {
  background: var(--input);
  border-radius: 16px;
  padding: 14px;
}
@media (max-width: 820px) {
  .layout {
    grid-template-columns: minmax(0, 1fr);
    gap: 14px;
  }
  .outline {
    border: 0;
    border-bottom: 1px solid var(--border);
    padding: 0 0 10px;
    display: flex;
    flex-direction: row;
    flex-wrap: wrap;
  }
  .outline strong {
    width: 100%;
    margin-top: 0;
  }
  .outline button {
    width: auto;
  }
}
</style>
