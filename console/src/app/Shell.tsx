import { Outlet, useLocation, useNavigate } from 'react-router-dom'
import { AppShell } from '@astryxdesign/core/AppShell'
import { Banner } from '@astryxdesign/core/Banner'
import { Button } from '@astryxdesign/core/Button'
import { Center } from '@astryxdesign/core/Center'
import { Icon } from '@astryxdesign/core/Icon'
import { NavIcon } from '@astryxdesign/core/NavIcon'
import { SideNav, SideNavHeading, SideNavItem, SideNavSection } from '@astryxdesign/core/SideNav'
import { VStack } from '@astryxdesign/core/Stack'
import { Text } from '@astryxdesign/core/Text'
import { ArrowRightStartOnRectangleIcon, CodeBracketIcon, ListBulletIcon, ServerStackIcon, ShieldCheckIcon, SparklesIcon, Squares2X2Icon, TableCellsIcon, UsersIcon, WrenchScrewdriverIcon } from '@heroicons/react/24/outline'
import { CodeBracketIcon as CodeBracketSolid, ListBulletIcon as ListBulletSolid, ServerStackIcon as ServerStackSolid, ShieldCheckIcon as ShieldCheckSolid, SparklesIcon as SparklesSolid, Squares2X2Icon as SquaresSolid, TableCellsIcon as TableCellsSolid, UsersIcon as UsersSolid } from '@heroicons/react/24/solid'
import { useConsole } from './console'
import { S } from '../lib/strings'

const NAV = [
  { to: '/', label: S.nav.overview, icon: ServerStackIcon, selected: ServerStackSolid, section: S.nav.collection },
  { to: '/source', label: S.config.title, icon: CodeBracketIcon, selected: CodeBracketSolid, section: S.nav.collection },
  { to: '/map', label: S.map.title, icon: Squares2X2Icon, selected: SquaresSolid, section: S.nav.collection },
  { to: '/activity', label: S.nav.activity, icon: ListBulletIcon, selected: ListBulletSolid, section: S.nav.collection },
  { to: '/rules', label: S.rules.title, icon: TableCellsIcon, selected: TableCellsSolid, section: S.nav.collection },
  { to: '/accounts', label: S.nav.accounts, icon: UsersIcon, selected: UsersSolid, section: S.nav.system },
  { to: '/audit', label: S.nav.audit, icon: ShieldCheckIcon, selected: ShieldCheckSolid, section: S.nav.system },
  // The assistant is configured in the dashboard, which is a different
  // bundle at a different path. A full url rather than a path, so the link
  // leaves this app instead of being routed inside it.
  { to: assistantSettings(), label: S.nav.assistant, icon: SparklesIcon, selected: SparklesSolid, section: S.nav.system },
]

const SECTIONS = [S.nav.collection, S.nav.system]

// Where the dashboard keeps the assistant's settings. Built from the origin
// this page was served from, so it is the same deployment and not a guess.
function assistantSettings(): string {
  return `${window.location.origin}/admin/assistant`
}

// The frame around every page behind the gate. The console names the
// deployment it is looking at in its own header, because an operator with two
// of them open has no other way to tell the tabs apart.
export function Shell() {
  const { overview, user, signOut } = useConsole()
  const location = useLocation()
  const navigate = useNavigate()

  const stale = overview.contract !== __CONSOLE_CONTRACT__

  return (
    <AppShell
      height="fill"
      contentPadding={0}
      banner={stale ? <Banner status="warning" title={S.stale.title} description={S.stale.description} container="section" collapsible={false} endContent={<Button label={S.reload} size="sm" onClick={() => window.location.reload()} />} /> : undefined}
      sideNav={
        <SideNav
          header={
            <SideNavHeading
              heading={S.title}
              subheading={overview.source.name === overview.tenant ? overview.tenant : `${overview.tenant} · ${overview.source.name}`}
              headingHref="/"
              icon={<NavIcon icon={<Icon icon={WrenchScrewdriverIcon} size="sm" />} />}
            />
          }
          footer={
            <VStack gap={2} padding={2}>
              {user && (
                <Text type="supporting" color="secondary">
                  {user}
                </Text>
              )}
              <Button
                label={S.signOut}
                variant="ghost"
                size="sm"
                width="100%"
                icon={<Icon icon={ArrowRightStartOnRectangleIcon} size="sm" />}
                onClick={() => {
                  signOut()
                  navigate('/login', { replace: true })
                }}
              />
            </VStack>
          }>
          {SECTIONS.map((section) => (
            <SideNavSection key={section} title={section}>
              {NAV.filter((item) => item.section === section).map((item) => (
                <SideNavItem
                  key={item.to}
                  label={item.label}
                  href={item.to}
                  icon={item.icon}
                  selectedIcon={item.selected}
                  isSelected={item.to === '/' ? location.pathname === '/' : location.pathname.startsWith(item.to)}
                />
              ))}
            </SideNavSection>
          ))}
        </SideNav>
      }>
      <Center axis="horizontal">
        <VStack gap={0} paddingInline={6} paddingBlock={5} maxWidth={1280} width="100%">
          <Outlet />
        </VStack>
      </Center>
    </AppShell>
  )
}
