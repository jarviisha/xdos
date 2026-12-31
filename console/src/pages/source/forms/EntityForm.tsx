import { useState } from 'react'
import { Banner } from '@astryxdesign/core/Banner'
import { Button } from '@astryxdesign/core/Button'
import { Card } from '@astryxdesign/core/Card'
import { Selector } from '@astryxdesign/core/Selector'
import { HStack, StackItem, VStack } from '@astryxdesign/core/Stack'
import { Heading, Text } from '@astryxdesign/core/Text'
import { TextArea } from '@astryxdesign/core/TextArea'
import { TextInput } from '@astryxdesign/core/TextInput'
import type { DeclaredEntity, Edit, Setting, Vocabulary } from '../../../api/console'
import { S } from '../../../lib/strings'
import { useReportUnapplied, useUnapplied } from './unapplied'
import { field, splitList, stagingOf } from './vocabulary'

// One entity: where its records are, what identifies one, how the walk
// asks for them. New or existing; for an existing one the fields block is
// left alone unless the entity reads from an anchor, in which case what it
// inherited is written out so nothing is lost when the alias goes.
export function EntityForm({
  kind,
  entity,
  suggestedStaging,
  vocabulary,
  onSubmit,
  onCancel,
  onUnapplied,
}: {
  kind: string
  entity?: DeclaredEntity
  // For a new entity: the contract entity it was picked to produce.
  suggestedStaging?: string
  vocabulary: Vocabulary
  onSubmit: (edit: Edit) => Promise<void>
  onCancel: () => void
  // Says whether closing this form would lose something typed into it.
  onUnapplied: (unapplied: boolean) => void
}) {
  const T = S.forms.entity
  const e = entity
  // The name is the collector's word for what is collected, optionally
  // qualified by a part; the contract entity it produces is chosen apart.
  const [base, setBase] = useState(e ? e.name.split('.')[0] : (vocabulary.sourceEntities.includes(suggestedStaging ?? '') ? suggestedStaging ?? '' : vocabulary.sourceEntities[0] ?? ''))
  const [part, setPart] = useState(e ? e.name.split('.').slice(1).join('.') : '')
  const name = part.trim() ? `${base}.${part.trim()}` : base
  const [staging, setStaging] = useState(e ? stagingOf(e.name, e.staging) : suggestedStaging ?? '')
  const [path, setPath] = useState(e?.path ?? '')
  const [query, setQuery] = useState<Setting[]>((e?.query ?? []).map((q) => ({ name: q.name, value: q.value ?? '' })))
  const [recordsPath, setRecordsPath] = useState(e?.recordsPath ?? '')
  const [idField, setIdField] = useState((e?.idField ?? []).join(', '))
  const [walk, setWalk] = useState(e?.walk && e.walk !== 'incremental' ? e.walk : 'full')
  const w = e?.window
  const [startParam, setStartParam] = useState(w?.startParam ?? '')
  const [endParam, setEndParam] = useState(w?.endParam ?? '')
  const [format, setFormat] = useState(w?.format ?? vocabulary.windowFormats[0] ?? '')
  const [chunk, setChunk] = useState(w?.chunk ?? '1month')
  const [notBefore, setNotBefore] = useState(w?.notBefore ?? '')
  const p = e?.pagination
  const [pageKind, setPageKind] = useState(p?.kind ?? 'none')
  const [nextPath, setNextPath] = useState(p?.nextPath ?? '')
  const [param, setParam] = useState(p?.param ?? '')
  const [pageParam, setPageParam] = useState(p?.pageParam ?? '')
  const [offsetParam, setOffsetParam] = useState(p?.offsetParam ?? '')
  const [sizeParam, setSizeParam] = useState(p?.sizeParam ?? '')
  const [size, setSize] = useState(p?.size ? String(p.size) : '')
  const [firstPage, setFirstPage] = useState(p?.firstPage !== undefined ? String(p.firstPage) : '')
  const [totalPath, setTotalPath] = useState(p?.totalPath ?? '')
  const [totalPagesPath, setTotalPagesPath] = useState(p?.totalPagesPath ?? '')
  const [sql, setSql] = useState(e?.sql ?? '')
  const [cursorFields, setCursorFields] = useState((e?.cursorFields ?? []).join(', '))
  const [cursorStart, setCursorStart] = useState((e?.cursorStart ?? []).join(', '))
  const [pageSize, setPageSize] = useState(e?.pageSize ? String(e.pageSize) : '')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  useReportUnapplied(
    useUnapplied({
      base, part, staging, path, query, recordsPath, idField, walk,
      startParam, endParam, format, chunk, notBefore,
      pageKind, nextPath, param, pageParam, offsetParam, sizeParam, size, firstPage, totalPath, totalPagesPath,
      sql, cursorFields, cursorStart, pageSize,
    }),
    onUnapplied,
  )

  const submit = async () => {
    setBusy(true)
    setError(null)
    try {
      const number = (text: string) => (text.trim() === '' ? undefined : Number(text))
      const declared: DeclaredEntity = {
        name: name.trim(),
        walk: kind === 'sql' ? 'full' : walk,
        generated: false,
        staging: staging || undefined,
        idField: splitList(idField),
        // An entity that read from an anchor is written out with what it
        // inherited; one written in full keeps its own fields block.
        fields: e?.inherits ? (e.fields ?? []) : undefined,
      }
      if (kind === 'sql') {
        declared.sql = sql
        declared.cursorFields = splitList(cursorFields)
        declared.cursorStart = splitList(cursorStart)
        declared.pageSize = number(pageSize)
      } else {
        declared.path = path
        declared.query = query.filter((q) => q.name.trim() !== '')
        declared.recordsPath = recordsPath
        declared.pagination = {
          kind: pageKind,
          nextPath: pageKind === 'cursor' ? nextPath : '',
          param: pageKind === 'cursor' ? param : '',
          pageParam: pageKind === 'page' ? pageParam : '',
          offsetParam: pageKind === 'offset' ? offsetParam : '',
          sizeParam: pageKind === 'page' || pageKind === 'offset' ? sizeParam : '',
          size: pageKind === 'page' || pageKind === 'offset' ? number(size) : undefined,
          firstPage: pageKind === 'page' ? number(firstPage) : undefined,
          totalPath: pageKind === 'none' ? '' : totalPath,
          totalPagesPath: pageKind === 'none' ? '' : totalPagesPath,
        }
        if (walk === 'window') declared.window = { startParam, endParam, format, chunk, notBefore }
      }
      await onSubmit({ entity: { name: e?.name ?? name.trim(), rename: e && name.trim() !== e.name ? name.trim() : undefined, entity: declared } })
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err))
    } finally {
      setBusy(false)
    }
  }

  const contractNames = vocabulary.entities.map((c) => ({ value: c.name, label: c.name }))

  return (
    <Card padding={5}>
      <VStack gap={4}>
        <Heading level={2}>{e === undefined ? T.newTitle : `${T.editTitle} ${e.name}`}</Heading>
        <Text type="supporting" color="secondary">
          {S.forms.howItWorks}
        </Text>
        {error && <Banner status="error" title={error} container="card" collapsible={false} />}
        {e && name !== e.name && <Banner status="warning" title={`${T.renamed}: ${e.name} → ${name}`} description={T.renamedHint} container="card" collapsible={false} />}
        {e?.inherits && <Banner status="warning" title={`${T.inherits} &${e.inherits}`} description={T.inheritsHint} container="card" collapsible={false} />}
        {e?.anchor && <Banner status="warning" title={`${T.anchor} (&${e.anchor})`} description={T.anchorHint} container="card" collapsible={false} />}

        <HStack gap={3} wrap="wrap" vAlign="start">
          <Selector label={T.name} description={T.nameHint} value={base} onChange={setBase} options={vocabulary.sourceEntities.map((n) => ({ value: n, label: n }))} width={field(220)} hasSearch />
          <TextInput label={T.part} description={T.partHint} value={part} onChange={setPart} width={field(160)} />
          <Selector label={T.staging} description={T.stagingHint} value={staging} onChange={setStaging} options={contractNames} width={field(300)} hasSearch />
        </HStack>

        {kind === 'sql' ? (
          <VStack gap={4}>
            <TextArea label={T.sql} description={T.sqlHint} value={sql} onChange={setSql} rows={8} width="100%" />
            <HStack gap={3} wrap="wrap" vAlign="start">
              <TextInput label={T.idField} description={T.idFieldHint} value={idField} onChange={setIdField} width={field(300)} />
              <TextInput label={T.cursorFields} description={T.cursorFieldsHint} value={cursorFields} onChange={setCursorFields} width={field(300)} />
              <TextInput label={T.cursorStart} description={T.cursorStartHint} value={cursorStart} onChange={setCursorStart} width={field(300)} />
              <TextInput label={T.pageSize} value={pageSize} onChange={setPageSize} width={field(160)} />
            </HStack>
          </VStack>
        ) : (
          <VStack gap={4}>
            <HStack gap={3} wrap="wrap" vAlign="start">
              <TextInput label={T.path} description={T.pathHint} value={path} onChange={setPath} width={field(360)} />
              <TextInput label={T.recordsPath} description={T.recordsPathHint} value={recordsPath} onChange={setRecordsPath} width={field(300)} />
              <TextInput label={T.idField} description={T.idFieldHint} value={idField} onChange={setIdField} width={field(300)} />
            </HStack>

            <VStack gap={2}>
              <Text type="label">{T.query}</Text>
              <Text type="supporting" color="secondary">
                {T.queryHint}
              </Text>
              {query.map((q, i) => (
                <HStack key={i} gap={3} vAlign="end" wrap="wrap">
                  <TextInput label={S.forms.connection.headerName} value={q.name} onChange={(v) => setQuery(query.map((x, j) => (j === i ? { ...x, name: v } : x)))} width={field(220)} />
                  <TextInput label={S.forms.connection.headerValue} value={q.value ?? ''} onChange={(v) => setQuery(query.map((x, j) => (j === i ? { ...x, value: v } : x)))} width={field(260)} />
                  <Button label={S.forms.connection.remove} variant="ghost" onClick={() => setQuery(query.filter((_, j) => j !== i))} />
                </HStack>
              ))}
              <HStack gap={2}>
                <Button label={T.addQuery} size="sm" variant="ghost" onClick={() => setQuery([...query, { name: '', value: '' }])} />
              </HStack>
            </VStack>

            <Selector label={T.walk} description={T.walkHint} value={walk} onChange={setWalk} options={vocabulary.walks.map((k) => ({ value: k, label: T.walks[k] ?? k }))} width={field(320)} />
            {walk === 'window' && (
              <HStack gap={3} wrap="wrap" vAlign="start">
                <TextInput label={T.startParam} value={startParam} onChange={setStartParam} width={field(200)} />
                <TextInput label={T.endParam} value={endParam} onChange={setEndParam} width={field(200)} />
                <Selector label={T.format} value={format} onChange={setFormat} options={vocabulary.windowFormats.map((f) => ({ value: f, label: f }))} width={field(180)} />
                <TextInput label={T.chunk} description={T.chunkHint} value={chunk} onChange={setChunk} width={field(160)} />
                <TextInput label={T.notBefore} description={T.notBeforeHint} value={notBefore} onChange={setNotBefore} width={field(200)} />
              </HStack>
            )}

            <Selector label={T.pagination} value={pageKind} onChange={setPageKind} options={vocabulary.paginationKinds.map((k) => ({ value: k, label: T.paginationKinds[k] ?? k }))} width={field(320)} />
            {pageKind === 'cursor' && (
              <HStack gap={3} wrap="wrap" vAlign="start">
                <TextInput label={T.nextPath} value={nextPath} onChange={setNextPath} width={field(260)} />
                <TextInput label={T.param} value={param} onChange={setParam} width={field(220)} />
              </HStack>
            )}
            {pageKind === 'page' && (
              <HStack gap={3} wrap="wrap" vAlign="start">
                <TextInput label={T.pageParam} value={pageParam} onChange={setPageParam} width={field(200)} />
                <TextInput label={T.sizeParam} value={sizeParam} onChange={setSizeParam} width={field(200)} />
                <TextInput label={T.size} value={size} onChange={setSize} width={field(120)} />
                <TextInput label={T.firstPage} description={T.firstPageHint} value={firstPage} onChange={setFirstPage} width={field(140)} />
              </HStack>
            )}
            {pageKind === 'offset' && (
              <HStack gap={3} wrap="wrap" vAlign="start">
                <TextInput label={T.offsetParam} value={offsetParam} onChange={setOffsetParam} width={field(200)} />
                <TextInput label={T.sizeParam} value={sizeParam} onChange={setSizeParam} width={field(200)} />
                <TextInput label={T.size} value={size} onChange={setSize} width={field(120)} />
              </HStack>
            )}
            {pageKind !== 'none' && (
              <HStack gap={3} wrap="wrap" vAlign="start">
                <TextInput label={T.totalPath} description={T.totalHint} value={totalPath} onChange={setTotalPath} width={field(260)} />
                <TextInput label={T.totalPagesPath} value={totalPagesPath} onChange={setTotalPagesPath} width={field(260)} />
              </HStack>
            )}
          </VStack>
        )}

        <HStack gap={3} vAlign="center" wrap="wrap">
          <StackItem size="fill" />
          <Button label={S.forms.cancel} variant="ghost" onClick={onCancel} />
          <Button label={S.forms.apply} variant="primary" isDisabled={name.trim() === ''} isLoading={busy} onClick={() => void submit()} />
        </HStack>
      </VStack>
    </Card>
  )
}
