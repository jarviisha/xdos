import { useState } from 'react'
import { Badge } from '@astryxdesign/core/Badge'
import { Banner } from '@astryxdesign/core/Banner'
import { Button } from '@astryxdesign/core/Button'
import { Card } from '@astryxdesign/core/Card'
import { Code } from '@astryxdesign/core/Code'
import { SegmentedControl, SegmentedControlItem } from '@astryxdesign/core/SegmentedControl'
import { Selector } from '@astryxdesign/core/Selector'
import { HStack, StackItem, VStack } from '@astryxdesign/core/Stack'
import { Heading, Text } from '@astryxdesign/core/Text'
import { TextInput } from '@astryxdesign/core/TextInput'
import { putSecret, type Edit, type EnvRef, type Setting, type SourceInfo, type Vocabulary } from '../../../api/console'
import { S } from '../../../lib/strings'
import { useReportUnapplied, useUnapplied } from './unapplied'
import { field as fieldWidth, refsIn } from './vocabulary'

type Auth = Record<string, string>

// How the system is reached and authorised — the half of the file that is
// the same for every entity. Prefilled from the description of the text
// being edited, written back as one edit of the keys it owns.
export function ConnectionForm({
  info,
  vocabulary,
  onSubmit,
  onCancel,
  onUnapplied,
}: {
  info: SourceInfo
  vocabulary: Vocabulary
  onSubmit: (edit: Edit) => Promise<void>
  onCancel: () => void
  // Says whether closing this form would lose something typed into it.
  onUnapplied: (unapplied: boolean) => void
}) {
  const c = info.connection
  const parts: Auth = {}
  for (const part of c?.authParts ?? []) parts[part.name] = part.value ?? ''
  const T = S.forms.connection

  const [kind, setKind] = useState(info.kind === 'sql' ? 'sql' : 'rest')
  const [baseUrl, setBaseUrl] = useState(c?.baseUrl ?? '')
  const [authKind, setAuthKind] = useState(c?.auth ?? 'header')
  const [auth, setAuth] = useState<Auth>(parts)
  const [headers, setHeaders] = useState<Setting[]>((c?.headers ?? []).map((h) => ({ name: h.name, value: h.value ?? '' })))
  const [rateLimit, setRateLimit] = useState(c?.rateLimit ?? '')
  const [timeout, setTimeout_] = useState(c?.timeout ?? '')
  const [driver, setDriver] = useState(c?.driver ?? vocabulary.sqlDrivers[0] ?? '')
  const [dsn, setDsn] = useState(c?.dsn?.value ?? '')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState<string | null>(null)

  // The fields above, and the secret box below, which is part of this form.
  const [secretTyped, setSecretTyped] = useState(false)
  useReportUnapplied(useUnapplied({ kind, baseUrl, authKind, auth, headers, rateLimit, timeout, driver, dsn }) || secretTyped, onUnapplied)

  const set = (name: string) => (value: string) => setAuth({ ...auth, [name]: value })
  const field = (name: string, label: string, hint?: string) => (
    <TextInput key={name} label={label} description={hint} value={auth[name] ?? ''} onChange={set(name)} width={fieldWidth(360)} />
  )
  // Only the fields the chosen kind reads are sent; the validator refuses
  // a field of another kind rather than ignoring it.
  const authFields: Record<string, string[]> = {
    header: ['header', 'value'],
    bearer: ['token', 'prefix'],
    basic: ['username', 'password'],
    oauth2_client_credentials: ['token_url', 'client_id', 'client_secret', 'token_path', 'prefix'],
  }
  const labels: Record<string, string> = {
    header: T.header,
    value: T.value,
    token: T.token,
    prefix: T.prefix,
    username: T.username,
    password: T.password,
    token_url: T.tokenUrl,
    client_id: T.clientId,
    client_secret: T.clientSecret,
    token_path: T.tokenPath,
  }

  const submit = async () => {
    setBusy(true)
    setError(null)
    try {
      const chosen = authFields[authKind] ?? []
      const pick = (name: string) => (chosen.includes(name) ? auth[name] ?? '' : '')
      await onSubmit({
        connection:
          kind === 'sql'
            ? { kind, driver, dsn, timeout }
            : {
                kind,
                baseUrl,
                auth: {
                  kind: authKind,
                  header: pick('header'),
                  value: pick('value'),
                  token: pick('token'),
                  username: pick('username'),
                  password: pick('password'),
                  tokenUrl: pick('token_url'),
                  clientId: pick('client_id'),
                  clientSecret: pick('client_secret'),
                  tokenPath: pick('token_path'),
                  prefix: pick('prefix'),
                },
                headers: headers.filter((h) => h.name.trim() !== ''),
                rateLimit,
                timeout,
              },
      })
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }

  const refs = refsIn(baseUrl, dsn, ...Object.values(auth), ...headers.map((h) => h.value))

  return (
    <Card padding={5}>
      <VStack gap={4}>
        <Heading level={2}>{T.title}</Heading>
        <Text type="supporting" color="secondary">
          {S.forms.howItWorks}
        </Text>
        {error && <Banner status="error" title={error} container="card" collapsible={false} />}

        <SegmentedControl label={T.kind} value={kind} onChange={setKind}>
          <SegmentedControlItem value="rest" label={T.rest} />
          <SegmentedControlItem value="sql" label={T.sql} />
        </SegmentedControl>

        {kind === 'rest' ? (
          <VStack gap={4}>
            <TextInput label={T.baseUrl} description={T.baseUrlHint} value={baseUrl} onChange={setBaseUrl} width={fieldWidth(480)} />
            <Selector
              label={T.authKind}
              value={authKind}
              onChange={setAuthKind}
              options={vocabulary.authKinds.map((k) => ({ value: k, label: T.authKinds[k] ?? k }))}
              width={fieldWidth(360)}
            />
            <Text type="supporting" color="secondary">
              {T.secretHint}
            </Text>
            <HStack gap={3} wrap="wrap" vAlign="start">
              {(authFields[authKind] ?? []).map((name) => field(name, labels[name] ?? name))}
            </HStack>
            <VStack gap={2}>
              <Text type="label">{T.headers}</Text>
              {headers.map((h, i) => (
                <HStack key={i} gap={3} vAlign="end" wrap="wrap">
                  <TextInput label={T.headerName} value={h.name} onChange={(v) => setHeaders(headers.map((x, j) => (j === i ? { ...x, name: v } : x)))} width={fieldWidth(220)} />
                  <TextInput label={T.headerValue} value={h.value ?? ''} onChange={(v) => setHeaders(headers.map((x, j) => (j === i ? { ...x, value: v } : x)))} width={fieldWidth(320)} />
                  <Button label={T.remove} variant="ghost" onClick={() => setHeaders(headers.filter((_, j) => j !== i))} />
                </HStack>
              ))}
              <HStack gap={2}>
                <Button label={T.addHeader} size="sm" variant="ghost" onClick={() => setHeaders([...headers, { name: '', value: '' }])} />
              </HStack>
            </VStack>
            <HStack gap={3} wrap="wrap" vAlign="start">
              <TextInput label={T.rateLimit} description={T.rateLimitHint} value={rateLimit} onChange={setRateLimit} width={fieldWidth(200)} />
              <TextInput label={T.timeout} description={T.timeoutHint} value={timeout} onChange={setTimeout_} width={fieldWidth(200)} />
            </HStack>
          </VStack>
        ) : (
          <VStack gap={4}>
            <Selector label={T.driver} value={driver} onChange={setDriver} options={vocabulary.sqlDrivers.map((d) => ({ value: d, label: d }))} width={fieldWidth(240)} />
            <TextInput label={T.dsn} description={T.dsnHint} value={dsn} onChange={setDsn} width={fieldWidth(480)} />
            <TextInput label={T.timeout} description={T.timeoutHint} value={timeout} onChange={setTimeout_} width={fieldWidth(200)} />
          </VStack>
        )}

        {refs.length > 0 && <SecretsInContext refs={refs} env={info.env} onTyped={setSecretTyped} />}

        <HStack gap={3} vAlign="center" wrap="wrap">
          <StackItem size="fill" />
          <Button label={S.forms.cancel} variant="ghost" onClick={onCancel} />
          <Button label={S.forms.apply} variant="primary" isLoading={busy} onClick={() => void submit()} />
        </HStack>
      </VStack>
    </Card>
  )
}

// The values the connection names, and a way to give each one right here:
// the reference is typed in the box above, and the value it stands for is
// written to the deployment's secrets without leaving the form.
function SecretsInContext({ refs, env, onTyped }: { refs: string[]; env: EnvRef[]; onTyped: (typed: boolean) => void }) {
  const T = S.forms.connection
  const [entering, setEntering] = useState<string | null>(null)
  const [value, setValue] = useState('')
  const [written, setWritten] = useState<string[]>([])
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  // A value typed here is written by its own button, so an unwritten one is
  // lost by leaving exactly as the fields above are.
  useReportUnapplied(useUnapplied({ value }), onTyped)

  const known = new Map(env.map((ref) => [ref.name, ref]))
  const status = (name: string) => {
    if (written.includes(name)) return <Badge variant="success" label={T.secretStored} />
    const ref = known.get(name)
    if (!ref) return <Badge variant="neutral" label={T.secretUnknown} />
    if (ref.from === 'stored') return <Badge variant="success" label={T.secretStored} />
    if (ref.from === 'env') return <Badge variant="info" label={T.secretEnv} />
    return <Badge variant="error" label={T.secretMissing} />
  }
  const write = async (name: string) => {
    setBusy(true)
    setError(null)
    try {
      await putSecret(name, value)
      setWritten([...written, name])
      setEntering(null)
      setValue('')
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }

  return (
    <VStack gap={2}>
      <Text type="label">{T.secrets}</Text>
      {error && <Banner status="error" title={error} container="card" collapsible={false} />}
      {refs.map((name) => (
        <VStack key={name} gap={2}>
          <HStack gap={3} vAlign="center" wrap="wrap">
            <Code>{name}</Code>
            {status(name)}
            <StackItem size="fill" />
            <Button label={T.enterSecret} size="sm" variant="ghost" onClick={() => setEntering(entering === name ? null : name)} />
          </HStack>
          {entering === name && (
            <HStack gap={3} vAlign="end" wrap="wrap">
              <TextInput label={S.config.secretValue} value={value} onChange={setValue} type="password" autoComplete="new-password" width={fieldWidth(360)} />
              <Button label={T.saveSecret} variant="secondary" isLoading={busy} onClick={() => void write(name)} />
            </HStack>
          )}
        </VStack>
      ))}
    </VStack>
  )
}
