import { createContext, useCallback, useContext, useEffect, useState } from 'react'
import { Navigate, Outlet } from 'react-router-dom'
import { Banner } from '@astryxdesign/core/Banner'
import { Button } from '@astryxdesign/core/Button'
import { Center } from '@astryxdesign/core/Center'
import { Spinner } from '@astryxdesign/core/Spinner'
import { VStack } from '@astryxdesign/core/Stack'
import { fetchOverview, needsAdministrator, type Overview } from '../api/console'
import { AuthError, ForbiddenError, logout, rememberedUser } from '../api/session'
import { S } from '../lib/strings'

interface ConsoleValue {
  overview: Overview
  user: string | null
  reload: () => void
  signOut: () => void
}

const ConsoleContext = createContext<ConsoleValue | null>(null)

export function useConsole(): ConsoleValue {
  const value = useContext(ConsoleContext)
  if (!value) throw new Error('useConsole outside the console gate')
  return value
}

// Reading the overview answers both questions the console has to ask — is
// there a session, and does it see every unit — so there is no separate check
// to fall out of step with what the api actually allows. Every page behind the
// gate has the answer already loaded.
type Phase = 'checking' | 'login' | 'setup' | 'forbidden' | 'unreachable' | 'ready'

export function ConsoleGate() {
  const [phase, setPhase] = useState<Phase>('checking')
  const [overview, setOverview] = useState<Overview | null>(null)
  const [error, setError] = useState<string | null>(null)

  const load = useCallback(async () => {
    try {
      setOverview(await fetchOverview())
      setError(null)
      setPhase('ready')
    } catch (e) {
      // No session may mean no account exists yet: a deployment nobody has
      // claimed has nothing to sign in with, and sending somebody to a
      // sign-in page they cannot satisfy is how an installation stalls.
      if (e instanceof AuthError) setPhase((await needsAdministrator().catch(() => false)) ? 'setup' : 'login')
      else if (e instanceof ForbiddenError) setPhase('forbidden')
      else {
        setError(e instanceof Error ? e.message : String(e))
        setPhase('unreachable')
      }
    }
  }, [])

  useEffect(() => {
    void load()
  }, [load])

  const signOut = useCallback(() => {
    void logout().then(() => setPhase('login'))
  }, [])

  if (phase === 'checking') {
    return (
      <Center axis="both" padding={10}>
        <Spinner />
      </Center>
    )
  }

  if (phase === 'setup') return <Navigate to="/setup" replace />

  if (phase === 'login') return <Navigate to="/login" replace />

  if (phase === 'forbidden') {
    return (
      <Center axis="both" padding={8}>
        <VStack gap={4} maxWidth={480} hAlign="stretch">
          <Banner status="warning" title={S.forbidden.title} description={S.forbidden.description} container="card" />
          <Button label={S.signOut} variant="secondary" onClick={signOut} />
        </VStack>
      </Center>
    )
  }

  if (phase === 'unreachable' || !overview) {
    return (
      <Center axis="both" padding={8}>
        <VStack gap={4} maxWidth={480} hAlign="stretch">
          <Banner status="error" title={error ?? 'unreachable'} container="card" />
          <Button label={S.reload} variant="secondary" onClick={() => void load()} />
        </VStack>
      </Center>
    )
  }

  return (
    <ConsoleContext.Provider value={{ overview, user: rememberedUser(), reload: () => void load(), signOut }}>
      <Outlet />
    </ConsoleContext.Provider>
  )
}
