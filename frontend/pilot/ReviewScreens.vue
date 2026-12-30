<script setup lang="ts">
import { computed, onMounted, onBeforeUnmount, ref, watch } from 'vue'
import { ArrowLeft, ArrowRight, ArrowUpRight, Expand, X } from 'lucide-vue-next'
import type { ConsoleRecord } from './record'

const props = defineProps<{
  proof: ConsoleRecord
  slide: string
  language: 'en' | 'es'
  back: () => void
}>()
const tr = (en: string, es: string) => (props.language === 'en' ? en : es)
const { slides, statuses, events, run } = props.proof
const index = computed(() =>
  Math.max(
    0,
    slides.findIndex((s) => s.slug === props.slide),
  ),
)
const item = computed(() => slides[index.value]!)
const label = computed(() => item.value[props.language])
const source = computed(() => 'data:image/png;base64,' + item.value.image)
const heading = ref<HTMLHeadingElement>()
const zoom = ref<HTMLDialogElement>()
const facts = computed(() => [
  [tr('Creator self-approval', 'Autoaprobación del creador'), 'HTTP ' + props.proof.creatorDecision],
  [tr('Reviewer submissions', 'Envíos del revisor'), props.proof.posts + ' POST'],
  [tr('Request → decision', 'Solicitud → decisión'), '#' + events[0] + ' → #' + events[1]],
  [
    tr('Other project · state / events / metrics', 'Otro proyecto · estado, eventos y métricas'),
    statuses.slice(0, 3).join(' / '),
  ],
  [tr('After access revocation', 'Tras revocar el acceso'), 'HTTP ' + statuses[3]],
])
function move(i: number) {
  if (i < 0 || i >= slides.length) props.back()
  else location.hash = '#console/' + slides[i]!.slug
}
function key(e: KeyboardEvent) {
  if (zoom.value?.open || e.defaultPrevented || e.ctrlKey || e.altKey || e.metaKey || e.shiftKey) return
  if (!['ArrowLeft', 'ArrowRight', 'Escape'].includes(e.key)) return
  e.preventDefault()
  if (e.key === 'Escape') props.back()
  else move(index.value + (e.key === 'ArrowLeft' ? -1 : 1))
}
function enter() {
  zoom.value?.close()
  heading.value?.focus({ preventScroll: true })
  window.scrollTo(0, 0)
}
onMounted(() => {
  enter()
  window.addEventListener('keydown', key)
})
watch(index, enter, { flush: 'post' })
onBeforeUnmount(() => window.removeEventListener('keydown', key))
</script>
<template>
  <main class="screens" data-console-record :data-current="item.slug">
    <header>
      <span class="tag">{{ tr('Separate run', 'Ejecución aparte') }}</span>
      <strong>{{
        tr('Recorded console · Synthetic tickets', 'Consola grabada · Tickets sintéticos')
      }}</strong>
      <span class="summary"
        >{{ proof.checks }} {{ tr('browser checks', 'controles de navegador') }} ·
        {{ tr('0 model turns · 0 deployments', '0 turnos de modelo · 0 despliegues') }}</span
      >
    </header>
    <nav :aria-label="tr('Captured screens', 'Capturas de consola')">
      <button
        v-for="(s, i) in slides"
        :key="s.slug"
        type="button"
        :data-screen="s.slug"
        :aria-current="index === i ? 'step' : undefined"
        @click="move(i)"
      >
        <span>0{{ i + 1 }}</span> {{ s[language][0] }}
      </button>
    </nav>
    <div class="layout">
      <article>
        <div class="kicker">
          {{ tr('Browser evidence', 'Evidencia en Chrome') }} · {{ index + 1 }} / {{ slides.length }}
        </div>
        <h1 ref="heading" tabindex="-1">{{ label[1] }}</h1>
        <p>{{ label[2] }}</p>
        <div class="controls">
          <button @click="move(index - 1)" type="button" data-review-prev>
            <ArrowLeft :size="16" /> {{ index === 0 ? 'PILOT-42' : tr('Back', 'Atrás') }}
          </button>
          <button @click="move(index + 1)" type="button" data-review-next>
            {{ index === slides.length - 1 ? 'PILOT-42' : tr('Next', 'Siguiente') }} <ArrowRight :size="16" />
          </button>
        </div>
        <section :class="{ highlight: item.slug === 'recorded' }">
          <h2>{{ tr('Recovery & access checks', 'Recuperación y accesos') }}</h2>
          <dl>
            <div v-for="[key, value] in facts" :key="key">
              <dt>{{ key }}</dt>
              <dd>{{ value }}</dd>
            </div>
          </dl>
        </section>
      </article>
      <figure>
        <button
          type="button"
          class="preview"
          data-zoom
          @click="zoom?.showModal()"
          :aria-label="tr('Enlarge screenshot', 'Ampliar captura') + ' · ' + label[1]"
        >
          <img :key="item.slug" :src="source" :alt="label[1]" />
        </button>
        <figcaption>
          <button type="button" @click="zoom?.showModal()">
            <Expand :size="15" /> {{ tr('Enlarge', 'Ampliar') }}
          </button>
          <span>{{
            tr('Original Chrome capture · ← → to navigate', 'Captura original de Chrome · ← → para navegar')
          }}</span>
        </figcaption>
      </figure>
    </div>
    <footer>
      <span>{{
        tr(
          'The pilot receipt and these console checks are separate.',
          'El recibo del piloto y estas pruebas de consola son independientes.',
        )
      }}</span>
      <a
        v-if="run"
        target="_blank"
        rel="noopener noreferrer"
        :href="'https://github.com/obahamondev/Minka/actions/runs/' + run[0] + '/attempts/' + run[1]"
      >
        Actions {{ run[0] }} · {{ proof.revision?.slice(0, 12) }} <ArrowUpRight :size="14" />
      </a>
      <span v-else
        >{{ tr('Local run', 'Prueba local') }} ·
        {{ proof.revision?.slice(0, 12) || tr('Working tree', 'Cambios locales') }}</span
      >
    </footer>
    <dialog ref="zoom" :aria-label="label[1]">
      <div class="zoom-head">
        <strong>{{ label[1] }}</strong>
        <button type="button" @click="zoom?.close()" autofocus>
          <X :size="16" />{{ tr('Close', 'Cerrar') }}
        </button>
      </div>
      <div class="full" tabindex="0" role="region" :aria-label="tr('Original image', 'Imagen original')">
        <img :src="source" :alt="label[1]" />
      </div>
    </dialog>
  </main>
</template>
<style scoped>
.screens,
.screens * {
  box-sizing: border-box;
}
.screens {
  width: min(1440px, 94%);
  margin: 0 auto;
  padding: 20px 0 32px;
  font-size: 15px;
  --line: 1px solid var(--pj-line);
}
header,
nav,
.controls,
figcaption,
footer,
button,
a,
.zoom-head {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
}
header {
  font-size: 16px;
}
.tag,
.kicker,
dd,
nav span {
  font: 500 12px/1.55 var(--pj-mono);
}
.tag,
.kicker {
  color: var(--pj-brand);
}
.tag {
  padding: 5px 10px;
  border-radius: 8px;
  background: var(--pj-tint);
}
.summary {
  margin-left: auto;
  color: var(--pj-muted);
  font-size: 14px;
}
button,
a {
  color: inherit;
  background: none;
  padding: 8px 12px;
  border: var(--line);
  border-radius: 9px;
  line-height: 1.3;
  font-family: inherit;
  font-weight: 700;
  font-size: 14px;
  min-height: 42px;
  cursor: pointer;
  justify-content: center;
}
button:focus-visible,
a:focus-visible,
.full:focus-visible {
  outline: 3px solid var(--pj-link);
  outline-offset: 2px;
}
button:hover,
a:hover {
  border-color: var(--pj-brand);
  color: var(--pj-brand);
}
nav {
  margin: 18px 0;
  gap: 6px;
}
nav button {
  flex: 1 1 auto;
  gap: 6px;
  background: var(--pj-paper);
}
nav span {
  color: var(--pj-muted);
}
nav button[aria-current] {
  border-color: var(--pj-brand);
  background: var(--pj-tint);
  color: var(--pj-brand);
}
.layout {
  display: grid;
  grid-template-columns: clamp(276px, 24%, 350px) minmax(0, 1fr);
  align-items: start;
  gap: 24px;
}
article {
  padding: 6px 0 0;
}
h1,
h2,
p,
figure,
dl,
dd {
  margin: 0;
}
h1 {
  font-size: clamp(22px, 1.9vw, 29px);
  line-height: 1.2;
  letter-spacing: -0.025em;
  margin: 10px 0;
}
h1:focus {
  outline: none;
}
p {
  color: var(--pj-soft);
  line-height: 1.62;
}
.controls {
  margin: 18px 0;
  gap: 8px;
}
.controls button {
  flex: 1;
  flex-wrap: nowrap;
  white-space: nowrap;
}
.controls button:last-child {
  background: var(--pj-brand);
  color: var(--pj-bg);
}
section {
  border: var(--line);
  background: var(--pj-paper);
  border-radius: 14px;
  padding: 15px;
}
section.highlight {
  border-color: var(--pj-brand);
}
h2 {
  font-size: 14px;
  line-height: 1.35;
  margin-bottom: 6px;
}
dl div {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  padding-top: 7px;
  gap: 3px 8px;
}
dt,
figcaption,
footer {
  font-size: 13px;
  color: var(--pj-muted);
}
dd {
  color: var(--pj-brand);
  white-space: nowrap;
}
.preview {
  display: block;
  width: 100%;
  padding: 0;
  overflow: hidden;
  cursor: zoom-in;
  border-radius: 12px;
  background: var(--pj-well);
}
img {
  display: block;
}
.preview img {
  width: 100%;
  height: auto;
  max-height: calc(100dvh - 248px);
  min-height: 280px;
  object-fit: contain;
}
figcaption,
footer,
.zoom-head {
  justify-content: space-between;
  gap: 6px;
}
figcaption {
  margin-top: 8px;
}
figcaption button {
  font-size: 13px;
  border-color: transparent;
  color: var(--pj-link);
}
footer {
  margin-top: 16px;
  border-top: var(--line);
  padding-top: 9px;
}
a {
  color: var(--pj-link);
  font-size: 13px;
  border-color: transparent;
  text-decoration: none;
}
dialog {
  width: max-content;
  max-width: 97vw;
  padding: 0;
  color: inherit;
  background: var(--pj-paper);
  border: var(--line);
  border-radius: 12px;
}
dialog::backdrop {
  background: rgb(3 8 20/0.91);
}
.zoom-head {
  padding: 7px 14px;
  flex-wrap: nowrap;
}
.full {
  overflow: auto;
  max-height: 78dvh;
  max-width: 96vw;
}
.full img {
  max-width: none;
}
@media (max-width: 920px) {
  .summary {
    margin-left: 0;
  }
  .layout {
    grid-template-columns: 1fr;
    gap: 0;
  }
  article {
    display: contents;
  }
  .kicker {
    margin-top: 6px;
  }
  section {
    order: 2;
    margin-top: 8px;
  }
  .preview img {
    min-height: 0;
    max-height: none;
  }
  nav {
    margin: 12px 0;
    display: grid;
    grid-template-columns: repeat(4, 1fr);
  }
  nav button {
    padding: 6px;
    font-size: 13px;
  }
}
@media (max-width: 560px) {
  .screens {
    width: 92%;
    padding-top: 14px;
  }
  header {
    gap: 5px;
    font-size: 15px;
  }
  .summary {
    font-size: 12px;
  }
  nav {
    grid-template-columns: repeat(3, 1fr);
    gap: 4px;
  }
  nav button {
    padding: 4px;
    font-size: 12px;
  }
  nav span {
    display: none;
  }
  h1 {
    font-size: 22px;
  }
  .controls {
    margin: 12px 0;
  }
  .zoom-head {
    font-size: 13px;
  }
}
</style>
