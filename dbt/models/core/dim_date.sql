-- One row per calendar day, from the history start in cfg_calendar to two
-- years past today. Fiscal periods come from the same seed, so a deployment
-- whose year starts in July changes one row rather than every report.
{{ config(materialized='table', indexes=[{'columns': ['date_day'], 'unique': true}]) }}

with cfg as (
    select
        (select value::int  from {{ ref('cfg_calendar') }} where key = 'fiscal_year_start_month') as fy_start_month,
        (select value::int  from {{ ref('cfg_calendar') }} where key = 'week_start_dow')          as week_start_dow,
        (select value::date from {{ ref('cfg_calendar') }} where key = 'history_start')           as history_start
),

day as (
    select d::date as date_day
    from cfg,
         generate_series(cfg.history_start, (current_date + interval '2 years')::date, interval '1 day') d
)

select
    date_day,
    extract(year from date_day)::int                                      as year,
    extract(quarter from date_day)::int                                   as quarter,
    extract(month from date_day)::int                                     as month,
    date_trunc('month', date_day)::date                                   as month_start,
    (date_trunc('month', date_day) + interval '1 month - 1 day')::date    as month_end,
    date_day = (date_trunc('month', date_day) + interval '1 month - 1 day')::date as is_month_end,
    -- ISO day of week, 1 = Monday, shifted so the configured start day is 1.
    ((extract(isodow from date_day)::int - cfg.week_start_dow + 7) % 7) + 1 as day_of_week,
    (date_day - ((extract(isodow from date_day)::int - cfg.week_start_dow + 7) % 7))::date as week_start,
    -- Fiscal year is named by the calendar year it ends in.
    case when extract(month from date_day)::int >= cfg.fy_start_month
         then extract(year from date_day)::int + case when cfg.fy_start_month = 1 then 0 else 1 end
         else extract(year from date_day)::int end                        as fiscal_year,
    ((extract(month from date_day)::int - cfg.fy_start_month + 12) % 12) + 1 as fiscal_period,
    (((extract(month from date_day)::int - cfg.fy_start_month + 12) % 12) / 3) + 1 as fiscal_quarter,
    date_day <= current_date                                              as is_past_or_today
from day, cfg
