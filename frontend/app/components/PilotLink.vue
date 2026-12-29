<script setup lang="ts">
import { shallowRef, ref, nextTick, type Component } from 'vue'
import { ArrowUpRight, FileCheck2 } from 'lucide-vue-next'
const props = defineProps<{ lang: 'en' | 'es'; theme: 'light' | 'dark' }>()
const host = ref<HTMLDialogElement>()
const loaded = shallowRef<Component>()
const failed = ref(false)
const showing = ref(false)
const trigger = ref<HTMLButtonElement>()
const tr = (en: string, es: string) => (props.lang === 'es' ? es : en)
async function open() {
  failed.value = false
  showing.value = true
  host.value?.showModal()
  try {
    loaded.value = (await import('../../pilot/PilotJourney.vue')).default
    await nextTick()
    if (host.value?.open) host.value.querySelector<HTMLButtonElement>('[data-pilot-close]')?.focus()
  } catch {
    failed.value = true
  }
}
function dismiss() {
  showing.value = false
  trigger.value?.focus({ preventScroll: true })
}
</script>
<template>
  <button class="pilot-link" data-open-pilot ref="trigger" type="button" aria-haspopup="dialog" @click="open">
    <FileCheck2 :size="20" /><span
      ><b>{{ tr('Explore PILOT-42', 'Explorar PILOT-42') }}</b>
      <small>{{ tr('Recorded execution · 90 s', 'Ejecución registrada · 90 s') }}</small></span
    ><ArrowUpRight :size="17" />
  </button>
  <Teleport to="body">
    <dialog
      class="pilot-dialog"
      ref="host"
      :aria-label="tr('PILOT-42 · Recorded execution', 'PILOT-42 · Ejecución registrada')"
      @close="dismiss"
    >
      <component
        v-if="loaded && showing"
        :is="loaded"
        :language="lang"
        :palette="theme"
        modal
        @close="host?.close()"
      />
      <div v-else-if="showing" class="pilot-load">
        <p role="status">
          {{
            failed
              ? tr(
                  'Evidence unavailable. Close and try again.',
                  'Evidencia no disponible. Cierra y vuelve a intentar.',
                )
              : tr('Opening the recorded pilot…', 'Abriendo el piloto registrado…')
          }}
        </p>
        <button class="button button-outline" type="button" @click="host?.close()">
          {{ tr('Close', 'Cerrar') }}
        </button>
      </div>
    </dialog>
  </Teleport>
</template>
<style scoped>
.pilot-link {
  color: var(--text);
  background: var(--surface);
  display: flex;
  align-items: center;
  justify-content: flex-start;
  gap: 12px;
  padding: 13px 15px;
  max-width: 100%;
  width: 100%;
  text-align: left;
  border: 1px solid var(--border);
  border-radius: 14px;
  line-height: 1.4;
}
.pilot-link:focus-visible,
.pilot-link:hover {
  border-color: var(--brand);
  background: var(--active);
}
.pilot-link svg:first-child {
  color: var(--brand);
}
.pilot-link svg:last-child {
  margin-left: auto;
  color: var(--muted);
}
.pilot-link small {
  display: block;
  font-size: 12px;
}
.pilot-dialog {
  background: var(--bg);
  color: var(--text);
  padding: 0;
  width: 100%;
  max-width: 100%;
  height: 100%;
  border: none;
  margin: 0;
  max-height: 100%;
  overscroll-behavior: contain;
}
.pilot-dialog::backdrop {
  background: var(--bg);
}
.pilot-load {
  margin: 12vh auto;
  max-width: 460px;
  text-align: center;
}
:global(body:has(.pilot-dialog[open])) {
  overflow: hidden;
}
</style>
