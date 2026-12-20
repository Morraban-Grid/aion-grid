import { loadServerRoute } from "../load-server.js";
// src/isServer/server.ts
const isServer = process.env.NODE_ENV === "test" ? void 0 : true;
export { isServer, loadServerRoute };

//# sourceMappingURL=server.js.map