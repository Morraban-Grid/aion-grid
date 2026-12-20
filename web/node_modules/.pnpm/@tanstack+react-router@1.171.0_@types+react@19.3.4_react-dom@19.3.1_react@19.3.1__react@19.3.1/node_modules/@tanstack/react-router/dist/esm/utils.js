"use client";
import * as React$1 from "react";
import { isServer } from "@tanstack/router-core/isServer";
// src/utils.ts
/**
* React.use if available (React 19+), undefined otherwise.
*/
var reactUse = "use" in React$1 ? React$1.use : void 0;
var useLayoutEffect = isServer ?? typeof window === "undefined" ? React$1.useEffect : React$1.useLayoutEffect;
export { reactUse, useLayoutEffect };

//# sourceMappingURL=utils.js.map