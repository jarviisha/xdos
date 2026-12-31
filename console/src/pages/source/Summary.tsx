import { useCallback, useEffect, useState } from 'react'
import { Badge } from '@astryxdesign/core/Badge'
import { Banner } from '@astryxdesign/core/Banner'
import { Button } from '@astryxdesign/core/Button'
import { Card } from '@astryxdesign/core/Card'
import { Code } from '@astryxdesign/core/Code'
import { EmptyState } from '@astryxdesign/core/EmptyState'
import { Item } from '@astryxdesign/core/Item'
import { MetadataList, MetadataListItem } from '@astryxdesign/core/MetadataList'
import { MultiSelector } from '@astryxdesign/core/MultiSelector'
import { HStack, StackItem, VStack } from '@astryxdesign/core/Stack'
import { Table, proportional, type TableColumn } from '@astryxdesign/core/Table'
import { Heading, Text } from '@astryxdesign/core/Text'
import { fetchModels, type DeclaredEntity, type Edit, type EnvRef, type FieldRef, type ModelFile, type Setting, type SourceInfo, type Vocabulary } from '../../api/console'
import { S } from '../../lib/strings'
import { DeploymentCheckCard } from './Check'
import { ConnectionForm } from './forms/ConnectionForm'
import { EntityForm } from './forms/EntityForm'
import { EntityPicker } from './forms/EntityPicker'
import { FieldsForm } from './forms/FieldsForm'
import { useReportUnapplied } from './forms/unapplied'
import { readsEntity, stagingOf, useVocabulary } from './forms/vocabulary'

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
  entity,
  onEntity,
  onTry,
  onOpenModel,
  onEdit,
  onUnapplied,
}: {
  info: SourceInfo
  // The text being edited, which every form writes into.
  body: string
  basis: string
  draft: boolean
  // The entity being looked at, kept in the url by the page.
  entity: string
  onEntity: (entity: string) => void
  onTry: (entity: string) => void
  // Opens one file of the deployment's own sql, on the tab that edits it.
  onOpenModel: (path: string) => void
  onEdit: (edit: Edit) => Promise<void>
  // Whether any form here is holding something typed and not yet applied,
  // for the page that asks before the summary leaves the screen.
  onUnapplied: (unapplied: boolean) => void
}) {
  const [open, setOpen] = useState<Open>(null)
  const [applied, setApplied] = useState(false)
  const { vocabulary, error: vocabularyError } = useVocabulary()

  // One answer per form, because two can be open at once: an entity being
  // edited and what the ledger derives, each with its own fields.
  const [unapplied, setUnapplied] = useState<Record<string, boolean>>({})
  const mark = useCallback(
    (which: string) => (holds: boolean) => setUnapplied((was) => (was[which] === holds ? was : { ...was, [which]: holds })),
    [],
  )
  const anyUnapplied = Object.values(unapplied).some(Boolean)
  useEffect(() => {
    onUnapplied(anyUnapplied)
  }, [anyUnapplied, onUnapplied])
  // The summary goes with the tab, and takes every open form with it.
  useEffect(() => () => onUnapplied(false), [onUnapplied])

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

  // Which staging tables this deployment writes itself. Read once here so an
  // entity can say which of the two ways builds its table without sending
  // anybody to another tab to find out.
  const [models, setModels] = useState<ModelFile[] | null>(null)
  useEffect(() => {
    fetchModels('')
      .then((listing) => setModels(listing.files))
      .catch(() => setModels([]))
  }, [])

  // The entity being looked at, shared with the dry run and the stored
  // records through the url, so that choosing one here and trying it there
  // is the same entity.
  const chosen = info.entities.some((e) => e.name === entity) ? entity : info.entities[0]?.name ?? ''
  // Anything open in the pane holds fields that only the Apply button writes,
  // so what would take it off the screen asks first.
  const mayClose = () => !anyUnapplied || window.confirm(S.config.leaveForm)
  const choose = (name: string) => {
    if (!mayClose()) return
    setOpen(null)
    onEntity(name)
  }

  // What the right-hand pane holds: a form if one is open, the entity being
  // looked at otherwise.
  const pane =
    open?.form === 'pick' && vocabulary ? (
      <EntityPicker entities={info.entities} vocabulary={vocabulary} onPick={(name) => setOpen({ form: 'entity', staging: name })} onCancel={() => setOpen(null)} />
    ) : open?.form === 'entity' && vocabulary ? (
      <EntityForm
        kind={info.kind ?? 'rest'}
        entity={open.entity}
        suggestedStaging={open.staging}
        vocabulary={vocabulary}
        onSubmit={submit}
        onCancel={() => setOpen(null)}
        onUnapplied={mark('entity')}
      />
    ) : open?.form === 'fields' && vocabulary ? (
      <FieldsForm entity={open.entity} body={body} vocabulary={vocabulary} onSubmit={submit} onCancel={() => setOpen(null)} onUnapplied={mark('fields')} />
    ) : null

  return (
    <VStack gap={5}>
      {applied && <Banner status="success" title={S.forms.applied} container="card" collapsible={false} isDismissable onDismiss={() => setApplied(false)} />}
      {vocabularyError && <Banner status="error" title={vocabularyError} container="card" collapsible={false} />}
      <DeploymentCheckCard basis={basis} draft={draft} />

      {open?.form === 'connection' && vocabulary ? (
        <ConnectionForm info={info} vocabulary={vocabulary} onSubmit={submit} onCancel={() => setOpen(null)} onUnapplied={mark('connection')} />
      ) : (
        <ConnectionCard info={info} onEdit={editable ? () => setOpen({ form: 'connection' }) : undefined} />
      )}
      <EnvCard env={info.env} />
      <DerivesCard derives={info.derives ?? []} vocabulary={editable ? vocabulary : null} onSubmit={submit} onUnapplied={mark('derives')} />

      <EntitiesPanel
        entities={info.entities}
        chosen={chosen}
        onChoose={choose}
        pane={pane}
        models={models}
        onOpenModel={onOpenModel}
        onTry={onTry}
        onAdd={
          editable
            ? () => {
                if (mayClose()) setOpen({ form: 'pick' })
              }
            : undefined
        }
        onEditEntity={
          editable
            ? (entity) => {
                if (mayClose()) setOpen({ form: 'entity', entity })
              }
            : undefined
        }
        onEditFields={
          editable
            ? (entity) => {
                if (mayClose()) setOpen({ form: 'fields', entity })
              }
            : undefined
        }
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
function DerivesCard({
  derives,
  vocabulary,
  onSubmit,
  onUnapplied,
}: {
  derives: string[]
  vocabulary: Vocabulary | null
  onSubmit: (edit: Edit) => Promise<void>
  onUnapplied: (unapplied: boolean) => void
}) {
  const T = S.forms.derives
  const [editing, setEditing] = useState(false)
  const [chosen, setChosen] = useState<string[]>(derives)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  // This card is never taken off the page, so what it holds is not what it
  // opened with but a choice, while it is open, that differs from what the
  // configuration declares.
  useReportUnapplied(editing && JSON.stringify(chosen) !== JSON.stringify(derives), onUnapplied)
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

// The entities as a list beside the one being looked at. Twenty of them
// stacked down the page, each a block that said nothing until it was opened,
// is a page an operator scrolls rather than reads — and a form for one of
// them used to open above the list, moving everything they had just been
// reading. The list keeps its place; only the pane beside it changes.
function EntitiesPanel({
  entities,
  chosen,
  onChoose,
  pane,
  models,
  onOpenModel,
  onAdd,
  ...actions
}: {
  entities: DeclaredEntity[]
  chosen: string
  onChoose: (entity: string) => void
  // A form, when one is open; the entity being looked at otherwise.
  pane: React.ReactNode
  models: ModelFile[] | null
  onOpenModel: (path: string) => void
  onAdd?: () => void
} & EntityActions) {
  const entity = entities.find((e) => e.name === chosen)
  // The tables each entity's records end up in: the one its declaration
  // builds, and every model that says it reads the entity. More than two and
  // the list says how many rather than how they are called — the names are
  // in the pane, and this is one line under a name.
  const tablesOf = (e: DeclaredEntity) => {
    const own = `stg_${stagingOf(e.name, e.staging)}`
    const written = (models ?? []).filter((f) => f.kind === 'models' && (f.reads ?? []).some((p) => readsEntity(p, e.name)))
    const names = written.map(tableOfModel)
    if ((e.fields ?? []).length > 0 && !names.includes(own)) names.unshift(own)
    if (models === null) return `${S.config.stagingAs} ${own}`
    if (names.length === 0) return S.config.noTable
    if (names.length > 2) return `${S.config.stagingAs} ${names.length} ${S.config.tableCount}`
    return `${S.config.stagingAs} ${names.join(', ')}`
  }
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
          <VStack gap={3}>
            <EmptyState title={S.config.noEntities} />
            {onAdd && (
              <HStack gap={2}>
                <Button label={S.forms.addEntity} size="sm" variant="secondary" onClick={onAdd} />
              </HStack>
            )}
          </VStack>
        ) : (
          <HStack gap={5} vAlign="start" wrap="wrap">
            {/* The list keeps its own scroll: twenty-two of them is longer
                than anything the pane beside it holds, and the pane would
                otherwise begin at the top of a screen of names. Narrower
                than the pane, and the whole width of the card on a phone,
                where the two stack. */}
            <div style={{ width: 'min(260px, 100%)', flexShrink: 0, maxHeight: '60vh', overflowY: 'auto' }}>
              <VStack gap={1}>
                {entities.map((e) => (
                  <Item
                    key={e.name}
                    label={e.name}
                    description={tablesOf(e)}
                    isSelected={e.name === chosen}
                    onClick={() => onChoose(e.name)}
                  />
                ))}
              </VStack>
            </div>
            {/* Takes what the list leaves and shrinks to it — a basis of its
                own, because a pane sized by its content is a pane that wraps
                under the list the moment it holds a table. */}
            <div style={{ flex: '1 1 340px', minWidth: 0 }}>
              {pane ??
                (entity ? (
                  <EntityDetail
                    entity={entity}
                    entities={entities}
                    models={models}
                    table={`stg_${stagingOf(entity.name, entity.staging)}`}
                    onOpenModel={onOpenModel}
                    {...actions}
                  />
                ) : (
                  <EmptyState title={S.config.noEntityChosen} />
                ))}
            </div>
          </HStack>
        )}
      </VStack>
    </Card>
  )
}

// One entity as the pane reads it: everything the configuration says about
// how its records are asked for, and what can be done with it.
function EntityDetail({
  entity,
  entities,
  models,
  table,
  onOpenModel,
  onTry,
  onEditEntity,
  onEditFields,
  onRemove,
}: {
  entity: DeclaredEntity
  entities: DeclaredEntity[]
  models: ModelFile[] | null
  // The staging table this entity ends up in, as the panel worked it out.
  table: string
  onOpenModel: (path: string) => void
} & EntityActions) {
  // The badge is what the entity's own name suggests. It is shown only when
  // nothing better is known: where a model says it reads this entity, the
  // block below names the table it really writes, and for the ledger family
  // the two disagree.
  const claimed = (models ?? []).some((f) => f.kind === 'models' && (f.reads ?? []).some((p) => readsEntity(p, entity.name)))
  const named = entity.staging && !claimed
  return (
    <VStack gap={4}>
      <HStack gap={3} vAlign="center" wrap="wrap">
        <Heading level={3}>{entity.name}</Heading>
        <Badge variant="neutral" label={walkWord(entity.walk)} />
        {entity.generated ? <Badge variant="info" label={S.config.generatedModel} /> : <Badge variant="neutral" label={S.config.handwritten} />}
        {named && <Badge variant="neutral" label={`${S.config.stagingAs} ${entity.staging}`} />}
        {entity.anchor && <Badge variant="info" label={`&${entity.anchor}`} />}
        {entity.inherits && <Badge variant="neutral" label={`<<: *${entity.inherits}`} />}
      </HStack>

      <HStack gap={3} wrap="wrap">
        <Button label={S.config.tryEntity} size="sm" variant="secondary" onClick={() => onTry(entity.name)} />
        {onEditEntity && <Button label={S.forms.editEntity} size="sm" variant="secondary" onClick={() => onEditEntity(entity)} />}
        {onEditFields && <Button label={S.forms.editFields} size="sm" variant="secondary" onClick={() => onEditFields(entity)} />}
        {onRemove && <Button label={S.forms.removeEntity} size="sm" variant="ghost" onClick={() => onRemove(entity)} />}
      </HStack>

      <MetadataList columns={2}>
        {entity.path && <MetadataListItem label={S.config.readFrom}>{<Code>{entity.path}</Code>}</MetadataListItem>}
        {entity.recordsPath && <MetadataListItem label={S.config.recordsPath}>{<Code>{entity.recordsPath}</Code>}</MetadataListItem>}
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

      <StagingSource entity={entity} entities={entities} models={models} declaredTable={table} onOpenModel={onOpenModel} />

      {(entity.fields ?? []).length > 0 && <FieldsTable fields={entity.fields ?? []} />}
    </VStack>
  )
}

// Which staging tables this entity's records end up in, and how each of them
// is built. This used to be two tabs and a badge between them, and the badge
// guessed from the entity's name, which is not where the answer lives.
//
// The answer is many to many, which is why neither tab could hold it: eleven
// ledger entities write one table named after none of them, and one customer
// entity writes two — its own, from the declaration below, and the supplier
// catalogue, because this source keeps one list of partners. So the model
// saying which entities it reads is the only record of the link, and it is
// read here rather than guessed.
function StagingSource({
  entity,
  entities,
  models,
  declaredTable,
  onOpenModel,
}: {
  entity: DeclaredEntity
  entities: DeclaredEntity[]
  models: ModelFile[] | null
  // The table the declaration below builds, when there is a declaration.
  declaredTable: string
  onOpenModel: (path: string) => void
}) {
  const declared = (entity.fields ?? []).length > 0
  const written = (models ?? []).filter((f) => f.kind === 'models' && (f.reads ?? []).some((p) => readsEntity(p, entity.name)))
  // A hand-written model of the same name as the generated one wins, and the
  // declaration below then describes nothing.
  const overridden = declared && written.some((f) => tableOfModel(f) === declaredTable)

  if (models === null) return null
  if (!declared && written.length === 0) {
    return (
      <HStack gap={2} vAlign="center" wrap="wrap">
        <Text type="label">{S.config.buildsTable}</Text>
        <Text type="supporting" color="secondary">
          {S.config.noModel}
        </Text>
      </HStack>
    )
  }

  return (
    <VStack gap={2}>
      <Text type="label">{S.config.buildsTable}</Text>
      {declared && !overridden && (
        <HStack gap={2} vAlign="center" wrap="wrap">
          <Code>{declaredTable}</Code>
          <Text type="supporting" color="secondary">
            {S.config.fromFields}
          </Text>
        </HStack>
      )}
      {written.map((file) => {
        const shared = entities.filter((e) => e.name !== entity.name && (file.reads ?? []).some((p) => readsEntity(p, e.name))).map((e) => e.name)
        return (
          <VStack key={file.path} gap={1}>
            <HStack gap={2} vAlign="center" wrap="wrap">
              <Code>{tableOfModel(file)}</Code>
              <Text type="supporting" color="secondary">
                {file.origin === 'saved' ? S.config.fromSqlSaved : S.config.fromSql}
              </Text>
              <Button label={S.config.openInSql} size="sm" variant="ghost" onClick={() => onOpenModel(file.path)} />
            </HStack>
            {shared.length > 0 && (
              <Text type="supporting" color="secondary">
                {S.config.sharedWith} {tableOfModel(file)}: {shared.join(', ')}. {S.config.sharedWithHint}
              </Text>
            )}
          </VStack>
        )
      })}
      {overridden && <Banner status="warning" title={S.config.fieldsOverridden} container="card" collapsible={false} />}
    </VStack>
  )
}

// The table a model of the staging layer writes: its file name without the
// folder or the suffix, which is what dbt calls the model and the table.
function tableOfModel(file: ModelFile): string {
  return file.path.replace(/^models\//, '').replace(/\.sql$/, '')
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
      {/* The table brings its own horizontal scroll, which is what carries
          five columns inside a pane narrower than they are. */}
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
