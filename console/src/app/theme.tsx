import type { ReactNode } from 'react'
import { Theme } from '@astryxdesign/core/theme'
import { ledgerTheme } from '../theme/ledger'

// The console follows the browser's light or dark setting and offers no
// switch of its own: it is a tool somebody opens to answer a question, not a
// place they spend the day arranging.
export function ThemeProvider({ children }: { children: ReactNode }) {
  return (
    <Theme theme={ledgerTheme} mode="system">
      {children}
    </Theme>
  )
}
