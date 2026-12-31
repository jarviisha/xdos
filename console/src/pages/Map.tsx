import { useCallback, useEffect, useState } from 'react'
import { Badge } from '@astryxdesign/core/Badge'
import { Banner } from '@astryxdesign/core/Banner'
import { Button } from '@astryxdesign/core/Button'
import { Card } from '@astryxdesign/core/Card'
import { Code } from '@astryxdesign/core/Code'
import { EmptyState } from '@astryxdesign/core/EmptyState'
import { HStack, StackItem, VStack } from '@astryxdesign/core/Stack'
import { Table, pixel, proportional, type TableColumn } from '@astryxdesign/core/Table'
import { Heading, Text } from '@astryxdesign/core/Text'
import { checkDeployment, type CoreTable, type DeploymentReport, type SourceEntity, type Unlock } from '../api/console'
import { PageHeader } from '../components/PageHeader'
import { Pending } from '../components/Pending'
import { S } from '../lib/strings'

type UnlockRow = Unlock & { id: string } & Record<string, unknown>
type TableRow = CoreTable & { id: string } & Record<string, unknown>

// What this source has mapped, what the transform layer builds from it, and
// what mapping one more entity would be worth. The acceptance card on the
// configuration page answers whether the deployment is acceptable at all;
// this answers the question an implementer actually has in front of a new
// system — what do I have to bring over, and what do I get for it.
export function MapPage() {
  const [report, setReport] = useState<DeploymentReport | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  const load = useCallback(async () => {
    setBusy(true)
    try {
      setReport(await checkDeployment())
      setError(null)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }, [])

  useEffect(() => {
    void load()
  }, [load])

  const built = (report?.tables ?? []).filter((t) => t.built).length

  return (
    <VStack gap={5}>
      <PageHeader
        title={S.map.title}
        subtitle={S.map.hint}
        actions={<Button label={S.reload} variant="ghost" isLoading={busy} onClick={() => void load()} />}
      />

      {error && <Banner status="error" title={error} container="card" collapsible={false} />}

      {report === null ? (
        <Card padding={5}>
          <Pending rows={6} />
        </Card>
      ) : (
        <>
          <NextCard unlocks={report.unlocks} />
          <EntitiesCard entities={report.entities} derives={report.derives} />
          <TablesCard tables={report.tables} built={built} />
        </>
      )}
    </VStack>
  )
}

// The page's first answer: the entities worth mapping next, most valuable
// first. An implementer with a day to spend should spend it here.
function NextCard({ unlocks }: { unlocks: Unlock[] }) {
  const rows: UnlockRow[] = unlocks.map((u) => ({ ...u, id: u.name }))

  const columns: TableColumn<UnlockRow>[] = [
    {
      key: 'name',
      header: S.map.unlockWhat,
      width: proportional(2),
      renderCell: (r) => (
        <HStack gap={2} vAlign="center" wrap="wrap">
          <Code>{r.name}</Code>
          <Badge variant={r.alone ? 'success' : 'neutral'} label={r.alone ? S.map.unlockAlone : S.map.unlockWith} />
        </HStack>
      ),
    },
    {
      key: 'tables',
      header: S.map.unlockTables,
      width: proportional(2),
      renderCell: (r) => (
        <Text type="body" color="secondary">
          {r.tables.join(', ')}
        </Text>
      ),
    },
    {
      key: 'count',
      header: '',
      width: pixel(70),
      align: 'end',
      renderCell: (r) => <Text type="body">{r.tables.length}</Text>,
    },
  ]

  return (
    <Card padding={5}>
      <VStack gap={4}>
        <Heading level={2}>{S.map.next}</Heading>
        {rows.length === 0 ? (
          <EmptyState title={S.map.nextNone} description={S.map.nextNoneHint} isCompact />
        ) : (
          <>
            <Text type="supporting" color="secondary">
              {S.map.nextHint}
            </Text>
            <Table data={rows} columns={columns} idKey="id" density="compact" hasHover />
          </>
        )}
      </VStack>
    </Card>
  )
}

// The twenty entities of the staging contract, and where each one's model
// comes from. A deployment's people read this to see what is already brought
// over and in which of the two ways.
function EntitiesCard({ entities, derives }: { entities: SourceEntity[]; derives: string[] }) {
  const have = entities.filter((e) => e.from)
  return (
    <Card padding={5}>
      <VStack gap={4}>
        <HStack gap={3} vAlign="center" wrap="wrap">
          <StackItem size="fill">
            <Heading level={2}>{S.map.entities}</Heading>
          </StackItem>
          <Text type="body" color="secondary">
            {have.length}/{entities.length}
          </Text>
        </HStack>
        <Text type="supporting" color="secondary">
          {S.map.entitiesHint}
        </Text>
        <HStack gap={2} wrap="wrap">
          {entities.map((entity) => (
            <Badge
              key={entity.name}
              variant={entity.from === 'model' ? 'success' : entity.from === 'fields' ? 'info' : 'neutral'}
              label={`${entity.name} · ${entity.from === 'model' ? S.map.fromModel : entity.from === 'fields' ? S.map.fromFields : S.map.fromNone}`}
            />
          ))}
        </HStack>

        <VStack gap={2}>
          <Text type="label">{S.map.derives}</Text>
          <HStack gap={2} wrap="wrap">
            {derives.length === 0 ? (
              <Text type="body" color="secondary">
                {S.map.derivesNone}
              </Text>
            ) : (
              derives.map((family) => <Badge key={family} variant="info" label={family} />)
            )}
          </HStack>
          <Text type="supporting" color="secondary">
            {S.map.derivesHint}
          </Text>
        </VStack>
      </VStack>
    </Card>
  )
}

// Every core table against this source. A table that is not built is a tile
// that is absent from the cockpit rather than a tile showing zeros, which is
// the whole reason the condition exists.
function TablesCard({ tables, built }: { tables: CoreTable[]; built: number }) {
  const rows: TableRow[] = tables.map((t) => ({ ...t, id: t.name }))

  const columns: TableColumn<TableRow>[] = [
    {
      key: 'built',
      header: '',
      width: pixel(96),
      renderCell: (r) => (
        <Badge variant={r.built ? 'success' : 'error'} label={r.built ? S.map.built : S.map.notBuilt} />
      ),
    },
    {
      key: 'name',
      header: S.map.table,
      width: proportional(2),
      renderCell: (r) => (
        <HStack gap={2} vAlign="center" wrap="wrap">
          <Text type="body" weight={r.built ? 'semibold' : undefined} color={r.built ? 'primary' : 'secondary'}>
            {r.name}
          </Text>
          <Text type="supporting" color="secondary">
            {r.kind === 'dimension' ? S.map.kindDimension : r.kind === 'fact' ? S.map.kindFact : S.map.kindIntermediate}
          </Text>
        </HStack>
      ),
    },
    {
      key: 'needs',
      header: S.map.needs,
      width: proportional(3),
      renderCell: (r) => {
        if (r.built) {
          return (
            <Text type="body" color="secondary">
              {r.alternatives.length === 0 ? S.map.always : ''}
            </Text>
          )
        }
        return (
          <HStack gap={2} vAlign="center" wrap="wrap">
            {(r.missing ?? []).map((need) => (
              <Code key={need}>{need}</Code>
            ))}
          </HStack>
        )
      },
    },
    {
      key: 'cube',
      header: S.map.cube,
      width: proportional(1),
      renderCell: (r) => (
        <Text type="body" color="secondary">
          {r.cube ?? '—'}
        </Text>
      ),
    },
  ]

  return (
    <Card padding={5}>
      <VStack gap={4}>
        <HStack gap={3} vAlign="center" wrap="wrap">
          <StackItem size="fill">
            <Heading level={2}>{S.map.tables}</Heading>
          </StackItem>
          <Text type="body" color="secondary">
            {S.map.counted(built, rows.length)}
          </Text>
        </HStack>
        <Text type="supporting" color="secondary">
          {S.map.tablesHint} {S.map.tileGone}.
        </Text>
        <Table data={rows} columns={columns} idKey="id" density="compact" hasHover />
      </VStack>
    </Card>
  )
}
