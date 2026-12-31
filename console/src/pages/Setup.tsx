import { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { Banner } from '@astryxdesign/core/Banner'
import { Button } from '@astryxdesign/core/Button'
import { Center } from '@astryxdesign/core/Center'
import { Code } from '@astryxdesign/core/Code'
import { HStack, VStack } from '@astryxdesign/core/Stack'
import { Heading, Text } from '@astryxdesign/core/Text'
import { TextInput } from '@astryxdesign/core/TextInput'
import { claimDeployment, type Claimed } from '../api/console'
import { login } from '../api/session'
import { S } from '../lib/strings'

// The first screen of a deployment nobody has claimed: no account exists, so
// there is nothing to sign in with, and this is what replaces a shell on the
// host. What guards it is the token printed in the deployment's own log —
// whoever can read that is whoever installed it.
export function SetupPage() {
  const navigate = useNavigate()
  const [token, setToken] = useState('')
  const [user, setUser] = useState('')
  const [password, setPassword] = useState('')
  const [claimed, setClaimed] = useState<Claimed | null>(null)
  const [error, setError] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)

  const submit = async () => {
    if (busy) return
    setBusy(true)
    setError(null)
    try {
      const made = await claimDeployment(token.trim(), user.trim(), password)
      setClaimed(made)
      // A generated password is shown once and nowhere else, so the account
      // is not signed in from under the person reading it.
      if (!made.password) {
        await login(user.trim(), password)
        navigate('/', { replace: true })
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : S.setup.failed)
    } finally {
      setBusy(false)
    }
  }

  if (claimed?.password) {
    return (
      <Center axis="both" padding={8}>
        <VStack gap={4} maxWidth={520} hAlign="stretch">
          <Heading level={1}>{S.setup.made}</Heading>
          <Banner status="warning" title={S.setup.madePassword} description={claimed.password} container="card" collapsible={false} />
          <Text type="body" color="secondary">
            {S.setup.next}
          </Text>
          <Button label={S.setup.signIn} variant="primary" onClick={() => navigate('/login', { replace: true })} />
        </VStack>
      </Center>
    )
  }

  return (
    <Center axis="both" padding={8}>
      <VStack gap={4} maxWidth={520} hAlign="stretch">
        <Heading level={1}>{S.setup.title}</Heading>
        <Text type="body" color="secondary">
          {S.setup.subtitle}
        </Text>

        {error && <Banner status="error" title={error} container="card" collapsible={false} />}

        <TextInput label={S.setup.token} value={token} onChange={setToken} width="100%" />
        <HStack gap={2} vAlign="center" wrap="wrap">
          <Text type="supporting" color="secondary">
            {S.setup.tokenHint}
          </Text>
        </HStack>

        <TextInput label={S.setup.user} value={user} onChange={setUser} autoComplete="username" width="100%" />
        <TextInput
          label={S.setup.password}
          description={S.setup.passwordHint}
          value={password}
          onChange={setPassword}
          type="password"
          autoComplete="new-password"
          width="100%"
        />

        <Button
          label={S.setup.submit}
          variant="primary"
          isDisabled={token.trim() === '' || user.trim() === ''}
          isLoading={busy}
          onClick={() => void submit()}
        />

        <Text type="supporting" color="secondary">
          <Code>docker compose logs xdos</Code>
        </Text>
      </VStack>
    </Center>
  )
}
