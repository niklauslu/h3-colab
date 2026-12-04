export type Platform = 'kaggle' | 'colab'
export type Capability = 'video' | 'image' | 'vsr' | 'avatar'

export interface DashEvent {
  t: string
  side: Platform
  cls: '' | 'ok' | 'bad' | 'acc'
  text: string
  sub: string
}

export interface DashCapability {
  platform: Platform
  capability: Capability
  status: 'ready' | 'planned'
  label: string
  note: string
}

export interface DashJob {
  name: string
  capability: string
  profile: string
  mode: string
  seed: number
  duration: string
  resolution: string
  aspect: string
  width: number
  height: number
  frames: number
  state: 'done' | 'failed' | 'running' | 'queued' | string
  elapsed_s: number
  size_b: number
  err_text: string
  done_at: string
  start_at: string
  pct: number
  est_s: number
  preview: string
  mp4: string
}

export interface KaggleRun {
  slug: string
  name: string
  capability: string
  profile: string
  pushed_at: string
  timeout: number
  refs: number
  total: number
  status: string
  elapsed_sec: number
  started_at: string
  done: number
  failed: number
  avg_s: number
  eta_sec: number
  err: string
  jobs: DashJob[]
  frozen: boolean
  trunc: boolean
  summary: string
}

export interface QuotaView {
  used: string
  total: string
  left: string
  refresh: string
  width: number
}

export interface KaggleView {
  runs: KaggleRun[]
  quota: QuotaView | null
  quota_at: string
  err: string
  retry_sec: number
}

export interface ColabJob {
  id: string
  name: string
  mode: string
  capability: string
  state: 'done' | 'failed' | 'running' | 'queued' | 'cancelled' | string
  seed: number
  seconds: number
  width: number
  height: number
  src_width: number
  src_height: number
  prompt: string
  pct: number
  elapsed_s: number
  frames: number
  size_b: number
  error: string
  preview: string
  mp4: string
}

export interface ColabView {
  session: string
  capability: string
  port: number
  tunnel_up: boolean
  phase: string
  phase_detail: string
  gpu: string
  load: number
  weights: string
  started: string
  cu_est: number
  cu_text: string
  err: string
  jobs: ColabJob[]
  updated_at: string
}

export interface DashboardState {
  now: string
  ts: number
  version: string
  port: number
  kaggle: KaggleView
  colab: ColabView[]
  capabilities: DashCapability[]
  events: DashEvent[]
}
