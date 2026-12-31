import { useCallback, useEffect, useRef, useState } from 'react'
import { Badge } from '@astryxdesign/core/Badge'
import { Banner } from '@astryxdesign/core/Banner'
import { Button } from '@astryxdesign/core/Button'
import { Card } from '@astryxdesign/core/Card'
import { Code } from '@astryxdesign/core/Code'
import { EmptyState } from '@astryxdesign/core/EmptyState'
import { SegmentedControl, SegmentedControlItem } from '@astryxdesign/core/SegmentedControl'
import { HStack, StackItem, VStack } from '@astryxdesign/core/Stack'
import { Heading, Text } from '@astryxdesign/core/Text'
import { TextArea } from '@astryxdesign/core/TextArea'
import { TextInput } from '@astryxdesign/core/TextInput'
import {
  fetchModelVersion,
  fetchModelVersions,
  fetchModels,
  putModel,
  withdrawModel,
  type ModelFile,
  type ModelVersion,
} from '../../api/console'
import { Pending } from '../../components/Pending'
import { fmtBytes, fmtWhen } from '../../lib/format'
import { S } from '../../lib/strings'

type Kind = 'models' | 'macros'

type Editing = { kind: Kind; name: string; body: string; note: string; isNew: boolean }

// The sql this deployment wrote itself: the staging models for payloads no
// declaration can describe, and the macros that say what its system means.
// Saved here it is a version the next build reads, over the folder's file
// of the same name; the folder mounted read-only is the fallback. This is
// the one page that hands an administrator the transform layer, and it says
// what that costs at the top.
export function ModelsPanel({ open: asked = '' }: { open?: string }) {
  const [files, setFiles] = useState<ModelFile[] | null>(null)
  const [root, setRoot] = useState('')
  const [open, setOpen] = useState<string | null>(null)
  const [body, setBody] = useState<string>('')
  const [editing, setEditing] = useState<Editing | null>(null)
  const [versions, setVersions] = useState<{ path: string; list: ModelVersion[] } | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [done, setDone] = useState<string | null>(null)

  // The form opens under the button that opened it and takes the focus to
  // its first box: it used to appear below the whole list, out of view and
  // out of the tab order, so the button seemed to do nothing.
  const nameBox = useRef<HTMLInputElement>(null)
  const form = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (!editing) return
    form.current?.scrollIntoView({ block: 'nearest' })
    if (editing.isNew) nameBox.current?.focus()
  }, [editing])

  const load = useCallback(async (path: string) => {
    try {
      const listing = await fetchModels(path)
      setRoot(listing.root)
      setFiles(listing.files)
      const shown = listing.files.find((f) => f.path === path && f.body !== undefined)
      if (shown) {
        setOpen(shown.path)
        setBody(shown.body ?? '')
      }
      setError(null)
      return listing
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
      return null
    }
  }, [])

  // A file named in the url is the one opened: an entity's pane sends
  // somebody here for the file that builds its staging table, and landing on
  // the list with the name to go and find is not sending them there.
  useEffect(() => {
    void load(asked)
  }, [load, asked])

  const nameOf = (file: ModelFile) => file.path.replace(/^(models|macros)\//, '').replace(/\.sql$/, '')

  const startEdit = async (file: ModelFile) => {
    // The body is fetched for the one file, as reading it is.
    const listing = await load(file.path)
    const shown = listing?.files.find((f) => f.path === file.path)
    setEditing({ kind: file.kind, name: nameOf(file), body: shown?.body ?? '', note: '', isNew: false })
    setDone(null)
  }

  const save = async () => {
    if (!editing) return
    setBusy(true)
    setError(null)
    try {
      const saved = await putModel(editing.kind, editing.name.trim(), editing.body, editing.note)
      setDone(`${S.models.savedAs} ${saved.version}: ${editing.kind}/${saved.name}.sql`)
      setEditing(null)
      setOpen(null)
      await load('')
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }

  const withdraw = async (file: ModelFile) => {
    if (!window.confirm(S.models.withdrawConfirm)) return
    setError(null)
    try {
      await withdrawModel(file.kind, nameOf(file), '')
      setDone(`${S.models.withdrawn}: ${file.path}`)
      setOpen(null)
      setVersions(null)
      await load('')
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    }
  }

  const showVersions = async (file: ModelFile) => {
    if (versions?.path === file.path) {
      setVersions(null)
      return
    }
    try {
      setVersions({ path: file.path, list: await fetchModelVersions(file.kind, nameOf(file)) })
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    }
  }

  const loadVersion = async (file: ModelFile, v: ModelVersion) => {
    try {
      const full = await fetchModelVersion(v.version)
      setEditing({ kind: file.kind, name: nameOf(file), body: full.body ?? '', note: '', isNew: false })
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    }
  }

  return (
    <VStack gap={5}>
      <Card padding={5}>
        <VStack gap={4}>
          <HStack gap={4} vAlign="center" wrap="wrap">
            <StackItem size="fill">
              <VStack gap={1}>
                <Heading level={2}>{S.models.title}</Heading>
                <Text type="supporting" color="secondary">
                  {S.models.hint}
                </Text>
              </VStack>
            </StackItem>
            {root && <Code>{root}</Code>}
            <Button
              label={S.models.add}
              variant="primary"
              onClick={() => {
                setEditing({ kind: 'models', name: 'stg_', body: '', note: '', isNew: true })
                setDone(null)
              }}
            />
          </HStack>
          {/* Said before the first save, not after: what is saved here runs
              in the build with the build's own rights. */}
          <Banner status="warning" title={S.models.price} container="card" collapsible={false} />

          {error && <Banner status="error" title={error} container="card" collapsible={false} isDismissable onDismiss={() => setError(null)} />}
          {done && <Banner status="success" title={done} container="card" collapsible={false} isDismissable onDismiss={() => setDone(null)} />}
        </VStack>
      </Card>

      {editing && (
        <div ref={form}>
          <Card padding={5}>
            <VStack gap={4}>
              <Heading level={2}>{editing.isNew ? S.models.addTitle : `${S.models.editTitle} ${editing.kind}/${editing.name}.sql`}</Heading>
              <HStack gap={3} wrap="wrap" vAlign="start">
                <SegmentedControl
                  label={S.models.kind}
                  value={editing.kind}
                  onChange={(v) => setEditing({ ...editing, kind: v as Kind, name: v === 'models' && !editing.name.startsWith('stg_') ? 'stg_' : editing.name })}
                  isDisabled={!editing.isNew}>
                  <SegmentedControlItem value="models" label={S.models.model} />
                  <SegmentedControlItem value="macros" label={S.models.macro} />
                </SegmentedControl>
                <TextInput
                  ref={nameBox}
                  label={S.models.name}
                  description={S.models.nameHint}
                  value={editing.name}
                  onChange={(v) => setEditing({ ...editing, name: v })}
                  isDisabled={!editing.isNew}
                  width={320}
                />
              </HStack>
              <TextArea label={S.models.body} description={S.models.bodyHint} value={editing.body} onChange={(v) => setEditing({ ...editing, body: v })} rows={22} width="100%" />
              <HStack gap={3} vAlign="end" wrap="wrap">
                <TextInput label={S.models.note} value={editing.note} onChange={(v) => setEditing({ ...editing, note: v })} placeholder={S.models.notePlaceholder} width={320} />
                <StackItem size="fill" />
                <Button label={S.models.cancel} variant="ghost" onClick={() => setEditing(null)} />
                <Button label={S.models.save} variant="primary" isLoading={busy} onClick={() => void save()} />
              </HStack>
            </VStack>
          </Card>
        </div>
      )}

      <Card padding={5}>
        <VStack gap={4}>
          {files === null ? (
            <Pending rows={3} />
          ) : files.length === 0 ? (
            <EmptyState title={S.models.none} description={S.models.noneHint} isCompact />
          ) : (
            <VStack gap={2}>
              {files.map((file) => (
                <VStack key={file.path} gap={2}>
                  <HStack gap={3} vAlign="center" wrap="wrap">
                    <Badge variant="neutral" label={file.kind === 'macros' ? S.models.macro : S.models.model} />
                    <Badge variant={file.origin === 'saved' ? 'info' : 'neutral'} label={file.origin === 'saved' ? `${S.models.saved} v${file.version}` : S.models.folder} />
                    <Code>{file.path}</Code>
                    {file.alsoInFolder && (
                      <Text type="supporting" color="secondary">
                        {S.models.shadowed}
                      </Text>
                    )}
                    <StackItem size="fill" />
                    <Text type="supporting" color="secondary">
                      {fmtBytes(file.bytes)} · {fmtWhen(file.modifiedAt)}
                      {file.savedBy ? ` · ${file.savedBy}` : ''}
                    </Text>
                    <Button
                      label={open === file.path ? S.models.close : S.models.read}
                      size="sm"
                      variant="ghost"
                      onClick={() => {
                        if (open === file.path) {
                          setOpen(null)
                          setBody('')
                          return
                        }
                        void load(file.path)
                      }}
                    />
                    <Button label={S.models.edit} size="sm" variant="ghost" onClick={() => void startEdit(file)} />
                    {file.origin === 'saved' && (
                      <>
                        <Button label={S.models.versions} size="sm" variant="ghost" onClick={() => void showVersions(file)} />
                        <Button label={S.models.withdraw} size="sm" variant="ghost" onClick={() => void withdraw(file)} />
                      </>
                    )}
                  </HStack>
                  {versions?.path === file.path && (
                    <VStack gap={1}>
                      {versions.list.map((v) => (
                        <HStack key={v.version} gap={3} vAlign="center" wrap="wrap">
                          <Badge variant={v.withdrawn ? 'warning' : 'neutral'} label={v.withdrawn ? S.models.withdrawn : `v${v.version}`} />
                          <Text type="supporting" color="secondary">
                            {fmtWhen(v.savedAt)} · {v.savedBy}
                            {v.note ? ` · ${v.note}` : ''}
                          </Text>
                          <StackItem size="fill" />
                          {!v.withdrawn && <Button label={S.models.versionLoad} size="sm" variant="ghost" onClick={() => void loadVersion(file, v)} />}
                        </HStack>
                      ))}
                    </VStack>
                  )}
                </VStack>
              ))}
            </VStack>
          )}
        </VStack>
      </Card>

      {open && !editing && (
        <Card padding={5}>
          <VStack gap={3}>
            <Heading level={2}>{open}</Heading>
            <pre style={{ margin: 0, overflowX: 'auto', maxHeight: 600 }}>
              <Code>{body}</Code>
            </pre>
          </VStack>
        </Card>
      )}
    </VStack>
  )
}
