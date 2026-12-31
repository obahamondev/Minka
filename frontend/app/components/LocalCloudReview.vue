<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef } from 'vue'
import {
  ArrowRight,
  Box,
  Cloud,
  Container,
  Download,
  FileCheck2,
  LockKeyhole,
  ShieldCheck,
} from 'lucide-vue-next'
import { short, type Entry, type DeliveryPlan } from '../local'
import { releaseGates, verifyCloudReview } from '../cloudReview'

const props = defineProps<{
  entry: Entry
  initialService: boolean
  p: DeliveryPlan
  lang: 'en' | 'es'
  download: (name: string) => string
}>()
const tr = (en: string, es: string) => (props.lang === 'es' ? es : en)
const t = computed(() => props.entry.ticket)
const arm = computed(() => t.value.validation_image)
const web = computed(() => t.value.service_image)
const scan = computed(() => props.p.matched_service)
const cost = computed(() => props.p.estimate.compute_usd.replace(/0+$/, ''))
const service = ref(props.initialService)
const serviceChoice = ref<HTMLButtonElement>()
function focusService() {
  serviceChoice.value?.focus({ preventScroll: true })
  serviceChoice.value?.scrollIntoView({ block: 'center', inline: 'nearest' })
}
defineExpose({ focusService })
const report = shallowRef<Awaited<ReturnType<typeof verifyCloudReview>>>()
const selected = computed(() => (service.value ? report.value?.service : report.value?.check))
const fault = ref('')
const state = ref<'ready' | 'checking' | 'failed' | 'verified'>('ready')
let check: AbortController | undefined
onBeforeUnmount(() => check?.abort())
async function verifyPlan() {
  if (state.value === 'checking') return
  report.value = undefined
  const request = new AbortController()
  check = request
  state.value = 'checking'
  const until = setTimeout(() => request.abort(), 15000)
  try {
    const value = await verifyCloudReview(props.entry, props.download, request.signal)
    if (request.signal.aborted) throw Error('timeout')
    report.value = value
    state.value = 'verified'
  } catch (error) {
    fault.value = request.signal.aborted ? 'timeout' : error instanceof Error ? error.message : 'unknown'
    state.value = 'failed'
  } finally {
    clearTimeout(until)
  }
}
const cloudBlocks = computed<Record<string, string>>(() => ({
  aws_identity: tr('Dedicated identity', 'Identidad dedicada'),
  effective_iam: tr('Effective permissions', 'Permisos efectivos'),
  immutable_repository: tr('Immutable ECR repository', 'Repositorio ECR inmutable'),
  current_scan: tr('Current scan and SBOM', 'Análisis e inventario vigentes'),
  bounded_runner: tr('Runner and confirmed stop', 'Ejecutor y cierre verificado'),
  independent_health: tr('Independent health check', 'Salud independiente'),
  private_network: tr('Private network', 'Red privada'),
  approved_total: tr('Cost ceiling', 'Límite de costo'),
  ecr_publication: tr('Verified ECR digest', 'Digest verificado en ECR'),
  account_diff: tr('Account change set', 'Cambios en cuenta'),
  release_decision: tr('Release approval', 'Aprobación de entrega'),
  previous_healthy_digest: tr('Rollback target', 'Destino de reversión'),
  service_image: tr('Service image', 'Imagen de servicio'),
}))
</script>

<template>
  <div class="lr-between">
    <h2>Amazon ECS · Fargate</h2>
    <span class="lr-chip lr-warning" data-ui="aws-blocked">
      <LockKeyhole :size="13" />{{ tr('Apply blocked', 'Aplicación bloqueada') }}
    </span>
  </div>
  <div class="lr-cloud-review">
    <div class="lr-cloud-choose" role="group" :aria-label="tr('Review target', 'Destino de revisión')">
      <button type="button" data-ui="target-check" :aria-pressed="!service" @click="service = false">
        <FileCheck2 :size="16" /> {{ tr('One-shot QA', 'QA puntual') }}
      </button>
      <button ref="serviceChoice" type="button" data-ui="target-service" :aria-pressed="service" @click="service = true">
        <Cloud :size="16" /> {{ tr('Service', 'Servicio') }}
      </button>
    </div>
    <div aria-live="polite" aria-atomic="true" data-ui="plan-summary">
      <strong>{{
        service
          ? web
            ? tr('HTTP service ready for review', 'Servicio HTTP listo para revisión')
            : tr('Waiting for a service image', 'Esperando imagen de servicio')
          : arm
            ? tr('Test image only', 'Imagen exclusiva de QA')
            : tr('Waiting for QA', 'Esperando QA')
      }}</strong>
      <p v-if="service && web">
        {{ tr('Same handler as the approved candidate. The ARM64 container adds a listener on port 8080 and its own health check.',
          'Mismo handler del candidato aprobado. El contenedor ARM64 agrega el puerto 8080 y su propia prueba de salud.') }}
        <span class="mono">GET {{ web.material.health_path }}</span>
      </p>
      <p v-else-if="service">
        {{
          tr(
            'The test process exits. A service needs a different digest, a private target on port 8080, a health check and a known healthy revision.',
            'El proceso de pruebas termina. Un servicio requiere otro digest, un destino privado en el puerto 8080, una prueba de salud y una revisión estable.',
          )
        }}
      </p>
      <p v-else-if="arm">
        {{
          tr(
            'The ARM64 image runs three checks and exits. Compare its digest with the approved ticket and both CDK templates on this device.',
            'La imagen ARM64 ejecuta tres pruebas y termina. Compara su digest con el ticket aprobado y ambas plantillas CDK en este equipo.',
          )
        }}
      </p>
      <p v-else>
        {{
          tr(
            'Review the specification first. A successful local build and independent QA unlock the offline comparison.',
            'Revisa primero la especificación. La comparación local se habilita al completar la compilación y la QA independiente.',
          )
        }}
      </p>
    </div>
    <section v-if="service && web" class="lr-service-evidence" data-ui="service-evidence">
      <div v-if="scan" class="lr-matched" data-ui="service-ci">
        <div class="lr-group">
          <ShieldCheck :size="17" />
          <b>{{ tr('Isolated CI match', 'Coincide con la CI aislada') }} · #{{ p.run }} / {{ p.attempt }}</b>
        </div>
        <p>{{ scan.rebuilds }} {{ tr('identical builds', 'compilaciones idénticas') }} ·
          HTTP {{ scan.http.join(' / ') }} · {{ tr('Stopped cleanly', 'Cierre correcto') }}</p>
        <p>Trivy {{ scan.scan.trivy }} · {{ scan.scan.high_or_critical }}
          {{ tr('high or critical', 'altos o críticos') }} · {{ scan.scan.secrets }}
          {{ tr('secrets', 'secretos') }} · {{ scan.scan.db_updated.slice(0, 10) }}</p>
        <small>{{ tr('Archived synthetic check. Cloud health and rollback are pending.',
          'Prueba sintética archivada. Falta verificar salud y reversión en la nube.') }}</small>
      </div>
      <p v-else class="lr-dim" data-ui="service-no-match">
        {{ p.service_image_state === 'different_artifact'
          ? tr('Different image from CI. This service still needs its own scan and HTTP checks.',
            'La imagen difiere de la CI. Faltan el análisis y las pruebas HTTP de este servicio.')
          : tr('Built locally. No matching CI scan or service run is attached.',
            'Compilación local. Falta acreditar el escaneo y la ejecución de esta imagen.') }}
      </p>
      <details class="lr-proof">
        <summary>{{ tr('Service identity and health', 'Identidad y salud del servicio') }}</summary>
        <p>{{ tr('Candidate handler', 'Handler del candidato') }}</p>
        <code>{{ web.material.handler }}</code>
        <p>service/service_linux_arm64.go</p>
        <code>{{ web.material.service_source }}</code>
        <p>{{ tr('Binary', 'Binario') }} · /service · {{ web.compile.DurationMS }} ms</p>
        <code>{{ web.executable }}</code>
        <p>{{ tr('Image manifest', 'Manifiesto de imagen') }} · OCI</p>
        <code data-ui="service-digest">{{ web.manifest }}</code>
        <p>{{ tr('ECR digest required after push', 'Digest requerido en ECR tras la publicación') }}</p>
        <code data-ui="service-pin">&lt;repository&gt;@{{ web.manifest }}</code>
        <p>service.oci.tar</p>
        <code>{{ web.archive }}</code>
        <p>{{ tr('Container check', 'Comprobación del contenedor') }}</p>
        <code>/service check · GET {{ web.material.health_path }}</code>
        <template v-if="scan">
          <p>SBOM · CycloneDX · {{ scan.scan.packages }} {{ tr('packages', 'paquetes') }}</p>
          <code>sha256:{{ scan.sbom_sha256 }}</code>
          <p>{{ tr('Independent HTTP results', 'Resultados HTTP independientes') }}</p>
          <code>sha256:{{ scan.results_sha256 }}</code>
        </template>
      </details>
    </section>
    <div v-if="arm && entry.current" class="lr-group">
      <a
        v-if="service && web"
        class="lr-link"
        data-artifact="service.oci.tar"
        :href="download('service.oci.tar')"
        download="service.oci.tar"
        ><Download :size="15" />{{ tr('Service OCI', 'OCI de servicio') }} · {{ (web.bytes / 1048576).toFixed(1) }} MiB</a>

      <button
        type="button"
        class="lr-link"
        data-ui="plan-check"
        @click="verifyPlan"
        :disabled="state === 'checking'"
      >
        <ShieldCheck :size="16" />
        {{
          state === 'checking'
            ? tr('Checking inputs…', 'Verificando entradas…')
            : report
              ? tr('Check again', 'Volver a verificar')
              : tr('Verify plans offline', 'Verificar planes sin red')
        }}
      </button>
      <a
        v-if="report"
        class="lr-link"
        data-artifact="aws-review.json"
        :href="download('aws-review.json')"
        download="aws-review.json"
      >
        <Download :size="15" />{{ tr('Save review', 'Guardar revisión') }}
      </a>
    </div>
    <div role="status" aria-live="polite" aria-atomic="true">
      <p v-if="state === 'failed'" class="lr-warning" data-ui="plan-failed">
        {{
          fault === 'wrong_target'
            ? tr(
                'The template or its inputs differ. Check the IAM policy, image and target. Export is blocked.',
                'La plantilla o sus entradas cambiaron. Verifica IAM, la imagen y el destino. Exportación bloqueada.',
              )
            : fault === 'timeout'
              ? tr(
                  'Verification took too long. Retry when connected. No changes were made.',
                  'La verificación tardó demasiado. Vuelve a intentarlo al reconectar. No hubo cambios.',
                )
              : tr(
                  'Evidence does not match this revision or the local session is unavailable. Reopen the ticket before sharing.',
                  'La evidencia no coincide con la revisión o la sesión no está disponible. Abre de nuevo el ticket antes de compartir.',
                )
        }}
      </p>
      <template v-if="selected && report">
        <b class="lr-good" data-ui="plan-match">{{
          tr('2/2 templates match locally', '2/2 plantillas coinciden localmente')
        }}</b>
        <p>
          {{ t.id }} · r{{ t.revision }} · Git
          <span class="mono">{{ short(selected.bound.Candidate || '') }}</span> ·
          {{ service ? 'SERVICE' : 'CHECK' }}
        </p>
        <p class="mono" data-ui="bound-image">
          {{
            selected.bound.ManifestDigest
              ? 'OCI · ' + short(selected.bound.ManifestDigest)
              : tr('No image assigned', 'Sin imagen asignada')
          }}
        </p>
      </template>
    </div>
    <details v-if="selected && report" class="lr-proof">
      <summary>
        {{ tr('Bound inputs and missing parameters', 'Entradas vinculadas y parámetros faltantes') }}
      </summary>
      <div v-for="(value, name) in selected.bound" :key="name">
        <p>{{ name }}</p>
        <code>{{ value }}</code>
      </div>
      <p>{{ tr('Unresolved in AWS', 'Sin verificar en AWS') }}</p>
      <code data-ui="plan-unresolved">{{ selected.unresolved.join(' · ') }}</code>
      <p>{{ tr('Template', 'Plantilla') }}</p>
      <code>{{ selected.template_sha256 }}</code>
      <p>evidence.json</p>
      <code>{{ report.evidence }}</code>
      <p>aws-review.json</p>
      <code data-ui="plan-digest">{{ report.digest }}</code>
    </details>
  </div>
  <div class="lr-cloud-map" role="group" aria-label="AWS">
    <span
      ><Container :size="19" />OCI<small>{{
        (service ? web : arm) ? 'ARM64' : tr('Pending', 'Pendiente')
      }}</small></span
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
      <small>{{
        service
          ? tr('Service estimate', 'Estimación del servicio')
          : tr('QA compute example', 'Ejemplo de cómputo QA')
      }}</small>
      <b v-if="service" data-ui="no-service-price">{{ tr('Needs quote', 'Sin cotizar') }}</b>
      <b v-else class="mono" data-ui="example-cost">~ ${{ cost }}</b>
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
    <summary v-if="service">{{ tr('Service costs to review', 'Costos del servicio por revisar') }}</summary>
    <summary v-else>{{ p.estimate.region }} · 0.25 vCPU · 0.5 GB · {{ p.estimate.seconds }} s</summary>
    <p v-if="service">
      {{
        tr(
          'Estimate continuous runtime, private networking, logs, load balancing and overlapping tasks during rollout. The three-minute test rate does not cover a service.',
          'Cotiza la ejecución continua, red privada, logs, balanceador y tareas simultáneas durante la entrega. La tarifa de una prueba de tres minutos no cubre el servicio.',
        )
      }}
    </p>
    <p v-else>
      {{
        tr(
          'Illustrative US East Linux ARM rates only. Includes one validation task. Excludes registry, logs, network, service overlap, load balancer and taxes. No account quote.',
          'Tarifas ilustrativas para Linux ARM en EE. UU. Este. Incluye una tarea de QA. Excluye registro, logs, red, servicios simultáneos, balanceador e impuestos. Sin cotización de cuenta.',
        )
      }}
    </p>
    <code v-if="!service">0.25 × $0.0000089944/s + 0.5 × $0.0000009889/s</code
    ><code>{{ p.estimate.source }}</code>
  </details>
  <div class="lr-hold">
    <h3>
      {{
        selected ? tr('Still blocked', 'Siguen pendientes') : tr('Cloud prerequisites', 'Requisitos de nube')
      }}
    </h3>
    <ul>
      <li v-for="b in selected?.blocked_by ?? releaseGates(service, !!web)" :key="b">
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
    <p v-if="!service">
      {{
        tr(
          'The task requires a separate runner that enforces the private network, disables ECS Exec and confirms termination within 180 seconds.',
          'La tarea requiere un ejecutor independiente que exija red privada, desactive ECS Exec y confirme la finalización en 180 segundos.',
        )
      }}
    </p>
    <p v-else>
      {{
        tr(
          'The plan requires a prior healthy digest and a private target. ECS rollback is configured on failure. Verify the restored revision with an independent smoke check.',
          'El plan exige un digest estable anterior y un destino privado. ECS contempla reversión si falla el despliegue. Verifica la versión restaurada con una prueba independiente.',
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
