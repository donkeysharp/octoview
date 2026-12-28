export const encodePath = (path: string) => path.split('/').map(encodeURIComponent).join('/')

export const joinPath = (...parts: string[]) => parts.filter(Boolean).join('/')

export function formatSize(bytes: number) {
  if (bytes < 1024) return `${bytes} Bytes`
  if (bytes < 1024 ** 2) return `${(bytes / 1024).toFixed(1)} KB`
  return `${(bytes / 1024 ** 2).toFixed(1)} MB`
}

const units: [Intl.RelativeTimeFormatUnit, number][] = [
  ['year', 31_536_000],
  ['month', 2_592_000],
  ['week', 604_800],
  ['day', 86_400],
  ['hour', 3_600],
  ['minute', 60],
]
const relative = new Intl.RelativeTimeFormat('en', { numeric: 'auto' })

export function timeAgo(date: string, now = Date.now()) {
  const seconds = (new Date(date).getTime() - now) / 1000
  for (const [unit, size] of units) {
    if (Math.abs(seconds) >= size) return relative.format(Math.trunc(seconds / size), unit)
  }
  return 'just now'
}

export function formatDuration(start: string | null, end: string | null, now = Date.now()) {
  if (!start) return ''
  const from = new Date(start).getTime()
  const total = Math.max(0, Math.round(((end ? new Date(end).getTime() : now) - from) / 1000))
  const hours = Math.floor(total / 3600)
  const minutes = Math.floor((total % 3600) / 60)
  const seconds = total % 60
  if (hours) return `${hours}h ${minutes}m`
  if (minutes) return `${minutes}m ${seconds}s`
  return `${seconds}s`
}

export const plural = (n: number, word: string) => `${n.toLocaleString('en')} ${word}${n === 1 ? '' : 's'}`

export const firstLine = (text: string) => text.split('\n', 1)[0]
