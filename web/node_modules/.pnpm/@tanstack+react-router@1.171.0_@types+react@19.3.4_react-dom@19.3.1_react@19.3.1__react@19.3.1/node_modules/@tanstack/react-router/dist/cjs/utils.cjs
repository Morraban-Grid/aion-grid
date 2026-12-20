"use client";
const require_runtime = require("./_virtual/_rolldown/runtime.cjs");
let react = require("react");
react = require_runtime.__toESM(react, 1);
let _tanstack_router_core_isServer = require("@tanstack/router-core/isServer");
// src/utils.ts
/**
* React.use if available (React 19+), undefined otherwise.
*/
var reactUse = "use" in react ? react.use : void 0;
var useLayoutEffect = _tanstack_router_core_isServer.isServer ?? typeof window === "undefined" ? react.useEffect : react.useLayoutEffect;
exports.reactUse = reactUse;
exports.useLayoutEffect = useLayoutEffect;

//# sourceMappingURL=utils.cjs.map