<script setup lang="ts">
import { ref, computed, nextTick, watch, onBeforeUnmount } from 'vue'
import { ArrowRight, History, X, ChevronRight } from 'lucide-vue-next'
import type { Config, PolicyHistory, PolicyReview, Obj } from '../types'
import type { Client } from '../api'
import { ApiError, enc } from '../api'
import Button from './ui/button/Button.vue'
import Badge from './ui/badge/Badge.vue'
import Card from './ui/card/Card.vue'
import PolicyImpactView from './PolicyImpactView.vue'

const props = defineProps<{
  data: PolicyHistory
  base: string
  actor: string
  lang: 'en' | 'es'
  client: Client
  fresh: boolean
  history?: boolean
}>()
const emit = defineEmits<{ changed: []; fail: [e: unknown]; use: [config: Config] }>()
const tr = (en: string, es: string) => (props.lang === 'es' ? es : en)
const date = (at: number) => new Date(at * 1000).toLocaleString(props.lang === 'es' ? 'es-PE' : 'en-US')
const statuses = computed(() => ({
  pending: tr('Pending', 'Pendiente'),
  approved: tr('Approved', 'Aprobada'),
  rejected: tr('Rejected', 'Rechazada'),
  expired: tr('Expired', 'Vencida'),
  stale: tr('Outdated', 'Desactualizada'),
  withdrawn: tr('Withdrawn', 'Retirada'),
}))
const dialog = ref<HTMLDialogElement | null>(null)
const selected = ref<PolicyReview | null>(null)
const reason = ref(''),
  accepted = ref(false),
  busy = ref(false),
  expired = ref(false),
  warning = ref('')
const extra = ref<PolicyHistory | null>(null)
const page = computed(() => extra.value || props.data)
const self = computed(() => selected.value?.author === props.actor)
const pending = computed(() => selected.value?.status === 'pending' && !expired.value)
const eligible = computed(
  () => pending.value && props.fresh && !busy.value && accepted.value && !!reason.value.trim(),
)
let active = true,
  expireTimer: ReturnType<typeof setTimeout> | undefined
onBeforeUnmount(() => {
  active = false
  clearTimeout(expireTimer)
})
function close() {
  dialog.value?.close()
  clearTimeout(expireTimer)
  selected.value = null
  reason.value = ''
  accepted.value = false
  expired.value = false
  warning.value = ''
}
async function review(row: PolicyReview) {
  if (busy.value) return
  close()
  selected.value = row
  if (row.status === 'pending') {
    const remaining = row.expires * 1000 - Date.now()
    expired.value = remaining <= 0
    if (!expired.value)
      expireTimer = setTimeout(() => {
        expired.value = true
        accepted.value = false
      }, remaining)
  }
  await nextTick()
  if (active) dialog.value?.showModal()
}
watch(
  () => props.data.history[0]?.plan.version,
  () => {
    extra.value = null
  },
)
watch(
  () => props.data,
  () => {
    if (!selected.value) return
    const newer = props.data.reviews.find(
      (r) => r.id === selected.value?.id && r.subject === selected.value?.subject,
    )
    if (!newer || newer.status !== selected.value.status) close()
  },
)
async function decide(decision: 'approve' | 'reject' | 'withdraw') {
  const r = selected.value
  if (!r || !eligible.value || self.value !== (decision === 'withdraw') || Date.now() >= r.expires * 1000)
    return
  busy.value = true
  warning.value = ''
  try {
    const reply = await props.client.post<Obj>(`${props.base}/guardrails/${enc(r.id)}/decision`, {
      expected_version: r.proposal.impact.before.version,
      subject: r.subject,
      reason: reason.value.trim(),
      decision,
      accepted: true,
    })
    if (!active) return
    if (
      reply.subject !== r.subject ||
      reply.execution_authorized !== false ||
      reply.worker_authorized !== false ||
      reply.decision !== decision ||
      reply.applied !== (decision === 'approve') ||
      (decision === 'approve' && reply.plan?.digest !== r.proposal.impact.after.digest)
    )
      throw new ApiError(409, 'unconfirmed_policy')
    close()
    emit('changed')
  } catch (e) {
    if (active) {
      accepted.value = false
      warning.value = tr(
        'Decision unconfirmed. Refresh and review the latest policy.',
        'Decisión sin confirmar. Actualiza y revisa la política vigente.',
      )
      emit('fail', e)
    }
  } finally {
    busy.value = false
  }
}
async function earlier() {
  const cursor = page.value.next_before
  if (!cursor || busy.value) return
  busy.value = true
  try {
    const response = await props.client.get<PolicyHistory>(`${props.base}/guardrails?before=${cursor}`)
    if (active) extra.value = response
  } catch (e) {
    if (active) emit('fail', e)
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <Card v-if="history" class="stack audit" aria-labelledby="history-label">
    <div class="section-title">
      <h2 id="history-label">
        <History :size="18" aria-hidden="true" /> {{ tr('Policy history', 'Historial de políticas') }}
      </h2>
      <Badge>{{ tr('Project', 'Proyecto') }}</Badge>
    </div>
    <p class="muted">
      {{
        tr(
          'A previous configuration can be copied to a new draft. Each ticket retains its pinned version.',
          'Puedes copiar una configuración anterior a un borrador nuevo. Cada ticket conserva la versión que tenía al crearse.',
        )
      }}
    </p>
    <div class="limits">
      <strong>{{ tr('Platform limits', 'Límites de plataforma') }}</strong>
      <span>{{ data.limits.max_tokens.toLocaleString(lang) }} tokens</span>
      <span>{{ data.limits.max_turns }} {{ tr('turns', 'turnos') }}</span>
      <span>{{ data.limits.max_seconds }} s</span><span>USD {{ data.limits.max_cloud_usd }}</span>
    </div>
    <p v-if="!page.history.length">
      {{ tr('No policy has been pinned.', 'Aún no se ha fijado una política.') }}
    </p>
    <details v-for="h in page.history" :key="h.plan.digest" class="version">
      <summary>
        v{{ h.plan.version }} · {{ date(h.created) }} · {{ h.tickets }} tickets
        <Badge v-if="h.plan.digest === data.history[0]?.plan.digest" tone="success">{{
          tr('Active', 'Vigente')
        }}</Badge>
      </summary>
      <div class="stack">
        <small class="mono break">{{ h.plan.digest }}</small>
        <p class="muted">
          {{ tr('Author', 'Autor') }} · <span class="mono break">{{ h.author }}</span>
        </p>
        <div class="property-grid">
          <div v-for="(v, k) in h.plan.config" :key="k">
            <small>{{ k }}</small
            ><strong>{{ Array.isArray(v) ? v.join(', ') : v }}</strong>
          </div>
        </div>
        <Button
          v-if="h.plan.digest !== data.history[0]?.plan.digest"
          :disabled="busy || !fresh"
          @click="emit('use', h.plan.config)"
          >{{ tr('Use as a draft', 'Usar como borrador') }} <ArrowRight :size="14"
        /></Button>
      </div>
    </details>
    <div class="actions">
      <Button v-if="extra" :disabled="busy" @click="extra = null">{{
        tr('Current version', 'Versión vigente')
      }}</Button>
      <Button v-if="page.next_before" :disabled="busy" @click="earlier">{{
        tr('Earlier versions', 'Versiones anteriores')
      }}</Button>
    </div>
  </Card>
  <Card v-else-if="data.reviews.length" class="stack audit">
    <h2>{{ tr('Project policy reviews', 'Revisiones de la política del proyecto') }}</h2>
    <ul class="flat-list">
      <li v-for="r in data.reviews" :key="r.id">
        <button class="ticket-row policy-row" :disabled="busy" @click="review(r)">
          <div>
            <strong
              >{{ tr('Policy change', 'Cambio de política') }} · v{{ r.proposal.impact.before.version }} → v{{
                r.proposal.impact.after.version
              }}</strong
            >
            <small>{{ r.proposal.justification }}</small>
          </div>
          <Badge :tone="r.status === 'approved' ? 'success' : r.status === 'pending' ? 'warning' : ''">{{
            statuses[r.status]
          }}</Badge>
          <small>{{ date(r.decided || r.created) }}</small
          ><ChevronRight :size="16" />
        </button>
      </li>
    </ul>
    <dialog
      ref="dialog"
      class="modal"
      aria-labelledby="policy-review-heading"
      @cancel.prevent="!busy && close()"
    >
      <div class="stack" v-if="selected">
        <div class="section-title">
          <h2 id="policy-review-heading">{{ tr('Review policy change', 'Revisar cambio de política') }}</h2>
          <Button
            :disabled="busy"
            :aria-label="tr('Close policy review', 'Cerrar revisión de política')"
            @click="close"
            ><X :size="16"
          /></Button>
        </div>
        <p class="break">
          <strong>{{ tr('Reason', 'Justificación') }}</strong
          ><br />{{ selected.proposal.justification }}
        </p>
        <small class="mono break">{{ tr('Author', 'Autor') }} · {{ selected.author }}</small>
        <PolicyImpactView :impact="selected.proposal.impact" :lang="lang" archived />
        <details>
          <summary>{{ tr('Review digest', 'Identificador de revisión') }}</summary>
          <p class="mono break">{{ selected.subject }}</p>
        </details>
        <div v-if="pending" class="stack">
          <p>{{ tr('Review deadline', 'Plazo de revisión') }} · {{ date(selected.expires) }}</p>
          <p v-if="self" class="alert warning">
            {{
              tr(
                'Another owner or administrator must decide. You can withdraw this request.',
                'Otro propietario o administrador debe decidir. Puedes retirar la solicitud.',
              )
            }}
          </p>
          <label
            >{{ tr('Policy decision reason', 'Motivo de la decisión de política') }}
            <textarea v-model="reason" :disabled="busy" required rows="2" maxlength="512"></textarea>
          </label>
          <label class="consent"
            ><input type="checkbox" :disabled="busy" v-model="accepted" />{{
              tr('I reviewed this exact policy and its impact.', 'Revisé esta política exacta y su impacto.')
            }}</label
          >
          <p v-if="warning" class="alert danger" role="alert">{{ warning }}</p>
          <div class="actions">
            <Button v-if="self" :disabled="!eligible" @click="decide('withdraw')">{{
              tr('Withdraw request', 'Retirar solicitud')
            }}</Button>
            <template v-else>
              <Button variant="primary" :disabled="!eligible" @click="decide('approve')">{{
                tr('Approve policy', 'Aprobar política')
              }}</Button>
              <Button variant="danger" :disabled="!eligible" @click="decide('reject')">{{
                tr('Reject policy', 'Rechazar política')
              }}</Button>
            </template>
          </div>
        </div>
        <div v-else class="stack">
          <strong>{{ expired ? statuses.expired : statuses[selected.status] }}</strong>
          <p class="break">{{ selected.reason }}</p>
          <small v-if="selected.responder" class="mono break"
            >{{ tr('Reviewer', 'Revisor') }} · {{ selected.responder }}</small
          >
        </div>
      </div>
    </dialog>
  </Card>
</template>
<style scoped>
.audit {
  margin-top: 1rem;
  min-width: 0;
}
.audit p,
.audit h2 {
  margin: 0;
}
.limits {
  padding: 0.85rem;
  background: var(--active);
  border-radius: 10px;
  display: flex;
  flex-wrap: wrap;
  gap: 0.5rem 1rem;
  align-items: center;
  font-size: 0.86rem;
}
.version {
  border-top: 1px solid var(--border);
}
.version summary,
dialog summary {
  cursor: pointer;
  padding: 0.65rem 0;
  font-weight: 700;
}
.policy-row {
  overflow-wrap: anywhere;
}
.policy-row div {
  flex: 1;
  min-width: 0;
}
.policy-row small {
  overflow-wrap: anywhere;
}
label.consent {
  display: flex;
  align-items: center;
  gap: 0.6rem;
}
.consent input {
  width: 1.15rem;
  height: 1.15rem;
  flex-shrink: 0;
}
@media (max-width: 650px) {
  .policy-row {
    flex-wrap: wrap;
  }
  .policy-row div {
    flex: 1 0 100%;
  }
}
</style>
