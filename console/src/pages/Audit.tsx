import { useCallback, useEffect, useState } from 'react'
import { Badge } from '@astryxdesign/core/Badge'
import { Banner } from '@astryxdesign/core/Banner'
import { Button } from '@astryxdesign/core/Button'
import { Card } from '@astryxdesign/core/Card'
import { EmptyState } from '@astryxdesign/core/EmptyState'
import { Selector } from '@astryxdesign/core/Selector'
import { HStack, StackItem, VStack } from '@astryxdesign/core/Stack'
import { Table, pixel, proportional, type TableColumn } from '@astryxdesign/core/Table'
import { Text } from '@astryxdesign/core/Text'
import { fetchAudit, type AuditEvent } from '../api/console'
import { PageHeader } from '../components/PageHeader'
import { Pending } from '../components/Pending'
import { fmtAgo, fmtWhen } from '../lib/format'
import { S } from '../lib/strings'

type Row = AuditEvent & { id: number } & Record<string, unknown>

// The other half of the question the configuration and the rules answer with
// their versions: who did it, when, and from where — and the only record of
// what keeps no version of its own, such as a secret written or an account
// removed. A refused sign-in is here too, which is what makes a run of them
// visible at all.
export function AuditPage() {
  const [events, setEvents] = useState<AuditEvent[] | null>(null)
  const [actions, setActions] = useState<string[]>([])
  const [action, setAction] = useState('')
  const [more, setMore] = useState(false)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const load = useCallback(
    async (before: number, kind: string) => {
      setBusy(true)
      try {
        const page = await fetchAudit(before, kind)
        setActions(page.actions)
        setEvents((held) => (before > 0 && held ? [...held, ...page.events] : page.events))
        // A full page may have more behind it; a short one is the end of
        // the log, and the button goes away rather than asking for a page
        // that is not there.
        setMore(page.events.length >= page.limit)
        setError(null)
      } catch (e) {
        setError(e instanceof Error ? e.message : String(e))
      } finally {
        setBusy(false)
      }
    },
    [],
  )

  useEffect(() => {
    void load(0, action)
  }, [load, action])

  const rows: Row[] = (events ?? []).map((e) => ({ ...e }))
  const oldest = rows.length > 0 ? rows[rows.length - 1].id : 0

  const columns: TableColumn<Row>[] = [
    {
      key: 'when',
      header: S.audit.when,
      width: proportional(1),
      renderCell: (r) => (
        <Text type="body" color="secondary">
          {fmtWhen(r.at)} · {fmtAgo(r.at)}
        </Text>
      ),
    },
    {
      key: 'what',
      header: S.audit.what,
      width: pixel(190),
      renderCell: (r) => <Badge variant={tone(r.action)} label={S.audit.actions[r.action] ?? r.action} />,
    },
    {
      key: 'who',
      header: S.audit.who,
      width: pixel(130),
      renderCell: (r) => <Text type="body">{r.actor || S.audit.anonymous}</Text>,
    },
    {
      key: 'target',
      header: S.audit.target,
      width: proportional(2),
      renderCell: (r) => (
        <VStack gap={0}>
          <Text type="body">{r.target ?? ''}</Text>
          {r.detail && (
            <Text type="supporting" color="secondary">
              {r.detail}
            </Text>
          )}
        </VStack>
      ),
    },
    {
      key: 'address',
      header: S.audit.address,
      width: pixel(130),
      renderCell: (r) => (
        <Text type="supporting" color="secondary">
          {r.address ?? ''}
        </Text>
      ),
    },
  ]

  return (
    <VStack gap={5}>
      <PageHeader
        title={S.audit.title}
        subtitle={S.audit.hint}
        actions={
          <Selector
            label={S.audit.what}
            value={action}
            onChange={setAction}
            options={[{ value: '', label: S.audit.all }, ...actions.map((name) => ({ value: name, label: S.audit.actions[name] ?? name }))]}
            width={260}
          />
        }
      />

      {error && <Banner status="error" title={error} container="card" collapsible={false} />}

      <Card padding={5}>
        <VStack gap={4}>
          {events === null ? (
            <Pending />
          ) : rows.length === 0 ? (
            <EmptyState title={S.audit.none} description={S.audit.noneHint} isCompact />
          ) : (
            <>
              <Table data={rows} columns={columns} idKey="id" density="compact" hasHover />
              {more && (
                <HStack gap={3} vAlign="center">
                  <StackItem size="fill" />
                  <Button label={S.audit.more} variant="ghost" isLoading={busy} onClick={() => void load(oldest, action)} />
                </HStack>
              )}
            </>
          )}
        </VStack>
      </Card>
    </VStack>
  )
}

// A refused sign-in and a lock are the two rows somebody is looking for when
// they open this page at all.
function tone(action: string): 'neutral' | 'warning' | 'error' | 'info' {
  if (action === 'sign-in.refused') return 'warning'
  if (action === 'sign-in.locked') return 'error'
  if (action.startsWith('sign-in') || action === 'deployment.claim') return 'info'
  return 'neutral'
}
