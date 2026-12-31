<script setup lang="ts">
import { computed, nextTick, ref } from 'vue'
import {
  ArrowRight,
  Box,
  Braces,
  CheckCircle2,
  CircleDashed,
  Clock3,
  Database,
  Download,
  PackageCheck,
  FileCode2,
  FileText,
  GitCommitHorizontal,
  History,
  Laptop,
  Network,
  ScrollText,
  Server,
  ShieldCheck,
  TestTubeDiagonal,
} from 'lucide-vue-next'
import { labels, short, stamp, type Entry } from '../local'
import LocalDelivery from './LocalDelivery.vue'
const props = defineProps<{
  entry: Entry
  lang: 'en' | 'es'
  download: (name: string) => string
  locked: boolean
}>()
const emit = defineEmits<{ visit: [version: number]; decision: [] }>()
const panel = ref<HTMLElement>()
const delivery = ref<InstanceType<typeof LocalDelivery>>()
const t = computed(() => props.entry.ticket)
const tr = (en: string, es: string) => (props.lang === 'es' ? es : en)
const label = (id: string) => labels[id]?.[props.lang === 'es' ? 1 : 0] || id.replaceAll('_', ' ')
const section = ref('requirements')
const design = ref('architecture')
const code = ref('patch')
const steps = computed(() => [
  { key: 'requirements', name: tr('Scope', 'Alcance'), icon: ScrollText },
  { key: 'design', name: tr('Design', 'Diseño'), icon: Network },
  { key: 'code', name: tr('Code', 'Código'), icon: Braces },
  { key: 'checks', name: tr('Checks', 'Pruebas'), icon: TestTubeDiagonal },
  { key: 'delivery', name: tr('Delivery', 'Entrega'), icon: PackageCheck },
  { key: 'history', name: tr('Activity', 'Actividad'), icon: History },
])
const choices = computed(() => [
  ['architecture', tr('Architecture', 'Arquitectura')],
  ['data_model', tr('Data model', 'Modelo de datos')],
  ['technical', tr('Technical spec', 'Spec técnica')],
  ['functional', tr('Overview', 'Resumen funcional')],
])
const source = computed(() =>
  code.value === 'patch' ? props.entry.patch : code.value === 'source' ? props.entry.source : props.entry.tests,
)
const markdown = computed(() =>
  design.value === 'data_model'
    ? props.entry.data_model
    : design.value === 'technical'
      ? props.entry.technical
      : props.entry.functional,
)
const sections = computed(() =>
  markdown.value
    .split('\n## ')
    .slice(1)
    .map((block) => {
      const [title, ...items] = block.split('\n')
      return { title, items: items.filter((x) => x.startsWith('- ')).map((x) => x.slice(2)) }
    }),
)
const results = computed(() => [
  { label: tr('Build', 'Compilación'), data: t.value.build },
  { label: tr('Independent QA', 'QA independiente'), data: t.value.qa },
])
const files = computed(() => [
  { name: 'review.zip', digest: t.value.design.archive, label: tr('Design', 'Diseño'), icon: FileText },
  ...(t.value.package
    ? [{ name: 'package.zip', digest: t.value.package, label: tr('Package', 'Paquete'), icon: Box }]
    : []),
  { name: 'evidence.json', digest: '', label: tr('Event log', 'Registro'), icon: FileCode2 },
])
const success = computed(
  () => t.value.qa?.Exit === 0 && t.value.qa.Passed === 3 && t.value.candidate?.Head === t.value.qa.SHA,
)
const verified = computed(() => t.value.launch.checks?.length === 3)
const order = computed(() => [...props.entry.events].reverse())
function open(name: string) {
  section.value = name
}
// Explicit navigation moves focus. SSE updates never impersonate user input.
async function navigate(target: string) {
  let selector = '[data-view][aria-pressed=true]'
  if (target === 'technical') {
    section.value = 'design'
    design.value = 'technical'
    selector = '[data-design=technical]'
  } else if (target === 'build' || target === 'qa') {
    section.value = 'checks'
    selector = target === 'build' ? '[data-result=build]' : '[data-result=qa]'
  } else if (target === 'aws') {
    section.value = 'delivery'
    await nextTick()
    await delivery.value?.openPlan(true)
    return
  } else if (target === 'delivery' || target === 'receipt') {
    section.value = 'delivery'
    await nextTick()
    delivery.value?.openLocal()
    selector = target === 'receipt' ? '[data-ui=trace-check]' : '[data-ui=delivery-local]'
  } else {
    section.value = target
    if (target === 'code') code.value = 'patch'
  }
  await nextTick()
  const destination = panel.value?.querySelector<HTMLElement>(selector)
  if (!destination) return
  destination.focus({ preventScroll: true })
  destination.scrollIntoView({ block: 'start', inline: 'nearest' })
}
defineExpose({ open, navigate })
function showTests() {
  code.value = 'tests'
  section.value = 'code'
}
</script>

<template>
  <section ref="panel" class="lr-card lr-details" :aria-label="tr('Ticket evidence', 'Evidencias del ticket')">
    <nav class="lr-tabs" :aria-label="tr('Ticket sections', 'Secciones del ticket')">
      <button
        v-for="s in steps"
        :key="s.key"
        type="button"
        :data-view="s.key"
        :aria-pressed="section === s.key"
        @click="section = s.key"
      >
        <component :is="s.icon" :size="16" aria-hidden="true" />{{ s.name }}
      </button>
    </nav>
    <div class="lr-inset">
      <section v-if="section === 'requirements'">
        <div class="lr-between">
          <h2>{{ tr('Acceptance criteria', 'Criterios de aceptación') }}</h2>
          <span class="lr-chip" :class="{ good: success }">{{
            success ? '3 / 3 ' + tr('passed', 'aprobadas') : tr('Planned', 'Previstos')
          }}</span>
        </div>
        <p class="lr-dim">
          {{
            tr(
              'A local probe needs to tell a healthy endpoint from a wrong method or route.',
              'Una sonda local debe distinguir una respuesta válida de un método o una ruta incorrectos.',
            )
          }}
        </p>
        <div class="lr-checks">
          <div v-for="check in t.design.checks" :key="check.id" class="lr-check">
            <CheckCircle2 v-if="success" :size="17" class="lr-good" aria-hidden="true" />
            <CircleDashed v-else :size="17" aria-hidden="true" />
            <span class="mono">{{ check.request }}</span
            ><ArrowRight :size="15" aria-hidden="true" />
            <strong class="mono">{{ check.status }}</strong>
            <span class="lr-dim">{{
              check.status === 200
                ? 'JSON · ' + check.json_status
                : check.status === 405
                  ? 'Allow GET'
                  : tr('Not found', 'No encontrado')
            }}</span>
          </div>
        </div>
        <div class="lr-triage">
          <h3>{{ tr('Triage decision', 'Clasificación') }}</h3>
          <div class="lr-group">
            <span class="lr-chip">{{ tr('Feature', 'Funcionalidad') }}</span>
            <span class="lr-chip">{{ t.design.triage.priority }}</span>
            <span class="lr-chip">{{ tr('Low risk', 'Riesgo bajo') }}</span>
            <span class="lr-chip">{{ tr('Small', 'Pequeño') }}</span
            ><span class="lr-chip mono">{{ t.design.triage.scope.join(', ') }}</span>
          </div>
          <p class="lr-dim">
            {{
              tr(
                'One Go file. No database, external dependencies, credentials or public listener. The separate tests were fixed before development.',
                'Un archivo Go. Sin base de datos, dependencias externas, credenciales ni puerto público. Las pruebas independientes se fijaron antes del desarrollo.',
              )
            }}
          </p>
        </div>
        <div class="lr-group">
          <button class="lr-link" @click="section = 'design'">
            {{ tr('Inspect design', 'Ver diseño') }} <ArrowRight :size="14" />
          </button>
          <button class="lr-link" @click="showTests">
            {{ tr('Read the tests', 'Leer las pruebas') }} <ArrowRight :size="14" />
          </button>
        </div>
      </section>
      <section v-else-if="section === 'design'">
        <div class="lr-pills">
          <button
            v-for="[key, name] in choices"
            :key="key"
            :aria-pressed="design === key"
            :data-design="key"
            @click="design = key!"
          >
            {{ name }}
          </button>
        </div>
        <div v-if="design === 'architecture'" class="lr-architecture">
          <div class="lr-between">
            <span class="lr-kicker">{{ tr('Planned topology', 'Topología prevista') }}</span
            ><span class="lr-chip mono">127.0.0.1</span>
          </div>
          <div class="lr-nodes">
            <div class="lr-node">
              <Laptop :size="26" /><b>{{ tr('Health probe', 'Sonda local') }}</b
              ><small>{{ tr('Controller', 'Controlador') }} · Go</small>
            </div>
            <div class="lr-edge">
              <span class="mono">GET {{ t.design.draft.path }}</span
              ><ArrowRight :size="22" /><small>HTTP · JSON</small>
            </div>
            <div class="lr-node">
              <Server :size="26" /><b>{{ tr('Readiness API', 'API de estado') }}</b
              ><small>Go · net/http</small>
            </div>
          </div>
        </div>
        <p v-if="design === 'architecture'" class="lr-dim">
          {{
            tr(
              'The service inherits a loopback socket from the controller. The lifetime channel closes on parent exit. A separate timer enforces the three-minute limit.',
              'El controlador entrega al servicio un puerto de loopback. El cierre del proceso padre corta el canal de vida. Un temporizador limita la ejecución a tres minutos.',
            )
          }}
        </p>
        <div v-else class="lr-reader">
          <p v-if="design === 'data_model'" class="lr-group">
            <Database :size="18" />{{
              tr(
                'Stateless service. Only the controller journals the workflow in SQLite.',
                'Servicio sin estado. Solo el controlador registra el flujo en SQLite.',
              )
            }}
          </p>
          <div class="lr-between lr-reading-heading">
            <h2>{{ choices.find((c) => c[0] === design)?.[1] }}</h2>
            <button v-if="entry.current" type="button" data-ui="reader-decision" class="lr-link"
              @click="emit('decision')">
              <ShieldCheck :size="15" aria-hidden="true" />
              {{ tr('Decision', 'Decisión') }} · {{ t.id }} · r{{ t.revision }}
              <ArrowRight :size="14" aria-hidden="true" />
            </button>
          </div>
          <small v-if="lang === 'es'">Documento original en inglés. El ZIP incluye el lector en español.</small>
          <small v-if="design === 'technical'" data-ui="spec-budget">
            {{ tr(
              'Limits below are design assumptions. Observed usage is shown separately. This local template makes no model calls.',
              'Los límites son supuestos del diseño. El consumo observado figura aparte. Esta plantilla local no llama a modelos.',
            ) }}
          </small>
          <div v-for="(block, index) in sections" :key="index" lang="en">
            <h3>{{ block.title }}</h3>
            <p v-for="(item, i) in block.items" :key="i">{{ item }}</p>
          </div>
        </div>
        <details class="lr-proof">
          <summary>
            {{ t.design.artifacts }} {{ tr('verified design files', 'archivos de diseño verificados') }}
          </summary>
          <p>{{ tr('Manifest', 'Manifiesto') }}</p>
          <code>{{ t.design.manifest }}</code>
          <p>{{ tr('Independent test source', 'Fuente de pruebas independientes') }}</p>
          <code>{{ t.design.test_hash }}</code>
          <p>review.zip</p>
          <code>{{ t.design.archive }}</code>
        </details>
      </section>
      <section v-else-if="section === 'code'">
        <div class="lr-pills">
          <button :aria-pressed="code === 'patch'" @click="code = 'patch'">Diff</button>
          <button :aria-pressed="code === 'source'" @click="code = 'source'">main.go</button>
          <button :aria-pressed="code === 'tests'" @click="code = 'tests'">acceptance_test.go</button>
        </div>
        <p v-if="t.candidate" class="lr-group mono">
          <GitCommitHorizontal :size="17" />{{ short(t.candidate.Base) }} → {{ short(t.candidate.Head) }}
        </p>
        <div v-if="source" class="lr-code">
          <pre
            tabindex="0"
            role="region"
            :aria-label="code"
          ><span v-for="(line,i) in source.trimEnd().split('\n')" :key="i" :class="{added:code==='patch'&&line.startsWith('+')}" ><i aria-hidden="true">{{i+1}}</i>{{line}}<br></span></pre>
          <code>{{
            code === 'tests'
              ? t.design.test_hash
              : code === 'source'
                ? t.candidate?.Files['main.go']
                : t.candidate?.Diff
          }}</code>
        </div>
        <div v-else class="lr-hint">
          <FileCode2 :size="28" />
          <p>
            {{
              tr(
                'The candidate appears after design approval. Review the locked tests now.',
                'El candidato aparece tras aprobar el diseño. Ya puedes revisar las pruebas fijadas.',
              )
            }}
          </p>
          <button class="lr-link" @click="code = 'tests'">
            {{ tr('View test code', 'Ver pruebas') }}<ArrowRight :size="14" />
          </button>
        </div>
      </section>
      <section v-else-if="section === 'checks'">
        <h2>{{ tr('One commit, independent checks', 'Un commit, pruebas independientes') }}</h2>
        <p class="lr-dim">
          {{
            tr(
              'Separate, clean Git checkouts. QA uses the original ticket and the test digest sealed alongside the design.',
              'Repositorios Git limpios por separado. QA usa la solicitud original y el hash de pruebas sellado junto al diseño.',
            )
          }}
        </p>
        <div v-if="t.candidate" class="lr-hash">
          <GitCommitHorizontal :size="19" /><code>{{ t.candidate.Head }}</code>
        </div>
        <section v-for="(result, i) in results" :key="i" class="lr-receipt" :data-result="i ? 'qa' : 'build'"
          tabindex="-1" :aria-label="result.label">
          <div class="lr-between">
            <b>{{ result.label }}</b>
            <span
              v-if="result.data"
              class="lr-chip mono"
              :class="{ good: result.data.Exit === 0 && (!i || success) }"
            >
              exit {{ result.data.Exit }} · {{ result.data.DurationMS }} ms
              <template v-if="i"> · {{ result.data.Passed }}/3</template>
            </span>
            <small v-else>{{ tr('Pending', 'Pendiente') }}</small>
          </div>
          <details v-if="result.data" class="lr-proof">
            <summary>{{ result.data.Toolchain }} · {{ short(result.data.SHA) }}</summary>
            <p>SHA</p>
            <code>{{ result.data.SHA }}</code>
            <p>{{ tr('Command', 'Comando') }}</p>
            <code>{{ result.data.CommandHash }}</code>
            <p>Log</p>
            <code>{{ result.data.LogDigest }}</code>
          </details>
        </section>
        <div class="lr-receipt">
          <div class="lr-between">
            <b>{{ tr('HTTP checks', 'Pruebas HTTP') }}</b
            ><span class="lr-chip" :class="{ good: verified }">{{
              verified ? '3 / 3' : tr('Pending', 'Pendientes')
            }}</span>
          </div>
          <div v-for="c in t.launch.checks" :key="c.request" class="lr-between mono">
            <span>{{ c.request }}</span
            ><b>{{ c.status }} · {{ c.elapsed_ms }} ms</b>
          </div>
          <p v-if="t.launch.closed" class="lr-good">
            {{ tr('Port closure verified', 'Cierre del puerto verificado') }}
          </p>
        </div>
        <details v-if="t.binary" class="lr-proof">
          <summary>{{ tr('Artifact digests', 'Huellas de artefactos') }}</summary>
          <p>bin/service</p>
          <code>{{ t.binary }}</code>
          <template v-if="t.package"
            ><p>package.zip</p>
            <code>{{ t.package }}</code></template
          >
        </details>
      </section>
      <LocalDelivery ref="delivery" v-else-if="section === 'delivery'" :entry="entry" :lang="lang" :download="download" />
      <section v-else>
        <div class="lr-between">
          <h2>{{ tr('Immutable history', 'Historial inmutable') }}</h2>
          <span class="lr-chip"><Clock3 :size="12" />{{ entry.events.length }} {{ tr('events', 'eventos') }}</span>
        </div>
        <p class="lr-dim">
          {{
            tr(
              'Each entry is bound to the previous digest. Select a version to inspect a read-only snapshot.',
              'Cada evento se enlaza con el hash anterior. Selecciona una versión para inspeccionarla en modo de lectura.',
            )
          }}
        </p>
        <ol class="lr-history">
          <li v-for="ev in order" :key="ev.sequence">
            <button
              :disabled="locked"
              :aria-current="ev.version === t.version ? 'step' : undefined"
              :data-event="ev.action"
              @click="emit('visit', ev.version)"
            >
              <time class="mono">{{ stamp(ev.at) }}</time>
              <span
                ><b>{{ label(ev.stage === 'queued' && ev.action === 'spec_approved' ? 'queue_admitted' : ev.action) }}</b
                ><small>{{ label(ev.actor) }} · r{{ ev.revision }} · v{{ ev.version }}</small></span
              >
              <small class="mono">{{ short(ev.hash) }}</small>
            </button>
          </li>
        </ol>
      </section>
    </div>
    <div class="lr-return" v-if="entry.current">
      <button type="button" data-ui="back-decision" class="lr-link" @click="emit('decision')">
        <ShieldCheck :size="15" />
        {{ tr('Decision & status', 'Decisión y estado') }} · {{ t.id }} · r{{ t.revision }}
        <ArrowRight :size="14" />
      </button>
    </div>
    <footer class="lr-files">
      <span class="lr-group"><ShieldCheck :size="15" /> {{ tr('Evidence', 'Evidencia') }}</span>
      <a
        v-for="file in files"
        :key="file.name"
        :href="download(file.name)"
        :download="file.name"
        :title="file.digest || file.name"
        :data-artifact="file.name"
      >
        <Download :size="14" aria-hidden="true" /> {{ file.label }}
      </a>
    </footer>
  </section>
</template>
