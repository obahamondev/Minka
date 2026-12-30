<script setup lang="ts">
import { computed, ref, watch, onBeforeUnmount } from 'vue'
import Button from './ui/button/Button.vue'
import { ApiError, type Client } from '../api'
import type { Obj } from '../types'
import { labelFor } from '../labels'
const props = defineProps<{
  base: string
  client: Client
  lang: 'en' | 'es'
  link: Obj
  version: number
  item: Obj
  fresh: boolean
  time: number
}>()
const emit = defineEmits<{ fail: [error: unknown]; cancel: []; imported: [ticket: string] }>()
const tr = (en: string, es: string) => (props.lang === 'en' ? en : es)
const title = ref(''),
  context = ref(''),
  criteria = ref(''),
  requirements = ref(''),
  error = ref('')
const accepted = ref(false),
  saving = ref(false),
  review = ref<Obj | null>(null)
const lines = (s: string) =>
  s
    .split('\n')
    .map((v) => v.trim())
    .filter(Boolean)
const entry = computed(() => ({
  expected_version: props.version,
  probe_id: props.link.probe_id,
  sync_id: props.item.observed_in,
  id: props.item.id,
  observed_revision: props.item.revision,
  draft: {
    title: title.value.trim(),
    context: context.value.trim(),
    requirements: lines(requirements.value),
    criteria: lines(criteria.value),
  },
}))
const ready = computed(() => {
  const d = entry.value.draft
  return props.fresh && !saving.value && d.title && d.context && d.requirements.length && d.criteria.length
})
function reset() {
  accepted.value = false
  review.value = null
  error.value = ''
}
watch(entry, reset, { flush: 'sync' })
function currentPreview() {
  if (!review.value || review.value.expires * 1000 > Date.now()) return true
  reset()
  error.value = tr(
    'Preview expired. Read the issue again before confirming.',
    'La vista previa venció. Vuelve a leer la incidencia antes de confirmar.',
  )
  return false
}
watch(
  () => props.time,
  () => {
    if (!saving.value) currentPreview()
  },
)
let live = true
onBeforeUnmount(() => (live = false))
async function send(confirm: boolean) {
  if (!live || !ready.value) return
  const preview = review.value
  if (confirm && (!accepted.value || !preview || !currentPreview())) return
  saving.value = true
  error.value = ''
  try {
    const body: Obj = { ...entry.value }
    if (confirm) Object.assign(body, { preview_digest: preview!.preview_digest, accepted: true })
    const r = await props.client.post<Obj>(props.base + '/tracker/imports' + (confirm ? '' : '/preview'), body)
    if (!live) return
    if (
      r.observed_revision !== body.observed_revision ||
      r.execution_authorized !== false ||
      r.tracker_write !== false
    )
      throw new ApiError(409, 'review_scope')
    if (confirm) {
      if (r.revision !== 1 || typeof r.ticket !== 'string' || !/^[A-Z2-7]{26}$/.test(r.ticket))
        throw new ApiError(409, 'review_scope')
      emit('imported', r.ticket)
      return
    }
    if (
      r.provider !== props.link.provider ||
      r.number !== props.item.number ||
      !/^sha256:[a-f0-9]{64}$/.test(r.preview_digest) ||
      !Number.isSafeInteger(r.expires) ||
      r.expires * 1000 <= Date.now()
    )
      throw new ApiError(409, 'review_scope')
    review.value = r
  } catch (e) {
    if (!live) return
    if (e instanceof ApiError && [400, 409, 422].includes(e.status)) {
      reset()
      error.value =
        e.status === 400
          ? tr('Check the draft and remove sensitive data.', 'Revisa el borrador y elimina datos confidenciales.')
          : tr(
              'Check the connection and read this page again.',
              'Comprueba la conexión y vuelve a leer esta página.',
            )
    } else emit('fail', e)
  } finally {
    saving.value = false
  }
}
</script>
<template>
  <section class="stack intake">
    <h3>{{ tr('Import existing issue', 'Importar incidencia existente') }} · {{ item.number }}</h3>
    <p class="muted">
      {{
        tr(
          'Write the scope your team should see. The provider description is excluded. This creates one local ticket linked to the observed issue.',
          'Escribe el alcance que puede ver tu equipo. Se excluye la descripción del proveedor. Se crea un ticket local vinculado a la incidencia observada.',
        )
      }}
    </p>
    <label
      >{{ tr('Local title', 'Título local') }}<input maxlength="240" v-model="title" :disabled="saving" required
    /></label>
    <label
      >{{ tr('Local context', 'Contexto local')
      }}<textarea rows="2" maxlength="4096" v-model="context" :disabled="saving" required />
    </label>
    <label
      >{{ tr('Requirements (one per line)', 'Requisitos (uno por línea)')
      }}<textarea rows="3" v-model="requirements" :disabled="saving" required />
    </label>
    <label
      >{{ tr('Acceptance criteria (one per line)', 'Criterios de aceptación (uno por línea)')
      }}<textarea rows="3" v-model="criteria" :disabled="saving" required />
    </label>
    <p v-if="error" class="alert danger" role="alert">{{ error }}</p>
    <template v-if="review">
      <div class="selection">
        <strong>{{ review.provider }} · {{ review.number }} · {{ labelFor(review.state, lang) }}</strong>
        <span
          >{{ tr('Confirm before', 'Confirma antes de') }} ·
          {{ new Date(review.expires * 1000).toLocaleString(lang === 'en' ? 'en-US' : 'es-PE') }}</span
        >
        <span class="mono break"
          >{{ tr('Observed revision', 'Revisión observada') }} · {{ review.observed_revision }}</span
        >
        <span class="mono break">{{ tr('Draft', 'Borrador') }} · {{ review.draft_digest }}</span>
        <span v-if="!review.dependencies_clear || review.state !== 'ready'">{{
          tr('Source readiness still needs review.', 'La preparación en origen requiere revisión.')
        }}</span>
      </div>
      <label class="checkbox"
        ><input type="checkbox" v-model="accepted" :disabled="saving" />{{
          tr(
            'I confirm a local import without provider writes or agent authorization',
            'Confirmo una importación local sin escrituras al proveedor ni autorización del agente',
          )
        }}</label
      >
    </template>
    <div class="actions">
      <Button :disabled="saving" @click="emit('cancel')">{{ tr('Cancel', 'Cancelar') }}</Button>
      <Button v-if="!review" :disabled="!ready" @click="send(false)">{{
        tr('Preview import', 'Previsualizar importación')
      }}</Button>
      <Button v-else variant="primary" :disabled="!ready || !accepted" @click="send(true)">{{
        tr('Confirm import', 'Confirmar importación')
      }}</Button>
    </div>
  </section>
</template>
<style scoped>
.intake {
  flex-basis: 100%;
  min-width: 0;
  margin-top: 4px;
  padding: 16px;
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: 10px;
}
.selection {
  display: grid;
  gap: 8px;
  overflow-wrap: anywhere;
  padding: 14px;
  background: var(--input);
  border-radius: 8px;
}
.selection span {
  font-size: 12px;
}
</style>
