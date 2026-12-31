import { useState } from 'react'
import { Badge } from '@astryxdesign/core/Badge'
import { Banner } from '@astryxdesign/core/Banner'
import { Button } from '@astryxdesign/core/Button'
import { Card } from '@astryxdesign/core/Card'
import { Code } from '@astryxdesign/core/Code'
import { Selector } from '@astryxdesign/core/Selector'
import { HStack, StackItem, VStack } from '@astryxdesign/core/Stack'
import { Switch } from '@astryxdesign/core/Switch'
import { Table, pixel, proportional, type TableColumn } from '@astryxdesign/core/Table'
import { Heading, Text } from '@astryxdesign/core/Text'
import { dryRun, type DeclaredEntity, type DryRun, type FieldProbe, type PayloadKey } from '../../api/console'
import { fmtInt } from '../../lib/format'
import { S } from '../../lib/strings'

// One page from the real system, with nothing written — and the mapping read
// against it. A path that names nothing is the one failure the rest of the
// system cannot report: the source answers, the run succeeds, and the column
// downstream is null in every row.
export function DryRunPanel({
  entities,
  entity,
  onEntity,
  body,
}: {
  entities: DeclaredEntity[]
  entity: string
  onEntity: (entity: string) => void
  // The body being edited, sent when it differs from what is saved, so a
  // change can be tried before it is kept.
  body?: string
}) {
  const [result, setResult] = useState<DryRun | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const chosen = entity || entities[0]?.name || ''
  const declared = entities.find((e) => e.name === chosen)

  const run = async () => {
    setBusy(true)
    setError(null)
    setResult(null)
    try {
      setResult(await dryRun(chosen, body))
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }

  const probes = result?.fields ?? []
  const absent = probes.filter((p) => !p.constant && p.absent > 0)
  const allNull = probes.filter((p) => !p.constant && p.absent === 0 && p.present === 0)

  return (
    <VStack gap={5}>
      <Card padding={5}>
        <VStack gap={4}>
          <Heading level={2}>{S.config.dryRun}</Heading>
          <Text type="supporting" color="secondary">
            {S.config.dryRunHint}
          </Text>
          <HStack gap={3} vAlign="end" wrap="wrap">
            <Selector
              label={S.config.dryRunOn}
              options={entities.map((e) => ({ value: e.name, label: e.name }))}
              value={chosen}
              onChange={onEntity}
              width={260}
            />
            <Button label={S.config.dryRunRun} variant="secondary" isDisabled={!chosen} isLoading={busy} onClick={() => void run()} />
          </HStack>
          {error && <Banner status="error" title={error} container="card" collapsible={false} />}
          {result && !result.ok && <Banner status="error" title={S.config.dryRunFailed} description={result.error} container="card" collapsible={false} />}
          {result?.ok && (
            <HStack gap={2} vAlign="center" wrap="wrap">
              <Badge variant="success" label={`${S.config.dryRunOk} ${fmtInt(result.records ?? 0)} ${S.config.dryRunRecords}`} />
              {result.more && <Badge variant="neutral" label={S.config.dryRunMore} />}
              {result.probed ? <Badge variant="neutral" label={`${S.config.probed} ${fmtInt(result.probed)}`} /> : null}
              <Text type="supporting" color="secondary">
                {result.took}
              </Text>
            </HStack>
          )}
        </VStack>
      </Card>

      {result?.ok && (
        <Card padding={5}>
          <VStack gap={4}>
            <Heading level={2}>{S.config.probe}</Heading>
            <Text type="supporting" color="secondary">
              {S.config.probeHint}
            </Text>
            {(declared?.fields ?? []).length === 0 ? (
              <Text type="body" color="secondary">
                {S.config.noFields}
              </Text>
            ) : (
              <>
                {absent.length > 0 && (
                  <Banner
                    status="error"
                    title={`${absent.length} ${S.config.probeAbsent}`}
                    description={absent.map((p) => `${p.column} ← ${p.from}`).join(' · ')}
                    container="card"
                    collapsible={false}
                  />
                )}
                {absent.length === 0 && allNull.length > 0 && (
                  <Banner
                    status="warning"
                    title={`${allNull.length} ${S.config.probeNull}`}
                    description={allNull.map((p) => p.column).join(' · ')}
                    container="card"
                    collapsible={false}
                  />
                )}
                {absent.length === 0 && allNull.length === 0 && <Banner status="info" title={S.config.probeOk} container="card" collapsible={false} />}
                <ProbeTable probes={probes} />
              </>
            )}
          </VStack>
        </Card>
      )}

      {result?.ok && <KeysCard keys={result.keys ?? []} mapped={(declared?.fields ?? []).length > 0} />}

      {result?.ok && (result.payloads ?? []).length > 0 && (
        <Card padding={5}>
          <VStack gap={4}>
            <Heading level={2}>{S.config.payloads}</Heading>
            {(result.payloads ?? []).map((record) => (
              <VStack key={record.externalId} gap={1}>
                <Text type="label">{record.externalId}</Text>
                <pre style={{ margin: 0, overflowX: 'auto', maxHeight: 220 }}>
                  <Code>{JSON.stringify(record.payload, null, 2)}</Code>
                </pre>
              </VStack>
            ))}
          </VStack>
        </Card>
      )}
    </VStack>
  )
}

type ProbeRow = FieldProbe & { id: string } & Record<string, unknown>

export function ProbeTable({ probes }: { probes: FieldProbe[] }) {
  const rows: ProbeRow[] = probes.map((probe) => ({ ...probe, id: probe.column }))
  const columns: TableColumn<ProbeRow>[] = [
    {
      key: 'column',
      header: S.config.column,
      width: proportional(2),
      renderCell: (r) => (
        <HStack gap={2} vAlign="center" wrap="wrap">
          <Code>{r.column}</Code>
          {r.constant && <Badge variant="neutral" label={S.config.constant} />}
        </HStack>
      ),
    },
    {
      key: 'from',
      header: S.config.from,
      width: proportional(2),
      renderCell: (r) => (r.from ? <Code>{r.from}</Code> : <Text type="supporting" color="secondary">{S.config.none}</Text>),
    },
    {
      key: 'present',
      header: S.config.present,
      width: pixel(110),
      align: 'end',
      renderCell: (r) => (r.constant ? <Text type="body" color="secondary">—</Text> : <Text type="body">{fmtInt(r.present)}</Text>),
    },
    {
      key: 'null',
      header: S.config.emptyValue,
      width: pixel(90),
      align: 'end',
      renderCell: (r) =>
        r.constant ? (
          <Text type="body" color="secondary">
            —
          </Text>
        ) : (
          <Text type="body" color={r.null > 0 ? 'primary' : 'secondary'}>
            {fmtInt(r.null)}
          </Text>
        ),
    },
    {
      key: 'absent',
      header: S.config.absent,
      width: pixel(150),
      align: 'end',
      renderCell: (r) =>
        r.constant ? (
          <Text type="body" color="secondary">
            —
          </Text>
        ) : r.absent > 0 ? (
          <Badge variant="error" label={fmtInt(r.absent)} />
        ) : (
          <Text type="body" color="secondary">
            0
          </Text>
        ),
    },
    {
      key: 'sample',
      header: S.config.sample,
      width: proportional(3),
      renderCell: (r) => (
        <Text type="supporting" color="secondary">
          {r.sample ?? ''}
        </Text>
      ),
    },
  ]
  return <Table data={rows} columns={columns} idKey="id" density="compact" hasHover />
}

type KeyRow = PayloadKey & { id: string } & Record<string, unknown>

// The other half of the answer: what the source sent that nothing reads. On a
// system whose rows are two hundred columns wide this is how a field nobody
// knew about is found.
export function KeysCard({ keys, mapped }: { keys: PayloadKey[]; mapped: boolean }) {
  const [onlyUnmapped, setOnlyUnmapped] = useState(false)
  const shown = onlyUnmapped ? keys.filter((key) => !key.mapped) : keys
  const rows: KeyRow[] = shown.map((key) => ({ ...key, id: key.path }))

  const columns: TableColumn<KeyRow>[] = [
    {
      key: 'path',
      header: S.config.from,
      width: proportional(3),
      renderCell: (r) => (
        <HStack gap={2} vAlign="center" wrap="wrap">
          <Code>{r.path}</Code>
          {mapped && (r.mapped ? <Badge variant="success" label={S.config.mapped} /> : <Badge variant="neutral" label={S.config.unmapped} />)}
        </HStack>
      ),
    },
    {
      key: 'kind',
      header: S.config.type,
      width: pixel(90),
      renderCell: (r) => (
        <Text type="supporting" color="secondary">
          {r.kind}
        </Text>
      ),
    },
    {
      key: 'count',
      header: S.config.keyCount,
      width: pixel(110),
      align: 'end',
      renderCell: (r) => <Text type="body">{fmtInt(r.count)}</Text>,
    },
    {
      key: 'sample',
      header: S.config.sample,
      width: proportional(3),
      renderCell: (r) => (
        <Text type="supporting" color="secondary">
          {r.sample ?? ''}
        </Text>
      ),
    },
  ]

  return (
    <Card padding={5}>
      <VStack gap={4}>
        <HStack gap={3} vAlign="center" wrap="wrap">
          <StackItem size="fill">
            <Heading level={2}>{S.config.keys}</Heading>
          </StackItem>
          {mapped && <Switch label={S.config.onlyUnmapped} value={onlyUnmapped} onChange={setOnlyUnmapped} />}
          <Text type="supporting" color="secondary">
            {fmtInt(keys.length)}
          </Text>
        </HStack>
        <Text type="supporting" color="secondary">
          {S.config.keysHint}
        </Text>
        <Table data={rows} columns={columns} idKey="id" density="compact" hasHover />
      </VStack>
    </Card>
  )
}
