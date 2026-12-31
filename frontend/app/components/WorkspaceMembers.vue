<script setup lang="ts">
import { labelFor } from '../labels'
import { ref, computed, onMounted, onBeforeUnmount } from 'vue'
import { api, enc, type Client, ApiError } from '../api'
import type { Workspace, Project } from '../types'
import Button from './ui/button/Button.vue'
import Badge from './ui/badge/Badge.vue'
import Card from './ui/card/Card.vue'
type Role = 'admin' | 'editor' | 'viewer' | 'remove'
type Member = { id: string; name: string; role: Role | 'owner'; projects: string[] }
type Directory = { workspace: string; membership_version: number; members: Member[]; next_after?: string }
type Request = { expected_version: number; name: string; role: Role; projects: string[] }
const props = defineProps<{
  client: Client
  workspace: Workspace
  projects: Project[]
  lang: 'en' | 'es'
  busy: boolean
}>()
const emit = defineEmits<{ fail: [e: unknown]; changed: [] }>()
const wording = (value: unknown) => labelFor(value, props.lang)
const tr = (en: string, es: string) => (props.lang === 'en' ? en : es)
const url = `${api}/workspaces/${enc(props.workspace.id)}/members`
const rows = ref<Member[]>([]),
  version = ref(-1),
  after = ref(''),
  loading = ref(false)
const name = ref(''),
  role = ref<Role>('viewer'),
  selected = ref<string[]>([]),
  preview = ref<Request | null>(null)
const notice = ref(''),
  consent = ref(false)
const scoped = computed(() => role.value === 'viewer' || role.value === 'editor')
const target = computed(() => rows.value.find((m) => m.name === name.value.trim().toLowerCase()))
const allowed = computed(
  () =>
    !loading.value &&
    !props.busy &&
    version.value >= 0 &&
    !after.value &&
    name.value.trim() &&
    name.value.trim().toLowerCase() !== props.client.session?.user.name &&
    (!scoped.value || selected.value.length > 0) &&
    (role.value !== 'remove' || !!target.value),
)
const projectNames = (ids: string[]) =>
  ids.map((id) => props.projects.find((p) => p.id === id)?.name || id).join(', ')
const access = (r: string, ids: string[]) =>
  r === 'remove'
    ? tr('No access', 'Sin acceso')
    : r === 'owner' || r === 'admin'
      ? tr('All projects, including future projects', 'Todos los proyectos actuales y futuros')
      : projectNames(ids)
let live = true
onBeforeUnmount(() => {
  live = false
})
onMounted(() => read())
function cancel() {
  preview.value = null
  consent.value = false
}
function clear() {
  cancel()
  name.value = ''
  role.value = 'viewer'
  selected.value = []
}
function edit(m: Member) {
  if (m.role === 'owner') return
  clear()
  name.value = m.name
  role.value = m.role
  selected.value = [...m.projects]
}
async function read(more = false) {
  if (loading.value) return
  clear()
  loading.value = true
  if (!more) {
    rows.value = []
    version.value = -1
    after.value = ''
  }
  try {
    const page = await props.client.get<Directory>(
      url + (more ? `?after=${enc(after.value)}&at=${version.value}` : ''),
    )
    if (!live) return
    if (page.workspace !== props.workspace.id || (more && page.membership_version !== version.value))
      throw new ApiError(409, 'reload_members')
    version.value = page.membership_version
    rows.value = [...rows.value, ...page.members]
    after.value = page.next_after || ''
  } catch (e) {
    if (live) {
      version.value = -1
      rows.value = []
      after.value = ''
      emit('fail', e)
    }
  } finally {
    loading.value = false
  }
}
function review() {
  if (!allowed.value) return
  notice.value = ''
  preview.value = {
    expected_version: version.value,
    name: name.value.trim().toLowerCase(),
    role: role.value,
    projects: scoped.value ? [...selected.value].sort() : [],
  }
}
async function save() {
  const request = preview.value
  if (!allowed.value || !request || !consent.value || !live) return
  loading.value = true
  try {
    await props.client.post(url, request)
    if (!live) return
    notice.value = tr('Membership updated.', 'Acceso actualizado.')
    loading.value = false
    emit('changed')
    await read()
  } catch (e) {
    if (!live) return
    loading.value = false
    if (e instanceof ApiError && [409, 410].includes(e.status)) await read()
    emit('fail', e)
  }
}
</script>
<template>
  <Card class="members">
    <div class="section-title">
      <h2>{{ tr('Workspace access', 'Accesos del espacio') }}</h2>
      <Button :disabled="loading || busy" @click="read()">{{
        tr('Refresh members', 'Actualizar miembros')
      }}</Button>
    </div>
    <p class="muted">
      {{
        tr(
          'Only the owner can assign existing Minka users. Changes replace all previous project grants in this workspace.',
          'Solo el propietario puede asignar usuarios existentes de Minka. Cada cambio reemplaza todos los permisos de proyecto anteriores en este espacio.',
        )
      }}
    </p>
    <p role="status" v-if="notice">{{ notice }}</p>
    <ul class="flat-list">
      <li v-for="m in rows" :key="m.id" class="member">
        <span
          ><strong>{{ m.name }}</strong> <Badge>{{ wording(m.role) }}</Badge>
          <small>{{ access(m.role, m.projects) }}</small></span
        >
        <Button
          v-if="m.role !== 'owner'"
          :disabled="!!preview || !!after || loading || busy"
          @click="edit(m)"
          :aria-label="tr('Edit access for ', 'Editar acceso de ') + m.name"
          >{{ tr('Edit', 'Editar') }}</Button
        >
      </li>
    </ul>
    <p v-if="loading" role="status">{{ tr('Updating members…', 'Actualizando miembros…') }}</p>
    <Button v-if="after" :disabled="loading || busy" @click="read(true)">{{
      tr('Load next members to review access', 'Cargar más miembros para revisar accesos')
    }}</Button>
    <form v-else-if="version >= 0 && !preview" class="stack" @submit.prevent="review">
      <div class="form-grid">
        <label
          >{{ tr('Member username', 'Nombre de usuario')
          }}<input v-model="name" autocomplete="off" required :disabled="loading || busy"
        /></label>
        <label
          >{{ tr('Workspace role', 'Rol en el espacio')
          }}<select v-model="role" :disabled="loading || busy">
            <option value="viewer">{{ tr('Viewer', 'Lector') }}</option>
            <option value="editor">Editor</option>
            <option value="admin">{{ tr('Administrator', 'Administrador') }}</option>
            <option v-if="target && target.role !== 'owner'" value="remove">
              {{ tr('Revoke access', 'Revocar acceso') }}
            </option>
          </select></label
        >
      </div>
      <fieldset v-if="scoped">
        <legend>{{ tr('Allowed projects', 'Proyectos permitidos') }}</legend>
        <span v-if="!projects.length">{{
          tr(
            'Create a project before granting scoped access.',
            'Crea un proyecto antes de otorgar acceso limitado.',
          )
        }}</span>
        <label class="checkbox" v-for="p in projects" :key="p.id"
          ><input type="checkbox" :value="p.id" v-model="selected" :disabled="loading || busy" />{{
            p.name
          }}</label
        >
      </fieldset>
      <Button type="submit" :disabled="!allowed">{{ tr('Review access', 'Revisar acceso') }}</Button>
    </form>
    <form v-else-if="preview" class="stack" @submit.prevent="save">
      <strong>{{ workspace.name }} · {{ preview.name }} · v{{ preview.expected_version }}</strong>
      <div class="property-grid">
        <div>
          <small>{{ tr('Current access', 'Acceso actual') }}</small
          ><strong>{{
            target
              ? target.role + ' · ' + access(target.role, target.projects)
              : tr('No access', 'Sin acceso')
          }}</strong>
        </div>
        <div>
          <small>{{ tr('New access', 'Nuevo acceso') }}</small
          ><strong>{{ wording(preview.role) }} · {{ access(preview.role, preview.projects) }}</strong>
        </div>
      </div>
      <p v-if="preview.role === 'admin'">
        {{
          tr(
            'An administrator can configure project policies and review requests from others.',
            'Un administrador puede configurar políticas y revisar solicitudes de terceros.',
          )
        }}
      </p>
      <p class="muted">
        {{
          tr(
            'This resets this user’s project selection and connection checks. Requests that lose authorization are superseded.',
            'Se restablecen la selección de proyecto y las comprobaciones de conexión de este usuario. Las solicitudes que pierdan autorización quedan invalidadas.',
          )
        }}
      </p>
      <label class="checkbox"
        ><input type="checkbox" required v-model="consent" :disabled="loading || busy" />{{
          tr('I confirm this access change', 'Confirmo este cambio de acceso')
        }}</label
      >
      <div class="inline-form">
        <Button type="submit" variant="primary" :disabled="!consent || !allowed">{{
          tr('Apply access', 'Aplicar acceso')
        }}</Button>
        <Button type="button" :disabled="loading || busy" @click="cancel">{{
          tr('Cancel', 'Cancelar')
        }}</Button>
      </div>
    </form>
  </Card>
</template>
<style scoped>
.member {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 0.7rem;
  overflow-wrap: anywhere;
  padding: 0.55rem 0;
}
.member small {
  display: block;
  margin-top: 0.35rem;
}
.members fieldset {
  border: 1px solid var(--border);
  border-radius: 10px;
  padding: 0.8rem;
}
.members form {
  margin-top: 1rem;
}
</style>
