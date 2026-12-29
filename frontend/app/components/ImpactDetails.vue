<script setup lang="ts">
import { computed } from 'vue'
import type { Obj } from '../types'
const props = defineProps<{ value: Obj; lang: 'en' | 'es' }>()
const tr = (en: string, es: string) => (props.lang === 'en' ? en : es)
const impact = computed(() => props.value.impact || {})
const context = computed(() => props.value.review_context || props.value)
const transition = computed(() => props.value.transition)
const amount = (n: unknown) =>
  typeof n === 'number' ? n.toLocaleString(props.lang) : tr('Not measured', 'Sin medir')
const usd = (n: unknown) =>
  typeof n === 'number'
    ? new Intl.NumberFormat(props.lang, {
        style: 'currency',
        currency: 'USD',
        maximumFractionDigits: 6,
      }).format(n / 1e6)
    : tr('Unknown', 'Desconocido')
const blockers = computed(() => [
  ...new Set<string>([...(transition.value?.blockers || []), ...(context.value?.budget?.blockers || [])]),
])
const phrase = (code: string) => {
  const labels: Record<string, [string, string]> = {
    unsatisfied_dependencies: ['Outstanding dependencies', 'Hay dependencias pendientes'],
    separate_release_approval_required: [
      'Release requires a separate approval',
      'La entrega requiere otra aprobación',
    ],
    keep_current_revision: ['Keep this revision', 'Conservar esta revisión'],
    propose_new_revision: ['Propose a new revision', 'Proponer otra revisión'],
    review_security_and_qa: [
      'Recheck security and test coverage',
      'Revisar seguridad y cobertura de pruebas',
    ],
    prior_evidence_may_expire: [
      'Earlier evidence may need revalidation',
      'Puede ser necesario revalidar evidencias',
    ],
    assess_debt_and_budget: [
      'Review technical debt and available budget',
      'Revisar deuda técnica y presupuesto',
    ],
    acceptance_removed: ['Acceptance criteria removed', 'Se quitan criterios de aceptación'],
    acceptance_reordered: ['Acceptance criteria reordered', 'Se reordenan los criterios'],
    worker_not_authorized: ['The worker has no execution grant', 'El worker no tiene permiso de ejecución'],
    hard_gates_preserved: ['Mandatory checks remain in force', 'Se mantienen los controles obligatorios'],
    incremental_cost_unknown: ['Incremental cost is unknown', 'Se desconoce el costo adicional'],
    eta_unknown: ['Delivery time is unknown', 'Se desconoce la fecha de entrega'],
    design_review_required: ['A replacement design must be reviewed', 'Hay que revisar el diseño propuesto'],
    run_in_flight: ['Wait for the current run to settle', 'Espera a que termine la ejecución'],
    budget_exhausted: ['Ticket budget exhausted', 'Presupuesto agotado'],
    usage_unresolved: ['Reconcile missing usage first', 'Concilia primero el uso pendiente'],
    current_tracker_change_required: [
      'Read the latest tracker change before requesting a revision',
      'Lee el último cambio del tracker para solicitar una revisión',
    ],
    external_change: ['The linked issue changed', 'La incidencia vinculada cambió'],
    local_revision_only: [
      'Approval records a local revision only',
      'La aprobación solo registra una revisión local',
    ],
    admission_pending: ['Admission pending', 'Admisión pendiente'],
  }
  const v = labels[code]
  return v ? tr(...v) : code.replaceAll('_', ' ')
}
</script>
<template>
  <section class="impact-panel" aria-live="polite">
    <h3>{{ tr('Impact review', 'Análisis del impacto') }}</h3>
    <div v-if="blockers.length" class="impact-stop" role="status">
      <strong>{{ tr('Blocked by policy', 'Bloqueado por la política') }}</strong>
      <ul>
        <li v-for="v in blockers" :key="v">{{ phrase(v) }}</li>
      </ul>
    </div>
    <div class="stack" v-if="value.tracker_change && value.proposed_draft">
      <strong
        >{{ value.tracker_change.provider }} · {{ value.tracker_change.number }} ·
        {{ tr('Change', 'Cambio') }} {{ value.tracker_change.sequence }}</strong
      >
      <small class="mono break">{{ value.tracker_change.source.observed_revision }}</small>
      <p>
        {{
          tr(
            'Local intake review. Approval retains older revisions and does not update the provider or authorize a worker.',
            'Revisión de la entrada local. La aprobación conserva las versiones previas, sin modificar el proveedor ni autorizar al worker.',
          )
        }}
      </p>
      <div class="compare-drafts">
        <article v-for="(draft, i) in [value.tracker_change.before, value.proposed_draft]" :key="i">
          <h4>{{ i ? tr('Proposed', 'Propuesta') : tr('Current', 'Vigente') }}</h4>
          <strong>{{ draft.title }}</strong>
          <p>{{ draft.context }}</p>
          <small>{{ tr('Requirements', 'Requisitos') }}</small>
          <ul>
            <li v-for="(text, k) in draft.requirements" :key="k">{{ text }}</li>
          </ul>
          <small>{{ tr('Acceptance criteria', 'Criterios de aceptación') }}</small>
          <ul>
            <li v-for="(text, k) in draft.criteria" :key="k">{{ text }}</li>
          </ul>
        </article>
      </div>
    </div>
    <p v-if="transition" class="mono">
      {{ transition.request.from }} → {{ transition.request.to }} ·
      {{ transition.direction === 'advance' ? tr('Advance', 'Avance') : tr('Restart', 'Reinicio') }}
    </p>
    <p v-if="value.message" class="break">{{ value.message }}</p>
    <p v-if="value.justification" class="muted break">{{ value.justification }}</p>
    <div v-if="impact.kind === 'change'">
      <div class="property-grid">
        <div>
          <small>{{ tr('Incremental tokens', 'Tokens adicionales') }}</small
          ><strong>{{ amount(impact.additional_tokens) }}</strong>
        </div>
        <div>
          <small>{{ tr('Additional USD', 'USD adicionales') }}</small
          ><strong>{{ usd(impact.additional_usd_micros) }}</strong>
        </div>
        <div>
          <small>{{ tr('Lost work · seconds', 'Trabajo perdido · segundos') }}</small
          ><strong>{{ amount(impact.lost_seconds) }}</strong>
        </div>
        <div>
          <small>{{ tr('Remaining tokens', 'Tokens restantes') }}</small
          ><strong>{{ amount(context.budget?.remaining_tokens) }}</strong>
        </div>
        <div>
          <small>{{ tr('Remaining turns', 'Turnos restantes') }}</small
          ><strong>{{ amount(context.budget?.remaining_turns) }}</strong>
        </div>
        <div>
          <small>{{ tr('Technical debt', 'Deuda técnica') }}</small
          ><strong>{{ impact.incremental_debt || tr('Unquantified', 'Sin cuantificar') }}</strong>
        </div>
      </div>
      <p class="muted">
        {{
          tr(
            'Historical usage is excluded from the estimate.',
            'El consumo anterior queda fuera de la estimación.',
          )
        }}
      </p>
      <div
        class="impact-list"
        v-for="(list, label) in {
          [tr('Missing prerequisites', 'Dependencias pendientes')]: transition?.outstanding,
          [tr('Mandatory gates', 'Controles obligatorios')]: transition?.hard_gates,
          [tr('Replan from', 'Replanificar desde')]: impact.restart_node ? [impact.restart_node] : [],
          [tr('Affected nodes', 'Nodos afectados')]: impact.affected,
          [tr('Checks to run', 'Verificaciones pendientes')]: context.remaining_checks,
          [tr('Risks', 'Riesgos')]: impact.risks,
          [tr('Alternatives', 'Alternativas')]: impact.alternatives,
          [tr('Policy warnings', 'Avisos de política')]: context.warnings,
        }"
        :key="label"
      >
        <template v-if="list?.length">
          <strong>{{ label }}</strong>
          <span v-for="v in list" :key="v" class="impact-pill">{{ phrase(v) }}</span>
        </template>
      </div>
      <details v-if="context.affected_outputs?.length">
        <summary>{{ tr('Outputs requiring revalidation', 'Resultados que se deben revalidar') }}</summary>
        <p v-for="output in context.affected_outputs" :key="output.node" class="mono break">
          {{ output.node }} · {{ output.digest }}
        </p>
      </details>
      <div v-for="edit in impact.criteria_diff" :key="edit.id" class="change-line">
        <strong>{{ edit.id }}</strong> <del v-if="edit.before">− {{ edit.before }}</del
        ><ins v-if="edit.after">+ {{ edit.after }}</ins>
      </div>
      <details v-if="value.delta || value.package?.diff">
        <summary>{{ tr('Technical and functional differences', 'Cambios técnicos y funcionales') }}</summary>
        <pre>{{ JSON.stringify(value.delta || value.package.diff, null, 2) }}</pre>
      </details>
    </div>
    <p v-if="value.next === 'provide_design'" class="text-warning">
      {{
        tr(
          'Review the replacement design before continuing.',
          'Revisa el diseño de reemplazo antes de continuar.',
        )
      }}
    </p>
    <template v-for="q in impact.questions || []" :key="q.id"
      ><p v-if="impact.kind !== 'change'">
        {{
          lang === 'en'
            ? q.prompt
            : q.id === 'intent'
              ? '¿Qué parte de la revisión deseas aclarar o cambiar?'
              : '¿Qué resultado justifica una nueva revisión?'
        }}
      </p></template
    >
    <div v-if="value.current_criteria?.length">
      <h3>{{ tr('Current acceptance criteria', 'Criterios de aceptación actuales') }}</h3>
      <ol>
        <li v-for="(criterion, i) in value.current_criteria" :key="i">{{ criterion }}</li>
      </ol>
    </div>
    <details v-if="value.preview_digest || value.manifest_digest">
      <summary>{{ tr('Review identifiers', 'Identificadores de revisión') }}</summary>
      <p class="mono break" v-if="value.preview_digest">{{ value.preview_digest }}</p>
      <p class="mono break" v-if="value.manifest_digest">{{ value.manifest_digest }}</p>
    </details>
  </section>
</template>
<style scoped>
.impact-panel {
  display: grid;
  gap: 12px;
  border-top: 1px solid var(--border);
  padding: 8px 0;
  overflow-wrap: anywhere;
}
.impact-panel h3,
.impact-panel p,
.impact-panel ul,
.impact-panel ol {
  margin: 0;
}
.impact-stop {
  padding: 12px;
  border: 1px solid currentColor;
  color: var(--warn);
  border-radius: 10px;
}
.impact-list {
  display: flex;
  gap: 5px;
  align-items: baseline;
  flex-wrap: wrap;
  margin: 10px 0;
  font-size: 12px;
}
.impact-list:empty {
  display: none;
}
.impact-list strong {
  width: 100%;
}
.impact-pill {
  background: var(--active);
  padding: 4px 7px;
  border-radius: 6px;
}
.impact-panel details {
  max-width: 100%;
  overflow-wrap: anywhere;
  cursor: pointer;
  font-size: 12px;
}
.compare-drafts {
  display: grid;
  gap: 1rem;
  grid-template-columns: repeat(auto-fit, minmax(min(14rem, 100%), 1fr));
  overflow-wrap: anywhere;
}
.compare-drafts p {
  white-space: pre-wrap;
}
.compare-drafts h4 {
  font-size: 1rem;
  margin: 0 0 0.5rem;
}
.change-line {
  display: grid;
  gap: 3px;
  padding-block: 10px;
}
del {
  color: var(--danger);
}
ins {
  color: var(--success);
  text-decoration: none;
}
</style>
