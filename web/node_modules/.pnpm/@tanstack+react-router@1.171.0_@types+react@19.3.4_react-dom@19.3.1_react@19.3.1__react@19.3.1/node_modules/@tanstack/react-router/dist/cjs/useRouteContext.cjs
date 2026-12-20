const require_useMatch = require("./useMatch.cjs");
// src/useRouteContext.ts
/**
* Read and select the current route's context with type-safety.
*
* Options:
* - `from`/`strict`: Choose which route's context to read and strictness
* - `select`: Map the route context to a derived value
* - `structuralSharing`: Enable structural sharing for stable references
*
* @returns The route context (or selected value) for the matched route.
* @link https://tanstack.com/router/latest/docs/framework/react/api/router/useRouteContextHook
*/
function useRouteContext(opts) {
	return require_useMatch.useMatch({
		...opts,
		select: (match) => opts.select ? opts.select(match.context) : match.context
	});
}
exports.useRouteContext = useRouteContext;

//# sourceMappingURL=useRouteContext.cjs.map