# Console

The page the people who run a deployment use, as opposed to the people who read
it. It shows what this deployment collects from, what has arrived, and what the
last runs did; and it asks for a run when one is needed out of schedule.

It is a separate bundle from the dashboard, served at `/console`, for three
reasons: different readers, a different pace of change, and it has to load when
the dashboard's build is being replaced — which is one of the moments somebody
wants it.

It lives in the backend repository rather than beside the dashboard because its
content is a projection of what the binary understands: the entity vocabulary,
the fields of a source's configuration, the shape of a run. A page built before
a field existed is a page that drops that field without saying so, so the page
and the binary change in one commit and are checked by one CI run.

## The pages

Seven, behind one gate: reading the overview answers both questions the
console has to ask — is there a session, and does it see every unit — so no
separate check can fall out of step with what the api allows. Two pages stand
outside it, because what they answer is whether a session can exist here at
all: sign-in, and the claim a deployment nobody has claimed is opened with.

| Page | What it is for |
|---|---|
| Tổng quan | how much room the deployment takes, whether the figures are current — what was collected, when the transform layer last built, and whether a rule or the configuration has been saved since — then the source, its credentials by name, and every entity: how it is walked, how much has arrived, how the last run ended, and the buttons that ask for another collection or another build |
| Cấu hình nguồn | the configuration the collector runs on, edited here and saved as a version; the acceptance check; the values it names as `${…}`; a dry run that asks the system for one page and writes nothing; the records already collected, read against the same mapping; the staging columns that came out empty; the sql this deployment wrote itself; and the button that downloads the lot as a zip |
| Bản đồ dữ liệu | what this source has mapped into the staging contract, which core tables that builds, and what mapping one more entity would be worth. The page an implementer works from in front of a new system |
| Quy tắc nghiệp vụ | the `cfg_*` rules as the tables they are — a spreadsheet pasted in whole — every save a version the next build reads |
| Hoạt động | what has been asked for, what the collector has done, and every build of the transform layer with how it ended. The only page that polls |
| Tài khoản | who can sign in to this deployment, and the form that adds one. Accounts live in its own database and are never copied between deployments — with what the service can verify about row filtering from inside its own container, because a scope is a promise the semantic layer keeps |
| Nhật ký | who did what here: sign-ins, refused sign-ins and the lock that follows them, the accounts, the secrets, the configuration and the rules. The only record of the changes that keep no version of their own |

Every page names itself the same way — `PageHeader`, a title and one line
saying what the page is for, with whatever that page offers at the end of the
same row — and draws the same pending rows while a request is out, because an
empty state rendered before the answer lands is a sentence about the
deployment stated before anything is known about it.

## Running it

```bash
npm install
XDOS_BACKEND=http://127.0.0.1:18080 npm run dev     # proxies /api to a running stack
npm run build                                        # writes dist/, which the edge serves
```

The deployment serves `dist/` through Caddy at `/console`, mounted from this
folder. A release builds it in the same step that builds the binary; the two
are one artifact in every way except where the files sit.

## Driving it in a browser

`e2e/` is the console driven in a real browser against a running deployment
— the development stack by default — with `@playwright/test`. Nothing in it
is a unit test: every check signs in, clicks and reads what an operator
would, on the deployment's own data, and leaves the deployment as it found
it (a draft discarded, a temporary secret removed, the configuration's text
put back one version further along).

```bash
# an admin on the deployment under test, made for the run and removed after
docker compose run --rm -T xdos user add --user e2e --scope '*' --role admin --stdin
E2E_PASSWORD=… npm run e2e                 # 31 checks, desktop and phone, ~3 min
E2E_PASSWORD=… E2E_WRITES=1 npm run e2e    # also the one that saves versions
npm run e2e:report                         # the html report of the last run
docker compose run --rm -T xdos user rm --user e2e
```

`E2E_BASE_URL` is the site as its edge names it and `E2E_RESOLVE` where that
name resolves (`127.0.0.1:18081`); both have local defaults.
The runner needs its browser — `npx playwright install chromium` — unless
`E2E_CHROME` names one, and the development machine's is found on its own.
It is not in CI, which has no deployment to drive.

## The contract number

`CONTRACT` in `vite.config.ts` and `ConsoleContract` in `internal/api/console.go`
are the same number. Every change to what the console endpoints carry bumps
both, in the same commit — not only a breaking one, because the failure this
catches is a form missing a box, which looks like a working page. A page whose
number is behind the api's shows a banner telling the operator to reload.

## What it talks to

| Endpoint | What it carries |
|---|---|
| `GET /api/console/overview` | the source as its file describes it, every entity with its watermark and last run, whether a failure reaches anybody who is not looking at the page, and how current the figures are: the last build, one waiting if there is one, and when the rules and the configuration were last saved |
| `GET /api/console/counts` | how many rows each entity holds — its own request, because it is the one the server cannot answer from an index, and the page fills the column in when it lands |
| `GET /api/console/activity` | the recent run requests, the collector's run log and the recent builds — polled, and the only endpoint that is |
| `POST /api/console/runs` | records a run for the scheduled job to claim; the api never starts one itself |
| `POST /api/console/builds` | records a build of the transform layer for the same job to claim, for the same reason. Nothing a deployment's people save moves a figure until a build reads it |
| `GET /api/console/source` | the configuration in force, where it came from — a save, the deployment's file, or code — and what is wrong with it |
| `PUT /api/console/source` | saves a new version, once it parses, holds together and names the source this deployment stores rows under. With `baseVersion` — the version the page edited, 0 for a deployment still on its file — the save is refused with 409 and the version that is current when somebody else saved first; without it the save is unconditional, which is what the import command does |
| `POST /api/console/source/check` | the same reading without saving, for the editor |
| `POST /api/console/source/edit` | one form's change made to the configuration's text — connection, derives, one entity, or one entity's mapping — answered with the text and the same reading a check gives it. Key by key: what already means the same is left as written, the rest is rewritten in place in the block's own style, so a save shows the change and only the change. Nothing is saved; the page holds the answer as its draft |
| `GET /api/console/vocabulary` | every closed list a form chooses from, read from the packages that enforce them: the collector's entity names, the contract's entities with their columns, what a source must provide, and the auth kinds, pagination kinds, walks, window formats, column types, transformations and sql drivers the parser accepts |
| `POST /api/console/source/dry-run` | asks the system for one page with a given configuration and returns what came back. Nothing is written |
| `GET /api/console/source/versions` · `…/{version}` | the saves, and the body of one. Going back to one is saving its body again, so nothing is ever lost |
| `GET /api/console/check` | the acceptance gate asked of this deployment: what its models provide, against what the cockpit requires, each check with a `code` that does not change with its wording and the `items` it lists, so the page says it in its own language — and the same reading spread out: every contract entity with where its model comes from, every core table with what it still needs, and what each missing entity would build |
| `GET /api/console/storage` | how much room the collected rows, the built tables and the bookkeeping take, and the size this deployment was told is too large. Read from the catalogue, so it answers at once however large the deployment has grown |
| `GET /api/console/scope` | the row-filtering checks this service can run on itself: the cube model it ships and the settings it runs with, plus what it could not check from in here and the command that does |
| `GET /api/console/records` | the records this deployment holds for one entity — the stored key beside each payload, so a column mapped from `$id` reads as present — and the declared mapping read against them. Reads the configuration in force, never a draft. Calls nothing and writes nothing |
| `GET /api/console/staging` | every built staging table and the columns in it that hold nothing at all — the one silent failure nothing else reports. Asked for, never on a page load: it reads the whole staging layer |
| `GET /api/console/models` | the staging models and macros this deployment wrote itself, the text of one when asked for it, and for each the entities it reads — the only record of which collected entity becomes which staging table |
| `GET /api/console/export` | the configuration and the rules in force, as a zip. No credential is in it |
| `GET /api/console/rules` · `…/{name}` | the business rules this build declares, the rows of one, and the columns two versions of it are read against each other by |
| `PUT /api/console/rules/{name}` | saves a new version of one rule, whole. The next build seeds it. Refused with every problem at once for what that build would refuse — a column no model reads, a value the seed cannot load, a test that would fail — and saved with a warning for what it accepts and nobody meant, such as an account prefix covering another |
| `GET /api/console/rules/{name}/versions` · `…/{version}` | the saves of a rule, and the rows of one |
| `GET /api/console/secrets` | which names the configuration asks for, which of them this deployment holds a value for, and whether that value is encrypted. Never a value |
| `PUT /api/console/secrets/{name}` · `DELETE …` | writes or removes one value. A stored value stands in for the environment variable of the same name |
| `GET /api/console/audit` | what was done here, newest first, a page at a time and filtered by kind. Never a value: a secret's name is not its value |
| `GET /api/console/accounts` | the accounts of this deployment, with nothing that could verify a password |
| `PUT /api/console/accounts/{user}` | creates one or replaces its scope and password. A password is generated unless one is given, and a generated one is in the response because that is the only time it exists in readable form |
| `DELETE /api/console/accounts/{user}` | removes one, and the session it holds stops working on its next request: every request reads the account back. Refused for the account asking, and for the last one that sees every unit: undoing either needs a shell on the host |

| `GET /api/console/setup` · `POST …` | whether this deployment has an account yet, and the claim that makes the first one. The only two that answer without a session |

Every one but those last two answers 403 to a session that does not see every
unit. Sign-in is the same cookie the dashboard uses: one origin, one session.
