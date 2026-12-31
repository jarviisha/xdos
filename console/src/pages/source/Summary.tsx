import { useState } from 'react'
import { Badge } from '@astryxdesign/core/Badge'
import { Banner } from '@astryxdesign/core/Banner'
import { Button } from '@astryxdesign/core/Button'
import { Card } from '@astryxdesign/core/Card'
import { Code } from '@astryxdesign/core/Code'
import { Collapsible } from '@astryxdesign/core/Collapsible'
import { Divider } from '@astryxdesign/core/Divider'
import { EmptyState } from '@astryxdesign/core/EmptyState'
import { MetadataList, MetadataListItem } from '@astryxdesign/core/MetadataList'
import { MultiSelector } from '@astryxdesign/core/MultiSelector'
import { HStack, StackItem, VStack } from '@astryxdesign/core/Stack'
import { Table, proportional, type TableColumn } from '@astryxdesign/core/Table'
import { Heading, Text } from '@astryxdesign/core/Text'
import type { DeclaredEntity, Edit, EnvRef, FieldRef, Setting, SourceInfo, Vocabulary } from '../../api/console'
import { S } from '../../lib/strings'
import { DeploymentCheckCard } from './Check'
import { ConnectionForm } from './forms/ConnectionForm'
import { EntityForm } from './forms/EntityForm'
import { EntityPicker } from './forms/EntityPicker'
import { FieldsForm } from './forms/FieldsForm'
import { useVocabulary } from './forms/vocabulary'

// Which form is open, if any. One at a time: each writes one part of the
// text, and the summary re-reads the whole text after every write.
type Open =
  | { form: 'connection' }
  | { form: 'pick' }
  | { form: 'entity'; entity?: DeclaredEntity; staging?: string }
  | { form: 'fields'; entity: DeclaredEntity }
  | null

// The configuration as something other than a wall of YAML: what is reached,
// with what, and what is asked of it entity by entity. Everything here is read
// from the body being edited, so it is the same file the editor shows — told
// in the order somebody checking a deployment reads it.
export function ConfigSummary({
  info,
  body,
  basis,
  draft,
  onTry,
  onEdit,
}: {
  info: SourceInfo
  // The text being edited, which every form writes into.
  body: string
  basis: string
  draft: boolean
  onTry: (entity: string) => void
  onEdit: (edit: Edit) => Promise<void>
}) {
  const [open, setOpen] = useState<Open>(null)
  const [applied, setApplied] = useState(false)
  const { vocabulary, error: vocabularyError } = useVocabulary()

  const submit = async (edit: Edit) => {
    await onEdit(edit)
    setApplied(true)
    // An entity just declared to produce a contract entity has nothing
    // mapped yet, and the check says so until it does: the mapping is the
    // next thing, so it opens.
    const added = edit.entity?.entity
    if (open?.form === 'entity' && open.entity === undefined && added?.staging) {
      setOpen({ form: 'fields', entity: added })
      return
    }
    setOpen(null)
  }
  const remove = async (entity: DeclaredEntity) => {
    if (!window.confirm(S.forms.removeConfirm)) return
    await submit({ entity: { name: entity.name, remove: true } })
  }
  // The forms describe a text; a source implemented in Go has none.
  const editable = info.described && vocabulary !== null

  return (
    <VStack gap={5}>
      {applied && <Banner status="success" title={S.forms.applied} container="card" collapsible={false} isDismissable onDismiss={() => setApplied(false)} />}
      {vocabularyError && <Banner status="error" title={vocabularyError} container="card" collapsible={false} />}
      <DeploymentCheckCard basis={basis} draft={draft} />

      {open?.form === 'connection' && vocabulary ? (
        <ConnectionForm info={info} vocabulary={vocabulary} onSubmit={submit} onCancel={() => setOpen(null)} />
      ) : (
        <ConnectionCard info={info} onEdit={editable ? () => setOpen({ form: 'connection' }) : undefined} />
      )}
      <EnvCard env={info.env} />
      <DerivesCard derives={info.derives ?? []} vocabulary={editable ? vocabulary : null} onSubmit={submit} />

      {open?.form === 'pick' && vocabulary && (
        <EntityPicker entities={info.entities} vocabulary={vocabulary} onPick={(name) => setOpen({ form: 'entity', staging: name })} onCancel={() => setOpen(null)} />
      )}
      {open?.form === 'entity' && vocabulary && (
        <EntityForm kind={info.kind ?? 'rest'} entity={open.entity} suggestedStaging={open.staging} vocabulary={vocabulary} onSubmit={submit} onCancel={() => setOpen(null)} />
      )}
      {open?.form === 'fields' && vocabulary && <FieldsForm entity={open.entity} body={body} vocabulary={vocabulary} onSubmit={submit} onCancel={() => setOpen(null)} />}

      <EntitiesCard
        entities={info.entities}
        onTry={onTry}
        onAdd={editable ? () => setOpen({ form: 'pick' }) : undefined}
        onEditEntity={editable ? (entity) => setOpen({ form: 'entity', entity }) : undefined}
        onEditFields={editable ? (entity) => setOpen({ form: 'fields', entity }) : undefined}
        onRemove={editable ? (entity) => void remove(entity) : undefined}
      />
    </VStack>
  )
}

type EntityActions = {
  onTry: (entity: string) => void
  onEditEntity?: (entity: DeclaredEntity) => void
  onEditFields?: (entity: DeclaredEntity) => void
  onRemove?: (entity: DeclaredEntity) => void
}

function ConnectionCard({ info, onEdit }: { info: SourceInfo; onEdit?: () => void }) {
  const c = info.connection
  const literal = [c?.dsn, ...(c?.headers ?? []), ...(c?.authParts ?? [])].some((s) => s?.literal)
  return (
    <Card padding={5}>
      <VStack gap={4}>
        <HStack gap={3} vAlign="center" wrap="wrap">
          <StackItem size="fill">
            <Heading level={2}>{S.config.connection}</Heading>
          </StackItem>
          {info.kind && <Badge variant="info" label={`${S.config.kind}: ${info.kind}`} />}
          {onEdit && <Button label={S.forms.editConnection} size="sm" variant="secondary" onClick={onEdit} />}
        </HStack>

        <MetadataList columns={2}>
          {c?.baseUrl && <MetadataListItem label={S.config.baseUrl}>{<Code>{c.baseUrl}</Code>}</MetadataListItem>}
          {c?.driver && <MetadataListItem label={S.config.driver}>{<Code>{c.driver}</Code>}</MetadataListItem>}
          {c?.dsn && <MetadataListItem label={S.config.dsn}>{<SettingValue setting={c.dsn} />}</MetadataListItem>}
          <MetadataListItem label={S.config.auth}>
            {c?.auth ? <Code>{c.auth}</Code> : <Text type="body" color="secondary">{S.config.authNone}</Text>}
          </MetadataListItem>
          {c?.rateLimit && <MetadataListItem label={S.config.rateLimit}>{<Code>{c.rateLimit}</Code>}</MetadataListItem>}
          {c?.timeout && <MetadataListItem label={S.config.timeout}>{<Code>{c.timeout}</Code>}</MetadataListItem>}
          {(c?.authParts ?? []).map((part) => (
            <MetadataListItem key={`auth-${part.name}`} label={`${S.config.auth} · ${part.name}`}>
              <SettingValue setting={part} />
            </MetadataListItem>
          ))}
          {(c?.headers ?? []).map((header) => (
            <MetadataListItem key={`header-${header.name}`} label={`${S.config.headers} · ${header.name}`}>
              <SettingValue setting={header} />
            </MetadataListItem>
          ))}
        </MetadataList>

        {literal && <Text type="supporting" color="secondary">{S.config.literalHint}</Text>}
      </VStack>
    </Card>
  )
}

// A value as the configuration writes it. What is worth a second look is not
// the text but the absence of a reference in it.
function SettingValue({ setting }: { setting: Setting }) {
  return (
    <HStack gap={2} vAlign="center" wrap="wrap">
      <Code>{setting.value || S.config.none}</Code>
      {setting.literal && <Badge variant="warning" label={S.config.literal} />}
    </HStack>
  )
}

// What the ledger stands in for, and the form to say so: four families,
// each a rule written against the ledger in core, none inferred from the
// ledger being there.
function DerivesCard({ derives, vocabulary, onSubmit }: { derives: string[]; vocabulary: Vocabulary | null; onSubmit: (edit: Edit) => Promise<void> }) {
  const T = S.forms.derives
  const [editing, setEditing] = useState(false)
  const [chosen, setChosen] = useState<string[]>(derives)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const apply = async () => {
    setBusy(true)
    setError(null)
    try {
      await onSubmit({ derives: chosen })
      setEditing(false)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }
  return (
    <Card padding={5}>
      <VStack gap={3}>
        <HStack gap={3} vAlign="center" wrap="wrap">
          <StackItem size="fill">
            <Heading level={2}>{T.title}</Heading>
          </StackItem>
          {vocabulary && !editing && (
            <Button
              label={T.edit}
              size="sm"
              variant="secondary"
              onClick={() => {
                setChosen(derives)
                setEditing(true)
              }}
            />
          )}
        </HStack>
        <Text type="supporting" color="secondary">
          {T.hint}
        </Text>
        {error && <Banner status="error" title={error} container="card" collapsible={false} />}
        {editing && vocabulary ? (
          <HStack gap={3} vAlign="end" wrap="wrap">
            <MultiSelector label={T.pick} value={chosen} onChange={setChosen} options={vocabulary.derivable.map((f) => ({ value: f, label: `${f} · ${T.families[f] ?? f}` }))} width={420} />
            <Button label={S.forms.cancel} variant="ghost" onClick={() => setEditing(false)} />
            <Button label={S.forms.apply} variant="primary" isLoading={busy} onClick={() => void apply()} />
          </HStack>
        ) : (
          <HStack gap={2} wrap="wrap">
            {derives.length === 0 ? (
              <Text type="body" color="secondary">
                {T.none}
              </Text>
            ) : (
              derives.map((family) => <Badge key={family} variant="info" label={`${family} · ${T.families[family] ?? family}`} />)
            )}
          </HStack>
        )}
      </VStack>
    </Card>
  )
}

function EnvCard({ env }: { env: EnvRef[] }) {
  if (env.length === 0) return null
  return (
    <Card padding={5}>
      <VStack gap={3}>
        <Heading level={2}>{S.config.env}</Heading>
        <Text type="supporting" color="secondary">
          {S.config.envHint}
        </Text>
        <HStack gap={2} wrap="wrap">
          {env.map((ref) => (
            <Badge
              key={ref.name}
              variant={ref.from === 'stored' ? 'success' : ref.from === 'env' ? 'info' : 'error'}
              label={`${ref.name} · ${ref.from === 'stored' ? S.config.fromStored : ref.from === 'env' ? S.config.fromEnv : S.config.envMissing}`}
            />
          ))}
        </HStack>
      </VStack>
    </Card>
  )
}

function EntitiesCard({ entities, onAdd, ...actions }: { entities: DeclaredEntity[]; onAdd?: () => void } & EntityActions) {
  return (
    <Card padding={5}>
      <VStack gap={4}>
        <HStack gap={3} vAlign="center" wrap="wrap">
          <StackItem size="fill">
            <Heading level={2}>{S.config.entities}</Heading>
          </StackItem>
          <Text type="supporting" color="secondary">
            {entities.length} {S.config.entityCount}
          </Text>
          {onAdd && <Button label={S.forms.addEntity} size="sm" variant="secondary" onClick={onAdd} />}
        </HStack>
        {entities.length === 0 ? (
          <EmptyState title={S.config.noEntities} />
        ) : (
          entities.map((entity) => <EntityRow key={entity.name} entity={entity} {...actions} />)
        )}
      </VStack>
    </Card>
  )
}

// One entity: the line an operator scans, and under it everything the
// configuration says about how it is asked for.
function EntityRow({ entity, onTry, onEditEntity, onEditFields, onRemove }: { entity: DeclaredEntity } & EntityActions) {
  return (
    <VStack gap={0}>
      <Collapsible
        defaultIsOpen={false}
        trigger={
          <HStack gap={3} vAlign="center" wrap="wrap">
            <Text type="body" weight="semibold">
              {entity.name}
            </Text>
            <Badge variant="neutral" label={walkWord(entity.walk)} />
            {entity.generated ? (
              <Badge variant="info" label={S.config.generatedModel} />
            ) : (
              <Badge variant="neutral" label={S.config.handwritten} />
            )}
            {entity.staging && <Badge variant="neutral" label={`${S.config.stagingAs} ${entity.staging}`} />}
            {entity.anchor && <Badge variant="info" label={`&${entity.anchor}`} />}
            {entity.inherits && <Badge variant="neutral" label={`<<: *${entity.inherits}`} />}
            <StackItem size="fill" />
            <Text type="supporting" color="secondary">
              {where(entity)}
            </Text>
          </HStack>
        }
      >
        <VStack gap={4} paddingBlock={3}>
          <MetadataList columns={2}>
            {entity.path && <MetadataListItem label={S.config.readFrom}>{<Code>{entity.path}</Code>}</MetadataListItem>}
            {entity.recordsPath && (
              <MetadataListItem label={S.config.recordsPath}>{<Code>{entity.recordsPath}</Code>}</MetadataListItem>
            )}
            {(entity.idField ?? []).length > 0 && (
              <MetadataListItem label={S.config.identity}>{<Code>{(entity.idField ?? []).join(' + ')}</Code>}</MetadataListItem>
            )}
            {entity.pagination && <MetadataListItem label={S.config.paging}>{<Code>{paging(entity)}</Code>}</MetadataListItem>}
            {entity.window && (
              <MetadataListItem label={S.config.windowSpan}>
                <Code>{windowSpan(entity)}</Code>
              </MetadataListItem>
            )}
            {entity.incremental && (
              <MetadataListItem label={S.config.changedParam}>
                <Code>{[entity.incremental.param, entity.incremental.format].filter(Boolean).join(' · ')}</Code>
              </MetadataListItem>
            )}
            {(entity.cursorFields ?? []).length > 0 && (
              <MetadataListItem label={S.config.cursorFields}>{<Code>{(entity.cursorFields ?? []).join(', ')}</Code>}</MetadataListItem>
            )}
            {(entity.cursorStart ?? []).length > 0 && (
              <MetadataListItem label={S.config.cursorStart}>{<Code>{(entity.cursorStart ?? []).join(', ')}</Code>}</MetadataListItem>
            )}
            {entity.pageSize ? <MetadataListItem label={S.config.pageSize}>{<Code>{String(entity.pageSize)}</Code>}</MetadataListItem> : null}
            {(entity.query ?? []).map((param) => (
              <MetadataListItem key={`q-${param.name}`} label={`${S.config.query} · ${param.name}`}>
                <Code>{param.value || S.config.none}</Code>
              </MetadataListItem>
            ))}
          </MetadataList>

          {entity.sql && (
            <VStack gap={2}>
              <Text type="label">{S.config.statement}</Text>
              <pre style={{ margin: 0, overflowX: 'auto', maxHeight: 260 }}>
                <Code>{entity.sql}</Code>
              </pre>
            </VStack>
          )}

          {(entity.fields ?? []).length > 0 && <FieldsTable fields={entity.fields ?? []} />}

          <HStack gap={3} wrap="wrap">
            <Button label={S.config.tryEntity} size="sm" variant="secondary" onClick={() => onTry(entity.name)} />
            {onEditEntity && <Button label={S.forms.editEntity} size="sm" variant="secondary" onClick={() => onEditEntity(entity)} />}
            {onEditFields && <Button label={S.forms.editFields} size="sm" variant="secondary" onClick={() => onEditFields(entity)} />}
            {onRemove && <Button label={S.forms.removeEntity} size="sm" variant="ghost" onClick={() => onRemove(entity)} />}
          </HStack>
        </VStack>
      </Collapsible>
      <Divider />
    </VStack>
  )
}

type FieldRow = FieldRef & { id: string } & Record<string, unknown>

function FieldsTable({ fields }: { fields: FieldRef[] }) {
  const rows: FieldRow[] = fields.map((field) => ({ ...field, id: field.column }))
  const columns: TableColumn<FieldRow>[] = [
    {
      key: 'column',
      header: S.config.column,
      width: proportional(2),
      renderCell: (r) => <Code>{r.column}</Code>,
    },
    {
      key: 'from',
      header: S.config.from,
      width: proportional(2),
      renderCell: (r) => (r.from ? <Code>{r.from}</Code> : <Badge variant="neutral" label={S.config.constant} />),
    },
    {
      key: 'type',
      header: S.config.type,
      width: proportional(1),
      renderCell: (r) => (
        <Text type="supporting" color="secondary">
          {r.type ?? S.config.none}
        </Text>
      ),
    },
    {
      key: 'apply',
      header: S.config.apply,
      width: proportional(2),
      renderCell: (r) => (
        <Text type="supporting" color="secondary">
          {(r.apply ?? []).join(', ') || S.config.none}
        </Text>
      ),
    },
    {
      key: 'default',
      header: S.config.fallback,
      width: proportional(1),
      renderCell: (r) => (
        <Text type="supporting" color="secondary">
          {r.default ?? S.config.none}
        </Text>
      ),
    },
  ]
  return (
    <VStack gap={2}>
      <Text type="label">{S.config.fieldsTitle}</Text>
      <Table data={rows} columns={columns} idKey="id" density="compact" />
    </VStack>
  )
}

function walkWord(walk: string): string {
  if (walk === 'full') return S.walk.full
  if (walk === 'window') return S.walk.window
  if (walk === 'incremental') return S.walk.incremental
  return S.walk.unknown
}

// The one line that says where an entity's records come from: a path for a
// system asked over HTTP, the head of the statement for one read from its
// tables.
function where(entity: DeclaredEntity): string {
  if (entity.path) return entity.path
  if (entity.sql) {
    const line = entity.sql.split('\n').find((l) => l.trim() !== '') ?? ''
    return line.trim().slice(0, 80)
  }
  return ''
}

function paging(entity: DeclaredEntity): string {
  const p = entity.pagination
  if (!p) return S.config.none
  const parts = [p.kind]
  const param = p.param || p.pageParam || p.offsetParam
  if (param) parts.push(param)
  if (p.sizeParam) parts.push(`${p.sizeParam}=${p.size ?? ''}`)
  else if (p.size) parts.push(String(p.size))
  if (p.nextPath) parts.push(p.nextPath)
  if (p.firstPage !== undefined) parts.push(`#${p.firstPage}`)
  return parts.filter(Boolean).join(' · ')
}

function windowSpan(entity: DeclaredEntity): string {
  const w = entity.window
  if (!w) return S.config.none
  const parts: string[] = []
  if (w.startParam || w.endParam) parts.push(`${w.startParam ?? ''}..${w.endParam ?? ''}`)
  if (w.chunk) parts.push(`${S.config.chunk} ${w.chunk}`)
  if (w.notBefore) parts.push(`${S.config.notBefore} ${w.notBefore}`)
  if (w.format) parts.push(`${S.config.format} ${w.format}`)
  return parts.join(' · ')
}
