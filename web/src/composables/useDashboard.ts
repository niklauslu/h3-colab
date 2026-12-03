import { computed, onMounted, onUnmounted, reactive, ref } from 'vue'
import type { DashboardState, Platform } from '@/types'

const emptyState: DashboardState = {
  now: '',
  ts: 0,
  version: '',
  port: 0,
  kaggle: { runs: [], quota: null, quota_at: '', err: '', retry_sec: 0 },
  colab: [],
  capabilities: [],
  events: [],
}

export function useDashboard() {
  const state = ref<DashboardState>(emptyState)
  const tab = ref<Platform>('kaggle')
  const isHistory = ref(window.location.pathname === '/history')
  const capFilter = reactive<Record<Platform, string>>({
    kaggle: 'all',
    colab: 'all',
  })

  const clock = ref('--:--:--')
  const syncFailed = ref(false)
  const nowMs = ref(Date.now())
  const retryUntil = ref(0)
  const seenEventKeys = ref<Set<string>>(new Set())

  const syncText = computed(() => {
    if (syncFailed.value) return '同步失败(服务还在?)'
    if (!state.value.ts) return '同步中…'
    const diff = Math.max(0, Math.round(nowMs.value / 1000 - state.value.ts))
    return `${diff} 秒前同步`
  })

  const retryRemainSec = computed(() => {
    if (retryUntil.value <= nowMs.value) return 0
    return Math.ceil((retryUntil.value - nowMs.value) / 1000)
  })

  const brandSub = computed(() => {
    const runs = state.value.kaggle?.runs || []
    const act = runs.filter((r) => !r.frozen)
    return act.length && act[act.length - 1].name ? act[act.length - 1].name : '出片进度'
  })

  const kaggleDot = computed<'run' | 'live' | ''>(() => {
    const runs = state.value.kaggle?.runs || []
    const active = runs.length ? runs[runs.length - 1] : null
    if (active && !active.frozen && active.status === 'RUNNING') return 'run'
    if (active && active.status === 'COMPLETE') return 'live'
    return ''
  })

  const colabDot = computed<'run' | 'live' | ''>(() => {
    const cols = state.value.colab || []
    if (cols.some((v) => v.tunnel_up && (v.jobs || []).some((j) => j.state === 'running'))) return 'run'
    if (cols.some((v) => v.tunnel_up && v.phase === 'ready')) return 'live'
    return ''
  })

  function go(path: string) {
    if (window.location.pathname !== path) {
      window.history.pushState({}, '', path)
    }
    isHistory.value = path === '/history'
  }

  function selectTab(p: Platform) {
    if (isHistory.value) go('/')
    tab.value = p
  }

  function setCapFilter(p: Platform, cap: string) {
    capFilter[p] = cap
  }

  function tickClock() {
    const d = new Date()
    nowMs.value = d.getTime()
    clock.value = [d.getHours(), d.getMinutes(), d.getSeconds()]
      .map((x) => String(x).padStart(2, '0'))
      .join(':')
  }

  async function poll() {
    try {
      const resp = await fetch('/api/state')
      if (!resp.ok) throw new Error(`HTTP ${resp.status}`)
      const data = (await resp.json()) as DashboardState
      const prevKeys = seenEventKeys.value
      const nextKeys = new Set<string>(prevKeys)
      for (const e of data.events || []) {
        nextKeys.add(`${e.side}|${e.t}|${e.text}`)
      }
      state.value = data
      seenEventKeys.value = nextKeys
      syncFailed.value = false
      if (data.kaggle && data.kaggle.retry_sec > 0) {
        retryUntil.value = Date.now() + data.kaggle.retry_sec * 1000
      } else {
        retryUntil.value = 0
      }
    } catch {
      syncFailed.value = true
    }
  }

  function onPopState() {
    isHistory.value = window.location.pathname === '/history'
  }

  let pollTimer = 0
  let clockTimer = 0

  onMounted(() => {
    window.addEventListener('popstate', onPopState)
    tickClock()
    void poll()
    clockTimer = window.setInterval(tickClock, 1000)
    pollTimer = window.setInterval(() => void poll(), 2000)
  })

  onUnmounted(() => {
    window.removeEventListener('popstate', onPopState)
    window.clearInterval(clockTimer)
    window.clearInterval(pollTimer)
  })

  return {
    state,
    tab,
    isHistory,
    capFilter,
    clock,
    nowMs,
    syncText,
    retryRemainSec,
    brandSub,
    kaggleDot,
    colabDot,
    go,
    selectTab,
    setCapFilter,
  }
}
