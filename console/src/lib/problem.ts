// A configuration problem as the api states it, read for the one thing the
// page can act on: the line it names. The parser's own words are kept as
// the detail — they are the exact text to search for — and the title says
// in the operator's language where to look.
export interface Problem {
  title: string
  detail: string
  line?: number
}

export function readProblem(problem: string, atLine: string): Problem {
  const named = /\bline (\d+)\b/.exec(problem)
  if (!named) return { title: problem, detail: '' }
  const line = Number(named[1])
  // "yaml: line 12: did not find expected key" — the parser's prefix says
  // nothing the title does not, so the detail starts after it.
  const detail = problem.replace(/^(read configuration: )?(yaml: )?(line \d+: )?/, '').trim()
  return { title: `${atLine} ${line}`, detail: detail === problem ? '' : detail, line }
}

// The character range of one line, for placing the caret on it.
export function lineRange(body: string, line: number): { start: number; end: number } {
  const lines = body.split('\n')
  const at = Math.min(Math.max(line, 1), lines.length) - 1
  let start = 0
  for (let i = 0; i < at; i++) start += lines[i].length + 1
  return { start, end: start + lines[at].length }
}
