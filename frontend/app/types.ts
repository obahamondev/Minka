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
export type Inbox = {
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
