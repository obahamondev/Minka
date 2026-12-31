<script setup lang="ts">
import DesignDelta from './DesignDelta.vue'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { FileJson, ArrowRight } from 'lucide-vue-next'
import Button from './ui/button/Button.vue'
import { ApiError, enc, type Client } from '../api'
import type { Obj } from '../types'
const props = defineProps<{ base: string; client: Client; detail: Obj; lang: 'es' | 'en'; fresh: boolean }>()
const emit = defineEmits<{ fail: [reason: unknown]; recorded: [] }>()
const tr = (en: string, es: string) => (props.lang === 'en' ? en : es)
const input = ref(''),
  review = ref<Obj | null>(null),
  accepted = ref(false),
  pending = ref(false),
  error = ref('')
const t = computed(() => props.detail.ticket),
  policy = computed(() => props.detail.plan)
const endpoint = computed(() => props.base + '/tickets/' + enc(t.value.scope.ticket) + '/designs')
const expired = ref(false)
let timer: ReturnType<typeof setTimeout> | undefined
let active = true
function invalidate() {
  clearTimeout(timer)
  accepted.value = false
  expired.value = false
  review.value = null
  error.value = ''
}
watch(input, invalidate, { flush: 'sync' })
onBeforeUnmount(() => {
  active = false
  clearTimeout(timer)
  input.value = ''
})
function body() {
  return {
    origin: 'manual',
    revision: t.value.scope.revision,
    revision_digest: t.value.revision_digest,
    policy_digest: policy.value.digest,
    design_json: input.value,
  }
}
const fits = computed(() => new TextEncoder().encode(JSON.stringify(body())).length <= 65000)
const ready = computed(() => props.fresh && !!input.value.trim() && fits.value && !pending.value)
function validHash(value: unknown) {
  return typeof value === 'string' && /^sha256:[a-f0-9]{64}$/.test(value)
}
async function readFile(e: Event) {
  const field = e.target as HTMLInputElement,
    file = field.files?.[0]
  field.value = ''
  if (!file || pending.value) return
  invalidate()
  input.value = ''
  if (file.size > 65000 || !file.name.toLowerCase().endsWith('.json')) {
    error.value = tr('Choose a small JSON file.', 'Elige un archivo JSON pequeño.')
    return
  }
  pending.value = true
  try {
    const content = new TextDecoder('utf-8', { fatal: true }).decode(await file.arrayBuffer())
    if (active) input.value = content
  } catch {
    error.value = tr('Use UTF-8 JSON.', 'Usa JSON en UTF-8.')
  } finally {
    pending.value = false
  }
}
async function send(commit: boolean) {
  if (!ready.value) return
  const last = review.value
  if (commit && (!accepted.value || !last || expired.value || last.expires * 1000 <= Date.now())) return
  if (!commit) invalidate()
  error.value = ''
  pending.value = true
  try {
    const request: Obj = body()
    if (commit)
      Object.assign(request, {
        preview_digest: last!.preview_digest,
        manifest_digest: last!.manifest_digest,
        accepted: true,
      })
    const result = await props.client.post<Obj>(endpoint.value + (commit ? '' : '/preview'), request)
    if (!active) return
    if (commit) {
      if (
        result.proposal?.manifest_digest !== last!.manifest_digest ||
        result.proposal?.origin !== 'manual' ||
        result.ticket !== t.value.scope.ticket ||
        result.revision !== t.value.scope.revision
      )
        throw new ApiError(409, 'review_current_version')
      input.value = ''
      emit('recorded')
      return
    }
    if (
      !validHash(result.preview_digest) ||
      !validHash(result.manifest_digest) ||
      !validHash(result.spec_digest) ||
      result.execution_authorized !== false ||
      result.origin !== 'manual' ||
      result.revision !== request.revision ||
      !Number.isSafeInteger(result.expires) ||
      result.expires * 1000 <= Date.now()
    )
      throw new ApiError(409, 'review_current_version')
    review.value = result
    timer = setTimeout(
      () => {
        accepted.value = false
        expired.value = true
      },
      Math.min(900000, result.expires * 1000 - Date.now()),
    )
  } catch (reason) {
    if (!active) return
    if (reason instanceof ApiError && [400, 403, 409, 422].includes(reason.status)) {
      invalidate()
      error.value =
        reason.status === 409
          ? tr(
              'Reload the current revision before continuing.',
              'Recarga la revisión vigente antes de continuar.',
            )
          : tr(
              'Check the design schema, scope, policy, permissions and criteria.',
              'Revisa el formato, alcance, política, permisos y criterios del diseño.',
            )
    } else emit('fail', reason)
  } finally {
    pending.value = false
  }
}
</script>
<template>
  <details class="submission">
    <summary><FileJson :size="17" />{{ tr('Submit a manual design', 'Proponer un diseño manual') }}</summary>
    <div class="stack">
      <p class="muted">
        {{
          tr(
            'The preview sends the document to this server for validation. Leave out credentials and private data. It cannot launch a worker.',
            'La vista previa envía el documento a este servidor para validarlo. Excluye credenciales y datos privados. No inicia un worker.',
          )
        }}
      </p>
      <div class="binding-info mono break">
        <span>Project · {{ t.scope.project }}</span
        ><span>Revision · r{{ t.scope.revision }}</span> <span>Base · {{ policy.config.base_sha }}</span
        ><span>{{ policy.config.build }} · {{ policy.config.target }}</span>
      </div>
      <label
        >{{ tr('Local JSON file', 'Archivo JSON local')
        }}<input type="file" accept=".json,application/json" :disabled="pending" @change="readFile"
      /></label>
      <label
        >{{ tr('Design JSON', 'JSON del diseño')
        }}<textarea
          v-model="input"
          class="mono"
          :disabled="pending"
          rows="6"
          spellcheck="false"
          autocomplete="off"
          autocapitalize="off"
        />
      </label>
      <p v-if="!fits" role="alert" class="alert danger">
        {{ tr('The encoded request exceeds 65,000 bytes.', 'La solicitud codificada excede 65 000 bytes.') }}
      </p>
      <p v-if="error" role="alert" class="alert danger">{{ error }}</p>
      <p v-if="!fresh" role="status" class="alert warning">
        {{ tr('Waiting for the current snapshot.', 'Esperando el estado vigente.') }}
      </p>
      <Button v-if="!review || expired" :disabled="!ready" @click="send(false)">{{
        tr('Preview design', 'Previsualizar diseño')
      }}</Button>
      <p v-if="expired" role="status">
        {{ tr('Preview expired. Validate again.', 'La vista previa caducó. Valida de nuevo.') }}
      </p>
      <template v-if="review && !expired">
        <div class="binding-info" role="status">
          <strong
            >{{ tr('Manual review', 'Revisión manual') }} · r{{ review.revision }} · {{ review.files }}
            {{ tr('artifacts', 'artefactos') }}</strong
          >
          <span
            >{{ review.criteria }} {{ tr('criteria', 'criterios') }} · {{ review.tasks }}
            {{ tr('tasks', 'tareas') }} · {{ tr('Risk', 'Riesgo') }} {{ review.risk }}</span
          >
          <span class="mono break">{{ tr('Manifest', 'Manifiesto') }} · {{ review.manifest_digest }}</span>
          <span class="mono break">Spec · {{ review.spec_digest }}</span>
        </div>
        <DesignDelta v-if="review.diff" :value="review.diff" :lang="lang" />
        <label class="checkbox"
          ><input type="checkbox" :disabled="pending" v-model="accepted" />{{
            tr(
              'I confirm this exact design for independent review',
              'Confirmo este diseño exacto para revisión independiente',
            )
          }}</label
        >
        <Button variant="primary" :disabled="!accepted || !ready" @click="send(true)"
          >{{ tr('Request design review', 'Solicitar revisión de diseño') }}<ArrowRight :size="16"
        /></Button>
      </template>
    </div>
  </details>
</template>
<style scoped>
.submission {
  border: 1px solid var(--border);
  border-radius: 12px;
  margin: 16px 0;
  min-width: 0;
}
summary {
  display: flex;
  gap: 8px;
  align-items: center;
  cursor: pointer;
  padding: 15px;
  color: var(--brand);
  font-weight: 700;
}
summary:focus-visible {
  outline: 2px solid var(--brand);
}
.stack {
  padding: 0 16px 16px;
}
.binding-info {
  display: grid;
  gap: 6px;
  padding: 12px;
  border-radius: 10px;
  background: var(--input);
  font-size: 13px;
  overflow-wrap: anywhere;
}
textarea {
  width: 100%;
  font-size: 13px;
}
</style>
