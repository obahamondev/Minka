import type { Entry } from './local'
import { evidenceFor, hashBytes, readPinnedJSON, serviceBound } from './localReceipt'

export type TargetReview = {
  template_sha256: string
  template: {
    Parameters: Record<string, unknown>
    Resources: Record<string, { Type: string }>
    Rules: { NoExecution: { Assertions: { Assert: { 'Fn::Equals': string[] } }[] } }
  }
  bound: Record<string, string>
  unresolved: string[]
  blocked_by: string[]
}
type Review = {
  schema: string
  synthetic: boolean
  ticket: string
  revision: number
  version: number
  subject: string
  event: string
  evidence_sha256: string
  source: unknown
  local_design_approval: unknown
  package: string
  tests: string
  validation_image: unknown
  service_image: unknown
  delivery: unknown
  check: TargetReview
  service: TargetReview
}

const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b)
const gates = [
  'aws_identity',
  'private_network',
  'effective_iam',
  'approved_total',
  'immutable_repository',
  'current_scan',
  'ecr_publication',
  'account_diff',
  'release_decision',
]

export function releaseGates(service: boolean, hasService: boolean) {
  const extra = service
    ? [...(hasService ? [] : ['service_image']), 'previous_healthy_digest', 'independent_health']
    : ['bounded_runner']
  return [...gates, ...extra]
}

// Match both reviewed template bytes against the controller snapshot. Verify the
// actual substitutions separately. A new checksum over a different target or
// over a local approval relabelled as AWS permission must not pass this check.
async function checkTarget(entry: Entry, target: TargetReview, service: boolean) {
  const t = entry.ticket
  const pin = service ? entry.delivery?.service_template : entry.delivery?.check_template
  // The pinned CDK bytes come from Go json.Marshal. Keep its exact HTML
  // escapes, including angle brackets in the bootstrap parameter description.
  const canonical = JSON.stringify(target.template).replace(
    /[<>&\u2028\u2029]/g,
    (c) => '\\u' + c.charCodeAt(0).toString(16).padStart(4, '0'),
  )
  const bytes = new TextEncoder().encode(canonical)
  const inputs = {
    Candidate: t.candidate?.Head,
    Design: t.design.manifest,
    ManifestDigest: service ? t.service_image?.manifest : t.validation_image?.manifest,
    Ticket: t.id,
  }
  const unresolved = Object.keys(target.template.Parameters)
    .filter((key) => !Object.hasOwn(inputs, key))
    .sort()
  const resources = target.template.Resources
  const rule = target.template.Rules.NoExecution.Assertions
  if (
    !pin ||
    target.template_sha256 !== pin ||
    (await hashBytes(bytes.buffer)) !== pin ||
    !same(inputs, target.bound) ||
    !same(target.unresolved, unresolved) ||
    !same(target.blocked_by, releaseGates(service, !!t.service_image)) ||
    !same(rule[0]?.Assert['Fn::Equals'], ['preview', 'authorized']) ||
    resources.Task?.Type !== 'AWS::ECS::TaskDefinition' ||
    resources.ExecutionRole?.Type !== 'AWS::IAM::Role' ||
    (resources.Service?.Type === 'AWS::ECS::Service') !== service ||
    unresolved.includes('ManifestDigest') ||
    unresolved.includes('TargetGroup') !== service
  )
    throw Error('wrong_target')
}

export async function verifyCloudReview(
  entry: Entry,
  download: (name: string) => string,
  signal: AbortSignal,
) {
  const t = entry.ticket
  const d = entry.delivery
  const sha = t.candidate?.Head
  const image = t.validation_image
  const url = download('aws-review.json')
  const decision = t.approval
  const event = decision && entry.events[decision.version]
  if (
    !entry.current ||
    !d ||
    !image ||
    !serviceBound(entry) ||
    !sha ||
    !t.package ||
    !decision ||
    decision.actor !== 'reviewer' ||
    decision.at >= decision.expires ||
    decision.subject !== entry.events[decision.version - 1]?.subject ||
    event?.actor !== decision.actor ||
    event.at !== decision.at ||
    event.action !== 'spec_approved' ||
    event.revision !== t.revision ||
    t.build?.SHA !== sha ||
    t.qa?.SHA !== sha ||
    t.build.Exit !== 0 ||
    t.qa.Exit !== 0 ||
    t.qa.Passed !== 3 ||
    image.tests !== t.design.test_hash ||
    image.compile.SHA !== sha ||
    image.compile.Exit !== 0 ||
    image.platform !== 'linux/arm64' ||
    image.purpose !== 'acceptance-only' ||
    d.mode !== 'offline' ||
    d.cloud_authorized !== false ||
    d.cloud_budget_usd !== 0 ||
    d.check_template === d.service_template ||
    d.controller !== t.profile.operator ||
    !url.endsWith(`/artifacts/${t.id}/${t.version}/${entry.subject}/aws-review.json`)
  )
    throw Error('unavailable')
  const evidence = await evidenceFor(entry, download('evidence.json'), signal)
  const { digest, doc } = await readPinnedJSON(url, signal)
  const x = doc as Review
  if (
    x.schema !== 'minka.aws.review.v1' ||
    x.synthetic !== true ||
    x.ticket !== t.id ||
    x.revision !== t.revision ||
    x.version !== t.version ||
    x.subject !== entry.subject ||
    x.event !== entry.events[t.version - 1]?.hash ||
    x.evidence_sha256 !== evidence ||
    !same(x.source, t.design.origin ?? null) ||
    !same(x.local_design_approval, decision) ||
    x.package !== t.package ||
    x.tests !== t.design.test_hash ||
    !same(x.validation_image, image) ||
    !same(x.service_image, t.service_image) ||
    !same(x.delivery, d)
  )
    throw Error('wrong_revision')
  await checkTarget(entry, x.check, false)
  await checkTarget(entry, x.service, true)
  const cd = t.service_image
    ? await readCD(entry, download('cd-receipt.json'), signal, digest, evidence)
    : undefined
  return { digest, evidence, check: x.check, service: x.service, cd }
}

// Check the receipt against the selected revision, not the latest event on a
// different tab. Its digest is a comparison pin, never an AWS credential.
async function readCD(entry: Entry, url: string, signal: AbortSignal, review: string, evidence: string) {
  const t = entry.ticket
  if (!url.endsWith(`/artifacts/${t.id}/${t.version}/${entry.subject}/cd-receipt.json`))
    throw Error('wrong_ticket')
  const { digest, doc } = await readPinnedJSON(url, signal)
  const r = doc as {
    schema: string; status: string; synthetic: boolean; cloud_authorized: boolean; deployed: boolean
    aws_requests: number; plan: Record<string, unknown>; plan_sha256: string; qa_passed: number
    build_sha256: string; qa_sha256: string; design_decision_sha256: string; local_release_decision_sha256?: string
    local_stage: string; local_http: number[]; local_closed: boolean; local_rollback_verified: boolean
  }
  const p = r.plan
  const key = (v: unknown) => hashBytes(new TextEncoder().encode(JSON.stringify([v])).buffer)
  const last = entry.events[t.version - 1]
  const codes = t.launch.checks?.map((check) => check.status) ?? []
  const rollback = t.launch.closed && codes.length === 3 && last?.action === 'rollback_checked'
  if (
    r.schema !== 'minka.cd.local.v1' || r.status !== 'offline_blocked' || r.synthetic !== true ||
    r.deployed !== false || r.cloud_authorized !== false || r.aws_requests !== 0 || r.qa_passed !== 3 ||
    r.build_sha256 !== await key(t.build) || r.qa_sha256 !== await key(t.qa) ||
    r.design_decision_sha256 !== await key(t.approval) ||
    r.local_release_decision_sha256 !== (t.release ? await key(t.release) : undefined) ||
    r.local_stage !== t.stage || !same(r.local_http, codes) || r.local_closed !== t.launch.closed ||
    r.local_rollback_verified !== rollback || p.ticket !== t.id || p.revision !== t.revision ||
    p.version !== t.version || p.event !== last?.hash || p.controller !== t.profile.operator ||
    p.review_sha256 !== review || p.evidence_sha256 !== evidence || p.candidate !== t.candidate?.Head ||
    p.design_sha256 !== t.design.manifest || p.tests_sha256 !== t.design.test_hash || p.package_sha256 !== t.package ||
    p.service_bytes_verified !== true || p.service_digest !== t.service_image?.manifest ||
    p.service_archive_sha256 !== t.service_image?.archive || p.acceptance_only_digest !== t.validation_image?.manifest ||
    p.service_template_sha256 !== entry.delivery?.service_template || p.service_health_path !== t.design.draft.path ||
    p.permitted_cloud_budget_usd !== 0 || p.total_cost_usd !== null || !same(p.blocked_by, releaseGates(true, true)) ||
    r.plan_sha256 !== (await hashBytes(new TextEncoder().encode(JSON.stringify(p)).buffer))
  )
    throw Error('wrong_revision')
  return { digest, codes, rollback, closed: t.launch.closed }
}
