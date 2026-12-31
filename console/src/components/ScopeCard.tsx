import { useCallback, useEffect, useState } from 'react'
import { Badge } from '@astryxdesign/core/Badge'
import { Banner } from '@astryxdesign/core/Banner'
import { Card } from '@astryxdesign/core/Card'
import { Code } from '@astryxdesign/core/Code'
import { HStack, StackItem, VStack } from '@astryxdesign/core/Stack'
import { Heading, Text } from '@astryxdesign/core/Text'
import { fetchScope, type ScopeReport } from '../api/console'
import { Pending } from './Pending'
import { S } from '../lib/strings'

// An account's scope is a promise the semantic layer keeps. A fact cube left
// out of the scope table is served unfiltered to every token, with a success
// status and nothing downstream able to tell — so the page that hands out
// scopes is where this belongs.
export function ScopeCard() {
  const [report, setReport] = useState<ScopeReport | null>(null)
  const [error, setError] = useState<string | null>(null)

  const load = useCallback(async () => {
    try {
      setReport(await fetchScope())
      setError(null)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    }
  }, [])

  useEffect(() => {
    void load()
  }, [load])

  const failed = (report?.checks ?? []).filter((c) => c.status === 'FAIL')
  const skipped = (report?.checks ?? []).filter((c) => c.status === 'SKIP')

  return (
    <Card padding={5}>
      <VStack gap={4}>
        <HStack gap={3} vAlign="center" wrap="wrap">
          <StackItem size="fill">
            <Heading level={2}>{S.scope.title}</Heading>
          </StackItem>
          {report && (
            <Badge variant={report.ok ? 'success' : 'error'} label={report.ok ? S.scope.ok : S.scope.failed} />
          )}
        </HStack>
        <Text type="supporting" color="secondary">
          {S.scope.hint}
        </Text>

        {error && <Banner status="error" title={error} container="card" collapsible={false} />}
        {report === null && !error && <Pending rows={2} />}

        {failed.map((check) => (
          <Banner key={check.name} status="error" title={check.name} description={check.detail} container="card" collapsible={false} />
        ))}
        {skipped.map((check) => (
          <HStack key={check.name} gap={2} vAlign="center" wrap="wrap">
            <Badge variant="warning" label={S.scope.skip} />
            <Text type="supporting" color="secondary">
              {check.name}
              {check.detail ? ` — ${check.detail}` : ''}
            </Text>
          </HStack>
        ))}

        {report && (
          <VStack gap={1}>
            <Text type="supporting" color="secondary">
              {S.scope.notHere} {report.notHere.join(' · ')}
            </Text>
            <Text type="supporting" color="secondary">
              {S.scope.command} <Code>{report.command}</Code>
            </Text>
          </VStack>
        )}
      </VStack>
    </Card>
  )
}
