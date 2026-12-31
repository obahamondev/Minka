<script setup lang="ts">
import { computed } from 'vue'
import { Clock3, Fingerprint, ArrowUpRight } from 'lucide-vue-next'
import { labelFor } from '../labels'
import type { Inbox } from '../types'
import { recordedOutcome, reviewHint } from '../reviewQueue'
const props = defineProps<{
  request: Inbox
  lang: 'en' | 'es'
  actor: string
  fresh: boolean
  options: string[]
  thread: string
}>()
const tr = (en: string, es: string) => (props.lang === 'en' ? en : es)
const state = computed(() => reviewHint(props.request, props.actor, props.options, props.fresh))
const outcome = computed(() => recordedOutcome(props.request))
const iso = (v: number) => new Date(v * 1000).toISOString()
const when = (v: number) =>
  new Date(v * 1000).toLocaleString(props.lang === 'es' ? 'es-PE' : 'en-US', {
    year: 'numeric',
    month: 'short',
    day: 'numeric',
    hour: 'numeric',
    minute: '2-digit',
    second: '2-digit',
    timeZoneName: 'short',
  })
const deadline = computed(() => iso(props.request.expires))
const events = computed(() => {
  const h = props.request.history
  if (!h) return []
  const stamps = [{ ...h.requested, label: tr('Requested', 'Solicitada') }]
  if (h.decided && outcome.value)
    stamps.push({ ...h.decided, label: labelFor(props.request.status, props.lang) })
  return stamps
})
const guidance = computed(
  () =>
    ({
      sync: tr(
        'Waiting for the current project snapshot. Decisions are paused.',
        'Esperando la versión actual del proyecto. Las decisiones están en pausa.',
      ),
      expired: tr(
        'The review window closed. This request can no longer be used. Check the latest ticket revision.',
        'Venció el plazo. Esta solicitud ya no admite decisiones. Revisa la versión actual del ticket.',
      ),
      superseded: tr(
        'A newer change closed this request. Review the current ticket before taking action.',
        'Un cambio posterior cerró la solicitud. Consulta el ticket actual antes de continuar.',
      ),
      independent: tr(
        'Another reviewer must decide. You created this request. An authorized owner or administrator must review it.',
        'Otra persona debe decidir. Creaste esta solicitud. Debe revisarla un propietario o administrador autorizado.',
      ),
      input: tr(
        'Your input is needed. Answer the question to prepare a follow-up for review.',
        'Se necesita tu respuesta para preparar el siguiente paso de revisión.',
      ),
      waiting: tr(
        'Waiting for the ticket creator to answer.',
        'Se espera la respuesta de quien creó el ticket.',
      ),
      review: tr(
        'Review the exact request and its impact. The server checks permissions and the deadline again when you decide.',
        'Revisa la solicitud exacta y su impacto. Al decidir, el servidor volverá a comprobar permisos y plazo.',
      ),
      rejectOnly: tr(
        'The server permits rejection only. Check the current project rules and ticket budget.',
        'El servidor solo permite rechazar. Consulta las reglas actuales del proyecto y el presupuesto del ticket.',
      ),
      readOnly: tr(
        'Read only. Check your project role and the current revision.',
        'Solo lectura. Comprueba tu rol en el proyecto y la revisión vigente.',
      ),
      history: tr(
        'This record preserves the decision on the original request. Execution and release require separate authorization.',
        'El registro conserva la decisión sobre la solicitud original. La ejecución y el despliegue requieren autorizaciones aparte.',
      ),
    })[state.value],
)
</script>
<template>
  <section class="decision-brief" :aria-label="tr('Review context', 'Contexto de la revisión')">
    <p class="guide" role="status" :data-review="state">{{ guidance }}</p>
    <div class="outcome" v-if="state === 'history' && outcome">
      <strong>{{ tr('Recorded reason', 'Motivo registrado') }}</strong>
      <p dir="auto">{{ outcome.reason }}</p>
      <template v-if="outcome.reply">
        <strong>{{ tr('Recorded answer', 'Respuesta registrada') }}</strong>
        <p dir="auto">{{ outcome.reply }}</p>
      </template>
    </div>
    <p v-else-if="state === 'history'" class="text-warning" role="alert">
      {{
        tr(
          'No matching decision details. Check the original record.',
          'Los detalles no coinciden. Comprueba el registro original.',
        )
      }}
    </p>
    <ol
      v-if="events.length"
      class="review-stamps"
      :aria-label="tr('Review events', 'Eventos de la revisión')"
    >
      <li v-for="event in events" :key="event.sequence" :data-review-seq="event.sequence">
        <strong
          >{{ event.label }} <span class="mono">#{{ event.sequence }}</span></strong
        >
        <time :datetime="iso(event.occurred)">{{ when(event.occurred) }}</time>
      </li>
    </ol>
    <div class="deadline">
      <Clock3 :size="15" aria-hidden="true" /><span>{{ tr('Review deadline', 'Plazo de revisión') }}</span>
      <time :datetime="deadline">{{ when(request.expires) }}</time>
    </div>
    <a
      v-if="thread && fresh"
      class="revision-source"
      :href="thread"
      target="_blank"
      rel="noopener noreferrer"
    >
      {{ tr('View thread', 'Abrir hilo') }} · r{{ request.revision }}
      <ArrowUpRight :size="16" aria-hidden="true" />
    </a>
    <details>
      <summary>
        <Fingerprint :size="16" aria-hidden="true" />
        {{ tr('People and request identifiers', 'Participantes e identificadores') }}
      </summary>
      <dl>
        <dt>{{ tr('Requested by', 'Solicitante') }}</dt>
        <dd>{{ request.author }}</dd>
        <template v-if="request.responder && outcome">
          <dt>{{ tr('Responded by', 'Respondió') }}</dt>
          <dd>{{ request.responder }}</dd>
        </template>
        <dt>{{ tr('Ticket', 'Ticket') }}</dt>
        <dd>{{ request.ticket }}</dd>
        <dt>{{ tr('Request', 'Solicitud') }}</dt>
        <dd>{{ request.id }}</dd>
        <dt>{{ tr('Exact subject', 'Huella de la solicitud') }}</dt>
        <dd>{{ request.subject }}</dd>
        <dt>{{ tr('Deadline in UTC', 'Plazo en UTC') }}</dt>
        <dd>{{ deadline }}</dd>
        <template v-if="request.history"
          ><dt>{{ tr('Revision digest', 'Huella de la revisión') }}</dt>
          <dd>{{ request.history.revision_digest }}</dd></template
        >
      </dl>
    </details>
  </section>
</template>
<style scoped>
.decision-brief {
  display: grid;
  gap: 12px;
  margin-bottom: 20px;
  overflow-wrap: anywhere;
}
.guide,
.outcome {
  margin: 0;
  padding: 12px 14px;
  color: var(--text);
  background: var(--active);
  border-radius: 9px;
  border-inline-start: 3px solid var(--brand);
}
.guide:is(
  [data-review='expired'],
  [data-review='superseded'],
  [data-review='rejectOnly'],
  [data-review='sync'],
  [data-review='readOnly']
) {
  background: var(--bg);
  border-color: var(--warn);
}
.outcome {
  border: 1px solid var(--border);
  background: var(--bg);
}
.outcome p {
  margin: 3px 0 0;
  white-space: pre-wrap;
}
.outcome strong {
  font-size: 0.88rem;
}
.outcome strong:not(:first-child) {
  display: block;
  margin-top: 12px;
}
.review-stamps {
  list-style: none;
  margin: 0;
  padding: 0;
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(230px, 100%), 1fr));
  gap: 10px;
}
.review-stamps li {
  padding-inline-start: 11px;
  border-inline-start: 2px solid var(--brand2);
  font-size: 0.86rem;
  min-width: 0;
}
.review-stamps li:last-child:not(:first-child) {
  border-color: var(--brand);
}
.review-stamps .mono {
  color: var(--brand);
  font-size: 0.8rem;
}
.review-stamps time {
  display: block;
  font-size: 0.82rem;
  color: var(--muted);
}
.revision-source {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  justify-self: start;
  color: var(--brand);
  font-weight: 700;
}
.deadline {
  display: flex;
  align-items: center;
  gap: 4px 7px;
  flex-wrap: wrap;
  font-size: 0.86rem;
  color: var(--muted);
}
time {
  margin-inline-start: auto;
  color: var(--text);
  font-variant-numeric: tabular-nums;
}
summary {
  cursor: pointer;
  color: var(--brand);
  font-weight: 700;
}
summary svg {
  vertical-align: middle;
}
dl {
  display: grid;
  grid-template-columns: minmax(100px, 0.43fr) minmax(0, 1fr);
  gap: 7px 16px;
  font-size: 0.8rem;
  margin: 12px 0 0;
}
dt {
  color: var(--muted);
}
dd {
  margin: 0;
  font-family: 'JetBrains Mono Variable', monospace;
}
@media (max-width: 530px) {
  dl {
    display: block;
  }
  dd {
    margin-bottom: 7px;
  }
  time {
    width: 100%;
    margin: 0;
  }
}
</style>
