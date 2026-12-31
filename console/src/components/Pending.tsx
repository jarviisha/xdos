import { VStack } from '@astryxdesign/core/Stack'
import { Skeleton } from '@astryxdesign/core/Skeleton'

// What stands where a table will be while its request is still out. An empty
// state in that place is a sentence — no accounts, no runs, no rules — and on
// a slow link the page says it before it knows, which is the one thing a page
// about a deployment must not do.
export function Pending({ rows = 3 }: { rows?: number }) {
  return (
    <VStack gap={3}>
      {Array.from({ length: rows }, (_, i) => (
        <Skeleton key={i} width="100%" height={16} index={i} />
      ))}
    </VStack>
  )
}
