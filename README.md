# xdos

A read-only analytics layer that puts an executive cockpit on top of an ERP. It collects a
business system's records, fits them to one fixed model, and serves the figures through a
semantic layer: profit and loss, sales, cash, receivables, payables, orders and stock.

```
ERP (REST, SQL Server)
  → xdos etl      copies records byte for byte
  → raw.records   Postgres, append-only
  → dbt           staging contract, then the fixed core model
  → Cube          measures, and who may see which unit
  → Caddy         one origin: /api, /cubejs-api, /console, the cockpit
```

- The model is fixed and sources are made to fit it. A new ERP is a configuration and
  staging SQL, never a change to the model.
- One deployment serves one company, with its own database. Everything it differs by, its
  source, credentials and business rules, lives there and is edited from the console.
- A figure that cannot be computed is absent, not zero.

The model's defaults, the interface and part of the documentation are Vietnamese, and the
example account map follows the Vietnamese chart of accounts.

## Try the model

The fixtures are complete made-up companies written as inline rows, so the whole model
builds without an ERP. You need Go, Postgres 16 or later, and dbt (`dbt-core` 1.12,
`dbt-postgres` 1.11):

```bash
createdb xdos_fixture
psql -d xdos_fixture -f internal/db/schema.sql
cd dbt
SOURCE=fixture DBT_PROFILES_DIR=. \
  XDOS_DATABASE_URL=postgres://USER:PASSWORD@localhost:5432/xdos_fixture dbt build
```

## Run a deployment

```bash
cp .env.example .env                 # then fill it in
npm --prefix console ci && npm --prefix console run build
docker compose up -d
```

Open `/console/` and claim the deployment with the token in the api's log.
[Bringing a source up](docs/onboarding-a-source.md) covers the rest. The cockpit itself is
a separate frontend, `xdos-web`, whose build is unpacked into `web/`. It is not in this
repository; [the API contract](docs/api-contract.md) is what it is built against.

## Develop

```bash
go build ./cmd/xdos
go test ./...                        # storage tests need XDOS_TEST_DATABASE_URL
node --test cube/*.test.js
npm --prefix console run lint
```

Never commit a deployment's data: no recorded responses, account maps, endpoints or
figures from a real company. Examples are made up.

## Documentation

- [Core model](docs/core-model.md): every table, its grain, and the staging contract
- [Business rules](docs/business-rules.md): what a deployment has to decide
- [API contract](docs/api-contract.md): measures, dimensions and endpoints
- [Cube behaviour](docs/cube-behaviour.md): what the pinned version does
- [Credential store](docs/credential-store.md): accounts and sessions
- [Remote development](docs/remote-development.md): database, dbt and Cube on a host, code here
- [Console](console/README.md): the operator's page
- In Vietnamese: [architecture](ARCHITECTURE.vn.md),
  [dbt and Cube overview](docs/dbt-cube-overview.vn.md),
  [data dictionary](docs/dbt-data-dictionary.vn.md)

## License

[MIT](LICENSE). The bundled fonts keep their own license, in `console/public/fonts/OFL.txt`.
