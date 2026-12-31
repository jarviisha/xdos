// Configuration for the semantic layer, and nothing else.
//
// The three hooks come from scope.js. Keeping this file to exactly what the
// semantic layer accepts is not tidiness: it validates these options strictly
// and refuses to start if one it does not recognise appears here, which is how
// a helper exported for a test once stopped the whole service from booting.
const { contextToAppId, queryRewrite, scheduledRefreshContexts } = require('./scope');

module.exports = { contextToAppId, queryRewrite, scheduledRefreshContexts };
