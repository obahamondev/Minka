<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { ExternalLink, FileCheck2 } from 'lucide-vue-next'
import type { Inbox } from '../types'
import { reviewTarget, verifyReview } from '../artifact'
import DownloadDesign from './DownloadDesign.vue'
import Button from './ui/button/Button.vue'
const props = defineProps<{
  request: Inbox
  base: string
  lang: 'en' | 'es'
  canApprove: boolean
  fresh: boolean
}>()
const emit = defineEmits<{ reviewed: [digest: string] }>()
const tr = (en: string, es: string) => (props.lang === 'en' ? en : es)
const target = computed(() => reviewTarget(props.request, props.base, props.lang))
const state = ref<'idle' | 'loading' | 'ready' | 'failed'>('idle')
const checked = ref(false)
let active: AbortController | undefined
function clear() {
  active?.abort()
  active = undefined
  state.value = 'idle'
  checked.value = false
  emit('reviewed', '')
}
watch(() => [props.request.subject, props.base, props.lang, props.canApprove], clear)
onBeforeUnmount(clear)
async function check() {
  if (!props.canApprove || !target.value || state.value === 'loading') return
  clear()
  const ac = new AbortController()
  active = ac
  state.value = 'loading'
  const timer = setTimeout(() => ac.abort(), 12000)
  try {
    await verifyReview(props.request, props.base, props.lang, ac.signal)
    if (active === ac) state.value = 'ready'
  } catch {
    if (active === ac) state.value = 'failed'
  } finally {
    clearTimeout(timer)
  }
}
function acknowledge() {
  emit(
    'reviewed',
    checked.value && state.value === 'ready' && props.canApprove && target.value ? target.value.digest : '',
  )
}
</script>
<template>
  <section class="check-doc stack" :aria-label="tr('Design evidence', 'Evidencia de diseño')">
    <p v-if="!target" class="alert danger" role="alert">
      {{
        tr(
          'This review does not match the selected ticket and revision. Reload the inbox.',
          'Esta revisión no corresponde al ticket y la revisión seleccionados. Vuelve a cargar la bandeja.',
        )
      }}
    </p>
    <template v-else>
      <div class="section-title">
        <h3>{{ tr('Design review', 'Revisión del diseño') }} · r{{ target.revision }}</h3>
        <a :href="target.reader" target="_blank" rel="noopener noreferrer"
          >{{ tr('Open all four views', 'Abrir las cuatro vistas') }} <ExternalLink :size="14"
        /></a>
      </div>
      <div class="stack">
        <small>{{
          tr('Planned design · manifest SHA-256', 'Diseño propuesto · SHA-256 del manifiesto')
        }}</small>
        <div class="mono break">{{ target.digest }}</div>
      </div>
      <DownloadDesign :target="target" :fresh="fresh" :lang="lang" />
      <template v-if="canApprove">
        <div class="actions">
          <Button v-if="state !== 'ready'" :disabled="state === 'loading'" @click="check">
            <FileCheck2 :size="16" />
            {{
              state === 'loading'
                ? tr('Checking files…', 'Verificando archivos…')
                : tr('Verify review files', 'Verificar archivos de revisión')
            }}
          </Button>
          <span v-if="state === 'ready'" class="verified" role="status"
            ><FileCheck2 :size="16" />
            {{ tr('Manifest and reader hashes match', 'Las huellas del manifiesto y del lector coinciden') }}
          </span>
        </div>
        <p v-if="state === 'failed'" class="alert danger" role="alert">
          {{
            tr(
              'Verification failed. Check access and refresh the inbox before approving.',
              'No se pudo verificar. Revisa el acceso y actualiza la bandeja antes de aprobar.',
            )
          }}
        </p>
        <label class="checkbox">
          <input type="checkbox" :disabled="state !== 'ready'" v-model="checked" @change="acknowledge" />
          {{
            tr(
              'I reviewed the four views for this exact manifest.',
              'Revisé las cuatro vistas de este manifiesto exacto.',
            )
          }}
        </label>
      </template>
    </template>
  </section>
</template>
<style scoped>
.check-doc {
  border: 1px solid var(--border);
  border-radius: 12px;
  padding: 1rem;
  margin-block: 1rem;
  min-width: 0;
}
.check-doc .section-title {
  flex-wrap: wrap;
  gap: 0.5rem;
}
.check-doc h3 {
  margin: 0;
}
.check-doc a,
.verified {
  color: var(--brand2);
  display: inline-flex;
  align-items: center;
  gap: 0.38rem;
}
.check-doc .mono {
  overflow-wrap: anywhere;
}
</style>
