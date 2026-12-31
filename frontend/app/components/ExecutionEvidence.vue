<script setup lang="ts">
import { labelFor } from '../labels'
import { computed, ref, watch } from 'vue'
import { ExternalLink } from 'lucide-vue-next'
import { receiptLinks } from '../api'
import type { Obj } from '../types'
import Badge from './ui/badge/Badge.vue'
const props = defineProps<{ detail: Obj; activity: Obj | null; lang: 'en' | 'es'; threadView?: boolean }>()
const wording = (value: unknown) => labelFor(value, props.lang)
const tr = (en: string, es: string) => (props.lang === 'en' ? en : es)
const timestamp = (n: number) => new Date(n * 1000).toLocaleString(props.lang === 'en' ? 'en-US' : 'es-PE')
const observed = (v: unknown) => (v === undefined || v === null ? tr('Not measured', 'Sin medir') : String(v))
const archive = computed(() =>
  props.detail.execution === 'portable_observation' && props.detail.read_only ? props.detail.evidence : null,
)
const isCatalog = computed(() => props.detail.ticket.scope.ticket === 'CAT-18')
const links = computed(() => receiptLinks(archive.value, props.detail.ticket.scope.ticket))
const summary = computed(() => props.detail.timeline)
const attempts = computed<Obj[]>(() => props.activity?.attempts || [])
const focus = ref('')
const phases = computed(() => Array.from(new Set(attempts.value.map((a) => a.phase))))
const selected = computed(() => attempts.value.filter((a) => !focus.value || a.phase === focus.value))
const labels = computed<Record<string, string>>(() => ({
  request_digest: tr('Request', 'Solicitud'),
  base_sha: tr('Base commit', 'Commit base'),
  subject_digest: tr('Review subject', 'Objeto revisado'),
  manifest_digest: tr('Spec manifest', 'Manifiesto de la spec'),
  approval_digest: tr('Approval', 'Aprobación'),
  candidate_digest: tr('Candidate', 'Candidato'),
  candidate_sha: tr('Verified commit', 'Commit verificado'),
  inventory_digest: tr('Release inventory', 'Inventario para revisión de entrega'),
  dependency_receipt: tr('PILOT-42 receipt', 'Recibo de PILOT-42'),
  receipt_digest: tr('Independent CI receipt', 'Recibo de CI independiente'),
  thread_digest: tr('Thread', 'Hilo'),
  turn_digest: tr('Turn', 'Turno'),
  input_digest: tr('Input', 'Entrada'),
  output_digest: tr('Output', 'Salida'),
}))
watch(
  () => props.detail.ticket.revision_digest,
  () => (focus.value = ''),
)
</script>
<template>
  <section class="evidence">
    <div v-if="archive" class="stack portable">
      <div class="section-title">
        <h3>
          {{
            isCatalog ? tr('Private catalog', 'Catálogo privado') : tr('Portable pilot', 'Piloto portátil')
          }}
        </h3>
        <Badge>{{ tr('Read only', 'Solo lectura') }}</Badge>
      </div>
      <p>{{ archive.model }} · {{ tr('Operator observation', 'Observación del operador') }}</p>
      <p v-if="archive.approved_at">
        {{ tr('Spec approved', 'Spec aprobada') }} · {{ timestamp(archive.approved_at) }}
      </p>
      <div v-if="links" class="checks">
        <Badge tone="success">{{ tr('Build and QA verified', 'Build y QA verificados') }}</Badge>
        <p v-if="isCatalog">
          {{ archive.verified_jobs }} {{ tr('verified jobs', 'trabajos verificados') }} ·
          {{ timestamp(archive.completed_at) }}
        </p>
        <p v-else>
          {{ archive.passed }} {{ tr('checks passed', 'comprobaciones aprobadas') }} ·
          {{ timestamp(archive.completed_at) }}
        </p>
        <section
          v-if="isCatalog && archive.stage && archive.deployment === 'staged_smoke_verified'"
          class="stage-evidence stack"
        >
          <h4>{{ tr('Staged release', 'Entrega en staging') }}</h4>
          <div class="section-title">
            <Badge tone="success">READY · {{ tr('at inspection', 'al verificar') }}</Badge>
            <Badge>{{ tr('No traffic promoted', 'Sin promover tráfico') }}</Badge>
          </div>
          <p>{{ tr('Vercel target', 'Destino de Vercel') }} · {{ archive.stage.target }}</p>
          <p class="mono">{{ archive.stage.deployment_id }}</p>
          <p>{{ tr('Verified', 'Verificación') }} · {{ timestamp(archive.stage.verified_at) }}</p>
          <p>
            <strong>{{ archive.stage.http_checks }}</strong> {{ tr('HTTP checks', 'pruebas HTTP') }} ·
            <strong>{{ archive.stage.direct_checks }}</strong>
            {{ tr('private data checks', 'controles de acceso privado') }}
          </p>
          <p>{{ tr('Smoke completed', 'Prueba completada') }} · {{ timestamp(archive.stage.finished_at) }}</p>
          <p class="muted">
            {{
              tr(
                'This receipt records a past check. Opening the protected URL may require separate sign-in.',
                'Este recibo documenta una verificación anterior. La URL protegida puede requerir otro inicio de sesión.',
              )
            }}
          </p>
          <div class="actions">
            <a :href="archive.stage.release_url" target="_blank" rel="noopener noreferrer"
              >{{ tr('Release evidence', 'Evidencia de entrega') }} <ExternalLink :size="13"
            /></a>
            <a :href="archive.stage.url" target="_blank" rel="noopener noreferrer"
              >{{ tr('Protected URL', 'URL protegida') }} <ExternalLink :size="13"
            /></a>
          </div>
          <details>
            <summary>{{ tr('Delivery identifiers', 'Identificadores de entrega') }}</summary>
            <p>{{ archive.stage.url }}</p>
            <p
              v-for="(label, id) in {
                artifact_digest: tr('Prebuilt artifact', 'Artefacto preparado'),
                approvals_digest: tr('Environment approvals', 'Aprobaciones de entorno'),
                stage_archive_digest: tr('Deployment archive', 'Archivo de despliegue'),
                smoke_archive_digest: tr('Smoke archive', 'Archivo de pruebas'),
                receipt_digest: tr('Actions receipt', 'Recibo de Actions'),
              }"
              :key="id"
            >
              <small>{{ label }}</small
              ><code>{{ archive.stage[id] }}</code>
            </p>
          </details>
        </section>
        <p v-else-if="isCatalog" class="muted">
          {{
            tr(
              'Release review pending. These checks cover source code. Migration, hosting and private storage need separate evidence.',
              'Entrega pendiente de revisión. Los controles cubren el código. La migración, el alojamiento y el almacenamiento privado requieren evidencia aparte.',
            )
          }}
        </p>
        <div class="actions">
          <a v-for="(url, k) in links" :key="k" :href="url" target="_blank" rel="noopener noreferrer"
            >{{ k }}<ExternalLink :size="13"
          /></a>
        </div>
      </div>
      <Badge v-else tone="warning">{{
        tr('Independent CI unverified', 'CI independiente por verificar')
      }}</Badge>
      <p class="muted">
        {{
          tr(
            'This observation grants no local execution or deployment rights.',
            'Esta observación no concede permisos de ejecución local ni de despliegue.',
          )
        }}
      </p>
      <details>
        <summary>{{ tr('Trace approval to source', 'Seguir la aprobación hasta el código') }}</summary>
        <div
          v-for="k in [
            'request_digest',
            'base_sha',
            'subject_digest',
            'manifest_digest',
            'approval_digest',
            'candidate_digest',
            'candidate_sha',
            'receipt_digest',
            'dependency_receipt',
            'inventory_digest',
          ]"
          :key="k"
        >
          <template v-if="archive[k]"
            ><small>{{ labels[k] }}</small
            ><code>{{ archive[k] }}</code></template
          >
        </div>
      </details>
    </div>
    <div v-if="summary?.phases?.length">
      <h3>{{ tr('Latest evidence by stage', 'Última evidencia por etapa') }}</h3>
      <ol class="flat-list">
        <li v-for="s in summary.phases" :key="s.seq" class="signal">
          <Badge>#{{ s.seq }}</Badge>
          <div>
            <strong>{{ wording(s.phase) }} · {{ wording(s.action) }}</strong>
            <small
              >{{ wording(s.state) }} <span v-if="s.blocker">· {{ wording(s.blocker) }}</span></small
            >
            <small v-if="s.next">{{ tr('Next', 'Siguiente') }} · {{ wording(s.next) }}</small>
            <details v-if="s.evidence">
              <summary>{{ tr('Event reference', 'Referencia del evento') }}</summary>
              <code>{{ s.evidence }}</code>
            </details>
          </div>
        </li>
      </ol>
      <p class="muted">
        {{
          tr('Server projection from project event IDs', 'Proyección del servidor por eventos del proyecto')
        }}
        · {{ summary.event_ids.map((n: number) => '#' + n).join(', ') }}
      </p>
    </div>
    <template v-if="threadView">
      <p class="muted">
        {{
          tr(
            'Only recorded actions and receipts are shown. Checkpoints can be cumulative per thread.',
            'Se muestran acciones y recibos registrados. Los puntos de control pueden ser acumulados por hilo.',
          )
        }}
      </p>
      <div v-if="!attempts.length" class="empty">
        {{
          tr(
            'No recorded agent attempts for this revision.',
            'No hay intentos de agentes registrados para esta revisión.',
          )
        }}
      </div>
      <template v-else>
        <label
          >{{ tr('Filter attempts by stage', 'Filtrar intentos por etapa') }}
          <select v-model="focus">
            <option value="">{{ tr('All stages', 'Todas las etapas') }}</option>
            <option v-for="p in phases" :key="p" :value="p">{{ wording(p) }}</option>
          </select>
        </label>
        <article v-for="a in selected" :key="a.node + ':' + a.attempt" class="attempt">
          <div class="section-title">
            <strong>{{ a.node }} · #{{ a.attempt }}</strong
            ><Badge>{{ wording(a.state) }}</Badge>
          </div>
          <p>
            {{ a.provider || tr('Provider not recorded', 'Proveedor sin registrar') }}
            <span v-if="a.model">· {{ a.model }}</span> · {{ timestamp(a.started) }}
          </p>
          <p class="muted">
            {{ tr('Turn observed', 'Turno observado') }} ·
            {{ a.turn_observed ? tr('Yes', 'Sí') : tr('No', 'No') }}
          </p>
          <div class="property-grid">
            <div
              v-for="metric in [
                [tr('Total tokens', 'Tokens totales'), a.usage?.tokens],
                [tr('Input', 'Entrada'), a.usage?.input],
                [tr('Output', 'Salida'), a.usage?.output],
                [tr('Cached input', 'Entrada en caché'), a.usage?.cached_input],
                [tr('Reasoning tokens', 'Tokens de razonamiento'), a.usage?.reasoning_output],
                [tr('Elapsed ms', 'Duración en ms'), a.wall_ms],
                [tr('Tool requests', 'Solicitudes de herramientas'), a.tool_requests],
                [tr('Tool results', 'Resultados de herramientas'), a.tool_results],
              ]"
              :key="metric[0]"
            >
              <small>{{ metric[0] }}</small
              ><strong>{{ observed(metric[1]) }}</strong>
            </div>
          </div>
          <details>
            <summary>{{ tr('Evidence identifiers', 'Identificadores de evidencia') }}</summary>
            <div
              v-for="k in [
                'thread_digest',
                'turn_digest',
                'input_digest',
                'output_digest',
                'manifest_digest',
              ]"
              :key="k"
            >
              <template v-if="a[k]"
                ><small>{{ labels[k] }}</small
                ><code>{{ a[k] }}</code></template
              >
            </div>
          </details>
        </article>
      </template>
    </template>
  </section>
</template>
<style scoped>
.evidence {
  margin: 0.75rem 0;
  overflow-wrap: anywhere;
}
.signal {
  display: flex;
  align-items: start;
  gap: 0.8rem;
  border-top: 1px solid var(--border);
  padding: 0.65rem 0;
}
.evidence small,
.evidence code {
  display: block;
}
.evidence code {
  font-size: 11px;
  overflow-wrap: anywhere;
}
.signal > div {
  min-width: 0;
}
.evidence p {
  margin: 0.35rem 0;
}
.stage-evidence {
  border: 1px solid var(--border);
  border-radius: 12px;
  padding: 0.85rem;
  gap: 0.5rem;
}
.stage-evidence h4,
.stage-evidence p {
  margin: 0;
}
.stage-evidence .section-title {
  flex-wrap: wrap;
  gap: 0.4rem;
}
.evidence summary {
  cursor: pointer;
  color: var(--muted);
  font-size: 0.82rem;
}
.portable {
  padding: 1rem;
  border: 1px solid var(--border);
  border-radius: 12px;
  background: var(--input);
}
.checks a {
  display: inline-flex;
  gap: 0.25rem;
  align-items: center;
}
</style>
