import { useEffect, useState } from 'react'
import { fetchVocabulary, type Vocabulary } from '../../../api/console'

// The vocabulary changes with a release and not with a click, so it is
// read once per page load and shared by every form.
let cached: Promise<Vocabulary> | null = null

export function useVocabulary(): { vocabulary: Vocabulary | null; error: string | null } {
  const [vocabulary, setVocabulary] = useState<Vocabulary | null>(null)
  const [error, setError] = useState<string | null>(null)
  useEffect(() => {
    cached ??= fetchVocabulary()
    cached.then(setVocabulary).catch((e: unknown) => {
      cached = null
      setError(e instanceof Error ? e.message : String(e))
    })
  }, [])
  return { vocabulary, error }
}

// The staging entity an entity produces: what it names, or the part of its
// own name before the dot.
export function stagingOf(name: string, staging?: string): string {
  return staging || name.split('.')[0]
}

// Every ${NAME} a text names.
export function refsIn(...texts: (string | undefined)[]): string[] {
  const out: string[] = []
  for (const text of texts) {
    for (const m of (text ?? '').matchAll(/\$\{([A-Za-z_][A-Za-z0-9_]*)\}/g)) {
      if (!out.includes(m[1])) out.push(m[1])
    }
  }
  return out
}

export function splitList(text: string): string[] {
  return text
    .split(',')
    .map((s) => s.trim())
    .filter(Boolean)
}
