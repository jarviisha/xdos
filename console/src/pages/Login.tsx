import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { Banner } from '@astryxdesign/core/Banner'
import { Button } from '@astryxdesign/core/Button'
import { Center } from '@astryxdesign/core/Center'
import { VStack } from '@astryxdesign/core/Stack'
import { Heading, Text } from '@astryxdesign/core/Text'
import { TextInput } from '@astryxdesign/core/TextInput'
import { AuthError, BusyError, login, rememberedUser } from '../api/session'
import { S } from '../lib/strings'

// The console's own sign-in. It posts to the same endpoint the dashboard
// does and ends with the same cookie: one origin, one session, and an
// operator who is already signed in on the dashboard never sees this page.
export function LoginPage() {
  const navigate = useNavigate()
  const [user, setUser] = useState(rememberedUser() ?? '')
  const [password, setPassword] = useState('')
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  const submit = async () => {
    if (busy) return
    setBusy(true)
    setError(null)
    try {
      await login(user, password)
      setPassword('')
      navigate('/', { replace: true })
    } catch (e) {
      if (e instanceof AuthError) setError(S.login.wrong)
      else if (e instanceof BusyError) setError(S.login.busy)
      else setError(S.login.failed)
    } finally {
      setBusy(false)
    }
  }

  return (
    <Center axis="both" padding={8}>
      <VStack gap={4} hAlign="stretch" maxWidth={360} width="100%">
        <VStack gap={1}>
          <Heading level={1}>{S.login.title}</Heading>
          <Text type="body" color="secondary">
            {S.login.subtitle}
          </Text>
        </VStack>
        {error && <Banner status="error" title={error} container="card" />}
        <TextInput
          label={S.login.user}
          value={user}
          onChange={setUser}
          autoComplete="username"
          size="lg"
          hasAutoFocus
          onEnter={() => void submit()}
        />
        <TextInput
          label={S.login.password}
          value={password}
          onChange={setPassword}
          type="password"
          autoComplete="current-password"
          size="lg"
          onEnter={() => void submit()}
        />
        <Button label={S.login.submit} variant="primary" size="lg" isLoading={busy} onClick={() => void submit()} />
      </VStack>
    </Center>
  )
}
