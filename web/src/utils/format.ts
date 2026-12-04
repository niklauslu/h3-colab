import type { Platform } from '@/types'

export const RING_C = 144.5 // 2π × 23

export const CAP_LABEL: Record<string, string> = {
  video: '生视频',
  image: '生图',
  vsr: '视频超分',
  avatar: '口播数字人',
}

// 能力 → 只读命令模板（仅复制到剪贴板，不发任何写操作）
export const CAP_CMD: Record<Platform, Record<string, string>> = {
  kaggle: {
    video: 'h3ctl kaggle gen --name demo --prompt-file prompt.txt --resolution 480p --aspect 9:16',
    image: 'h3ctl kaggle image --profile zimage --name demo --prompt "a red panda, studio light" --seed 42',
  },
  colab: {
    video: 'h3ctl gen --mode t2v --prompt "an orange cat running through snow" --seed 42 --name demo',
    image: 'h3ctl gen --mode t2i --prompt "a red panda, studio light" --seed 42 --name demo',
    vsr: 'h3ctl upscale --input input.mp4 --resolution 896 --batch-size 9 --tiled --tile-size 512 --blocks 16',
    avatar: 'h3ctl gen --mode avatar --ref portrait.jpg --audio speech.mp3 --prompt "a person speaking to camera" --name demo',
  },
}

export function hum(s?: number): string {
  const n = Math.max(0, Math.round(s || 0))
  if (n < 60) return `${n}s`
  if (n < 3600) return `${Math.floor(n / 60)}m${String(n % 60).padStart(2, '0')}s`
  return `${Math.floor(n / 3600)}h${Math.floor((n % 3600) / 60)}m`
}

export function humMin(s?: number): string {
  return s && s > 0 ? `${(s / 60).toFixed(1)} min` : '—'
}

export function mb(b?: number): string {
  return b && b > 0 ? `${(b / 1048576).toFixed(1)}MB` : ''
}

export function hhmm(sec?: number): string {
  const d = new Date(Date.now() + (sec || 0) * 1000)
  return `${String(d.getHours()).padStart(2, '0')}:${String(d.getMinutes()).padStart(2, '0')}`
}

export function clip(s: string | undefined, n: number): string {
  const v = String(s || '')
  return v.length <= n ? v : `${v.slice(0, n)}…`
}

export async function copyToClipboard(text: string): Promise<boolean> {
  if (navigator.clipboard && navigator.clipboard.writeText) {
    try {
      await navigator.clipboard.writeText(text)
      return true
    } catch {
      // fall through
    }
  }
  const ta = document.createElement('textarea')
  ta.value = text
  ta.style.position = 'absolute'
  ta.style.opacity = '0'
  document.body.appendChild(ta)
  ta.select()
  let ok = false
  try {
    ok = document.execCommand('copy')
  } catch {
    ok = false
  }
  document.body.removeChild(ta)
  return ok
}

export function previewURL(rel: string, bust?: number): string {
  const base = `/preview/${encodeURI(rel)}`
  return bust ? `${base}?r=${bust}` : base
}

export function previewQueryURL(rel: string): string {
  return `/preview?f=${encodeURIComponent(rel)}`
}
