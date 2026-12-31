import { Badge } from '@astryxdesign/core/Badge'
import { Button } from '@astryxdesign/core/Button'
import { Card } from '@astryxdesign/core/Card'
import { HStack, StackItem, VStack } from '@astryxdesign/core/Stack'
import { Heading, Text } from '@astryxdesign/core/Text'
import type { BuildState, Entity } from '../api/console'
import { fmtAgo, fmtWhen } from '../lib/format'
import { S } from '../lib/strings'

interface Props {
  entities: Entity[]
  state?: BuildState
  // Whether a failure reaches anybody who is not looking at this page.
  alerts?: boolean
  onBuild: () => void
  building: boolean
}

type Tone = 'success' | 'warning' | 'error' | 'neutral'

// Whether the figures on the dashboard are what this deployment currently
// holds. Two halves, because a number is only as new as the older of them:
// what was collected, and whether a build has read it since.
//
// The line that earns this card is the last one. A rule saved at noon changes
// nothing until a build reads it, and before this the only way to know
// whether that had happened was to ask whoever runs cron.
export function Health({ entities, state, alerts, onBuild, building }: Props) {
  const collected = entities
    .map((e) => e.last?.startedAt ?? e.lastRunAt)
    .filter((at): at is string => !!at)
    .sort()
    .at(-1)
  const failed = entities.filter((e) => e.last?.status === 'error').length

  const built = state?.lastOkAt ?? null
  const { rules: staleRules, config: staleConfig } = staleness(state)
  const stale = [staleRules, staleConfig].filter(Boolean)
  const staleWhat = [staleRules ? S.health.staleRules : '', staleConfig ? S.health.staleConfig : ''].filter(Boolean)

  const pending = state?.pending
  const running = state?.last && !state.last.finishedAt
  const buildFailed = state?.last?.status === 'error'

  let buildTone: Tone = 'success'
  let buildSays = `${S.health.buildAt} ${fmtWhen(built)} · ${fmtAgo(built)}`
  if (!state) {
    buildTone = 'neutral'
    buildSays = S.health.unknown
  } else if (!state.last && !built) {
    // Not a fault, and not red: a deployment that has been serving figures
    // for months has built many times, and this log starts at the first one
    // it records. What is true is that this page cannot say when.
    buildTone = 'neutral'
    buildSays = S.health.buildNever
  } else if (running) {
    buildTone = 'neutral'
    buildSays = S.health.buildRunning
  } else if (buildFailed) {
    buildTone = 'error'
    buildSays = `${S.health.buildFailed}${built ? ` (${fmtWhen(built)})` : ''}`
  }

  return (
    <Card padding={5}>
      <VStack gap={4}>
        <HStack gap={4} vAlign="center" wrap="wrap">
          <StackItem size="fill">
            <Heading level={2}>{S.health.title}</Heading>
          </StackItem>
          {pending && <Badge variant="info" label={`${S.build.waiting} #${pending.id}`} />}
          <Button label={S.build.ask} variant="secondary" isLoading={building} isDisabled={!!pending} onClick={onBuild} />
        </HStack>

        <Line
          tone={failed > 0 ? 'warning' : collected ? 'success' : 'error'}
          label={S.health.collection}
          says={
            collected
              ? `${S.health.collectedAt} ${fmtWhen(collected)} · ${fmtAgo(collected)}` +
                (failed > 0 ? ` · ${failed} ${S.health.collectFailed}` : '')
              : S.health.collectedNever
          }
        />
        <Line tone={buildTone} label={S.health.build} says={buildSays} />
        {stale.length > 0 && buildTone !== 'neutral' && (
          <Line tone="warning" label={staleWhat.join(', ')} says={S.health.stale} />
        )}
        {stale.length === 0 && buildTone === 'success' && !pending && (
          <Line tone="success" label="" says={S.health.ok} />
        )}
        {pending && <Line tone="warning" label="" says={S.health.buildWaiting} />}
        {/* Said once, plainly: a deployment nobody is told about is one
            where a failed run waits for somebody to open this page. */}
        <Text type="supporting" color="secondary">
          {alerts ? S.health.alertsOn : S.health.alertsOff}
        </Text>
      </VStack>
    </Card>
  )
}

// Whether what is saved is what the last good build read. By version when
// the build recorded its inputs: a rule saved while a build ran is older than
// the build's end and was still not read by it, so the times alone would call
// it current. A build that recorded nothing is compared by time, as before.
function staleness(state?: BuildState): { rules: boolean; config: boolean } {
  if (!state) return { rules: false, config: false }
  const from = state.lastOkFrom
  if (from) {
    const saved = state.saved
    const rules = Object.entries(saved.ruleVersions).some(([name, version]) => from.ruleVersions[name] !== version)
    return { rules, config: saved.configVersion !== from.configVersion }
  }
  const built = state.lastOkAt
  return {
    rules: !!state.rulesSavedAt && (!built || state.rulesSavedAt > built),
    config: !!state.configSavedAt && (!built || state.configSavedAt > built),
  }
}

function Line({ tone, label, says }: { tone: Tone; label: string; says: string }) {
  return (
    <HStack gap={3} vAlign="center" wrap="wrap">
      <Badge variant={tone} label={label || says} />
      {label !== '' && (
        <Text type="body" color="secondary">
          {says}
        </Text>
      )}
    </HStack>
  )
}
