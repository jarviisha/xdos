import { createBrowserRouter, RouterProvider } from 'react-router-dom'
import { LinkProvider } from '@astryxdesign/core/Link'
import { ConsoleGate } from './app/console'
import { ThemeProvider } from './app/theme'
import { RouterLink } from './app/RouterLink'
import { Shell } from './app/Shell'
import { AccountsPage } from './pages/Accounts'
import { ActivityPage } from './pages/Activity'
import { AuditPage } from './pages/Audit'
import { LoginPage } from './pages/Login'
import { MapPage } from './pages/Map'
import { OverviewPage } from './pages/Overview'
import { RulesPage } from './pages/Rules'
import { SetupPage } from './pages/Setup'
import { SourcePage } from './pages/Source'

// The bundle is served under /console, so the router is told where it starts.
// Without this every route would be one path deeper than the one the edge
// serves, and a reload on any page but the first would land on the api.
const router = createBrowserRouter(
  [
    { path: '/login', element: <LoginPage /> },
    { path: '/setup', element: <SetupPage /> },
    {
      path: '/',
      element: <ConsoleGate />,
      children: [
        {
          element: <Shell />,
          children: [
            { index: true, element: <OverviewPage /> },
            { path: 'source', element: <SourcePage /> },
            { path: 'map', element: <MapPage /> },
            { path: 'activity', element: <ActivityPage /> },
            { path: 'rules', element: <RulesPage /> },
            { path: 'accounts', element: <AccountsPage /> },
            { path: 'audit', element: <AuditPage /> },
          ],
        },
      ],
    },
  ],
  { basename: '/console' },
)

export default function App() {
  return (
    <ThemeProvider>
      <LinkProvider component={RouterLink}>
        <RouterProvider router={router} />
      </LinkProvider>
    </ThemeProvider>
  )
}
