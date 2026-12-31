import { Badge } from '@astryxdesign/core/Badge'
import { Button } from '@astryxdesign/core/Button'
import { Card } from '@astryxdesign/core/Card'
import { HStack, StackItem, VStack } from '@astryxdesign/core/Stack'
import { Heading, Text } from '@astryxdesign/core/Text'
import type { DeclaredEntity, Vocabulary } from '../../../api/console'
import { S } from '../../../lib/strings'
import { stagingOf } from './vocabulary'

// The contract's entities as a list to declare from: what the cockpit
// reads, which of them a source must provide, and which this configuration
// already produces. The answer to "what do I have to bring over" before
// anything is typed.
export function EntityPicker({
  entities,
  vocabulary,
  onPick,
  onCancel,
}: {
  entities: DeclaredEntity[]
  vocabulary: Vocabulary
  onPick: (name: string) => void
  onCancel: () => void
}) {
  const T = S.forms.picker
  const producing = new Map<string, string[]>()
  for (const e of entities) {
    const target = stagingOf(e.name, e.staging)
    producing.set(target, [...(producing.get(target) ?? []), e.name])
  }
  const mandatory = new Set<string>()
  const alternativesOf = new Map<string, string[]>()
  for (const req of vocabulary.mandatory) {
    for (const alt of req.alternatives) {
      for (const name of alt.entities) mandatory.add(name)
      if (req.alternatives.length > 1) {
        for (const name of alt.entities) {
          alternativesOf.set(name, req.alternatives.filter((a) => a !== alt).map((a) => a.entities.join(' + ') + (a.derives ? ` (derives: ${a.derives})` : '')))
        }
      }
    }
  }

  return (
    <Card padding={5}>
      <VStack gap={4}>
        <HStack gap={3} vAlign="center" wrap="wrap">
          <StackItem size="fill">
            <Heading level={2}>{T.title}</Heading>
          </StackItem>
          <Button label={S.forms.cancel} variant="ghost" onClick={onCancel} />
        </HStack>
        <Text type="supporting" color="secondary">
          {T.hint}
        </Text>
        <VStack gap={2}>
          {vocabulary.entities.map((c) => {
            const by = producing.get(c.name) ?? []
            return (
              <HStack key={c.name} gap={3} vAlign="center" wrap="wrap">
                <Text type="body" weight="semibold">
                  {c.name}
                </Text>
                {mandatory.has(c.name) && <Badge variant="warning" label={T.mandatory} />}
                {by.length > 0 ? <Badge variant="success" label={`${T.declared} ${T.declaredAs} ${by.join(', ')}`} /> : <Badge variant="neutral" label={T.missing} />}
                <Text type="supporting" color="secondary">
                  {c.columns.length} {T.columns}
                  {alternativesOf.has(c.name) ? ` · ${T.alternatives} ${alternativesOf.get(c.name)?.join(' / ')}` : ''}
                </Text>
                <StackItem size="fill" />
                <Button label={T.declare} size="sm" variant="secondary" onClick={() => onPick(c.name)} />
              </HStack>
            )
          })}
        </VStack>
      </VStack>
    </Card>
  )
}
