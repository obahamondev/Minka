<script setup lang="ts">
import { computed, ref, onBeforeUnmount, watch } from 'vue'
import { ApiError, enc, type Client } from '../api'
import type { Obj } from '../types'
import Button from './ui/button/Button.vue'
import ImpactDetails from './ImpactDetails.vue'
import { designDraft } from '../artifact'
import { waitForProjection } from '../draftGate'

const props = defineProps<{
  client: Client
  base: string
  lang: 'en' | 'es'
  detail: Obj
  actor: string
  fresh: boolean
  writable: boolean
  draft?: Obj
  target?: string
  stages?: string[]
  labels?: string[]
}>()
const emit = defineEmits<{ fail: [error: unknown]; recorded: [] }>()
const tr = (en: string, es: string) => (props.lang === 'en' ? en : es)
const message = ref(''),
  reason = ref(''),
  criteria = ref(''),
  node = ref(''),
  design = ref(''),
  to = ref(props.target || '')
const adopt = ref(false),
  title = ref(''),
  context = ref(''),
  requirements = ref(''),
  revised = ref('')
const lines = (text: string) =>
  text
    .split('\n')
    .map((line) => line.trim())
    .filter(Boolean)
const source = computed(() => props.detail.tracker_change)
const tracked = computed(() => props.detail.plan.config.tracker !== 'local')
const replacement = computed(() => ({
  title: title.value.trim(),
  context: context.value.trim(),
  requirements: lines(requirements.value),
  criteria: lines(revised.value),
}))
const complete = computed(() => {
  if (!adopt.value) return true
  const d = replacement.value,
    b = source.value?.before
  return (
    b &&
    d.title &&
    d.context &&
    d.requirements.length &&
    d.criteria.length &&
    (d.title !== b.title ||
      d.context !== b.context ||
      JSON.stringify(d.requirements) !== JSON.stringify(b.requirements) ||
      JSON.stringify(d.criteria) !== JSON.stringify(b.criteria))
  )
})
const review = ref<Obj | null>(null),
  locked = ref<Obj | null>(null)
const pending = ref(false),
  accepted = ref(false),
  error = ref(''),
  needsDesign = ref(false)
const creator = computed(() => props.detail.ticket.creator === props.actor)
const ticket = computed(() => props.detail.ticket)
const transition = computed(() => props.target !== undefined)
// Never restore a preview, signature, acceptance or candidate. Even a
// server-projected draft must be reviewed under the current ticket scope.
const initial = props.draft
if (
  initial &&
  !transition.value &&
  creator.value &&
  initial.revision === ticket.value.scope.revision &&
  initial.revision_digest === ticket.value.revision_digest
) {
  message.value = initial.message || ''
  reason.value = initial.justification || ''
  if (!tracked.value) {
    node.value = initial.restart_node || ''
    criteria.value = initial.after?.join('\n') || ''
  }
}
const endpoint = computed(
  () =>
    `${props.base}/tickets/${enc(ticket.value.scope.ticket)}/${transition.value ? 'transitions' : 'guidance'}`,
)
const eligible = computed(() => props.fresh && props.writable && !props.detail.read_only && !pending.value)
let live = true
onBeforeUnmount(() => {
  live = false
})
function invalidate() {
  accepted.value = false
  locked.value = null
  review.value = null
  error.value = ''
}
watch([message, reason, criteria, node, to, design, adopt, replacement], invalidate)
watch(
  () => source.value?.change_id,
  () => {
    invalidate()
    adopt.value = false
    needsDesign.value = false
    design.value = ''
    const draft = source.value?.before
    title.value = draft?.title || ''
    context.value = draft?.context || ''
    requirements.value = draft?.requirements?.join('\n') || ''
    revised.value = draft?.criteria?.join('\n') || ''
  },
  { immediate: true },
)
watch(adopt, () => {
  needsDesign.value = false
  design.value = ''
})
watch(
  () =>
    [ticket.value.revision_digest, props.detail.run_version, props.detail.plan.digest, props.base].join('/'),
  () => {
    invalidate()
    needsDesign.value = false
    design.value = ''
  },
)
function body() {
  const data: Obj = {
    revision: ticket.value.scope.revision,
    revision_digest: ticket.value.revision_digest,
    message: message.value.trim(),
    justification: reason.value.trim(),
  }
  if (transition.value) {
    data.transition = {
      from: props.detail.phase,
      to: to.value,
      run_version: props.detail.run_version,
      policy_digest: props.detail.plan.digest,
      repeat_current: props.detail.phase === to.value,
    }
  } else if (adopt.value) {
    data.restart_node = 'intake'
    data.tracker_change = { change_id: source.value?.change_id, draft: replacement.value }
  } else {
    if (node.value) data.restart_node = node.value
    if (criteria.value.trim())
      data.after = criteria.value
        .split('\n')
        .map((v) => v.trim())
        .filter(Boolean)
  }
  if (design.value.trim()) {
    JSON.parse(design.value)
    data.proposed_design_json = design.value
  }
  return data
}

const copyState = ref('idle')
let copying: AbortController | undefined
onBeforeUnmount(() => copying?.abort())
async function copyDesign() {
  const prior = review.value?.before
  if (
    !creator.value ||
    !eligible.value ||
    tracked.value ||
    transition.value ||
    !prior ||
    prior !== props.detail.review?.manifest ||
    design.value ||
    !needsDesign.value
  )
    return
  const ac = new AbortController()
  copying = ac
  copyState.value = 'checking'
  pending.value = true
  const identity = () =>
    JSON.stringify([
      props.actor,
      props.base,
      ticket.value.scope.ticket,
      ticket.value.revision_digest,
      props.detail.run_version,
      props.detail.plan.digest,
      body(),
    ])
  const signature = identity()
  const timer = setTimeout(() => ac.abort(), 12000)
  try {
    const doc = await designDraft(
      props.base,
      ticket.value.scope.ticket,
      ticket.value.scope.revision,
      prior,
      lines(criteria.value),
      ac.signal,
    )
    await waitForProjection(() => props.fresh, ac.signal)
    if (
      !live ||
      ac.signal.aborted ||
      !props.fresh ||
      !props.writable ||
      props.detail.read_only ||
      !creator.value ||
      tracked.value ||
      transition.value ||
      !needsDesign.value ||
      design.value ||
      prior !== props.detail.review?.manifest ||
      review.value?.before !== prior ||
      signature !== identity()
    )
      throw Error('stale_design')
    design.value = doc
    copyState.value = 'verified'
  } catch (e) {
    const code = e instanceof Error ? e.message : ''
    copyState.value = [
      'invalid_review_binding',
      'invalid_review_response',
      'invalid_review_length',
      'review_digest_mismatch',
      'invalid_review_manifest',
      'invalid_revision',
      'invalid_criterion',
      'unsafe_value',
      'stale_snapshot',
      'stale_design',
    ].includes(code)
      ? code
      : ac.signal.aborted
        ? 'expired'
        : 'blocked'
    if (live)
      error.value = tr(
        'Cannot copy this design safely. Check the revision and criteria or enter a complete revised JSON document.',
        'No se pudo copiar el diseño de forma segura. Revisa la versión y los criterios o introduce un documento JSON revisado completo.',
      )
  } finally {
    clearTimeout(timer)
    if (live) pending.value = false
  }
}
async function request(confirm = false) {
  if (!eligible.value || !complete.value || (confirm && (!accepted.value || !locked.value))) return
  error.value = ''
  pending.value = true
  try {
    const data = body()
    if (new TextEncoder().encode(JSON.stringify(data)).byteLength > 65000) {
      error.value = tr(
        'The encoded request exceeds 65,000 bytes. Reduce the draft and preview again.',
        'La solicitud codificada supera los 65 000 bytes. Reduce el borrador y revisa de nuevo.',
      )
      return
    }
    if (confirm && JSON.stringify(data) !== JSON.stringify(locked.value)) {
      invalidate()
      return
    }
    if (confirm && review.value?.next === 'confirm_change') {
      if (!review.value.preview_digest || review.value.expires <= Date.now() / 1000) {
        invalidate()
        error.value = tr('Preview expired. Review again.', 'Vista previa vencida. Vuelve a revisarla.')
        return
      }
      data.preview_digest = review.value.preview_digest
      data.accepted = true
    } else if (confirm && review.value?.next !== 'answer_question') {
      return
    }
    const at = endpoint.value
    const value = await props.client.post<Obj>(at + (confirm ? '' : '/preview'), data)
    if (!live || endpoint.value !== at || ticket.value.revision_digest !== data.revision_digest) return
    if (confirm) {
      const receipt = value.request
      if (
        !receipt?.id ||
        receipt.status !== 'pending' ||
        receipt.ticket !== ticket.value.scope.ticket ||
        receipt.revision !== data.revision ||
        receipt.author !== props.actor ||
        value.next !== 'review_inbox' ||
        value.execution_authorized !== false ||
        (data.accepted &&
          (receipt.proposal?.accepted !== true || receipt.proposal?.preview_digest !== data.preview_digest))
      ) {
        invalidate()
        error.value = tr(
          'Unconfirmed request. Check the decision inbox before trying again.',
          'Solicitud sin confirmar. Revisa la bandeja de decisiones antes de volver a intentarlo.',
        )
        return
      }
      emit('recorded')
      invalidate()
      return
    }
    if (JSON.stringify(data) !== JSON.stringify(body())) return
    review.value = value
    locked.value = data
    accepted.value = false
    needsDesign.value = value.next === 'provide_design' || !!data.proposed_design_json
  } catch (e) {
    if (!live) return
    if (e instanceof SyntaxError) {
      error.value = tr('The design must be valid JSON.', 'El diseño debe ser JSON válido.')
      return
    }
    if (e instanceof ApiError && [403, 409, 422].includes(e.status)) invalidate()
    error.value =
      e instanceof ApiError && e.status === 409
        ? tr(
            'The revision changed. Refresh and review again.',
            'La revisión cambió. Actualiza y vuelve a revisar.',
          )
        : tr(
            'Request not accepted. Review scope and permissions.',
            'Solicitud rechazada. Revisa alcance y permisos.',
          )
    emit('fail', e)
  } finally {
    pending.value = false
  }
}
</script>
<template>
  <div v-if="detail.read_only || !writable" class="muted">
    {{ tr('Read-only revision.', 'Revisión de solo lectura.') }}
  </div>
  <div v-else class="stack">
    <form class="stack" @submit.prevent="request(false)">
      <label v-if="transition"
        >{{ tr('Requested stage', 'Etapa solicitada') }}
        <select v-model="to" :disabled="pending">
          <option v-for="(stage, i) in stages" :key="stage" :value="stage">
            {{ labels?.[i] || stage
            }}{{ stage === detail.phase ? tr(' · Restart current', ' · Reiniciar actual') : '' }}
          </option>
        </select>
      </label>
      <label
        >{{
          transition
            ? tr('Scope of change', 'Alcance del cambio')
            : tr('Question or instruction', 'Pregunta o instrucción')
        }}
        <textarea v-model="message" required rows="3" maxlength="2048" :disabled="pending"></textarea>
      </label>
      <label v-if="creator"
        >{{ tr('Justification', 'Justificación') }}
        <textarea
          v-model="reason"
          :required="transition || adopt"
          rows="2"
          maxlength="2048"
          :disabled="pending"
        ></textarea>
      </label>
      <template v-if="creator && !transition && tracked">
        <template v-if="source">
          <label class="check-line">
            <input v-model="adopt" type="checkbox" :disabled="pending" />
            {{ tr('Propose a local revision for', 'Proponer una revisión local para') }}
            {{ source.provider }} · {{ source.number }} · {{ tr('change', 'cambio') }} {{ source.sequence }}
          </label>
          <fieldset v-if="adopt" class="stack" :disabled="pending">
            <legend>{{ tr('Local replacement', 'Nueva versión local') }}</legend>
            <p class="muted">
              {{
                tr(
                  'These fields start with the current local text. Check the original issue, then describe your changes. A different reviewer must approve the new intake. Nothing is sent to the tracker.',
                  'Los campos contienen el texto local vigente. Consulta la incidencia original y describe los cambios. Otra persona debe aprobar la nueva entrada. El tracker no recibirá cambios.',
                )
              }}
            </p>
            <small class="mono break">{{ source.source.observed_revision }}</small>
            <label>{{ tr('Title', 'Título') }}<input v-model="title" maxlength="240" required /></label>
            <label
              >{{ tr('Context', 'Contexto')
              }}<textarea v-model="context" rows="3" maxlength="4096" required></textarea>
            </label>
            <label
              >{{ tr('Requirements, one per line', 'Requisitos, uno por línea')
              }}<textarea v-model="requirements" rows="4" maxlength="16415" required></textarea>
            </label>
            <label
              >{{ tr('Acceptance criteria, one per line', 'Criterios de aceptación, uno por línea')
              }}<textarea v-model="revised" rows="4" maxlength="16415" required></textarea>
            </label>
            <p v-if="!complete" role="status">
              {{
                tr(
                  'Complete every field and change at least one.',
                  'Completa todos los campos y modifica al menos uno.',
                )
              }}
            </p>
          </fieldset>
        </template>
        <p v-else class="muted">
          {{
            tr(
              'Questions are available. For a revision, sync an open issue with a newer change from Settings.',
              'Puedes hacer preguntas. Para solicitar una revisión, sincroniza desde Configuración una incidencia abierta con un cambio nuevo.',
            )
          }}
        </p>
      </template>
      <details v-if="creator && !transition && !tracked">
        <summary>{{ tr('Propose a revision', 'Proponer una revisión') }}</summary>
        <label
          >{{ tr('First affected node', 'Primer nodo afectado') }}
          <select v-model="node" :disabled="pending">
            <option value="">{{ tr('Clarify first', 'Aclarar primero') }}</option>
            <option
              v-for="n in detail.dag.filter((v: Obj) => v.kind !== 'wait' && v.state !== 'disabled')"
              :key="n.id"
              :value="n.id"
            >
              {{ n.id }}
            </option>
          </select>
        </label>
        <label
          >{{ tr('Proposed acceptance criteria, one per line', 'Criterios propuestos, uno por línea') }}
          <textarea v-model="criteria" rows="4" maxlength="16000" :disabled="pending"></textarea>
        </label>
      </details>

      <div v-if="needsDesign && !transition && !tracked && creator" class="stack">
        <Button
          v-if="!design && review?.before && detail.review?.manifest === review.before"
          type="button"
          :disabled="!eligible"
          @click="copyDesign"
        >
          {{
            tr(
              'Copy current design and apply proposed criteria',
              'Copiar diseño actual y aplicar los criterios propuestos',
            )
          }}
        </Button>
        <small>{{
          tr(
            'Copies only the verified document. The new revision and proposed criteria are editable. Check task and test bindings before previewing again.',
            'Copia el documento verificado. Puedes editar la nueva revisión y los criterios propuestos. Revisa las tareas y pruebas antes de volver a previsualizar.',
          )
        }}</small>
      </div>
      <label v-if="needsDesign"
        >{{ tr('Proposed design JSON', 'Diseño propuesto en JSON') }}
        <textarea
          v-model="design"
          :data-copy-state="copyState"
          rows="6"
          class="mono"
          :disabled="pending"
          required
        ></textarea>
      </label>
      <Button
        type="submit"
        :disabled="!eligible || !message.trim() || !complete || ((transition || adopt) && !reason.trim())"
      >
        {{ tr('Preview impact', 'Ver impacto') }}
      </Button>
    </form>
    <p v-if="!fresh" role="status">
      {{ tr('Waiting for the latest project snapshot.', 'Esperando la última versión del proyecto.') }}
    </p>
    <p v-if="error" role="alert" class="text-warning">{{ error }}</p>
    <ImpactDetails v-if="review" :value="review" :lang="lang" />
    <p v-if="review?.next === 'clarify'">
      {{
        tr(
          'These are the current criteria. Ask for examples or propose a revision if they do not cover your request.',
          'Estos son los criterios vigentes. Puedes pedir ejemplos o proponer una revisión si falta algo.',
        )
      }}
    </p>
    <form
      v-if="review && ['confirm_change', 'answer_question'].includes(review.next)"
      class="stack"
      @submit.prevent="request(true)"
    >
      <label class="check-line">
        <input type="checkbox" v-model="accepted" :disabled="pending" required />
        {{
          review.next === 'confirm_change'
            ? tr(
                'I reviewed the impact and want an independent decision.',
                'Revisé el impacto y solicito una decisión independiente.',
              )
            : tr('Send this question to the inbox.', 'Enviar esta pregunta a la bandeja.')
        }}
      </label>
      <Button type="submit" variant="primary" :disabled="!accepted || !eligible">{{
        tr('Send to inbox', 'Enviar a la bandeja')
      }}</Button>
    </form>
  </div>
</template>
<style scoped>
.check-line {
  display: flex;
  align-items: flex-start;
  gap: 9px;
}
.check-line input {
  width: 20px;
  height: 20px;
  flex: 0 0 20px;
  margin: 0;
  accent-color: var(--brand);
}
details label {
  margin-top: 10px;
}
summary {
  cursor: pointer;
}
</style>
