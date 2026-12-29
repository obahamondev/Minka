<script setup lang="ts">
import { computed, ref, onBeforeUnmount, watch } from 'vue'
import { ApiError, enc, type Client } from '../api'
import type { Obj } from '../types'
import Button from './ui/button/Button.vue'
import ImpactDetails from './ImpactDetails.vue'

const props = defineProps<{
  client: Client
  base: string
  lang: 'en' | 'es'
  detail: Obj
  actor: string
  fresh: boolean
  writable: boolean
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
const review = ref<Obj | null>(null),
  locked = ref<Obj | null>(null)
const pending = ref(false),
  accepted = ref(false),
  error = ref(''),
  needsDesign = ref(false)
const creator = computed(() => props.detail.ticket.creator === props.actor)
const ticket = computed(() => props.detail.ticket)
const transition = computed(() => props.target !== undefined)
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
watch([message, reason, criteria, node, to, design], invalidate)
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
  } else {
    if (node.value) data.restart_node = node.value
    if (criteria.value.trim())
      data.after = criteria.value
        .split('\n')
        .map((v) => v.trim())
        .filter(Boolean)
  }
  if (design.value.trim()) data.proposed_design = JSON.parse(design.value)
  return data
}
async function request(confirm = false) {
  if (!eligible.value || (confirm && (!accepted.value || !locked.value))) return
  error.value = ''
  pending.value = true
  try {
    const data = body()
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
      if (value.request) {
        emit('recorded')
        invalidate()
      }
      return
    }
    if (JSON.stringify(data) !== JSON.stringify(body())) return
    review.value = value
    locked.value = data
    accepted.value = false
    needsDesign.value = value.next === 'provide_design' || !!data.proposed_design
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
          :required="transition"
          rows="2"
          maxlength="2048"
          :disabled="pending"
        ></textarea>
      </label>
      <details v-if="creator && !transition">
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
      <label v-if="needsDesign"
        >{{ tr('Proposed design JSON', 'Diseño propuesto en JSON') }}
        <textarea v-model="design" rows="6" class="mono" :disabled="pending" required></textarea>
      </label>
      <Button type="submit" :disabled="!eligible || !message.trim() || (transition && !reason.trim())">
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
    <template v-if="review && ['confirm_change', 'answer_question'].includes(review.next)">
      <label class="check-line">
        <input type="checkbox" v-model="accepted" :disabled="pending" />
        {{
          review.next === 'confirm_change'
            ? tr(
                'I reviewed the impact and want an independent decision.',
                'Revisé el impacto y solicito una decisión independiente.',
              )
            : tr('Send this question to the inbox.', 'Enviar esta pregunta a la bandeja.')
        }}
      </label>
      <Button variant="primary" :disabled="!accepted || !eligible" @click="request(true)">{{
        tr('Send to inbox', 'Enviar a la bandeja')
      }}</Button>
    </template>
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
