import { useMemo, useState, type RefObject } from 'react'
import { Badge } from '@astryxdesign/core/Badge'
import { Button } from '@astryxdesign/core/Button'
import { Card } from '@astryxdesign/core/Card'
import { Code } from '@astryxdesign/core/Code'
import { HStack, StackItem, VStack } from '@astryxdesign/core/Stack'
import { Heading, Text } from '@astryxdesign/core/Text'
import { TextArea } from '@astryxdesign/core/TextArea'
import { TextInput } from '@astryxdesign/core/TextInput'
import { changedParts, countChanges, diffLines, type DiffLine } from '../../lib/diff'
import { S } from '../../lib/strings'

// The configuration as text, and beside it the only question an operator has
// before saving: what is different from what the deployment is running on now.
export function ConfigEditor({
  body,
  onBody,
  running,
  note,
  onNote,
  dirty,
  canSave,
  adopting,
  busy,
  onCheck,
  onSave,
  onReset,
  problem,
  problemLine,
  onGoToLine,
  textarea,
}: {
  body: string
  onBody: (body: string) => void
  running: string
  note: string
  onNote: (note: string) => void
  dirty: boolean
  canSave: boolean
  adopting: boolean
  busy: 'check' | 'save' | null
  onCheck: () => void
  onSave: () => void
  onReset: () => void
  // What is wrong with the text, if anything: the box is marked so that
  // the error is on the field and not only in a banner above the tabs, and
  // the line it names, when it names one, is a button away.
  problem: string
  problemLine?: number
  onGoToLine: (line: number) => void
  textarea: RefObject<HTMLTextAreaElement | null>
}) {
  return (
    <VStack gap={5}>
      <Card padding={5}>
        <VStack gap={4}>
          <HStack gap={3} vAlign="center" wrap="wrap">
            <StackItem size="fill">
              <Heading level={2}>{S.config.editor}</Heading>
            </StackItem>
            {dirty && <Badge variant="warning" label={S.config.editing} />}
            <Text type="supporting" color="secondary">
              {body.split('\n').length} {S.config.size}
            </Text>
          </HStack>
          <TextArea
            ref={textarea}
            label={S.config.editor}
            isLabelHidden
            description={S.config.editorHint}
            value={body}
            onChange={onBody}
            rows={26}
            width="100%"
            status={problem ? { type: 'error', message: S.config.problemBlocksSave } : undefined}
            statusVariant="detached"
          />
          <HStack gap={3} vAlign="end" wrap="wrap">
            <TextInput label={S.config.note} value={note} onChange={onNote} placeholder={S.config.notePlaceholder} width={320} />
            <StackItem size="fill" />
            {problemLine !== undefined && <Button label={`${S.config.goToLine} ${problemLine}`} variant="ghost" onClick={() => onGoToLine(problemLine)} />}
            {dirty && <Button label={S.config.reset} variant="ghost" onClick={onReset} />}
            <Button label={S.config.check} variant="secondary" isLoading={busy === 'check'} onClick={onCheck} />
            <Button
              label={adopting ? S.config.adopt : S.config.save}
              variant="primary"
              isDisabled={!canSave}
              isLoading={busy === 'save'}
              onClick={onSave}
            />
          </HStack>
        </VStack>
      </Card>

      <ChangesCard before={running} after={body} />
    </VStack>
  )
}

// What a save would change. Shown as the parts that differ with a couple of
// lines around them: a configuration is a few hundred lines and the change is
// usually three.
export function ChangesCard({ before, after, title }: { before: string; after: string; title?: string }) {
  const [open, setOpen] = useState(true)
  const lines = useMemo(() => diffLines(before, after), [before, after])
  const counted = useMemo(() => countChanges(lines), [lines])
  const parts = useMemo(() => changedParts(lines), [lines])

  return (
    <Card padding={5}>
      <VStack gap={4}>
        <HStack gap={3} vAlign="center" wrap="wrap">
          <StackItem size="fill">
            <Heading level={2}>{title ?? S.config.changes}</Heading>
          </StackItem>
          {counted.added > 0 && <Badge variant="success" label={`+${counted.added} ${S.config.added}`} />}
          {counted.removed > 0 && <Badge variant="error" label={`−${counted.removed} ${S.config.removed}`} />}
          {parts.length > 0 && <Button label={open ? S.config.hide : S.config.view} size="sm" variant="ghost" onClick={() => setOpen(!open)} />}
        </HStack>
        {parts.length === 0 ? (
          <Text type="body" color="secondary">
            {S.config.noChanges}
          </Text>
        ) : (
          open && (
            <VStack gap={3}>
              {parts.map((part, i) => (
                <pre key={i} style={{ margin: 0, overflowX: 'auto' }}>
                  <Code>{part.map(spell).join('\n')}</Code>
                </pre>
              ))}
            </VStack>
          )
        )}
      </VStack>
    </Card>
  )
}

// A diff line as a diff has always been written, so that it can be copied out
// of the page and read anywhere else.
function spell(line: DiffLine): string {
  const mark = line.kind === 'add' ? '+' : line.kind === 'remove' ? '-' : ' '
  const number = String(line.after ?? line.before ?? '').padStart(4, ' ')
  return `${mark} ${number}  ${line.text}`
}
