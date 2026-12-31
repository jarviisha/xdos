import { useCallback, useEffect, useState } from 'react'
import { Badge } from '@astryxdesign/core/Badge'
import { Banner } from '@astryxdesign/core/Banner'
import { Button } from '@astryxdesign/core/Button'
import { Card } from '@astryxdesign/core/Card'
import { Code } from '@astryxdesign/core/Code'
import { EmptyState } from '@astryxdesign/core/EmptyState'
import { SegmentedControl, SegmentedControlItem } from '@astryxdesign/core/SegmentedControl'
import { HStack, VStack } from '@astryxdesign/core/Stack'
import { Table, pixel, proportional, type TableColumn } from '@astryxdesign/core/Table'
import { Heading, Text } from '@astryxdesign/core/Text'
import { TextInput } from '@astryxdesign/core/TextInput'
import { fetchAccounts, putAccount, removeAccount, type Account, type Role } from '../api/console'
import { useConsole } from '../app/console'
import { PageHeader } from '../components/PageHeader'
import { ScopeCard } from '../components/ScopeCard'
import { Pending } from '../components/Pending'
import { fmtWhen } from '../lib/format'
import { S } from '../lib/strings'

type Row = Account & { id: string } & Record<string, unknown>

type Editing = { user: string; scope: string; role: Role; password: string; isNew: boolean }

// Who can sign in to this deployment. The one page that writes something other
// than a run request, which is why every refusal it can meet is shown in full:
// an operator here is fixing a form, not reading a log.
export function AccountsPage() {
  const { user: me } = useConsole()
  const [accounts, setAccounts] = useState<Account[] | null>(null)
  const [editing, setEditing] = useState<Editing | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [made, setMade] = useState<{ user: string; password?: string } | null>(null)
  const [busy, setBusy] = useState(false)

  const load = useCallback(
    () =>
      fetchAccounts()
        .then((list) => {
          setAccounts(list)
          setError(null)
        })
        .catch((e) => setError(e instanceof Error ? e.message : String(e))),
    [],
  )

  useEffect(() => {
    void load()
  }, [load])

  const save = async () => {
    if (!editing) return
    setBusy(true)
    setError(null)
    try {
      const written = await putAccount(editing.user.trim(), editing.scope.trim(), editing.role, editing.password || undefined)
      setMade({ user: written.user, password: written.password })
      setEditing(null)
      await load()
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }

  const remove = async (user: string) => {
    if (!window.confirm(S.accounts.removeConfirm)) return
    setError(null)
    try {
      await removeAccount(user)
      setMade(null)
      await load()
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    }
  }

  const rows: Row[] = (accounts ?? []).map((a) => ({ ...a, id: a.user }))

  const columns: TableColumn<Row>[] = [
    {
      key: 'user',
      header: S.accounts.user,
      width: proportional(2),
      renderCell: (r) => (
        <Text type="body" weight="semibold">
          {r.user}
        </Text>
      ),
    },
    {
      key: 'scope',
      header: S.accounts.scope,
      width: proportional(2),
      renderCell: (r) =>
        r.scope === '*' ? <Badge variant="info" label={S.accounts.everything} /> : <Text type="body">{r.scope}</Text>,
    },
    {
      // What the account may do, beside what it may see: the two are
      // separate, and a reader of every unit is still a reader.
      key: 'role',
      header: S.accounts.role,
      width: pixel(120),
      renderCell: (r) =>
        r.role === 'admin' ? <Badge variant="warning" label={S.accounts.roleAdmin} /> : <Text type="body">{S.accounts.roleReader}</Text>,
    },
    {
      key: 'created',
      header: S.accounts.created,
      width: pixel(130),
      renderCell: (r) => (
        <Text type="supporting" color="secondary">
          {fmtWhen(r.createdAt)}
        </Text>
      ),
    },
    {
      key: 'updated',
      header: S.accounts.updated,
      width: pixel(130),
      renderCell: (r) => (
        <Text type="supporting" color="secondary">
          {fmtWhen(r.updatedAt)}
        </Text>
      ),
    },
    {
      key: 'action',
      header: '',
      width: pixel(150),
      align: 'end',
      renderCell: (r) => (
        <HStack gap={2} hAlign="end">
          <Button label={S.accounts.edit} size="sm" variant="ghost" onClick={() => setEditing({ user: r.user, scope: r.scope, role: r.role, password: '', isNew: false })} />
          {/* The account signed in cannot remove itself: the api refuses it,
              and offering the button would be offering a locked door. */}
          {r.user !== me && <Button label={S.accounts.remove} size="sm" variant="ghost" onClick={() => void remove(r.user)} />}
        </HStack>
      ),
    },
  ]

  return (
    <VStack gap={5}>
      <PageHeader
        title={S.accounts.title}
        subtitle={S.accounts.hint}
        actions={<Button label={S.accounts.add} variant="primary" onClick={() => setEditing({ user: '', scope: '', role: 'reader', password: '', isNew: true })} />}
      />

      <ScopeCard />

      {error && <Banner status="error" title={error} container="card" collapsible={false} isDismissable onDismiss={() => setError(null)} />}
      {made && (
        <Banner
          status="info"
          title={`${S.accounts.made}: ${made.user}`}
          description={made.password ? undefined : S.accounts.hint}
          container="card"
          collapsible={false}
          isDismissable
          onDismiss={() => setMade(null)}>
          {made.password && (
            <VStack gap={2}>
              <Text type="label">{S.accounts.password}</Text>
              <HStack gap={2} vAlign="center" wrap="wrap">
                <Code>{made.password}</Code>
                <Button label={S.accounts.copy} size="sm" onClick={() => void navigator.clipboard?.writeText(made.password ?? '')} />
              </HStack>
            </VStack>
          )}
        </Banner>
      )}

      {editing && (
        <Card padding={5}>
          <VStack gap={4}>
            <Heading level={2}>{editing.isNew ? S.accounts.addTitle : S.accounts.editTitle}</Heading>
            <HStack gap={3} wrap="wrap" vAlign="start">
              <TextInput
                label={S.accounts.user}
                value={editing.user}
                onChange={(v) => setEditing({ ...editing, user: v })}
                isDisabled={!editing.isNew}
                placeholder={S.accounts.namePlaceholder}
                width={220}
              />
              <TextInput
                label={S.accounts.scope}
                description={S.accounts.scopeHint}
                value={editing.scope}
                onChange={(v) => setEditing({ ...editing, scope: v })}
                placeholder="*"
                width={280}
              />
              <SegmentedControl label={S.accounts.role} value={editing.role} onChange={(v) => setEditing({ ...editing, role: v as Role })}>
                <SegmentedControlItem value="reader" label={S.accounts.roleReader} />
                <SegmentedControlItem value="admin" label={S.accounts.roleAdmin} />
              </SegmentedControl>
              <Text type="supporting" color="secondary">
                {S.accounts.roleHint}
              </Text>
              <TextInput
                label={S.accounts.passwordLabel}
                description={S.accounts.passwordHint}
                value={editing.password}
                onChange={(v) => setEditing({ ...editing, password: v })}
                type="password"
                autoComplete="new-password"
                width={260}
              />
            </HStack>
            <HStack gap={2}>
              <Button label={S.accounts.save} variant="primary" isLoading={busy} onClick={() => void save()} />
              <Button label={S.accounts.cancel} variant="ghost" onClick={() => setEditing(null)} />
            </HStack>
          </VStack>
        </Card>
      )}

      <Card padding={5}>
        <VStack gap={4}>
          {accounts === null ? (
            <Pending />
          ) : rows.length === 0 ? (
            <EmptyState title={S.accounts.none} isCompact />
          ) : (
            <Table data={rows} columns={columns} idKey="id" density="compact" hasHover />
          )}
        </VStack>
      </Card>
    </VStack>
  )
}
