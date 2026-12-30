<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import {
  ArrowRight,
  Box,
  Check,
  Cloud,
  Container,
  Download,
  FileCheck2,
  GitCommitHorizontal,
  KeyRound,
  Laptop,
  LockKeyhole,
  ShieldCheck,
} from 'lucide-vue-next'
import { short, providerName, type Entry } from '../local'
import { checkReceipt } from '../localReceipt'
import '../assets/local-delivery.css'

const props = defineProps<{ entry: Entry; lang: 'en' | 'es'; download: (name: string) => string }>()
const tr = (en: string, es: string) => (props.lang === 'es' ? es : en)
const t = computed(() => props.entry.ticket)
const p = computed(() => props.entry.delivery)
const arm = computed(() => t.value.validation_image)
const ci = computed(() => p.value?.matched_check)
const aws = ref(false)
const trace = ref<'ready' | 'checking' | 'failed' | 'verified'>('ready')
const digest = ref('')
let checking: AbortController | undefined
function resetCheck() {
  checking?.abort()
  checking = undefined
  trace.value = 'ready'
  digest.value = ''
}
watch(() => props.entry.subject, resetCheck)
onBeforeUnmount(resetCheck)
async function verifyTrace() {
  resetCheck()
  const pending = new AbortController()
  checking = pending
  trace.value = 'checking'
  const until = setTimeout(() => pending.abort(), 12000)
  try {
    const value = await checkReceipt(props.entry, props.download('evidence.json'), pending.signal)
    if (checking !== pending) return
    if (pending.signal.aborted) throw Error('timeout')
    digest.value = value
    trace.value = 'verified'
  } catch {
    if (checking === pending) trace.value = 'failed'
  } finally {
    clearTimeout(until)
  }
}
const cloudBlocks = computed<Record<string, string>>(() => ({
  aws_identity: tr('Dedicated identity', 'Identidad dedicada'),
  private_network: tr('Private network', 'Red privada'),
  approved_total: tr('Cost ceiling', 'Límite de costo'),
  ecr_publication: tr('Verified ECR digest', 'Digest verificado en ECR'),
  account_diff: tr('Account change set', 'Cambios en cuenta'),
  release_decision: tr('Release approval', 'Aprobación de entrega'),
  previous_healthy_digest: tr('Rollback target', 'Destino de reversión'),
  service_image: tr('Service image', 'Imagen de servicio'),
}))
const endState = computed(() => {
  if (t.value.launch.closed && t.value.problem) return tr('Stopped · inspect', 'Cerrado · revisar')
  if (t.value.launch.closed) return tr('Closed', 'Cerrado')
  if (t.value.stage === 'live') return tr('Healthy', 'Saludable')
  if (t.value.stage === 'closure_unconfirmed') return tr('Check port', 'Verificar puerto')
  return tr('Pending', 'Pendiente')
})
const cost = computed(() => p.value?.estimate.compute_usd.replace(/0+$/, ''))
const request = computed(() => t.value.design.origin)
const path = computed(() => [
  {
    label: tr('Request', 'Solicitud'),
    icon: FileCheck2,
    ref: request.value ? providerName[request.value.provider] + ' · ' + request.value.external : t.value.id,
  },
  {
    label: tr('Approval', 'Aprobación'),
    icon: KeyRound,
    ref: t.value.approval ? short(t.value.design.manifest) : '',
  },
  { label: 'Git', icon: GitCommitHorizontal, ref: t.value.candidate ? short(t.value.candidate.Head) : '' },
  { label: tr('Package', 'Paquete'), icon: Box, ref: t.value.package ? short(t.value.package) : '' },
])
</script>

<template>
  <section class="lr-delivery" :data-scan="p?.image_state || 'other_revision'">
    <div class="lr-pills">
      <button type="button" data-ui="delivery-local" :aria-pressed="!aws" @click="aws = false">
        <Laptop :size="14" />{{ tr('Local evidence', 'Evidencia local') }}
      </button>
      <button type="button" data-ui="delivery-aws" :aria-pressed="aws" @click="aws = true">
        <Cloud :size="14" />{{ tr('AWS plan', 'Plan AWS') }}
      </button>
    </div>
    <template v-if="!aws">
      <ol class="lr-trace" :aria-label="tr('Delivery trace', 'Trazabilidad')">
        <li v-for="piece in path" :key="piece.label" :class="{ traced: piece.ref }">
          <component :is="piece.icon" :size="18" aria-hidden="true" /><span>{{ piece.label }}</span
          ><b class="mono">{{ piece.ref || '—' }}</b>
        </li>
      </ol>
      <div class="lr-package">
        <span class="lr-symbol"><Laptop :size="21" /></span>
        <div>
          <h2>{{ tr('Local service', 'Servicio local') }}</h2>
          <p class="lr-dim">{{ tr('One private port · 180 s maximum', 'Un puerto privado · máximo 180 s') }}</p>
        </div>
        <span
          class="lr-chip"
          data-ui="delivery-health"
          :class="{ good: (t.launch.closed && !t.problem) || t.stage === 'live' }"
          >{{ endState }}</span
        >
        <div class="lr-span">
          <div v-if="t.launch.checks?.length" class="lr-group">
            <span v-for="c in t.launch.checks" :key="c.request" class="lr-chip mono"
              ><Check :size="13" class="lr-good" />{{ c.request }} <b>{{ c.status }}</b></span
            >
          </div>
          <p v-else-if="t.launch.closed || t.problem" class="lr-warning">
            {{
              tr(
                'The full HTTP check is missing. Inspect activity before another attempt.',
                'Falta la prueba HTTP completa. Revisa la actividad antes de volver a intentar.',
              )
            }}
          </p>
          <p v-else class="lr-dim">
            {{
              tr(
                'The local release gate checks the approved package and rebuilds the executable before launch.',
                'La entrega local comprueba el paquete aprobado y recompila el ejecutable antes de arrancar.',
              )
            }}
          </p>
          <div
            v-if="
              entry.current &&
              p &&
              arm &&
              t.stage === 'rolled_back' &&
              t.launch.closed &&
              !t.problem &&
              t.launch.checks?.length === 3
            "
            class="lr-check-trace"
          >
            <button
              type="button"
              class="lr-link"
              data-ui="trace-check"
              :disabled="trace === 'checking'"
              @click="verifyTrace"
            >
              <ShieldCheck :size="16" aria-hidden="true" />
              {{
                trace === 'checking'
                  ? tr('Checking receipt…', 'Verificando recibo…')
                  : trace === 'verified'
                    ? tr('Check again', 'Volver a verificar')
                    : tr('Verify receipt', 'Verificar recibo')
              }}
            </button>
            <div role="status" aria-live="polite" aria-atomic="true">
              <p v-if="trace === 'failed'" class="lr-warning" data-ui="trace-failed">
                {{
                  tr(
                    'Verification failed. Check the current version and connection before sharing.',
                    'Falló la verificación. Comprueba la versión actual y la conexión antes de compartir.',
                  )
                }}
              </p>
              <template v-if="trace === 'verified'">
                <b class="lr-good">{{ tr('Local receipt matches', 'Recibo local verificado') }}</b>
                <p>
                  {{ t.id }} · r{{ t.revision }} · {{ entry.events.length }} {{ tr('events', 'eventos') }} ·
                  {{ tr('2 approvals', '2 aprobaciones') }} · QA 3/3 · {{ tr('Port closed', 'Puerto cerrado') }}
                </p>
                <p class="lr-dim">
                  {{
                    tr(
                      'Compare this SHA-256 with the downloaded event log. This checks local data only.',
                      'Compara este SHA-256 con el registro descargado. Solo se comprueban datos locales.',
                    )
                  }}
                </p>
                <code class="mono" data-ui="trace-digest">{{ digest }}</code>
              </template>
            </div>
          </div>
          <details v-if="t.package" class="lr-proof">
            <summary>{{ tr('Inspect exact inputs', 'Inspeccionar las entradas') }}</summary>
            <p v-if="request">
              {{ providerName[request.provider] }} · {{ tr('synthetic', 'sintético') }} · r{{ request.serial }}
            </p>
            <code v-if="request">{{ request.content }}</code>
            <p>SPEC · r{{ t.revision }}</p>
            <code>{{ t.design.manifest }}</code>
            <p>Git</p>
            <code>{{ t.candidate?.Head }}</code>
            <p>QA</p>
            <code>{{ t.design.test_hash }}</code>
            <p v-if="arm">{{ tr('QA image', 'Imagen de QA') }} · OCI</p>
            <code v-if="arm">{{ arm.manifest }}</code>
            <p>package.zip</p>
            <code>{{ t.package }}</code>
            <p v-if="t.release">{{ tr('Launch decision', 'Decisión de inicio') }}</p>
            <code v-if="t.release">{{ t.release.subject }}</code>
          </details>
        </div>
      </div>
      <div class="lr-package">
        <span class="lr-symbol arm"><Container :size="21" /></span>
        <div>
          <h2>{{ tr('QA container', 'Contenedor de QA') }}</h2>
          <p class="lr-dim">Linux · ARM64 · {{ tr('Tests only', 'Solo pruebas') }}</p>
        </div>
        <a
          v-if="arm"
          :href="download('validation.oci.tar')"
          download="validation.oci.tar"
          data-artifact="validation.oci.tar"
          class="lr-link"
          ><Download :size="15" /><span class="sr-only"
            >{{ tr('Download QA image', 'Descargar imagen de QA') }} </span
          >OCI · {{ (arm.bytes / 1048576).toFixed(1) }} MiB</a
        >
        <span v-else class="lr-chip">{{ tr('Pending', 'Pendiente') }}</span>
        <section class="lr-span">
          <div v-if="arm" class="lr-group mono">
            <span class="lr-chip">{{ arm.platform }}</span
            ><span>{{ short(arm.manifest) }}</span
            ><small>{{ arm.compile.DurationMS }} ms</small>
          </div>
          <div v-if="ci && p" class="lr-matched" data-ui="ci-match">
            <div class="lr-group">
              <ShieldCheck :size="17" /><b>{{ tr('Matches archived CI', 'Coincide con CI archivada') }}</b>
            </div>
            <p>
              Docker · {{ ci.checks }}/3 · Trivy {{ ci.scan.trivy }} · {{ ci.scan.high_or_critical }}
              {{ tr('high or critical', 'altos o críticos') }} · {{ ci.scan.secrets }}
              {{ tr('secrets', 'secretos') }}
            </p>
            <small
              >{{ ci.rebuilds }} {{ tr('identical builds', 'compilaciones idénticas') }} · GitHub Actions #{{
                p.run
              }}
              · {{ ci.scan.db_updated.slice(0, 10) }}</small
            >
          </div>
          <p v-else class="lr-dim" data-ui="no-ci-match">
            {{
              !arm
                ? tr(
                    'The image is built offline after the three independent checks.',
                    'La imagen se construye sin red tras las tres pruebas independientes.',
                  )
                : p?.image_state === 'different_artifact'
                  ? tr(
                      'This image differs from the archived run. Scan and execution are unverified.',
                      'La imagen difiere de la ejecución archivada. Su análisis y ejecución están pendientes.',
                    )
                  : tr(
                      'Built offline. No matching scan or container run is attached.',
                      'Compilada sin red. Faltan el análisis y la ejecución de esta imagen.',
                    )
            }}
          </p>
          <details v-if="arm" class="lr-proof">
            <summary>{{ tr('Image digests and provenance', 'Digests y procedencia') }}</summary>
            <p>OCI manifest</p>
            <code data-ui="oci-digest">{{ arm.manifest }}</code>
            <p>validation.oci.tar</p>
            <code>{{ arm.archive }}</code>
            <p>Config</p>
            <code>{{ arm.config }}</code>
            <p>/verify</p>
            <code>{{ arm.executable }}</code>
            <template v-if="ci"
              ><p>SBOM · CycloneDX</p>
              <code>sha256:{{ ci.sbom_sha256 }}</code>
              <p>{{ tr('Other findings', 'Otros hallazgos') }} · {{ ci.scan.other_findings }}</p>
              <p>GitHub Actions · {{ p?.image_job }}</p>
              <code>{{ p?.ci_source }}</code>
              <p>{{ tr('Offline receipt', 'Recibo archivado') }}</p>
              <code>{{ p?.ci_proof }}</code></template
            >
          </details>
        </section>
      </div>
      <button class="lr-link" @click="aws = true">
        {{ tr('Review cloud restrictions', 'Ver restricciones de la nube') }} <ArrowRight :size="15" />
      </button>
    </template>
    <template v-else-if="p">
      <div class="lr-between">
        <h2>Amazon ECS · Fargate</h2>
        <span class="lr-chip lr-warning" data-ui="aws-blocked"
          ><LockKeyhole :size="13" />{{ tr('Apply blocked', 'Aplicación bloqueada') }}</span
        >
      </div>
      <p class="lr-dim">
        {{
          tr(
            'Offline design. The QA image exits after three checks. A live service needs a different image and an independent release decision.',
            'Diseño sin conexión. La imagen de QA termina tras tres pruebas. Un servicio requiere otra imagen y su propia aprobación de entrega.',
          )
        }}
      </p>
      <div class="lr-cloud-map" role="group" aria-label="AWS">
        <span
          ><Container :size="19" />OCI<small>{{ arm ? 'ARM64' : tr('Pending', 'Pendiente') }}</small></span
        >
        <ArrowRight :size="15" /><span
          ><Box :size="19" />ECR<small>{{ tr('Not pushed', 'Sin publicar') }}</small></span
        >
        <ArrowRight :size="15" /><span
          ><FileCheck2 :size="19" />CDK<small>{{
            p.template_job ? tr('CI archive', 'CI archivada') : tr('Plan', 'Plan')
          }}</small></span
        >
        <ArrowRight :size="15" /><span
          ><Cloud :size="19" />ECS<small>{{ tr('Off', 'Inactivo') }}</small></span
        >
      </div>
      <div class="lr-quote">
        <div>
          <small>{{ tr('Compute example', 'Ejemplo de cómputo') }}</small
          ><b class="mono" data-ui="example-cost">~ ${{ cost }}</b>
        </div>
        <div>
          <small>{{ tr('Approved budget', 'Presupuesto autorizado') }}</small
          ><b class="mono">${{ p.cloud_budget_usd }}</b>
        </div>
        <div>
          <small>{{ tr('Actual bill', 'Costo real') }}</small
          ><b>{{ tr('Unknown', 'Sin medir') }}</b>
        </div>
      </div>
      <details class="lr-proof">
        <summary>{{ p.estimate.region }} · 0.25 vCPU · 0.5 GB · {{ p.estimate.seconds }} s</summary>
        <p>
          {{
            tr(
              'Illustrative US East Linux ARM rates only. Includes one validation task. Excludes registry, logs, network, service overlap, load balancer and taxes. No account quote.',
              'Tarifas ilustrativas para Linux ARM en EE. UU. Este. Incluye una tarea de QA. Excluye registro, logs, red, servicios simultáneos, balanceador e impuestos. Sin cotización de cuenta.',
            )
          }}
        </p>
        <code>0.25 × $0.0000089944/s + 0.5 × $0.0000009889/s</code><code>{{ p.estimate.source }}</code>
      </details>
      <div class="lr-hold">
        <h3>{{ tr('Required before a release', 'Pendientes para la entrega') }}</h3>
        <ul>
          <li v-for="b in p.blocks" :key="b">
            <LockKeyhole :size="13" aria-hidden="true" />{{ cloudBlocks[b] || b }}
          </li>
        </ul>
      </div>
      <details class="lr-proof">
        <summary>{{ tr('IAM, health and rollback', 'IAM, salud y reversión') }}</summary>
        <p>
          {{
            tr(
              'Private subnets. No public IP. Execution role limited to pulling one repository and writing ticket logs. No task role or embedded secret.',
              'Subredes privadas. Sin IP pública. Rol de ejecución limitado a leer un repositorio y escribir los logs del ticket. Sin rol de aplicación ni secretos embebidos.',
            )
          }}
        </p>
        <p>
          {{
            tr(
              'A separate service plan requires the previous healthy digest, a private target and independent smoke checks. Automatic rollback on deployment failure.',
              'El plan del servicio exige el digest estable anterior, un destino privado y pruebas independientes. Reversión automática si falla el despliegue.',
            )
          }}
        </p>
        <p>{{ tr('Pinned CDK inputs', 'Entradas fijadas de CDK') }}</p>
        <code>{{ p.cdk_inputs }}</code>
        <p>{{ tr('One-shot check plan', 'Plan para una sola prueba') }}</p>
        <code>{{ p.check_template }}</code>
        <p>{{ tr('Service plan', 'Plan de servicio') }}</p>
        <code>{{ p.service_template }}</code>
        <template v-if="p.ci_source"
          ><p>{{ tr('Archived offline synthesis', 'Síntesis sin red archivada') }} · {{ p.template_job }}</p>
          <code>{{ p.ci_source }}</code></template
        >
      </details>
    </template>
    <p v-else>
      {{
        tr(
          'This version belongs to an earlier controller. Its cloud evidence is unavailable.',
          'Esta versión corresponde a un controlador anterior. No hay evidencia de nube disponible.',
        )
      }}
    </p>
  </section>
</template>
