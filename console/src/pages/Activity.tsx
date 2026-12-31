import { useCallback, useEffect, useState } from 'react'
import { Button } from '@astryxdesign/core/Button'
import { Banner } from '@astryxdesign/core/Banner'
import { Card } from '@astryxdesign/core/Card'
import { Selector } from '@astryxdesign/core/Selector'
import { Switch } from '@astryxdesign/core/Switch'
import { EmptyState } from '@astryxdesign/core/EmptyState'
import { HStack, StackItem, VStack } from '@astryxdesign/core/Stack'
import { Table, pixel, proportional, type TableColumn } from '@astryxdesign/core/Table'
import { Heading, Text } from '@astryxdesign/core/Text'
import { Badge } from '@astryxdesign/core/Badge'
import { fetchActivity, requestBuild, QueuedError, type Activity, type Build, type NamedRun, type RunRequest } from '../api/console'
import { fmtAgo, fmtInt, fmtTook, fmtWhen } from '../lib/format'
import { PageHeader } from '../components/PageHeader'
import { Pending } from '../components/Pending'
import { S } from '../lib/strings'
import { RunStatus } from './Overview'

// How often this page re-reads. A claimed run reports when it ends, so this
// is how long an operator waits to see that it did.
const INTERVAL_MS = 5000

type RequestRow = RunRequest & { id: number } & Record<string, unknown>
type BuildRow = Build & { id: number } & Record<string, unknown>
type RunRow = NamedRun & { id: string } & Record<string, unknown>

// What has been asked for and what the collector has done. The only page that
// polls: everything on it moves while a run is under way.
export function ActivityPage() {
  const [activity, setActivity] = useState<Activity | null>(null)
  const [building, setBuilding] = useState(false)
  const [entity, setEntity] = useState('')
  const [failed, setFailed] = useState(false)
  const [notice, setNotice] = useState<{ status: 'info' | 'error'; title: string; description?: string } | null>(null)

  const refresh = useCallback(
    () =>
      fetchActivity()
        .then(setActivity)
        .catch(() => {
          /* the page keeps its last reading; the next tick corrects it */
        }),
    [],
  )

  // Polled only while somebody is looking. A console left open in a tab
  // behind everything else asked the api twelve times a minute for as long
  // as it was open, and nothing on the screen moved.
  useEffect(() => {
    let timer: ReturnType<typeof setInterval> | undefined
    const start = () => {
      if (timer !== undefined) return
      void refresh()
      timer = setInterval(() => void refresh(), INTERVAL_MS)
    }
    const stop = () => {
      if (timer === undefined) return
      clearInterval(timer)
      timer = undefined
    }
    const follow = () => (document.hidden ? stop() : start())
    follow()
    document.addEventListener('visibilitychange', follow)
    return () => {
      stop()
      document.removeEventListener('visibilitychange', follow)
    }
  }, [refresh])

  const askBuild = async () => {
    setBuilding(true)
    setNotice(null)
    try {
      const queued = await requestBuild('')
      setNotice({ status: 'info', title: `${S.build.asked} #${queued.id}`, description: S.build.askedHint })
      await refresh()
    } catch (e) {
      const message = e instanceof Error ? e.message : String(e)
      setNotice({ status: e instanceof QueuedError ? 'info' : 'error', title: message })
    } finally {
      setBuilding(false)
    }
  }

  // The run log is the long list, and the question asked of it is usually
  // about one entity or about what failed. Filtered here rather than by the
  // api: the page already holds the whole of what it was given.
  const allRuns = activity?.runs ?? []
  const entities = [...new Set(allRuns.map((r) => r.entity))].sort()
  const matches = (r: NamedRun) => (entity === '' || r.entity === entity) && (failed ? r.status !== 'ok' : true)

  const requests: RequestRow[] = (activity?.requests ?? []).map((r) => ({ ...r }))
  const builds: BuildRow[] = (activity?.builds ?? []).map((b) => ({ ...b }))
  const waiting = builds.some((b) => !b.startedAt)
  const runs: RunRow[] = allRuns.filter(matches).map((r, i) => ({ ...r, id: `${r.entity}-${r.startedAt}-${i}` }))

  const requestColumns: TableColumn<RequestRow>[] = [
    {
      key: 'state',
      header: S.activity.state,
      width: pixel(120),
      renderCell: (r) =>
        !r.claimedAt ? <Badge variant="neutral" label={S.activity.waiting} /> : !r.finishedAt ? <Badge variant="info" label={S.activity.running} /> : <RunStatus status={r.status} />,
    },
    {
      key: 'what',
      header: S.activity.entity,
      width: proportional(2),
      renderCell: (r) => (
        <VStack gap={0}>
          <Text type="body">
            #{r.id} · {r.entities.length === 0 ? S.activity.all : r.entities.join(', ')}
            {r.full ? ' · full' : ''}
          </Text>
          {r.error && (
            <Text type="supporting" color="secondary">
              {r.error}
            </Text>
          )}
        </VStack>
      ),
    },
    {
      key: 'by',
      header: S.activity.who,
      width: pixel(130),
      renderCell: (r) => (
        <Text type="body" color="secondary">
          {r.requestedBy}
        </Text>
      ),
    },
    {
      key: 'when',
      header: S.activity.when,
      width: proportional(1),
      renderCell: (r) => (
        <Text type="body" color="secondary">
          {fmtWhen(r.requestedAt)} · {fmtAgo(r.requestedAt)}
        </Text>
      ),
    },
  ]

  const buildColumns: TableColumn<BuildRow>[] = [
    {
      key: 'state',
      header: S.build.state,
      width: pixel(120),
      renderCell: (r) =>
        !r.startedAt ? <Badge variant="neutral" label={S.build.waiting} /> : !r.finishedAt ? <Badge variant="info" label={S.build.running} /> : <RunStatus status={r.status} />,
    },
    {
      key: 'what',
      header: S.build.who,
      width: proportional(2),
      renderCell: (r) => (
        <VStack gap={0}>
          <Text type="body">
            #{r.id} · {r.requestedBy ? r.requestedBy : S.build.schedule}
            {r.note ? ` · ${r.note}` : ''}
          </Text>
          {r.error && (
            <Text type="supporting" color="secondary">
              {r.error}
            </Text>
          )}
        </VStack>
      ),
    },
    {
      key: 'took',
      header: S.build.took,
      width: pixel(90),
      align: 'end',
      renderCell: (r) => (
        <Text type="body" color="secondary">
          {r.startedAt ? fmtTook(r.startedAt, r.finishedAt) || '—' : '—'}
        </Text>
      ),
    },
    {
      key: 'when',
      header: S.build.when,
      width: proportional(1),
      renderCell: (r) => {
        const at = r.startedAt ?? r.requestedAt
        return (
          <Text type="body" color="secondary">
            {fmtWhen(at)} · {fmtAgo(at)}
          </Text>
        )
      },
    },
  ]

  const runColumns: TableColumn<RunRow>[] = [
    { key: 'status', header: S.activity.state, width: pixel(120), renderCell: (r) => <RunStatus status={r.status} /> },
    {
      key: 'entity',
      header: S.activity.entity,
      width: proportional(2),
      renderCell: (r) => (
        <VStack gap={0}>
          <Text type="body">{r.entity}</Text>
          {r.error && (
            <Text type="supporting" color="secondary">
              {r.error}
            </Text>
          )}
        </VStack>
      ),
    },
    {
      key: 'records',
      header: S.entities.records,
      width: pixel(110),
      align: 'end',
      renderCell: (r) => <Text type="body">{r.records === null ? '—' : fmtInt(r.records)}</Text>,
    },
    {
      key: 'took',
      header: S.activity.took,
      width: pixel(90),
      align: 'end',
      renderCell: (r) => (
        <Text type="body" color="secondary">
          {fmtTook(r.startedAt, r.finishedAt) || '—'}
        </Text>
      ),
    },
    {
      key: 'when',
      header: S.activity.when,
      width: proportional(1),
      renderCell: (r) => (
        <Text type="body" color="secondary">
          {fmtWhen(r.startedAt)} · {fmtAgo(r.startedAt)}
        </Text>
      ),
    },
  ]

  return (
    <VStack gap={5}>
      <PageHeader title={S.nav.activity} subtitle={S.activity.hint} />

      {notice && (
        <Banner
          status={notice.status}
          title={notice.title}
          description={notice.description}
          container="card"
          collapsible={false}
          isDismissable
          onDismiss={() => setNotice(null)}
        />
      )}

      <Card padding={5}>
        <VStack gap={4}>
          <Heading level={2}>{S.activity.requests}</Heading>
          {activity === null ? (
            <Pending />
          ) : requests.length === 0 ? (
            <EmptyState title={S.activity.none} isCompact />
          ) : (
            <Table data={requests} columns={requestColumns} idKey="id" density="compact" hasHover />
          )}
        </VStack>
      </Card>

      <Card padding={5}>
        <VStack gap={4}>
          <HStack gap={4} vAlign="center" wrap="wrap">
            <StackItem size="fill">
              <VStack gap={1}>
                <Heading level={2}>{S.build.title}</Heading>
                <Text type="supporting" color="secondary">
                  {S.build.hint}
                </Text>
              </VStack>
            </StackItem>
            <Button label={S.build.ask} variant="secondary" isLoading={building} isDisabled={waiting} onClick={() => void askBuild()} />
          </HStack>
          {activity === null ? (
            <Pending />
          ) : builds.length === 0 ? (
            <EmptyState title={S.build.none} description={S.build.noneHint} isCompact />
          ) : (
            <Table data={builds} columns={buildColumns} idKey="id" density="compact" hasHover />
          )}
        </VStack>
      </Card>

      <Card padding={5}>
        <VStack gap={4}>
          <HStack gap={4} vAlign="center" wrap="wrap">
            <StackItem size="fill">
              <Heading level={2}>{S.activity.runs}</Heading>
            </StackItem>
            {entities.length > 1 && (
              <Selector
                label={S.activity.entity}
                value={entity}
                onChange={setEntity}
                options={[{ value: '', label: S.activity.everyEntity }, ...entities.map((name) => ({ value: name, label: name }))]}
                width={220}
              />
            )}
            <Switch label={S.activity.onlyFailed} value={failed} onChange={setFailed} />
          </HStack>
          {activity === null ? (
            <Pending />
          ) : runs.length === 0 ? (
            <EmptyState title={allRuns.length === 0 ? S.activity.noRuns : S.activity.noneMatch} isCompact />
          ) : (
            <Table data={runs} columns={runColumns} idKey="id" density="compact" hasHover />
          )}
        </VStack>
      </Card>
    </VStack>
  )
}
