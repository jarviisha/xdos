import { useCallback, useEffect, useState } from 'react'
import { Badge } from '@astryxdesign/core/Badge'
import { Banner } from '@astryxdesign/core/Banner'
import { Button } from '@astryxdesign/core/Button'
import { Card } from '@astryxdesign/core/Card'
import { Collapsible } from '@astryxdesign/core/Collapsible'
import { HStack, StackItem, VStack } from '@astryxdesign/core/Stack'
import { Heading, Text } from '@astryxdesign/core/Text'
import { checkDeployment, type DeploymentCheck, type DeploymentReport } from '../../api/console'
import { S } from '../../lib/strings'

// What a check is called here, and what it lists: by the code the api
// names it with, so the wording on the server can change without the page
// showing a check it does not know by the wrong name.
function said(check: DeploymentCheck): { title: string; detail?: string } {
  const known = check.code ? S.check.codes[check.code] : undefined
  if (!known) return { title: check.name, detail: check.detail }
  const items = check.items ?? []
  return { title: known.title, detail: items.length > 0 ? `${known.items} ${items.join(', ')}`.trim() : undefined }
}

// The acceptance gate, asked of the deployment rather than of a repository.
// It reads what this deployment provides from the models it has and the
// mapping its configuration declares, and says whether that meets what the
// cockpit requires — the check that used to run in the project's own CI, back
// when a source was a folder somebody committed.
//
// It reads the configuration the deployment runs on, never the text being
// edited on the YAML tab, and says which one that is.
export function DeploymentCheckCard({ basis, draft }: { basis: string; draft: boolean }) {
  const [report, setReport] = useState<DeploymentReport | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const run = useCallback(async () => {
    setBusy(true)
    setError(null)
    try {
      setReport(await checkDeployment())
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }, [])

  useEffect(() => {
    void run()
  }, [run])

  const failed = (report?.checks ?? []).filter((c) => !c.ok)
  const passed = (report?.checks ?? []).filter((c) => c.ok)

  return (
    <Card padding={5}>
      <VStack gap={4}>
        <HStack gap={3} vAlign="center" wrap="wrap">
          <StackItem size="fill">
            <Heading level={2}>{S.check.title}</Heading>
          </StackItem>
          {report && (
            <Badge
              variant={report.accepted ? 'success' : 'error'}
              label={report.accepted ? S.check.accepted : S.check.rejected}
            />
          )}
          <Badge variant="info" label={`${S.config.basis}: ${basis}`} />
          <Button label={S.check.run} size="sm" variant="secondary" isLoading={busy} onClick={() => void run()} />
        </HStack>
        <Text type="supporting" color="secondary">
          {S.check.hint}
        </Text>

        {draft && <Banner status="warning" title={S.config.editing} description={S.config.basisDraft} container="card" collapsible={false} />}
        {error && <Banner status="error" title={error} container="card" collapsible={false} />}

        {failed.map((check) => (
          <Banner key={check.name} status="error" title={said(check).title} description={said(check).detail} container="card" collapsible={false} />
        ))}

        {/* What passed is folded away: on a phone the six sentences of a
            deployment that is fine filled the first screen of the summary,
            ahead of the connection it exists to show. What failed stays
            open above. */}
        {passed.length > 0 && (
          <Collapsible
            defaultIsOpen={false}
            trigger={
              <Text type="body" color="secondary">
                {failed.length === 0 ? `${S.check.allPassed} (${passed.length})` : `${passed.length} ${S.check.passedList}`}
              </Text>
            }>
            <VStack gap={2} paddingBlock={2}>
              {passed.map((check) => (
                // The badge keeps the left edge and the sentence wraps beside
                // it: one check names every mandatory entity and runs to two
                // lines, and a wrapping row put its badge on a line of its
                // own, which read as a seventh check with nothing after it.
                <HStack key={check.name} gap={3} vAlign="start">
                  <StackItem size="static">
                    <Badge variant="success" label={S.check.passed} />
                  </StackItem>
                  <StackItem size="fill">
                    <Text type="body" color="secondary">
                      {said(check).title}
                    </Text>
                  </StackItem>
                </HStack>
              ))}
            </VStack>
          </Collapsible>
        )}
      </VStack>
    </Card>
  )
}
