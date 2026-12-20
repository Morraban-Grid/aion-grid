import { useRouter } from "./useRouter.js";
import { ScriptOnce } from "./ScriptOnce.js";
import { jsx } from "react/jsx-runtime";
import { getScrollRestorationScriptForRouter } from "@tanstack/router-core/scroll-restoration-script";
// src/scroll-restoration.tsx
function ScrollRestoration() {
	const router = useRouter();
	const script = getScrollRestorationScriptForRouter(router);
	if (!script) return null;
	return /* @__PURE__ */ jsx(ScriptOnce, { children: script });
}
export { ScrollRestoration };

//# sourceMappingURL=scroll-restoration.js.map