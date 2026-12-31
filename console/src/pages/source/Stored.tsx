import { useCallback, useEffect, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { Badge } from '@astryxdesign/core/Badge'
import { Banner } from '@astryxdesign/core/Banner'
import { Button } from '@astryxdesign/core/Button'
import { Card } from '@astryxdesign/core/Card'
import { Code } from '@astryxdesign/core/Code'
import { EmptyState } from '@astryxdesign/core/EmptyState'
import { Selector } from '@astryxdesign/core/Selector'
import { HStack, StackItem, VStack } from '@astryxdesign/core/Stack'
import { Heading, Text } from '@astryxdesign/core/Text'
import { fetchStoredRecords, type DeclaredEntity, type StoredRecords } from '../../api/console'
import { Pending } from '../../components/Pending'
import { fmtInt } from '../../lib/format'
import { S } from '../../lib/strings'
import { KeysCard, ProbeTable } from './DryRun'

// What this deployment actually holds for one entity, and the declared
// mapping read against it. The dry run asks the source system; this asks the
// rows that came back from it — the question after a collection rather than
// before one, and the one to ask when a column downstream is empty.
//
// The mapping is the saved one, never the text being edited: the api reads
// its own configuration, and this says so, because the dry run beside it does
// read the draft and an operator who edited a path would otherwise take this
// tab's answer as the answer to that edit.
export function StoredPanel({
  entities,
  entity,
  onEntity,
  onTry,
  basis,
  draft,
}: {
  entities: DeclaredEntity[]
  // The entity is the page's, shared with the dry run and kept in the url,
  // so a link can open this tab on one entity.
  entity: string
  onEntity: (entity: string) => void
  onTry: (entity: string) => void
  basis: string
  draft: boolean
}) {
  const navigate = useNavigate()
  const chosen = entity || entities[0]?.name || ''
  const [result, setResult] = useState<StoredRecords | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const load = useCallback(async (name: string) => {
    if (!name) return
    setBusy(true)
    setResult(null)
    try {
      setResult(await fetchStoredRecords(name))
      setError(null)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }, [])

  useEffect(() => {
    void load(chosen)
  }, [load, chosen])

  const probes = result?.fields ?? []
  const absent = probes.filter((p) => !p.constant && p.present === 0 && p.absent > 0)

  return (
    <VStack gap={5}>
      <Card padding={5}>
        <VStack gap={4}>
          <HStack gap={4} vAlign="center" wrap="wrap">
            <StackItem size="fill">
              <VStack gap={1}>
                <Heading level={2}>{S.stored.title}</Heading>
                <Text type="supporting" color="secondary">
                  {S.stored.hint}
                </Text>
              </VStack>
            </StackItem>
            <Selector
              label={S.stored.entity}
              value={chosen}
              onChange={onEntity}
              options={entities.map((e) => ({ value: e.name, label: e.name }))}
              width={260}
            />
            {result && <Badge variant="neutral" label={`${S.config.probed} ${fmtInt(result.probed)}`} />}
            <Badge variant="info" label={`${S.config.basis}: ${basis}`} />
          </HStack>

          {draft && <Banner status="warning" title={S.config.editing} description={S.config.basisDraft} container="card" collapsible={false} />}
          {error && <Banner status="error" title={error} container="card" collapsible={false} />}
          {busy && <Pending rows={3} />}
          {result && result.probed === 0 && (
            <EmptyState
              title={S.stored.none}
              description={S.stored.noneHint}
              isCompact
              actions={
                <HStack gap={2} wrap="wrap">
                  <Button label={S.stored.tryThis} size="sm" variant="secondary" onClick={() => onTry(chosen)} />
                  <Button label={S.stored.goCollect} size="sm" variant="ghost" onClick={() => navigate('/')} />
                </HStack>
              }
            />
          )}
        </VStack>
      </Card>

      {result && result.probed > 0 && probes.length > 0 && (
        <Card padding={5}>
          <VStack gap={4}>
            <Heading level={2}>{S.config.probe}</Heading>
            {absent.length > 0 ? (
              <Banner
                status="error"
                title={`${absent.length} ${S.config.probeAbsent}`}
                description={absent.map((p) => `${p.column} ← ${p.from}`).join(' · ')}
                container="card"
                collapsible={false}
              />
            ) : (
              <Banner status="info" title={S.config.probeOk} container="card" collapsible={false} />
            )}
            <ProbeTable probes={probes} />
          </VStack>
        </Card>
      )}

      {result && result.probed > 0 && <KeysCard keys={result.keys ?? []} mapped={probes.length > 0} />}

      {result && (result.payloads ?? []).length > 0 && (
        <Card padding={5}>
          <VStack gap={4}>
            <Heading level={2}>{S.config.payloads}</Heading>
            {(result.payloads ?? []).map((record, i) => (
              <pre key={i} style={{ margin: 0, overflowX: 'auto', maxHeight: 220 }}>
                <Code>{JSON.stringify(record.payload, null, 2)}</Code>
              </pre>
            ))}
          </VStack>
        </Card>
      )}
    </VStack>
  )
}
