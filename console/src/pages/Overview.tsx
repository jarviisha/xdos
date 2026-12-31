import { useEffect, useState } from 'react'
import { Link } from 'react-router-dom'
import { Badge } from '@astryxdesign/core/Badge'
import { Banner } from '@astryxdesign/core/Banner'
import { Button } from '@astryxdesign/core/Button'
import { Card } from '@astryxdesign/core/Card'
import { Divider } from '@astryxdesign/core/Divider'
import { EmptyState } from '@astryxdesign/core/EmptyState'
import { HStack, StackItem, VStack } from '@astryxdesign/core/Stack'
import { Switch } from '@astryxdesign/core/Switch'
import { Table, pixel, proportional, type TableColumn } from '@astryxdesign/core/Table'
import { Skeleton } from '@astryxdesign/core/Skeleton'
import { Heading, Text } from '@astryxdesign/core/Text'
import { fetchCounts, fetchStorage, requestBuild, requestRun, QueuedError, type Counts, type DeclaredEntity, type Entity, type Overview, type Storage } from '../api/console'
import { useConsole } from '../app/console'
import { Health } from '../components/Health'
import { PageHeader } from '../components/PageHeader'
import { fmtAgo, fmtBytes, fmtInt, fmtWhen } from '../lib/format'
import { S } from '../lib/strings'

type Row = Entity & { id: string } & Record<string, unknown>

type Notice = { status: 'info' | 'error'; title: string; description?: string; done?: boolean }

// What this deployment collects from, and what has arrived. The page an
// operator opens when a figure on the dashboard looks older than it should.
export function OverviewPage() {
  const { overview, reload } = useConsole()
  const [counts, setCounts] = useState<Counts | null>(null)
  const [storage, setStorage] = useState<Storage | null>(null)
  const [full, setFull] = useState(false)
  const [notice, setNotice] = useState<Notice | null>(null)
  const [asking, setAsking] = useState<string | null>(null)
  const [building, setBuilding] = useState(false)

  // The counts arrive after the page: counting reads every row of the records
  // table, and an operator opening this page wants to see the entities now.
  useEffect(() => {
    let live = true
    fetchCounts()
      .then((c) => {
        if (live) setCounts(c)
      })
      .catch(() => {
        /* the column stays blank rather than the page failing over a count */
      })
    fetchStorage()
      .then((sizes) => {
        if (live) setStorage(sizes)
      })
      .catch(() => {
        /* the card stays away rather than the page failing over a size */
      })
    return () => {
      live = false
    }
  }, [overview])

  const ask = async (entities: string[]) => {
    const key = entities.length === 0 ? '*' : entities.join(',')
    setAsking(key)
    setNotice(null)
    try {
      const queued = await requestRun(entities, full)
      setNotice({
        status: 'info',
        done: true,
        title: `${S.activity.queued} #${queued.id} — ${queued.entities.length === 0 ? S.activity.all : queued.entities.join(', ')}`,
        description: S.activity.queuedHint,
      })
    } catch (e) {
      const message = e instanceof QueuedError ? e.message : e instanceof Error ? e.message : String(e)
      setNotice({ status: e instanceof QueuedError ? 'info' : 'error', title: message })
    } finally {
      setAsking(null)
    }
  }

  // Asking for a build is the other half of asking for a collection: rows
  // arriving change nothing on the dashboard until the transform layer has
  // read them.
  const askBuild = async () => {
    setBuilding(true)
    setNotice(null)
    try {
      const queued = await requestBuild('')
      setNotice({ status: 'info', done: true, title: `${S.build.asked} #${queued.id}`, description: S.build.askedHint })
      reload()
    } catch (e) {
      const message = e instanceof Error ? e.message : String(e)
      setNotice({ status: e instanceof QueuedError ? 'info' : 'error', title: message })
    } finally {
      setBuilding(false)
    }
  }

  const declared = new Map<string, DeclaredEntity>(overview.source.entities.map((e) => [e.name, e]))
  const rows: Row[] = overview.entities.map((e) => ({ ...e, id: e.name }))
  // A cursor is what a keyset walk stores; a source read by document date
  // keeps none, and a column of nothing tells an operator less than no column.
  const hasCursor = rows.some((r) => !!r.lastCursor)

  const columns: TableColumn<Row>[] = [
    {
      key: 'name',
      header: S.entities.name,
      width: proportional(2),
      renderCell: (r) => (
        <HStack gap={2} vAlign="center" wrap="wrap">
          <Text type="body" weight="semibold">
            {r.name}
          </Text>
          {!r.declared && <Badge variant="warning" label={S.entities.undeclared} />}
          {declared.get(r.name)?.generated && <Badge variant="neutral" label={S.entities.generated} />}
        </HStack>
      ),
    },
    {
      key: 'walk',
      header: S.entities.walk,
      width: pixel(110),
      renderCell: (r) => {
        const walk = declared.get(r.name)?.walk
        return (
          <Text type="body" color="secondary">
            {walk === 'full' ? S.walk.full : walk === 'window' ? S.walk.window : walk === 'incremental' ? S.walk.incremental : S.walk.unknown}
          </Text>
        )
      },
    },
    {
      key: 'records',
      header: S.entities.records,
      width: pixel(110),
      align: 'end',
      renderCell: (r) => {
        if (!counts) return <Skeleton width={56} height={16} />
        const count = counts[r.name] ?? 0
        return (
          <Text type="body" color={count === 0 ? 'secondary' : 'primary'}>
            {fmtInt(count)}
          </Text>
        )
      },
    },
    {
      key: 'lastRun',
      header: S.entities.lastRun,
      width: proportional(2),
      renderCell: (r) => <LastRun entity={r} />,
    },
    ...(hasCursor
      ? [
          {
            key: 'cursor',
            header: S.entities.cursor,
            width: proportional(1),
            renderCell: (r: Row) => (
              <Text type="supporting" color="secondary">
                {r.lastCursor ?? ''}
              </Text>
            ),
          },
        ]
      : []),
    {
      key: 'action',
      header: S.entities.action,
      width: pixel(90),
      align: 'end',
      renderCell: (r) => (
        <Button label={S.entities.run} size="sm" variant="secondary" isLoading={asking === r.name} onClick={() => void ask([r.name])} />
      ),
    },
  ]

  return (
    <VStack gap={5}>
      <PageHeader title={S.nav.overview} subtitle={S.overview.hint} />

      {overview.source.problem && <Banner status="error" title={S.source.problem} description={overview.source.problem} container="card" collapsible={false} />}
      {notice && (
        <Banner
          status={notice.status}
          title={notice.title}
          description={notice.description}
          container="card"
          collapsible={false}
          isDismissable
          onDismiss={() => setNotice(null)}
          endContent={
            notice.done ? (
              <Link to="/activity">
                <Button label={S.activity.see} size="sm" />
              </Link>
            ) : undefined
          }
        />
      )}

      <Health entities={overview.entities} state={overview.state} alerts={overview.alerts} onBuild={() => void askBuild()} building={building} />

      <SourceCard overview={overview} />

      {storage && <StorageCard storage={storage} />}

      <Card padding={5}>
        <VStack gap={4}>
          <HStack gap={4} vAlign="center" wrap="wrap">
            <StackItem size="fill">
              <Heading level={2}>{S.entities.title}</Heading>
            </StackItem>
            <Switch label={S.entities.full} description={S.entities.fullHint} value={full} onChange={setFull} />
            <Button label={S.reload} variant="ghost" onClick={reload} />
            <Button label={S.entities.runAll} variant="primary" isLoading={asking === '*'} onClick={() => void ask([])} />
          </HStack>
          {rows.length === 0 ? <EmptyState title={S.entities.empty} description={S.entities.emptyHint} /> : <Table data={rows} columns={columns} idKey="id" density="compact" hasHover />}
        </VStack>
      </Card>
    </VStack>
  )
}

function LastRun({ entity }: { entity: Entity }) {
  if (!entity.last) {
    return (
      <Text type="body" color="secondary">
        {S.entities.never}
      </Text>
    )
  }
  const run = entity.last
  return (
    <HStack gap={2} vAlign="center" wrap="wrap">
      <RunStatus status={run.status} />
      <Text type="body" color="secondary">
        {fmtWhen(run.startedAt)} · {fmtAgo(run.startedAt)}
      </Text>
    </HStack>
  )
}

export function RunStatus({ status }: { status: string }) {
  if (status === 'ok') return <Badge variant="success" label={S.activity.ok} />
  if (status === 'error') return <Badge variant="error" label={S.activity.error} />
  return <Badge variant="warning" label={S.activity.noReport} />
}

function SourceCard({ overview }: { overview: Overview }) {
  const { source } = overview
  return (
    <Card padding={5}>
      <VStack gap={4}>
        <HStack gap={4} vAlign="center" wrap="wrap">
          <StackItem size="fill">
            <Heading level={2}>{S.source.title}</Heading>
          </StackItem>
          {source.kind && <Badge variant="info" label={`${S.source.kind}: ${source.kind}`} />}
          <Text type="supporting" color="secondary">
            {source.entities.length} {S.source.entities}
          </Text>
        </HStack>
        <Text type="supporting" color="secondary">
          {!source.described
            ? S.source.inCode
            : source.configPath
              ? `${S.source.config}: ${source.configPath}`
              : S.source.fromSaved}
        </Text>
        {source.env.length > 0 && (
          <>
            <Divider />
            <VStack gap={2}>
              <Text type="label">{S.source.env}</Text>
              <HStack gap={2} wrap="wrap">
                {source.env.map((ref) => (
                  <Badge key={ref.name} variant={ref.set ? 'success' : 'error'} label={`${ref.name} · ${ref.set ? S.source.envSet : S.source.envMissing}`} />
                ))}
              </HStack>
            </VStack>
          </>
        )}
      </VStack>
    </Card>
  )
}

// How much room this deployment takes. The collected rows are the half that
// only grows — nothing deletes from them, by design — and the tables the
// transform layer builds are the half that is rewritten every night.
function StorageCard({ storage }: { storage: Storage }) {
  const parts = [
    { label: S.storage.records, value: storage.records },
    { label: S.storage.core, value: storage.core },
    { label: S.storage.staging, value: storage.staging },
    { label: S.storage.log, value: storage.log },
  ]
  return (
    <Card padding={5}>
      <VStack gap={4}>
        <HStack gap={4} vAlign="center" wrap="wrap">
          <StackItem size="fill">
            <Heading level={2}>{S.storage.title}</Heading>
          </StackItem>
          <Badge
            variant={storage.warnAt > 0 && storage.database >= storage.warnAt ? 'warning' : 'neutral'}
            label={`${S.storage.database}: ${fmtBytes(storage.database)}`}
          />
        </HStack>
        {/* No pruning stands behind this, deliberately: the collected rows
            are the one state nothing can rebuild. What an operator needs is
            to be told in time. */}
        {storage.warnAt > 0 && storage.database >= storage.warnAt && (
          <Banner
            status="warning"
            title={`${S.storage.over} ${fmtBytes(storage.warnAt)}`}
            description={S.storage.overHint}
            container="card"
            collapsible={false}
          />
        )}
        <Text type="supporting" color="secondary">
          {S.storage.hint}
        </Text>
        <HStack gap={5} wrap="wrap">
          {parts.map((part) => (
            <VStack key={part.label} gap={0}>
              <Text type="label">{fmtBytes(part.value)}</Text>
              <Text type="supporting" color="secondary">
                {part.label}
              </Text>
            </VStack>
          ))}
        </HStack>
      </VStack>
    </Card>
  )
}
