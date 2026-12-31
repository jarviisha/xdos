import { useCallback, useEffect, useRef, useState } from 'react'
import { useBlocker, useSearchParams } from 'react-router-dom'
import { AlertDialog } from '@astryxdesign/core/AlertDialog'
import { Badge } from '@astryxdesign/core/Badge'
import { Banner } from '@astryxdesign/core/Banner'
import { Button } from '@astryxdesign/core/Button'
import { Card } from '@astryxdesign/core/Card'
import { HStack, VStack } from '@astryxdesign/core/Stack'
import { Tab, TabList } from '@astryxdesign/core/TabList'
import { Text } from '@astryxdesign/core/Text'
import {
  checkSourceConfig,
  ConfigConflict,
  editSourceConfig,
  fetchConfigVersions,
  fetchSecrets,
  fetchSourceConfig,
  saveSourceConfig,
  type ConfigCheck,
  type ConfigVersion,
  type Edit,
  type SecretRef,
  type SourceConfig,
} from '../api/console'
import { useConsole } from '../app/console'
import { PageHeader } from '../components/PageHeader'
import { Pending } from '../components/Pending'
import { fmtWhen } from '../lib/format'
import { lineRange, readProblem } from '../lib/problem'
import { S } from '../lib/strings'
import { ConfigEditor } from './source/Editor'
import { DryRunPanel } from './source/DryRun'
import { HistoryPanel } from './source/History'
import { SecretsPanel } from './source/Secrets'
import { ModelsPanel } from './source/Models'
import { StagingPanel } from './source/Staging'
import { StoredPanel } from './source/Stored'
import { ConfigSummary } from './source/Summary'

type Panel = 'summary' | 'yaml' | 'dryRun' | 'stored' | 'staging' | 'models' | 'secrets' | 'history'

const panels: Panel[] = ['summary', 'yaml', 'dryRun', 'stored', 'staging', 'models', 'secrets', 'history']

// How long after the last keystroke the configuration is read again. The
// check parses and validates and touches no network, so this is short enough
// that the summary keeps up with the text and long enough not to fire on
// every character.
const checkDelay = 400

// The configuration this deployment collects on, and everything needed to
// change it without finding out afterwards: read it as something other than
// YAML, see what a save would change, call the system once with it, and keep
// every version the one before survives.
export function SourcePage() {
  const { reload } = useConsole()
  // The tab and the entity live in the url, so that a link can send
  // somebody to the secrets, or to the dry run of one entity, rather than
  // to the page and a description of where to click.
  const [params, setParams] = useSearchParams()
  const asked = params.get('tab')
  const panel: Panel = panels.find((name) => name === asked) ?? 'summary'
  const entity = params.get('entity') ?? ''
  // The file of the deployment's own sql to open, so that the entity that
  // is produced by one can send somebody straight to it.
  const model = params.get('model') ?? ''
  const setPanel = (next: Panel) =>
    setParams(
      (previous) => {
        previous.set('tab', next)
        return previous
      },
      { replace: true },
    )

  const setEntity = (next: string) =>
    setParams(
      (previous) => {
        if (next) previous.set('entity', next)
        else previous.delete('entity')
        return previous
      },
      { replace: true },
    )
  const [config, setConfig] = useState<SourceConfig | null>(null)
  const [body, setBody] = useState('')
  const [note, setNote] = useState('')
  const [checked, setChecked] = useState<ConfigCheck | null>(null)
  const [busy, setBusy] = useState<'check' | 'save' | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [saved, setSaved] = useState<string | null>(null)
  const [versions, setVersions] = useState<ConfigVersion[]>([])
  const [secrets, setSecrets] = useState<SecretRef[]>([])
  const [conflict, setConflict] = useState<number | null>(null)
  // Whether a form on the summary tab is holding something typed into it. The
  // draft below is the YAML; this is what has not reached it yet.
  const [formUnapplied, setFormUnapplied] = useState(false)
  const textarea = useRef<HTMLTextAreaElement>(null)

  // The configuration as it was when the page last read it, for telling a
  // draft from it inside a reload: the state itself is a render behind.
  const loaded = useRef<SourceConfig | null>(null)

  // Reads everything again. With keepDraft, text on the screen that differs
  // from what was loaded stays as it is, and only what it is compared against
  // moves: that is what a reload after somebody else's save is for, and what a
  // reload for any reason but a save of this text must do — the first version
  // of this page replaced the draft on every reload, and one of those reloads
  // was saving a secret the draft had just started to name.
  const load = useCallback(async ({ keepDraft = false } = {}) => {
    try {
      const current = await fetchSourceConfig()
      const before = loaded.current
      loaded.current = current
      setConfig(current)
      setBody((draft) => (keepDraft && before !== null && draft !== before.body ? draft : current.body))
      if (!keepDraft) setChecked(null)
      setError(null)
      setVersions(await fetchConfigVersions())
      setSecrets(await fetchSecrets())
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    }
  }, [])

  // What the secrets tab changes is the list of values, never the
  // configuration, so writing one reads that list back and nothing else.
  const refreshSecrets = useCallback(async () => {
    try {
      setSecrets(await fetchSecrets())
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    }
  }, [])

  useEffect(() => {
    void load()
  }, [load])

  // Whether the tab may leave the one it is on. A form holding something typed
  // is asked about first, because the tab takes the form off the screen with
  // it; the draft is held by this page and survives.
  const mayLeavePanel = (next: Panel) => next === panel || !formUnapplied || window.confirm(S.config.leaveForm)
  const goToPanel = (next: Panel) => {
    if (mayLeavePanel(next)) setPanel(next)
  }

  const dirty = config !== null && body !== config.body

  // Work on this page that leaving loses is of two kinds: the YAML draft, and
  // what is typed into a form and not yet applied to it. The draft survives a
  // change of tab, because it is held here; a form does not, because it is
  // held in the form and the tab takes the form off the screen.
  const unsaved = dirty || formUnapplied

  // A draft lives only on this page. Leaving it — the side menu, the back
  // button, a reload — is asked about first, because the banner that says
  // "leaving loses this" stops nobody who clicked without reading it. A
  // change of tab is a change of url too, and stays on the page.
  const leaving = useBlocker(({ currentLocation, nextLocation }) => unsaved && currentLocation.pathname !== nextLocation.pathname)
  useEffect(() => {
    if (!unsaved) return
    const warn = (event: BeforeUnloadEvent) => {
      event.preventDefault()
    }
    window.addEventListener('beforeunload', warn)
    return () => window.removeEventListener('beforeunload', warn)
  }, [unsaved])

  // While the body is being edited it is read again as it is typed, so the
  // summary, the entity list and the names that need a value all describe the
  // text on the screen rather than the one that was loaded. Only the newest
  // answer is kept: a slow one landing after a later keystroke would describe
  // a configuration nobody has any more.
  const attempt = useRef(0)
  useEffect(() => {
    if (!dirty) {
      setChecked(null)
      return
    }
    const mine = ++attempt.current
    const timer = setTimeout(() => {
      checkSourceConfig(body)
        .then((result) => {
          if (mine === attempt.current) setChecked(result)
        })
        .catch(() => {
          /* the banner comes from an explicit check; typing is not an error */
        })
    }, checkDelay)
    return () => clearTimeout(timer)
  }, [body, dirty])

  // Puts the caret on one line of the text and brings it into view. The
  // yaml tab is opened first when another is showing, and the box exists
  // only once it has rendered.
  const goToLine = (line: number) => {
    if (!mayLeavePanel('yaml')) return
    setPanel('yaml')
    setTimeout(() => {
      const box = textarea.current
      if (!box) return
      const { start, end } = lineRange(body, line)
      box.focus()
      box.setSelectionRange(start, end)
      const lines = body.split('\n').length
      box.scrollTop = Math.max(0, (box.scrollHeight / lines) * (line - 4))
    }, 0)
  }

  const check = async () => {
    setBusy('check')
    setError(null)
    try {
      const result = await checkSourceConfig(body)
      setChecked(result)
      // Asked for by a click, the answer takes the focus to the line it
      // names; the check that runs as one types does not.
      if (!result.ok) {
        const named = readProblem(result.problem, S.config.problemAtLine)
        if (named.line !== undefined) goToLine(named.line)
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(null)
    }
  }

  const save = async () => {
    setBusy('save')
    setError(null)
    setConflict(null)
    try {
      // The version this text was edited from: the api refuses the save if
      // somebody else has replaced it since, and the refusal is answered on
      // the page rather than by two saves nobody compared.
      const written = await saveSourceConfig(body, note, config?.version ?? 0)
      setSaved(`${S.config.saved} #${written.version}`)
      setNote('')
      await load()
      // The overview names the source and its entities from this very
      // configuration, so it is stale the moment this is saved.
      reload()
    } catch (e) {
      if (e instanceof ConfigConflict) {
        setConflict(e.version)
      } else {
        setError(e instanceof Error ? e.message : String(e))
      }
    } finally {
      setBusy(null)
    }
  }

  // After a refused save: read the newest version in, keep the draft, and
  // let the YAML tab's diff show what the two edits did to each other.
  const loadNewest = async () => {
    await load({ keepDraft: true })
    setConflict(null)
    setSaved(S.config.conflict.loaded)
    setPanel('yaml')
  }

  // Saving the file's own text unchanged is the act that moves a deployment
  // from running on its file to running on what is stored, so the first save
  // must be possible without pretending to edit something.
  // What every panel describes: the configuration being edited where it holds
  // together, and the one the deployment runs on otherwise.
  const info = (dirty ? checked?.source : undefined) ?? config?.source
  const problem = dirty ? (checked && !checked.ok ? checked.problem : '') : (config?.source.problem ?? '')
  const named = readProblem(problem, S.config.problemAtLine)

  // A text the check has refused is not offered for saving: the api would
  // refuse it too, but a live button says the opposite.
  const adopting = config !== null && config.origin !== 'saved'
  const canSave = config !== null && (dirty || adopting) && !(dirty && checked !== null && !checked.ok)
  const warnings = (dirty ? checked?.warnings : undefined) ?? config?.warnings ?? []

  // Which configuration the tabs that cannot read a draft are reading.
  const basis =
    config === null
      ? ''
      : config.origin === 'saved'
        ? `${S.config.origin.saved} #${config.version}`
        : config.origin === 'file'
          ? S.config.origin.file
          : S.config.origin.code

  const tryEntity = (name: string) => {
    if (!mayLeavePanel('dryRun')) return
    setEntity(name)
    setPanel('dryRun')
  }

  // From an entity to the file that builds its staging table.
  const openModel = (path: string) => {
    if (!mayLeavePanel('models')) return
    setParams(
      (previous) => {
        previous.set('tab', 'models')
        previous.set('model', path)
        return previous
      },
      { replace: true },
    )
  }

  // A form's change is made to the text by the api and comes back as the
  // draft, read the way a check reads it. From here it is any other draft:
  // checked as it is, compared on the yaml tab, saved through the one door.
  const applyEdit = async (edit: Edit) => {
    const edited = await editSourceConfig(body, edit)
    setBody(edited.body)
    setChecked(edited)
  }

  return (
    <VStack gap={5}>
      <PageHeader
        title={S.config.title}
        subtitle={S.config.hint}
        actions={
          <HStack gap={3} vAlign="center" wrap="wrap">
            {config && <Origin config={config} />}
            {/* A plain navigation, not a fetch: the api answers with a file
                and the browser saves it, cookie and all. */}
            <Button label={S.export.label} variant="ghost" onClick={() => window.open('/api/console/export', '_blank')} />
          </HStack>
        }
      />

      {error && <Banner status="error" title={error} container="card" collapsible={false} isDismissable onDismiss={() => setError(null)} />}
      {saved && <Banner status="info" title={saved} container="card" collapsible={false} isDismissable onDismiss={() => setSaved(null)} />}
      {conflict !== null && (
        <Banner
          status="error"
          title={`${S.config.conflict.title} (#${conflict})`}
          description={S.config.conflict.description}
          container="card"
          collapsible={false}
          endContent={<Button label={S.config.conflict.load} size="sm" onClick={() => void loadNewest()} />}
        />
      )}
      {config?.origin === 'file' && <Banner status="info" title={S.config.fromFile} container="card" collapsible={false} />}
      {problem && (
        <Banner
          status="error"
          title={named.title}
          description={named.detail || undefined}
          container="card"
          collapsible={false}
          endContent={named.line !== undefined ? <Button label={`${S.config.goToLine} ${named.line}`} size="sm" onClick={() => goToLine(named.line ?? 1)} /> : undefined}
        />
      )}
      {dirty && checked?.ok && <Banner status="info" title={S.config.ok} container="card" collapsible={false} />}
      {warnings.map((warning) => (
        <Banner key={warning} status="warning" title={S.config.warning} description={warning} container="card" collapsible={false} />
      ))}

      {/* An edit lives in this page's state, and every panel but the editor
          shows it without offering the way back to it. Saying so where the
          edit cannot be seen is the difference between an operator who knows
          the configuration is not saved and one who finds out by reloading. */}
      {dirty && panel !== 'yaml' && (
        <Banner
          status="warning"
          title={S.config.editing}
          description={S.config.editingElsewhere}
          container="card"
          collapsible={false}
          endContent={
            <HStack gap={2}>
              <Button label={S.config.toEditor} size="sm" onClick={() => goToPanel('yaml')} />
              <Button label={S.config.reset} size="sm" variant="ghost" onClick={() => config && setBody(config.body)} />
            </HStack>
          }
        />
      )}

      {config === null && !error && (
        <Card padding={5}>
          <Pending rows={5} />
        </Card>
      )}

      <TabList value={panel} onChange={(value) => goToPanel(value as Panel)} hasDivider>
        <Tab value="summary" label={S.config.tabs.summary} />
        <Tab value="yaml" label={S.config.tabs.yaml} endContent={dirty ? <Badge variant="warning" label={S.config.editingShort} /> : undefined} />
        <Tab value="dryRun" label={S.config.tabs.dryRun} />
        <Tab value="stored" label={S.stored.title} />
        <Tab value="staging" label={S.staging.title} />
        <Tab value="models" label={S.models.title} />
        <Tab value="secrets" label={S.config.tabs.secrets} />
        <Tab value="history" label={`${S.config.tabs.history} (${versions.length})`} />
      </TabList>

      {panel === 'summary' && info && (
        <ConfigSummary
          info={info}
          body={body}
          basis={basis}
          draft={dirty}
          entity={entity}
          onEntity={setEntity}
          onTry={tryEntity}
          onOpenModel={openModel}
          onEdit={applyEdit}
          onUnapplied={setFormUnapplied}
        />
      )}

      {panel === 'yaml' && config && (
        <ConfigEditor
          body={body}
          onBody={setBody}
          running={config.body}
          note={note}
          onNote={setNote}
          dirty={dirty}
          canSave={canSave}
          adopting={adopting}
          busy={busy}
          onCheck={() => void check()}
          onSave={() => void save()}
          onReset={() => setBody(config.body)}
          problem={problem}
          problemLine={named.line}
          onGoToLine={goToLine}
          textarea={textarea}
        />
      )}

      {panel === 'dryRun' && (
        <DryRunPanel entities={info?.entities ?? []} entity={entity} onEntity={setEntity} body={dirty ? body : undefined} basis={basis} draft={dirty} />
      )}

      {panel === 'stored' && (
        <StoredPanel entities={info?.entities ?? []} entity={entity} onEntity={setEntity} onTry={tryEntity} basis={basis} draft={dirty} />
      )}

      {panel === 'staging' && <StagingPanel />}

      {panel === 'models' && <ModelsPanel open={model} />}

      {panel === 'secrets' && <SecretsPanel secrets={secrets} wanted={info?.env ?? []} onChange={() => void refreshSecrets()} />}

      {panel === 'history' && (
        <HistoryPanel versions={versions} running={config?.origin === 'saved' ? config.version : undefined} body={body} onRestore={setBody} />
      )}

      <AlertDialog
        isOpen={leaving.state === 'blocked'}
        onOpenChange={(open) => {
          if (!open) leaving.reset?.()
        }}
        title={S.config.leave.title}
        description={dirty ? S.config.leave.description : S.config.leave.formDescription}
        cancelLabel={S.config.leave.stay}
        actionLabel={S.config.leave.discard}
        onAction={() => leaving.proceed?.()}
      />
    </VStack>
  )
}

function Origin({ config }: { config: SourceConfig }) {
  if (config.origin === 'saved') {
    return (
      <HStack gap={2} vAlign="center" wrap="wrap">
        <Badge variant="info" label={`${S.config.origin.saved} #${config.version}`} />
        <Text type="supporting" color="secondary">
          {S.config.savedBy} {config.savedBy} · {fmtWhen(config.savedAt)}
        </Text>
      </HStack>
    )
  }
  return <Badge variant="neutral" label={config.origin === 'file' ? `${S.config.origin.file}: ${config.filePath}` : S.config.origin.code} />
}
