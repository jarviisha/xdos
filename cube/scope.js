// The query rules for the semantic layer: which rows a token may see, and
// which shapes of query the model can answer correctly. The scope logic is
// one of the two places that decide who can see which rows, and the only one
// on the path the browser app uses.
//
// It is separate from cube.js because the semantic layer validates its
// configuration strictly and refuses to start when that file exports anything
// it does not recognise. Everything here that exists for tests and for
// `xdos rls verify` would have been exactly that.

// Every cube built on a fact table, with the dimension its scope filter goes
// on. A fact cube missing from this table is served unfiltered to everyone.
//
// Each new fact cube adds one line here, next to the cubes themselves rather
// than in another file, so that the omission is visible in the same review as
// the addition.
const SCOPED_CUBES = {
  Sales: 'Sales.branch_id',
  GeneralLedger: 'GeneralLedger.branch_id',
  SalesOrders: 'SalesOrders.branch_id',
  CashMovements: 'CashMovements.branch_id',
  CashBalances: 'CashBalances.branch_id',
  Targets: 'Targets.branch_id',
  Receivables: 'Receivables.branch_id',
  ReceivablesAging: 'ReceivablesAging.branch_id',
  Payables: 'Payables.branch_id',
  PayablesAging: 'PayablesAging.branch_id',
  InventoryBalances: 'InventoryBalances.branch_id',
  InventoryMovements: 'InventoryMovements.branch_id',
  Purchases: 'Purchases.branch_id',
  // A dimension, not a fact, and scoped anyway: it carries the branch, and
  // the list of every branch's warehouses is the list of every branch.
  Warehouses: 'Warehouses.branch_id',
  // The units themselves: the list a picker offers is the list of every
  // branch a token may see, and nothing more.
  Branches: 'Branches.branch_id',
};

// Every cube built on a snapshot table — a balance or an aging at each month
// end — with the dimension that says which snapshot a row belongs to. Summing
// such a cube across snapshots is not an aggregate but a multiplication: a
// year of month-end cash balances added together is twelve times the cash,
// and it arrives with a success status. The engine has no measure type that
// knows this, so the query is checked instead: one that touches a snapshot
// cube must pin a single snapshot or break the result down so that no bucket
// holds two. Anything else is refused.
//
// Like the scope table, one line per cube, next to the cube it protects.
const SNAPSHOT_CUBES = {
  CashBalances: 'CashBalances.snapshot_date',
  ReceivablesAging: 'ReceivablesAging.snapshot_date',
  PayablesAging: 'PayablesAging.snapshot_date',
  InventoryBalances: 'InventoryBalances.snapshot_date',
};

// Granularities at which no bucket can hold two snapshots. Snapshots fall on
// month ends and on today, so a month holds one of them; a week can hold a
// month end and today together when the month turns mid-week, and a quarter
// or a year always holds several.
const ONE_SNAPSHOT_PER_BUCKET = new Set(['day', 'month']);

// collectMembers gathers every cube a query touches.
//
// Filters nest, and a time dimension can point at a cube the query never names
// anywhere else. Collecting only measures and dimensions would miss this, and
// the result is not an error but a number aggregated over rows the user may
// not see:
//
//   { measures: ['Customers.count'],
//     timeDimensions: [{ dimension: 'Sales.revenue_date', granularity: 'month' }] }
function collectMembers(query) {
  const out = [];
  const walkFilters = (filters = []) => {
    for (const f of filters) {
      if (f.member) out.push(f.member);
      if (f.and) walkFilters(f.and);
      if (f.or) walkFilters(f.or);
    }
  };
  out.push(...(query.measures ?? []));
  out.push(...(query.dimensions ?? []));
  out.push(...(query.segments ?? []));
  out.push(...(query.timeDimensions ?? []).map((td) => td.dimension));
  walkFilters(query.filters);
  return out;
}

// parseScope turns the token's scope into the list a filter can use.
//
// Whitespace is stripped rather than trusted: a scope of 'BM, NL' would
// otherwise filter on ' NL', which matches no row and no error. The account
// store refuses such a scope, and this is the second place it cannot get
// through.
function parseScope(scope) {
  const values = scope.split(',').map((s) => s.trim()).filter(Boolean);
  if (values.length === 0) {
    throw new Error('token scope is empty');
  }
  return values;
}

const contextToAppId = ({ securityContext }) => {
  // Guarded like the scope below. Without it a context with no tenant yields
  // the app id `app_undefined`, a separate compilation namespace from the one
  // serving real queries, and nothing says so.
  const tenant = securityContext?.tenant;
  if (!tenant) {
    throw new Error('token carries no tenant');
  }
  return `app_${tenant}`;
};

// pinsOneSnapshot says whether a query on a snapshot cube can only ever add
// rows from the same snapshot into one number.
//
// Four shapes qualify: a time dimension on the snapshot date at a granularity
// fine enough that one bucket holds one snapshot; a time dimension whose date
// range is a single day; an equality filter on the snapshot date; or a filter
// that keeps only the current snapshot. A filter inside an `or` does not
// count, because the other branch may let every snapshot through.
const sameDay = (a, b) => String(a).slice(0, 10) === String(b).slice(0, 10);

function pinsOneSnapshot(query, cube, dateMember) {
  const currentMember = `${cube}.is_current`;

  for (const td of query.timeDimensions ?? []) {
    if (td.dimension !== dateMember) continue;
    if (ONE_SNAPSHOT_PER_BUCKET.has(td.granularity)) return true;
    // The engine has already widened a day to its first and last instant
    // by the time the query arrives here, so the ends are compared as days.
    const range = td.dateRange;
    if (Array.isArray(range) && range.length === 2 && sameDay(range[0], range[1])) return true;
  }

  const pinnedBy = (filters = []) =>
    filters.some((f) => {
      if (f.and) return pinnedBy(f.and);
      if (f.member === dateMember && f.operator === 'equals' && f.values?.length === 1) return true;
      if (f.member === currentMember && f.operator === 'equals' && f.values?.length === 1 && String(f.values[0]) === 'true') return true;
      return false;
    });
  return pinnedBy(query.filters);
}

const queryRewrite = (query, { securityContext }) => {
  const scope = securityContext?.branchScope;

  // A token without a scope is refused, never treated as unrestricted. The
  // exception is not swallowed: the request fails with no data, which is the
  // only safe reading of a credential this service cannot interpret.
  if (!scope) {
    throw new Error('token carries no scope');
  }

  const touched = new Set(collectMembers(query).map((m) => m.split('.')[0]));

  // Before the scope, and for every scope: the unrestricted token is exempt
  // from the branch filter, not from arithmetic.
  for (const cube of touched) {
    if (Object.hasOwn(SNAPSHOT_CUBES, cube) && !pinsOneSnapshot(query, cube, SNAPSHOT_CUBES[cube])) {
      throw new Error(
        `${cube} holds one row per snapshot and cannot be summed across them: ` +
          `break the query down by ${SNAPSHOT_CUBES[cube]} at day or month granularity, ` +
          `or filter it to one snapshot`,
      );
    }
  }

  if (scope === '*') return query;

  // Not always initialised by the caller, and pushing onto undefined throws.
  query.filters = query.filters ?? [];

  const values = parseScope(scope);

  // Filters go only on cubes the query already touches. Injecting one for an
  // absent cube is neither rejected nor ignored: the engine pulls that cube in
  // as a left join, and a one-to-many join multiplies the measure. The wrong
  // number then arrives with a success status and no warning, which is worse
  // than a slow query or an error.
  for (const cube of touched) {
    // hasOwn, not a plain lookup: cube names come from the client, and
    // `constructor` or `toString` would otherwise read off the prototype chain
    // and push a function where a member name belongs.
    if (Object.hasOwn(SCOPED_CUBES, cube)) {
      query.filters.push({
        member: SCOPED_CUBES[cube],
        operator: 'in',
        values,
      });
    }
  }
  return query;
};

// The contexts the background refresh runs under. That refresh has no request
// behind it and so no token; with the app id derived from the tenant above, it
// would otherwise run with an empty context, be refused by the tenant guard,
// and build nothing — quietly, because no request is waiting on it. The engine
// warns about exactly this at startup when the hook is absent.
//
// One context per deployment: its tenant, unrestricted. A rollup is built once
// per tenant and the branch filter is applied on top of it at query time, so
// the scope here is the unrestricted one and never a list of branches — a
// rollup built under a narrower scope would answer the wrong number to
// everyone outside it.
//
// The tenant comes from the same setting the token signer reads, which is what
// keeps the app id a refresh builds under equal to the one a query runs under.
const scheduledRefreshContexts = async () => {
  const tenant = process.env.XDOS_TENANT;
  if (!tenant) {
    throw new Error('XDOS_TENANT is not set: the background refresh has no tenant to run as');
  }
  return [{ securityContext: { tenant, branchScope: '*' } }];
};

module.exports = {
  contextToAppId,
  queryRewrite,
  scheduledRefreshContexts,
  SCOPED_CUBES,
  SNAPSHOT_CUBES,
  collectMembers,
  parseScope,
  pinsOneSnapshot,
};
