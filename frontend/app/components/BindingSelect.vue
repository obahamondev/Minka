<script setup lang="ts">
import { computed, onMounted, onBeforeUnmount, ref } from 'vue'
import type { Client } from '../api'
import type { Obj, Config } from '../types'
const props = defineProps<{
  client: Client
  base: string
  lang: 'en' | 'es'
  current: Config
  busy: boolean
}>()
const emit = defineEmits<{ fail: [e: unknown]; select: [option: Obj | null] }>()
const tr = (en: string, es: string) => (props.lang === 'en' ? en : es)
const choices = ref<Obj[]>([])
const provider = ref(props.current.tracker)
const available = computed(() => choices.value.filter((b) => b.provider === provider.value))
const selected = computed(() =>
  available.value.find((b) => props.current.binding === b.alias && props.current.scope === b.scope),
)
const ready = ref(false)
let live = true
onMounted(async () => {
  try {
    const result = await props.client.get<{ bindings: Obj[] }>(props.base + '/tracker/bindings')
    if (live) {
      choices.value = result.bindings
      ready.value = true
    }
  } catch (e) {
    if (live) emit('fail', e)
  }
})
onBeforeUnmount(() => {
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
        <select v-model="provider" :disabled="busy" @change="changeProvider">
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
        <select :value="selected?.alias || ''" required :disabled="busy" @change="pick">
          <option value="" disabled>{{ tr('Select scope', 'Elegir ámbito') }}</option>
          <option v-for="option in available" :key="option.alias" :value="option.alias">
            {{ option.alias }} · {{ option.scope }}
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
      <p v-if="!ready" role="status">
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
      <div v-if="selected" class="property-grid">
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
            selected.create_configured
              ? tr('Read + create, verification required', 'Lectura y creación por verificar')
              : tr('Read only, verification required', 'Solo lectura por verificar')
          }}</strong>
        </div>
      </div>
      <p v-if="selected" class="muted">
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
.binding .form-grid {
  align-items: center;
}
</style>
