<script setup lang="ts">
import { labelFor } from '../labels'
import { computed, ref, onBeforeUnmount, watch } from 'vue'
import { issueURL, enc, type Client } from '../api'
import type { Obj } from '../types'
import Button from './ui/button/Button.vue'
import Badge from './ui/badge/Badge.vue'
const props = defineProps<{
  client: Client
  base: string
  lang: 'en' | 'es'
  detail: Obj
  fresh: boolean
  writable: boolean
  actor: string
  privateReader?: boolean
  connection?: Obj
  currentVersion: number
}>()
const emit = defineEmits<{ fail: [e: unknown]; refresh: [] }>()
const wording = (value: unknown) => labelFor(value, props.lang)
const tr = (en: string, es: string) => (props.lang === 'en' ? en : es)
const ticket = computed(() => props.detail.ticket),
  config = computed(() => props.detail.plan.config)
const link = computed(() =>
  issueURL(
    ticket.value.issue?.url,
    config.value.tracker,
    config.value.scope,
    ticket.value.issue?.number,
    ticket.value.issue?.tenant,
  ),
)
const requested = computed(() => ticket.value.admission === 'issue_requested')
const uncertain = computed(() => ['issue_unknown', 'issue_reserved'].includes(ticket.value.admission))
const canAct = computed(
  () =>
    !props.detail.read_only &&
    props.writable &&
    props.actor === ticket.value.creator &&
    ticket.value.scope.revision === 1 &&
    props.currentVersion === ticket.value.policy_version &&
    props.connection?.verified &&
    props.connection.status === 'verified' &&
    (uncertain.value || (requested.value && props.connection.create_configured)),
)
const consent = ref(false),
  pending = ref(false)
let live = true
onBeforeUnmount(() => (live = false))
watch(
  () => [ticket.value.revision_digest, ticket.value.admission, props.connection?.probe_id],
  () => (consent.value = false),
)
async function submit() {
  if (pending.value || !canAct.value || !consent.value || !props.fresh || !live) return
  const publish = requested.value
  pending.value = true
  consent.value = false
  try {
    await props.client.post(
      `${props.base}/tickets/${enc(ticket.value.scope.ticket)}/${publish ? 'publish' : 'sync'}`,
      { revision_digest: ticket.value.revision_digest, publish_issue: publish },
    )
    if (live) emit('refresh')
  } catch (e) {
    if (live) emit('fail', e)
  } finally {
    pending.value = false
  }
}
</script>
<template>
  <section class="stack delivery">
    <div class="section-title">
      <h3>{{ config.tracker }} · {{ config.scope }}</h3>
      <Badge>{{ wording(detail.tracker_sync) }}</Badge>
    </div>
    <template v-if="link">
      <strong v-if="privateReader">GitHub · #{{ ticket.issue.number }}</strong>
      <a v-else :href="link" target="_blank" rel="noopener noreferrer"
        >{{ tr('View verified issue', 'Ver incidencia verificada') }} · {{ ticket.issue.number }}</a
      >
      <p class="muted">
        {{
          ticket.import?.change_id
            ? tr(
                'Local revision approved against a tracker observation. Approval does not modify the issue.',
                'Revisión local aprobada con una observación del tracker. La aprobación no modifica la incidencia.',
              )
            : ticket.import
              ? tr(
                  'Imported from a verified read. No issue was created by this action.',
                  'Importada desde una lectura verificada. La operación no creó una incidencia.',
                )
              : tr(
                  'The link verifies creation. Review tracker sync for newer observations.',
                  'El enlace acredita la creación. Consulta la sincronización para ver cambios posteriores.',
                )
        }}
      </p>
      <p v-if="detail.tracker_change" role="status">
        {{
          tr(
            'A newer change is available. Open Guidance to review a local revision.',
            'Hay un cambio posterior. Abre Guía para revisar una versión local.',
          )
        }}
      </p>
      <p v-else-if="detail.blockers?.includes('tracker_refresh_required')" class="alert warning" role="status">
        {{
          tr(
            'A recorded change still needs review. Verify access and sync this issue in Settings. The current revision stays locked.',
            'Un cambio registrado sigue pendiente de revisión. Verifica el acceso y sincroniza esta incidencia en Configuración. La revisión vigente sigue bloqueada.',
          )
        }}
      </p>
      <section v-if="ticket.import" class="stack provenance" data-testid="import-proof">
        <div class="property-grid">
          <div>
            <small>{{ tr('Issue metadata at import', 'Metadatos de la incidencia al importar') }}</small>
            <strong>{{ wording(ticket.import.state) }} · ID {{ ticket.issue.id }}</strong>
            <span v-if="ticket.import.updated">{{ new Date(ticket.import.updated * 1000).toLocaleString(lang === 'en' ? 'en-US' : 'es-PE') }}</span>
          </div>
          <div>
            <small>{{ tr('Local ticket', 'Ticket local') }} · v{{ ticket.scope.revision }}</small>
            <strong class="mono break">{{ ticket.scope.ticket }}</strong>
            <span>{{ tr('Local criteria', 'Criterios locales') }} · {{ ticket.draft.criteria.length }}</span>
          </div>
        </div>
        <p>{{ tr(
          'The title, context, requirements and criteria belong to this local revision. The issue description stays out of Minka.',
          'El título, contexto, requisitos y criterios pertenecen a esta revisión local. La descripción de la incidencia queda fuera de Minka.',
        ) }}</p>
        <details>
          <summary>{{ tr('Compare import receipt', 'Cotejar comprobante de importación') }}</summary>
          <dl>
            <dt>{{ tr('Import reference', 'Referencia de importación') }}</dt>
            <dd class="mono" data-testid="import-reference">{{ ticket.import_reference }}</dd>
            <dt>{{ tr('Issue snapshot', 'Observación de la incidencia') }}</dt>
            <dd class="mono">{{ ticket.import.observed_revision }}</dd>
            <dt>{{ tr('Local revision', 'Revisión local') }}</dt>
            <dd class="mono">{{ ticket.revision_digest }}</dd>
          </dl>
          <small v-if="privateReader">{{ tr(
            'Match the first reference to Import in Terminal after closing the reader. It links this snapshot to your local revision.',
            'Al cerrar el lector, coteja la primera referencia con Importación en Terminal. Vincula esta observación a tu revisión local.',
          ) }}</small>
        </details>
      </section>
    </template>
    <template v-else-if="uncertain || requested">
      <p>
        {{
          requested
            ? tr(
                'Recorded for delivery. The one-time send has not been reserved.',
                'Entrega registrada. Todavía no se ha reservado el envío único.',
              )
            : tr(
                'Receipt pending. Check the original issue without sending again.',
                'Recibo pendiente. Consulta la incidencia original sin repetir el envío.',
              )
        }}
      </p>
      <template v-if="canAct">
        <p v-if="requested" class="mono break">{{ ticket.revision_digest }}</p>
        <label class="checkbox"
          ><input type="checkbox" :disabled="pending || !fresh" v-model="consent" />{{
            requested
              ? tr(
                  'I reviewed the ticket and authorize publication on this tracker.',
                  'Revisé el ticket y autorizo su publicación en este gestor.',
                )
              : tr('Read the tracker to reconcile this delivery.', 'Leer el gestor para conciliar esta entrega.')
          }}</label
        >
        <Button :disabled="!consent || pending || !fresh" @click="submit">{{
          requested ? tr('Publish this issue', 'Publicar esta incidencia') : tr('Check receipt', 'Comprobar recibo')
        }}</Button>
      </template>
      <span v-else class="muted">{{
        tr(
          'The creator must verify access in Settings under the pinned policy.',
          'El creador debe verificar su acceso en Configuración con la política fijada.',
        )
      }}</span>
    </template>
  </section>
</template>
<style scoped>
.delivery {
  margin: 1rem 0;
  border: 1px solid var(--border);
  border-radius: 12px;
  padding: 0.9rem;
  overflow-wrap: anywhere;
}
.delivery p {
  margin: 0;
}
.provenance {
  border-top: 1px solid var(--border);
  padding-top: 0.85rem;
  min-width: 0;
}
.provenance summary {
  cursor: pointer;
  font-weight: 600;
}
.provenance dd {
  margin: 0.2rem 0 0.8rem;
  font-size: 0.8rem;
  user-select: all;
  overflow-wrap: anywhere;
}
</style>
