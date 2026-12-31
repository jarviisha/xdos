const test = require('node:test');
const assert = require('node:assert');

const {
  queryRewrite,
  contextToAppId,
  scheduledRefreshContexts,
  collectMembers,
  parseScope,
  SCOPED_CUBES,
  SNAPSHOT_CUBES,
} = require('./scope.js');

// The scope table is empty until the first fact cube exists. These tests fill
// it for the duration of a case, so the mechanism is covered before there is
// anything to lose by getting it wrong.
function withScopedCubes(entries, fn) {
  const saved = { ...SCOPED_CUBES };
  for (const key of Object.keys(SCOPED_CUBES)) delete SCOPED_CUBES[key];
  Object.assign(SCOPED_CUBES, entries);
  try {
    return fn();
  } finally {
    for (const key of Object.keys(SCOPED_CUBES)) delete SCOPED_CUBES[key];
    Object.assign(SCOPED_CUBES, saved);
  }
}

const scoped = { Sales: 'Sales.branch_id', Purchases: 'Purchases.branch_id' };

test('a token with no scope is refused', () => {
  assert.throws(() => queryRewrite({ measures: ['Sales.net_revenue'] }, { securityContext: {} }));
  assert.throws(() => queryRewrite({ measures: ['Sales.net_revenue'] }, {}));
  assert.throws(() => queryRewrite({ measures: ['Sales.net_revenue'] }, { securityContext: { branchScope: '' } }));
});

test('an unrestricted scope adds no filter', () => {
  const query = { measures: ['Sales.net_revenue'] };
  const out = queryRewrite(query, { securityContext: { branchScope: '*' } });
  assert.deepStrictEqual(out.filters, undefined);
});

test('a touched cube is filtered', () => {
  withScopedCubes(scoped, () => {
    const out = queryRewrite(
      { measures: ['Sales.net_revenue'], dimensions: ['Sales.branch_id'] },
      { securityContext: { branchScope: 'BM,NL' } },
    );
    assert.deepStrictEqual(out.filters, [
      { member: 'Sales.branch_id', operator: 'in', values: ['BM', 'NL'] },
    ]);
  });
});

test('a cube the query never touches is left alone', () => {
  withScopedCubes(scoped, () => {
    const out = queryRewrite({ measures: ['Sales.net_revenue'] }, { securityContext: { branchScope: 'BM' } });
    assert.strictEqual(out.filters.length, 1);
    assert.strictEqual(out.filters[0].member, 'Sales.branch_id');
  });
});

test('a cube reached only through a time dimension is filtered', () => {
  withScopedCubes(scoped, () => {
    const out = queryRewrite(
      {
        measures: ['Customers.count'],
        timeDimensions: [{ dimension: 'Sales.revenue_date', granularity: 'month' }],
      },
      { securityContext: { branchScope: 'BM' } },
    );
    assert.deepStrictEqual(out.filters, [
      { member: 'Sales.branch_id', operator: 'in', values: ['BM'] },
    ]);
  });
});

test('a cube named only inside a nested filter is filtered', () => {
  withScopedCubes(scoped, () => {
    const out = queryRewrite(
      {
        measures: ['Customers.count'],
        filters: [{ or: [{ and: [{ member: 'Purchases.supplier_id', operator: 'equals', values: ['S1'] }] }] }],
      },
      { securityContext: { branchScope: 'BM' } },
    );
    const injected = out.filters.filter((f) => f.member === 'Purchases.branch_id');
    assert.strictEqual(injected.length, 1);
  });
});

test('the client filter survives alongside the injected one', () => {
  withScopedCubes(scoped, () => {
    const clientFilter = { or: [{ member: 'Sales.currency', operator: 'equals', values: ['VND'] }] };
    const out = queryRewrite(
      { measures: ['Sales.net_revenue'], filters: [clientFilter] },
      { securityContext: { branchScope: 'BM' } },
    );
    assert.strictEqual(out.filters.length, 2);
    assert.deepStrictEqual(out.filters[0], clientFilter);
    assert.strictEqual(out.filters[1].member, 'Sales.branch_id');
  });
});

test('an undefined filter list does not break the query', () => {
  withScopedCubes(scoped, () => {
    const out = queryRewrite({ dimensions: ['Sales.branch_id'] }, { securityContext: { branchScope: 'BM' } });
    assert.strictEqual(out.filters.length, 1);
  });
});

test('collectMembers reaches every part of a query', () => {
  const members = collectMembers({
    measures: ['Sales.net_revenue'],
    dimensions: ['Customers.channel'],
    segments: ['Sales.domestic'],
    timeDimensions: [{ dimension: 'Sales.revenue_date', granularity: 'day' }],
    filters: [{ and: [{ or: [{ member: 'Items.category', operator: 'set' }] }] }],
  });
  assert.deepStrictEqual(new Set(members.map((m) => m.split('.')[0])), new Set(['Sales', 'Customers', 'Items']));
});

test('a scope with spaces around its entries still filters on the entries', () => {
  withScopedCubes(scoped, () => {
    const out = queryRewrite(
      { measures: ['Sales.net_revenue'] },
      { securityContext: { branchScope: 'BM, NL ' } },
    );
    assert.deepStrictEqual(out.filters[0].values, ['BM', 'NL']);
  });
});

test('a scope that lists nothing is refused', () => {
  for (const branchScope of [' ', ',', ' , , ']) {
    assert.throws(() => queryRewrite({ measures: ['Sales.x'] }, { securityContext: { branchScope } }));
  }
});

test('parseScope keeps every entry it is given', () => {
  assert.deepStrictEqual(parseScope('BM'), ['BM']);
  assert.deepStrictEqual(parseScope(' BM ,NL, HN '), ['BM', 'NL', 'HN']);
});

test('a member naming an inherited property matches no scoped cube', () => {
  withScopedCubes(scoped, () => {
    for (const member of ['constructor.x', 'toString.x', '__proto__.x', 'hasOwnProperty.x']) {
      const out = queryRewrite({ measures: [member] }, { securityContext: { branchScope: 'BM' } });
      assert.deepStrictEqual(out.filters, [], `${member} reached the scope table`);
    }
  });
});

test('the app id needs a tenant', () => {
  assert.strictEqual(contextToAppId({ securityContext: { tenant: 'acme' } }), 'app_acme');
  assert.throws(() => contextToAppId({ securityContext: {} }));
  assert.throws(() => contextToAppId({}));
});

// The background refresh reads the tenant from the environment; each case sets
// it for its own duration and puts back whatever was there.
async function withTenant(tenant, fn) {
  const saved = process.env.XDOS_TENANT;
  if (tenant === undefined) delete process.env.XDOS_TENANT;
  else process.env.XDOS_TENANT = tenant;
  try {
    return await fn();
  } finally {
    if (saved === undefined) delete process.env.XDOS_TENANT;
    else process.env.XDOS_TENANT = saved;
  }
}

test('the background refresh runs as the deployment tenant, unrestricted', async () => {
  const contexts = await withTenant('acme', () => scheduledRefreshContexts());
  assert.deepStrictEqual(contexts, [{ securityContext: { tenant: 'acme', branchScope: '*' } }]);
});

test('the refresh context lands in the same app id and passes the same guards as a token', async () => {
  const [context] = await withTenant('acme', () => scheduledRefreshContexts());
  assert.strictEqual(contextToAppId(context), contextToAppId({ securityContext: { tenant: 'acme' } }));
  withScopedCubes(scoped, () => {
    const query = { measures: ['Sales.net_revenue'] };
    assert.deepStrictEqual(queryRewrite({ ...query }, context), query);
  });
});

test('the background refresh refuses to run without a tenant', async () => {
  await assert.rejects(withTenant(undefined, () => scheduledRefreshContexts()), /XDOS_TENANT/);
  await assert.rejects(withTenant('', () => scheduledRefreshContexts()), /XDOS_TENANT/);
});

// The snapshot table is filled per case the same way as the scope table.
function withSnapshotCubes(entries, fn) {
  const saved = { ...SNAPSHOT_CUBES };
  for (const key of Object.keys(SNAPSHOT_CUBES)) delete SNAPSHOT_CUBES[key];
  Object.assign(SNAPSHOT_CUBES, entries);
  try {
    return fn();
  } finally {
    for (const key of Object.keys(SNAPSHOT_CUBES)) delete SNAPSHOT_CUBES[key];
    Object.assign(SNAPSHOT_CUBES, saved);
  }
}

const snapshots = { CashBalances: 'CashBalances.snapshot_date' };
const unrestricted = { securityContext: { branchScope: '*' } };
const restricted = { securityContext: { branchScope: 'BM' } };

test('a snapshot cube summed across snapshots is refused, whatever the scope', () => {
  withSnapshotCubes(snapshots, () => {
    for (const ctx of [unrestricted, restricted]) {
      assert.throws(() => queryRewrite({ measures: ['CashBalances.balance'] }, ctx), /cannot be summed/);
      assert.throws(
        () =>
          queryRewrite(
            {
              measures: ['CashBalances.balance'],
              timeDimensions: [{ dimension: 'CashBalances.snapshot_date', dateRange: ['2026-01-01', '2026-06-30'] }],
            },
            ctx,
          ),
        /cannot be summed/,
      );
    }
  });
});

test('a granularity coarser than a month can hold two snapshots and is refused', () => {
  withSnapshotCubes(snapshots, () => {
    for (const granularity of ['week', 'quarter', 'year']) {
      assert.throws(
        () =>
          queryRewrite(
            { measures: ['CashBalances.balance'], timeDimensions: [{ dimension: 'CashBalances.snapshot_date', granularity }] },
            unrestricted,
          ),
        /cannot be summed/,
        granularity,
      );
    }
  });
});

test('a snapshot cube broken down by day or month is served', () => {
  withSnapshotCubes(snapshots, () => {
    for (const granularity of ['day', 'month']) {
      const out = queryRewrite(
        { measures: ['CashBalances.balance'], timeDimensions: [{ dimension: 'CashBalances.snapshot_date', granularity }] },
        unrestricted,
      );
      assert.strictEqual(out.filters, undefined);
    }
  });
});

test('a snapshot cube pinned to one snapshot is served', () => {
  withSnapshotCubes(snapshots, () => {
    const pinned = [
      { timeDimensions: [{ dimension: 'CashBalances.snapshot_date', dateRange: ['2026-08-31', '2026-08-31'] }] },
      // As the engine hands it over: a day widened to its first and last instant.
      { timeDimensions: [{ dimension: 'CashBalances.snapshot_date', dateRange: ['2026-08-31T00:00:00.000', '2026-08-31T23:59:59.999'] }] },
      { filters: [{ member: 'CashBalances.snapshot_date', operator: 'equals', values: ['2026-08-31'] }] },
      { filters: [{ member: 'CashBalances.is_current', operator: 'equals', values: ['true'] }] },
      { filters: [{ and: [{ member: 'CashBalances.is_current', operator: 'equals', values: [true] }] }] },
    ];
    for (const shape of pinned) {
      const out = queryRewrite({ measures: ['CashBalances.balance'], ...shape }, unrestricted);
      assert.strictEqual(out.measures[0], 'CashBalances.balance');
    }
  });
});

test('a pin inside an or, or one that lets several snapshots through, does not count', () => {
  withSnapshotCubes(snapshots, () => {
    const unpinned = [
      { filters: [{ or: [{ member: 'CashBalances.is_current', operator: 'equals', values: ['true'] }] }] },
      { filters: [{ member: 'CashBalances.is_current', operator: 'equals', values: ['false'] }] },
      { filters: [{ member: 'CashBalances.snapshot_date', operator: 'equals', values: ['2026-07-31', '2026-08-31'] }] },
      { filters: [{ member: 'CashBalances.snapshot_date', operator: 'inDateRange', values: ['2026-01-01', '2026-08-31'] }] },
      { timeDimensions: [{ dimension: 'CashBalances.snapshot_date', dateRange: ['2026-08-30T00:00:00.000', '2026-08-31T23:59:59.999'] }] },
      { dimensions: ['CashBalances.is_current'] },
    ];
    for (const shape of unpinned) {
      assert.throws(
        () => queryRewrite({ measures: ['CashBalances.balance'], ...shape }, unrestricted),
        /cannot be summed/,
        JSON.stringify(shape),
      );
    }
  });
});

test('a snapshot cube reached only through a filter still has to be pinned', () => {
  withSnapshotCubes(snapshots, () => {
    assert.throws(
      () =>
        queryRewrite(
          {
            measures: ['Accounts.count'],
            filters: [{ member: 'CashBalances.cash_account_code', operator: 'equals', values: ['1111'] }],
          },
          unrestricted,
        ),
      /cannot be summed/,
    );
  });
});

test('a pinned snapshot cube is scoped like any other', () => {
  withSnapshotCubes(snapshots, () => {
    withScopedCubes({ CashBalances: 'CashBalances.branch_id' }, () => {
      const out = queryRewrite(
        { measures: ['CashBalances.balance'], filters: [{ member: 'CashBalances.is_current', operator: 'equals', values: ['true'] }] },
        restricted,
      );
      assert.deepStrictEqual(out.filters[1], { member: 'CashBalances.branch_id', operator: 'in', values: ['BM'] });
    });
  });
});

test('a cube that is not a snapshot cube is untouched by the snapshot rule', () => {
  withSnapshotCubes(snapshots, () => {
    const out = queryRewrite({ measures: ['Sales.net_revenue'] }, unrestricted);
    assert.deepStrictEqual(out, { measures: ['Sales.net_revenue'] });
  });
});
