import { useState } from 'react'
import { Badge } from '@astryxdesign/core/Badge'
import { Banner } from '@astryxdesign/core/Banner'
import { Button } from '@astryxdesign/core/Button'
import { Card } from '@astryxdesign/core/Card'
import { Code } from '@astryxdesign/core/Code'
import { MultiSelector } from '@astryxdesign/core/MultiSelector'
import { Selector } from '@astryxdesign/core/Selector'
import { HStack, StackItem, VStack } from '@astryxdesign/core/Stack'
import { Heading, Text } from '@astryxdesign/core/Text'
import { TextInput } from '@astryxdesign/core/TextInput'
import { dryRun, fetchStoredRecords, type DeclaredEntity, type Edit, type FieldRef, type PayloadKey, type Vocabulary } from '../../../api/console'
import { S } from '../../../lib/strings'
import { useReportUnapplied, useUnapplied } from './unapplied'
import { field, stagingOf } from './vocabulary'

type Row = {
  column: string
  contractType: string
  inContract: boolean
  from: string
  type: string
  words: string[]
  dateFormat: string
  default: string
}

// The declared mapping of one entity: one row per column of the contract
// entity it produces, each read from a path in the payload or given a
// constant. The paths are offered from records the source actually
// returned — collected ones first, a dry run if there are none — because
// a path typed from memory is the misspelling nothing else reports.
export function FieldsForm({
  entity,
  body,
  vocabulary,
  onSubmit,
  onCancel,
  onUnapplied,
}: {
  entity: DeclaredEntity
  body: string
  vocabulary: Vocabulary
  onSubmit: (edit: Edit) => Promise<void>
  onCancel: () => void
  // Says whether closing this form would lose something typed into it.
  onUnapplied: (unapplied: boolean) => void
}) {
  const T = S.forms.fields
  const target = stagingOf(entity.name, entity.staging)
  const contract = vocabulary.entities.find((c) => c.name === target)
  const declared = new Map((entity.fields ?? []).map((f) => [f.column, f]))

  const toRow = (column: string, contractType: string, inContract: boolean, f?: FieldRef): Row => {
    const words = (f?.apply ?? []).filter((a) => !a.startsWith('date:'))
    const date = (f?.apply ?? []).find((a) => a.startsWith('date:'))
    return {
      column,
      contractType,
      inContract,
      from: f?.from ?? '',
      type: f?.type ?? contractType,
      words,
      dateFormat: date ? date.slice('date:'.length) : '',
      default: f?.default ?? '',
    }
  }
  const initial: Row[] = (contract?.columns ?? []).map((c) => toRow(c.name, c.type, true, declared.get(c.name)))
  for (const f of entity.fields ?? []) {
    if (!initial.some((r) => r.column === f.column)) initial.push(toRow(f.column, f.type ?? '', false, f))
  }

  const [rows, setRows] = useState<Row[]>(initial)
  const [keys, setKeys] = useState<PayloadKey[] | null>(null)
  const [reading, setReading] = useState<'stored' | 'live' | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useReportUnapplied(useUnapplied(rows), onUnapplied)

  const update = (i: number, patch: Partial<Row>) => setRows(rows.map((r, j) => (j === i ? { ...r, ...patch } : r)))

  const readSamples = async (how: 'stored' | 'live') => {
    setReading(how)
    setError(null)
    try {
      const found = how === 'stored' ? (await fetchStoredRecords(entity.name)).keys : (await dryRun(entity.name, body)).keys
      setKeys(found ?? [])
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setReading(null)
    }
  }

  const submit = async () => {
    setBusy(true)
    setError(null)
    try {
      const fields: FieldRef[] = rows
        .filter((r) => r.from.trim() !== '' || r.default.trim() !== '')
        .map((r) => ({
          column: r.column,
          from: r.from.trim(),
          type: r.type,
          apply: [...r.words, ...(r.dateFormat.trim() ? [`date:${r.dateFormat.trim()}`] : [])],
          default: r.default.trim(),
        }))
      await onSubmit({ fields: { entity: entity.name, fields } })
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }

  const sampleOf = (path: string) => keys?.find((k) => k.path === path)?.sample
  const pathOptions = [{ value: vocabulary.idRef, label: `${vocabulary.idRef} (${S.config.identity})` }, ...(keys ?? []).map((k) => ({ value: k.path, label: k.sample ? `${k.path} — ${k.sample}` : k.path }))]
  const typeOptions = vocabulary.columnTypes.map((t) => ({ value: t, label: t }))
  const wordOptions = vocabulary.applyWords.map((w) => ({ value: w, label: w }))
  const mapped = rows.filter((r) => r.from.trim() !== '' || r.default.trim() !== '').length

  return (
    <Card padding={5}>
      <VStack gap={4}>
        <HStack gap={3} vAlign="center" wrap="wrap">
          <StackItem size="fill">
            <Heading level={2}>{`${T.title}: ${entity.name}`}</Heading>
          </StackItem>
          <Badge variant={contract ? 'info' : 'error'} label={`${T.target}: stg_${target}${contract ? '' : ` · ${T.notInContract}`}`} />
          <Badge variant="neutral" label={`${mapped}/${rows.length} ${T.mapped}`} />
        </HStack>
        <Text type="supporting" color="secondary">
          {T.hint} {S.forms.howItWorks}
        </Text>
        {error && <Banner status="error" title={error} container="card" collapsible={false} />}

        <HStack gap={3} vAlign="center" wrap="wrap">
          <Text type="label">{T.samples}</Text>
          <Button label={T.samplesStored} size="sm" variant="secondary" isLoading={reading === 'stored'} onClick={() => void readSamples('stored')} />
          <Button label={T.samplesLive} size="sm" variant="secondary" isLoading={reading === 'live'} onClick={() => void readSamples('live')} />
          {keys !== null && <Badge variant={keys.length > 0 ? 'success' : 'warning'} label={`${keys.length} ${T.samplesCount}`} />}
          {keys === null && (
            <Text type="supporting" color="secondary">
              {T.samplesNone}
            </Text>
          )}
        </HStack>

        <VStack gap={3}>
          {rows.map((r, i) => (
            <VStack key={r.column} gap={2}>
              <HStack gap={3} vAlign="end" wrap="wrap">
                <StackItem size="static">
                  <VStack gap={1}>
                    <HStack gap={2} vAlign="center">
                      <Code>{r.column}</Code>
                      {!r.inContract && <Badge variant="warning" label={T.extra} />}
                    </HStack>
                    <Text type="supporting" color="secondary">
                      {r.contractType}
                    </Text>
                  </VStack>
                </StackItem>
                <TextInput label={T.from} value={r.from} onChange={(v) => update(i, { from: v })} width={field(240)} />
                {keys && keys.length > 0 && (
                  <Selector label={T.pick} value={pathOptions.some((o) => o.value === r.from) ? r.from : ''} onChange={(v) => update(i, { from: v })} options={pathOptions} width={field(260)} hasSearch />
                )}
                <Selector label={T.type} value={r.type} onChange={(v) => update(i, { type: v })} options={typeOptions.some((o) => o.value === r.type) ? typeOptions : [...typeOptions, { value: r.type, label: r.type }]} width={field(140)} />
                <MultiSelector label={T.apply} value={r.words} onChange={(v) => update(i, { words: v })} options={wordOptions} width={field(200)} />
                {(r.type === 'date' || r.type === 'timestamptz') && <TextInput label={T.dateFormat} description={T.dateFormatHint} value={r.dateFormat} onChange={(v) => update(i, { dateFormat: v })} width={field(160)} />}
                <TextInput label={T.default} value={r.default} onChange={(v) => update(i, { default: v })} width={field(180)} />
              </HStack>
              {r.from && sampleOf(r.from) !== undefined && (
                <Text type="supporting" color="secondary">
                  {T.sample}: {sampleOf(r.from)}
                </Text>
              )}
            </VStack>
          ))}
        </VStack>

        <HStack gap={3} vAlign="center" wrap="wrap">
          <StackItem size="fill" />
          <Button label={S.forms.cancel} variant="ghost" onClick={onCancel} />
          <Button label={S.forms.apply} variant="primary" isDisabled={!contract} isLoading={busy} onClick={() => void submit()} />
        </HStack>
      </VStack>
    </Card>
  )
}
