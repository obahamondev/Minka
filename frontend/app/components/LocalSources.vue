<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import {
  Check,
  ChevronRight,
  CircleAlert,
  Clock3,
  CloudOff,
  FileInput,
  FlaskConical,
  KeyRound,
  Link2,
  LockKeyhole,
  RefreshCw,
  ShieldCheck,
  Unplug,
  Webhook,
} from 'lucide-vue-next'
import {
  labels,
  pinCurrent,
  providerName,
  short,
  stamp,
  type Provider,
  type Snapshot,
  type Source,
  type SourceAction,
} from '../local'
import Button from './ui/button/Button.vue'

const props = defineProps<{
  snapshot: Snapshot
  provider: Provider
  now: number
  lang: 'en' | 'es'
  author: boolean
  disabled: boolean
  notice?: { provider: Provider; code: string }
}>()
const emit = defineEmits<{
  select: [provider: Provider]
  sync: [source: Source, action: SourceAction]
  preview: [source: Source]
  visit: [ticket: string]
}>()
const tr = (a: string, b: string) => (props.lang === 'en' ? a : b)
const label = (s: string) => labels[s]?.[props.lang === 'en' ? 0 : 1] || s
const selected = computed(() => props.snapshot.sources.find((x) => x.target.provider === props.provider)!)
const caption = (s: Source) => (s.access === 'reading' && props.now >= (s.expires || 0) ? 'expired' : s.access)
const open = computed(() => caption(selected.value) === 'reading')
const wait = computed(() => Math.max(0, Math.ceil(((selected.value.retry_at || 0) - props.now) / 1000)))
const row = computed(() => props.snapshot.tickets.find((t) => t.id === selected.value.ticket))
const same = computed(() => row.value?.origin && pinCurrent(selected.value, row.value.origin, props.now))
const busy = computed(
  () =>
    !!row.value &&
    [
      'starting',
      'probing',
      'stopping',
      'live',
      'developing',
      'building',
      'testing',
      'packaging',
      'closure_unconfirmed',
    ].includes(row.value.stage),
)
const pending = ref<SourceAction>()
const warning = ref<HTMLDialogElement>()
const actionTitle = computed(
  () =>
    ({
      change: tr('Change the source requirement', 'Cambiar el requisito de origen'),
      close: tr('Close the source issue', 'Cerrar el ticket de origen'),
      revoke: tr('Revoke reader access', 'Revocar el acceso de lectura'),
      expire: tr('Expire this grant', 'Vencer este permiso'),
    })[pending.value as 'change' | 'close' | 'revoke' | 'expire'] || '',
)
const grants = computed(
  () =>
    ({
      github: tr(
        'This example never contacts GitHub. The separate TEST reader needs a valid read-only grant for Metadata, Issues and Contents in one repository. OAuth login is independent.',
        'Este ejemplo no contacta a GitHub. El lector TEST independiente requiere acceso vigente de solo lectura a Metadata, Issues y Contents de un repositorio. El inicio OAuth va por separado.',
      ),
      jira: tr(
        'Pin the site and project ID, request Browse Projects and verify the board mapping.',
        'Fija el sitio y el ID del proyecto, solicita Browse Projects y comprueba el tablero.',
      ),
      linear: tr(
        'Pin the team ID and verify read access to issues. Project access is a separate check.',
        'Fija el ID del equipo y comprueba la lectura de tickets. El proyecto se verifica por separado.',
      ),
    })[props.provider],
)
const canImport = computed(
  () =>
    open.value &&
    !selected.value.retry_at &&
    selected.value.origin?.state === 'ready' &&
    !busy.value &&
    (!same.value ||
      (row.value?.stage === 'awaiting_review' && !!row.value.expires && props.now >= row.value.expires) ||
      ['rejected', 'canceled', 'failed', 'interrupted', 'rolled_back'].includes(row.value?.stage || '')),
)
const note = computed(() => {
  if (caption(selected.value) === 'expired') return 'source_expired'
  if (caption(selected.value) === 'revoked') return 'source_revoked'
  if (selected.value.origin?.state === 'closed') return 'closed'
  return props.notice?.provider === props.provider ? props.notice.code : ''
})
const warningNote = computed(() => ['source_revoked', 'source_expired', 'closed'].includes(note.value))
const pendingVersion = ref(-1)
function ask(action: SourceAction) {
  pendingVersion.value = selected.value.version
  pending.value = action
  warning.value?.showModal()
}
function confirm() {
  if (pending.value && selected.value.version === pendingVersion.value && !props.disabled) {
    warning.value?.close()
    emit('sync', selected.value, pending.value)
  }
}
watch(
  () => props.provider,
  () => warning.value?.close(),
)
</script>
<template>
  <section
    class="lr-sources lr-screen"
    data-screen="sources"
    :aria-label="tr('Issue sources', 'Fuentes de tickets')"
  >
    <div class="lr-between">
      <div>
        <div class="lr-kicker lr-group"><Link2 :size="15" />{{ tr('Intake', 'Entrada') }}</div>
        <h1 tabindex="-1">{{ tr('Ticket sources', 'Fuentes de tickets') }}</h1>
      </div>
      <span class="lr-lab"><FlaskConical :size="15" />{{ tr('Synthetic input', 'Entrada sintética') }}</span>
    </div>
    <p class="lr-lead">
      {{
        tr(
          'Connect a synthetic reader and preview one issue. No provider login or external write.',
          'Conecta un lector sintético y revisa un ticket. Sin iniciar sesión en el proveedor ni escribir fuera de este equipo.',
        )
      }}
    </p>
    <div role="group" :aria-label="tr('Select a tracker', 'Elegir gestor')" class="lr-providers">
      <button
        v-for="source in snapshot.sources"
        :key="source.target.provider"
        :data-provider="source.target.provider"
        :aria-pressed="source.target.provider === provider"
        :disabled="disabled"
        @click="emit('select', source.target.provider)"
      >
        <span class="lr-monogram">{{
          source.target.provider === 'github' ? 'GH' : source.target.provider === 'jira' ? 'J' : 'L'
        }}</span>
        <span
          ><b>{{ providerName[source.target.provider] }}</b
          ><small>{{ label(caption(source)) }}</small></span
        >
        <Check v-if="provider === source.target.provider" :size="18" />
      </button>
    </div>
    <div class="lr-source-grid">
      <article class="lr-card lr-inset">
        <div class="lr-between">
          <div class="lr-kicker">{{ tr('Read configuration', 'Configuración de lectura') }}</div>
          <span class="lr-group" :class="open ? 'lr-good' : 'lr-dim'"
            ><LockKeyhole :size="14" />{{ label(caption(selected)) }}</span
          >
        </div>
        <h2>{{ providerName[provider] }} <span class="lr-dim">/</span> {{ selected.target.scope }}</h2>
        <dl class="lr-meta">
          <div>
            <dt>
              {{
                provider === 'github'
                  ? tr('Repository', 'Repositorio')
                  : provider === 'jira'
                    ? tr('Project', 'Proyecto')
                    : tr('Team', 'Equipo')
              }}
            </dt>
            <dd class="mono">{{ selected.target.resource }}</dd>
          </div>
          <div>
            <dt>{{ tr('Readiness rule', 'Regla de entrada') }}</dt>
            <dd class="mono">{{ selected.target.ready }} → {{ label('ready') }}</dd>
          </div>
          <div v-if="selected.reads">
            <dt>{{ tr('Test reads', 'Lecturas de prueba') }}</dt>
            <dd>{{ selected.reads.join(' · ') }}</dd>
          </div>
          <div v-if="selected.observed">
            <dt>{{ tr('Last sync', 'Última lectura') }}</dt>
            <dd>{{ stamp(selected.observed) }} · v{{ selected.version }}</dd>
          </div>
          <div v-if="selected.expires && open">
            <dt>{{ tr('Read expires', 'Vence la lectura') }}</dt>
            <dd>{{ stamp(selected.expires) }} · {{ tr('Grant', 'Permiso') }} {{ selected.origin?.grant }}</dd>
          </div>
        </dl>
        <p v-if="!!selected.retry_at" role="status" class="lr-warning lr-group" data-ui="source-rate">
          <Clock3 :size="15" />{{ label('rate_limited') }}
          {{ wait ? wait + ' s' : tr('Refresh to resume.', 'Actualiza para continuar.') }}
        </p>
        <div v-if="author" class="lr-group">
          <Button
            v-if="!open"
            variant="primary"
            data-ui="source-connect"
            :disabled="disabled || !!wait"
            @click="emit('sync', selected, 'connect')"
          >
            <Link2 :size="16" />{{
              selected.version
                ? tr('Reconnect test reader', 'Reconectar lector de prueba')
                : tr('Connect test reader', 'Conectar lector de prueba')
            }}
          </Button>
          <template v-else>
            <Button
              data-ui="source-refresh"
              :disabled="disabled || !!wait"
              @click="emit('sync', selected, 'refresh')"
              ><RefreshCw :size="15" />{{ tr('Refresh', 'Actualizar') }}</Button
            >
            <Button data-ui="source-revoke" variant="ghost" :disabled="disabled" @click="ask('revoke')"
              ><Unplug :size="15" />{{ tr('Revoke', 'Revocar') }}</Button
            >
          </template>
        </div>
        <p v-else class="lr-dim">
          {{ tr('Only the creator manages this source.', 'Solo el creador gestiona esta fuente.') }}
        </p>
        <p class="lr-group" :class="warningNote ? 'lr-warning' : 'lr-good'" role="status"
          v-if="note && !selected.retry_at && note !== 'rate_limited'" data-ui="source-note">
          <CircleAlert v-if="warningNote" :size="16" /><ShieldCheck v-else :size="16" />
          {{ note === 'closed'
            ? tr('Issue closed. Reopen the example before importing.', 'Ticket cerrado. Reabre el ejemplo para importar.')
            : label(note) }}
        </p>
        <details v-if="author && open" class="lr-experiments">
          <summary><Webhook :size="15" /> {{ tr('Test changes and failures', 'Probar cambios y fallos') }}</summary>
          <p class="lr-dim">
            {{
              tr(
                'Replay one signed event, change the issue, or test a blocked read. No external request.',
                'Reenvía un evento firmado, cambia el ticket o prueba una lectura bloqueada. Sin solicitudes externas.',
              )
            }}
          </p>
          <div class="lr-group">
            <Button
              size="sm"
              data-ui="source-deliver"
              :disabled="disabled || !!selected.retry_at"
              @click="emit('sync', selected, 'deliver')"
              >{{ tr('Deliver event', 'Enviar evento') }}</Button
            >
            <Button
              size="sm"
              data-ui="source-change"
              :disabled="disabled || !!selected.retry_at || selected.origin?.state === 'closed'"
              @click="ask('change')"
              >{{ tr('Change issue', 'Cambiar ticket') }}</Button
            >
            <Button
              v-if="selected.origin?.state === 'closed'"
              size="sm"
              data-ui="source-reopen"
              :disabled="disabled || !!selected.retry_at"
              @click="emit('sync', selected, 'reopen')"
              >{{ tr('Reopen', 'Reabrir') }}</Button
            >
            <Button
              v-else
              size="sm"
              data-ui="source-close"
              :disabled="disabled || !!selected.retry_at"
              @click="ask('close')"
              >{{ tr('Close issue', 'Cerrar ticket') }}</Button
            >
            <Button
              size="sm"
              data-ui="source-throttle"
              :disabled="disabled || !!selected.retry_at"
              @click="emit('sync', selected, 'throttle')"
              >HTTP 429</Button
            >
            <Button size="sm" data-ui="source-expire" :disabled="disabled" @click="ask('expire')">{{
              tr('Expire access', 'Vencer permiso')
            }}</Button>
          </div>
          <small data-ui="hook-count"
            >{{ tr('Unique signed events', 'Eventos firmados únicos') }} · {{ selected.hooks }}</small
          >
        </details>
      </article>
      <div class="lr-source-stack">
        <article v-if="selected.origin && selected.draft" class="lr-card lr-inset lr-issue">
          <div class="lr-between">
            <div class="lr-kicker">
              {{
                open && !selected.retry_at
                  ? tr('Test issue', 'Ticket de prueba')
                  : tr('Last observation', 'Última observación')
              }}
            </div>
            <b class="mono">{{ provider === 'github' ? '#' : '' }}{{ selected.origin.external }}</b>
          </div>
          <h2>{{ selected.draft.title }}</h2>
          <code>GET {{ selected.draft.path }} → 200 · {{ selected.draft.status }}</code>
          <dl class="lr-meta">
            <div>
              <dt>{{ tr('Source ID', 'ID de origen') }}</dt>
              <dd class="mono">{{ selected.origin.native }}</dd>
            </div>
            <div>
              <dt>{{ tr('Status mapping', 'Estado normalizado') }}</dt>
              <dd>{{ selected.origin.raw_state }} → {{ label(selected.origin.state) }}</dd>
            </div>
            <div>
              <dt>{{ tr('Revision', 'Revisión') }}</dt>
              <dd>
                r{{ selected.origin.serial }} · <code>{{ short(selected.origin.content) }}</code>
              </dd>
            </div>
          </dl>
          <p v-if="row && !same" class="lr-warning">{{ label('source_blocked') }}</p>
          <div class="lr-group">
            <Button
              v-if="author && canImport"
              variant="primary"
              data-ui="source-import"
              :disabled="disabled"
              @click="emit('preview', selected)"
            >
              <FileInput :size="16" />{{
                row
                  ? tr('Review new revision', 'Revisar nueva versión')
                  : tr('Preview import', 'Revisar importación')
              }}
            </Button>
            <Button v-if="row" data-ui="source-open" :disabled="disabled" @click="emit('visit', row.id)"
              >{{ row.id }} <ChevronRight :size="15"
            /></Button>
          </div>
        </article>
        <article v-else class="lr-card lr-inset lr-issue">
          <div class="lr-kicker">{{ tr('What happens next', 'Próximos pasos') }}</div>
          <h2>{{ tr('One issue, one review', 'Un ticket, una revisión') }}</h2>
          <ol class="lr-flow">
            <li>{{ tr('Read the issue and its dependencies.', 'Leer el ticket y sus dependencias.') }}</li>
            <li>{{ tr('Preview its scope and three checks.', 'Revisar el alcance y tres pruebas.') }}</li>
            <li>
              {{ tr('Confirm intake and hand off to the reviewer.', 'Confirmar la entrada y pasar al revisor.') }}
            </li>
          </ol>
        </article>
        <article class="lr-card lr-inset lr-access">
          <div class="lr-group lr-kicker" data-ui="real-disconnected">
            <CloudOff :size="16" />{{ tr('Real provider · Disconnected', 'Proveedor real · Desconectado') }}
          </div>
          <p class="lr-dim">{{ grants }}</p>
          <div class="lr-group">
            <KeyRound :size="15" />{{
              provider === 'github'
                ? tr('Live read pending · Separate session', 'Lectura real pendiente · Sesión separada')
                : tr('Requires a separate authenticated console', 'Requiere otra consola autenticada')
            }}
          </div>
        </article>
      </div>
    </div>
    <dialog ref="warning" class="lr-dialog" aria-labelledby="source-confirm-title">
      <div>
        <div class="lr-group lr-kicker">
          <CircleAlert :size="16" />{{ tr('Synthetic adapter', 'Adaptador sintético') }}
        </div>
        <h2 id="source-confirm-title">{{ actionTitle }}</h2>
        <p>
          {{
            tr(
              'A pending decision becomes invalid. An active job will stop. The original revision and its evidence stay in history.',
              'Una decisión pendiente quedará invalidada. Se detendrá el trabajo activo. La revisión y las pruebas originales seguirán en el historial.',
            )
          }}
        </p>
        <code>{{ selected.target.scope }} · {{ selected.target.external }} · v{{ pendingVersion }}</code>
        <div class="lr-group">
          <Button
            variant="primary"
            data-ui="source-accept"
            :disabled="disabled || pendingVersion !== selected.version"
            @click="confirm"
            >{{ tr('Confirm', 'Confirmar') }}</Button
          >
          <Button @click="warning?.close()">{{ tr('Back', 'Volver') }}</Button>
        </div>
      </div>
    </dialog>
  </section>
</template>
