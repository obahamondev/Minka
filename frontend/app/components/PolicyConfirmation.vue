<script setup lang="ts">
import { ref, onBeforeUnmount, onMounted, computed } from 'vue'
import type { PolicyPreview } from '../types'
import PolicyImpactView from './PolicyImpactView.vue'
import Card from './ui/card/Card.vue'
import Button from './ui/button/Button.vue'

const props = defineProps<{ preview: PolicyPreview; lang: 'en' | 'es'; ready: boolean; busy: boolean }>()
const emit = defineEmits<{ confirm: [reason: string, digest: string] }>()
const tr = (en: string, es: string) => (props.lang === 'es' ? es : en)
const reason = ref(''),
  consent = ref(false),
  expired = ref(false)
const region = ref<HTMLElement | null>(null)
const ready = computed(
  () =>
    !!reason.value.trim() &&
    consent.value &&
    !expired.value &&
    props.ready &&
    !props.busy &&
    !props.preview.impact.blocked,
)
const deadline = computed(() =>
  new Date(props.preview.expires * 1000).toLocaleString(props.lang === 'es' ? 'es-PE' : 'en-US'),
)
let timer: ReturnType<typeof setTimeout> | undefined
onMounted(() => {
  const remaining = props.preview.expires * 1000 - Date.now()
  expired.value = remaining <= 0
  if (!expired.value)
    timer = setTimeout(() => {
      expired.value = true
      consent.value = false
    }, remaining)
  region.value?.focus()
})
onBeforeUnmount(() => clearTimeout(timer))
function submit() {
  if (ready.value && Date.now() < props.preview.expires * 1000)
    emit('confirm', reason.value.trim(), props.preview.preview_digest)
}
</script>
<template>
  <section
    ref="region"
    tabindex="-1"
    :aria-label="tr('Review simulation', 'Revisar simulación')"
    class="confirmation"
  >
    <Card class="stack">
      <PolicyImpactView :impact="preview.impact" :lang="lang" />
      <form v-if="!preview.impact.blocked" @submit.prevent="submit" class="stack">
        <p v-if="expired" role="alert" class="alert warning">
          {{
            tr(
              'This preview expired. Simulate the policy again.',
              'La simulación venció. Vuelve a simular la política.',
            )
          }}
        </p>
        <template v-else>
          <p class="muted">{{ tr('Review before', 'Revisa antes de') }} · {{ deadline }}</p>
          <label
            >{{ tr('Policy change reason', 'Motivo del cambio de política')
            }}<textarea :disabled="busy" required maxlength="512" rows="2" v-model="reason"></textarea>
          </label>
          <label class="consent"
            ><input type="checkbox" :disabled="busy" v-model="consent" />{{
              tr(
                'I accept the impact of this policy change.',
                'Acepto el impacto de este cambio de política.',
              )
            }}</label
          >
          <Button type="submit" variant="primary" :disabled="!ready">{{
            preview.impact.independent_review
              ? tr('Request policy review', 'Solicitar revisión de política')
              : tr('Apply lower limits', 'Aplicar límites inferiores')
          }}</Button>
        </template>
      </form>
    </Card>
  </section>
</template>
<style scoped>
.confirmation {
  scroll-margin-top: 6rem;
}
.confirmation p {
  margin: 0;
}
label.consent {
  display: flex;
  align-items: center;
  gap: 0.6rem;
}
.consent input {
  width: 1.15rem;
  height: 1.15rem;
  flex-shrink: 0;
}
</style>
