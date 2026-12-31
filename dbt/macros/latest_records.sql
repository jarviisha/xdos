{#
  The rows of one entity as the source last asserted them: one per external
  id, from the most recent scan that finished. Every staging model over
  collected data begins this way, and the rules it encodes are all about
  silence.

  Only rows the last successful complete scan still saw. The source publishes
  no tombstones, so a record that has been deleted simply stops appearing,
  and the only evidence of its absence is that a walk known to be complete
  did not return it. No successful scan means no rows, not stale ones.

  Only rows that scan could have seen. A later walk that failed halfway, or
  is still running while this builds, has written some of what it found:
  rows it re-asserted carry a newer fetched_at and stay — they were there
  when the complete scan ran — but a row it was first to write was not, and
  first_seen_at is never updated, so it is what tells the two apart. Without
  it a build read the complete scan and half of the next one together.

  Only scans complete when the build began. The build passes scans_as_of, read
  from the database at its preparation step, and every model in it pins the
  same scan; a walk finishing between two models of one build is otherwise
  read by the second and not the first, and a line joins to a header the
  other model never saw. Without the variable — the fixtures, a build run by
  hand — the newest complete scan is taken.

  Only the newest row per id. Raw storage is append-only, so a record edited
  three times has three rows, and without this every join in core fans out.
  The key alone is selected first and the payload fetched by primary key
  afterwards: sorting payloads with their keys is an external merge sort on a
  table of this size, and minutes instead of seconds.

  The pattern may name a set of entities — 'inventory.%' for a report that is
  collected one branch at a time — and the id is then unique per entity, not
  across them, because the same key is reported under each branch.
#}
{% macro latest_records(entity_pattern) %}
    with scan as (
        select distinct on (entity) entity, started_at, finished_at
        from {{ source('raw', 'sync_log') }}
        where entity like '{{ entity_pattern }}'
          and status = 'ok'
          {%- if var('scans_as_of', none) %}
          and finished_at <= '{{ var("scans_as_of") }}'::timestamptz
          {%- endif %}
        order by entity, started_at desc
    ),
    latest as (
        select distinct on (r.entity, r.external_id) r.id
        from {{ source('raw', 'records') }} r
        join scan on scan.entity = r.entity
                 and r.fetched_at >= scan.started_at
                 and r.first_seen_at <= scan.finished_at
        where r.source = '{{ var("source") }}'
          and r.entity like '{{ entity_pattern }}'
        order by r.entity, r.external_id, r.fetched_at desc
    )
    select r.entity, r.external_id, r.payload, r.fetched_at
    from {{ source('raw', 'records') }} r
    join latest on latest.id = r.id
{% endmacro %}
