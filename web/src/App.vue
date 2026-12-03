<script setup lang="ts">
import { useDashboard } from '@/composables/useDashboard'
import TopBar from '@/components/TopBar.vue'
import KagglePane from '@/components/KagglePane.vue'
import ColabPane from '@/components/ColabPane.vue'
import HistoryPane from '@/components/HistoryPane.vue'
import SidebarPanel from '@/components/SidebarPanel.vue'

const {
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
} = useDashboard()
</script>

<template>
  <div class="grid min-h-screen grid-rows-[auto_1fr] bg-bg text-fg max-[980px]:block max-[980px]:h-auto">
    <TopBar
      :brand-sub="brandSub"
      :tab="tab"
      :kaggle-dot="kaggleDot"
      :colab-dot="colabDot"
      :sync-text="syncText"
      :clock="clock"
      @select-tab="selectTab"
    />

    <main
      class="grid min-h-0"
      :class="isHistory ? 'grid-cols-1' : 'grid-cols-[1fr_300px] max-[980px]:grid-cols-1'"
    >
      <KagglePane
        v-if="!isHistory && tab === 'kaggle'"
        :kaggle="state.kaggle"
        :capabilities="state.capabilities"
        :selected-cap="capFilter.kaggle"
        :now-ms="nowMs"
        @select-cap="(c) => setCapFilter('kaggle', c)"
        @open-history="go('/history')"
      />

      <ColabPane
        v-else-if="!isHistory && tab === 'colab'"
        :views="state.colab"
        :capabilities="state.capabilities"
        :selected-cap="capFilter.colab"
        :now-ms="nowMs"
        @select-cap="(c) => setCapFilter('colab', c)"
      />

      <HistoryPane
        v-else
        :runs="state.kaggle.runs"
        :now-ms="nowMs"
        @back="go('/')"
      />

      <SidebarPanel
        v-if="!isHistory"
        :side="tab"
        :kaggle="state.kaggle"
        :colab="state.colab"
        :capabilities="state.capabilities"
        :events="state.events"
        :retry-remain-sec="retryRemainSec"
      />
    </main>
  </div>
</template>
