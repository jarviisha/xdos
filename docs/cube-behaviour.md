# How the pinned Cube version behaves

What was found by running `cubejs/cube:v1.7.36` with `CUBEJS_DEV_MODE=false`, and what
the semantic layer does because of it. Check these again before moving the pinned version:
each is a behaviour this project depends on, not one Cube promises.

## Scope is injected only for the cubes a query touches

Injecting a filter for a cube that is absent from the query neither errors nor is ignored.
Cube pulls that cube into the query as a `LEFT JOIN`:

```sql
SELECT sum("sales".net_amount) FROM core.fact_sales_line AS "sales"
LEFT JOIN core.fact_shipment AS "shipments" ON "sales".order_id = "shipments".order_id
WHERE ("sales".branch_id = $1) AND ("shipments".branch_id = $2)
```

An order with two shipment rows then counts its money twice, with HTTP 200 and no warning.
`queryRewrite` in `cube/scope.js` therefore filters the touched cubes only.

## Confirmed behaviours

| Behaviour | Consequence here |
|---|---|
| A cube named only in `timeDimensions[].dimension` is seen only if the member collector walks that list | `collectMembers` walks it; skipping it would leak that cube |
| Throwing inside `queryRewrite` returns HTTP 500 with no data | Refusing a query is fail-closed |
| Filters appended at top level are AND-ed with the client's own `and`/`or` groups | A client filter cannot widen the scope |
| A dimension and a measure in one boolean condition are rejected | Mixed conditions fail loudly |
| Cube Store is required outside development mode: it is the queue and cache driver too | The `cube-store` container is mandatory |
| The default `cacheMode` serves a stale number while refreshing behind it | Freshness comes from `/api/meta`, never from a query having answered |
| A declared join between two facts fans the measure out | Fact cubes join to dimension cubes only |
| `cube.js` refuses to start on an option it does not recognise | It exports exactly the hooks; everything else lives in `scope.js` |
| A cube that declares a join needs a primary key | Every joined cube declares one |
| A query naming two facts with only shared dimensions runs one query per fact and merges them | Sound, because each side is aggregated alone; still never declare the join |
| A single-day `dateRange` reaches `queryRewrite` widened to the whole day | The snapshot guard compares the ends as days |

## Pre-aggregations

None is declared. Before declaring one, settle all of these:

- **Something must build it.** In production mode a query that matches an unbuilt rollup
  is refused with HTTP 400; it does not fall through to Postgres. That takes a refresh
  worker or `CUBEJS_PRE_AGGREGATIONS_BUILDER=true`. The refresh context it runs under is
  already declared.
- **It must carry the scope dimension.** Otherwise only scoped users miss it.
- **It cannot serve a distinct count.** Counts per day do not add up to a count per month.
- **It adds staleness `/api/meta` does not describe.**

The trigger is a measurement: a query approaching a second on the hardware that serves.
Year-to-date queries on `GeneralLedger` scan the whole ledger, so look there first.

## Operating notes

- With Cube Store down, a query hangs for nearly two minutes before it fails. With no
  rollup declared, wiping the store loses only a cache.
- Never share one Cube Store between two databases. The result cache is keyed on the SQL
  text and the refresh key, so one database can answer with the other's figures.
- Open-source Cube Store does not replicate: one node down is the store down.
- The default Cube Store build needs AVX2. Set `CUBESTORE_TAG=v1.7.36-non-avx` on a CPU
  without it.
