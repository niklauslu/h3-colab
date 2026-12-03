<script setup lang="ts">
import { computed } from 'vue'
import type { KaggleRun } from '@/types'
import { CAP_LABEL, hhmm, hum, humMin } from '@/utils/format'

const props = defineProps<{
  run: KaggleRun
}>()

const done = computed(() => props.run.done || 0)
const failed = computed(() => props.run.failed || 0)
const total = computed(() => props.run.total || 0)
const runJob = computed(() => (props.run.jobs || []).find((j) => j.state === 'running'))

const doneW = computed(() => (total.value ? (done.value / total.value) * 100 : 0))
const runW = computed(() =>
  total.value && runJob.value ? (Math.min(100, runJob.value.pct) / total.value) * 100 : 0,
)

const capTag = computed(() => {
  const base = CAP_LABEL[props.run.capability || 'video'] || '生视频'
  return props.run.profile ? `${base} · ${props.run.profile}` : base
})

const hintLeft = computed(() => {
  const pushed = (props.run.pushed_at || '').slice(11, 16)
  let s = pushed ? `${pushed} 推送` : ''
  if (props.run.started_at) s += ` · ${props.run.started_at} RUNNING`
  return s
})

const showRefs = computed(() => Boolean(props.run.refs) || (props.run.capability || 'video') === 'video')

const badgeInfo = computed(() => {
  const r = props.run
  const st = r.status || ''
  if (r.frozen) {
    if (r.trunc) return { cls: 'badge badge-bad', text: '被截断 · 已接棒', dot: false }
    if (st === 'COMPLETE') return { cls: 'badge badge-ok', text: '完成', dot: false }
    if (st === '—' || !st) return { cls: 'badge', text: '历史', dot: false }
    return { cls: 'badge', text: st, dot: false }
  }
  if (st === 'RUNNING') return { cls: 'badge', text: '运行中', dot: true }
  if (st === 'QUEUED') return { cls: 'badge badge-info', text: '排队', dot: false }
  if (st === 'COMPLETE') return { cls: 'badge badge-ok', text: '完成', dot: false }
  if (st === 'ERROR') return { cls: 'badge badge-bad', text: '失败', dot: false }
  if (st.startsWith('CANCEL')) return { cls: 'badge badge-bad', text: '被截断 · 自动补做中', dot: false }
  return { cls: 'badge', text: '等待…', dot: false }
})
</script>

<template>
  <div
    class="mb-5 grid grid-cols-[1fr_auto] items-end gap-4 rounded-[14px] bg-surface shadow-[0_0_0_1px_rgba(255,255,255,0.07),0_8px_24px_-12px_rgba(0,0,0,0.35)] max-[640px]:grid-cols-1 max-[640px]:p-4"
    :class="run.frozen ? 'mb-3 px-[22px] pt-3.5 pb-4 opacity-72' : 'px-[22px] pt-[18px] pb-5'"
  >
    <div>
      <div class="mb-2 flex flex-wrap items-center gap-2.5">
        <span :class="badgeInfo.cls">
          <span v-if="badgeInfo.dot" class="dot dot-run" />
          {{ badgeInfo.text }}
        </span>
        <span class="badge badge-info">{{ capTag }}</span>
        <span class="mono break-all text-[14px] text-fg">
          <template v-if="run.frozen">{{ run.slug }}</template>
          <a
            v-else
            :href="`https://www.kaggle.com/code/${run.slug}`"
            target="_blank"
            rel="noreferrer"
            class="border-b border-dotted border-dim text-inherit no-underline hover:border-fg"
          >
            {{ run.slug }}
          </a>
        </span>
      </div>

      <div class="mt-1 flex flex-wrap gap-[18px] text-[12px] text-muted">
        <span>机型 <b class="font-medium text-fg-2">T4 × 2</b></span>
        <span>已运行 <b class="num font-medium text-fg-2">{{ hum(run.elapsed_sec) }}</b></span>
        <span v-if="run.timeout">
          timeout 上限 <b class="num font-medium text-fg-2">{{ run.timeout }}s</b>
        </span>
        <span v-if="showRefs">
          参考图 <b class="font-medium text-fg-2">{{ run.refs || 0 }} 张</b>
        </span>
      </div>
    </div>

    <div class="text-right max-[640px]:text-left">
      <div class="num text-[30px] leading-[1.1] font-semibold tracking-[-0.02em]">
        {{ done + failed }}<small class="ml-0.5 text-[14px] font-medium text-dim">/ {{ total }}</small>
      </div>
      <div class="mt-0.5 text-[12px] text-muted">
        已完成 · 平均 <span class="num">{{ humMin(run.avg_s) }}</span>/条
      </div>
    </div>

    <div
      class="col-span-full flex h-1.5 overflow-hidden rounded-[3px] bg-surface-2"
      role="progressbar"
      :aria-valuenow="Math.round(doneW + runW)"
      aria-valuemin="0"
      aria-valuemax="100"
      aria-label="总进度"
    >
      <i class="block h-full bg-ok transition-[width] duration-400" :style="{ width: `${doneW}%` }" />
      <i class="track-run block h-full transition-[width] duration-400" :style="{ width: `${runW}%` }" />
    </div>

    <div class="col-span-full -mt-1 flex justify-between text-[12px] text-muted max-[640px]:flex-col max-[640px]:gap-0.5">
      <span>{{ hintLeft }}</span>
      <span class="text-fg-2">
        <template v-if="run.status === 'RUNNING' && total - done - failed > 0 && run.avg_s > 0">
          预计 <b class="num">{{ hhmm(run.eta_sec) }}</b> 全部完成（剩 {{ total - done - failed }} 条 ≈
          {{ hum(run.eta_sec) }}）
        </template>
        <template v-else-if="run.status === 'RUNNING'">外推中…（首条完成后可得条均）</template>
        <template v-else-if="run.frozen && run.summary">{{ run.summary }}</template>
      </span>
    </div>
  </div>
</template>
