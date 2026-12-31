import { useState } from 'react'
import { Badge } from '@astryxdesign/core/Badge'
import { Banner } from '@astryxdesign/core/Banner'
import { Button } from '@astryxdesign/core/Button'
import { Card } from '@astryxdesign/core/Card'
import { Code } from '@astryxdesign/core/Code'
import { HStack, StackItem, VStack } from '@astryxdesign/core/Stack'
import { Table, pixel, proportional, type TableColumn } from '@astryxdesign/core/Table'
import { Heading, Text } from '@astryxdesign/core/Text'
import { fetchStaging, type StagingReport, type StagingTable } from '../../api/console'
import { Pending } from '../../components/Pending'
import { fmtInt } from '../../lib/format'
import { S } from '../../lib/strings'

type Row = StagingTable & { id: string } & Record<string, unknown>

// The one failure nothing else in the system reports. A declared mapping is
// read against the records by the dry run and by the stored-records tab; a
// hand-written model has no declaration to read, so a column name spelled
// wrong there produces a column of nulls, a build that succeeds, and a tile
// that is empty with nothing saying why.
//
// A column can also be empty because the source has no such field, which is
// just as true and not a fault. The page says both and leaves the judgement
// where it belongs.
export function StagingPanel() {
  const [report, setReport] = useState<StagingReport | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  const run = async () => {
    setBusy(true)
    setError(null)
    try {
      setReport(await fetchStaging())
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }

  const rows: Row[] = (report?.tables ?? []).map((t) => ({ ...t, id: t.name }))
  const columns: TableColumn<Row>[] = [
    {
      key: 'name',
      header: S.staging.table,
      width: proportional(2),
      renderCell: (r) => <Code>{r.name}</Code>,
    },
    {
      key: 'rows',
      header: S.staging.rows,
      width: pixel(120),
      align: 'end',
      renderCell: (r) => (
        <Text type="body" color={r.rows === 0 ? 'secondary' : 'primary'}>
          {fmtInt(r.rows)}
        </Text>
      ),
    },
    {
      key: 'empty',
      header: S.staging.empty,
      width: proportional(3),
      renderCell: (r) =>
        r.rows === 0 ? (
          <Text type="supporting" color="secondary">
            {S.staging.noRows}
          </Text>
        ) : r.empty.length === 0 ? (
          <Badge variant="success" label={S.staging.allFilled} />
        ) : (
          <HStack gap={2} wrap="wrap">
            {r.empty.map((column) => (
              <Badge key={column} variant="warning" label={column} />
            ))}
          </HStack>
        ),
    },
  ]

  return (
    <VStack gap={5}>
      <Card padding={5}>
        <VStack gap={4}>
          <HStack gap={4} vAlign="center" wrap="wrap">
            <StackItem size="fill">
              <VStack gap={1}>
                <Heading level={2}>{S.staging.title}</Heading>
                <Text type="supporting" color="secondary">
                  {S.staging.hint}
                </Text>
              </VStack>
            </StackItem>
            {report && (
              <Badge
                variant={report.empty === 0 ? 'success' : 'warning'}
                label={report.empty === 0 ? S.staging.none : `${report.empty} ${S.staging.found}`}
              />
            )}
            <Button label={report ? S.staging.again : S.staging.run} variant="secondary" isLoading={busy} onClick={() => void run()} />
          </HStack>

          <Text type="supporting" color="secondary">
            {S.staging.cost}
          </Text>

          {error && <Banner status="error" title={error} container="card" collapsible={false} />}
          {busy && report === null && <Pending rows={4} />}
          {report && report.empty > 0 && (
            <Banner status="warning" title={S.staging.why} description={S.staging.whyHint} container="card" collapsible={false} />
          )}
          {report && rows.length > 0 && <Table data={rows} columns={columns} idKey="id" density="compact" hasHover />}
          {report && rows.length === 0 && (
            <Text type="body" color="secondary">
              {S.staging.nothingBuilt}
            </Text>
          )}
        </VStack>
      </Card>
    </VStack>
  )
}
