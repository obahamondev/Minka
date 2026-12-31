<script setup lang="ts">
import { computed, ref, watch, onBeforeUnmount, onMounted } from 'vue'
import { Minus, Plus, Maximize2, ChevronLeft, ChevronRight } from 'lucide-vue-next'
import type { TicketRow } from '../types'
import { point, path, mountRibbon, width, height, type Ribbon, type Frame } from '../ribbon'

const props = defineProps<{
  stages: string[]
  labels: string[]
  tickets: TicketRow[]
  selected: string
  enabled: boolean
  lang: 'en' | 'es'
}>()
const emit = defineEmits<{ choose: [stage: string]; inspect: [ticket: TicketRow] }>()
const tr = (en: string, es: string) => (props.lang === 'es' ? es : en)
const host = ref<HTMLDivElement | null>(null)
const webgl = ref(false)
const focus = ref('')
const groups = computed(() =>
  props.stages.map((stage, i) => ({
    stage,
    i,
    number: String(i + 1).padStart(2, '0'),
    label: props.labels[i] || stage,
    node: point(i, props.stages.length),
    d: path(i, props.stages.length),
    tickets: props.tickets.filter((t) => t.phase === stage),
  })),
)
const current = computed(
  () =>
    groups.value.find((g) => g.stage === (focus.value || props.selected)) ||
    groups.value.find((g) => g.tickets.length) ||
    groups.value[0],
)
// Limit rendered labels to the active stage and a bounded window, even when
// the project snapshot contains thousands of tickets. Keep the current page
// if a live update replaces rows with equal IDs. Clamp after filters shrink it.
const pageSize = 3
const requestedPage = ref(0)
const total = computed(() => current.value?.tickets.length ?? 0)
const pageIndex = computed(() =>
  Math.min(requestedPage.value, Math.max(0, Math.ceil(total.value / pageSize) - 1)),
)
const offset = computed(() => pageIndex.value * pageSize)
const windowRows = computed(() => current.value?.tickets.slice(offset.value, offset.value + pageSize) ?? [])
watch(
  () => current.value?.stage,
  () => {
    requestedPage.value = 0
  },
  { flush: 'sync' },
)
watch(pageIndex, (index) => {
  if (index < requestedPage.value) requestedPage.value = index
})
function stepPage(delta: number) {
  const next = pageIndex.value + delta
  if (next >= 0 && next * pageSize < total.value) requestedPage.value = next
}
function caption(label: string) {
  let units = 0
  const letters = Array.from(label)
  for (let i = 0; i < letters.length; i++) {
    const c = letters[i]!
    units += c.codePointAt(0)! > 0x024f || /[MW@]/.test(c) ? 1.55 : 1
    if (units > 26) return letters.slice(0, i).join('') + '…'
  }
  return label
}
function code(row?: TicketRow) {
  return row ? row.ticket.slice(0, 12) + ' · r' + row.revision : tr('No tickets', 'Sin tickets')
}
function cardLabel(stage: string, row?: TicketRow) {
  const task = row ? tr('Open ticket ', 'Abrir ticket ') : tr('Filter stage ', 'Filtrar etapa ')
  return task + code(row) + ' ' + caption(row?.title || stage)
}
const zoom = ref(1),
  cx = ref(width / 2),
  cy = ref(height / 2)
const clamp = (x: number, lo: number, hi: number) => Math.max(lo, Math.min(hi, x))
const frame = computed<Frame>(() => {
  const w = width / zoom.value,
    h = height / zoom.value
  return { x: clamp(cx.value - w / 2, 0, width - w), y: clamp(cy.value - h / 2, 0, height - h), w, h }
})
const labelsOnMap = computed(() => {
  const f = frame.value
  const rows: (TicketRow | undefined)[] = windowRows.value.length ? windowRows.value : [undefined]
  const z = zoom.value,
    y = f.y + 9 / z
  const gap = 310 / z,
    half = ((rows.length - 1) * gap) / 2
  const x = clamp(current.value?.node.x ?? width / 2, f.x + 155 / z + half, f.x + f.w - 155 / z - half)
  return rows.map((row, i) => ({ row, x: x - half + gap * i, y }))
})
function leader(node: { x: number; y: number }, to: { x: number; y: number }) {
  const elbow = to.y + 77 / zoom.value
  return `M${node.x} ${node.y} V${elbow} C${node.x} ${elbow - 6 / zoom.value} ${to.x} ${elbow - 6 / zoom.value} ${to.x} ${to.y + 58 / zoom.value}`
}
function scale(delta: number) {
  if (delta === 0) {
    zoom.value = 1
    cx.value = width / 2
    cy.value = height / 2
    return
  }
  if (zoom.value === 1 && current.value) {
    cx.value = current.value.node.x
    cy.value = current.value.node.y
  }
  zoom.value = clamp(zoom.value + delta, 1, 2.5)
}
function pan(dx: number, dy: number) {
  const f = frame.value
  cx.value = clamp(f.x + f.w / 2 + dx, f.w / 2, width - f.w / 2)
  cy.value = clamp(f.y + f.h / 2 + dy, f.h / 2, height - f.h / 2)
}
let drag: { x: number; y: number; id: number } | null = null
function start(e: PointerEvent) {
  if (zoom.value === 1 || (e.target as Element).closest('[role="button"]')) return
  drag = { x: e.clientX, y: e.clientY, id: e.pointerId }
  ;(e.currentTarget as Element).setPointerCapture(e.pointerId)
}
function move(e: PointerEvent) {
  if (!drag || drag.id !== e.pointerId || !host.value) return
  pan(
    ((drag.x - e.clientX) * frame.value.w) / host.value.clientWidth,
    ((drag.y - e.clientY) * frame.value.h) / host.value.clientHeight,
  )
  drag.x = e.clientX
  drag.y = e.clientY
}
function openNode(row?: TicketRow) {
  if (row) emit('inspect', row)
  else if (current.value) emit('choose', current.value.stage)
}
function choose(stage: string) {
  focus.value = ''
  emit('choose', stage)
}
function highlight(stage: string) {
  if (drag) return
  focus.value = stage
}
function resetHighlight() {
  if (!drag) focus.value = ''
}
let ribbon: Ribbon | null = null
let cancelled = false
const redraw = () => ribbon?.show(frame.value, current.value?.i ?? -1)
watch([frame, () => current.value?.i], redraw)
watch(
  () => props.selected,
  (stage) => {
    const g = groups.value.find((item) => item.stage === stage)
    if (zoom.value > 1 && g) {
      cx.value = g.node.x
      cy.value = g.node.y
    }
  },
)
onMounted(async () => {
  if (!props.enabled || !host.value || matchMedia('(prefers-reduced-motion: reduce)').matches) return
  try {
    const display = await mountRibbon(host.value, props.stages.length, () => {
      webgl.value = false
      ribbon = null
    })
    if (cancelled) {
      display?.dispose()
      return
    }
    ribbon = display
    redraw()
    webgl.value = !!ribbon
  } catch {
    ribbon?.dispose()
    ribbon = null
    webgl.value = false
  }
})
onBeforeUnmount(() => {
  cancelled = true
  ribbon?.dispose()
})
</script>

<template>
  <section
    class="infinity"
    :aria-label="tr('Delivery lifecycle', 'Ciclo de entrega')"
    @pointerleave="resetHighlight"
  >
    <div class="orbit" :class="{ magnified: zoom > 1 }" :data-renderer="webgl ? 'webgl' : 'svg'">
      <div ref="host" class="orbit-webgl" aria-hidden="true"></div>
      <svg
        class="orbit-overlay"
        :viewBox="`${frame.x} ${frame.y} ${frame.w} ${frame.h}`"
        role="group"
        :aria-label="tr('Workflow map', 'Mapa de trabajo')"
        :tabindex="zoom > 1 ? 0 : -1"
        @pointerdown="start"
        @pointermove="move"
        @pointerup="drag = null"
        @pointercancel="drag = null"
        @keydown.left.prevent="pan(-55, 0)"
        @keydown.right.prevent="pan(55, 0)"
        @keydown.up.prevent="pan(0, -28)"
        @keydown.down.prevent="pan(0, 28)"
        @keydown.esc="scale(0)"
      >
        <g
          v-for="g in groups"
          :key="g.stage"
          :class="[`phase-${g.i}`, 'orbit-path', { lit: current?.stage === g.stage }]"
          @pointerenter="highlight(g.stage)"
          @click="choose(g.stage)"
          aria-hidden="true"
        >
          <path :d="g.d" class="orbit-halo" />
          <template v-if="!webgl">
            <path :d="g.d" class="orbit-tube" />
            <path :d="g.d" class="orbit-shine" transform="translate(0 -5)" />
          </template>
          <path :d="g.d" class="orbit-hit" />
        </g>
        <g v-if="current" :class="'phase-' + current.i" aria-hidden="true">
          <path
            v-for="entry in labelsOnMap"
            :key="entry.row?.ticket ?? current.stage"
            class="lead"
            :d="leader(current.node, entry)"
          />
        </g>
        <g
          v-for="g in groups"
          :key="'point' + g.stage"
          role="button"
          :aria-label="`${g.number} · ${g.label} · ${g.tickets.length} ${g.tickets.length === 1 ? 'ticket' : 'tickets'}`"
          :aria-pressed="g.stage === selected"
          :class="['orbit-stop', `phase-${g.i}`, { lit: current?.stage === g.stage }]"
          :transform="`translate(${g.node.x} ${g.node.y})`"
          tabindex="0"
          @pointerenter="highlight(g.stage)"
          @focus="highlight(g.stage)"
          @blur="resetHighlight"
          @click="choose(g.stage)"
          @keydown.enter.prevent="choose(g.stage)"
          @keydown.space.prevent="choose(g.stage)"
        >
          <title>{{ g.label }} · {{ g.tickets.length }}</title>
          <circle r="23" class="orbit-ring" />
          <circle r="16" class="orbit-core" />
          <text dominant-baseline="central" text-anchor="middle">{{ g.number }}</text>
        </g>
        <g v-if="current" :class="`phase-${current.i}`">
          <g
            v-for="entry in labelsOnMap"
            :key="entry.row?.ticket ?? current.stage"
            class="orbit-card"
            role="button"
            tabindex="0"
            :aria-label="cardLabel(current.label, entry.row)"
            :aria-description="
              entry.row && caption(entry.row.title) !== entry.row.title ? entry.row.title : undefined
            "
            :transform="`translate(${entry.x} ${entry.y}) scale(${1 / zoom})`"
            @click="openNode(entry.row)"
            @keydown.enter.prevent="openNode(entry.row)"
            @keydown.space.prevent="openNode(entry.row)"
          >
            <title>{{ entry.row ? entry.row.ticket + ' · ' + entry.row.title : current.label }}</title>
            <rect x="-146" y="0" width="292" height="60" rx="14" />
            <circle r="5" cx="-126" cy="19" />
            <text x="-113" y="23" class="orbit-code">
              {{ code(entry.row) + ' ' }}
            </text>
            <text x="-129" y="46" class="orbit-label">{{ caption(entry.row?.title || current.label) }}</text>
            <text x="130" y="23" text-anchor="end" class="orbit-code" aria-hidden="true">↗</text>
          </g>
        </g>
      </svg>
      <div class="orbit-actions" role="group" :aria-label="tr('Map controls', 'Controles del mapa')">
        <button :disabled="zoom <= 1" @click="scale(-0.5)" :aria-label="tr('Zoom out', 'Alejar')">
          <Minus :size="15" />
        </button>
        <button @click="scale(0)" :aria-label="tr('Reset map', 'Centrar mapa')">
          <Maximize2 :size="14" />
        </button>
        <button :disabled="zoom >= 2.5" @click="scale(0.5)" :aria-label="tr('Zoom in', 'Acercar')">
          <Plus :size="15" />
        </button>
      </div>
    </div>
    <button v-for="t in windowRows" :key="t.ticket" class="orbit-compact" @click="openNode(t)">
      <span class="mono">{{ t.ticket.slice(0, 9) }}</span> {{ t.title }}
    </button>
    <div
      v-if="current && total > pageSize"
      class="orbit-pager"
      role="group"
      :aria-label="tr('Stage tickets', 'Tickets de la etapa')"
    >
      <button
        :aria-disabled="pageIndex === 0"
        @click="stepPage(-1)"
        :aria-label="tr('Previous tickets in stage', 'Tickets anteriores de la etapa')"
      >
        <ChevronLeft :size="16" />
      </button>
      <span aria-live="polite" aria-atomic="true"
        >{{ current.label }} · {{ offset + 1
        }}{{ windowRows.length > 1 ? '–' + (offset + windowRows.length) : '' }} {{ tr('of', 'de') }}
        {{ total }}</span
      >
      <button
        :aria-disabled="offset + windowRows.length >= total"
        @click="stepPage(1)"
        :aria-label="tr('Next tickets in stage', 'Tickets siguientes de la etapa')"
      >
        <ChevronRight :size="16" />
      </button>
    </div>
    <div class="phase-selector" role="group" :aria-label="tr('Workflow stages', 'Etapas de trabajo')">
      <button
        v-for="g in groups"
        :key="g.stage"
        :class="[
          'phase-select',
          `phase-${g.i}`,
          { active: g.stage === selected, lit: g.stage === current?.stage },
        ]"
        :aria-pressed="g.stage === selected"
        @focus="highlight(g.stage)"
        @blur="resetHighlight"
        @pointerenter="highlight(g.stage)"
        @click="choose(g.stage)"
      >
        <span class="phase-dot"></span><span>{{ g.label }}</span
        ><strong>{{ g.tickets.length }}</strong>
      </button>
    </div>
  </section>
</template>

<style scoped>
.orbit {
  position: relative;
  width: 100%;
  max-width: 1024px;
  aspect-ratio: 960/360;
  margin: auto;
  isolation: isolate;
  overflow: hidden;
  border-radius: 14px;
  background:
    radial-gradient(ellipse at center, color-mix(in srgb, var(--brand) 7%, transparent), transparent 67%),
    radial-gradient(color-mix(in srgb, var(--muted) 19%, transparent) 0.85px, transparent 0.95px) 5px 2px /
      18px 18px;
}
.orbit-webgl,
.orbit-overlay,
.orbit-webgl :deep(canvas) {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  display: block;
}
.orbit-overlay {
  user-select: none;
  overflow: hidden;
}
.orbit.magnified .orbit-overlay {
  cursor: move;
  touch-action: none;
}
.orbit-path {
  fill: none;
  stroke: var(--phase);
  stroke-linecap: round;
  cursor: pointer;
}
.orbit-hit {
  stroke: transparent;
  stroke-width: 46;
}
.orbit-halo {
  stroke-width: 38;
  opacity: 0.06;
  pointer-events: none;
}
.orbit-path.lit .orbit-halo {
  opacity: 0.25;
  filter: blur(5px);
}
.orbit-tube {
  stroke-width: 26;
}
.orbit-shine {
  stroke-width: 5;
  stroke: white;
  opacity: 0.28;
}
.orbit-stop,
.orbit-card {
  cursor: pointer;
}
.orbit-ring {
  stroke: var(--phase);
  fill: var(--surface);
  stroke-width: 2;
}
.orbit-core {
  fill: var(--active);
}
.orbit-stop.lit .orbit-ring {
  stroke-width: 4;
  filter: drop-shadow(0 0 6px var(--phase));
}
.orbit-stop text,
.orbit-label {
  fill: var(--text);
  font-size: 15px;
  font-weight: 800;
}
.lead {
  stroke: var(--phase);
  fill: none;
  stroke-width: 1.75;
  stroke-dasharray: 4 4;
  pointer-events: none;
}
.orbit-card rect {
  fill: var(--surface);
  stroke: var(--phase);
  stroke-width: 1.25;
  filter: drop-shadow(0 6px 8px #06101f22);
}
.orbit-card circle {
  fill: var(--phase);
}
.orbit-code {
  font:
    12px 'JetBrains Mono Variable',
    monospace;
  fill: var(--muted);
}
.orbit-stop:focus-visible .orbit-ring,
.orbit-card:focus-visible rect {
  stroke: var(--text);
  stroke-width: 4;
}
.orbit-actions {
  position: absolute;
  right: 10px;
  bottom: 7px;
  display: flex;
  gap: 2px;
  padding: 3px;
  border-radius: 10px;
  background: var(--surface);
  border: 1px solid var(--border);
}
.orbit-actions button {
  width: 31px;
  height: 31px;
  background: transparent;
  border: 0;
  color: var(--text);
  display: grid;
  place-items: center;
  border-radius: 7px;
}
.orbit-actions button:hover {
  background: var(--active);
}
.phase-select.lit {
  border-color: var(--phase);
}
.orbit-pager {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 12px;
  color: var(--muted);
  text-align: center;
  font-size: 0.84rem;
  font-weight: 700;
  font-variant-numeric: tabular-nums;
}
.orbit-pager button {
  background: var(--surface);
  color: var(--text);
  border: 1px solid var(--border);
  border-radius: 10px;
  display: grid;
  place-items: center;
  min-width: 44px;
  min-height: 44px;
  cursor: pointer;
}
.orbit-pager button[aria-disabled='true'] {
  color: var(--muted);
  cursor: default;
  opacity: 0.62;
}
.orbit-pager button:not([aria-disabled='true']):hover {
  background: var(--active);
}
.orbit-compact {
  display: none;
}
@media (max-width: 720px) {
  .orbit-actions {
    display: none;
  }
  .orbit-compact {
    display: block;
    text-align: left;
    overflow-wrap: anywhere;
    background: var(--surface);
    color: var(--text);
    border: 1px solid var(--border);
    border-radius: 10px;
    padding: 12px;
  }
  .orbit-compact span {
    color: var(--brand);
    margin-right: 6px;
  }
}
</style>
