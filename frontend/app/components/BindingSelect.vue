<script setup lang="ts">
import { computed, onMounted, onBeforeUnmount, ref, watch } from 'vue'
import Button from './ui/button/Button.vue'
import type { Client } from '../api'
import { privateRegistration } from '../readerScope'
import type { Obj, Config } from '../types'
const props = defineProps<{
  client: Client
  base: string
  workspace: string
  project: string
  lang: 'en' | 'es'
  privateReader?: boolean
  current: Config
  busy: boolean
}>()
const emit = defineEmits<{
  fail: [e: unknown]
  select: [option: Obj | null]
  availability: [ready: boolean]
}>()
const tr = (en: string, es: string) => (props.lang === 'en' ? en : es)
const choices = ref<Obj[]>([])
const provider = ref(props.privateReader ? 'github' : props.current.tracker)
const available = computed(() => choices.value.filter((b) => b.provider === provider.value))
const selected = computed(() =>
  available.value.find((b) => props.current.binding === b.alias && props.current.scope === b.scope),
)
const ready = ref(false)
const now = ref(Date.now())
const clock = setInterval(() => (now.value = Date.now()), 1000)
const invalidReader = computed(() => !!props.privateReader && !privateRegistration(choices.value))
const inactive = computed(() => {
  const setup = selected.value?.setup
  return setup?.read === 'reader_expired' || (setup?.read_until && setup.read_until * 1000 <= now.value)
})
const matches = computed(() => {
  const binding = selected.value
  return !binding?.setup?.issue_number || (
    binding.repository === props.current.repository &&
    binding.branch === props.current.branch &&
    binding.base_sha === props.current.base_sha
  )
})
let live = true
const loading = ref(false),
  failed = ref(false)
watch(
  [ready, selected, provider, inactive, matches, invalidReader],
  () => {
    emit(
      'availability',
      (!props.privateReader && provider.value === 'local') ||
        (ready.value && !invalidReader.value && !inactive.value && matches.value &&
          selected.value?.setup?.read === 'metadata_checked'),
    )
  },
  { immediate: true },
)
onMounted(read)
async function read() {
  if (loading.value) return
  loading.value = true
  failed.value = false
  ready.value = false
  now.value = Date.now()
  try {
    const result = await props.client.get<{ bindings: Obj[] }>(props.base + '/tracker/bindings')
    if (live) {
      const validList = Array.isArray(result.bindings) &&
        result.bindings.every(item => item && typeof item === 'object' && !Array.isArray(item))
      choices.value = validList ? result.bindings : []
      if (props.privateReader && !props.current.binding && !invalidReader.value)
        emit('select', choices.value[0]!)
      ready.value = true
    }
  } catch (e) {
    if (live) {
      failed.value = true
      choices.value = []
      emit('fail', e)
    }
  } finally {
    loading.value = false
  }
}
onBeforeUnmount(() => {
  clearInterval(clock)
  live = false
})
function changeProvider() {
  emit('select', provider.value === 'local' ? null : { provider: provider.value })
}
function pick(event: Event) {
  const alias = (event.target as HTMLSelectElement).value
  emit('select', available.value.find((b) => b.alias === alias) || { provider: provider.value })
}
</script>
<template>
  <section class="binding">
    <div class="form-grid">
      <label
        >{{ tr('Tracker', 'Gestor de tickets') }}
        <select v-model="provider" :disabled="busy || privateReader" @change="changeProvider">
          <option value="local">{{ tr('Local only', 'Solo local') }}</option>
          <option value="github">GitHub Issues</option>
          <option value="jira">Jira</option>
          <option value="linear">Linear</option>
          <option v-if="!['local', 'github', 'jira', 'linear'].includes(provider)" :value="provider" disabled>
            {{ provider }}
          </option>
        </select>
      </label>
      <label v-if="provider !== 'local'"
        >{{ tr('Approved connection', 'Conexión autorizada') }}
        <select :value="selected?.alias || ''" required :disabled="busy || privateReader" @change="pick">
          <option value="" disabled>{{ tr('Select scope', 'Elegir ámbito') }}</option>
          <option v-for="option in available" :key="option.alias" :value="option.alias">
            {{ option.alias }} · {{ option.scope }}{{ option.setup?.issue_number ? " #" + option.setup.issue_number : "" }}
          </option>
        </select>
      </label>
      <span v-else class="muted">{{
        tr(
          'Tickets stay in this project. No tracker is contacted.',
          'Los tickets quedan en este proyecto. No se contacta con gestores externos.',
        )
      }}</span>
    </div>
    <template v-if="provider !== 'local'">
      <p v-if="failed" role="alert">
        {{
          tr(
            'Could not read this project’s registrations. Refresh to retry.',
            'No se pudieron leer los registros del proyecto. Actualiza para reintentar.',
          )
        }}
      </p>
      <p v-else-if="!ready" role="status">
        {{ tr('Waiting for authorized connections…', 'Esperando conexiones autorizadas…') }}
      </p>
      <p v-else-if="!available.length" class="muted">
        {{
          tr(
            'No registration for your account in this project. Ask the operator to configure a tracker binding with read access. Your login cannot grant it.',
            'Tu cuenta no tiene conexiones en este proyecto. Solicita al operador una vinculación con acceso de lectura. Tu inicio de sesión no concede este permiso.',
          )
        }}
      </p>

      <p v-if="ready && invalidReader && available.length" role="alert" class="alert warning" data-testid="reader-scope-error">
        {{ tr(
          'Cannot confirm one read-only issue, its pinned repository and the local deadline. Refresh registration. If this persists, close the reader without importing.',
          'No se puede confirmar una única incidencia de lectura, el repositorio fijado y el plazo local. Actualiza el registro. Si sigue igual, cierra el lector sin importar.',
        ) }}
      </p>
      <div v-if="!invalidReader && selected?.setup?.issue_number" class="limit" data-testid="issue-cap">
        <strong>{{ tr('Read only', 'Solo lectura') }} · GitHub #{{ selected.setup.issue_number }}</strong>
        <p>{{ tr(
          'Only this issue, repository metadata and the pinned branch will be read. No other issues or source files.',
          'Solo se consultarán esta incidencia, los metadatos del repositorio y la rama fijada. Se excluyen otras incidencias y archivos de código.',
        ) }}</p>
        <p v-if="privateReader" data-testid="reader-permissions">{{ tr(
          'In GitHub, select this repository only. Set Metadata, Issues and Contents to Read-only. Minka limits reads to one issue. Only GitHub can confirm the full grant.',
          'En GitHub, elige solo este repositorio. Usa Metadata, Issues y Contents en Read-only. Minka limita la lectura a una incidencia. Comprueba el permiso completo en GitHub.',
        ) }}</p>
        <small>{{ tr('Local reader ends', 'Fin del lector local') }} · {{ new Date(selected.setup.read_until * 1000).toLocaleString(lang === 'en' ? 'en-US' : 'es-PE') }}</small>
      </div>
      <details v-if="!privateReader" class="operator-details">
        <summary>{{ tr('Registration details', 'Datos para el registro') }}</summary>
        <p>
          {{
            tr(
              'Share these identifiers only with your operator to connect this project. Keep credentials outside the browser.',
              'Comparte estos identificadores solo con tu operador para vincular el proyecto. Conserva las credenciales fuera del navegador.',
            )
          }}
        </p>
        <dl>
          <div>
            <dt>{{ tr('Workspace ID', 'ID del espacio') }}</dt>
            <dd class="mono">{{ workspace }}</dd>
          </div>
          <div>
            <dt>{{ tr('Project ID', 'ID del proyecto') }}</dt>
            <dd class="mono">{{ project }}</dd>
          </div>
          <div>
            <dt>{{ tr('Actor ID', 'ID de usuario') }}</dt>
            <dd class="mono">{{ client.session?.user.id }}</dd>
          </div>
        </dl>
        <p v-if="provider === 'github'">
          {{
            tr(
              'GitHub Issues requires the repository owner and name, numeric repository ID and read access to metadata, issues and contents. Register a separate issue publisher only when necessary.',
              'GitHub Issues requiere propietario y nombre del repositorio, ID numérico y lectura de metadatos, incidencias y contenido. Registra aparte el permiso para crear incidencias solo si lo necesitas.',
            )
          }}
        </p>
        <p v-else-if="provider === 'jira'">
          {{
            tr(
              'Jira Cloud requires the site, project key, numeric project ID and browse permission. Include the board ID when a board is required. Creation requires a separate grant and issue type.',
              'Jira Cloud requiere sitio, clave e ID numérico del proyecto y permiso de consulta. Incluye el ID del tablero si corresponde. La creación requiere un permiso independiente y el tipo de incidencia.',
            )
          }}
        </p>
        <p v-else-if="provider === 'linear'">
          {{
            tr(
              'Linear requires read access to the exact team ID. Include the optional project ID only when linked to that team. Creation requires a separate publisher.',
              'Linear requiere acceso de lectura al ID de equipo exacto. Incluye el ID de proyecto solo si está vinculado a ese equipo. La creación requiere un permiso independiente.',
            )
          }}
        </p>
        <p class="muted">
          {{ tr('The operator can run', 'El operador puede ejecutar') }} <code>minka access-check</code>
          {{
            tr(
              'before testing a connection. File checks do not prove provider access.',
              'antes de probar la conexión. Verificar los archivos no acredita el acceso al proveedor.',
            )
          }}
        </p>
      </details>
      <p v-if="inactive && !invalidReader" role="alert" class="alert warning">
        {{ privateReader ? tr(
          'The local reader expired. Close it and revoke the TEST token in GitHub. Refreshing cannot extend the session.',
          'El lector local venció. Ciérralo y revoca el token TEST en GitHub. Actualizar no extiende la sesión.',
        ) : tr(
          'The reader is outside its time window. Ask the operator for a current grant.',
          'El permiso de lectura está fuera de vigencia. Solicita un permiso vigente al operador.',
        ) }}
      </p>
      <div v-else-if="!invalidReader && !matches && selected" role="alert" class="alert warning">
        <p>{{ tr('Repository, branch or commit differs from the approved scope.',
                 'El repositorio, la rama o el commit no coinciden con el ámbito aprobado.') }}</p>
        <Button type="button" size="sm" :disabled="busy" @click="emit('select', selected)">{{ tr('Restore pinned values', 'Restaurar valores fijados') }}</Button>
      </div>
      <p v-else-if="!invalidReader && selected && selected.setup?.read !== 'metadata_checked'" role="alert" class="alert warning">
        {{
          tr(
            'The read reference is unavailable. Ask the operator to check the grant, then refresh here.',
            'La referencia de lectura no está disponible. Solicita al operador que revise la conexión y actualiza aquí.',
          )
        }}
      </p>
      <p v-else-if="!invalidReader && selected?.setup?.create === 'reference_unavailable'" role="status" class="alert warning">
        {{
          tr(
            'Publishing is unavailable. You can still test read access and import an issue.',
            'La publicación no está disponible. Aún puedes probar la lectura e importar una incidencia.',
          )
        }}
      </p>
      <Button type="button" size="sm" :disabled="loading || busy" @click="read">
        {{ tr('Refresh registration status', 'Actualizar estado del registro') }}
      </Button>
      <div v-if="selected && !invalidReader" class="property-grid">
        <div>
          <small>{{ tr('Resource', 'Recurso') }}</small
          ><strong>{{
            [selected.tenant, selected.scope, selected.resource_id, selected.board_id, selected.project_id]
              .filter(Boolean)
              .join(' · ')
          }}</strong>
        </div>
        <div>
          <small>{{ tr('Registration', 'Registro') }}</small
          ><strong>{{
            inactive || selected.setup?.read !== 'metadata_checked'
              ? tr('Read grant unavailable', 'Lectura no disponible')
              : selected.setup?.create === 'metadata_checked'
                ? tr('Read + create, verification required', 'Lectura y creación por verificar')
                : tr('Read only, verification required', 'Solo lectura por verificar')
          }}</strong>
        </div>
      </div>
      <p v-if="selected && !invalidReader" class="muted">
        {{
          tr(
            'Verify this exact resource after saving the policy. Only registered repositories, branches and commits may be used when pinned.',
            'Verifica el recurso al guardar la política. Si hay un repositorio, rama o commit fijados en la conexión, deben coincidir.',
          )
        }}
      </p>
    </template>
  </section>
</template>
<style scoped>
.binding {
  padding: 1rem;
  border: 1px solid var(--border);
  border-radius: 12px;
}
.limit {
  margin-top: 0.85rem;
  padding: 0.25rem 0.9rem;
  border-inline-start: 3px solid var(--brand2);
}
.limit p {
  margin-block: 0.25rem;
  max-width: 64ch;
}
.operator-details {
  margin-block: 0.85rem;
  max-width: 65ch;
  overflow-wrap: anywhere;
}
.operator-details dl {
  display: grid;
  gap: 0.5rem;
}
.operator-details dl div {
  display: flex;
  flex-wrap: wrap;
  gap: 0.4rem 0.9rem;
}
.operator-details dd {
  margin: 0;
  user-select: all;
}
.operator-details dt {
  min-width: 8rem;
  color: var(--muted);
}
.operator-details summary {
  cursor: pointer;
  color: var(--brand2);
}
.binding .form-grid {
  align-items: center;
}
</style>
