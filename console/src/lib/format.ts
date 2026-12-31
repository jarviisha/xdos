// Numbers and times as a Vietnamese operator reads them.

const integer = new Intl.NumberFormat('vi-VN')
const stamp = new Intl.DateTimeFormat('vi-VN', {
  day: '2-digit',
  month: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
})
const relative = new Intl.RelativeTimeFormat('vi-VN', { numeric: 'auto' })

export function fmtInt(value: number): string {
  return integer.format(value)
}

export function fmtWhen(iso: string | null | undefined): string {
  if (!iso) return '—'
  const t = Date.parse(iso)
  if (Number.isNaN(t)) return '—'
  return stamp.format(t)
}

// How long ago, in the largest unit that still reads as a number: a run that
// finished eleven hours ago is "11 giờ trước", not "660 phút trước".
export function fmtAgo(iso: string | null | undefined): string {
  if (!iso) return ''
  const t = Date.parse(iso)
  if (Number.isNaN(t)) return ''
  const seconds = Math.round((t - Date.now()) / 1000)
  const steps: [Intl.RelativeTimeFormatUnit, number][] = [
    ['second', 60],
    ['minute', 60],
    ['hour', 24],
    ['day', 30],
    ['month', 12],
  ]
  let value = seconds
  for (const [unit, size] of steps) {
    if (Math.abs(value) < size) return relative.format(value, unit)
    value = Math.round(value / size)
  }
  return relative.format(value, 'year')
}

// How long a run took, when both ends are known.
export function fmtTook(startedAt: string, finishedAt: string | null): string {
  if (!finishedAt) return ''
  const ms = Date.parse(finishedAt) - Date.parse(startedAt)
  if (Number.isNaN(ms) || ms < 0) return ''
  if (ms < 1000) return `${ms} ms`
  const seconds = Math.round(ms / 1000)
  if (seconds < 60) return `${seconds} s`
  const minutes = Math.floor(seconds / 60)
  return `${minutes}m ${seconds % 60}s`
}

// Bytes as an operator reads a disk: the largest unit that still leaves a
// number with a digit or two in front of the point.
export function fmtBytes(bytes: number): string {
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let value = bytes
  let unit = 0
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024
    unit++
  }
  return `${value < 10 && unit > 0 ? value.toFixed(1) : Math.round(value)} ${units[unit]}`
}
