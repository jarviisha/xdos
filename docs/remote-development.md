# Developing against a remote host

The database, dbt and Cube are the heavy part. They run on a host, and your machine runs
the api and the pages.

```
your machine                         host
  xdos serve  ──── ssh tunnel ────►  Postgres     127.0.0.1:15432
  cockpit (vite) ─────────────────►  Cube         127.0.0.1:14000
  deploy/dev dbt ─── rsync, ssh ──►  dbt, beside its database
```

Neither port is open to the network: reaching one takes an ssh account on the host.

## The host, once

1. Make a folder for the stack, `~/xdos-dev` by default, and put a filled-in `.env` in it
   (from `.env.example`) with these added:

   ```
   COMPOSE_PROJECT_NAME=xdos-dev
   COMPOSE_FILE=docker-compose.yml:deploy/dev.compose.yml
   ```

   `XDOS_DOMAIN` can be any value: the edge is not started here. Set `CUBESTORE_TAG` if the
   CPU has no AVX2.
2. From your machine: `deploy/dev image`, then `deploy/dev compose up -d`.

## Your machine, once

Copy the host's `.env` to the root of the checkout and change what differs. The keys have
to stay the same as the host's: Cube verifies tokens your api signs, and the stored
credentials are sealed with `XDOS_SECRET_KEY`.

```
XDOS_DEV_HOST=<the host, as ssh names it>
XDOS_DATABASE_URL=postgres://USER:PASSWORD@127.0.0.1:15432/DATABASE
XDOS_CUBE_URL=http://127.0.0.1:14000
XDOS_LISTEN=127.0.0.1:8080
```

Remove the `COMPOSE_*` lines. Quote a value that holds spaces or `$`: the file is read by a
shell here.

## Day to day

```bash
deploy/dev tunnel                      # leave it open
deploy/dev api                         # the api, on :8080
XDOS_BACKEND=http://127.0.0.1:8080 npm --prefix console run dev
                                       # the cockpit proxies /api to :8080, /cubejs-api to :14000

deploy/dev dbt                         # a whole build
deploy/dev dbt build --select fact_sales_line+
deploy/dev cube                        # after changing cube/
```

- Change a column Cube reads: `deploy/dev dbt` first, then `deploy/dev cube`.
- Change Go that the build uses (`internal/dbtgen`, `internal/contract`, `cmd/xdos`):
  `deploy/dev image`. The dbt image carries its own copy of the binary.
- The api applies `internal/db/schema.sql` when it starts, so starting it on a branch that
  changes the schema changes the shared database.
- One database means one developer at a time in `stg` and `core`.
- A build remakes every table from `raw.records`. On a database that holds only copied
  `stg` and `core` tables, a whole build empties them.
