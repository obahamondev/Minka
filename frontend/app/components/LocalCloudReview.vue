<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import {
  ArrowRight,
  Box,
  Cloud,
  Container,
  Download,
  FileCheck2,
  LockKeyhole,
  ShieldCheck,
  TimerReset,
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
  service.value = true
  serviceChoice.value?.focus({ preventScroll: true })
  serviceChoice.value?.scrollIntoView({ block: 'center', inline: 'nearest' })
}
defineExpose({ focusService })
const report = shallowRef<Awaited<ReturnType<typeof verifyCloudReview>>>()
const selected = computed(() => (service.value ? report.value?.service : report.value?.check))
const fault = ref('')
const state = ref<'ready' | 'checking' | 'failed' | 'verified'>('ready')
let check: AbortController | undefined
function resetPlan() {
  check?.abort()
  check = undefined
  report.value = undefined
  state.value = 'ready'
  fault.value = ''
}
watch(() => [props.entry.subject, props.entry.current] as const, (next, old) => {
  if (next[0] !== old[0] || next[1] !== old[1]) resetPlan()
})
onBeforeUnmount(resetPlan)
const blockers = computed(() => selected.value?.blocked_by ?? releaseGates(service.value, !!web.value))

async function verifyPlan() {
  if (state.value === 'checking' || !props.entry.current) return
  report.value = undefined
  const request = new AbortController()
  check = request
  state.value = 'checking'
  const until = setTimeout(() => request.abort(), 15000)
  try {
    const value = await verifyCloudReview(props.entry, props.download, request.signal)
    if (check !== request) return
    if (request.signal.aborted) throw Error('timeout')
    report.value = value
    state.value = 'verified'
  } catch (error) {
    if (check !== request) return
    fault.value = request.signal.aborted ? 'timeout' : error instanceof Error ? error.message : 'unknown'
    state.value = 'failed'
  } finally {
    if (check === request) check = undefined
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
  <div class="lr-cloud-status" data-ui="cloud-status">
    <div>
      <small>{{ tr('AWS account', 'Cuenta AWS') }}</small>
      <b>{{ tr('Disconnected', 'Sin conexión') }}</b>
    </div>
    <div>
      <small>{{ tr('Cloud approval', 'Aprobación AWS') }}</small>
      <b>{{ tr('Not granted', 'Pendiente') }}</b>
    </div>
    <div>
      <small>{{ tr('Deployment', 'Despliegue') }}</small>
      <b>{{ tr('Not deployed', 'Sin desplegar') }}</b>
    </div>
    <p>
      <LockKeyhole :size="15" aria-hidden="true" />
      {{ tr('An operator must verify a dedicated TEST identity first. Local approval only covers this device.',
        'Primero, un operador debe verificar una identidad TEST dedicada. La aprobación local solo cubre este equipo.') }}
    </p>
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
    <p v-if="!entry.current" class="lr-warning" data-ui="plan-history">
      {{ tr('Historical record. Open the latest ticket version to export a new review.',
        'Versión histórica. Abre la versión actual del ticket para exportar una nueva revisión.') }}
    </p>
    <div v-else-if="arm" class="lr-group lr-cloud-actions">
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
        v-if="service && web"
        class="lr-link"
        data-artifact="service.oci.tar"
        :href="download('service.oci.tar')"
        download="service.oci.tar"
        ><Download :size="15" />{{ tr('Service OCI', 'OCI de servicio') }} · {{ (web.bytes / 1048576).toFixed(1) }} MiB</a>
      <a
        v-if="report"
        class="lr-link"
        data-artifact="aws-review.json"
        :href="download('aws-review.json')"
        download="aws-review.json"
      >
        <Download :size="15" />{{ tr('Review JSON', 'Revisión JSON') }}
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
    <div v-if="web && service && report && entry.current" class="lr-cloud-export">
      <a
        class="lr-link"
        data-artifact="aws-review.zip"
        :href="download('aws-review.zip')"
        download="aws-review.zip"
      >
        <Download :size="16" />{{ tr('Plan and evidence', 'Plan y evidencia') }} · ZIP
      </a>
      <template v-if="report.cd">
        <a class="lr-link" data-artifact="cd-receipt.json" :href="download('cd-receipt.json')" download="cd-receipt.json">
          <Download :size="16" />{{ tr('Local release receipt', 'Recibo de entrega local') }} · JSON
        </a>
        <p data-ui="cd-status">
          {{ t.id }} · r{{ t.revision }} · QA 3/3
          <template v-if="report.cd.codes.length"> · HTTP {{ report.cd.codes.join(' / ') }}</template>
          · {{ report.cd.rollback ? tr('Local rollback verified', 'Reversión local verificada')
            : report.cd.closed ? tr('Local service stopped', 'Servicio local detenido')
            : tr('Local snapshot', 'Estado local') }}
        </p>
        <p>{{ tr('AWS blocked. Verify a current scan and SBOM for this service before a separate release review.',
          'AWS bloqueado. Verifica el escaneo vigente y el SBOM de este servicio antes de solicitar una aprobación de entrega independiente.') }}</p>
      </template>
      <p>{{ tr('Includes the event history. Share the review hash separately.',
        'Incluye el historial. Comparte la huella de la revisión por separado.') }}</p>
      <details class="lr-proof">
        <summary>{{ tr('Optional CLI verification · operator kit', 'Verificación opcional con el kit de operador') }}</summary>
        <p>{{ tr('Minka has already compared the plans here. Only the separate CLI kit for this same revision uses this command.',
          'Minka ya comparó los planes aquí. Este comando se usa solo con el kit de consola separado de la misma revisión.') }}</p>
        <code data-ui="handoff-command" tabindex="0">./bin/minka aws plan -review {{ report.digest }} -service "$HOME/Downloads/Minka-service.oci.tar" &lt; "$HOME/Downloads/Minka-aws-review.zip"</code>
        <template v-if="report.cd">
          <p>{{ tr('Verify this receipt against the original plan and image.', 'Compara el recibo con el plan y la imagen originales.') }}</p>
          <code data-ui="cd-verify" tabindex="0">./bin/minka aws verify -review {{ report.digest }} -receipt {{ report.cd.digest }} -service "$HOME/Downloads/Minka-service.oci.tar" &lt; "$HOME/Downloads/Minka-aws-review.zip"</code>
        </template>
      </details>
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
      ><Cloud :size="19" />ECS<small>{{ tr('Not run', 'Sin ejecutar') }}</small></span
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
  <div v-if="service" class="lr-cloud-recovery" data-ui="cloud-recovery">
    <div class="lr-group"><TimerReset :size="16" aria-hidden="true" />
      <b>{{ tr('Recovery plan', 'Plan de recuperación') }}</b>
      <span>{{ tr('Prior release unverified', 'Versión anterior sin verificar') }}</span>
    </div>
    <p>{{ tr('First launch without a previous release? Stop the service, confirm all tasks stopped and check cleanup.',
      'Sin release anterior, detén el servicio, confirma la parada de todas las tareas y verifica la limpieza.') }}</p>
    <p>{{ tr('Rollback requires a healthy COMPLETED revision. Recheck its running digest and private HTTP probe.',
      'Revertir exige una revisión COMPLETED sana. Verifica de nuevo el digest en ejecución y la prueba HTTP privada.') }}</p>
  </div>
  <details class="lr-proof">
    <summary v-if="service">{{ tr('TEST limits and costs to review', 'Límites y costos de TEST por revisar') }}</summary>
    <summary v-else>{{ p.estimate.region }} · 0.25 vCPU · 0.5 GB · {{ p.estimate.seconds }} s</summary>
    <p v-if="service">
      {{
        tr(
          'Proposed TEST limit: 1 task, 2 during rollout, up to 15 minutes with an independent stop timer. Budget alerts can arrive late. Include ECR, logs, data, load balancing, private endpoints and NAT when used.',
          'TEST propuesto con 1 tarea, hasta 2 durante el cambio y 15 minutos con parada independiente. Las alertas de presupuesto pueden tardar. Incluye ECR, logs, tráfico, balanceador, endpoints privados y NAT si aplica.',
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
        tr('Pending checks', 'Controles pendientes')
      }} · {{ blockers.length
      }}
    </h3>
    <ul>
      <li v-for="b in blockers" :key="b">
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
          'A protected release binds the exact ECR bytes, execution role, target group, two private subnets and security group. The independent monitor must confirm recovery.',
          'La entrega vincula los bytes de ECR, el rol de ejecución, el grupo de destino, dos subredes privadas y el grupo de seguridad. Un monitor independiente debe confirmar la recuperación.',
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
