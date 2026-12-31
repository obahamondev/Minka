<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, useSlots, watchEffect } from 'vue'
import {
  ArrowDownToLine,
  ArrowLeft,
  ArrowRight,
  ArrowUpRight,
  Box,
  Braces,
  Check,
  CheckCheck,
  ChevronRight,
  CodeXml,
  Database,
  Fingerprint,
  GitCommitHorizontal,
  ListChecks,
  LockKeyhole,
  Moon,
  Network,
  ScanLine,
  ShieldCheck,
  Sun,
  TicketCheck,
  X,
} from 'lucide-vue-next'
import { checkBundle, historyDigest } from './integrity'
import report from '../../internal/portable/history/pilot-42.json'
import projection from '../../internal/portable/history/pilot-42.json?raw'
import candidate from './main.go.txt?raw'
import checks from '../../pilots/PILOT-42/main_test.go?raw'
import mark from '../../assets/brand/svg/mark-dark.svg?inline'
import DeliveryLoop from './DeliveryLoop.vue'

const props = defineProps<{
  revision?: string
  language?: 'es' | 'en'
  palette?: 'light' | 'dark'
  modal?: boolean
}>()
const emit = defineEmits<{ close: [] }>()
const lang = ref<'es' | 'en'>(props.language ?? 'en')
const theme = ref(props.palette ?? 'dark')
// Only a separately assembled, offline browser record supplies this slot.
// The operator console and a plain CLI export remain pilot-only.
const hasTour = !props.modal && Boolean(useSlots().tour)
const slide = ref('')
const tr = (en: string, es: string) => (lang.value === 'es' ? es : en)
const locale = computed(() => tr('en-US', 'es-PE'))
const fmt = (n: number) => n.toLocaleString(locale.value)
const short = (digest: string) => digest.replace(/^sha256:/, '').slice(0, 12)
const date = computed(() =>
  new Intl.DateTimeFormat(locale.value, {
    timeZone: 'UTC',
    year: 'numeric',
    day: 'numeric',
    month: 'short',
  }).format(new Date(report.Completed)),
)
const utc = (v: string) => v.slice(11, 19) + ' UTC'
const elapsed = (v: { Started: string; Completed: string }) => Date.parse(v.Completed) - Date.parse(v.Started)
const duration = (ms: number) =>
  (ms / 1000).toLocaleString(locale.value, { maximumFractionDigits: 1, minimumFractionDigits: 1 }) + ' s'
const measured = elapsed(report.Spec) + elapsed(report.Development)
const started = Date.parse(report.Spec.Started)
const span = Date.parse(report.Completed) - started
const interval = (a: string, b: string) => Date.parse(b) - Date.parse(a)
const periods = computed(
  () =>
    [
      [tr('Design', 'Diseño'), report.Spec.Started, report.Spec.Completed, report.Spec.Tokens],
      [tr('Between turns', 'Entre turnos'), report.Spec.Completed, report.Development.Started, null],
      [
        tr('Development', 'Desarrollo'),
        report.Development.Started,
        report.Development.Completed,
        report.Development.Tokens,
      ],
      [
        tr('Until checks finished', 'Hasta el fin de QA y build'),
        report.Development.Completed,
        report.Completed,
        null,
      ],
    ] as const,
)
const active = ref(0)
const tab = ref(0)
const exact = ref(false)
const heading = ref<HTMLElement>()
const top = ref<HTMLElement>()
const repo = 'https://github.com/obahamondev/Minka'
const source = repo + '/blob/' + report.SHA + '/pilots/PILOT-42/'
const testURL = source + 'main_test.go'
const jobURL = repo + '/actions/runs/' + report.Run + '/job/'
const verdict = ref<'idle' | 'checking' | 'rejected' | 'blocked'>('idle')
const proof = ref<Awaited<ReturnType<typeof checkBundle>>>(null)
async function tamperTest() {
  verdict.value = 'checking'
  proof.value = null
  try {
    proof.value = await checkBundle(projection, candidate, checks)
    verdict.value = proof.value ? 'rejected' : 'blocked'
  } catch {
    verdict.value = 'blocked'
  }
}
const fileURL = 'data:application/json;charset=utf-8,' + encodeURIComponent(projection)
const steps = computed(() => [
  { name: tr('Ticket', 'Ticket'), meta: tr('Local HTTP service', 'Servicio HTTP local'), icon: TicketCheck },
  { name: tr('Design', 'Diseño'), meta: utc(report.Spec.Completed), icon: Network },
  {
    name: tr('Human approval', 'Aprobación humana'),
    meta: tr('Revision v1', 'Revisión v1'),
    icon: ShieldCheck,
  },
  { name: tr('Development', 'Desarrollo'), meta: utc(report.Development.Completed), icon: CodeXml },
  { name: tr('Build & QA', 'Build y QA'), meta: utc(report.Completed), icon: ListChecks },
  { name: tr('Evidence', 'Evidencia'), meta: tr('Receipt & hashes', 'Recibo y huellas'), icon: Fingerprint },
])
const titles = computed(() => [
  tr('Expose a readiness signal', 'Exponer una señal de disponibilidad'),
  tr('One spec, four views', 'Una spec, cuatro vistas'),
  tr('What did the reviewer approve?', '¿Qué se aprobó?'),
  tr('A second turn wrote the handler', 'Un segundo turno escribió el código'),
  tr('Two jobs checked the same commit', 'Dos trabajos verificaron el mismo commit'),
  tr('Trace the result to its source', 'Verificar el origen del resultado'),
])
const tabs = computed(() => [
  tr('Functional', 'Funcional'),
  tr('Architecture', 'Arquitectura'),
  tr('Data model', 'Modelo de datos'),
  tr('Technical spec', 'Spec técnica'),
])
const keys = ['ticket', 'design', 'approval', 'development', 'qa', 'evidence'] as const
const sections = ['functional', 'architecture', 'data', 'spec'] as const
const design = report.Design
// These line ranges refer only to the two digest-pinned files in this pilot.
// They are a reading guide, never a claim of instrumented code coverage.
const ranges: Record<string, [number, number, number, number]> = {
  'AC-01': [16, 18, 9, 19],
  'AC-02': [11, 15, 20, 26],
  'AC-03': [7, 10, 27, 33],
}
const cases = report.Criteria.map((ac) => {
  const [a, b, c, d] = ranges[ac.ID]!
  return {
    ...ac,
    handler: candidate
      .split('\n')
      .slice(a - 1, b)
      .join('\n'),
    test: checks
      .split('\n')
      .slice(c - 1, d)
      .join('\n'),
    lines: [a, b, c, d],
  }
})
const trace = ref('')
const hashes = computed(() => [
  [tr('Public report', 'Informe público'), historyDigest],
  [tr('Receipt file', 'Archivo del recibo'), report.ReceiptSHA256],
  [tr('Portable proof', 'Prueba portable'), report.Proof],
  [tr('SPEC answer', 'Respuesta SPEC'), report.SpecOutput],
  [tr('Specification', 'Especificación'), report.SpecDigest],
  [tr('Review manifest', 'Manifiesto de revisión'), report.Manifest],
  [tr('Source file', 'Archivo fuente'), report.Candidate],
  [tr('Review ZIP', 'ZIP de revisión'), report.ArchiveSHA256],
])
const stats = computed(() => [
  [tr('Measured tokens', 'Tokens medidos'), fmt(report.Tokens), tr('Across two turns', 'En dos turnos')],
  [
    tr('Turn time', 'Tiempo de turnos'),
    duration(measured),
    tr('Excludes the gap and CI', 'Sin la pausa ni CI'),
  ],
  [
    tr('Acceptance checks', 'Pruebas de aceptación'),
    report.Passed + ' / ' + report.Criteria.length,
    tr('Independent QA', 'QA independiente'),
  ],
  [
    tr('Cost in USD', 'Costo en USD'),
    tr('Unmeasured', 'Sin medir'),
    tr('No price in receipt', 'Recibo sin precio'),
  ],
])
const doc = (en: string, es: string) => (exact.value ? en : tr(en, es))
function setHash() {
  if (props.modal) return
  const suffix =
    active.value === 1
      ? '/' + sections[tab.value]
      : active.value === 4 && trace.value
        ? '/' + trace.value
        : ''
  const h = '#' + keys[active.value] + suffix
  if (location.hash !== h) location.hash = h
}
function switchView() {
  if (slide.value) setHash()
  else location.hash = '#console/overview'
}
function selectCase(id: string) {
  trace.value = trace.value === id ? '' : id
  setHash()
  if (trace.value) nextTick(() => document.getElementById('case-' + id)?.scrollIntoView({ block: 'nearest' }))
}
function go(i: number, focus = true, write = true) {
  if (i < 0 || i >= steps.value.length) return
  active.value = i
  if (write) setHash()
  if (focus)
    nextTick(() => {
      heading.value?.focus({ preventScroll: true })
      if (
        top.value &&
        (top.value.getBoundingClientRect().top < 0 ||
          (heading.value?.getBoundingClientRect().top ?? 0) > window.innerHeight * 0.55)
      ) {
        const start = window.innerWidth <= 640 ? heading.value : top.value
        start?.scrollIntoView({ block: 'start', behavior: 'instant' })
      }
    })
}
function focusStep(e: KeyboardEvent) {
  if (e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return
  const buttons = Array.from(
    (e.currentTarget as HTMLElement).querySelectorAll<HTMLButtonElement>('[data-step]'),
  )
  const pos = buttons.indexOf(e.target as HTMLButtonElement)
  if (pos < 0) return
  const target = {
    Home: 0,
    End: buttons.length - 1,
    ArrowRight: pos + 1,
    ArrowDown: pos + 1,
    ArrowLeft: pos - 1,
    ArrowUp: pos - 1,
  }[e.key]
  if (target === undefined) return
  e.preventDefault()
  buttons[(target + buttons.length) % buttons.length]?.focus()
}
watchEffect(() => {
  if (!props.modal && typeof document !== 'undefined') {
    document.documentElement.lang = lang.value
    document.title = slide.value
      ? tr('Recorded console', 'Consola grabada') + ' · Minka'
      : report.Ticket + ' · ' + steps.value[active.value]?.name + ' · Minka'
  }
})
function route() {
  const [name, section] = location.hash.slice(1).split('/')
  const wasTour = Boolean(slide.value)
  slide.value = hasTour && name === 'console' ? section || 'overview' : ''
  if (slide.value) return
  const step = keys.findIndex((k) => k === name)
  const i = sections.findIndex((k) => k === section)
  if (step === 1 && i !== -1) tab.value = i
  if (step === 4) trace.value = cases.find((ac) => ac.ID === section)?.ID ?? ''
  if (step !== active.value || wasTour) go(Math.max(0, step), wasTour, false)
}
function selectTab(i: number, e?: KeyboardEvent) {
  tab.value = i
  setHash()
  if (e) (e.currentTarget as HTMLElement).parentElement?.querySelectorAll('button')[i]?.focus()
}
function tabKey(e: KeyboardEvent) {
  const n = tabs.value.length
  const i = { Home: 0, End: n - 1, ArrowRight: (tab.value + 1) % n, ArrowLeft: (tab.value + n - 1) % n }[
    e.key
  ]
  if (i !== undefined) {
    e.preventDefault()
    selectTab(i, e)
  }
}
onMounted(() => {
  if (!props.modal) {
    route()
    window.addEventListener('hashchange', route)
  }
})
onBeforeUnmount(() => window.removeEventListener('hashchange', route))
</script>

<template>
  <div class="pj" :lang="lang" :data-tone="theme" data-pilot-review>
    <div class="pj-top">
      <div class="pj-wrap pj-bar">
        <div class="pj-brand">
          <img :src="mark" alt="" width="38" height="38" />Minka
          <span>{{ tr('Execution review', 'Revisión de ejecución') }}</span>
        </div>
        <div class="pj-controls">
          <span class="pj-locked"><LockKeyhole :size="13" />{{ tr('Read only', 'Solo lectura') }}</span>
          <button v-if="hasTour" type="button" class="pj-switch" data-switch-view @click="switchView">
            {{ slide ? report.Ticket : tr('Console', 'Consola') }}
          </button>
          <button
            type="button"
            :aria-label="tr('ES · Switch to Spanish', 'EN · Cambiar a inglés')"
            data-pilot-language
            @click="lang = lang === 'en' ? 'es' : 'en'"
          >
            {{ tr('ES', 'EN') }}
          </button>
          <button
            type="button"
            :aria-label="tr('Change theme', 'Cambiar tema')"
            data-pilot-theme
            @click="theme = theme === 'dark' ? 'light' : 'dark'"
          >
            <Sun v-if="theme === 'dark'" :size="18" /><Moon v-else :size="18" />
          </button>
          <button
            v-if="modal"
            type="button"
            :aria-label="tr('Close review', 'Cerrar revisión')"
            data-pilot-close
            @click="emit('close')"
          >
            <X :size="20" />
          </button>
        </div>
      </div>
    </div>
    <slot v-if="slide" name="tour" :language="lang" :slide="slide" :back="switchView" />
    <div v-else class="pj-wrap pj-body">
      <div class="pj-kicker">
        <span class="pj-key">{{ report.Ticket }}</span> <span>{{ report.Revision }}</span
        ><span>·</span><time :datetime="report.Completed">{{ date }}</time
        ><span>·</span>{{ tr('Recorded pilot', 'Piloto registrado') }}
      </div>
      <div class="pj-head">
        <h1>{{ tr('A readiness endpoint in Go', 'Disponibilidad de un servicio en Go') }}</h1>
        <span class="pj-pass"
          ><CheckCheck :size="17" />{{ tr('Build & QA passed', 'Build y QA aprobados') }}</span
        >
      </div>
      <p class="pj-lead">
        {{
          tr(
            'A synthetic ticket, two real model turns and independent checks. No live session or deployment.',
            'Un ticket sintético, dos turnos reales del modelo y controles independientes. Sin sesión en vivo ni despliegue.',
          )
        }}
      </p>
      <div class="pj-metrics" role="group" :aria-label="tr('Measurements', 'Mediciones')">
        <div v-for="[label, value, hint] in stats" :key="label">
          <span>{{ label }}</span
          ><strong>{{ value }}</strong
          ><small>{{ hint }}</small>
        </div>
      </div>
      <div ref="top" class="pj-work">
        <nav class="pj-steps" @keydown="focusStep" :aria-label="tr('Review steps', 'Pasos de revisión')">
          <button
            v-for="(s, i) in steps"
            :key="i"
            type="button"
            :aria-current="active === i ? 'step' : undefined"
            :data-step="keys[i]"
            @click="go(i)"
          >
            <span class="pj-glyph"><component :is="s.icon" :size="18" aria-hidden="true" /></span>
            <span
              ><strong>{{ s.name }}</strong
              ><small>{{ s.meta }}</small></span
            ><ChevronRight class="pj-next" :size="16" />
          </button>
        </nav>
        <article class="pj-content" aria-labelledby="pilot-heading">
          <div class="pj-inner" :key="active">
            <div class="pj-kicker">
              {{ String(active + 1).padStart(2, '0') }} / 06 <span class="pj-dash"></span>
              {{ steps[active]?.name }}
            </div>
            <h2 id="pilot-heading" tabindex="-1" ref="heading">{{ titles[active] }}</h2>
            <template v-if="active === 0">
              <p>
                {{
                  tr(
                    'Can the service accept requests? Answer a local probe with JSON on loopback only.',
                    '¿El servicio acepta solicitudes? Responde en JSON a una sonda en la interfaz local.',
                  )
                }}
              </p>
              <DeliveryLoop :lang="lang" />
              <div class="pj-wire">
                <code>GET /ready</code><ArrowRight :size="17" /><code>200 <b>{"status":"ready"}</b></code>
              </div>
              <p class="pj-note">
                {{
                  tr(
                    'The receipt starts at SPEC. Intake and triage have no timings. Deployment was outside this run.',
                    'El recibo empieza en SPEC. No hay tiempos de ingreso ni de triaje. El piloto excluyó el despliegue.',
                  )
                }}
              </p>
            </template>
            <template v-else-if="active === 1">
              <div class="pj-row">
                <span class="pj-hint"
                  >{{ fmt(report.Spec.Tokens) }} tokens · {{ duration(elapsed(report.Spec)) }} ·
                  {{ Object.keys(report.Files).length }} {{ tr('artifacts', 'artefactos') }}</span
                >
                <button
                  v-if="lang === 'es'"
                  class="pj-text"
                  type="button"
                  :aria-pressed="exact"
                  @click="exact = !exact"
                >
                  {{ exact ? 'Ver traducción' : 'Ver texto original' }}
                </button>
              </div>
              <div class="pj-tabs" role="tablist" :aria-label="tr('Design views', 'Vistas del diseño')">
                <button
                  v-for="(t, i) in tabs"
                  :id="'pilot-tab-' + i"
                  :key="i"
                  type="button"
                  role="tab"
                  :aria-selected="tab === i"
                  :tabindex="tab === i ? 0 : -1"
                  aria-controls="pilot-doc"
                  @keydown="tabKey"
                  @click="selectTab(i)"
                >
                  {{ t }}
                </button>
              </div>
              <section id="pilot-doc" role="tabpanel" tabindex="0" :aria-labelledby="'pilot-tab-' + tab">
                <template v-if="tab === 0">
                  <h3>{{ tr('Who needs this?', '¿Quién lo necesita?') }}</h3>
                  <p :lang="exact ? 'en' : lang">
                    {{ doc(design.Actor, 'Sonda de disponibilidad') }} ·
                    {{
                      doc(design.Purpose, 'Permitir que una sonda local determine si el servicio está listo.')
                    }}
                  </p>
                  <h3>{{ tr('Request and response', 'Solicitud y respuesta') }}</h3>
                  <p :lang="exact ? 'en' : lang">
                    {{ doc(design.Input, 'La sonda envía GET /ready.') }}
                    {{
                      doc(
                        design.Output,
                        'El servicio devuelve HTTP 200 con application/json y el campo status en ready.',
                      )
                    }}
                  </p>
                  <h3>{{ tr('Capability', 'Capacidad') }}</h3>
                  <p :lang="exact ? 'en' : lang">
                    {{ doc(design.Capability, 'El servicio informa si está listo sin guardar estado.') }}
                  </p>
                </template>
                <template v-else-if="tab === 1">
                  <div class="pj-graph">
                    <div>
                      <ScanLine :size="26" /><b>{{ tr('Local probe', 'Sonda local') }}</b
                      ><small>{{ tr('Actor', 'Actor') }}</small>
                    </div>
                    <div>
                      <code>GET /ready</code>
                      <svg
                        class="pj-path"
                        viewBox="0 0 148 33"
                        role="img"
                        :aria-label="
                          tr(
                            'The probe sends a GET request to Go. Go returns a JSON response to the probe.',
                            'La sonda envía una solicitud GET a Go. Go devuelve una respuesta JSON a la sonda.',
                          )
                        "
                      >
                        <path d="M3 8H144m-7 -6 7 6 -7 6" />
                        <path class="response" d="M145 25H4m7 -6 -7 6 7 6" />
                      </svg>
                      <code>200 · JSON</code>
                    </div>
                    <div><Box :size="26" /><b>Go · net/http</b><small>127.0.0.1:8080</small></div>
                  </div>
                  <p :lang="exact ? 'en' : lang">
                    {{
                      doc(
                        design.Summary,
                        'PILOT-42 añade un endpoint de disponibilidad en Go sin estado en el puerto 8080 local.',
                      )
                    }}
                  </p>
                  <p class="pj-note">
                    {{
                      tr(
                        'Approved design · one API component, one actor. Hosting and infrastructure are outside this design.',
                        'Diseño aprobado · un componente API y un actor. Este diseño no incluye alojamiento ni infraestructura.',
                      )
                    }}
                  </p>
                </template>
                <template v-else-if="tab === 2">
                  <div class="pj-state">
                    <Database :size="26" />
                    <div>
                      <h3>
                        {{
                          tr('Stateless · ER diagram not applicable', 'Sin estado · diagrama ER no aplicable')
                        }}
                      </h3>
                      <p :lang="exact ? 'en' : lang">
                        {{
                          doc(
                            design.Exclusion,
                            'No se requiere base de datos, acceso externo, despliegue ni shell.',
                          )
                        }}
                      </p>
                    </div>
                  </div>
                  <p>
                    {{
                      tr(
                        'The response is computed in memory. The design declares no tables, keys or migrations.',
                        'La respuesta se calcula en memoria. El diseño no declara tablas, claves ni migraciones.',
                      )
                    }}
                  </p>
                </template>
                <template v-else>
                  <template
                    v-for="[title, body] in [
                      [
                        tr('Decision', 'Decisión'),
                        doc(
                          design.Decision,
                          'Usar la biblioteca HTTP estándar de Go y verificar la ruta y el método exactos.',
                        ),
                      ],
                      [
                        tr('Alternative', 'Alternativa'),
                        doc(
                          design.Alternative,
                          'Usar un enrutador HTTP externo en vez de la biblioteca estándar de Go.',
                        ),
                      ],
                      [
                        tr('Security', 'Seguridad'),
                        doc(
                          design.Security,
                          'Escuchar solo en la interfaz local. Responder HTTP 405 para POST /ready y HTTP 404 para GET /ready/missing.',
                        ),
                      ],
                      [
                        tr('Availability', 'Disponibilidad'),
                        doc(design.Availability, 'El servicio escucha solo en 127.0.0.1:8080.'),
                      ],
                      [
                        tr('Rollout', 'Validación'),
                        doc(
                          design.Rollout,
                          'Ejecutar build y pruebas de CI por separado. Incluir TestReadiness, TestMethod y TestUnknown.',
                        ),
                      ],
                      [
                        tr('Rollback', 'Reversión'),
                        doc(
                          design.Rollback,
                          'Revertir el controlador de disponibilidad y repetir el build y las pruebas independientes.',
                        ),
                      ],
                    ]"
                    :key="title"
                    ><h3>{{ title }}</h3>
                    <p :lang="exact ? 'en' : lang">{{ body }}</p></template
                  >
                </template>
              </section>
            </template>
            <template v-else-if="active === 2">
              <p>
                {{
                  tr(
                    'The human decision covered revision v1, its exact manifest and the SPEC turn. Changing the reviewed inputs changes the approval subject.',
                    'La decisión humana cubrió v1, su manifiesto exacto y el turno SPEC. Si cambian las entradas revisadas, cambia el objeto de aprobación.',
                  )
                }}
              </p>
              <div class="pj-state">
                <ShieldCheck :size="28" />
                <div>
                  <h3>{{ tr('Decision recorded', 'Decisión registrada') }}</h3>
                  <code>{{ report.Manifest }}</code>
                </div>
              </div>
              <div class="pj-pair">
                <div>
                  <h3>{{ tr('In scope', 'Dentro del alcance') }}</h3>
                  <p>
                    {{
                      tr(
                        'One Go source file. Loopback only. Three acceptance criteria.',
                        'Un archivo Go. Solo interfaz local. Tres criterios de aceptación.',
                      )
                    }}
                  </p>
                </div>
                <div>
                  <h3>{{ tr('Outside approval', 'Fuera de la aprobación') }}</h3>
                  <p>
                    {{
                      tr(
                        'No deployment, database, external access or further execution.',
                        'Sin despliegue, base de datos, acceso externo ni ejecución adicional.',
                      )
                    }}
                  </p>
                </div>
              </div>
              <p class="pj-note">
                {{
                  tr(
                    'The original receipt includes a decision digest. The reviewer, approval time and expiry require the private journal and cannot be inferred here.',
                    'El recibo original incluye una huella de decisión. La identidad, la hora y el vencimiento requieren el diario privado.',
                  )
                }}
              </p>
            </template>
            <template v-else-if="active === 3">
              <div class="pj-row">
                <span class="pj-hint"
                  >{{ fmt(report.Development.Tokens) }} tokens ·
                  {{ duration(elapsed(report.Development)) }}</span
                ><a :href="source + 'main.go'" target="_blank" rel="noreferrer"
                  ><GitCommitHorizontal :size="17" />{{ short(report.SHA) }}<ArrowUpRight :size="15"
                /></a>
              </div>
              <p>
                {{
                  tr(
                    'A separate session returned Go source. The review below displays the exact candidate. It never executes the code.',
                    'Una sesión separada devolvió código Go. Esta vista muestra el candidato exacto sin ejecutarlo.',
                  )
                }}
              </p>
              <div class="pj-code">
                <span><Braces :size="15" />pilots/PILOT-42/main.go</span>
                <pre tabindex="0" role="region" aria-label="main.go"><code>{{candidate}}</code></pre>
              </div>
            </template>
            <template v-else-if="active === 4">
              <p>
                {{
                  tr(
                    'GitHub Actions checked the same source against the pre-existing acceptance tests. Build and QA had separate jobs.',
                    'GitHub Actions comprobó el mismo código con pruebas de aceptación preexistentes. El build y QA tuvieron trabajos separados.',
                  )
                }}
              </p>
              <div class="pj-jobs">
                <a
                  v-for="[name, id] in [
                    ['Build', report.BuildJob],
                    ['QA', report.QAJob],
                  ]"
                  :key="String(id)"
                  :href="jobURL + id"
                  target="_blank"
                  rel="noreferrer"
                  ><Check :size="18" />{{ name }}<small>#{{ id }}</small
                  ><ArrowUpRight :size="15"
                /></a>
              </div>
              <p class="pj-note">
                {{
                  tr(
                    'Select a criterion to compare the change with its independent test.',
                    'Elige un criterio para comparar el cambio con su prueba independiente.',
                  )
                }}
              </p>
              <div v-for="ac in cases" :key="ac.ID" class="pj-match">
                <button
                  class="pj-check"
                  type="button"
                  :data-case="ac.ID"
                  :aria-controls="'case-' + ac.ID"
                  :aria-expanded="trace === ac.ID"
                  @click="selectCase(ac.ID)"
                >
                  <Check :size="17" aria-hidden="true" />
                  <span>
                    <code>{{ ac.Input }}</code
                    ><small>{{ ac.ID }} · {{ ac.Check }}</small>
                  </span>
                  <code>{{ ac.Expected }}</code>
                  <ChevronRight :size="16" aria-hidden="true" />
                </button>
                <section
                  v-show="trace === ac.ID"
                  :id="'case-' + ac.ID"
                  class="pj-trace"
                  :aria-label="ac.ID + ' · ' + ac.Check"
                >
                  <div
                    v-for="[file, start, end, body] in [
                      ['main.go', ac.lines[0], ac.lines[1], ac.handler],
                      ['main_test.go', ac.lines[2], ac.lines[3], ac.test],
                    ]"
                    :key="file"
                  >
                    <a :href="source + file + '#L' + start + '-L' + end" target="_blank" rel="noreferrer">
                      {{ file }} · L{{ start }}–{{ end }}<ArrowUpRight :size="14" />
                    </a>
                    <pre
                      tabindex="0"
                      role="region"
                      :aria-label="ac.ID + ' · ' + file"
                    ><code>{{body}}</code></pre>
                  </div>
                  <p class="pj-note">
                    {{ tr('Both files at', 'Ambos archivos en') }} <code>{{ short(report.SHA) }}</code
                    >.
                    {{
                      tr(
                        'Selected lines for review. The job reports a pass for this test, without line coverage.',
                        'Líneas seleccionadas para revisión. El trabajo confirmó el resultado de la prueba sin medir cobertura por línea.',
                      )
                    }}
                  </p>
                </section>
              </div>
              <details data-offline-tests>
                <summary>
                  {{
                    tr('Inspect the original tests offline', 'Examinar las pruebas originales sin conexión')
                  }}
                </summary>
                <div class="pj-code">
                  <span><Braces :size="15" />pilots/PILOT-42/main_test.go</span>
                  <pre tabindex="0" role="region" aria-label="main_test.go"><code>{{checks}}</code></pre>
                </div>
              </details>
              <div class="pj-row">
                <a :href="testURL" target="_blank" rel="noreferrer"
                  >{{ tr('Tests on GitHub', 'Pruebas en GitHub') }}<ArrowUpRight :size="15"
                /></a>
                <a :href="report.URL" target="_blank" rel="noreferrer"
                  >GitHub Actions · {{ report.Run }} / {{ report.Attempt }}<ArrowUpRight :size="15"
                /></a>
              </div>
            </template>
            <template v-else>
              <p>
                {{
                  tr(
                    'This public report omits account, thread and decision IDs. Its source is an operator receipt with independent checks on GitHub. A digest identifies bytes. It does not sign in or grant approval.',
                    'El informe público omite identificadores de cuenta, hilo y decisión. Proviene de un recibo del operador contrastado con GitHub. Las huellas identifican archivos y no autorizan acciones.',
                  )
                }}
              </p>
              <div class="pj-row">
                <a class="pj-download" :href="fileURL" download="PILOT-42-history.json"
                  ><ArrowDownToLine :size="16" />{{ tr('Save report', 'Guardar informe') }}</a
                >
                <button v-if="hasTour" type="button" class="pj-forward" data-tour-next @click="switchView">
                  {{ tr('Recorded console', 'Consola grabada') }}<ArrowRight :size="17" />
                </button>
                <a :href="repo + '/commit/' + report.SHA" target="_blank" rel="noreferrer"
                  >{{ tr('Candidate', 'Candidato') }} · {{ short(report.SHA) }} <ArrowUpRight :size="15"
                /></a>
              </div>
              <details data-pilot-times>
                <summary>{{ tr('Recorded times · UTC', 'Horarios registrados · UTC') }}</summary>
                <div class="pj-period-heading">
                  <strong>{{
                    tr('First turn to checks complete', 'Del primer turno al fin de los controles')
                  }}</strong>
                  <code>{{ duration(span) }}</code>
                </div>
                <svg class="pj-periods" viewBox="0 0 1000 14" preserveAspectRatio="none" aria-hidden="true">
                  <rect
                    v-for="[label, start, end, count] in periods"
                    :key="label"
                    :x="(1000 * (Date.parse(start) - started)) / span"
                    :width="(1000 * interval(start, end)) / span"
                    height="14"
                    :class="{ measured: count !== null }"
                  />
                </svg>
                <dl class="pj-event-summary">
                  <div v-for="[label, start, end, count] of periods" :key="label">
                    <dt>
                      {{ label }} <small v-if="count !== null">· {{ fmt(count) }} tokens</small>
                    </dt>
                    <dd>
                      <span>{{ utc(start).slice(0, 8) }}</span> –
                      <time :datetime="end">{{ utc(end).slice(0, 8) }}</time> ·
                      {{ duration(interval(start, end)) }}
                    </dd>
                  </div>
                </dl>
                <p class="pj-note">
                  <time :datetime="report.Spec.Started">{{ utc(report.Spec.Started) }}</time> →
                  {{ utc(report.Completed) }}.
                  {{
                    tr(
                      'Teal marks model turns. Other intervals have no attribution. The receipt omits the decision time and CI start.',
                      'El turquesa indica turnos del modelo. Los demás intervalos carecen de atribución. El recibo omite la hora de aprobación e inicio de CI.',
                    )
                  }}
                </p>
              </details>
              <div class="pj-rejection">
                <h3>{{ tr('Would an altered report pass?', '¿Pasaría un informe alterado?') }}</h3>
                <p>
                  {{
                    tr(
                      'Check the report, code and tests. Add one token to a copy and compare its SHA-256 with the original.',
                      'Comprueba informe, código y pruebas. Suma un token a una copia y compara su SHA-256 con el original.',
                    )
                  }}
                </p>
                <button
                  type="button"
                  :disabled="verdict === 'checking'"
                  data-pilot-tamper
                  @click="tamperTest"
                >
                  <ScanLine :size="17" />{{ tr('Test integrity', 'Probar integridad') }}
                </button>
                <p role="status" :data-integrity="verdict" aria-live="polite">
                  <template v-if="verdict === 'rejected'">{{
                    tr(
                      'Original matched. Altered copy rejected.',
                      'Original verificado. Copia alterada rechazada.',
                    )
                  }}</template>
                  <template v-else-if="verdict === 'blocked'">{{
                    tr(
                      'Could not verify all files. Check the original file in the CLI.',
                      'No se pudieron verificar todos los archivos. Comprueba el original con la CLI.',
                    )
                  }}</template>
                </p>
                <dl class="pj-results" v-if="proof" data-verified-files>
                  <div
                    v-for="[label, digest] in [
                      [tr('Report', 'Informe') + ' · ' + fmt(report.Tokens), historyDigest],
                      ['main.go', proof.code],
                      ['main_test.go', proof.suite],
                      [tr('Altered copy', 'Copia alterada') + ' · ' + fmt(report.Tokens + 1), proof.copy],
                    ]"
                    :key="label"
                  >
                    <dt>{{ label }}</dt>
                    <dd>
                      <code :title="digest">{{ short(digest!) }}</code>
                      <strong>{{
                        digest === proof.copy ? tr('Rejected', 'Rechazada') : tr('Match', 'Coincide')
                      }}</strong>
                    </dd>
                  </div>
                </dl>
              </div>
              <div class="pj-state">
                <LockKeyhole :size="22" />
                <div>
                  <h3>{{ tr('Release stays closed', 'Entrega bloqueada') }}</h3>
                  <p>
                    {{
                      tr(
                        'This pilot authorized a build and tests only. Deployment needs a reviewed target and separate approval. No service was published.',
                        'El piloto autorizó build y pruebas. Desplegar requiere un destino revisado y una aprobación aparte. No se publicó ningún servicio.',
                      )
                    }}
                  </p>
                </div>
              </div>
              <details data-pilot-hashes>
                <summary>{{ tr('Receipt and source hashes', 'Huellas del recibo y del código') }}</summary>
                <div v-for="[name, value] in hashes" :key="name" class="pj-hash">
                  <b>{{ name }}</b
                  ><code>{{ value }}</code>
                </div>
              </details>
              <details data-pilot-artifacts>
                <summary>
                  {{ tr('Design artifacts', 'Artefactos del diseño') }} ·
                  {{ Object.keys(report.Files).length }}
                </summary>
                <div v-for="(file, name) in report.Files" :key="name" class="pj-hash">
                  <b>{{ name }} · {{ fmt(file.bytes) }} B</b><code>{{ file.sha256 }}</code>
                </div>
              </details>
              <p class="pj-note">
                {{
                  tr(
                    'Portable macOS observation. Model reported by the operator as Astra. The receipt omits the model name and price. No Linux worker or production claim.',
                    'Observación portable de macOS. El operador identificó el modelo como Astra. El recibo omite el nombre y el precio. No acredita worker Linux ni producción.',
                  )
                }}
              </p>
            </template>
          </div>
          <footer class="pj-footer">
            <button type="button" class="pj-back" v-if="active > 0" @click="go(active - 1)">
              <ArrowLeft :size="16" />{{ tr('Back', 'Atrás') }}
            </button>
            <span v-else class="pj-hint">{{
              hasTour ? tr('Pilot · 6 steps', 'Piloto · 6 pasos') : tr('6 steps · 90 s', '6 pasos · 90 s')
            }}</span>
            <button type="button" class="pj-forward" data-pilot-next @click="go((active + 1) % steps.length)">
              {{ active === steps.length - 1 ? tr('Start over', 'Volver al inicio') : steps[active + 1]?.name
              }}<ArrowRight :size="17" />
            </button>
          </footer>
        </article>
      </div>
      <div class="pj-end">
        <span>Minka · {{ tr('Portable pilot', 'Piloto portable') }} · macOS</span
        ><a
          v-if="revision"
          :href="repo + '/commit/' + revision"
          rel="noreferrer"
          target="_blank"
          data-pilot-revision
          >{{ tr('Viewer', 'Visor') }} · {{ short(revision) }}<ArrowUpRight :size="14" /></a
        ><a :href="report.URL" target="_blank" rel="noreferrer"
          >{{ tr('View original run', 'Ver ejecución original') }} <ArrowUpRight :size="14"
        /></a>
      </div>
    </div>
  </div>
</template>
<style scoped src="./journey.css"></style>
