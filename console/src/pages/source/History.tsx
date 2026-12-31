import { useState } from 'react'
import { Badge } from '@astryxdesign/core/Badge'
import { Banner } from '@astryxdesign/core/Banner'
import { Button } from '@astryxdesign/core/Button'
import { Card } from '@astryxdesign/core/Card'
import { Divider } from '@astryxdesign/core/Divider'
import { HStack, StackItem, VStack } from '@astryxdesign/core/Stack'
import { Heading, Text } from '@astryxdesign/core/Text'
import { fetchConfigVersion, type ConfigVersion } from '../../api/console'
import { fmtWhen } from '../../lib/format'
import { S } from '../../lib/strings'
import { ChangesCard } from './Editor'

// Every save, with the one that is running marked. Going back to an older one
// is loading it into the editor and saving it again: nothing is overwritten,
// so a rollback is itself a version and the thing rolled back from is still
// there.
export function HistoryPanel({
  versions,
  running,
  body,
  onRestore,
}: {
  versions: ConfigVersion[]
  // The version the collector runs on, when a saved one is running at all.
  running?: number
  // The text in the editor, to read an old version against.
  body: string
  onRestore: (body: string) => void
}) {
  const [shown, setShown] = useState<ConfigVersion | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState<number | null>(null)

  const open = async (version: number, then: (v: ConfigVersion) => void) => {
    setBusy(version)
    setError(null)
    try {
      then(await fetchConfigVersion(version))
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e))
    } finally {
      setBusy(null)
    }
  }

  return (
    <VStack gap={5}>
      <Card padding={5}>
        <VStack gap={4}>
          <Heading level={2}>{S.config.versions}</Heading>
          {error && <Banner status="error" title={error} container="card" collapsible={false} />}
          {versions.length === 0 ? (
            <Text type="body" color="secondary">
              {S.config.noVersions}
            </Text>
          ) : (
            versions.map((v) => (
              <VStack key={v.version} gap={1}>
                <HStack gap={3} vAlign="center" wrap="wrap">
                  <Badge variant={v.version === running ? 'success' : 'neutral'} label={`${S.config.version} ${v.version}`} />
                  {v.version === running && <Badge variant="success" label={S.config.running} />}
                  <Text type="body">{v.note || '—'}</Text>
                  <StackItem size="fill" />
                  <Text type="supporting" color="secondary">
                    {v.savedBy} · {fmtWhen(v.savedAt)}
                  </Text>
                  <Button
                    label={shown?.version === v.version ? S.config.hide : S.config.view}
                    size="sm"
                    variant="ghost"
                    isLoading={busy === v.version}
                    onClick={() =>
                      shown?.version === v.version ? setShown(null) : void open(v.version, setShown)
                    }
                  />
                  <Button
                    label={S.config.restore}
                    size="sm"
                    variant="ghost"
                    onClick={() => void open(v.version, (full) => onRestore(full.body ?? ''))}
                  />
                </HStack>
                <Divider />
              </VStack>
            ))
          )}
        </VStack>
      </Card>

      {shown && (
        <ChangesCard
          title={`${S.config.version} ${shown.version} — ${S.config.changes}`}
          before={shown.body ?? ''}
          after={body}
        />
      )}
    </VStack>
  )
}
