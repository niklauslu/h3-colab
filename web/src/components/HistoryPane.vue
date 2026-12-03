<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import type { KaggleRun } from '@/types'
import { hum } from '@/utils/format'
import ShotCard from './ShotCard.vue'

const PAGE_SIZE = 10

const props = defineProps<{
  runs: KaggleRun[]
  nowMs: number
}>()

const emit = defineEmits<{
  back: []
}>()

const page = ref(1)
const openSlug = ref<string | null>(null)

const orderedRuns = computed(() =>
  (props.runs || []).filter((r) => Boolean(r.slug)).slice().reverse(),
)

const totalPages = computed(() => Math.max(1, Math.ceil(orderedRuns.value.length / PAGE_SIZE)))

watch(totalPages, (p) => {
  if (page.value > p) page.value = p
})

const pageItems = computed(() =>
  orderedRuns.value.slice((page.value - 1) * PAGE_SIZE, page.value * PAGE_SIZE),
)

function goPage(p: number) {
  page.value = Math.min(totalPages.value, Math.max(1, p))
}

function toggleOpen(slug: string) {
  openSlug.value = openSlug.value === slug ? null : slug
}

function shortSlug(slug: string) {
  const i = slug.indexOf('/')
  return i >= 0 ? slug.slice(i + 1) : slug
}

function histBadge(r: KaggleRun) {
  const st = r.status || ''
  if (!r.frozen) {
    if (st === 'RUNNING' || st === 'QUEUED') return { cls: 'badge', text: '进行中', dot: true }
    if (st === 'COMPLETE') return { cls: 'badge badge-ok', text: '完成', dot: false }
    if (st === 'ERROR') return { cls: 'badge badge-bad', text: '失败', dot: false }
    if (st.startsWith('CANCEL')) return { cls: 'badge badge-bad', text: '被截断', dot: false }
    return { cls: 'badge', text: '等待…', dot: false }
  }
  if (r.trunc || st.startsWith('CANCEL')) return { cls: 'badge badge-bad', text: '被截断', dot: false }
  if (st === 'COMPLETE') return { cls: 'badge badge-ok', text: '完成', dot: false }
  if (st === 'ERROR') return { cls: 'badge badge-bad', text: '失败', dot: false }
  if (st && st !== '—') return { cls: 'badge', text: st, dot: false }
  return { cls: 'badge', text: '历史', dot: false }
}

function onKeyDown(e: KeyboardEvent) {
  const tag = (e.target as HTMLElement | null)?.tagName
  if (tag === 'INPUT' || tag === 'TEXTAREA') return
  if (e.key === 'ArrowLeft') goPage(page.value - 1)
  else if (e.key === 'ArrowRight') goPage(page.value + 1)
}

onMounted(() => window.addEventListener('keydown', onKeyDown))
onUnmounted(() => window.removeEventListener('keydown', onKeyDown))
</script>

<template>
  <section class="overflow-y-auto px-6 pt-5 pb-7 max-[980px]:overflow-visible max-[640px]:px-4">
    <div class="mb-3 flex items-center justify-between">
      <h2 class="m-0 text-[12px] font-semibold tracking-[0.08em] text-muted uppercase">Run 历史</h2>
      <a
        href="/"
        class="border-b border-dotted border-dim text-[12px] text-muted no-underline transition-colors hover:border-fg hover:text-fg"
        @click.prevent="emit('back')"
      >
        ← 返回看板
      </a>
    </div>

    <div v-if="orderedRuns.length > 0">
      <template v-for="r in pageItems" :key="r.slug">
        <div
          class="flex flex-wrap items-center gap-3.5 border-b border-white/[0.04] px-0.5 py-[9px] text-[12px] max-[640px]:gap-x-2.5 max-[640px]:gap-y-2"
        >
          <time class="mono flex-none text-[12px] text-dim">{{ (r.pushed_at || '').slice(5, 16) }}</time>
          <span class="font-semibold text-fg-2">{{ r.name || shortSlug(r.slug) }}</span>
          <span class="mono text-[12px] text-dim">{{ shortSlug(r.slug) }}</span>
          <span class="mono text-[12px] text-dim">
            <b class="font-medium text-fg-2">{{ r.done || 0 }}</b>/{{ r.total || 0 }} 完成
          </span>
          <span :class="histBadge(r).cls">
            <span v-if="histBadge(r).dot" class="dot dot-run" />
            {{ histBadge(r).text }}
          </span>
          <span class="mono text-[12px] text-dim">
            总耗时 {{ (r.elapsed_sec || 0) > 0 ? hum(r.elapsed_sec) : '—' }}
          </span>
          <span class="flex-1" />
          <button
            type="button"
            class="rounded-[6px] border-0 bg-surface-2 px-2.5 py-[3px] text-[12px] font-medium text-muted shadow-[0_0_0_1px_rgba(255,255,255,0.07)] transition-colors hover:text-fg"
            @click="toggleOpen(r.slug)"
          >
            {{ openSlug === r.slug ? '收起' : '查看' }}
          </button>
        </div>

        <div v-if="openSlug === r.slug" class="pt-3 pb-4">
          <div
            v-if="r.jobs && r.jobs.length > 0"
            class="grid grid-cols-[repeat(auto-fill,minmax(148px,1fr))] gap-3.5 max-[640px]:grid-cols-[repeat(auto-fill,minmax(120px,1fr))] max-[640px]:gap-2.5"
          >
            <ShotCard v-for="j in r.jobs" :key="j.name" :job="j" :now-ms="nowMs" />
          </div>
          <div v-else class="py-3.5 text-center text-[12px] text-muted">
            无分镜明细（仅补做接棒时冻结的 run 会留明细）
          </div>
        </div>
      </template>
    </div>

    <div v-else class="px-6 py-12 text-center text-muted">
      <h3 class="m-0 mb-1.5 font-semibold text-fg">还没有历史记录</h3>
      <p class="mx-auto mb-4 max-w-[44ch] text-[12px] leading-[1.6]">
        每次
        <code class="mono rounded bg-accent/[0.14] px-1.5 py-0.5 text-[12px] text-accent">
          h3ctl kaggle gen
        </code>
        推送都会在这里留档，跑一次就有了。
      </p>
      <code class="mono rounded bg-accent/[0.14] px-1.5 py-0.5 text-[12px] text-accent">
        h3ctl kaggle gen --jobs tasks.json --name ep08 --resolution 480p
      </code>
    </div>

    <div v-if="totalPages > 1" class="flex items-center justify-center gap-3 pt-4">
      <button
        type="button"
        :disabled="page <= 1"
        aria-label="上一页(←)"
        class="rounded-[7px] border-0 bg-surface px-3.5 py-[5px] text-[12px] font-medium text-muted shadow-[0_0_0_1px_rgba(255,255,255,0.07)] transition-colors hover:not-disabled:text-fg disabled:cursor-default disabled:opacity-35"
        @click="goPage(page - 1)"
      >
        ‹
      </button>
      <span class="num text-[12px] text-fg-2">{{ page }} / {{ totalPages }}</span>
      <button
        type="button"
        :disabled="page >= totalPages"
        aria-label="下一页(→)"
        class="rounded-[7px] border-0 bg-surface px-3.5 py-[5px] text-[12px] font-medium text-muted shadow-[0_0_0_1px_rgba(255,255,255,0.07)] transition-colors hover:not-disabled:text-fg disabled:cursor-default disabled:opacity-35"
        @click="goPage(page + 1)"
      >
        ›
      </button>
    </div>
  </section>
</template>
