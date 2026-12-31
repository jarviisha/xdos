import { useState } from 'react'
import { Badge } from '@astryxdesign/core/Badge'
import { Banner } from '@astryxdesign/core/Banner'
import { Button } from '@astryxdesign/core/Button'
import { Card } from '@astryxdesign/core/Card'
import { Code } from '@astryxdesign/core/Code'
import { Divider } from '@astryxdesign/core/Divider'
import { HStack, StackItem, VStack } from '@astryxdesign/core/Stack'
import { Heading, Text } from '@astryxdesign/core/Text'
import { TextInput } from '@astryxdesign/core/TextInput'
import { deleteSecret, putSecret, type EnvRef, type SecretRef } from '../../api/console'
import { fmtWhen } from '../../lib/format'
import { S } from '../../lib/strings'

// The values the configuration names but does not hold. What is listed is
// every name the body being edited asks for — so a reference added a moment
// ago can be given a value before the configuration that needs it is saved —
// together with everything already stored under a name nothing asks for.
export function SecretsPanel({ secrets, wanted, onChange }: { secrets: SecretRef[]; wanted: EnvRef[]; onChange: () => void }) {
  const [editing, setEditing] = useState<string | null>(null)
  const [value, setValue] = useState('')
  const [adding, setAdding] = useState('')
  const [addedValue, setAddedValue] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  const known = new Map(secrets.map((secret) => [secret.name, secret]))
  const rows: SecretRef[] = []
  for (const ref of wanted) {
    // Everything the api said about the stored value stays on the row —
    // whether it is sealed, with which key, and whether it can be opened at
    // all — because the badges below read those flags, and a row rebuilt
    // from the name alone showed every value in use as unencrypted.
    const stored = known.get(ref.name)
    rows.push({
      ...stored,
      name: ref.name,
      stored: stored?.stored ?? false,
      inEnv: stored?.inEnv ?? ref.from === 'env',
      wanted: true,
    })
  }
  for (const secret of secrets) {
    if (!rows.some((row) => row.name === secret.name)) rows.push({ ...secret, wanted: false })
  }

  const write = async (name: string, secret: string) => {
    setBusy(true)
    setError(null)
    try {
      await putSecret(name, secret)
      setEditing(null)
      setValue('')
      setAdding('')
      setAddedValue('')
      onChange()
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(false)
    }
  }

  const clear = async (name: string) => {
    setError(null)
    try {
      await deleteSecret(name)
      onChange()
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    }
  }

  return (
    <Card padding={5}>
      <VStack gap={4}>
        <Heading level={2}>{S.config.secrets}</Heading>
        <Text type="supporting" color="secondary">
          {S.config.secretsHint}
        </Text>
        {error && <Banner status="error" title={error} container="card" collapsible={false} />}
        {rows.some((secret) => secret.stored && !secret.sealed) && (
          <Banner status="warning" title={S.config.secretPlain} description={S.config.secretPlainHint} container="card" collapsible={false} />
        )}
        {/* A value nothing can open stops the next collection run, so it is
            said here rather than found in a failed run's error. */}
        {rows.some((secret) => secret.stored && secret.readable === false) && (
          <Banner status="error" title={S.config.secretUnreadable} description={S.config.secretUnreadableHint} container="card" collapsible={false} />
        )}
        {rows.some((secret) => secret.stored && secret.readable !== false && secret.sealed && secret.current === false) && (
          <Banner status="warning" title={S.config.secretOldKey} description={S.config.secretOldKeyHint} container="card" collapsible={false} />
        )}

        {rows.map((secret) => (
          <VStack key={secret.name} gap={2}>
            <HStack gap={3} vAlign="center" wrap="wrap">
              <Code>{secret.name}</Code>
              {secret.stored ? (
                <Badge variant="success" label={S.config.secretStored} />
              ) : secret.inEnv ? (
                <Badge variant="info" label={S.config.secretInEnv} />
              ) : (
                <Badge variant="error" label={S.config.secretMissing} />
              )}
              {/* What a backup of this database would hand somebody. Said
                  about every stored value, because the answer is the same
                  for all of them and depends on one setting. */}
              {secret.stored &&
                (secret.readable === false ? (
                  <Badge variant="error" label={S.config.secretUnreadable} />
                ) : !secret.sealed ? (
                  <Badge variant="warning" label={S.config.secretPlain} />
                ) : secret.current === false ? (
                  <Badge variant="warning" label={S.config.secretOldKey} />
                ) : (
                  <Badge variant="neutral" label={S.config.secretSealed} />
                ))}
              {!secret.wanted && <Badge variant="neutral" label={S.config.secretUnused} />}
              <StackItem size="fill" />
              {secret.stored && secret.updatedAt && (
                <Text type="supporting" color="secondary">
                  {secret.updatedBy} · {fmtWhen(secret.updatedAt)}
                </Text>
              )}
              <Button
                label={S.config.secretSet}
                size="sm"
                variant="ghost"
                onClick={() => {
                  setEditing(secret.name)
                  setValue('')
                }}
              />
              {secret.stored && <Button label={S.config.secretClear} size="sm" variant="ghost" onClick={() => void clear(secret.name)} />}
            </HStack>
            {editing === secret.name && (
              <HStack gap={3} vAlign="end" wrap="wrap">
                <TextInput label={S.config.secretValue} value={value} onChange={setValue} type="password" autoComplete="new-password" width={360} />
                <Button label={S.config.secretSet} variant="primary" isLoading={busy} onClick={() => void write(secret.name, value)} />
                <Button label={S.accounts.cancel} variant="ghost" onClick={() => setEditing(null)} />
              </HStack>
            )}
            <Divider />
          </VStack>
        ))}

        <VStack gap={2}>
          <Text type="label">{S.config.secretAdd}</Text>
          <Text type="supporting" color="secondary">
            {S.config.secretAddHint}
          </Text>
          <HStack gap={3} vAlign="end" wrap="wrap">
            <TextInput label={S.config.secretName} value={adding} onChange={setAdding} placeholder={S.config.secretNamePlaceholder} width={260} />
            <TextInput label={S.config.secretValue} value={addedValue} onChange={setAddedValue} type="password" autoComplete="new-password" width={300} />
            <Button
              label={S.config.secretSet}
              variant="secondary"
              isDisabled={adding.trim() === ''}
              isLoading={busy}
              onClick={() => void write(adding.trim(), addedValue)}
            />
          </HStack>
        </VStack>
      </VStack>
    </Card>
  )
}
