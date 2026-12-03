<script setup lang="ts">
import { computed } from 'vue'
import type { ColabView, DashCapability, DashEvent, KaggleView, Platform } from '@/types'

const props = defineProps<{
  side: Platform
  kaggle: KaggleView
  colab: ColabView[]
  capabilities: DashCapability[]
  events: DashEvent[]
  retryRemainSec: number
}>()

const colabCU = computed(() =>
  (props.colab || []).reduce((acc, v) => acc + (v.cu_est || 0), 0),
)

const colabCUText = computed(() =>
  (props.colab || [])
    .filter((v) => Boolean(v.cu_text))
    .map((v) => v.cu_text)
    .join(' · '),
)

const capStats = computed(() => {
  const caps = (props.capabilities || []).filter((c) => c.platform === props.side)
  const counts: Record<string, { done: number; failed: number }> = {}
  for (const c of caps) counts[c.capability] = { done: 0, failed: 0 }

  const bump = (cap: string, st: string) => {
    if (!counts[cap]) return
    if (st === 'done') counts[cap].done++
    else if (st === 'failed') counts[cap].failed++
  }

  if (props.side === 'kaggle') {
    for (const r of props.kaggle?.runs || []) {
      for (const j of r.jobs || []) bump(j.capability || 'video', j.state)
    }
  } else {
    for (const v of props.colab || []) {
      for (const j of v.jobs || []) bump(j.capability || 'video', j.state)
    }
  }

  return caps.map((c) => ({
    ...c,
    done: counts[c.capability]?.done || 0,
    failed: counts[c.capability]?.failed || 0,
  }))
})

const sideEvents = computed(() =>
  (props.events || []).filter((e) => e.side === props.side).slice(0, 30),
)

function splitEventText(text: string): { head: string; tail: string } {
  const sp = text.indexOf(' ')
  if (sp > 0 && sp <= 8) {
    return { head: text.slice(0, sp), tail: text.slice(sp) }
  }
  return { head: '', tail: text }
}

function headColor(cls: string) {
  if (cls === 'ok') return 'text-ok'
  if (cls === 'bad') return 'text-bad'
  if (cls === 'acc') return 'text-accent'
  return 'text-fg'
}
</script>

<template>
  <aside
    data-od-id="sidebar"
    class="flex min-h-0 flex-col border-l border-white/[0.07] bg-sidebar max-[980px]:border-t max-[980px]:border-l-0"
  >
    <div class="flex items-center justify-between border-b border-white/[0.07] px-[18px] pt-4 pb-2.5 max-[640px]:px-4">
      <h2 class="m-0 text-[12px] font-semibold tracking-[0.08em] text-muted uppercase">事件流</h2>
      <span class="text-[12px] font-semibold tracking-[0.1em] text-dim uppercase">
        {{ side === 'kaggle' ? 'Kaggle' : 'Colab' }}
      </span>
    </div>

    <!-- Kaggle quota -->
    <div
      v-if="side === 'kaggle' && kaggle.quota"
      class="border-b border-white/[0.07] px-[18px] py-3.5 max-[640px]:px-4"
    >
      <div class="mb-1.5 flex justify-between text-[12px]">
        <span>GPU 配额（本周）</span>
        <span>
          <b class="num font-medium text-fg">{{ kaggle.quota.used }}</b>
          <span class="text-dim"> / {{ kaggle.quota.total }}</span>
        </span>
      </div>
      <div class="mt-1.5 h-1.5 overflow-hidden rounded-[3px] bg-surface-2">
        <i
          class="block h-full min-w-[6px] rounded-[3px] bg-info"
          :style="{ width: `${Math.max(2, Math.min(100, kaggle.quota.width))}%` }"
        />
      </div>
      <div class="mt-2 text-[12px] text-dim">
        {{ kaggle.quota.refresh }} 刷新 · 余 <span class="num">{{ kaggle.quota.left }}</span>
      </div>
      <div v-if="retryRemainSec > 0" class="mt-2 text-[12px] text-bad">
        Kaggle 限流，{{ retryRemainSec }} 秒后重试
      </div>
    </div>

    <!-- Colab CU estimate -->
    <div
      v-if="side === 'colab' && colabCU > 0"
      class="border-b border-white/[0.07] px-[18px] py-3.5 max-[640px]:px-4"
    >
      <div class="mb-1.5 flex justify-between text-[12px]">
        <span>计算单元（估算）</span>
        <span>
          <b class="num font-medium text-fg">{{ colabCU.toFixed(1) }}</b>
          <span class="text-dim"> CU 已用</span>
        </span>
      </div>
      <div class="mt-1.5 h-1.5 overflow-hidden rounded-[3px] bg-surface-2">
        <i
          class="block h-full min-w-[6px] rounded-[3px] bg-ok"
          :style="{ width: `${Math.min(100, Math.max(2, Math.round((colabCU / 200) * 100)))}%` }"
        />
      </div>
      <div class="mt-2 text-[12px] text-dim">{{ colabCUText }}</div>
    </div>

    <!-- Capability output stats -->
    <div
      v-if="capStats.length > 0"
      class="border-b border-white/[0.07] px-[18px] py-3.5 max-[640px]:px-4"
    >
      <div class="mb-2.5 text-[12px] tracking-[0.1em] text-dim uppercase">
        能力产出 · {{ side === 'kaggle' ? 'Kaggle' : 'Colab' }}
      </div>
      <div
        v-for="row in capStats"
        :key="row.capability"
        class="flex items-center justify-between border-b border-white/[0.04] py-[5px] text-[12px] last:border-b-0"
      >
        <span :class="row.status === 'planned' ? 'text-dim' : 'text-fg-2'">
          {{ row.label }}<template v-if="row.status === 'planned'"> · 未开通</template>
        </span>
        <span class="mono text-[12px] text-fg-2">
          <template v-if="row.done || row.failed">
            <b class="font-medium text-ok">{{ row.done }}</b> 完成
            <template v-if="row.failed">
              · <i class="not-italic text-bad">{{ row.failed }}</i> 失败
            </template>
          </template>
          <em v-else class="not-italic text-dim">
            {{ row.status === 'planned' ? '规划中' : '—' }}
          </em>
        </span>
      </div>
    </div>

    <!-- Event feed -->
    <div
      class="flex-1 overflow-y-auto px-[18px] pt-2.5 pb-[18px] max-[980px]:overflow-visible max-[640px]:px-4"
      aria-live="polite"
    >
      <template v-if="sideEvents.length > 0">
        <div
          v-for="ev in sideEvents"
          :key="`${ev.t}|${ev.text}`"
          class="ev-new grid grid-cols-[44px_1fr] gap-2.5 border-b border-white/[0.04] py-2 text-[12px] max-[640px]:grid-cols-[38px_1fr] max-[640px]:gap-2"
        >
          <time class="mono pt-0.5 text-[12px] text-dim">{{ ev.t.slice(0, 5) }}</time>
          <div class="leading-[1.45] text-fg-2">
            <template v-for="parts in [splitEventText(ev.text)]" :key="ev.text">
              <b v-if="parts.head" class="font-semibold" :class="headColor(ev.cls)">{{ parts.head }}</b>
              {{ parts.tail }}
            </template>
            <small v-if="ev.sub" class="mt-px block text-[12px] leading-[1.55] text-dim">{{ ev.sub }}</small>
          </div>
        </div>
      </template>
      <div v-else class="py-6 text-center text-[12px] text-muted">暂无事件</div>
    </div>
  </aside>
</template>
