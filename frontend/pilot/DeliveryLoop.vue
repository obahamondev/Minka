<script setup lang="ts">
import { computed, useId } from 'vue'
// An entry preview and the full-screen review can share one document.
const prefix = useId()
defineProps<{ lang: 'en' | 'es' }>()
const p = (n: number) => {
  const a = (-0.36 + (2 * n) / 7) * Math.PI
  return { x: 336 + 242 * Math.sin(a), y: 101 + 65 * Math.sin(a * 2) }
}
function arc(a: number, b: number) {
  return Array.from({ length: 149 }, (_, i) => {
    const { x, y } = p(a + (i * (b - a)) / 148)
    return (i === 0 ? 'M' : 'L') + x.toFixed(2) + ' ' + y.toFixed(2)
  }).join(' ')
}
// Close the seam underneath node 01. Draw the foreground only over the crossing.
const curve = arc(0, 7) + ' Z'
const front = arc(1, 2)
const names = [
  ['Intake', 'Ingreso'],
  ['Triage', 'Triaje'],
  ['SPEC', 'SPEC'],
  ['Dev', 'Desarrollo'],
  ['QA', 'QA'],
  ['Build', 'Build'],
  ['Deploy', 'Entrega'],
]
const nodes = computed(() =>
  names.map((name, i) => ({ ...p(i), name, n: i + 1, status: i === 6 ? 'out' : i < 2 ? 'brief' : 'proof' })),
)
</script>

<template>
  <div class="weave">
    <svg class="weave-art" viewBox="0 0 672 202" aria-hidden="true" focusable="false">
      <defs>
        <linearGradient :id="prefix + '-ink'" gradientUnits="userSpaceOnUse" x1="94" x2="578" y1="35" y2="52">
          <stop offset="0" stop-color="#0cbcac" />
          <stop offset=".29" stop-color="#41dec7" />
          <stop offset=".54" stop-color="#228ae6" />
          <stop offset=".78" stop-color="#6651eb" />
          <stop offset="1" stop-color="#ad82ff" />
        </linearGradient>
        <path :id="prefix + '-path'" :d="curve" />
        <path :id="prefix + '-bridge'" :d="front" />
      </defs>
      <g fill="none" stroke-linejoin="round">
        <use
          :href="'#' + prefix + '-path'"
          transform="translate(0 8)"
          stroke="#060f22"
          stroke-opacity=".28"
          stroke-width="30"
        />
        <use :href="'#' + prefix + '-path'" transform="translate(0 4)" stroke="#264695" stroke-width="26" />
        <use :href="'#' + prefix + '-path'" :stroke="'url(#' + prefix + '-ink)'" stroke-width="26" />
        <use
          :href="'#' + prefix + '-path'"
          transform="translate(0 -4)"
          stroke="white"
          stroke-opacity=".18"
          stroke-width="13"
        />
        <use
          :href="'#' + prefix + '-path'"
          transform="translate(0 -9)"
          stroke="white"
          stroke-opacity=".5"
          stroke-width="1.6"
        />
        <use
          :href="'#' + prefix + '-bridge'"
          transform="translate(0 6)"
          stroke="#11274c"
          stroke-opacity=".45"
          stroke-width="28"
        />
        <use :href="'#' + prefix + '-bridge'" :stroke="'url(#' + prefix + '-ink)'" stroke-width="26" />
        <use
          :href="'#' + prefix + '-bridge'"
          transform="translate(0 -4)"
          stroke="white"
          stroke-opacity=".2"
          stroke-width="13"
        />
        <use
          :href="'#' + prefix + '-bridge'"
          transform="translate(0 -9)"
          stroke="white"
          stroke-opacity=".5"
          stroke-width="1.6"
        />
      </g>
      <g v-for="s in nodes" :key="s.n" :transform="'translate(' + s.x + ',' + s.y + ')'" :class="s.status">
        <circle r="17" />
        <text y="5" text-anchor="middle">0{{ s.n }}</text>
      </g>
    </svg>
    <ol :aria-label="lang === 'es' ? 'Etapas de entrega' : 'Delivery stages'">
      <li v-for="s in nodes" :key="s.n" :class="s.status">
        <small>0{{ s.n }}</small
        >{{ s.name[lang === 'es' ? 1 : 0] }}
      </li>
    </ol>
  </div>
</template>

<style scoped>
.weave {
  background-color: var(--pj-well);
  background-image:
    radial-gradient(circle at 50% 45%, var(--pj-aura), transparent 69%),
    radial-gradient(var(--pj-line) 0.8px, transparent 0.9px);
  background-size:
    auto,
    17px 17px;
  border-radius: 15px;
  border: 1px solid var(--pj-line);
  overflow: hidden;
  margin: 16px 0 0;
}
.weave-art {
  width: 100%;
  display: block;
  max-height: 205px;
}
.weave circle {
  fill: var(--pj-paper);
  stroke: var(--pj-muted);
  stroke-width: 2.5;
}
.weave .proof circle {
  stroke: var(--pj-positive);
}
.weave .out circle {
  stroke-dasharray: 4 3;
}
.weave text {
  fill: var(--pj-text);
  font: 700 14px var(--pj-mono);
}
.weave ol {
  background: var(--pj-paper);
  list-style: none;
  display: grid;
  grid-template-columns: repeat(7, 1fr);
  border-top: 1px solid var(--pj-line);
  padding: 9px 4px;
  margin: 0;
}
.weave li {
  text-align: center;
  padding: 0 2px;
  font-size: 12px;
  color: var(--pj-muted);
  font-weight: 650;
}
.weave li + li {
  border-left: 1px solid var(--pj-line);
}
.weave li small {
  display: block;
  color: inherit;
  font: 500 10px var(--pj-mono);
}
.weave li.proof {
  color: var(--pj-positive);
}
@media (min-width: 961px) and (max-height: 999px) {
  .weave-art {
    max-height: 184px;
  }
}
@media (min-width: 961px) and (max-height: 795px) {
  .weave {
    margin-top: 10px;
  }
  .weave-art {
    max-height: 148px;
  }
  .weave ol {
    padding: 6px 4px;
  }
}
@media (max-width: 630px) {
  .weave ol {
    display: flex;
    flex-wrap: wrap;
    justify-content: center;
    gap: 6px;
  }
  .weave li + li {
    border: 0;
  }
  .weave li small {
    display: inline;
    margin-right: 4px;
  }
  .weave-art {
    transform: scale(1.1);
    margin-block: 5px;
  }
  .weave text {
    font-size: 18px;
  }
}
</style>
