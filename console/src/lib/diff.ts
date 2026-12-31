// What changed between two configurations, line by line. Saving one is the
// act that changes what a deployment collects, and a page that only shows the
// new text asks an operator to hold the old one in their head.

export type DiffKind = 'same' | 'add' | 'remove'

export interface DiffLine {
  kind: DiffKind
  text: string
  // The line's number on its own side, for reading a change back against the
  // file it came from.
  before: number | null
  after: number | null
}

// Beyond this the table is quadratic in something worth caring about. A
// source configuration is a few hundred lines; anything this long is not a
// configuration somebody is reading a diff of.
const maxLines = 4000

export function diffLines(before: string, after: string): DiffLine[] {
  const a = before === '' ? [] : before.split('\n')
  const b = after === '' ? [] : after.split('\n')

  if (a.length > maxLines || b.length > maxLines) {
    return [
      ...a.map((text, i) => ({ kind: 'remove' as const, text, before: i + 1, after: null })),
      ...b.map((text, i) => ({ kind: 'add' as const, text, before: null, after: i + 1 })),
    ]
  }

  // Longest common subsequence, from the end, so that walking it forwards
  // emits the lines in the order the file reads.
  const common: number[][] = Array.from({ length: a.length + 1 }, () => new Array<number>(b.length + 1).fill(0))
  for (let i = a.length - 1; i >= 0; i--) {
    for (let j = b.length - 1; j >= 0; j--) {
      common[i][j] = a[i] === b[j] ? common[i + 1][j + 1] + 1 : Math.max(common[i + 1][j], common[i][j + 1])
    }
  }

  const out: DiffLine[] = []
  let i = 0
  let j = 0
  while (i < a.length && j < b.length) {
    if (a[i] === b[j]) {
      out.push({ kind: 'same', text: a[i], before: i + 1, after: j + 1 })
      i++
      j++
    } else if (common[i + 1][j] >= common[i][j + 1]) {
      out.push({ kind: 'remove', text: a[i], before: i + 1, after: null })
      i++
    } else {
      out.push({ kind: 'add', text: b[j], before: null, after: j + 1 })
      j++
    }
  }
  for (; i < a.length; i++) out.push({ kind: 'remove', text: a[i], before: i + 1, after: null })
  for (; j < b.length; j++) out.push({ kind: 'add', text: b[j], before: null, after: j + 1 })
  return out
}

// Only what changed, with a little of what did not on either side of it: a
// diff of a whole configuration is mostly lines nobody is looking at.
export function changedParts(lines: DiffLine[], context = 2): DiffLine[][] {
  const interesting = lines.map((line) => line.kind !== 'same')
  const keep = lines.map((_, i) =>
    interesting.slice(Math.max(0, i - context), i + context + 1).some(Boolean),
  )

  const parts: DiffLine[][] = []
  let part: DiffLine[] = []
  lines.forEach((line, i) => {
    if (keep[i]) {
      part.push(line)
      return
    }
    if (part.length > 0) {
      parts.push(part)
      part = []
    }
  })
  if (part.length > 0) parts.push(part)
  return parts
}

export function countChanges(lines: DiffLine[]): { added: number; removed: number } {
  return {
    added: lines.filter((line) => line.kind === 'add').length,
    removed: lines.filter((line) => line.kind === 'remove').length,
  }
}
