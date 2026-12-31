<script setup lang="ts">
import type { PolicyImpact, Config } from '../types'
import { computed } from 'vue'
import { ArrowRight, ShieldCheck } from 'lucide-vue-next'
import Badge from './ui/badge/Badge.vue'
const props = defineProps<{ impact: PolicyImpact; lang: 'en' | 'es'; archived?: boolean }>()
const tr = (en: string, es: string) => (props.lang === 'es' ? es : en)
const labels = computed<Record<keyof Config, string>>(() => ({
  tracker: tr('Tracker', 'Gestor de tickets'),
  binding: tr('Connection', 'Conexión'),
  scope: tr('Scope', 'Alcance'),
  repository: tr('Repository', 'Repositorio'),
  branch: tr('Branch', 'Rama'),
  base_sha: tr('Base commit', 'Commit base'),
  model: tr('Model', 'Modelo'),
  target: tr('Destination', 'Destino'),
  build: tr('Build', 'Compilación'),
  allowed_checks: tr('Allowed checks', 'Verificaciones permitidas'),
  allowed_files: tr('Allowed files', 'Archivos permitidos'),
  max_turns: tr('Turn limit', 'Máximo de turnos'),
  max_tokens: tr('Token limit', 'Máximo de tokens'),
  max_seconds: tr('Time limit (s)', 'Límite de tiempo (s)'),
  max_cloud_usd: tr('Cloud cap (USD)', 'Límite en la nube (USD)'),
  approval: tr('Approval', 'Aprobación'),
}))
const value = (v: Config[keyof Config]) => (Array.isArray(v) ? v.join('\n') : v || v === 0 ? v : '—')
</script>
<template>
  <section class="impact" :aria-label="tr('Policy impact', 'Impacto de la política')">
    <div class="section-title">
      <div>
        <small>v{{ impact.before.version }} → v{{ impact.after.version }}</small>
        <h3>{{ tr('Policy impact', 'Impacto de la política') }}</h3>
      </div>
      <Badge :tone="impact.blocked ? 'danger' : impact.independent_review ? 'warning' : 'success'">{{
        impact.blocked
          ? tr('Blocked', 'Bloqueado')
          : impact.independent_review
            ? tr('Independent review', 'Revisión independiente')
            : tr('Lower limits only', 'Solo reduce límites')
      }}</Badge>
    </div>
    <div class="counts">
      <div>
        <strong>{{ impact.affected_tickets }}</strong
        ><span>{{ tr('Tickets on prior policy', 'Tickets con política previa') }}</span>
      </div>
      <div>
        <strong>{{ impact.active_previews }}</strong
        ><span>{{ tr('Open previews', 'Vistas previas abiertas') }}</span>
      </div>
      <div>
        <strong>{{ impact.connection_count }}</strong
        ><span>{{ tr('Connection records', 'Registros de conexión') }}</span>
      </div>
    </div>
    <div v-for="field in impact.changed_fields" :key="field" class="difference">
      <strong>{{ labels[field] }}</strong>
      <div>
        <small>{{ tr('Before', 'Antes') }}</small
        ><span>{{ value(impact.before.config[field]) }}</span>
      </div>
      <ArrowRight :size="15" aria-hidden="true" />
      <div>
        <small>{{ tr('Proposed', 'Propuesta') }}</small
        ><b>{{ value(impact.after.config[field]) }}</b>
      </div>
    </div>
    <p v-if="!impact.changed_fields.length" role="status">
      {{
        tr('No change. The current policy remains active.', 'Sin cambios. La política actual sigue vigente.')
      }}
    </p>
    <p v-if="impact.pending_reviews || impact.unsettled_operations" class="alert warning">
      {{
        tr(
          'Resolve open ticket reviews and unfinished operations before changing policy.',
          'Resuelve las revisiones y operaciones pendientes antes de cambiar la política.',
        )
      }}
      ({{ impact.pending_reviews }} + {{ impact.unsettled_operations }})
    </p>
    <p v-if="impact.affected_tickets">
      {{
        tr(
          'Existing tickets keep their original limits and become read only when a new policy is pinned. Their history and usage are preserved.',
          'Al fijar la nueva política, los tickets existentes conservan sus límites originales y quedan en modo de solo lectura. Se mantienen el historial y el consumo.',
        )
      }}
    </p>
    <details v-if="impact.ticket_sample.length">
      <summary>{{ tr('Affected tickets (up to 8)', 'Tickets afectados (hasta 8)') }}</summary>
      <ul>
        <li v-for="id in impact.ticket_sample" :key="id" class="mono break">{{ id }}</li>
      </ul>
    </details>
    <p v-if="impact.active_previews || impact.connection_count || impact.after.config.tracker !== 'local'">
      {{
        tr(
          'Review open drafts again and recheck any tracker connection under the new policy.',
          'Vuelve a revisar los borradores abiertos y verifica la conexión del gestor con la política nueva.',
        )
      }}
    </p>
    <div class="policy-rule">
      <ShieldCheck :size="18" aria-hidden="true" /><span>{{
        tr(
          'Manual gates · USD 0 cloud cap · Execution stays off',
          'Aprobación manual · Límite de nube de USD 0 · Ejecución desactivada',
        )
      }}</span>
    </div>
    <p v-if="!archived" class="muted">
      {{
        tr(
          'This preview changes no runs and uses no model tokens.',
          'La simulación no modifica ejecuciones ni usa tokens del modelo.',
        )
      }}
    </p>
    <details>
      <summary>{{ tr('Compare policy digests', 'Comparar identificadores de política') }}</summary>
      <p v-for="plan in [impact.before, impact.after]" :key="plan.digest" class="break mono">
        v{{ plan.version }} · {{ plan.digest }}
      </p>
    </details>
  </section>
</template>
<style scoped>
.impact {
  border: 1px solid var(--border);
  border-radius: 14px;
  background: var(--surface);
  padding: clamp(0.8rem, 2vw, 1.2rem);
  min-width: 0;
  display: grid;
  gap: 0.9rem;
}
.impact p,
.impact h3 {
  margin: 0;
}
.counts {
  display: grid;
  grid-template-columns: repeat(3, minmax(0, 1fr));
  gap: 0.5rem;
}
.counts div {
  display: grid;
  align-content: start;
  gap: 0.1rem;
  background: var(--active);
  border-radius: 10px;
  padding: 0.75rem;
  overflow-wrap: anywhere;
}
.counts strong {
  font-size: 1.5rem;
  font-variant-numeric: tabular-nums;
}
.counts span,
.impact small {
  font-size: 0.78rem;
  color: var(--muted);
}
.difference {
  display: grid;
  grid-template-columns: minmax(6rem, 1fr) minmax(0, 1.3fr) auto minmax(0, 1.3fr);
  gap: 0.7rem;
  align-items: center;
  padding: 0.6rem 0;
  border-bottom: 1px solid var(--border);
  overflow-wrap: anywhere;
}
.difference span,
.difference b {
  display: block;
  white-space: pre-line;
  font-variant-numeric: tabular-nums;
}
.difference b {
  color: var(--brand2);
}
.policy-rule {
  display: flex;
  gap: 0.55rem;
  align-items: center;
  color: var(--success);
  font-weight: 700;
}
.policy-rule svg {
  flex-shrink: 0;
}
summary {
  cursor: pointer;
  font-weight: 700;
}
@media (max-width: 780px) {
  .difference {
    grid-template-columns: minmax(0, 1fr) auto minmax(0, 1fr);
  }
  .difference strong {
    grid-column: 1/-1;
  }
  .counts div {
    padding: 0.5rem;
  }
  .counts span {
    font-size: 0.74rem;
  }
}
</style>
