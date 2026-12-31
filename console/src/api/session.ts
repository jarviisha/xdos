// The session is the same cookie the dashboard uses: one origin, one sign-in,
// and script never holds the credential. The console asks for no query token —
// it reads storage through the api and never talks to the semantic layer.

export class AuthError extends Error {
  constructor(message = 'no session') {
    super(message)
    this.name = 'AuthError'
  }
}

// The account signed in is not an administrator. Told apart from AuthError
// because signing in again will not help: somebody has to widen the scope.
export class ForbiddenError extends Error {
  constructor(message = 'not an administrator') {
    super(message)
    this.name = 'ForbiddenError'
  }
}

export class BusyError extends Error {
  constructor() {
    super('busy')
    this.name = 'BusyError'
  }
}

const USER_KEY = 'xdos.console.user'

export async function login(user: string, password: string): Promise<void> {
  const res = await fetch('/api/login', {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ user, password }),
  })
  if (res.status === 401) throw new AuthError('wrong credentials')
  // Checking a password is deliberately expensive and only a few run at once.
  // This is not a failed sign-in; the caller retries.
  if (res.status === 429) throw new BusyError()
  if (!res.ok) throw new Error(`login failed: ${res.status}`)
  try {
    localStorage.setItem(USER_KEY, user)
  } catch {
    /* storage unavailable: the header shows no name */
  }
}

export async function logout(): Promise<void> {
  try {
    localStorage.removeItem(USER_KEY)
  } catch {
    /* nothing to clear */
  }
  await fetch('/api/logout', { method: 'POST' })
}

export function rememberedUser(): string | null {
  try {
    return localStorage.getItem(USER_KEY)
  } catch {
    return null
  }
}

// Every console response goes through here, so the two answers that are not
// data — no session, wrong scope — are told apart once.
export async function consoleFetch(path: string, init?: RequestInit): Promise<Response> {
  const res = await fetch(path, init)
  if (res.status === 401) throw new AuthError()
  if (res.status === 403) throw new ForbiddenError()
  return res
}
