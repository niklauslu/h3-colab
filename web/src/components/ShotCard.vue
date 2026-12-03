<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { DashJob } from '@/types'
import { RING_C, mb, previewQueryURL, previewURL } from '@/utils/format'

const props = defineProps<{
  job: DashJob
  nowMs: number
}>()

const imgFailed = ref(false)
const lastFailAt = ref(0)
const retryBust = ref(0)

// 预览图 404 时每 15s 静默重试
watch(
  () => props.nowMs,
  (now) => {
    if (imgFailed.value && now - lastFailAt.value > 15000) {
      lastFailAt.value = now
      retryBust.value = now
    }
  },
)

watch(
  () => props.job.preview,
  () => {
    imgFailed.value = false
    retryBust.value = 0
  },
)

const isImage = computed(() => (props.job.capability || 'video') === 'image')

const durText = computed(() => {
  if (isImage.value) {
    const w = props.job.width || 1024
    const h = props.job.height || 1024
    return `${w}×${h}${props.job.mode === 'edit' ? ' · edit' : ' · 1 张'}`
  }
  return `${props.job.duration || '?'}s · ${props.job.frames || '?'}f`
})

const linkHref = computed(() => {
  if (isImage.value) return props.job.preview ? previewQueryURL(props.job.preview) : ''
  return props.job.mp4 ? previewQueryURL(props.job.mp4) : ''
})

const imgSrc = computed(() => (props.job.preview ? previewURL(props.job.preview, retryBust.value || undefined) : ''))

const ringOffset = computed(() =>
  (RING_C * (1 - Math.min(100, props.job.pct || 0) / 100)).toFixed(1),
)

const barWidth = computed(() => {
  if (props.job.state === 'done' || props.job.state === 'failed') return '100%'
  if (props.job.state === 'running') return `${Math.min(100, props.job.pct || 0)}%`
  return '0%'
})

const barColor = computed(() => {
  if (props.job.state === 'done') return 'bg-ok'
  if (props.job.state === 'failed') return 'bg-bad'
  return 'bg-accent'
})

function onImgError() {
  imgFailed.value = true
  lastFailAt.value = Date.now()
}

function onImgLoad() {
  imgFailed.value = false
}
</script>

<template>
  <div
    class="relative overflow-hidden rounded-[10px] bg-surface shadow-[0_0_0_1px_rgba(255,255,255,0.07)] transition-all duration-150 hover:-translate-y-px hover:shadow-[0_0_0_1px_rgba(255,255,255,0.13),0_10px_30px_-14px_rgba(0,0,0,0.5)]"
  >
    <!-- DONE -->
    <template v-if="job.state === 'done'">
      <component
        :is="linkHref ? 'a' : 'div'"
        :href="linkHref || undefined"
        :target="linkHref ? '_blank' : undefined"
        :rel="linkHref ? 'noreferrer' : undefined"
        :title="linkHref ? (isImage ? '点开看原图' : '点开审片') : undefined"
        class="relative grid aspect-[9/16] place-items-center overflow-hidden bg-sidebar text-inherit no-underline"
        :class="{ 'thumb-skel': imgFailed }"
      >
        <img
          v-if="imgSrc"
          v-show="!imgFailed"
          :src="imgSrc"
          :alt="isImage ? `${job.name} 生成图` : `${job.name} 中段预览帧`"
          class="block h-full w-full object-cover"
          @error="onImgError"
          @load="onImgLoad"
        />
        <span
          v-if="!imgSrc || imgFailed"
          class="flex flex-col items-center gap-2 text-[22px] font-semibold tracking-[-0.01em] text-dim"
        >
          <svg
            class="h-5 w-5 stroke-dim"
            viewBox="0 0 24 24"
            fill="none"
            stroke-width="1.6"
            stroke-linecap="round"
            stroke-linejoin="round"
          >
            <circle cx="12" cy="12" r="9" />
            <path d="M12 7v5l3 2" />
          </svg>
          {{ job.name }}
        </span>
        <span class="pointer-events-none absolute top-2 right-2 left-2 flex items-center justify-between">
          <span class="mono rounded-[5px] bg-bg/[0.78] px-[7px] py-0.5 text-[12px] font-semibold tracking-[0.04em] text-ok backdrop-blur-[6px]">
            ✓ {{ Math.round(job.elapsed_s) }}s
          </span>
          <span
            v-if="job.size_b"
            class="mono rounded-[5px] bg-bg/[0.78] px-[7px] py-0.5 text-[12px] font-semibold tracking-[0.04em] text-fg-2 backdrop-blur-[6px]"
          >
            {{ mb(job.size_b) }}
          </span>
        </span>
      </component>

      <div class="grid gap-1 px-2.5 pt-[9px] pb-2.5 leading-[1.4] max-[640px]:px-2 max-[640px]:pt-[7px] max-[640px]:pb-2">
        <div class="flex items-baseline justify-between">
          <span class="text-[13px] font-semibold tracking-[0.02em]">{{ job.name }}</span>
          <span class="num text-[12px] text-muted">{{ durText }}</span>
        </div>
        <div class="flex justify-between text-[12px] text-dim max-[640px]:flex-wrap max-[640px]:gap-y-0.5">
          <span class="num">seed {{ job.seed || '—' }}</span>
          <span>{{ job.done_at || '' }}</span>
        </div>
      </div>
    </template>

    <!-- RUNNING -->
    <template v-else-if="job.state === 'running'">
      <div class="thumb-skel relative grid aspect-[9/16] place-items-center overflow-hidden bg-sidebar">
        <div class="flex flex-col items-center gap-1.5">
          <svg class="h-[54px] w-[54px] -rotate-90" viewBox="0 0 54 54" aria-hidden="true">
            <circle cx="27" cy="27" r="23" fill="none" stroke="rgba(255,255,255,0.08)" stroke-width="4" />
            <circle
              cx="27"
              cy="27"
              r="23"
              fill="none"
              stroke="var(--accent)"
              stroke-width="4"
              stroke-linecap="round"
              :stroke-dasharray="RING_C"
              :stroke-dashoffset="ringOffset"
              class="transition-[stroke-dashoffset] duration-600 ease-linear"
            />
          </svg>
          <span class="mono text-[12px] text-accent">{{ Math.round(job.pct) }}%</span>
          <span class="text-[12px] text-dim">估 {{ Math.round(job.elapsed_s) }}s / {{ Math.round(job.est_s) }}s</span>
        </div>
        <span class="pointer-events-none absolute top-2 right-2 left-2 flex items-center justify-between">
          <span class="mono rounded-[5px] bg-bg/[0.78] px-[7px] py-0.5 text-[12px] font-semibold tracking-[0.04em] text-accent backdrop-blur-[6px]">
            进行中
          </span>
        </span>
      </div>

      <div class="grid gap-1 px-2.5 pt-[9px] pb-2.5 leading-[1.4] max-[640px]:px-2 max-[640px]:pt-[7px] max-[640px]:pb-2">
        <div class="flex items-baseline justify-between">
          <span class="text-[13px] font-semibold tracking-[0.02em]">{{ job.name }}</span>
          <span class="num text-[12px] text-muted">{{ durText }}</span>
        </div>
        <div class="flex justify-between text-[12px] text-dim">
          <span class="num">seed {{ job.seed || '—' }}</span>
          <span>{{ job.start_at || '' }} 开始</span>
        </div>
      </div>
    </template>

    <!-- FAILED -->
    <template v-else-if="job.state === 'failed'">
      <div class="relative grid aspect-[9/16] place-items-center overflow-hidden bg-sidebar">
        <span class="flex flex-col items-center gap-2 text-[22px] font-semibold tracking-[-0.01em] text-dim">
          <svg
            class="h-5 w-5 stroke-dim"
            viewBox="0 0 24 24"
            fill="none"
            stroke-width="1.6"
            stroke-linecap="round"
            stroke-linejoin="round"
          >
            <circle cx="12" cy="12" r="9" />
            <path d="M9 9l6 6M15 9l-6 6" />
          </svg>
          {{ job.name }}
        </span>
        <span class="pointer-events-none absolute top-2 right-2 left-2 flex items-center justify-between">
          <span class="mono rounded-[5px] bg-bg/[0.78] px-[7px] py-0.5 text-[12px] font-semibold tracking-[0.04em] text-bad backdrop-blur-[6px]">
            失败
          </span>
          <span
            v-if="job.err_text"
            :title="job.err_text"
            class="mono rounded-[5px] bg-bg/[0.78] px-[7px] py-0.5 text-[12px] font-semibold tracking-[0.04em] text-fg-2 backdrop-blur-[6px]"
          >
            {{ job.err_text.slice(0, 12) }}
          </span>
        </span>
      </div>

      <div class="grid gap-1 px-2.5 pt-[9px] pb-2.5 leading-[1.4] max-[640px]:px-2 max-[640px]:pt-[7px] max-[640px]:pb-2">
        <div class="flex items-baseline justify-between">
          <span class="text-[13px] font-semibold tracking-[0.02em]">{{ job.name }}</span>
          <span class="num text-[12px] text-muted">{{ durText }}</span>
        </div>
        <div class="flex justify-between text-[12px] text-dim">
          <span class="num">seed {{ job.seed || '—' }}</span>
          <span class="text-bad">{{ job.err_text || '失败' }}</span>
        </div>
      </div>
    </template>

    <!-- QUEUED -->
    <template v-else>
      <div class="relative grid aspect-[9/16] place-items-center overflow-hidden bg-sidebar">
        <span class="flex flex-col items-center gap-2 text-[22px] font-semibold tracking-[-0.01em] text-dim">
          <svg
            class="h-5 w-5 stroke-dim"
            viewBox="0 0 24 24"
            fill="none"
            stroke-width="1.6"
            stroke-linecap="round"
            stroke-linejoin="round"
          >
            <circle cx="12" cy="12" r="9" />
            <path d="M12 7v5l3 2" />
          </svg>
          {{ job.name }}
        </span>
      </div>

      <div class="grid gap-1 px-2.5 pt-[9px] pb-2.5 leading-[1.4] max-[640px]:px-2 max-[640px]:pt-[7px] max-[640px]:pb-2">
        <div class="flex items-baseline justify-between">
          <span class="text-[13px] font-semibold tracking-[0.02em]">{{ job.name }}</span>
          <span class="num text-[12px] text-muted">{{ durText }}</span>
        </div>
        <div class="flex justify-between text-[12px] text-dim">
          <span class="num">seed {{ job.seed || '—' }}</span>
          <span class="mono rounded-[5px] bg-bg/[0.78] px-[7px] py-0.5 text-[12px] font-semibold text-dim">排队</span>
        </div>
      </div>
    </template>

    <!-- bottom progress bar -->
    <div class="absolute right-0 bottom-0 left-0 h-[3px] bg-white/[0.06]">
      <i
        class="block h-full transition-[width] duration-600 ease-linear"
        :class="barColor"
        :style="{ width: barWidth }"
      />
    </div>
  </div>
</template>
