<script setup lang="ts">
import { onBeforeUnmount, ref, watch } from 'vue'
import { Download } from 'lucide-vue-next'
import Button from './ui/button/Button.vue'
import { archiveBytes, type DownloadTarget } from '../artifact'

const props = defineProps<{ target: DownloadTarget | null; lang: 'en' | 'es'; fresh: boolean }>()
const tr = (en: string, es: string) => (props.lang === 'en' ? en : es)
const pending = ref(false),
  failed = ref(false),
  checksum = ref('')
let active: AbortController | undefined
function clear() {
  active?.abort()
  active = undefined
  pending.value = false
  failed.value = false
  checksum.value = ''
}
watch(() => [props.target?.archive, props.fresh], clear)
onBeforeUnmount(clear)
async function save() {
  const target = props.target
  if (pending.value || !props.fresh || !target) return
  clear()
  pending.value = true
  const ac = new AbortController()
  active = ac
  const timer = setTimeout(() => ac.abort(), 15000)
  try {
    const result = await archiveBytes(target, ac.signal)
    if (active !== ac || !props.fresh || props.target?.archive !== target.archive) return
    const link = document.createElement('a')
    link.href = URL.createObjectURL(result.file)
    link.download = `minka-design-r${target.revision}-${target.digest.slice(7, 19)}.zip`
    try {
      link.click()
    } finally {
      setTimeout(() => URL.revokeObjectURL(link.href), 5000)
    }
    checksum.value = result.checksum
  } catch {
    if (active === ac) failed.value = true
  } finally {
    clearTimeout(timer)
    if (active === ac) {
      active = undefined
      pending.value = false
    }
  }
}
</script>
<template>
  <div class="archive-link" v-if="target">
    <Button size="sm" :disabled="pending || !fresh" @click="save"
      ><Download :size="16" aria-hidden="true" />
      {{
        pending ? tr('Checking ZIP…', 'Verificando ZIP…') : tr('Download design ZIP', 'Descargar diseño ZIP')
      }}</Button
    >
    <small class="muted">{{
      tr(
        'Private copy. Store only with authorized people.',
        'Copia privada. Consérvala solo con personas autorizadas.',
      )
    }}</small>
    <small v-if="failed" role="alert" class="text-warning">{{
      tr('Download failed. Check access and reload.', 'Falló la descarga. Comprueba el acceso y actualiza.')
    }}</small>
    <details v-if="checksum">
      <summary>{{ tr('Verify offline', 'Verificar sin conexión') }}</summary>
      <p class="break">ZIP · {{ checksum }}</p>
      <p>
        {{
          tr(
            'Before opening the private archive, check it against the manifest shown here. This verifies the files only.',
            'Antes de abrir el archivo privado, compáralo con este manifiesto. Se verifica únicamente la integridad de los archivos.',
          )
        }}
      </p>
      <code class="break"
        >minka verify-design -manifest {{ target.digest }} &lt; minka-design-r{{ target.revision }}-{{
          target.digest.slice(7, 19)
        }}.zip</code
      >
    </details>
  </div>
</template>
<style scoped>
.archive-link {
  display: grid;
  gap: 6px;
  align-items: start;
  justify-items: start;
  min-width: 0;
}
.archive-link details {
  max-width: 100%;
  font-size: 0.85rem;
}
.archive-link code,
.archive-link p {
  overflow-wrap: anywhere;
  white-space: normal;
}
</style>
