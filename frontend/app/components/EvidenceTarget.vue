<script setup lang="ts">
import { computed, ref } from 'vue'
import { FileLock2 } from 'lucide-vue-next'
import type { Obj, Snapshot } from '../types'
import Button from './ui/button/Button.vue'
import Card from './ui/card/Card.vue'

const props = defineProps<{
  lang: 'en' | 'es'
  state: Obj
  actor: string
  snapshot: Snapshot
  fresh: boolean
}>()
const tr = (en: string, es: string) => (props.lang === 'es' ? es : en)
const revealed = ref(false)
const input = ref<HTMLTextAreaElement | null>(null)
// Build only the approved six fields. Never export session or onboarding data.
const destination = computed(() => {
  const { plan, evidence_target: t } = props.state
  const s = props.snapshot
  if (
    !t ||
    !plan?.config ||
    s.role !== 'owner' ||
    t.owner !== props.actor ||
    t.workspace !== s.workspace ||
    t.project !== s.project ||
    t.policy !== plan.digest ||
    s.version !== plan.version ||
    plan.config.tracker !== 'local' ||
    t.schema !== 'minka.evidence.destination.v1' ||
    ![t.workspace, t.project, t.owner].every(
      (x) => typeof x === 'string' && /^[a-zA-Z0-9][a-zA-Z0-9_.-]{25}$/.test(x),
    ) ||
    ![t.policy, t.digest].every((x) => typeof x === 'string' && /^sha256:[a-f0-9]{64}$/.test(x))
  )
    return ''
  const { schema, workspace, project, owner, policy, digest } = t
  return JSON.stringify({ schema, workspace, project, owner, policy, digest })
})
function select() {
  if (props.fresh) {
    input.value?.focus()
    input.value?.select()
  }
}
</script>
<template>
  <Card v-if="destination" class="evidence-target" data-testid="evidence-target">
    <div class="section-title">
      <h2>
        <FileLock2 :size="17" aria-hidden="true" />
        {{ tr('Private evidence destination', 'Destino privado de evidencia') }}
      </h2>
      <Button
        size="sm"
        :disabled="!fresh && !revealed"
        :aria-expanded="revealed"
        @click="revealed = !revealed"
      >
        {{ revealed ? tr('Hide', 'Ocultar') : tr('Show destination', 'Ver destino') }}
      </Button>
    </div>
    <p class="muted">
      {{
        tr(
          'For the operator importing a completed PILOT-42 or CAT-18 run. Check the base commit and model against the original journal.',
          'Para importar una ejecución completa de PILOT-42 o CAT-18. Compara el commit base y el modelo con el diario original.',
        )
      }}
    </p>
    <div v-if="revealed && fresh" class="stack">
      <div class="property-grid">
        <div>
          <small>{{ tr('Project', 'Proyecto') }}</small
          ><strong>{{ snapshot.name }}</strong>
        </div>
        <div>
          <small>{{ tr('Policy', 'Política') }}</small
          ><strong>v{{ snapshot.version }}</strong>
        </div>
        <div>
          <small>{{ tr('Model', 'Modelo') }}</small
          ><strong>{{ state.plan.config.model }}</strong>
        </div>
        <div>
          <small>{{ tr('Base commit', 'Commit base') }}</small
          ><strong class="mono break">{{ state.plan.config.base_sha }}</strong>
        </div>
      </div>
      <label
        >{{ tr('Private destination JSON', 'JSON de destino privado') }}
        <textarea
          ref="input"
          readonly
          :value="destination"
          rows="5"
          class="mono"
          autocomplete="off"
          spellcheck="false"
          dir="ltr"
        ></textarea>
      </label>
      <div class="handoff">
        <Button size="sm" @click="select">{{ tr('Select JSON', 'Seleccionar JSON') }}</Button>
        <code>minka import-pilot -destination-stdin</code>
      </div>
      <p class="muted">
        {{
          tr(
            'Use the selected JSON only in the private operator terminal. The CLI checks this destination again. Request, approval and receipt checks are still required.',
            'Usa este JSON solo en la terminal privada del operador. La CLI comprueba de nuevo el destino. Aún debe verificar la solicitud, la aprobación y los recibos.',
          )
        }}
      </p>
    </div>
  </Card>
</template>
<style scoped>
h2,
.handoff {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
}
h2 svg {
  color: var(--brand);
}
.section-title {
  align-items: center;
  flex-wrap: wrap;
}
.stack {
  margin-top: 16px;
}
code,
textarea {
  overflow-wrap: anywhere;
  font-size: 0.8rem;
}
textarea {
  min-height: 7em;
}
p {
  max-width: 77ch;
  line-height: 1.55;
  margin: 0;
}
</style>
