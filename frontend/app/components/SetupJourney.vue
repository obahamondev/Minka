<script setup lang="ts">
import { computed, ref, onBeforeUnmount, onMounted } from 'vue'
import { ArrowRight, Check, LockKeyhole } from 'lucide-vue-next'
import Card from './ui/card/Card.vue'
import Button from './ui/button/Button.vue'
import type { Obj } from '../types'

const props = defineProps<{
  state: Obj
  lang: 'en' | 'es'
  busy: boolean
  fresh: boolean
  canCreate: boolean
  canPreview: boolean
  hasProjects: boolean
}>()
const emit = defineEmits<{ follow: [action: string] }>()
const tr = (en: string, es: string) => (props.lang === 'es' ? es : en)
const now = ref(Date.now())
let timer: ReturnType<typeof setInterval> | undefined
onMounted(() => {
  timer = setInterval(() => (now.value = Date.now()), 1000)
})
onBeforeUnmount(() => clearInterval(timer))

const labels = computed(() => [
  tr('Workspace', 'Espacio'),
  tr('Project', 'Proyecto'),
  tr('Policy', 'Política'),
  tr('Tracker', 'Gestor'),
  tr('Ticket', 'Ticket'),
])
const step = computed(() => {
  const s = props.state
  const item = (index: number, title: string, detail: string, label = '', action = '') => ({
    index,
    title,
    detail,
    label,
    action,
  })
  const connection = s.connection
  const tracker = tr('Review connection', 'Revisar conexión')
  const ask = tr('Ask a project administrator', 'Pide ayuda a un administrador')
  switch (s.next) {
    case 'create_or_select_workspace':
      return item(
        0,
        tr('Choose your workspace', 'Elige tu espacio'),
        tr(
          'Start with a private workspace or select one you already belong to.',
          'Crea un espacio privado o elige uno al que ya perteneces.',
        ),
        tr('Choose workspace', 'Elegir espacio'),
        'workspace',
      )
    case 'create_or_select_project':
      return props.canCreate || props.hasProjects
        ? item(
            1,
            tr('Choose a project', 'Elige un proyecto'),
            tr(
              'Your selection is saved to your account. Each project keeps its own permissions and evidence.',
              'Tu cuenta guarda la selección. Cada proyecto conserva permisos y evidencia propios.',
            ),
            tr('Choose project', 'Elegir proyecto'),
            'project',
          )
        : item(
            1,
            ask,
            tr(
              'You need a project grant for this workspace.',
              'Necesitas acceso a un proyecto en este espacio.',
            ),
          )
    case 'configure_project':
      return item(
        2,
        tr('Set the project limits', 'Define los límites del proyecto'),
        tr(
          'Choose a local or registered tracker. Pin the repository, branch, commit, budget and checks.',
          'Elige un gestor local o registrado. Fija repositorio, rama, commit, presupuesto y controles.',
        ),
        tr('Review setup', 'Revisar configuración'),
        'configure',
      )
    case 'ask_administrator':
      return connection
        ? item(
            3,
            ask,
            tr(
              'A tracker binding for this account and project is required.',
              'Falta vincular el gestor a esta cuenta y proyecto.',
            ),
            tracker,
            'tracker',
          )
        : item(
            2,
            ask,
            tr(
              'An administrator must pin the project policy first.',
              'Un administrador debe fijar la política del proyecto.',
            ),
          )
    case 'view_project':
      return null
    case 'inspect_ticket':
      return item(
        4,
        tr('Ticket recorded', 'Ticket registrado'),
        tr(
          'Open the last ticket you submitted under this policy to check its progress and blockers.',
          'Abre el último ticket que registraste con esta política para ver el avance y los bloqueos.',
        ),
        tr('Open last ticket', 'Abrir último ticket'),
        'inspect',
      )
    case 'read_only':
      if (connection?.expires * 1000 > now.value)
        return item(
          3,
          tr('Read access verified', 'Lectura verificada'),
          tr(
            'Review existing issues. Creating issues requires its own permission.',
            'Consulta incidencias existentes. Crear incidencias requiere un permiso propio.',
          ),
          tracker,
          'tracker',
        )
      break
    case 'connect_tracker':
    case 'check_connection':
      break
    case 'preview_ticket':
    case 'refresh_preview':
    case 'confirm_ticket': {
      const local = s.plan?.config?.tracker === 'local'
      if (
        !local &&
        (!connection?.create_configured ||
          connection?.status !== 'verified' ||
          !(connection.expires * 1000 > now.value))
      )
        break
      const saved = !!s.draft
      const ready = saved && s.next === 'confirm_ticket' && s.expires * 1000 > now.value
      return item(
        4,
        saved
          ? tr('Continue your draft', 'Continúa tu borrador')
          : tr('Describe your ticket', 'Describe tu ticket'),
        saved
          ? ready
            ? tr(
                'Review the saved preview. Confirmation is still required.',
                'Revisa la vista previa guardada. Aún se requiere confirmación.',
              )
            : tr(
                'Refresh the preview before confirming this draft.',
                'Actualiza la vista previa antes de confirmar el borrador.',
              )
          : local
            ? tr(
                'This project keeps tickets local. You can review the acceptance criteria before confirming.',
                'Este proyecto guarda los tickets localmente. Revisa los criterios de aceptación antes de confirmar.',
              )
            : tr(
                'Review the target and criteria before authorizing an external issue.',
                'Revisa el destino y los criterios antes de autorizar una incidencia externa.',
              ),
        saved ? tr('Resume draft', 'Retomar borrador') : tr('Prepare ticket', 'Preparar ticket'),
        saved ? 'resume' : 'ticket',
      )
    }
    default:
      return null
  }
  return item(
    3,
    tr('Verify tracker access', 'Verifica el acceso al gestor'),
    tr(
      'Check the selected resource and permissions. Signing in only grants access to Minka.',
      'Comprueba el recurso y los permisos. Iniciar sesión solo da acceso a Minka.',
    ),
    tracker,
    'tracker',
  )
})
const disabled = computed(
  () =>
    props.busy ||
    (!!props.state.project && !props.fresh) ||
    (['resume', 'ticket'].includes(step.value?.action || '') && !props.canPreview),
)
</script>

<template>
  <Card
    v-if="step"
    class="setup-journey"
    data-testid="setup-journey"
    :data-step="state.next"
    :aria-label="tr('Project setup', 'Preparación del proyecto')"
  >
    <ol>
      <li
        v-for="(label, index) in labels"
        :key="index"
        :aria-current="index === step.index && step.action !== 'inspect' ? 'step' : undefined"
        :class="{ done: index < step.index || step.action === 'inspect' }"
      >
        <span
          ><Check v-if="index < step.index || step.action === 'inspect'" :size="14" aria-hidden="true" />
          <template v-else>{{ index + 1 }}</template></span
        >
        {{ label }}
      </li>
    </ol>
    <div class="next-step">
      <div aria-live="polite">
        <h2>{{ step.title }}</h2>
        <p>{{ step.detail }}</p>
      </div>
      <Button v-if="step.action" variant="primary" :disabled="disabled" @click="emit('follow', step.action)">
        {{ step.label }} <ArrowRight :size="16" aria-hidden="true" />
      </Button>
      <LockKeyhole v-else :size="18" aria-hidden="true" />
    </div>
  </Card>
</template>

<style scoped>
.setup-journey {
  background: linear-gradient(105deg, var(--active), var(--card) 72%);
}
ol {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
  padding: 0;
  margin: 0 0 20px;
  list-style: none;
}
li {
  display: flex;
  align-items: center;
  gap: 8px;
  color: var(--muted);
  font-size: 0.8rem;
  font-weight: 650;
}
li:not(:last-child)::after {
  content: '';
  width: clamp(0.6rem, 2vw, 2.5rem);
  height: 1px;
  background: var(--border);
  margin-left: 4px;
}
li span {
  display: grid;
  place-items: center;
  width: 24px;
  height: 24px;
  border: 1px solid var(--border);
  border-radius: 50%;
  background: var(--input);
}
li.done span {
  color: var(--brand);
  border-color: currentColor;
}
li[aria-current] {
  color: var(--text);
}
li[aria-current] span {
  color: var(--bg);
  background: var(--brand);
  border-color: transparent;
}
.next-step {
  display: flex;
  align-items: center;
  justify-content: space-between;
  flex-wrap: wrap;
  gap: 14px;
}
.next-step > div {
  flex: 1 1 20rem;
}
h2,
p {
  margin: 0;
}
p {
  max-width: 66ch;
  color: var(--muted);
  font-size: 0.9rem;
  margin-top: 6px;
  line-height: 1.55;
}
@media (max-width: 700px) {
  li {
    font-size: 0.75rem;
    gap: 5px;
  }
  li:not(:last-child)::after {
    display: none;
  }
  li span {
    width: 20px;
    height: 20px;
  }
}
</style>
