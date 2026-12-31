import type { ReactNode } from 'react'
import { HStack, StackItem, VStack } from '@astryxdesign/core/Stack'
import { Heading, Text } from '@astryxdesign/core/Text'

interface Props {
  title: string
  // One line saying what the page is for. The console is opened by somebody
  // answering a question, often months apart, and the title alone assumes
  // they remember which page answers which.
  subtitle?: string
  // What the page offers to do with itself — reload it, add to it. At the end
  // of the title's own row, so the buttons sit in one place from page to page
  // however long the title is, and wrap under it rather than squeezing it.
  actions?: ReactNode
}

// The first heading on every page, and its actions on the same line. AppShell
// owns the landmarks and draws no heading of its own, so this is the page's
// h1.
export function PageHeader({ title, subtitle, actions }: Props) {
  return (
    <HStack gap={4} vAlign="center" wrap="wrap">
      <StackItem size="fill">
        <VStack gap={1}>
          <Heading level={1}>{title}</Heading>
          {subtitle && (
            <Text type="supporting" color="secondary">
              {subtitle}
            </Text>
          )}
        </VStack>
      </StackItem>
      {actions}
    </HStack>
  )
}
