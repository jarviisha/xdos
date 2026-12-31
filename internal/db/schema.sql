-- Applied at every startup, so every statement is idempotent. Schema changes
-- only ever move forward: there is no down migration.

create schema if not exists raw;

-- Append-only, and the only state in the system that cannot be rebuilt from
-- somewhere else. Payloads are never edited; a document that changes produces
-- another row.
create table if not exists raw.records (
    id            bigserial primary key,
    source        text        not null,
    entity        text        not null,
    external_id   text        not null,
    payload       jsonb       not null,
    payload_hash  text        not null,
    first_seen_at timestamptz not null default now(),
    fetched_at    timestamptz not null default now(),
    unique (source, entity, external_id, payload_hash)
);

comment on column raw.records.first_seen_at is
    'When this exact payload first arrived. Never updated.';
comment on column raw.records.fetched_at is
    'The most recent time the source still asserted this payload. Deduplication downstream picks the newest, which is why a repeated payload refreshes this instead of being ignored.';

-- Serves deduplication downstream, which keys on external_id rather than on a
-- json expression precisely so that this index applies.
create index if not exists records_entity_external_id_fetched_at_idx
    on raw.records (entity, external_id, fetched_at desc);

create index if not exists records_entity_fetched_at_idx
    on raw.records (entity, fetched_at);

-- No index on payload: nothing filters by json content, and a gin index would
-- slow ingest measurably for a query nobody makes. Add one when a real query
-- needs it.

-- The durable watermark. Deriving it from max(fetched_at) instead would leave
-- a wrong watermark behind whenever a run fails halfway.
create table if not exists raw.sync_state (
    source           text not null,
    entity           text not null,
    last_cursor      text,
    last_run_at      timestamptz,
    walk_started_at  timestamptz,
    primary key (source, entity)
);

alter table raw.sync_state add column if not exists walk_started_at timestamptz;

comment on column raw.sync_state.last_cursor is
    'Opaque to this system: stored exactly as the source returned it and handed back unread.';
comment on column raw.sync_state.last_run_at is
    'Start of the last walk that finished. Written only on completion, so a crashed run resumes from its cursor without moving the time filter forward; the start rather than the end, so a record changed while that walk was reading is asked for again.';
comment on column raw.sync_state.walk_started_at is
    'When the walk the cursor belongs to began; null once it finishes. A run resuming the cursor logs itself from this moment, so the pages the earlier attempt collected count as part of the same scan.';

create table if not exists raw.sync_log (
    id           bigserial primary key,
    entity       text not null,
    started_at   timestamptz not null,
    finished_at  timestamptz,
    record_count int,
    status       text,
    error_text   text
);

comment on column raw.sync_log.status is
    'ok | error. Null means the run never reported back: it was killed mid-walk.';

create index if not exists sync_log_entity_started_at_idx
    on raw.sync_log (entity, started_at desc);

-- A collection run asked for from the console. The api writes a row here and
-- the scheduled job claims it: the api never starts a run itself, because the
-- only way it could would be to reach the host's container runtime, and a web
-- service that can do that is a web service that can do anything.
--
-- A row is never deleted. It is the record of who asked for a walk of a
-- source and what came of it, which is the question asked after a figure on
-- the dashboard moves without explanation.
create table if not exists raw.run_request (
    id           bigserial primary key,
    entities     text[]      not null default '{}',
    full_walk    boolean     not null default false,
    requested_by text        not null,
    requested_at timestamptz not null default now(),
    claimed_at   timestamptz,
    finished_at  timestamptz,
    status       text,
    error_text   text
);

comment on column raw.run_request.entities is
    'Empty means everything the source supplies, which is what the scheduled run without a request does.';
comment on column raw.run_request.status is
    'ok | error. Null means the request is still waiting, or was claimed by a run that never reported back.';

-- The claim reads the oldest unclaimed row and nothing else, so the index
-- covers exactly that and stays the size of the queue rather than the size of
-- the history.
create index if not exists run_request_pending_idx
    on raw.run_request (requested_at)
    where claimed_at is null;

-- A build of the transform layer: the step that turns what has been collected
-- into the tables the cockpit reads. Either somebody asked for it from the
-- console — requested_by set, nothing started yet — or the build opened its
-- own row when the schedule came round.
--
-- It is here because nothing a deployment's people change in this database
-- moves a figure until a build reads it: a rule saved at noon is a rule the
-- dashboard shows from the next build onward, and without this table the only
-- way to know whether that had happened was to ask whoever runs cron.
create table if not exists raw.build_log (
    id           bigserial primary key,
    requested_by text,
    requested_at timestamptz,
    started_at   timestamptz,
    finished_at  timestamptz,
    status       text,
    error_text   text,
    note         text not null default '',
    -- Every row is one of the two: asked for, or begun. A row that is
    -- neither is a build nobody can account for.
    constraint build_log_asked_or_begun check (requested_at is not null or started_at is not null)
);

alter table raw.build_log add column if not exists scans_as_of timestamptz;
alter table raw.build_log add column if not exists config_version bigint;
alter table raw.build_log add column if not exists rule_versions jsonb;

comment on column raw.build_log.requested_by is
    'Null for the build the schedule starts: nobody asked for it, it was time.';
comment on column raw.build_log.config_version is
    'The saved source configuration the build was prepared from; null when it ran on the file, or never reached preparation.';
comment on column raw.build_log.rule_versions is
    'The saved rules the build was prepared from, name to version, as a json object; a rule absent here came from the folder the deployment was installed from.';
comment on column raw.build_log.scans_as_of is
    'The moment the build pinned its reading of the collected rows to: every model in it reads the scans complete by then, and none that finished later. Written by the preparation step; null for a build that never got that far.';
comment on column raw.build_log.status is
    'ok | error. Null means the build is still running, or was killed before it could report.';

-- The claim reads the oldest row nothing has started, and nothing else.
create index if not exists build_log_pending_idx
    on raw.build_log (requested_at)
    where started_at is null;

-- The source's configuration, as an operator saves it from the console. The
-- file named by XDOS_SOURCE_CONFIG is the fallback and the starting point;
-- once a row is here, it is what the collector runs on.
--
-- Stored as the yaml text it was written as, comments and all: the comments
-- are where a deployment records what it learned about its own system, and a
-- parsed-and-reprinted copy loses them. Every save is a row, never an update:
-- this table is the change history that leaving git behind gave up, and
-- rolling back is saving an old body again.
create table if not exists raw.source_config (
    version  bigserial   primary key,
    body     text        not null,
    saved_at timestamptz not null default now(),
    saved_by text        not null,
    note     text        not null default '',
    constraint source_config_body_not_empty check (body <> '')
);

-- The values the configuration names as ${NAME}. Kept apart from the body so
-- that a configuration can be read, shown, exported and diffed without
-- carrying a credential, which is the same reason the file never held them.
--
-- A value here overrides the environment, and the api returns whether one is
-- set, never the value itself.
create table if not exists raw.source_secret (
    name       text        primary key,
    value      text        not null,
    updated_at timestamptz not null default now(),
    updated_by text        not null,
    constraint source_secret_name_not_empty check (name <> '')
);

-- The business rules the transform layer reads: which account prefixes are
-- revenue, which customer groups are internal, how receivables are bucketed
-- by age. They were csv files in the source's folder, which meant a rule
-- could only be changed by editing a checkout and cutting a release — and
-- these are the numbers a deployment's own accountants argue about.
--
-- One row is one whole rule, its rows as a json array in the order they are
-- read, saved the way the configuration is: never updated, always another
-- version, so what a figure was computed with last month can still be read.
-- The transform step writes the newest version of each out as the csv dbt
-- seeds, immediately before it builds.
create table if not exists raw.source_rule (
    version  bigserial   primary key,
    rule     text        not null,
    rows     jsonb       not null,
    saved_at timestamptz not null default now(),
    saved_by text        not null,
    note     text        not null default '',
    constraint source_rule_name_not_empty check (rule <> ''),
    -- An object per row, in the order the rule is read. No rows is allowed
    -- and means what it says: a deployment that has set no targets has a
    -- targets rule with none, and refusing it would make somebody invent one.
    constraint source_rule_rows_is_a_list check (jsonb_typeof(rows) = 'array')
);

create index if not exists source_rule_current on raw.source_rule (rule, version desc);

-- The sql a deployment wrote for itself: the staging models for payloads no
-- declaration can describe, and the macros that say what its system means.
-- They were files in a folder mounted into the build; here they are rows an
-- administrator saves from the console, every save a version, and the folder
-- is the fallback for a name nothing here holds. A withdrawn version takes
-- the name back out without losing what came before it.
--
-- What this hands an administrator is the transform layer itself: a saved
-- model runs in the build with the build's own rights, against this
-- deployment's database. That is the price of an onboarding that needs no
-- shell, and it is stated on the page that offers it.
create table if not exists raw.source_model (
    version   bigserial   primary key,
    name      text        not null,
    kind      text        not null,
    body      text        not null,
    withdrawn boolean     not null default false,
    saved_at  timestamptz not null default now(),
    saved_by  text        not null,
    note      text        not null default '',
    constraint source_model_name_not_empty check (name <> ''),
    constraint source_model_kind_known check (kind in ('staging', 'macro')),
    constraint source_model_body_or_withdrawn check (withdrawn or body <> '')
);

create index if not exists source_model_current on raw.source_model (kind, name, version desc);

-- Accounts for the api service. Nothing else reads this schema, and no
-- reporting role is granted anything in it.
create schema if not exists auth;

create table if not exists auth.users (
    user_id       text        primary key,
    password_hash text        not null,
    branch_scope  text        not null,
    created_at    timestamptz not null default now(),
    updated_at    timestamptz not null default now(),
    -- An account with no scope would be refused at query time on every
    -- request. Refusing to store one keeps that failure at the moment
    -- somebody can still fix it.
    constraint users_id_not_empty check (user_id <> ''),
    constraint users_scope_not_empty check (branch_scope <> '')
);

-- What an account may do, apart from what it may see. Added after the table:
-- an account that saw every unit had been the administrator, and the two are
-- now separate, so the existing ones keep what they had.
alter table auth.users add column if not exists role text;
update auth.users set role = case when branch_scope = '*' then 'admin' else 'reader' end where role is null;
alter table auth.users alter column role set not null;
alter table auth.users drop constraint if exists users_role_known;
alter table auth.users add constraint users_role_known check (role in ('admin', 'reader'));

comment on column auth.users.role is
    'admin configures the deployment from the console; reader opens the cockpit. Independent of branch_scope: an account may see every unit and administer nothing.';
comment on column auth.users.password_hash is
    'Scheme, cost and salt travel with the hash, so the cost can be raised without invalidating what is already stored.';
comment on column auth.users.branch_scope is
    'What this account may see: a comma-separated list, or * for everything.';

-- What the browser app keeps for one account: page layouts, table columns,
-- widgets a person composed. Written and read by the interface only; the api
-- stores it as it came and never looks inside. One row per key, so that two
-- open pages saving at once do not overwrite each other.
create table if not exists auth.preferences (
    user_id    text        not null references auth.users (user_id) on delete cascade,
    key        text        not null,
    value      jsonb       not null,
    updated_at timestamptz not null default now(),
    primary key (user_id, key),
    constraint preferences_key_not_empty check (key <> '')
);

comment on column auth.preferences.key is
    'Named by the interface: a page, a table, a setting. Opaque here.';

-- What an administrator has set for the whole deployment: today the
-- assistant's configuration. One row per subject, written whole, with who
-- wrote it and when; the environment file holds the defaults a row
-- overrides. A secret kept here — the model service's key — is in the same
-- database as the password hashes, and reaches the browser masked.
create table if not exists auth.settings (
    key        text        primary key,
    value      jsonb       not null,
    updated_at timestamptz not null default now(),
    updated_by text        not null,
    constraint settings_key_not_empty check (key <> '')
);

-- What was done to this deployment, and by whom. Sign-ins, the accounts, the
-- secrets, the configuration and the rules: everything an operator can change
-- from the console, plus the one thing they can attempt without an account.
--
-- The configuration and the rules keep their own history, body and all; this
-- is the other half of that question — who did it, when, and from where — and
-- the only record of the changes that keep no version of their own, such as a
-- secret written or an account removed.
--
-- No value is ever written here. A detail is one line about what changed, and
-- a secret's name is not its value.
create table if not exists auth.audit_log (
    id      bigserial   primary key,
    at      timestamptz not null default now(),
    -- Empty for something attempted without a session: a sign-in that was
    -- refused names whoever it claimed to be under target, not here.
    actor   text        not null default '',
    action  text        not null,
    target  text        not null default '',
    detail  text        not null default '',
    -- The client as the edge reported it. Kept for sign-ins, where the
    -- question asked afterwards is where the attempts came from.
    address text        not null default '',
    constraint audit_log_action_not_empty check (action <> '')
);

create index if not exists audit_log_recent_idx on auth.audit_log (id desc);
create index if not exists audit_log_action_idx on auth.audit_log (action, id desc);

-- The two reporting groups. Nothing logs in as either: a real user such as
-- cube_user is created at provisioning time with its password and granted
-- membership. Privileges on core are granted to the group by the transform
-- that builds the tables, so they survive every rebuild; a login role is
-- never granted anything directly.
--
-- Created here rather than by the transform because the transform runs later
-- and grants to a role that has to exist by then. A role in both groups
-- defeats scoping, because row policies combine with OR.
do $$ begin
    if not exists (select 1 from pg_roles where rolname = 'app_reader') then
        create role app_reader nologin nobypassrls;
    end if;
    if not exists (select 1 from pg_roles where rolname = 'cube_reader') then
        create role cube_reader nologin nobypassrls;
    end if;
end $$;
