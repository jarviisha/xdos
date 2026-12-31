// What the console reads about collection, and the one thing it writes: a
// request for a run. Every shape here mirrors the api's own, field for field.
import { consoleFetch } from './session'

export interface EnvRef {
  name: string
  set: boolean
  // Where the value comes from: kept by this deployment, or read from the
  // environment it runs in. Empty for a name nothing answers.
  from?: 'stored' | 'env' | ''
}

// One configured value as the file writes it. `literal` marks a field a
// secret can land in that names no ${NAME} to supply one.
export interface Setting {
  name: string
  value?: string
  literal?: boolean
}

export interface Connection {
  baseUrl?: string
  auth?: string
  authParts?: Setting[]
  headers?: Setting[]
  rateLimit?: string
  timeout?: string
  driver?: string
  dsn?: Setting
}

export interface PageWalk {
  kind: string
  nextPath?: string
  param?: string
  pageParam?: string
  offsetParam?: string
  sizeParam?: string
  size?: number
  firstPage?: number
  totalPath?: string
  totalPagesPath?: string
}

export interface WindowWalk {
  startParam?: string
  endParam?: string
  format?: string
  chunk?: string
  notBefore?: string
}

export interface ChangeWalk {
  param?: string
  format?: string
}

// One column of a generated staging model, as the fields block declares it.
export interface FieldRef {
  column: string
  from?: string
  type?: string
  apply?: string[]
  default?: string
}

export interface DeclaredEntity {
  name: string
  walk: string
  staging?: string
  generated: boolean
  path?: string
  query?: Setting[]
  recordsPath?: string
  sql?: string
  cursorFields?: string[]
  cursorStart?: string[]
  pageSize?: number
  idField?: string[]
  pagination?: PageWalk
  window?: WindowWalk
  incremental?: ChangeWalk
  fields?: FieldRef[]
  // How the entity is written: as the anchor others read from, or as one
  // reading from another through `<<: *name`. A form that rewrites an
  // entity writes it out in full; one that rewrites an anchor changes what
  // every alias of it says.
  anchor?: string
  inherits?: string
}

export interface SourceInfo {
  name: string
  described: boolean
  configPath?: string
  kind?: string
  connection?: Connection
  // The families of facts the ledger is declared fit to stand in for.
  derives?: string[]
  entities: DeclaredEntity[]
  env: EnvRef[]
  problem?: string
}

export interface Run {
  startedAt: string
  finishedAt: string | null
  records: number | null
  status: string
  error?: string
}

export interface NamedRun extends Run {
  entity: string
}

export interface Entity {
  name: string
  declared: boolean
  collected: boolean
  lastCursor?: string
  lastRunAt: string | null
  last: Run | null
}

// How many rows each entity holds, by name. Its own request because it is the
// one the server cannot answer from an index: the page is drawn without it and
// the column fills in when it lands.
export type Counts = Record<string, number>

export interface Overview {
  contract: number
  tenant: string
  source: SourceInfo
  entities: Entity[]
  // Whether a failed run or build reaches anybody who is not looking at this
  // page.
  alerts?: boolean
  // Absent on a deployment whose build log could not be read; the page then
  // says nothing about the figures rather than guessing at them.
  state?: BuildState
}

export interface RunRequest {
  id: number
  entities: string[]
  full: boolean
  requestedBy: string
  requestedAt: string
  claimedAt: string | null
  finishedAt: string | null
  status: string
  error?: string
}

// One build of the transform layer: the step that turns what was collected
// into the tables the dashboard reads. Either somebody asked for it here, or
// the schedule came round and it opened its own row.
export interface Build {
  id: number
  requestedBy?: string
  requestedAt: string | null
  startedAt: string | null
  finishedAt: string | null
  status: string
  error?: string
  note?: string
}

// How current the figures are: the last build and how it ended, one waiting
// if there is one, and when what a build reads was last changed. A rule saved
// after the last build has moved no figure yet, which is the one thing this
// is here to say.
export interface BuildState {
  last: Build | null
  pending: Build | null
  lastOkAt: string | null
  rulesSavedAt: string | null
  configSavedAt: string | null
  // What the last good build was prepared from, by version, and what is
  // saved now. Null for a build that recorded nothing, which is compared by
  // time instead.
  lastOkFrom: BuiltFrom | null
  saved: BuiltFrom
}

// The inputs of one build: the saved configuration it was prepared from (null
// when it ran on the file), the saved rules by name, and the moment it read
// the collected rows as of.
export interface BuiltFrom {
  configVersion: number | null
  ruleVersions: Record<string, number>
  scansAsOf?: string
}

export interface Activity {
  contract: number
  requests: RunRequest[]
  runs: NamedRun[]
  builds: Build[]
}

// The run asked for is already waiting. Not an error to log: the operator
// clicked twice, or somebody else asked first.
export class QueuedError extends Error {
  constructor(message: string) {
    super(message)
    this.name = 'QueuedError'
  }
}

export async function fetchOverview(): Promise<Overview> {
  const res = await consoleFetch('/api/console/overview')
  if (!res.ok) throw new Error(`overview failed: ${res.status}`)
  const body = (await res.json()) as Overview
  // An empty list arrives as null, and every caller here counts and maps.
  return { ...body, entities: body.entities ?? [] }
}

export async function fetchCounts(): Promise<Counts> {
  const res = await consoleFetch('/api/console/counts')
  if (!res.ok) throw new Error(`counts failed: ${res.status}`)
  return (await res.json()) as Counts
}

export async function fetchActivity(): Promise<Activity> {
  const res = await consoleFetch('/api/console/activity')
  if (!res.ok) throw new Error(`activity failed: ${res.status}`)
  const body = (await res.json()) as Activity
  return { ...body, requests: body.requests ?? [], runs: body.runs ?? [], builds: body.builds ?? [] }
}

// Asks for the transform layer to be built again. Like a collection run,
// nothing starts here: the scheduled job picks the row up, because an api
// that could reach the container runtime is a way in for anything that
// reaches the api.
export async function requestBuild(note: string): Promise<Build> {
  const res = await consoleFetch('/api/console/builds', {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ note }),
  })
  if (res.status === 409) {
    const body = (await res.json()) as { error?: string }
    throw new QueuedError(body.error ?? 'already queued')
  }
  if (!res.ok) {
    const body = (await res.json().catch(() => ({}))) as { error?: string }
    throw new Error(body.error ?? `build request failed: ${res.status}`)
  }
  return (await res.json()) as Build
}

// Asks for a run. Nothing starts here: the row is claimed by the scheduled
// job, which is the only thing that walks a source.
export async function requestRun(entities: string[], full: boolean): Promise<RunRequest> {
  const res = await consoleFetch('/api/console/runs', {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ entities, full }),
  })
  if (res.status === 409) {
    const body = (await res.json()) as { error?: string }
    throw new QueuedError(body.error ?? 'already queued')
  }
  if (!res.ok) {
    const body = (await res.json().catch(() => ({}))) as { error?: string }
    throw new Error(body.error ?? `run request failed: ${res.status}`)
  }
  return (await res.json()) as RunRequest
}

// The accounts that can sign in to this deployment. They live in its own
// database and are never copied between deployments, so this list is the
// whole of it.
// What an account may do, apart from what it may see: an administrator
// configures the deployment here, a reader opens the cockpit.
export type Role = 'admin' | 'reader'

export interface Account {
  user: string
  scope: string
  role: Role
  createdAt: string
  updatedAt: string
}

export async function fetchAccounts(): Promise<Account[]> {
  const res = await consoleFetch('/api/console/accounts')
  if (!res.ok) throw new Error(`accounts failed: ${res.status}`)
  return ((await res.json()) ?? []) as Account[]
}

// Writing an account returns the password only when the api generated one:
// that response is the single time it exists in readable form.
export interface WrittenAccount {
  user: string
  scope: string
  password?: string
}

export async function putAccount(user: string, scope: string, role: Role, password?: string): Promise<WrittenAccount> {
  const res = await consoleFetch(`/api/console/accounts/${encodeURIComponent(user)}`, {
    method: 'PUT',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ scope, role, password: password ?? '' }),
  })
  if (!res.ok) {
    const body = (await res.json().catch(() => ({}))) as { error?: string }
    throw new Error(body.error ?? `account write failed: ${res.status}`)
  }
  return (await res.json()) as WrittenAccount
}

export async function removeAccount(user: string): Promise<void> {
  const res = await consoleFetch(`/api/console/accounts/${encodeURIComponent(user)}`, { method: 'DELETE' })
  if (res.status === 204) return
  const body = (await res.json().catch(() => ({}))) as { error?: string }
  throw new Error(body.error ?? `account removal failed: ${res.status}`)
}

// The configuration this deployment collects on. Saved here it outranks the
// file the deployment shipped with; the file is the fallback and the starting
// point.
export interface SourceConfig {
  origin: 'saved' | 'file' | 'code'
  body: string
  filePath: string
  source: SourceInfo
  warnings: string[]
  version?: number
  savedAt?: string
  savedBy?: string
  note?: string
}

export interface ConfigVersion {
  version: number
  savedAt: string
  savedBy: string
  note?: string
  body?: string
}

export interface ConfigCheck {
  ok: boolean
  problem: string
  source: SourceInfo
  warnings: string[]
}

// One declared column read against the records that came back. `absent` is
// the count that means the mapping is wrong: the path is not in the record at
// all, which downstream is a column of nulls and no error anywhere.
export interface FieldProbe {
  column: string
  from?: string
  present: number
  null: number
  absent: number
  sample?: string
  constant?: boolean
}

// One path the records carry, and whether anything reads it.
export interface PayloadKey {
  path: string
  count: number
  kind: string
  mapped: boolean
  sample?: string
}

export interface DryRun {
  ok: boolean
  entity: string
  error?: string
  records?: number
  more?: boolean
  took?: string
  showing?: number
  payloads?: { externalId: string; payload: unknown }[]
  probed?: number
  fields?: FieldProbe[]
  keys?: PayloadKey[]
}

export interface SecretRef {
  name: string
  stored: boolean
  inEnv: boolean
  wanted: boolean
  // Whether the stored value is encrypted. False on a deployment with no key
  // of its own, where a backup of the database carries the credential.
  sealed?: boolean
  // Whether it is sealed with the key this deployment seals with now, and
  // whether any configured key opens it at all. A value nothing opens stops
  // the next collection run.
  current?: boolean
  readable?: boolean
  updatedAt?: string
  updatedBy?: string
}

export async function fetchSourceConfig(): Promise<SourceConfig> {
  const res = await consoleFetch('/api/console/source')
  if (!res.ok) throw new Error(`source configuration failed: ${res.status}`)
  const body = (await res.json()) as SourceConfig
  return { ...body, warnings: body.warnings ?? [] }
}

export async function checkSourceConfig(body: string): Promise<ConfigCheck> {
  const res = await consoleFetch('/api/console/source/check', {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ body }),
  })
  if (!res.ok) throw new Error(`check failed: ${res.status}`)
  const checked = (await res.json()) as ConfigCheck
  return { ...checked, warnings: checked.warnings ?? [] }
}

// A save refused because somebody else saved first. `version` is the one
// that is current now, for the page to load before the operator decides again.
export class ConfigConflict extends Error {
  readonly version: number
  constructor(message: string, version: number) {
    super(message)
    this.version = version
  }
}

// baseVersion is the version the page loaded and edited, 0 when it loaded
// the deployment's file. The api refuses a save whose base is no longer the
// newest version, so two administrators editing the same version meet on the
// page rather than in the history.
// One form's change to a configuration's text. Exactly one field is set.
// The api edits the nodes the form owns and leaves every other byte of the
// text as it was, then answers with the text and the reading a check gives
// it; nothing is saved, the page holds the answer as its draft.
export interface AuthEdit {
  kind: string
  header?: string
  value?: string
  token?: string
  username?: string
  password?: string
  tokenUrl?: string
  clientId?: string
  clientSecret?: string
  tokenPath?: string
  prefix?: string
}

export interface ConnectionEdit {
  kind: string
  baseUrl?: string
  auth?: AuthEdit
  headers?: Setting[]
  driver?: string
  dsn?: string
  rateLimit?: string
  timeout?: string
}

export interface EntityEdit {
  name: string
  remove?: boolean
  entity?: DeclaredEntity
  // The entity's new name. The rows already collected stay under the old
  // one, and the next run starts the new one from the beginning.
  rename?: string
}

export interface FieldsEdit {
  entity: string
  fields: FieldRef[]
}

export interface Edit {
  connection?: ConnectionEdit
  derives?: string[]
  entity?: EntityEdit
  fields?: FieldsEdit
}

export interface EditResult extends ConfigCheck {
  body: string
}

export async function editSourceConfig(body: string, edit: Edit): Promise<EditResult> {
  const res = await consoleFetch('/api/console/source/edit', {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ body, edit }),
  })
  if (!res.ok) {
    const failed = (await res.json().catch(() => ({}))) as { error?: string }
    throw new Error(failed.error ?? `edit failed: ${res.status}`)
  }
  const edited = (await res.json()) as EditResult
  return { ...edited, warnings: edited.warnings ?? [] }
}

// Every closed list a configuration chooses from, read from the packages
// that enforce them, so a form offers exactly what a save accepts.
export interface ContractColumn {
  name: string
  type: string
}

export interface ContractEntity {
  name: string
  columns: ContractColumn[]
}

export interface Requirement {
  name: string
  alternatives: { entities: string[]; derives?: string }[]
}

export interface Vocabulary {
  // What an entity may be called: the collector's names, which a source
  // collects under — `invoice` — as against the contract's, which its rows
  // land in — `invoice_line`. A name may be qualified as name.part.
  sourceEntities: string[]
  entities: ContractEntity[]
  mandatory: Requirement[]
  derivable: string[]
  authKinds: string[]
  paginationKinds: string[]
  walks: string[]
  windowFormats: string[]
  columnTypes: string[]
  applyWords: string[]
  sqlDrivers: string[]
  windowKey: string
  idRef: string
}

export async function fetchVocabulary(): Promise<Vocabulary> {
  const res = await consoleFetch('/api/console/vocabulary')
  if (!res.ok) throw new Error(`vocabulary failed: ${res.status}`)
  return (await res.json()) as Vocabulary
}

export async function saveSourceConfig(body: string, note: string, baseVersion: number): Promise<ConfigVersion> {
  const res = await consoleFetch('/api/console/source', {
    method: 'PUT',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ body, note, baseVersion }),
  })
  if (!res.ok) {
    const failed = (await res.json().catch(() => ({}))) as { error?: string; version?: number }
    if (res.status === 409 && typeof failed.version === 'number') throw new ConfigConflict(failed.error ?? 'conflict', failed.version)
    throw new Error(failed.error ?? `save failed: ${res.status}`)
  }
  return (await res.json()) as ConfigVersion
}

export async function fetchConfigVersions(): Promise<ConfigVersion[]> {
  const res = await consoleFetch('/api/console/source/versions')
  if (!res.ok) throw new Error(`versions failed: ${res.status}`)
  return ((await res.json()) ?? []) as ConfigVersion[]
}

export async function fetchConfigVersion(version: number): Promise<ConfigVersion> {
  const res = await consoleFetch(`/api/console/source/versions/${version}`)
  if (!res.ok) throw new Error(`version failed: ${res.status}`)
  return (await res.json()) as ConfigVersion
}

// Asks the system for one page and shows what came back. Nothing is stored:
// this is how a path, a parameter name or a credential is found to be wrong
// before a run writes rows that cannot be taken back.
export async function dryRun(entity: string, body?: string): Promise<DryRun> {
  const res = await consoleFetch('/api/console/source/dry-run', {
    method: 'POST',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ entity, body: body ?? '' }),
  })
  if (!res.ok) {
    const failed = (await res.json().catch(() => ({}))) as { error?: string }
    throw new Error(failed.error ?? `dry run failed: ${res.status}`)
  }
  return (await res.json()) as DryRun
}

export async function fetchSecrets(): Promise<SecretRef[]> {
  const res = await consoleFetch('/api/console/secrets')
  if (!res.ok) throw new Error(`secrets failed: ${res.status}`)
  return ((await res.json()) ?? []) as SecretRef[]
}

export async function putSecret(name: string, value: string): Promise<void> {
  const res = await consoleFetch(`/api/console/secrets/${encodeURIComponent(name)}`, {
    method: 'PUT',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ value }),
  })
  if (res.status === 204) return
  const failed = (await res.json().catch(() => ({}))) as { error?: string }
  throw new Error(failed.error ?? `secret write failed: ${res.status}`)
}

export async function deleteSecret(name: string): Promise<void> {
  const res = await consoleFetch(`/api/console/secrets/${encodeURIComponent(name)}`, { method: 'DELETE' })
  if (res.status === 204) return
  const failed = (await res.json().catch(() => ({}))) as { error?: string }
  throw new Error(failed.error ?? `secret removal failed: ${res.status}`)
}

// One thing done to this deployment: a sign-in, an account, a secret, a save.
// Written by the api, never by the page.
export interface AuditEvent {
  id: number
  at: string
  actor: string
  action: string
  target?: string
  detail?: string
  address?: string
}

export interface AuditPage {
  contract: number
  events: AuditEvent[]
  limit: number
  // What this build can record, in the order the filter offers it. Read from
  // the api rather than kept here, so the filter cannot list a kind that is
  // never written or miss one that is.
  actions: string[]
}

export async function fetchAudit(before: number, action: string): Promise<AuditPage> {
  const query = new URLSearchParams()
  if (before > 0) query.set('before', String(before))
  if (action) query.set('action', action)
  const suffix = query.toString() ? `?${query}` : ''
  const res = await consoleFetch(`/api/console/audit${suffix}`)
  if (!res.ok) throw new Error(`audit failed: ${res.status}`)
  const body = (await res.json()) as AuditPage
  return { ...body, events: body.events ?? [], actions: body.actions ?? [] }
}

// The records this deployment holds for one entity, and the declared mapping
// read against them. The same shape as a dry run, minus everything about a
// request: nothing is called and nothing is written.
export interface StoredRecords {
  entity: string
  probed: number
  showing: number
  payloads: { externalId?: string; payload: unknown }[]
  fields: FieldProbe[]
  keys: PayloadKey[]
}

export async function fetchStoredRecords(entity: string): Promise<StoredRecords> {
  const res = await consoleFetch(`/api/console/records?entity=${encodeURIComponent(entity)}`)
  if (!res.ok) {
    const failed = (await res.json().catch(() => ({}))) as { error?: string }
    throw new Error(failed.error ?? `records failed: ${res.status}`)
  }
  return (await res.json()) as StoredRecords
}

// One file of the sql this deployment wrote itself. The body is there only
// for the file that was asked for: a staging layer is a few hundred kilobytes
// nobody reads all of at once.
export interface ModelFile {
  path: string
  kind: 'models' | 'macros'
  // What the build reads for this path: a version saved here, or the file
  // in the mounted folder. A saved one may sit over a folder file.
  origin: 'saved' | 'folder'
  alsoInFolder?: boolean
  version?: number
  savedBy?: string
  note?: string
  bytes: number
  modifiedAt: string
  body?: string
  // The entities this staging model reads, as it names them — 'ledger.%' for
  // a table built from a family of them. The only statement anywhere of which
  // collected entity becomes which staging table, because the configuration
  // does not say and the names need not match.
  reads?: string[]
}

export interface ModelListing {
  root: string
  files: ModelFile[]
}

export async function fetchModels(file: string): Promise<ModelListing> {
  const suffix = file ? `?file=${encodeURIComponent(file)}` : ''
  const res = await consoleFetch(`/api/console/models${suffix}`)
  if (!res.ok) throw new Error(`models failed: ${res.status}`)
  const body = (await res.json()) as ModelListing
  return { ...body, files: body.files ?? [] }
}

// One save of one file of the deployment's own sql.
export interface ModelVersion {
  name: string
  kind: 'staging' | 'macro'
  version: number
  savedAt: string
  savedBy: string
  note?: string
  withdrawn?: boolean
  body?: string
}

async function refused(res: Response, what: string): Promise<Error> {
  const body = (await res.json().catch(() => ({}))) as { error?: string }
  return new Error(body.error ?? `${what} failed: ${res.status}`)
}

export async function putModel(kind: 'models' | 'macros', name: string, body: string, note: string): Promise<ModelVersion> {
  const res = await consoleFetch(`/api/console/models/${kind}/${encodeURIComponent(name)}`, {
    method: 'PUT',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ body, note }),
  })
  if (!res.ok) throw await refused(res, 'model save')
  return (await res.json()) as ModelVersion
}

export async function withdrawModel(kind: 'models' | 'macros', name: string, note: string): Promise<ModelVersion> {
  const res = await consoleFetch(`/api/console/models/${kind}/${encodeURIComponent(name)}?note=${encodeURIComponent(note)}`, { method: 'DELETE' })
  if (!res.ok) throw await refused(res, 'model withdraw')
  return (await res.json()) as ModelVersion
}

export async function fetchModelVersions(kind: 'models' | 'macros', name: string): Promise<ModelVersion[]> {
  const res = await consoleFetch(`/api/console/models/${kind}/${encodeURIComponent(name)}/versions`)
  if (!res.ok) throw new Error(`model history failed: ${res.status}`)
  return ((await res.json()) ?? []) as ModelVersion[]
}

export async function fetchModelVersion(version: number): Promise<ModelVersion> {
  const res = await consoleFetch(`/api/console/models/version/${version}`)
  if (!res.ok) throw new Error(`model version failed: ${res.status}`)
  return (await res.json()) as ModelVersion
}

// How much room this deployment takes. The collected rows are the part that
// only grows: nothing deletes from them, by design.
export interface Storage {
  database: number
  records: number
  core: number
  staging: number
  log: number
  // What the deployment was told is too large, or zero when nobody said.
  warnAt: number
}

export async function fetchStorage(): Promise<Storage> {
  const res = await consoleFetch('/api/console/storage')
  if (!res.ok) throw new Error(`storage failed: ${res.status}`)
  return (await res.json()) as Storage
}

// What this service can verify about row filtering from inside its own
// container, and what it cannot — said rather than left out, because a check
// that silently ran against nothing reads as a pass.
export interface ScopeCheck {
  group: string
  status: 'PASS' | 'FAIL' | 'SKIP'
  name: string
  detail?: string
}

export interface ScopeReport {
  ok: boolean
  checks: ScopeCheck[]
  notHere: string[]
  command: string
}

export async function fetchScope(): Promise<ScopeReport> {
  const res = await consoleFetch('/api/console/scope')
  if (!res.ok) throw new Error(`scope check failed: ${res.status}`)
  const body = (await res.json()) as ScopeReport
  return { ...body, checks: body.checks ?? [], notHere: body.notHere ?? [] }
}

// One built staging table and the columns in it that hold nothing at all.
export interface StagingTable {
  name: string
  rows: number
  empty: string[]
}

export interface StagingReport {
  schema: string
  tables: StagingTable[]
  empty: number
}

export async function fetchStaging(): Promise<StagingReport> {
  const res = await consoleFetch('/api/console/staging')
  if (!res.ok) throw new Error(`staging failed: ${res.status}`)
  const body = (await res.json()) as StagingReport
  return { ...body, tables: body.tables ?? [] }
}

// The business rules the transform layer reads: which account prefixes are
// revenue, which customer groups are inside the group, how a receivable is
// bucketed by age. They were files in a checkout; here they are rows this
// deployment's own people change, every save kept as a version.
export interface RuleSummary {
  name: string
  columns: string[]
  saved: boolean
  rows: number
  version?: number
  savedAt?: string
  savedBy?: string
  note?: string
}

export type RuleRow = Record<string, string>

export interface RuleBody {
  name: string
  columns: string[]
  // The columns the transform layer declares unique. Two versions of a rule
  // are read against each other by these; a rule with none is compared row by
  // whole row.
  keys?: string[]
  saved: boolean
  rows: RuleRow[]
  version?: number
  savedAt?: string
  savedBy?: string
  note?: string
}

// One thing wrong with a rule's rows, as the api reads them against what the
// transform layer declares. Row is 1-based, as the table on the screen counts.
export interface RuleProblem {
  row?: number
  column?: string
  message: string
}

// A refusal carries every problem, not only the first: fixing one at a time
// through six saves is how somebody gives up on a form.
export class RuleRefused extends Error {
  problems: RuleProblem[]
  constructor(message: string, problems: RuleProblem[]) {
    super(message)
    this.name = 'RuleRefused'
    this.problems = problems
  }
}

export interface RuleVersion {
  name: string
  version: number
  savedAt: string
  savedBy: string
  note?: string
  rows?: RuleRow[]
  // What the build accepts and a person usually did not mean. Said after the
  // save rather than blocking it: whether one is a mistake depends on how the
  // rule is read.
  warnings?: RuleProblem[]
}

export async function fetchRules(): Promise<RuleSummary[]> {
  const res = await consoleFetch('/api/console/rules')
  if (!res.ok) throw new Error(`rules failed: ${res.status}`)
  return ((await res.json()) ?? []) as RuleSummary[]
}

export async function fetchRule(name: string): Promise<RuleBody> {
  const res = await consoleFetch(`/api/console/rules/${encodeURIComponent(name)}`)
  if (!res.ok) throw new Error(`rule failed: ${res.status}`)
  const body = (await res.json()) as RuleBody
  return { ...body, rows: body.rows ?? [], columns: body.columns ?? [] }
}

export async function saveRule(name: string, rows: RuleRow[], note: string): Promise<RuleVersion> {
  const res = await consoleFetch(`/api/console/rules/${encodeURIComponent(name)}`, {
    method: 'PUT',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ rows, note }),
  })
  if (!res.ok) {
    const failed = (await res.json().catch(() => ({}))) as { error?: string; problems?: RuleProblem[] }
    throw new RuleRefused(failed.error ?? `rule save failed: ${res.status}`, failed.problems ?? [])
  }
  const saved = (await res.json()) as RuleVersion
  return { ...saved, warnings: saved.warnings ?? [] }
}

export async function fetchRuleVersions(name: string): Promise<RuleVersion[]> {
  const res = await consoleFetch(`/api/console/rules/${encodeURIComponent(name)}/versions`)
  if (!res.ok) throw new Error(`rule history failed: ${res.status}`)
  return ((await res.json()) ?? []) as RuleVersion[]
}

export async function fetchRuleVersion(name: string, version: number): Promise<RuleVersion> {
  const res = await consoleFetch(`/api/console/rules/${encodeURIComponent(name)}/versions/${version}`)
  if (!res.ok) throw new Error(`rule version failed: ${res.status}`)
  return (await res.json()) as RuleVersion
}

// Whether this deployment has been claimed yet. The one question the api
// answers without a session, because what it answers is whether a session can
// exist here at all.
export async function needsAdministrator(): Promise<boolean> {
  const res = await fetch('/api/console/setup', { credentials: 'same-origin' })
  if (!res.ok) return false
  const body = (await res.json()) as { needsAdministrator?: boolean }
  return body.needsAdministrator === true
}

export interface Claimed {
  user: string
  scope: string
  password?: string
}

// Makes the first administrator of a deployment nobody has claimed. The token
// is printed in the deployment's own log: whoever can read that is whoever
// installed it.
export async function claimDeployment(token: string, user: string, password: string): Promise<Claimed> {
  const res = await fetch('/api/console/setup', {
    method: 'POST',
    credentials: 'same-origin',
    headers: { 'content-type': 'application/json' },
    body: JSON.stringify({ token, user, password }),
  })
  if (!res.ok) {
    const failed = (await res.json().catch(() => ({}))) as { error?: string }
    throw new Error(failed.error ?? `claim failed: ${res.status}`)
  }
  return (await res.json()) as Claimed
}

// Whether this deployment provides what the cockpit needs. The question used
// to be asked of the repository, back when a source was a folder somebody
// committed; a deployment's source is its own now, so only the deployment can
// answer it.
export interface DeploymentCheck {
  ok: boolean
  name: string
  detail?: string
  // A name for the check that does not change with its wording, and what
  // the detail lists, so the page can say both in its own language.
  code?: string
  items?: string[]
}

// One core table, and what this source still owes it. `missing` is the
// shortest road: the entities — and, as `derives:<family>`, the declaration —
// that would build it, by whichever alternative is nearest.
export interface CoreTable {
  name: string
  kind: 'dimension' | 'fact' | 'intermediate'
  cube?: string
  built: boolean
  missing?: string[]
  alternatives: { entities: string[]; derives?: string }[]
}

// A contract entity and where this source's model for it comes from. An
// empty `from` is one the source does not have.
export interface SourceEntity {
  name: string
  from?: 'model' | 'fields'
}

// What one missing thing is worth, most first. `alone` is true when adding it
// by itself builds the tables named.
export interface Unlock {
  name: string
  tables: string[]
  alone: boolean
}

export interface DeploymentReport {
  accepted: boolean
  checks: DeploymentCheck[]
  entities: SourceEntity[]
  derives: string[]
  tables: CoreTable[]
  unlocks: Unlock[]
}

export async function checkDeployment(): Promise<DeploymentReport> {
  const res = await consoleFetch('/api/console/check')
  if (!res.ok) {
    const failed = (await res.json().catch(() => ({}))) as { error?: string }
    throw new Error(failed.error ?? `check failed: ${res.status}`)
  }
  const body = (await res.json()) as DeploymentReport
  return {
    ...body,
    checks: body.checks ?? [],
    entities: body.entities ?? [],
    derives: body.derives ?? [],
    tables: body.tables ?? [],
    unlocks: body.unlocks ?? [],
  }
}
