// src/config.ts
const createRouterConfig = (options) => {
	return {
		serializationAdapters: options.serializationAdapters,
		defaultSsr: options.defaultSsr
	};
};
exports.createRouterConfig = createRouterConfig;

//# sourceMappingURL=config.cjs.map