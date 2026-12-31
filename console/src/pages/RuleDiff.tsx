import { Badge } from '@astryxdesign/core/Badge'
import { Button } from '@astryxdesign/core/Button'
import { Card } from '@astryxdesign/core/Card'
import { Code } from '@astryxdesign/core/Code'
import { HStack, StackItem, VStack } from '@astryxdesign/core/Stack'
import { Heading, Text } from '@astryxdesign/core/Text'
import type { RuleRow } from '../api/console'
import { S } from '../lib/strings'

type Change = { state: 'added' | 'removed' | 'changed'; row: RuleRow; was?: RuleRow; columns?: string[] }

// Two versions of a rule read against each other. The configuration editor
// has had this since it existed, and a rule is where it matters more: a
// figure moved last month and the question is which row moved it.
//
// Rows are matched by the columns the transform layer declares unique. A rule
// with none is compared row by whole row, because nothing says which row is
// which — added and removed are then the whole of what can be said.
export function RuleDiff({
  columns,
  keys,
  before,
  after,
  onClose,
  title,
}: {
  columns: string[]
  keys: string[]
  before: RuleRow[]
  after: RuleRow[]
  onClose: () => void
  title: string
}) {
  const changes = compare(columns, keys, before, after)
  const counted = {
    added: changes.filter((c) => c.state === 'added').length,
    removed: changes.filter((c) => c.state === 'removed').length,
    changed: changes.filter((c) => c.state === 'changed').length,
  }

  return (
    <Card padding={5}>
      <VStack gap={4}>
        <HStack gap={3} vAlign="center" wrap="wrap">
          <StackItem size="fill">
            <Heading level={2}>{title}</Heading>
          </StackItem>
          {counted.added > 0 && <Badge variant="success" label={`+${counted.added} ${S.diff.added}`} />}
          {counted.removed > 0 && <Badge variant="error" label={`-${counted.removed} ${S.diff.removed}`} />}
          {counted.changed > 0 && <Badge variant="warning" label={`${counted.changed} ${S.diff.changed}`} />}
          <Button label={S.diff.close} size="sm" variant="ghost" onClick={onClose} />
        </HStack>

        {keys.length === 0 && (
          <Text type="supporting" color="secondary">
            {S.diff.noKeys}
          </Text>
        )}

        {changes.length === 0 ? (
          <Text type="body" color="secondary">
            {S.diff.same}
          </Text>
        ) : (
          <div style={{ overflowX: 'auto' }}>
            <table style={{ borderCollapse: 'collapse', width: '100%' }}>
              <thead>
                <tr>
                  <th style={{ textAlign: 'start', padding: '4px 8px 8px 0', width: 110 }}>
                    <Text type="label">{S.diff.what}</Text>
                  </th>
                  {columns.map((column) => (
                    <th key={column} style={{ textAlign: 'start', padding: '4px 8px 8px 0' }}>
                      <Text type="label">{column}</Text>
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {changes.map((change, i) => (
                  <tr key={i}>
                    <td style={{ padding: '2px 8px 2px 0' }}>
                      <Badge
                        variant={change.state === 'added' ? 'success' : change.state === 'removed' ? 'error' : 'warning'}
                        label={S.diff[change.state]}
                      />
                    </td>
                    {columns.map((column) => (
                      <td key={column} style={{ padding: '2px 8px 2px 0' }}>
                        <Cell change={change} column={column} />
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </VStack>
    </Card>
  )
}

function Cell({ change, column }: { change: Change; column: string }) {
  const now = change.row[column] ?? ''
  if (change.state !== 'changed' || !change.columns?.includes(column)) {
    return <Text type="body">{now}</Text>
  }
  const was = change.was?.[column] ?? ''
  return (
    <HStack gap={2} vAlign="center" wrap="wrap">
      <Text type="supporting" color="secondary">
        <s>{was || '—'}</s>
      </Text>
      <Code>{now || '—'}</Code>
    </HStack>
  )
}

function compare(columns: string[], keys: string[], before: RuleRow[], after: RuleRow[]): Change[] {
  // The key values as their own array, not joined: a separator can appear in
  // a value, and two rows that differ would read as one.
  const id = (row: RuleRow) => JSON.stringify((keys.length > 0 ? keys : columns).map((column) => row[column] ?? ''))

  const was = new Map<string, RuleRow>()
  before.forEach((row) => was.set(id(row), row))
  const out: Change[] = []

  after.forEach((row) => {
    const key = id(row)
    const old = was.get(key)
    if (old === undefined) {
      out.push({ state: 'added', row })
      return
    }
    was.delete(key)
    const differing = columns.filter((column) => (old[column] ?? '') !== (row[column] ?? ''))
    if (differing.length > 0) out.push({ state: 'changed', row, was: old, columns: differing })
  })

  was.forEach((row) => out.push({ state: 'removed', row }))
  return out
}
