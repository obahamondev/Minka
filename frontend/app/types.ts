export type Obj = Record<string, any>
export type Project = { id: string; name: string; role: string; version: number }
export type Workspace = { id: string; name: string; role: string; membership_version: number }
export type TicketRow = {
  ticket: string
  title: string
  creator: string
  revision: number
  phase: string
  admission: string
  run_id?: string
  run_version?: number
  run_state?: string
  policy_version: number
  policy_digest?: string
  execution?: string
  read_only?: boolean
  can_preview_transition?: boolean
  usage?: Obj
  evidence?: Obj
  updated: number
  worker_authorized: boolean
}
export type Snapshot = {
  workspace: string
  project: string
  name: string
  version: number
  sequence: number
  cursor: string
  role: string
  phases: string[]
  workflow: Obj[]
  tickets: TicketRow[]
  next_after?: string
  worker_authorized: boolean
}
export type Session = { user: { id: string; name: string }; csrf: string; expires: number; deadline: number }
export type Draft = { title: string; context: string; requirements: string[]; criteria: string[] }
export type ReviewMoment = { sequence: number; occurred: number }
export type ReviewHistory = {
  title: string
  revision_digest: string
  requested: ReviewMoment
  decided?: ReviewMoment
}
export type Inbox = {
  history?: ReviewHistory
  id: string
  ticket: string
  revision: number
  author: string
  subject: string
  kind: string
  proposal: Obj
  status: string
  expires: number
  responder?: string
  answer?: Obj
}
export type ReviewRef = Pick<Inbox, 'id' | 'ticket' | 'revision' | 'subject'>
export type ReviewIndex = {
  cursor: string
  pin: string
  limit: number
  offset: number
  total: number
  pending: number
  as_of: number
  next_expiry: number
  requests: (Omit<Inbox, 'proposal' | 'responder' | 'answer' | 'history'> & { recorded_risk: boolean })[]
}
export type Config = {
  tracker: string
  binding: string
  scope: string
  repository: string
  branch: string
  base_sha: string
  model: string
  target: string
  build: string
  approval: 'manual'
  max_turns: number
  max_seconds: number
  max_tokens: number
  max_cloud_usd: 0
  allowed_checks: string[]
  allowed_files: string[]
}

export type PinnedPolicy = { version: number; digest: string; workflow_digest: string; config: Config }
export type PolicyImpact = {
  before: PinnedPolicy
  after: PinnedPolicy
  changed_fields: (keyof Config)[]
  affected_tickets: number
  ticket_sample: string[]
  active_previews: number
  pending_reviews: number
  unsettled_operations: number
  connection_count: number
  independent_review: boolean
  blocked: boolean
}
export type PolicyReview = {
  id: string
  author: string
  subject: string
  status: 'pending' | 'approved' | 'rejected' | 'expired' | 'stale' | 'withdrawn'
  proposal: { impact: PolicyImpact; justification: string }
  expires: number
  created: number
  responder?: string
  reason?: string
  decided?: number
}
export type PolicyHistory = {
  history: { plan: PinnedPolicy; author: string; created: number; tickets: number }[]
  next_before: number
  reviews: PolicyReview[]
  limits: Pick<Config, 'max_turns' | 'max_seconds' | 'max_tokens' | 'max_cloud_usd' | 'approval'>
}
export type PolicyPreview = {
  impact: PolicyImpact
  preview_digest: string
  expires: number
  applied: false
  execution_authorized: false
  worker_authorized: false
  model_turns: 0
  provider_requests: 0
}
