# Where sign-in credentials live

`ARCHITECTURE.vn.md` §5.4 and §5.5 describe the session cookie and the short-lived query
token, and §3.6 lists the storage schema. Neither says where accounts and passwords are
kept, so `POST /api/login` had nothing to check against. This records the decision that
filled that gap, so it is not reopened by accident.

## Decision

Accounts live in Postgres, in `auth.users`, created by `internal/db/schema.sql` alongside
`raw`. Passwords are stored as PBKDF2-HMAC-SHA256 verifiers. Provisioning is a subcommand
of the same binary: `xdos user add | list | rm`.

| Choice | Value | Why |
|---|---|---|
| Hash | PBKDF2-HMAC-SHA256, 600k iterations, 16-byte salt, 32-byte key | `crypto/pbkdf2` is in the standard library, so this adds no dependency. The threat is a stolen table: backups leave the machine, and the iteration count is the whole defence once they have. |
| Stored format | `pbkdf2_sha256$<iterations>$<salt>$<key>` | The cost travels with the hash, so raising it later does not invalidate what is already stored. |
| Session lifetime | 12 hours | The cookie is the long-lived half of the pair; the query token it is exchanged for lives 15 minutes. |
| Password entry | Generated and printed once, or piped in with `--stdin` | A password in an argument is in the process list and in shell history. Reading one from a terminal without echo would need a dependency the project does not carry. |
| Role | `role` on the account, `admin` or `reader`, refused otherwise (2026-09-25). Independent of the scope: an account may see every unit and administer nothing, or administer and see one unit. The console and the assistant's settings open to `admin`; the cockpit to both. Existing accounts were given `admin` where their scope was `*`, once, when the column arrived. | Until then the scope `*` had been the administrator test, which gave anyone who was to see the whole company the deployment's sources, secrets and accounts with it. |
| Scope | `branch_scope` on the account, refused when empty, when an entry is padded or blank, or when `*` is mixed into a list | An account with no scope is refused by the query hook on every request. The other three read as one thing and filter as another — `BM, NL` filters on `" NL"` and matches nothing, `*,BM` filters to BM — and nothing reports it. Rejecting them at creation keeps the failure where somebody can still fix it. |

## Rejected

**`tenants/<name>/users.csv`, loaded at startup.** Closer to the principle that deployments
differ only in configuration data, and it needs no table. Rejected because password
verifiers would then live in git, and adding a person or rotating a password would be a
commit and a deploy rather than one command.

## Consequences worth knowing

- **Sessions are signed, not stored**, so nothing here can be told to forget one. What
  ends a session before its expiry is what every request reads back from the account's
  row: a removed account is refused on the next request (2026-09-24), and so is a
  cookie issued before the account's `updated_at` (2026-09-25) — which every write of
  the account moves, because every write sets a password. The cookie carries its issue
  time for that comparison; cookies from before it carried one are refused once, and
  everyone signs in again after that release. Ending every session at once still means
  changing `XDOS_SESSION_KEY`.
- **Checking a password costs about a second of cpu**, on an endpoint no credential guards.
  Sign-ins therefore run a few at a time and the rest wait briefly, because the same
  machine runs the database.
- **`POST /api/logout` exists**, which §5.4 does not list. The cookie is `HttpOnly`, so
  script cannot clear it and the server has to.
- Nothing is granted on the `auth` schema: only the api service reads it.
