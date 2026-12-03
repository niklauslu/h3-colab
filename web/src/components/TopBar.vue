<script setup lang="ts">
import type { Platform } from '@/types'

defineProps<{
  brandSub: string
  tab: Platform
  kaggleDot: 'run' | 'live' | ''
  colabDot: 'run' | 'live' | ''
  syncText: string
  clock: string
}>()

const emit = defineEmits<{
  selectTab: [tab: Platform]
}>()

function dotClass(state: 'run' | 'live' | '') {
  if (state === 'run') return 'dot dot-run'
  if (state === 'live') return 'dot dot-live'
  return 'dot'
}
</script>

<template>
  <header
    data-od-id="topbar"
    class="grid grid-cols-[1fr_auto] items-center gap-6 border-b border-white/[0.07] bg-gradient-to-b from-[#0b0c0e] to-bg px-6 py-2.5 max-[640px]:grid-cols-1 max-[640px]:gap-2.5 max-[640px]:px-4"
  >
    <div class="flex items-center gap-3">
      <div
        class="grid h-[26px] w-[26px] place-items-center rounded-[7px] bg-surface-2 text-accent shadow-[inset_0_1px_0_rgba(255,255,255,0.06),inset_0_-1px_0_rgba(0,0,0,0.4),0_0_0_1px_rgba(255,255,255,0.05)]"
        aria-hidden="true"
      >
        <svg
          class="h-[15px] w-[15px]"
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          stroke-width="2"
          stroke-linecap="round"
          stroke-linejoin="round"
        >
          <path d="M4 4h16v12H4z" />
          <path d="M4 9h16" />
          <path d="M8 20h8" />
        </svg>
      </div>
      <div>
        <h1 class="m-0 text-[15px] font-semibold tracking-[0.02em]">H3 看板</h1>
        <div class="-mt-0.5 text-[12px] text-muted">{{ brandSub }}</div>
      </div>
    </div>

    <div class="flex items-center gap-[22px] max-[640px]:w-full max-[640px]:justify-between">
      <div
        class="flex gap-0.5 rounded-[10px] bg-surface p-[3px] shadow-[0_0_0_1px_rgba(255,255,255,0.07)]"
        role="tablist"
        aria-label="出片线路"
      >
        <button
          role="tab"
          type="button"
          :aria-selected="tab === 'kaggle'"
          class="flex items-center gap-[7px] rounded-[7px] border-0 px-3.5 py-1.5 text-[12px] font-medium tracking-[0.02em] transition-colors"
          :class="
            tab === 'kaggle'
              ? 'bg-surface-2 text-fg shadow-[inset_0_1px_0_rgba(255,255,255,0.07),0_0_0_1px_rgba(255,255,255,0.13)]'
              : 'bg-transparent text-muted hover:text-fg'
          "
          @click="emit('selectTab', 'kaggle')"
        >
          <span :class="dotClass(kaggleDot)" />Kaggle
        </button>
        <button
          role="tab"
          type="button"
          :aria-selected="tab === 'colab'"
          class="flex items-center gap-[7px] rounded-[7px] border-0 px-3.5 py-1.5 text-[12px] font-medium tracking-[0.02em] transition-colors"
          :class="
            tab === 'colab'
              ? 'bg-surface-2 text-fg shadow-[inset_0_1px_0_rgba(255,255,255,0.07),0_0_0_1px_rgba(255,255,255,0.13)]'
              : 'bg-transparent text-muted hover:text-fg'
          "
          @click="emit('selectTab', 'colab')"
        >
          <span :class="dotClass(colabDot)" />Colab
        </button>
      </div>

      <div class="flex items-baseline gap-2.5 text-[12px] text-muted">
        <span class="inline-flex items-center gap-[5px] text-[12px] text-dim">
          <svg
            class="h-3.5 w-3.5 flex-none stroke-current"
            viewBox="0 0 24 24"
            fill="none"
            stroke-width="1.7"
            stroke-linecap="round"
            stroke-linejoin="round"
          >
            <path d="M21 12a9 9 0 1 1-3-6.7" />
            <path d="M21 3v6h-6" />
          </svg>
          <span>{{ syncText }}</span>
        </span>
        <strong class="num text-[14px] font-medium text-fg">{{ clock }}</strong>
      </div>
    </div>
  </header>
</template>
