<script setup lang="ts">
import { computed } from 'vue'
import type { ColabJob, ColabView, DashCapability } from '@/types'
import { CAP_LABEL, RING_C, clip, hum, mb, previewQueryURL, previewURL } from '@/utils/format'
import CapFilterBar from './CapFilterBar.vue'

const props = defineProps<{
  views: ColabView[]
  capabilities: DashCapability[]
  selectedCap: string
  nowMs: number
}>()

const emit = defineEmits<{
  selectCap: [cap: string]
}>()

const liveJobs = computed(() => {
  const out: Array<{ session: string; job: ColabJob }> = []
  for (const v of props.views || []) {
    if (!v.tunnel_up) continue
    for (const j of v.jobs || []) {
      if (props.selectedCap !== 'all' && j.capability !== props.selectedCap) continue
      out.push({ session: v.session, job: j })
    }
  }
  return out
})

function sessionDot(v: ColabView) {
  if (!v.tunnel_up) return 'dot'
  return (v.jobs || []).some((j) => j.state === 'running') ? 'dot dot-run' : 'dot dot-live'
}

function phaseBadge(v: ColabView) {
  if (!v.tunnel_up) return { cls: 'badge badge-bad', text: '离线' }
  if (v.phase === 'ready') return { cls: 'badge badge-info', text: 'ready' }
  if (v.phase === 'degraded' || v.phase === 'failed' || v.phase === '外壳无响应') {
    return { cls: 'badge badge-bad', text: v.phase }
  }
  return { cls: 'badge', text: v.phase || '…' }
}

function openedAge(started: string) {
  if (!started) return ''
  return hum((props.nowMs - new Date(started).getTime()) / 1000)
}

function rowMeta(j: ColabJob) {
  const cap = j.capability || 'video'
  const isImage = cap === 'image'
  const isVsr = cap === 'vsr'
  const res = j.width && j.height ? `${j.width}×${j.height}` : ''
  const small = [CAP_LABEL[cap] || cap, j.mode, j.prompt].filter(Boolean).join(' · ')

  let l1 = ''
  let l2 = ''
  let off = RING_C
  let stroke = 'var(--accent)'

  if (j.state === 'running') {
    l1 = '运行中'
    l2 = `${Math.round(j.pct)}% · ${Math.round(j.elapsed_s)}s`
    off = RING_C * (1 - Math.min(100, j.pct) / 100)
  } else if (j.state === 'queued') {
    l1 = '排队'
    l2 = '—'
  } else if (j.state === 'done') {
    const durSize = `${Math.round(j.elapsed_s)}s${j.size_b ? ` · ${mb(j.size_b)}` : ''}`
    off = 0
    stroke = 'var(--ok)'
    if (isVsr) {
      l1 =
        j.src_width && j.src_height && res
          ? `${j.src_width}×${j.src_height} → ${res}`
          : res
            ? `超分至 ${res}`
            : '超分完成'
      l2 = `音轨已回混 · ${durSize}`
    } else if (isImage) {
      l1 = res ? `生图 ${res} · 1 张` : '生图完成 · 1 张'
      l2 = durSize
    } else {
      l1 = `完成 · ${j.frames || '?'}f`
      l2 = durSize
    }
  } else if (j.state === 'failed') {
    l1 = '失败'
    l2 = clip(j.error, 18)
  } else {
    l1 = '已取消'
    l2 = `${Math.round(j.elapsed_s)}s`
  }

  const showThumb = j.state === 'done' && (isImage || isVsr) && Boolean(j.preview)
  const thumbHref = j.mp4 ? previewQueryURL(j.mp4) : previewURL(j.preview)
  const thumbSrc = previewURL(j.preview)
  const barWidth = j.state === 'running' ? Math.min(100, j.pct) : j.state === 'done' ? 100 : 0

  return { isImage, small, l1, l2, off: off.toFixed(1), stroke, showThumb, thumbHref, thumbSrc, barWidth }
}
</script>

<template>
  <section
    class="overflow-y-auto px-6 pt-5 pb-7 max-[980px]:overflow-visible max-[640px]:px-4 max-[640px]:pt-4 max-[640px]:pb-6"
    role="tabpanel"
  >
    <CapFilterBar
      platform="colab"
      :capabilities="capabilities"
      :selected="selectedCap"
      @select="(c) => emit('selectCap', c)"
    />

    <!-- Sessions -->
    <div
      v-for="v in views"
      :key="v.session"
      class="mb-4 grid grid-cols-[1fr_auto] items-center gap-3.5 rounded-[10px] bg-surface px-[18px] py-3.5 shadow-[0_0_0_1px_rgba(255,255,255,0.07)]"
    >
      <div>
        <div class="flex items-center gap-2.5 font-semibold">
          <span :class="sessionDot(v)" />
          会话 <span class="mono">{{ v.session }}</span>
          <span v-if="v.capability" class="badge badge-info">{{ CAP_LABEL[v.capability] || v.capability }}</span>
          <span :class="phaseBadge(v).cls">{{ phaseBadge(v).text }}</span>
        </div>
        <div class="mt-[3px] flex flex-wrap gap-4 text-[12px] text-muted">
          <template v-if="v.tunnel_up">
            <span>隧道 <b class="num font-medium text-fg-2">UP :{{ v.port }}</b></span>
          </template>
          <template v-else>
            <span>隧道 <b class="font-medium text-fg-2">DOWN</b></span>
            <span class="num text-dim">h3ctl up &lt;档案&gt; &lt;会话&gt;</span>
          </template>
          <span v-if="v.weights">权重 <b class="font-medium text-fg-2">{{ v.weights }}</b></span>
          <span v-if="v.started">已开 <b class="num font-medium text-fg-2">{{ openedAge(v.started) }}</b></span>
        </div>
        <div v-if="v.err" class="mt-[3px] text-[12px] text-bad">{{ v.err }}</div>
      </div>

      <span
        v-if="v.tunnel_up && v.gpu"
        class="mono inline-flex items-center gap-1.5 rounded-[7px] bg-surface-2 px-2.5 py-[5px] text-[12px] text-fg-2 shadow-[inset_0_1px_0_rgba(255,255,255,0.05)]"
      >
        <svg
          class="h-3.5 w-3.5 flex-none stroke-current"
          viewBox="0 0 24 24"
          fill="none"
          stroke-width="1.7"
          stroke-linecap="round"
          stroke-linejoin="round"
        >
          <rect x="3" y="6" width="18" height="12" rx="2" />
          <path d="M7 18v3M12 18v3M17 18v3M7 3v3M12 3v3M17 3v3" />
        </svg>
        {{ v.gpu.split('-')[0] }}{{ v.load ? ` · ${v.load}%` : '' }}
      </span>
    </div>

    <!-- Job queue -->
    <div v-if="liveJobs.length > 0">
      <div class="mb-3 flex items-center justify-between">
        <h2 class="m-0 text-[12px] font-semibold tracking-[0.08em] text-muted uppercase">任务队列</h2>
        <div class="text-[12px] text-dim">2s 刷新 · 生图 / 生视频 / 超分</div>
      </div>

      <div class="grid gap-2" data-od-id="job-list">
        <div
          v-for="{ session, job } in liveJobs"
          :key="`${session}:${job.id}`"
          class="grid grid-cols-[56px_1fr_230px] items-center gap-3.5 rounded-[10px] bg-surface px-3.5 py-2.5 max-[980px]:grid-cols-1 max-[640px]:gap-2.5 max-[640px]:px-3"
          :class="
            job.state === 'running'
              ? 'shadow-[0_0_0_1px_rgba(245,181,68,0.35)]'
              : 'shadow-[0_0_0_1px_rgba(255,255,255,0.07)]'
          "
        >
          <template v-for="m in [rowMeta(job)]" :key="job.id">
            <a
              v-if="m.showThumb"
              :href="m.thumbHref"
              target="_blank"
              rel="noreferrer"
              :title="m.isImage ? '点开看生成图' : '点开审片'"
              class="block h-11 w-11 overflow-hidden rounded-[6px] bg-surface-2 hover:opacity-80"
            >
              <img :src="m.thumbSrc" :alt="job.name" class="block h-full w-full object-cover" />
            </a>
            <svg v-else class="h-11 w-11 -rotate-90" viewBox="0 0 54 54" aria-hidden="true">
              <circle cx="27" cy="27" r="23" fill="none" stroke="rgba(255,255,255,0.08)" stroke-width="4" />
              <circle
                cx="27"
                cy="27"
                r="23"
                fill="none"
                :stroke="m.stroke"
                stroke-width="4"
                stroke-linecap="round"
                :stroke-dasharray="RING_C"
                :stroke-dashoffset="m.off"
              />
            </svg>

            <div class="min-w-0 font-semibold">
              {{ job.name }}
              <small class="mt-px block max-w-[60ch] truncate text-[12px] font-normal text-dim">
                {{ m.small }}
              </small>
            </div>

            <div class="grid gap-[5px]">
              <div class="flex justify-between gap-3 whitespace-nowrap text-[12px] text-muted">
                <span
                  class="truncate"
                  :class="job.state === 'failed' ? 'text-bad' : job.state === 'cancelled' ? 'text-dim' : ''"
                >
                  {{ m.l1 }}
                </span>
                <span
                  class="num"
                  :class="job.state === 'done' ? 'text-ok' : job.state === 'queued' ? 'text-dim' : 'text-fg-2'"
                >
                  {{ m.l2 }}
                </span>
              </div>
              <div class="h-[5px] overflow-hidden rounded-[3px] bg-surface-2">
                <i
                  class="block h-full rounded-[3px] transition-[width] duration-600 ease-linear"
                  :class="job.state === 'done' ? 'bg-ok' : 'bg-accent'"
                  :style="{ width: `${m.barWidth}%` }"
                />
              </div>
            </div>
          </template>
        </div>
      </div>
    </div>

    <!-- Empty -->
    <div v-if="!views.length" class="px-6 py-12 text-center text-muted">
      <h3 class="m-0 mb-1.5 font-semibold text-fg">会话离线</h3>
      <p class="mx-auto mb-4 max-w-[44ch] text-[12px] leading-[1.6]">
        隧道未开。运行
        <code class="mono rounded bg-accent/[0.14] px-1.5 py-0.5 text-[12px] text-accent">
          h3ctl up &lt;档案&gt; &lt;会话&gt;
        </code>
        后，会话卡与生成队列会自动出现。
      </p>
      <code class="mono rounded bg-accent/[0.14] px-1.5 py-0.5 text-[12px] text-accent">
        h3ctl up h3turbo h3
      </code>
    </div>
  </section>
</template>
