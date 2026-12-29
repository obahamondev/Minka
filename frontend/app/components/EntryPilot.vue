<script setup lang="ts">
import { computed } from 'vue'
import { FileCheck2 } from 'lucide-vue-next'
import PilotLink from './PilotLink.vue'
import DeliveryLoop from '../../pilot/DeliveryLoop.vue'
import history from '../../../internal/portable/history/pilot-42.json'

const props = defineProps<{ lang: 'en' | 'es'; theme: 'light' | 'dark' }>()
const tr = (en: string, es: string) => (props.lang === 'es' ? es : en)
const tokens = computed(() => history.Tokens.toLocaleString(tr('en-US', 'es-PE')))
</script>
<template>
  <section class="entry-pilot" aria-labelledby="public-title">
    <div class="entry-label">
      <FileCheck2 :size="16" aria-hidden="true" />{{ tr('Recorded pilot', 'Piloto registrado') }} ·
      {{ history.Ticket }}
    </div>
    <h1 id="public-title">{{ tr('From a ticket to verified code', 'De un ticket a código verificado') }}</h1>
    <p>
      {{
        tr(
          'Follow a synthetic request through two real model turns, human review and independent checks.',
          'Sigue una solicitud sintética a través de dos turnos reales del modelo, revisión humana y controles independientes.',
        )
      }}
    </p>
    <div class="entry-loop"><DeliveryLoop :lang="lang" /></div>
    <ul class="entry-proof">
      <li>{{ tokens }} tokens</li>
      <li>
        {{ history.Passed }}/{{ history.Criteria.length }} {{ tr('checks passed', 'pruebas aprobadas') }}
      </li>
      <li>{{ tr('No deployment', 'Sin despliegue') }}</li>
    </ul>
    <PilotLink :lang="lang" :theme="theme" />
  </section>
</template>
<style scoped>
.entry-pilot {
  min-width: 0;
  width: 100%;
  --pj-well: var(--input);
  --pj-aura: color-mix(in srgb, var(--brand2) 13%, transparent);
  --pj-paper: var(--surface);
  --pj-line: var(--border);
  --pj-muted: var(--muted);
  --pj-positive: var(--brand);
  --pj-text: var(--text);
  --pj-mono: 'JetBrains Mono Variable', monospace;
}
.entry-label {
  display: flex;
  gap: 8px;
  align-items: center;
  color: var(--brand);
  font: 600 12px/1.4 var(--pj-mono);
  text-transform: uppercase;
  letter-spacing: 0.075em;
}
.entry-pilot h1 {
  font-size: clamp(32px, 3.4vw, 48px);
  max-width: 18ch;
  margin: 12px 0;
  font-weight: 800;
  letter-spacing: -0.045em;
  line-height: 1.1;
  text-wrap: balance;
}
.entry-pilot p {
  font-size: 16px;
  max-width: 56ch;
  margin: 0;
  text-wrap: pretty;
  color: var(--muted);
}
.entry-loop :deep(.weave-art) {
  max-height: 162px;
}
.entry-loop :deep(ol) {
  padding: 6px 4px;
}
.entry-proof {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 5px 13px;
  margin: 13px 0 16px;
  padding: 0;
  list-style: none;
  font:
    600 13px/1.5 'Manrope Variable',
    sans-serif;
  font-variant-numeric: tabular-nums;
}
.entry-proof li + li:before {
  content: '·';
  margin-right: 13px;
  color: var(--muted);
}
.entry-pilot :deep(.pilot-link) {
  border-color: var(--field);
}
.entry-pilot :deep(.pilot-link:hover) {
  border-color: var(--brand);
}
@media (max-width: 859px) {
  .entry-loop,
  .entry-proof {
    display: none;
  }
  .entry-pilot h1 {
    font-size: clamp(21px, 5vw, 27px);
    max-width: none;
    line-height: 1.2;
    margin: 8px 0;
  }
  .entry-pilot p {
    font-size: 14px;
  }
  .entry-pilot :deep(.pilot-link) {
    margin-top: 12px;
    padding: 10px 13px;
  }
}
@media (min-width: 860px) and (max-height: 760px) {
  .entry-pilot h1 {
    font-size: 34px;
    max-width: 21ch;
  }
  .entry-loop :deep(.weave-art) {
    max-height: 136px;
  }
}
</style>
