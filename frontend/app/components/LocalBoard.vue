<script setup lang="ts">
import { computed, ref } from 'vue'
import { ArrowRight, Columns3, FileCheck2, Inbox, PackageCheck, Search, SquareTerminal } from 'lucide-vue-next'
import { labels, providerName, stamp, type Snapshot } from '../local'
import Button from './ui/button/Button.vue'
const props = defineProps<{ snapshot: Snapshot; lang: 'en' | 'es'; disabled: boolean; author: boolean }>()
const emit = defineEmits<{ visit: [id: string]; create: []; sources: [] }>()
const tr = (en: string, es: string) => (props.lang === 'en' ? en : es)
const label = (id: string) => labels[id]?.[props.lang === 'en' ? 0 : 1] || id.replaceAll('_', ' ')
const search = ref('')
const tickets = computed(() =>
  props.snapshot.tickets.filter((r) =>
    [r.title, r.id, r.path, r.origin?.provider, r.origin?.external, label(r.stage)]
      .join(' ')
      .toLowerCase()
      .includes(search.value.trim().toLowerCase()),
  ),
)
const position = (id: string) => props.snapshot.queue.indexOf(id) + 1
const lanes = computed(() =>
  [
    {
      name: tr('Review', 'Revisión'),
      icon: FileCheck2,
      states: ['intake', 'triage', 'awaiting_review', 'rejected'],
    },
    {
      name: tr('Develop & test', 'Desarrollo y QA'),
      icon: SquareTerminal,
      states: ['queued', 'developing', 'building', 'testing', 'packaging'],
    },
    {
      name: tr('Local release', 'Entrega local'),
      icon: PackageCheck,
      states: ['awaiting_release', 'starting', 'probing', 'live', 'stopping'],
    },
    {
      name: tr('History & stops', 'Historial y pausas'),
      icon: Inbox,
      states: ['interrupted', 'rolled_back', 'failed', 'canceled', 'closure_unconfirmed'],
    },
  ].map((lane) => ({ ...lane, rows: tickets.value.filter((row) => lane.states.includes(row.stage))
    .sort((a, b) => position(a.id) - position(b.id)) })),
)
</script>
<template>
  <section class="lr-screen" data-screen="board">
    <div class="lr-kicker lr-group"><Columns3 :size="15" />Readiness API</div>
    <div class="lr-between">
      <h1 tabindex="-1">{{ tr('Delivery board', 'Tablero de entrega') }}</h1>
      <label class="lr-find"
        ><Search :size="16" /><input
          v-model="search"
          autocomplete="off"
          type="search"
          data-ui="board-search"
          :aria-label="tr('Search tickets', 'Buscar tickets')"
          :placeholder="tr('Search tickets', 'Buscar tickets')"
          maxlength="80"
      /></label>
    </div>
    <p class="lr-lead">
      {{
        tr(
          'Open a ticket to inspect its seven steps. Only verified transitions move a card.',
          'Abre un ticket para ver sus siete pasos. Cada tarjeta avanza según transiciones verificadas.',
        )
      }}
    </p>
    <p v-if="snapshot.active || snapshot.queue.length" class="lr-group" role="status" data-ui="lane">
      <span v-if="snapshot.active">{{ tr('Running', 'En curso') }} · <b>{{ snapshot.active }}</b></span>
      <span class="lr-chip">{{ label('queued') }} · {{ snapshot.queue.length }} / {{ snapshot.queue_limit }}</span>
    </p>
    <div v-if="!snapshot.tickets.length" class="lr-card lr-inset lr-empty-board">
      <Inbox :size="30" />
      <h2>{{ tr('Your first ticket starts here', 'Aquí empieza tu primer ticket') }}</h2>
      <div v-if="author" class="lr-group">
        <Button variant="primary" @click="emit('create')"
          >{{ tr('Create locally', 'Crear en local') }} <ArrowRight :size="15"
        /></Button>
        <Button @click="emit('sources')">{{ tr('Import a test issue', 'Importar ticket de prueba') }}</Button>
      </div>
      <p v-else class="lr-dim">
        {{
          tr(
            'The creator’s first request will appear automatically.',
            'La primera solicitud del creador aparecerá automáticamente.',
          )
        }}
      </p>
    </div>
    <p v-else-if="!tickets.length" role="status">{{ tr('No matching tickets.', 'No hay coincidencias.') }}</p>
    <div v-else class="lr-lanes">
      <section v-for="(lane, index) in lanes" :key="index" :aria-label="lane.name">
        <div class="lr-between">
          <h2 class="lr-group"><component :is="lane.icon" :size="16" />{{ lane.name }}</h2>
          <small>{{ lane.rows.length }}</small>
        </div>
        <button
          v-for="row in lane.rows"
          :key="row.id"
          :disabled="disabled"
          :data-card="row.id"
          class="lr-card"
          @click="emit('visit', row.id)"
        >
          <span class="lr-between"
            ><b class="mono">{{ row.id }}</b
            ><small>r{{ row.revision }}</small></span
          >
          <strong>{{ row.title }}</strong>
          <span class="lr-dim">{{
            row.origin
              ? providerName[row.origin.provider] + ' · ' + row.origin.external
              : tr('Local ticket', 'Ticket local')
          }}</span>
          <span class="lr-between"
            ><b
              :class="{
                'lr-warning': ['rejected', 'failed', 'canceled', 'interrupted', 'closure_unconfirmed'].includes(
                  row.stage,
                ),
                'lr-good': row.stage === 'live',
              }"
              >{{ label(row.stage) }}<template v-if="position(row.id)"> · #{{ position(row.id) }}</template></b
            ><small>{{ stamp(row.updated) }}</small></span
          >
        </button>
        <p v-if="!lane.rows.length" class="lr-dim">{{ tr('No tickets', 'Sin tickets') }}</p>
      </section>
    </div>
  </section>
</template>
