<script setup lang="ts">
import { computed, ref } from 'vue'
import type { DashCapability, Platform } from '@/types'
import { CAP_CMD, copyToClipboard } from '@/utils/format'

const props = defineProps<{
  platform: Platform
  capabilities: DashCapability[]
  selected: string
}>()

const emit = defineEmits<{
  select: [cap: string]
}>()

const copyLabel = ref('复制命令')

const items = computed(() => {
  const list = props.capabilities.filter((c) => c.platform === props.platform)
  return [
    { capability: 'all', label: '全部', status: 'ready' as const },
    ...list.map((c) => ({ capability: c.capability, label: c.label, status: c.status })),
  ]
})

async function handleCopy() {
  const cmds = CAP_CMD[props.platform] || {}
  const key = props.selected === 'all' ? Object.keys(cmds)[0] : props.selected
  const cmd = cmds[key] || ''
  if (!cmd) {
    copyLabel.value = '能力未开通'
    window.setTimeout(() => {
      copyLabel.value = '复制命令'
    }, 1500)
    return
  }
  const ok = await copyToClipboard(cmd)
  copyLabel.value = ok ? '✓ 已复制' : '复制失败'
  window.setTimeout(() => {
    copyLabel.value = '复制命令'
  }, 1500)
}
</script>

<template>
  <div
    class="flex flex-wrap gap-2 pb-3.5"
    role="group"
    :aria-label="platform === 'kaggle' ? 'Kaggle 能力筛选' : 'Colab 能力筛选'"
  >
    <button
      v-for="item in items"
      :key="item.capability"
      type="button"
      :disabled="item.status === 'planned'"
      :aria-pressed="selected === item.capability"
      :title="item.status === 'planned' ? '规划中, 暂无可用命令' : undefined"
      class="inline-flex items-center gap-1.5 rounded-full border px-3 py-[5px] text-[12px] transition-colors"
      :class="
        item.status === 'planned'
          ? 'cursor-not-allowed border-white/[0.07] bg-surface text-muted opacity-45'
          : selected === item.capability
            ? 'border-accent bg-accent/[0.14] text-accent'
            : 'border-white/[0.07] bg-surface text-muted hover:text-fg'
      "
      @click="emit('select', item.capability)"
    >
      {{ item.label }}<template v-if="item.status === 'planned'"> · 规划中</template>
    </button>

    <button
      type="button"
      class="ml-auto inline-flex items-center gap-1.5 rounded-full border border-dashed border-white/[0.07] bg-surface px-3 py-[5px] text-[12px] text-dim transition-colors hover:border-solid hover:text-fg"
      title="复制当前选中能力的 h3ctl 命令(只读, 不执行)"
      @click="handleCopy"
    >
      {{ copyLabel }}
    </button>
  </div>
</template>
