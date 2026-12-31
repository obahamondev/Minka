<script setup lang="ts">
import { labelFor } from '../labels'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { ApiError, issueURL, type Client, type ImportCheck } from '../api'
import { privateLink, privatePage } from '../readerScope'
import type { Obj } from '../types'
import Button from './ui/button/Button.vue'
import Badge from './ui/badge/Badge.vue'
import TrackerImport from './TrackerImport.vue'
import Card from './ui/card/Card.vue'

const props = defineProps<{
  client: Client
  base: string
  lang: 'en' | 'es'
  link: Obj
  version: number
  fresh: boolean
  writable: boolean
  busy: boolean
  privateReader?: boolean
}>()
const emit = defineEmits<{ fail: [e: unknown]; refresh: []; open: [ticket: string]; checked: [result: ImportCheck] }>()
const wording = (value: unknown) => labelFor(value, props.lang)
const tr = (en: string, es: string) => (props.lang === 'en' ? en : es)
const stamp = (t: number) => new Date(t * 1000).toLocaleString(props.lang === 'en' ? 'en-US' : 'es-PE')
const reading = ref(false),
  accepted = ref(false),
  page = ref<Obj | null>(null)
const selected = ref('')
function imported(ticket: string, check?: ImportCheck) {
  if (check) emit('checked', check)
  selected.value = ''
  emit('refresh')
  emit('open', ticket)
}
function canImport(i: Obj) {
  return (
    valid.value &&
    !i.ticket &&
    i.state !== 'closed' &&
    page.value?.status === 'synced' &&
    i.observed_in &&
    i.observed_in === page.value.sync_id &&
    page.value.import_until * 1000 > now.value &&
    !!destination(i)
  )
}
const exact = computed(() => props.link.provider === 'github' && !!props.link.issue_number)
const number = computed(() => '#' + props.link.issue_number)
const local = computed(() => props.link.provider === 'local')
const incomplete = computed(() => !!props.privateReader && !privateLink(props.link))
const readable = computed(() => !incomplete.value && props.fresh && props.writable && !props.busy && !reading.value)
const now = ref(Date.now())
let request = 0
const timer = setInterval(() => (now.value = Date.now()), 1000)
onBeforeUnmount(() => {
  request++
  clearInterval(timer)
})
const valid = computed(
  () => !incomplete.value && !!props.link.verified && props.link.status === 'verified' && props.link.expires * 1000 > now.value &&
    (!exact.value || props.link.read_until * 1000 > now.value),
)
const state = computed(() => {
  if (incomplete.value) return 'binding_required'
  const s = props.link.status
  if (exact.value && !(props.link.read_until * 1000 > now.value)) return 'reader_expired'
  if (s === 'verified' && !valid.value) return 'expired'
  if (['checking', 'rate_limited'].includes(s) && props.link.expires > 0 && props.link.expires * 1000 <= now.value)
    return 'expired'
  return s
})
const currentStep = computed(() => {
  if (!valid.value) return 0
  const issue = page.value?.items?.[0]
  if (issue?.ticket) return 3
  return issue && canImport(issue) ? 2 : 1
})
const steps = computed(() => [
  tr('Verify', 'Verificar'),
  tr('Read issue', 'Leer incidencia'),
  tr('Review import', 'Revisar importación'),
  tr('Inspect ticket', 'Ver ticket'),
])
const syncProblem = computed(() => {
  switch (page.value?.status) {
    case 'revision_conflict':
      return tr(
        'The source returned different content for the same timestamp. Check the issue and sync again.',
        'El origen devolvió contenidos distintos para la misma fecha. Comprueba la incidencia y vuelve a sincronizar.',
      )
    case 'interrupted':
    case 'invalid_response':
    case 'unavailable':
      return tr(
        'This read was not accepted. Saved issues cannot be imported until a new read succeeds.',
        'No se aceptó esta lectura. Para importar incidencias guardadas, vuelve a leer el origen.',
      )
    case 'syncing':
      return tr(
        'A read is in progress. View saved issues to check its result before retrying.',
        'Hay una lectura en curso. Consulta las incidencias guardadas para comprobar el resultado antes de reintentar.',
      )
    default:
      return ''
  }
})
const destination = (i: Obj) =>
  issueURL(i.url, props.link.provider, props.link.scope, i.number, props.link.verified?.tenant)
const block = computed(
  () =>
    (
      ({
        binding_required: tr(
          'Ask the operator to bind this user and project.',
          'Solicita al operador que vincule el usuario y el proyecto.',
        ),
        reader_expired: tr(
          'The local reader expired. Check the board for a saved ticket, close the reader and revoke its token in GitHub. A new session requires a new grant.',
          'El lector local venció. Revisa en el tablero si el ticket se guardó, cierra el lector y revoca el token en GitHub. Otra sesión requiere un permiso nuevo.',
        ),
        connection_required: tr(
          'Verify read access to this resource.',
          'Verifica el acceso de lectura a este recurso.',
        ),
        expired: tr(
          'Verification expired. Check access again.',
          'La verificación venció. Comprueba de nuevo el acceso.',
        ),
        checking: tr(
          'Verification in progress. Refresh the receipt.',
          'Verificación en curso. Actualiza el recibo.',
        ),
        check_access: props.privateReader ? tr(
          'Access is unavailable. Imports are blocked. Check the selected repository, expiry and read access to Metadata, Issues and Contents in GitHub. If you revoked the token, close this window and confirm revocation in GitHub.',
          'No hay acceso. Se bloquean las importaciones. Comprueba en GitHub el repositorio elegido, la vigencia y la lectura de Metadata, Issues y Contents. Si revocaste el token, cierra la ventana y confirma la revocación en GitHub.',
        ) : tr(
          'Access is unavailable. Ask the operator to renew the grant.',
          'No hay acceso. Solicita al operador la renovación del permiso.',
        ),
        unavailable: tr(
          'The provider could not be reached. Refresh the receipt before checking again.',
          'No se pudo contactar al proveedor. Actualiza el recibo antes de volver a verificar.',
        ),
        invalid_response: tr(
          'This response could not be verified. Import remains blocked. Check the source before retrying.',
          'No se pudo verificar la respuesta. La importación sigue bloqueada. Comprueba el origen antes de reintentar.',
        ),
        revision_conflict: tr(
          'Conflicting issue revisions. Review the source before reading again.',
          'Hay versiones incompatibles de la incidencia. Revisa el origen antes de volver a leer.',
        ),
        rate_limited: tr(
          'The provider limited requests. Wait for the retry time.',
          'El proveedor limitó las solicitudes. Espera al siguiente intento.',
        ),
        scope_changed: tr(
          'The resource or branch changed. Review the pinned policy first.',
          'El recurso o la rama cambiaron. Revisa la política vigente.',
        ),
      }) as Record<string, string>
    )[state.value],
)
async function command(action: 'check' | 'sync' | 'list', offset = 0) {
  if (incomplete.value || reading.value || !props.writable || local.value || (action !== 'list' && !readable.value)) return
  if (action === 'sync' && (!accepted.value || !valid.value || !props.link.probe_id)) return
  if (action === 'check' && ['binding_required', 'reader_expired', 'checking', 'rate_limited'].includes(state.value)) return
  selected.value = ''
  const token = ++request
  reading.value = true
  accepted.value = false
  try {
    if (action === 'check') {
      await props.client.post(props.base + '/connection', { expected_version: props.version })
      if (token === request) emit('refresh')
      return
    }
    if (action === 'sync') {
      await props.client.post(props.base + '/tracker/sync', {
        expected_version: props.version,
        probe_id: props.link.probe_id,
        confirm_read: true,
      })
      if (token !== request) return
      emit('refresh')
    }
    const data = await props.client.get<Obj>(props.base + '/tracker/sync' + (offset ? '?offset=' + offset : ''))
    if (token !== request) return
    if (props.privateReader && !privatePage(data, props.link.issue_number)) throw new ApiError(409, 'review_scope')
    page.value = data
  } catch (e) {
    if (token === request) {
      page.value = null
      emit('fail', e)
    }
  } finally {
    if (token === request) reading.value = false
  }
}
watch(
  () => JSON.stringify([props.base, props.version, props.link.probe_id, state.value, props.writable,
    props.privateReader, props.link.scope, props.link.issue_number, props.link.read_until]),
  () => {
    request++
    selected.value = ''
    reading.value = false
    accepted.value = false
    page.value = null
    if (valid.value && props.writable) void command('list')
  },
  { immediate: true },
)
</script>
<template>
  <Card class="tracker-sync">
    <div class="section-title">
      <h2>{{ tr('Tracker connection', 'Conexión al gestor') }}</h2>
      <Badge :tone="valid ? 'success' : local ? 'neutral' : 'warning'"
        >{{ link.provider }} · {{ wording(state) }}</Badge
      >
    </div>
    <div v-if="incomplete" class="alert warning" role="alert" data-testid="reader-receipt-error">
      <p>{{ tr(
        'The reader scope or receipt is incomplete. No import is available. Refresh the receipt or close the reader.',
        'Falta el alcance del lector o un recibo válido. No se puede importar. Actualiza el recibo o cierra el lector.',
      ) }}</p>
      <Button v-if="writable" :disabled="busy || reading" @click="emit('refresh')">{{ tr('Refresh receipt', 'Actualizar recibo') }}</Button>
    </div>
    <p v-else-if="local" class="muted">
      {{
        tr(
          'Local tickets stay in the control plane. There is no external sync.',
          'Los tickets locales quedan en el plano de control. No hay sincronización externa.',
        )
      }}
    </p>
    <template v-else>
      <h3 class="break">{{ link.scope }}{{ exact ? ' ' + number : '' }}</h3>
      <template v-if="exact">
        <p v-if="privateReader">{{ tr(
          'Read-only issue metadata. Write the criteria locally. This flow does not link an OAuth identity or sync issue text.',
          'Solo lectura de metadatos. Escribe los criterios locales. Este flujo no vincula una identidad OAuth ni sincroniza el texto de la incidencia.',
        ) }}</p>
        <ol class="read-steps" :aria-label="tr('Import progress', 'Progreso de importación')">
          <li v-for="(step, i) in steps" :key="i" :aria-current="i === currentStep ? 'step' : undefined" :class="{ done: i < currentStep }">
            <span aria-hidden="true">{{ i < currentStep ? '✓' : i + 1 }}</span>{{ step }}
          </li>
        </ol>
        <p v-if="privateReader" class="muted" data-testid="reader-clock">{{ tr(
          'Local session only. Your GitHub grant may expire sooner or stay active after you quit. Revoke it in GitHub when done.',
          'El plazo es local. El permiso de GitHub puede vencer antes o seguir activo al cerrar. Revócalo en GitHub al terminar.',
        ) }}</p>
        <p class="muted">{{ tr(
          'Each check reads the private repository identity, the pinned commit and only issue ',
          'Cada verificación consulta la identidad del repositorio privado, el commit fijado y solo la incidencia ',
        ) }}{{ number }}. {{ tr('No GitHub writes. Local reader ends', 'Sin escrituras en GitHub. Fin del lector local') }} · {{ stamp(link.read_until) }}</p>
      </template>
      <p v-if="block" role="status">{{ block }}</p>
      <div class="property-grid">
        <div v-if="link.updated">
          <small>{{ tr('Checked', 'Verificación') }}</small
          ><strong>{{ stamp(link.updated) }}</strong>
        </div>
        <div v-if="link.expires">
          <small>{{
            link.status === 'rate_limited' ? tr('Retry after', 'Reintentar desde') :
              exact ? tr('Receipt expires', 'Vence el recibo') : tr('Expires', 'Caduca')
          }}</small
          ><strong>{{ stamp(link.expires) }}</strong>
        </div>
        <template v-if="valid">
          <div>
            <small>{{ tr('Resource', 'Recurso') }}</small
            ><strong>{{
              [link.verified.tenant, link.verified.resource_id, link.verified.board_id, link.verified.project_id]
                .filter(Boolean)
                .join(' · ')
            }}</strong>
          </div>
          <div>
            <small>{{ exact ? tr('Reads observed', 'Lecturas observadas') : tr('Verified reads', 'Lecturas verificadas') }}</small
            ><strong>{{ link.verified.verified_reads.join(' · ') }}</strong>
          </div>
          <div v-if="link.verified.head">
            <small>{{ link.verified.branch }}</small
            ><strong class="mono">{{ link.verified.head }}</strong>
          </div>
          <div>
            <small>{{ tr('Issue creation', 'Creación de incidencias') }}</small
            ><strong>{{
              link.create_configured
                ? tr('Requires preview and explicit consent', 'Requiere vista previa y consentimiento explícito')
                : tr('Read only', 'Solo lectura')
            }}</strong>
          </div>
        </template>
      </div>
      <div v-if="writable" class="actions">
        <Button
          :disabled="!readable || ['binding_required', 'reader_expired', 'checking', 'rate_limited'].includes(state)"
          @click="command('check')"
          >{{ exact ? tr('Verify issue ', 'Verificar incidencia ') + number : tr('Verify connection', 'Verificar conexión') }}</Button
        >
        <Button :disabled="busy || reading" @click="emit('refresh')">{{
          tr('Refresh receipt', 'Actualizar recibo')
        }}</Button>
      </div>
      <p v-if="reading" role="status">{{ tr('Retrieving status…', 'Consultando estado…') }}</p>
      <section v-if="valid && writable" class="stack">
        <div class="section-title">
          <h3>{{ tr('Issue sync', 'Sincronización de incidencias') }}</h3>
          <Badge v-if="page">{{ wording(page.status) }}</Badge>
        </div>
        <p v-if="page?.updated" class="muted">
          {{ tr('Last attempt', 'Último intento') }} · {{ stamp(page.updated) }}
        </p>
        <p v-if="syncProblem" role="status" class="alert warning">{{ syncProblem }}</p>
        <label class="checkbox"
          ><input type="checkbox" v-model="accepted" :disabled="!readable" />{{
            exact
              ? tr('Read only issue ', 'Leer solo la incidencia ') + number + tr(' and save its source reference locally.', ' y guardar la referencia localmente.')
              : tr(
                  'Read one provider page into this project. No external writes.',
                  'Leer una página del proveedor en el proyecto. Sin escrituras externas.',
                )
          }}</label
        >
        <div class="actions">
          <Button
            variant="primary"
            :disabled="!accepted || !readable || page?.status === 'syncing'"
            @click="command('sync')"
            >{{
              exact
                ? tr('Sync ', 'Sincronizar ') + number
                : page?.more
                ? tr('Read next page', 'Leer página siguiente')
                : tr('Sync issues', 'Sincronizar incidencias')
            }}</Button
          >
          <Button :disabled="reading || busy" @click="command('list')">{{
            tr('View saved issues', 'Ver incidencias guardadas')
          }}</Button>
        </div>
        <p class="muted" v-if="page && !page.items.length">
          {{ tr('No issues saved in this scope.', 'No hay incidencias guardadas en este ámbito.') }}
        </p>
        <ul class="flat-list" v-if="page">
          <li v-for="i in page.items" :key="i.id" class="item">
            <div>
              <span v-if="privateReader" class="mono">#{{ i.number }} · </span>
              <a v-else-if="destination(i)" :href="destination(i)" target="_blank" rel="noopener noreferrer">{{
                i.number
              }}</a>
              <strong>{{ i.title || tr('Title withheld', 'Título reservado') }}</strong>
              <small>{{ wording(i.state) }} · {{ stamp(i.updated) }}</small>
              <small v-if="i.source_state && i.source_state !== i.state"
                >{{ tr('Source', 'Origen') }} · {{ i.source_state }} → {{ wording(i.state) }}</small
              >
              <small v-if="i.ticket" class="mono break">{{ tr('Ticket', 'Ticket') }} · {{ i.ticket }}</small>
              <Badge v-if="i.change" tone="warning"
                >{{ tr('External change', 'Cambio externo') }} ·
                {{
                  i.change.status === 'review_required'
                    ? tr('Review required', 'Revisión pendiente')
                    : i.change.status
                }}</Badge
              >
            </div>
            <Button v-if="i.ticket" @click="emit('open', i.ticket)">{{
              tr('Inspect ticket', 'Inspeccionar ticket')
            }}</Button>
            <template v-else-if="canImport(i)">
              <Button v-if="selected !== i.id" :disabled="!readable" @click="selected = i.id">{{
                tr('Import issue', 'Importar incidencia')
              }}</Button>
              <TrackerImport
                v-else
                :key="base + i.observed_in + i.id"
                :item="i"
                :private-reader="privateReader"
                :time="now"
                :link="link"
                :client="client"
                :base="base"
                :version="version"
                :lang="lang"
                :fresh="readable"
                @fail="emit('fail', $event)"
                @cancel="selected = ''"
                @imported="imported"
              />
            </template>
            <small v-else-if="i.state !== 'closed'">{{
              exact ? tr('Read the issue again before import.', 'Vuelve a leer la incidencia para importarla.') : tr('Read this page again to import.', 'Vuelve a leer esta página para importar.')
            }}</small>
          </li>
        </ul>
        <Button v-if="page?.next_offset" :disabled="busy || reading" @click="command('list', page.next_offset)">{{
          tr('Older saved issues', 'Incidencias anteriores')
        }}</Button>
      </section>
    </template>
  </Card>
</template>
<style scoped>
.read-steps {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 10rem), 1fr));
  gap: 0.5rem;
  margin: 0.75rem 0;
  padding: 0;
  list-style: none;
  font-size: 0.875rem;
  color: var(--muted);
}
.read-steps li {
  display: flex;
  gap: 0.45rem;
  align-items: center;
  padding-block: 0.55rem;
  border-block-end: 2px solid var(--border);
}
.read-steps li[aria-current] {
  color: var(--brand2);
  border-color: currentColor;
  font-weight: 700;
}
.read-steps li.done span {
  color: var(--brand2);
}
.tracker-sync section {
  border-top: 1px solid var(--border);
  margin-top: 1rem;
  padding-top: 1rem;
}
.item {
  display: flex;
  flex-wrap: wrap;
  justify-content: space-between;
  gap: 1rem;
  padding: 0.8rem 0;
  border-bottom: 1px solid var(--border);
  overflow-wrap: anywhere;
}
.item small {
  display: block;
}
</style>
