<script setup lang="ts">
import { computed } from 'vue'
import type { DashCapability, KaggleView } from '@/types'
import { CAP_LABEL } from '@/utils/format'
import CapFilterBar from './CapFilterBar.vue'
import KaggleHeroCard from './KaggleHeroCard.vue'
import ShotCard from './ShotCard.vue'

const props = defineProps<{
  kaggle: KaggleView
  capabilities: DashCapability[]
  selectedCap: string
  nowMs: number
}>()

const emit = defineEmits<{
  selectCap: [cap: string]
  openHistory: []
}>()

const allRuns = computed(() => (props.kaggle?.runs || []).filter((r) => Boolean(r.slug)))

const isPlanned = computed(() => {
  if (props.selectedCap === 'all') return false
  const found = props.capabilities.find(
    (c) => c.platform === 'kaggle' && c.capability === props.selectedCap,
  )
  return found?.status === 'planned'
})

const activeRun = computed(() => {
  let active = null
  for (let i = allRuns.value.length - 1; i >= 0; i--) {
    if (!allRuns.value[i].frozen) {
      active = allRuns.value[i]
      break
    }
  }
  if (props.selectedCap !== 'all') {
    if (isPlanned.value) return null
    if (active && (active.capability || 'video') !== props.selectedCap) return null
  }
  return active
})
</script>

<template>
  <section
    class="overflow-y-auto px-6 pt-5 pb-7 max-[980px]:overflow-visible max-[640px]:px-4 max-[640px]:pt-4 max-[640px]:pb-6"
    role="tabpanel"
  >
    <div v-if="allRuns.length > 0" class="mb-3 flex justify-end">
      <a
        href="/history"
        class="border-b border-dotted border-dim text-[12px] text-muted no-underline transition-colors hover:border-fg hover:text-fg"
        @click.prevent="emit('openHistory')"
      >
        历史 {{ allRuns.length }} 条 →
      </a>
    </div>

    <CapFilterBar
      platform="kaggle"
      :capabilities="capabilities"
      :selected="selectedCap"
      @select="(c) => emit('selectCap', c)"
    />

    <div
      v-if="isPlanned"
      class="mb-4 rounded-[10px] border border-dashed border-white/[0.13] px-4 py-3 text-[12px] text-muted"
    >
      <b class="font-medium text-fg">{{ CAP_LABEL[selectedCap] || selectedCap }}：规划中</b><br />
      当前 Kaggle T4×2 线支持生视频与生图；该能力尚未实现，详见 docs/CAPABILITIES.md。
    </div>

    <KaggleHeroCard v-if="activeRun" :run="activeRun" />

    <div v-if="activeRun">
      <div class="mb-3 flex items-center justify-between" data-od-id="grid-head">
        <h2 class="m-0 text-[12px] font-semibold tracking-[0.08em] text-muted uppercase">分镜任务</h2>
        <div class="flex gap-3.5 text-[12px] text-dim">
          <span class="inline-flex items-center gap-[5px]"><span class="dot dot-live" />完成</span>
          <span class="inline-flex items-center gap-[5px]"><span class="dot dot-run" />进行中</span>
          <span class="inline-flex items-center gap-[5px]"><span class="dot" />排队</span>
        </div>
      </div>

      <div
        class="grid grid-cols-[repeat(auto-fill,minmax(148px,1fr))] gap-3.5 max-[640px]:grid-cols-[repeat(auto-fill,minmax(120px,1fr))] max-[640px]:gap-2.5"
        data-od-id="shot-grid"
      >
        <ShotCard
          v-for="j in activeRun.jobs || []"
          :key="j.name"
          :job="j"
          :now-ms="nowMs"
        />
      </div>
    </div>

    <div v-else class="px-6 py-12 text-center text-muted">
      <h3 class="m-0 mb-1.5 font-semibold text-fg">尚无批量任务</h3>
      <p class="mx-auto mb-4 max-w-[44ch] text-[12px] leading-[1.6]">
        跑一次
        <code class="mono rounded bg-accent/[0.14] px-1.5 py-0.5 text-[12px] text-accent">
          h3ctl kaggle gen --jobs …
        </code>
        推送后，这里会出现阶段卡、分镜卡与事件流。
      </p>
      <code class="mono rounded bg-accent/[0.14] px-1.5 py-0.5 text-[12px] text-accent">
        h3ctl kaggle gen --jobs tasks.json --name ep08 --resolution 480p
      </code>
    </div>
  </section>
</template>
