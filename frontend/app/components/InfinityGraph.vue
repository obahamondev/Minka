<script setup lang="ts">
import { computed, ref, watch, onBeforeUnmount, onMounted } from 'vue'
import { Minus, Plus, Maximize2 } from 'lucide-vue-next'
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
const first = computed(() => current.value?.tickets[0])
const caption = computed(() => {
  const label = first.value?.title || current.value?.label || ''
  const letters = Array.from(label)
  return letters.length > 29 ? letters.slice(0, 28).join('') + '…' : label
})
const zoom = ref(1),
  cx = ref(width / 2),
  cy = ref(height / 2)
const clamp = (x: number, lo: number, hi: number) => Math.max(lo, Math.min(hi, x))
const frame = computed<Frame>(() => {
  const w = width / zoom.value,
    h = height / zoom.value
  return { x: clamp(cx.value - w / 2, 0, width - w), y: clamp(cy.value - h / 2, 0, height - h), w, h }
})
const anchor = computed(() => {
  const f = frame.value
  const x = clamp(current.value?.node.x || width / 2, f.x + 155 / zoom.value, f.x + f.w - 155 / zoom.value)
  return { x, y: f.y + 9 / zoom.value }
})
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
function openNode() {
  if (first.value) emit('inspect', first.value)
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
        <path
          v-if="current"
          class="lead"
          :class="`phase-${current.i}`"
          :d="`M${current.node.x} ${current.node.y} V${anchor.y + 77 / zoom} L${anchor.x} ${anchor.y + 59 / zoom}`"
        />
        <g
          v-for="g in groups"
          :key="'point' + g.stage"
          role="button"
          :aria-label="`${g.label} · ${g.tickets.length} tickets`"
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
          <text dominant-baseline="central" text-anchor="middle">{{ String(g.i + 1).padStart(2, '0') }}</text>
        </g>
        <g
          v-if="current"
          class="orbit-card"
          role="button"
          tabindex="0"
          :aria-label="first ? tr('Open ticket ', 'Abrir ticket ') + first.title : current.label"
          :transform="`translate(${anchor.x} ${anchor.y}) scale(${1 / zoom})`"
          :class="`phase-${current.i}`"
          @click="openNode"
          @keydown.enter.prevent="openNode"
          @keydown.space.prevent="openNode"
        >
          <title>{{ first?.title || current.label }}</title>
          <rect x="-146" y="0" width="292" height="60" rx="14" />
          <circle r="5" cx="-126" cy="19" />
          <text x="-113" y="23" class="orbit-code">
            {{
              first ? first.ticket.slice(0, 12) + ' · r' + first.revision : tr('No tickets', 'Sin tickets')
            }}
          </text>
          <text x="-129" y="46" class="orbit-label">{{ caption }}</text>
          <text x="130" y="23" text-anchor="end" class="orbit-code">
            {{ current.tickets.length > 1 ? '+' + (current.tickets.length - 1) : '↗' }}
          </text>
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
    <button v-if="first" class="orbit-compact" @click="openNode">
      <span class="mono">{{ first.ticket.slice(0, 9) }}</span> {{ first.title }}
    </button>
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
