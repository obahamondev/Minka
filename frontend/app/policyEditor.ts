import { ref, reactive, computed, watch, type Ref } from 'vue'
import { ApiError, type Client } from './api'
import type { Config, Obj, PolicyPreview, PolicyHistory, Snapshot } from './types'

const initialConfig = (): Config => ({
  tracker: 'local',
  binding: '',
  scope: '',
  repository: '',
  branch: 'main',
  base_sha: '',
  model: 'operator-choice',
  target: 'local',
  build: 'go',
  approval: 'manual',
  max_turns: 2,
  max_seconds: 600,
  max_tokens: 8000,
  max_cloud_usd: 0,
  allowed_checks: [],
  allowed_files: [],
})

export function usePolicyEditor(
  client: Client,
  base: Ref<string>,
  onboarding: Ref<Obj>,
  snapshot: Ref<Snapshot | null>,
  fresh: Ref<boolean>,
  canAdmin: Ref<boolean>,
  split: (v: string) => string[],
  act: (fn: () => Promise<void>) => Promise<void>,
  refresh: (result: 'initial' | 'proposal' | 'tightened' | 'decision') => Promise<void>,
) {
  const config = reactive(initialConfig())
  const configureChecks = ref('go-test'),
    configureFiles = ref('main.go\ngo.mod')
  const editPolicy = ref(false),
    editVersion = ref(0),
    bindingReady = ref(false)
  const policyData = ref<PolicyHistory | null>(null)
  const policyPreview = ref<PolicyPreview | null>(null)
  let generation = 0
  function resetPolicy() {
    generation++
    editPolicy.value = false
    editVersion.value = 0
    policyData.value = null
    bindingReady.value = false
    policyPreview.value = null
    Object.assign(config, initialConfig())
    configureChecks.value = 'go-test'
    configureFiles.value = 'main.go\ngo.mod'
  }
  function editConfig() {
    editVersion.value = onboarding.value.version || 0
    const existing = onboarding.value.plan?.config as Config | undefined
    Object.assign(config, initialConfig(), existing)
    configureChecks.value = existing?.allowed_checks.join('\n') ?? 'go-test'
    configureFiles.value = existing?.allowed_files.join('\n') ?? 'main.go\ngo.mod'
    editPolicy.value = true
  }
  function copyPolicy(previous: Config) {
    editConfig()
    Object.assign(config, initialConfig(), previous)
    configureChecks.value = previous.allowed_checks.join('\n')
    configureFiles.value = previous.allowed_files.join('\n')
    policyPreview.value = null
  }
  // A fresh snapshot object can represent the same version. Deep-watch
  // only the editable fields so that an SSE echo cannot erase consent.
  const invalidate = () => {
    policyPreview.value = null
  }
  watch(config, invalidate, { deep: true, flush: 'sync' })
  watch(
    [configureFiles, configureChecks, editPolicy, editVersion, () => snapshot.value?.version],
    invalidate,
    { flush: 'sync' },
  )
  watch(canAdmin, (allowed) => {
    if (!allowed) resetPolicy()
  })
  const readyToEdit = computed(
    () =>
      fresh.value &&
      canAdmin.value &&
      editPolicy.value &&
      snapshot.value?.version === editVersion.value &&
      // A private reader starts with the generic form defaults until its
      // registration arrives. Only BindingSelect can confirm a local choice.
      bindingReady.value && (config.tracker === 'local' || !!config.binding),
  )
  function body() {
    const cfg: Obj = {
      ...config,
      max_turns: Number(config.max_turns),
      max_seconds: Number(config.max_seconds),
      max_tokens: Number(config.max_tokens),
      max_cloud_usd: 0,
      allowed_checks: split(configureChecks.value),
      allowed_files: split(configureFiles.value),
    }
    if (cfg.tracker === 'local') {
      delete cfg.binding
      delete cfg.scope
    }
    return { expected_version: editVersion.value, config: cfg }
  }
  async function saveConfig() {
    if (!readyToEdit.value) return
    const scope = base.value,
      epoch = generation,
      input = body()
    await act(async () => {
      if (input.expected_version > 0) {
        policyPreview.value = null
        const result = await client.post<PolicyPreview>(scope + '/configure/preview', input)
        if (
          epoch !== generation ||
          scope !== base.value ||
          !editPolicy.value ||
          JSON.stringify(input) !== JSON.stringify(body())
        )
          return
        if (
          !result.preview_digest ||
          result.impact.before.digest !== onboarding.value.plan?.digest ||
          result.impact.before.version !== editVersion.value ||
          result.impact.after.version !== editVersion.value + 1 ||
          result.applied !== false ||
          result.worker_authorized !== false ||
          result.execution_authorized !== false ||
          result.provider_requests !== 0 ||
          result.model_turns !== 0
        )
          throw new ApiError(409, 'review_current_version')
        policyPreview.value = result
        return
      }
      const result = await client.post<Obj>(scope + '/configure', input)
      if (epoch !== generation || scope !== base.value) return
      if (result.plan?.version !== 1 || result.worker_authorized !== false)
        throw new ApiError(409, 'unconfirmed_policy')
      editPolicy.value = false
      await refresh('initial')
    })
  }
  async function confirmPolicy(reason: string, digest: string) {
    const preview = policyPreview.value,
      scope = base.value,
      epoch = generation
    if (
      !readyToEdit.value ||
      !preview ||
      preview.preview_digest !== digest ||
      !reason.trim() ||
      preview.impact.blocked ||
      preview.expires * 1000 <= Date.now() ||
      preview.impact.before.digest !== onboarding.value.plan?.digest
    )
      return
    await act(async () => {
      const reply = await client.post<Obj>(scope + '/configure', {
        ...body(),
        accepted: true,
        preview_digest: digest,
        justification: reason.trim(),
      })
      if (epoch !== generation || scope !== base.value) return
      const independent = preview.impact.independent_review
      if (
        reply.worker_authorized !== false ||
        reply.execution_authorized !== false ||
        reply.applied !== !independent ||
        (independent
          ? reply.request?.preview_digest !== digest ||
            reply.request?.status !== 'pending' ||
            reply.request?.proposal?.impact?.after?.digest !== preview.impact.after.digest
          : reply.decision !== 'approve' || reply.plan?.digest !== preview.impact.after.digest)
      )
        throw new ApiError(409, 'unconfirmed_policy')
      editPolicy.value = false
      await refresh(independent ? 'proposal' : 'tightened')
    })
  }
  async function policyChanged() {
    await act(async () => {
      editPolicy.value = false
      await refresh('decision')
    })
  }
  return {
    config,
    editPolicy,
    editVersion,
    configureFiles,
    configureChecks,
    bindingReady,
    policyData,
    policyPreview,
    readyToEdit,
    editConfig,
    copyPolicy,
    resetPolicy,
    saveConfig,
    confirmPolicy,
    policyChanged,
  }
}
