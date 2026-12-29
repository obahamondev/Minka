<script setup lang="ts">
import { computed } from 'vue'
import type { Obj } from '../types'
import { changedFields } from '../delta'
const props = defineProps<{ value: Obj; lang: 'en' | 'es' }>()
const tr = (en: string, es: string) => (props.lang === 'en' ? en : es)
const groups = computed(() => {
  const all: Obj[] = props.value.changes || []
  const labels: Record<string, string> = {
    functional: tr('Functional overview', 'Resumen funcional'),
    journey: tr('User journey', 'Recorrido del usuario'),
    node: tr('Architecture component', 'Componente de arquitectura'),
    edge: tr('Connection', 'Conexión'),
    data_store: tr('Data model', 'Modelo de datos'),
    technical: tr('Technical specification', 'Especificación técnica'),
    question: tr('Open question', 'Pregunta pendiente'),
  }
  return [...new Set([...Object.keys(labels), ...all.map((edit) => edit.kind)])]
    .map((key) => ({
      key,
      label: labels[key] || key,
      changes: all
        .filter((edit) => edit.kind === key)
        .map((edit) => ({ id: edit.id, action: edit.action, fields: changedFields(edit) })),
    }))
    .filter((g) => g.changes.length)
})
const sections = computed(() => {
  const plan = props.value.impact
  if (!plan) return []
  return [
    ['replan_tasks', tr('Tasks to repeat', 'Tareas a repetir')],
    ['unaffected_tasks', tr('Unchanged tasks', 'Tareas sin cambios')],
    ['retired_tasks', tr('Retired tasks', 'Tareas retiradas')],
    ['affected_checks', tr('Checks to repeat', 'Verificaciones a repetir')],
    ['retired_checks', tr('Retired checks', 'Verificaciones retiradas')],
    ['impacted_criteria', tr('Affected criteria', 'Criterios afectados')],
    ['review_topics', tr('Review topics', 'Aspectos a revisar')],
  ]
    .map(([key, label]) => ({ key, label, items: plan[key!] }))
    .filter((s) => s.items?.length)
})
function action(k: string) {
  return k === 'changed'
    ? tr('Changed', 'Cambio')
    : k === 'added'
      ? tr('Added', 'Alta')
      : k === 'removed'
        ? tr('Removed', 'Baja')
        : k
}
</script>
<template>
  <section class="design-diff" :aria-label="tr('Design comparison', 'Comparación de diseños')">
    <h3>{{ tr('Design comparison', 'Comparación de diseños') }}</h3>
    <div class="pair ids">
      <div>
        <small>{{ tr('Current manifest', 'Manifiesto actual') }}</small>
        <div class="mono">{{ value.before }}</div>
      </div>
      <div>
        <small>{{ tr('Proposed manifest', 'Manifiesto propuesto') }}</small>
        <div class="mono">{{ value.after }}</div>
      </div>
    </div>
    <div v-if="sections.length" class="scope-list">
      <div v-for="s in sections" :key="s.key">
        <strong>{{ s.label }}</strong>
        <span class="tag" v-for="v in s.items" :key="v">{{ v }}</span>
      </div>
    </div>
    <p v-if="value.impact?.shared_contract_changed" class="alert warning">
      {{
        tr(
          'The change affects a shared contract. Review its consumers.',
          'El cambio afecta un contrato compartido. Revisa a sus consumidores.',
        )
      }}
    </p>
    <p v-if="value.impact" class="muted">
      {{ tr('Incremental debt', 'Deuda adicional') }} ·
      {{ value.impact.incremental_debt ?? tr('Not measured', 'Sin medir') }}
    </p>
    <p v-if="!groups.length" class="muted">
      {{
        tr(
          'The compiler reported no differences in the four views.',
          'El compilador no detectó diferencias en las cuatro vistas.',
        )
      }}
    </p>
    <div v-for="g in groups" :key="g.key" class="group" :data-change="g.key">
      <strong>{{ g.label }} · {{ g.changes.length }}</strong>
      <details v-for="edit in g.changes" :key="edit.id">
        <summary>{{ edit.id }} · {{ action(edit.action) }}</summary>
        <div class="rows" v-for="r in edit.fields" :key="r.name">
          <small class="mono">{{ r.name || edit.id }}</small>
          <div class="pair">
            <div class="previous">
              <strong>{{ tr('Before', 'Antes') }}</strong>
              <div>{{ r.before ?? tr('Absent', 'Ausente') }}</div>
            </div>
            <div class="next">
              <strong>{{ tr('After', 'Después') }}</strong>
              <div>{{ r.after ?? tr('Absent', 'Ausente') }}</div>
            </div>
          </div>
        </div>
        <p v-if="!edit.fields.length" class="muted">
          {{
            tr(
              'Review the original order and raw values below.',
              'Consulta el orden y los valores originales al pie.',
            )
          }}
        </p>
      </details>
    </div>
    <details>
      <summary>{{ tr('Exact compiler output', 'Salida exacta del compilador') }}</summary>
      <pre>{{ JSON.stringify(value, null, 2) }}</pre>
    </details>
  </section>
</template>
<style scoped>
.design-diff {
  display: grid;
  min-width: 0;
  gap: 0.8rem;
  overflow-wrap: anywhere;
  container-type: inline-size;
}
.design-diff h3 {
  margin: 0.4rem 0 0;
}
.group,
.scope-list {
  display: grid;
  gap: 0.45rem;
}
.scope-list {
  border-block: 1px solid var(--border);
  padding: 0.7rem 0;
  font-size: 0.86rem;
}
.tag {
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: 0.42rem;
  padding: 0.13rem 0.4rem;
  margin: 0.2rem 0 0.1rem 0.4rem;
  display: inline-block;
  max-width: 96%;
}
.pair {
  display: grid;
  grid-template-columns: repeat(2, minmax(0, 1fr));
  gap: 0.55rem;
}
.pair > div {
  padding: 0.6rem;
  border-radius: 0.55rem;
  white-space: pre-wrap;
  font-size: 0.87rem;
}
.previous,
.ids > div {
  background: var(--input);
}
.next {
  background: var(--active);
}
.next strong {
  color: var(--brand);
}
.rows {
  margin: 0.6rem 0;
}
.rows small {
  display: block;
  margin-bottom: 0.35rem;
}
summary {
  cursor: pointer;
}
pre {
  white-space: pre-wrap;
}
@container (max-width:440px) {
  .pair {
    grid-template-columns: minmax(0, 1fr);
  }
}
</style>
