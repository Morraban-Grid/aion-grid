import { RouterProvider } from "../RouterProvider.js";
import "react";
import { jsx } from "react/jsx-runtime";
// src/ssr/RouterServer.tsx
function RouterServer(props) {
	return /* @__PURE__ */ jsx(RouterProvider, { router: props.router });
}
export { RouterServer };

//# sourceMappingURL=RouterServer.js.map