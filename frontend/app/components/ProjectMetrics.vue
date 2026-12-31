<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { ChartNoAxesCombined, ChevronDown, RotateCcw } from 'lucide-vue-next'
import { ApiError, enc, scoped, type Client } from '../api'
import { labelFor } from '../labels'
import { numberOrNull, reconcile, rollup, type Page, type Reading } from '../meter'
import type { Snapshot } from '../types'
import Button from './ui/button/Button.vue'
import Card from './ui/card/Card.vue'
import Badge from './ui/badge/Badge.vue'

const props = defineProps<{
  base: string
  client: Client
  lang: 'en' | 'es'
  snapshot: Snapshot
  fresh: boolean
  expanded?: boolean
}>()
const emit = defineEmits<{ open: [ticket: string, revision: number]; fail: [error: unknown] }>()
const tr = (en: string, es: string) => (props.lang === 'en' ? en : es)
const label = (v: unknown) => labelFor(v, props.lang)
const open = ref(!!props.expanded),
  loading = ref(false),
  retry = ref(false)
const reading = shallowRef<Reading | null>(null)
const phase = ref(''),
  filter = ref(''),
  days = ref(7),
  visible = ref(12)
let generation = 0
function clear() {
  generation++
  reading.value = null
  loading.value = false
  retry.value = false
}
async function read() {
  if (!open.value || !props.fresh || loading.value) return
  clear()
  const current = generation,
    s = props.snapshot,
    base = props.base
  loading.value = true
  try {
    const pages: Page[] = []
    let next = ''
    do {
      const p = await props.client.get<Page>(
        `${base}/metrics?at=${enc(s.cursor)}` + (next ? '&after=' + enc(next) : ''),
      )
      if (current !== generation) return
      if (scoped(p.workspace, p.project) !== base || p.cursor !== s.cursor)
        throw new ApiError(410, 'reload_snapshot')
      if (p.next_after && (pages.length >= 99 || p.next_after <= next))
        throw new ApiError(409, 'incomplete_coverage')
      pages.push(p)
      next = p.next_after || ''
    } while (next)
    const result = reconcile(s, pages)
    if (!result) throw new ApiError(410, 'reload_snapshot')
    reading.value = result
  } catch (e) {
    if (current !== generation) return
    retry.value = true
    if (e instanceof ApiError && [401, 403, 404].includes(e.status)) emit('fail', e)
  } finally {
    if (current === generation) loading.value = false
  }
}
watch(
  [() => props.snapshot, () => props.fresh, open],
  () => {
    clear()
    if (open.value && props.fresh) void read()
  },
  { immediate: true },
)
watch([phase, filter], () => {
  visible.value = 12
})
onBeforeUnmount(clear)

const rows = computed(() => {
  const term = filter.value.trim().toLocaleLowerCase()
  return (reading.value?.rows || []).filter(
    (t) =>
      (!phase.value || t.phase === phase.value) &&
      (!term || [t.title, t.ticket].some((v) => v.toLocaleLowerCase().includes(term))),
  )
})
const report = computed(() => rollup(rows.value, reading.value?.through ?? 0, days.value))
const unknown = computed(() => tr('Not measured', 'Sin medir'))
const locale = computed(() => tr('en-US', 'es-PE'))
function count(n: unknown) {
  return numberOrNull(n)?.toLocaleString(locale.value) ?? unknown.value
}
function cost(n: unknown) {
  const v = numberOrNull(n)
  return v === null
    ? unknown.value
    : new Intl.NumberFormat(locale.value, {
        style: 'currency',
        currency: 'USD',
        minimumFractionDigits: 2,
        maximumFractionDigits: 6,
      }).format(v / 1e6)
}
function duration(n: unknown) {
  if (typeof n !== 'number' || !Number.isFinite(n) || n < 0) return unknown.value
  const [v, u]: [number, string] =
    n >= 86400 ? [n / 86400, 'd'] : n >= 3600 ? [n / 3600, 'h'] : n >= 60 ? [n / 60, 'min'] : [n, 's']
  return v.toLocaleString(locale.value, { maximumFractionDigits: 1 }) + ' ' + u
}
const coverage = (n: number, all: number) =>
  all === 1
    ? tr(`${n} of 1 ticket measured`, `${n} de 1 ticket medido`)
    : tr(`${n} of ${all} tickets measured`, `${n} de ${all} tickets medidos`)
const groups = computed(() => {
  const m = report.value
  return [
    {
      name: tr('Observed tokens', 'Tokens observados'),
      number: count(m.tokens.value),
      caption: coverage(m.tokens.count, m.tickets),
    },
    {
      name: tr('Remaining tokens', 'Tokens disponibles'),
      number: count(m.remaining.value),
      caption: coverage(m.remaining.count, m.tickets),
    },
    {
      name: tr('Settled USD', 'USD liquidados'),
      number: cost(m.spent.value),
      caption: coverage(m.spent.count, m.tickets),
    },
    {
      name: tr('Reserved USD', 'USD reservados'),
      number: cost(m.reserved.value),
      caption: coverage(m.reserved.count, m.tickets),
    },
  ]
})
</script>

<template>
  <Card class="project-meter">
    <button class="opener" :aria-expanded="open" @click="open = !open">
      <ChartNoAxesCombined :size="20" aria-hidden="true" />
      <span>{{ tr('Project metrics', 'Métricas del proyecto') }}</span>
      <small>{{ snapshot.tickets.length }} {{ snapshot.tickets.length === 1 ? 'ticket' : 'tickets' }}</small>
      <ChevronDown :size="18" class="fold" aria-hidden="true" />
    </button>
    <section
      v-if="open"
      class="meter-body"
      :aria-label="tr('Project metrics', 'Métricas del proyecto')"
      :aria-busy="loading"
    >
      <p v-if="!fresh" role="status">
        {{
          tr('Reconnect to see the current ledger.', 'Vuelve a conectar para consultar el registro vigente.')
        }}
      </p>
      <p v-else-if="loading" role="status">
        {{ tr('Reading the current ticket meters…', 'Consultando el consumo de los tickets…') }}
      </p>
      <div v-else-if="retry" class="actions">
        <span role="alert">{{
          tr(
            'A complete reading is unavailable. Refresh the project and try again.',
            'La lectura está incompleta. Actualiza el proyecto e inténtalo de nuevo.',
          )
        }}</span>
        <Button size="sm" @click="read">{{ tr('Retry', 'Reintentar') }}</Button>
      </div>
      <template v-else-if="reading">
        <div class="controls">
          <label
            >{{ tr('Ticket title or ID', 'Título o ID del ticket')
            }}<input type="search" v-model="filter" maxlength="240"
          /></label>
          <label
            >{{ tr('Current stage', 'Etapa actual')
            }}<select v-model="phase">
              <option value="">{{ tr('All stages', 'Todas las etapas') }}</option>
              <option v-for="p in snapshot.phases" :key="p" :value="p">{{ label(p) }}</option>
            </select></label
          >
          <Button size="sm" @click="read"><RotateCcw :size="13" />{{ tr('Update', 'Actualizar') }}</Button>
        </div>
        <p v-if="!rows.length" role="status">
          {{ tr('No tickets match this selection.', 'Ningún ticket coincide con esta selección.') }}
        </p>
        <template v-else>
          <div class="actions">
            <Badge>{{ tr('Running', 'En ejecución') }} · {{ report.active }}</Badge>
            <Badge>{{ tr('Queued', 'En cola') }} · {{ report.queued }}</Badge>
            <Badge>{{ tr('Waiting or reconciling', 'Espera o conciliación') }} · {{ report.waiting }}</Badge>
            <Badge :tone="report.stopped ? 'warning' : 'neutral'"
              >{{ tr('Blocked or no worker grant', 'Bloqueados o sin permiso de ejecución') }} ·
              {{ report.stopped }}</Badge
            >
          </div>
          <dl class="counts">
            <div v-for="item in groups" :key="item.name">
              <dt>{{ item.name }}</dt>
              <dd>{{ item.number }}</dd>
              <small>{{ item.caption }}</small>
            </div>
          </dl>
          <p class="muted">
            {{
              tr(
                'Sums cover measured tickets only. Each ledger includes its older revisions once. Reservations are separate from charges.',
                'Las sumas cubren solo tickets medidos. Cada registro incluye una sola vez sus revisiones anteriores. Las reservas se indican aparte de los cargos.',
              )
            }}
          </p>
          <div class="section-title">
            <h3>{{ tr('Verified production deliveries', 'Entregas verificadas en producción') }}</h3>
            <select :aria-label="tr('Delivery window', 'Período de entregas')" v-model.number="days">
              <option v-for="d in [7, 30, 90]" :key="d" :value="d">{{ d }} {{ tr('days', 'días') }}</option>
            </select>
          </div>
          <p v-if="!report.closed" class="muted">
            {{
              tr(
                'No production closure in this window. Lead and cycle times are unknown.',
                'Sin cierres en producción en este período. Los tiempos de entrega y de ciclo son desconocidos.',
              )
            }}
          </p>
          <dl class="counts" v-else>
            <div>
              <dt>{{ tr('Deliveries', 'Entregas') }}</dt>
              <dd>{{ report.closed }}</dd>
            </div>
            <div>
              <dt>{{ tr('Mean lead time', 'Tiempo medio de entrega') }}</dt>
              <dd>{{ duration(report.lead.value) }}</dd>
              <small>{{ report.lead.count }} / {{ report.closed }}</small>
            </div>
            <div>
              <dt>{{ tr('Mean cycle time', 'Tiempo medio de ciclo') }}</dt>
              <dd>{{ duration(report.cycle.value) }}</dd>
              <small>{{ report.cycle.count }} / {{ report.closed }}</small>
            </div>
          </dl>
          <div class="table-wrap">
            <table>
              <caption>
                {{
                  tr('Per ticket', 'Por ticket')
                }}
                ·
                {{
                  rows.length
                }}
              </caption>
              <thead>
                <tr>
                  <th>Ticket</th>
                  <th>{{ tr('Queue', 'Cola') }}</th>
                  <th>Tokens</th>
                  <th>{{ tr('Turns left', 'Turnos disponibles') }}</th>
                  <th>{{ tr('Settled USD', 'USD liquidados') }}</th>
                </tr>
              </thead>
              <tbody>
                <tr v-for="t in rows.slice(0, visible)" :key="t.ticket">
                  <td>
                    <button class="openticket" @click="emit('open', t.ticket, t.revision)">
                      {{ t.title }}</button
                    ><small>{{ label(t.phase) }} · r{{ t.revision }} · {{ label(t.usage?.source) }}</small>
                  </td>
                  <td>{{ duration(t.measurement?.state_seconds?.queued) }}</td>
                  <td>{{ count(t.usage?.tokens) }}</td>
                  <td>{{ count(t.measurement?.remaining_turns) }}</td>
                  <td>{{ cost(t.usage?.settled_usd_micros) }}</td>
                </tr>
              </tbody>
            </table>
          </div>
          <Button size="sm" v-if="visible < rows.length" @click="visible += 12">{{
            tr('Show more', 'Mostrar más')
          }}</Button>
        </template>
        <small class="stamp"
          >{{ tr('Observed', 'Observado') }} · {{ new Date(reading.through * 1000).toLocaleString(locale) }} ·
          #{{ snapshot.sequence }}</small
        >
      </template>
    </section>
  </Card>
</template>

<style scoped>
.project-meter {
  scroll-margin-top: 86px;
  padding-block: 0;
}
.opener {
  display: flex;
  align-items: center;
  text-align: left;
  gap: 10px;
  width: 100%;
  background: transparent;
  border: 0;
  padding: 18px 0;
  color: var(--text);
  font-weight: 750;
}
.opener small {
  margin-inline-start: auto;
  color: var(--muted);
}
.opener svg:first-child,
.openticket {
  color: var(--brand);
}
.opener[aria-expanded='true'] .fold {
  transform: rotate(180deg);
}
.meter-body {
  display: grid;
  gap: 16px;
  min-width: 0;
  padding-bottom: 20px;
  border-top: 1px solid var(--border);
  padding-top: 16px;
}
.controls {
  display: flex;
  gap: 12px;
  flex-wrap: wrap;
  align-items: flex-end;
}
.controls label {
  flex: 1 1 11rem;
}
.controls button {
  min-height: 40px;
}
.counts {
  display: grid;
  gap: 10px;
  grid-template-columns: repeat(auto-fit, minmax(min(168px, 100%), 1fr));
  margin: 0;
}
.counts > div {
  border: 1px solid var(--border);
  border-radius: 12px;
  padding: 14px;
  background: var(--input);
}
dt,
caption,
.stamp {
  font-weight: 650;
  color: var(--muted);
  font-size: 12px;
  text-align: start;
}
dd {
  margin: 3px 0;
  font-size: 21px;
  letter-spacing: -0.03em;
  font-weight: 750;
  font-variant-numeric: tabular-nums;
  overflow-wrap: anywhere;
}
select {
  max-width: 100%;
}
.section-title select {
  width: auto;
}
.table-wrap {
  min-width: 0;
}
.openticket {
  display: block;
  padding: 0;
  font-weight: 650;
  border: 0;
  background: none;
  text-align: start;
  white-space: normal;
  overflow-wrap: anywhere;
}
table td {
  font-variant-numeric: tabular-nums;
}
table td:first-child {
  min-width: 10rem;
  max-width: 19rem;
}
caption {
  margin-bottom: 6px;
}
@media (max-width: 650px) {
  .counts {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
  .counts > div {
    padding: 10px;
  }
  .counts dd {
    font-size: 17px;
  }
  .opener small {
    display: none;
  }
  .fold {
    margin-inline-start: auto;
  }
}
</style>
