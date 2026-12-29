<script setup lang="ts">
import { labelFor } from '../labels'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { Download, RotateCcw } from 'lucide-vue-next'
import { enc, scoped, type Client, ApiError } from '../api'
import type { Obj, Snapshot } from '../types'
import Button from './ui/button/Button.vue'
import Card from './ui/card/Card.vue'
import Badge from './ui/badge/Badge.vue'
const props = defineProps<{
  client: Client
  base: string
  lang: 'en' | 'es'
  snapshot: Snapshot
  fresh: boolean
  labels: string[]
}>()
const emit = defineEmits<{ fail: [e: unknown]; open: [id: string, revision: number] }>()
const wording = (value: unknown) => labelFor(value, props.lang)
const tr = (en: string, es: string) => (props.lang === 'en' ? en : es)
const filter = ref(''),
  phase = ref(''),
  all = ref(false),
  period = ref(0)
const page = ref<Obj | null>(null),
  historical = ref(false),
  loading = ref(false),
  exporting = ref(false)
const admin = computed(() => ['owner', 'admin'].includes(props.snapshot.role))
const names = computed(() => new Map(props.snapshot.tickets.map((t) => [t.ticket, t.title])))
const canExport = computed(
  () =>
    props.fresh &&
    admin.value &&
    !loading.value &&
    !exporting.value &&
    !!page.value?.through &&
    filtered.value.length > 0,
)
const stamp = (t: number) => new Date(t * 1000).toLocaleString(props.lang === 'en' ? 'en-US' : 'es-PE')
const label = (p: string) => props.labels[props.snapshot.phases.indexOf(p)] || p
const filtered = computed<Obj[]>(() => {
  const q = filter.value.toLowerCase().trim()
  const lower = period.value ? Math.floor(Date.now() / 1000) - period.value * 3600 : 0
  return (page.value?.events || []).filter(
    (e: Obj) =>
      (all.value || e.level !== 'info') &&
      (!phase.value || e.phase === phase.value) &&
      e.occurred >= lower &&
      (!q ||
        [e.kind, e.state, e.ticket, e.subject, names.value.get(e.ticket), e.sequence]
          .join(' ')
          .toLowerCase()
          .includes(q)),
  )
})
let generation = 0
onBeforeUnmount(() => generation++)
async function read(before = '') {
  const id = ++generation
  loading.value = true
  historical.value = !!before
  try {
    const data = await props.client.get<Obj>(
      props.base + '/timeline' + (before ? '?before=' + enc(before) : ''),
    )
    if (id !== generation) return
    if (scoped(data.workspace, data.project) !== props.base) throw new ApiError(403, 'scope_changed')
    page.value = data
  } catch (e) {
    if (id === generation) {
      page.value = null
      emit('fail', e)
    }
  } finally {
    if (id === generation) loading.value = false
  }
}
watch(
  () => props.snapshot.sequence,
  () => {
    if (!historical.value) void read()
  },
  { immediate: true },
)
async function download() {
  if (!canExport.value) return
  const edge = page.value!.through
  const ids = filtered.value.map((e) => e.sequence)
  const id = generation
  exporting.value = true
  try {
    const result = await props.client.post<Obj>(props.base + '/timeline/export', {
      through: edge,
      sequences: ids,
    })
    if (id !== generation || !props.fresh || !admin.value) return
    const r = result.payload
    if (
      scoped(r.workspace, r.project) !== props.base ||
      r.through !== edge ||
      r.events.length !== ids.length ||
      !r.events.every((e: Obj, i: number) => ids[i] === e.sequence)
    )
      throw new ApiError(409, 'export_scope_changed')
    const link = document.createElement('a')
    link.href = URL.createObjectURL(new Blob([JSON.stringify(result, null, 2)], { type: 'application/json' }))
    link.download = `minka-events-${ids[0]}-${ids.at(-1)}.json`
    link.click()
    setTimeout(() => URL.revokeObjectURL(link.href), 5000)
  } catch (e) {
    if (id === generation) emit('fail', e)
  } finally {
    exporting.value = false
  }
}
</script>
<template>
  <Card class="project-events">
    <div class="section-title">
      <h2>{{ tr('Project timeline', 'Cronología del proyecto') }}</h2>
      <Badge>{{ filtered.length }} / {{ page?.events.length || 0 }}</Badge>
    </div>
    <p class="muted">
      {{
        tr(
          'Control events ordered by sequence. Warnings and errors are classified from the recorded action and state. Filters apply to the current page.',
          'Eventos de control ordenados por secuencia. Los avisos y errores se clasifican por acción y estado. Los filtros se aplican a esta página.',
        )
      }}
    </p>
    <div class="filters">
      <label
        >{{ tr('Ticket, action or digest', 'Ticket, acción o digest')
        }}<input type="search" v-model="filter" maxlength="130"
      /></label>
      <label
        >{{ tr('Stage', 'Etapa')
        }}<select v-model="phase">
          <option value="">{{ tr('All stages', 'Todas las etapas') }}</option>
          <option v-for="s in snapshot.phases" :value="s" :key="s">{{ label(s) }}</option>
        </select></label
      >
      <label
        >{{ tr('Time range', 'Periodo')
        }}<select v-model.number="period">
          <option :value="0">{{ tr('All dates', 'Todas las fechas') }}</option>
          <option :value="1">1 h</option>
          <option :value="24">24 h</option>
          <option :value="168">{{ tr('7 days', '7 días') }}</option>
        </select></label
      >
    </div>
    <div class="section-title toolbar">
      <label class="checkbox"
        ><input v-model="all" type="checkbox" />{{
          tr('All project events', 'Todos los eventos del proyecto')
        }}</label
      >
      <Button v-if="admin" :disabled="!canExport" @click="download"
        ><Download :size="15" />{{ tr('Export visible events', 'Exportar eventos visibles') }}</Button
      >
    </div>
    <p v-if="loading" role="status">{{ tr('Loading events…', 'Cargando eventos…') }}</p>
    <p v-else-if="!page" role="alert">{{ tr('Timeline unavailable.', 'Cronología no disponible.') }}</p>
    <p v-else-if="!filtered.length" class="muted">
      {{ tr('No events match these filters.', 'No hay eventos que coincidan con estos filtros.') }}
    </p>
    <ol v-else class="flat-list feed">
      <li v-for="e in filtered.slice().reverse()" :key="e.sequence">
        <Badge :tone="e.level === 'warn' ? 'warning' : e.level === 'error' ? 'danger' : 'neutral'"
          >#{{ e.sequence }} · {{ e.level }}</Badge
        >
        <div class="event-item">
          <strong :title="e.kind">{{ wording(e.kind) }} · {{ wording(e.state) }}</strong>
          <small>{{ label(e.phase) }} · {{ stamp(e.occurred) }}</small>
          <button v-if="e.ticket" class="target" @click="emit('open', e.ticket, e.revision)">
            {{ names.get(e.ticket) || e.ticket }} · r{{ e.revision }}
          </button>
          <details>
            <summary>{{ tr('Evidence reference', 'Referencia de evidencia') }}</summary>
            <code class="break">{{ e.kind }} · {{ e.state }} · {{ e.subject }}</code>
          </details>
        </div>
      </li>
    </ol>
    <div class="actions">
      <Button v-if="page?.before" :disabled="loading" @click="read(page.before)">{{
        tr('Older events', 'Eventos anteriores')
      }}</Button>
      <Button :disabled="loading" @click="read()"
        ><RotateCcw :size="15" />{{ tr('Latest events', 'Eventos recientes') }}</Button
      >
    </div>
  </Card>
</template>
<style scoped>
.filters {
  display: grid;
  grid-template-columns: 2fr 1fr 1fr;
  gap: 10px;
}
.toolbar {
  flex-wrap: wrap;
  margin: 1rem 0;
}
.feed {
  max-height: 28rem;
  overflow: auto;
  margin-bottom: 1rem;
}
.feed li {
  border-top: 1px solid var(--border);
  display: flex;
  gap: 1rem;
  align-items: start;
  padding: 0.8rem 0;
}
.event-item {
  display: grid;
  gap: 0.25rem;
  min-width: 0;
  overflow-wrap: anywhere;
}
.event-item small,
.event-item details {
  color: var(--muted);
  font-size: 0.78rem;
}
.target {
  border: 0;
  background: none;
  color: var(--brand);
  padding: 0;
  text-align: start;
  font-size: 0.84rem;
  font-weight: 700;
}
summary {
  cursor: pointer;
}
@media (max-width: 760px) {
  .filters {
    grid-template-columns: 1fr 1fr;
  }
  .filters label:first-child {
    grid-column: 1/-1;
  }
  .feed li {
    display: grid;
    gap: 0.5rem;
  }
}
</style>
