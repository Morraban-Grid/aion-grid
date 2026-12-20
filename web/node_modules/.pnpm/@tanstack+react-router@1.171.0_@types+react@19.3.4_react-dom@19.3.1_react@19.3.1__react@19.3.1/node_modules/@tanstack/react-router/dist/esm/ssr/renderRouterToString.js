import { renderSsrHtmlResponse } from "@tanstack/router-core/ssr/server";
import ReactDOMServer from "react-dom/server";
// src/ssr/renderRouterToString.tsx
var renderRouterToString = async ({ router, responseHeaders, children }) => {
	return renderSsrHtmlResponse({
		router,
		responseHeaders,
		render: () => ReactDOMServer.renderToString(children)
	});
};
export { renderRouterToString };

//# sourceMappingURL=renderRouterToString.js.map