import { useCallback, useEffect, useState } from 'react'
import { Badge } from '@astryxdesign/core/Badge'
import { Banner } from '@astryxdesign/core/Banner'
import { Button } from '@astryxdesign/core/Button'
import { Card } from '@astryxdesign/core/Card'
import { Code } from '@astryxdesign/core/Code'
import { Divider } from '@astryxdesign/core/Divider'
import { EmptyState } from '@astryxdesign/core/EmptyState'
import { HStack, StackItem, VStack } from '@astryxdesign/core/Stack'
import { Text } from '@astryxdesign/core/Text'
import { TextArea } from '@astryxdesign/core/TextArea'
import { TextInput } from '@astryxdesign/core/TextInput'
import {
  fetchRule,
  fetchRuleVersion,
  fetchRuleVersions,
  fetchRules,
  saveRule,
  type RuleBody,
  type RuleRow,
  type RuleSummary,
  type RuleVersion,
  RuleRefused,
  type RuleProblem,
} from '../api/console'
import { RuleDiff } from './RuleDiff'
import { PageHeader } from '../components/PageHeader'
import { Pending } from '../components/Pending'
import { fmtInt, fmtWhen } from '../lib/format'
import { S } from '../lib/strings'

// The business rules the transform layer reads. They decide what a figure
// means — which accounts are revenue, which customers are inside the group —
// and until they were rows in this deployment they could only be changed by
// editing a checkout and cutting a release.
export function RulesPage() {
  const [rules, setRules] = useState<RuleSummary[] | null>(null)
  const [open, setOpen] = useState<string | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [saved, setSaved] = useState<string | null>(null)

  const load = useCallback(async () => {
    try {
      setRules(await fetchRules())
      setError(null)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    }
  }, [])

  useEffect(() => {
    void load()
  }, [load])

  return (
    <VStack gap={5}>
      <PageHeader title={S.rules.title} subtitle={S.rules.hint} actions={<Button label={S.reload} variant="ghost" onClick={() => void load()} />} />

      {error && <Banner status="error" title={error} container="card" collapsible={false} isDismissable onDismiss={() => setError(null)} />}
      {saved && <Banner status="info" title={saved} container="card" collapsible={false} isDismissable onDismiss={() => setSaved(null)} />}

      {rules === null && (
        <Card padding={5}>
          <Pending />
        </Card>
      )}
      {rules?.length === 0 && <EmptyState title={S.rules.none} />}

      {(rules ?? []).map((rule) => (
        <Card key={rule.name} padding={5}>
          <VStack gap={4}>
            <HStack gap={3} vAlign="center" wrap="wrap">
              <Code>{rule.name}</Code>
              {rule.saved ? (
                <Badge variant="success" label={`${S.rules.version} ${rule.version} · ${fmtInt(rule.rows)} ${S.rules.rows.toLowerCase()}`} />
              ) : (
                <Badge variant="warning" label={S.rules.fromFile} />
              )}
              {rule.columns.length === 0 && <Badge variant="neutral" label={S.rules.undeclared} />}
              <StackItem size="fill" />
              {rule.saved && rule.savedAt && (
                <Text type="supporting" color="secondary">
                  {rule.savedBy} · {fmtWhen(rule.savedAt)}
                </Text>
              )}
              <Button
                label={open === rule.name ? S.rules.close : S.rules.edit}
                size="sm"
                variant="secondary"
                onClick={() => setOpen(open === rule.name ? null : rule.name)}
              />
            </HStack>
            {rule.note && (
              <Text type="supporting" color="secondary">
                {rule.note}
              </Text>
            )}
            {open === rule.name && (
              <RuleEditor
                name={rule.name}
                onSaved={(message) => {
                  setSaved(message)
                  void load()
                }}
              />
            )}
          </VStack>
        </Card>
      ))}
    </VStack>
  )
}

// One rule as a table somebody edits. The columns are the transform layer's,
// not the editor's: a column it does not read is refused by the api, so there
// is nothing here that adds one.
function RuleEditor({ name, onSaved }: { name: string; onSaved: (message: string) => void }) {
  const [rule, setRule] = useState<RuleBody | null>(null)
  const [rows, setRows] = useState<RuleRow[]>([])
  const [note, setNote] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const [versions, setVersions] = useState<RuleVersion[]>([])
  const [pasting, setPasting] = useState(false)
  // What the build would refuse, said here and in full: fixing one problem
  // per save is how somebody gives up on a form.
  const [comparing, setComparing] = useState<{ version: number; rows: RuleRow[] } | null>(null)
  const [problems, setProblems] = useState<RuleProblem[]>([])
  const [warnings, setWarnings] = useState<RuleProblem[]>([])

  const load = useCallback(async () => {
    try {
      const body = await fetchRule(name)
      setRule(body)
      setRows(body.rows)
      setVersions(await fetchRuleVersions(name))
      setError(null)
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    }
  }, [name])

  useEffect(() => {
    void load()
  }, [load])

  if (!rule) {
    return error ? <Banner status="error" title={error} container="card" collapsible={false} /> : null
  }

  const columns = rule.columns
  const dirty = JSON.stringify(rows) !== JSON.stringify(rule.rows)

  const save = async () => {
    setBusy(true)
    setError(null)
    setProblems([])
    setWarnings([])
    try {
      const written = await saveRule(name, rows, note)
      setNote('')
      setWarnings(written.warnings ?? [])
      await load()
      onSaved(`${S.rules.saved} ${written.version} — ${name}`)
    } catch (e) {
      if (e instanceof RuleRefused) {
        setProblems(e.problems.length > 0 ? e.problems : [{ message: e.message }])
        setError(null)
      } else {
        setError(e instanceof Error ? e.message : String(e))
      }
    } finally {
      setBusy(false)
    }
  }

  const blank = (): RuleRow => Object.fromEntries(columns.map((column) => [column, '']))

  return (
    <VStack gap={4}>
      <Divider />
      {error && <Banner status="error" title={error} container="card" collapsible={false} />}
      {problems.length > 0 && (
        <Banner status="error" title={S.rules.refused} container="card" collapsible={false} isDismissable onDismiss={() => setProblems([])}>
          <ProblemList problems={problems} />
        </Banner>
      )}
      {warnings.length > 0 && (
        <Banner status="warning" title={S.rules.warned} container="card" collapsible={false} isDismissable onDismiss={() => setWarnings([])}>
          <ProblemList problems={warnings} />
        </Banner>
      )}

      {rows.length === 0 ? (
        <EmptyState title={S.rules.empty} description={S.rules.emptyHint} />
      ) : (
        <div style={{ overflowX: 'auto' }}>
          <table style={{ borderCollapse: 'collapse', width: '100%' }}>
            <thead>
              <tr>
                {columns.map((column) => (
                  <th key={column} style={{ textAlign: 'start', padding: '4px 8px 8px 0' }}>
                    <Text type="label">{column}</Text>
                  </th>
                ))}
                <th style={{ width: 80 }} />
              </tr>
            </thead>
            <tbody>
              {rows.map((row, i) => (
                <tr key={i}>
                  {columns.map((column) => (
                    <td key={column} style={{ padding: '2px 8px 2px 0' }}>
                      <TextInput
                        label={column}
                        isLabelHidden
                        value={row[column] ?? ''}
                        onChange={(value) =>
                          setRows(rows.map((other, j) => (i === j ? { ...other, [column]: value } : other)))
                        }
                        width="100%"
                      />
                    </td>
                  ))}
                  <td>
                    <Button label={S.rules.removeRow} size="sm" variant="ghost" onClick={() => setRows(rows.filter((_, j) => j !== i))} />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      <HStack gap={3} vAlign="end" wrap="wrap">
        <Button label={S.rules.addRow} size="sm" variant="secondary" onClick={() => setRows([...rows, blank()])} />
        <Button label={S.rules.paste} size="sm" variant="ghost" onClick={() => setPasting(!pasting)} />
        <StackItem size="fill" />
        {dirty && <Badge variant="warning" label={S.rules.dirty} />}
        {dirty && <Button label={S.rules.reset} size="sm" variant="ghost" onClick={() => setRows(rule.rows)} />}
      </HStack>

      {pasting && <PasteBox columns={columns} onRows={(added, replace) => setRows(replace ? added : [...rows, ...added])} />}

      <HStack gap={3} vAlign="end" wrap="wrap">
        <TextInput label={S.rules.note} value={note} onChange={setNote} placeholder={S.rules.notePlaceholder} width={320} />
        <StackItem size="fill" />
        <Button label={S.rules.save} variant="primary" isDisabled={!dirty} isLoading={busy} onClick={() => void save()} />
      </HStack>

      {comparing && (
        <RuleDiff
          columns={columns}
          keys={rule.keys ?? []}
          before={comparing.rows}
          after={rows}
          title={`${S.diff.against} ${comparing.version}`}
          onClose={() => setComparing(null)}
        />
      )}

      {versions.length > 0 && (
        <VStack gap={2}>
          <Text type="label">{S.rules.history}</Text>
          {versions.map((v) => (
            <HStack key={v.version} gap={3} vAlign="center" wrap="wrap">
              <Badge variant={v.version === rule.version ? 'success' : 'neutral'} label={`${S.rules.version} ${v.version}`} />
              <Text type="body">{v.note || '—'}</Text>
              <StackItem size="fill" />
              <Text type="supporting" color="secondary">
                {v.savedBy} · {fmtWhen(v.savedAt)}
              </Text>
              <Button
                label={S.diff.compare}
                size="sm"
                variant="ghost"
                onClick={() =>
                  void fetchRuleVersion(name, v.version)
                    .then((full) => setComparing({ version: v.version, rows: full.rows ?? [] }))
                    .catch((e) => setError(e instanceof Error ? e.message : String(e)))
                }
              />
              <Button
                label={S.config.restore}
                size="sm"
                variant="ghost"
                onClick={() =>
                  void fetchRuleVersion(name, v.version)
                    .then((full) => setRows(full.rows ?? []))
                    .catch((e) => setError(e instanceof Error ? e.message : String(e)))
                }
              />
            </HStack>
          ))}
        </VStack>
      )}
    </VStack>
  )
}

// A rule is a table, and the table it comes from is usually a spreadsheet.
// Pasting one is how a person with thirty accounts to classify does it; typing
// them into a form is how they give up.
function PasteBox({ columns, onRows }: { columns: string[]; onRows: (rows: RuleRow[], replace: boolean) => void }) {
  const [text, setText] = useState('')

  const parse = (): RuleRow[] => {
    const lines = text.split('\n').map((line) => line.trim()).filter((line) => line !== '')
    const cells = lines.map((line) => (line.includes('\t') ? line.split('\t') : line.split(',')).map((cell) => cell.trim()))
    // A pasted header names the columns it came with; it is dropped rather
    // than read, because the columns here are the transform layer's.
    if (cells.length > 0 && cells[0].every((cell, i) => cell === columns[i])) cells.shift()
    return cells.map((record) => Object.fromEntries(columns.map((column, i) => [column, record[i] ?? ''])))
  }

  return (
    <Card padding={4}>
      <VStack gap={3}>
        <Text type="supporting" color="secondary">
          {S.rules.pasteHint}
        </Text>
        <TextArea label={S.rules.paste} isLabelHidden value={text} onChange={setText} rows={6} width="100%" />
        <HStack gap={3} wrap="wrap">
          <Button label={S.rules.pasteAppend} size="sm" variant="secondary" isDisabled={text.trim() === ''} onClick={() => onRows(parse(), false)} />
          <Button label={S.rules.pasteReplace} size="sm" variant="ghost" isDisabled={text.trim() === ''} onClick={() => onRows(parse(), true)} />
        </HStack>
      </VStack>
    </Card>
  )
}

// Every problem or warning, each pointing at the row and column it is about.
function ProblemList({ problems }: { problems: RuleProblem[] }) {
  return (
    <VStack gap={1}>
      {problems.map((problem, i) => (
        <Text key={i} type="supporting">
          {problem.row ? `${S.rules.row} ${problem.row}` : ''}
          {problem.row && problem.column ? ' · ' : ''}
          {problem.column ?? ''}
          {problem.row || problem.column ? ': ' : ''}
          {problem.message}
        </Text>
      ))}
    </VStack>
  )
}
