const require_opaque_reference = require("./opaque-reference-CNq1dgY8.cjs");
const require_error = require("./error-BuYP_iBj.cjs");
const require_validate_json = require("./validate-json-Cx_uRoWc.cjs");
const require_parser = require("./parser-CoIo-Hoj.cjs");
//#region src/core/utils/promise-to-result.ts
async function promiseToResult(current) {
	try {
		return [1, await current];
	} catch (e) {
		return [0, e];
	}
}
//#endregion
//#region src/core/context/order-nodes.ts
function isNode(value) {
	return typeof value === "object" && value !== null && "t" in value && typeof value.t === "number";
}
/**
* A node with an id defines that id, except a stream event: its id is the one
* of the stream it belongs to, which the stream constructor already defined.
*/
function isDefinition(node) {
	return node.t !== 4 && node.t !== 32 && node.t !== 33 && node.t !== 34 && typeof node.i === "number";
}
function asHolder(value) {
	return value;
}
function visitList(state, list, depth) {
	const holder = asHolder(list);
	for (let i = 0; i < list.length; i++) visitSlot(state, holder, i, depth);
}
function visitRecord(state, record, depth) {
	const keys = record.k;
	const values = asHolder(record.v);
	const keyHolder = asHolder(keys);
	for (let i = 0; i < keys.length; i++) {
		if (typeof keys[i] !== "string") visitSlot(state, keyHolder, i, depth);
		visitSlot(state, values, i, depth);
	}
}
function visitMapEntries(state, entries, depth) {
	const keys = asHolder(entries.k);
	const values = asHolder(entries.v);
	for (let i = 0; i < entries.k.length; i++) {
		visitSlot(state, keys, i, depth);
		visitSlot(state, values, i, depth);
	}
}
function isPlainContainer(value) {
	if (typeof value !== "object" || value === null) return false;
	if (Array.isArray(value)) return true;
	const proto = Object.getPrototypeOf(value);
	return proto === Object.prototype || proto === null;
}
function visitPayload(state, container, depth, guard) {
	guard.add(container);
	const holder = asHolder(container);
	for (const key of Object.keys(container)) {
		const descriptor = Object.getOwnPropertyDescriptor(container, key);
		if (!descriptor || !("value" in descriptor)) continue;
		const value = descriptor.value;
		if (typeof value !== "object" || value === null) continue;
		if (state.pluginNodes.has(value)) visitSlot(state, holder, key, depth);
		else if (isPlainContainer(value) && !guard.has(value)) visitPayload(state, value, depth, guard);
	}
}
/**
* The nodes of a plugin payload are the ones the plugin got back from its
* parse context, found by identity: the payload itself, or a value in it. The
* walk goes through plain objects and arrays, reads no getter, and meets the
* nodes in key order. Anything else in the payload is plugin data, even when
* it looks like a node. Two limits: a plugin that copies a node, such as
* `{ ...node }`, hides it from the walk; and a plugin whose `serialize` writes
* its fields in another order than the key order can still meet a reference
* first.
*/
function visitPlugin(state, node, depth) {
	const info = node.s;
	if (typeof info !== "object" || info === null) return;
	if (state.pluginNodes.has(info)) visitSlot(state, asHolder(node), "s", depth);
	else if (isPlainContainer(info)) visitPayload(state, info, depth, /* @__PURE__ */ new Set());
}
/**
* Visits the children of a node in the order the serializer writes them, which
* is also the order the deserializer reads them. A child the deserializer
* never reads, such as a constructor reference, counts at its parent's depth.
*/
function visitChildren(state, node, depth) {
	const next = depth + 1;
	switch (node.t) {
		case 9:
		case 7:
		case 35:
		case 28:
		case 30:
		case 29:
			visitList(state, node.a, next);
			break;
		case 10:
		case 11:
			visitRecord(state, node.p, next);
			break;
		case 13:
		case 14:
			if (node.p) visitRecord(state, node.p, next);
			break;
		case 8:
			visitSlot(state, asHolder(node), "f", depth);
			visitMapEntries(state, node.e, next);
			break;
		case 31:
			visitSlot(state, asHolder(node), "f", depth);
			visitList(state, node.a, next);
			break;
		case 19:
			visitSlot(state, asHolder(node), "f", depth);
			break;
		case 25:
			visitPlugin(state, node, next);
			break;
		case 12:
		case 21:
		case 15:
		case 16:
		case 20:
		case 32:
		case 33:
		case 34:
		case 27: visitSlot(state, asHolder(node), "f", next);
	}
}
function visitSlot(state, holder, key, depth) {
	const current = holder[key];
	if (!isNode(current)) return;
	let node = current;
	let moved = false;
	if (node.t === 4) {
		if (state.indexing || state.seen.has(node.i)) return;
		const slot = state.defs.get(node.i);
		if (!slot) return;
		state.defs.delete(node.i);
		const definition = slot.holder[slot.key];
		slot.holder[slot.key] = node;
		holder[key] = definition;
		if (!isNode(definition)) return;
		node = definition;
		moved = true;
	}
	if (isDefinition(node)) {
		if (state.indexing) {
			if (!state.defs.has(node.i)) state.defs.set(node.i, {
				holder,
				key
			});
		} else state.seen.add(node.i);
	}
	if (moved) state.moving++;
	if (state.moving > 0 && depth > state.depthLimit) throw new require_opaque_reference.SerovalDepthLimitError(state.depthLimit);
	visitChildren(state, node, depth);
	if (moved) state.moving--;
}
/**
* Makes the first place in output order that uses a shared value the one that
* defines it. Two overlapping parses, such as two stream events, can hand the
* definition to a later place and a reference to an earlier one. The
* serializers and the deserializers read the tree in order, so they would meet
* the reference before the value. This swaps the definition with the first
* reference to its id. The definition brings its subtree along. A reference
* inside that subtree to a value not yet defined moves that definition too.
*
* A moved definition sits deeper than before. When that passes `depthLimit`,
* the deserializers reject the tree, so this throws `SerovalDepthLimitError`.
*/
function orderNodes(root, pluginNodes, depthLimit) {
	const state = {
		indexing: true,
		seen: /* @__PURE__ */ new Set(),
		defs: /* @__PURE__ */ new Map(),
		pluginNodes,
		depthLimit,
		moving: 0
	};
	const holder = { root };
	visitSlot(state, holder, "root", 0);
	state.indexing = false;
	visitSlot(state, holder, "root", 0);
}
//#endregion
//#region src/core/context/async-parser.ts
function createAsyncParserContext(options) {
	return {
		base: require_parser.createBaseParserContext(options),
		overlapped: false,
		pluginNodes: /* @__PURE__ */ new WeakSet()
	};
}
function ignoreRejection() {}
/**
* A promise gets its rejection handler only when the walk reaches it. While an
* earlier sibling is still pending, a later one that rejects would be an
* unhandled rejection, which ends a Node.js process by default. Mark the
* promises among the children as handled before walking them.
*/
function handleChildPromises(values) {
	for (const value of values) if (value instanceof Promise) Promise.prototype.then.call(value, void 0, ignoreRejection);
}
async function parseItems(ctx, depth, current) {
	require_parser.assertArrayHoles(current);
	const len = current.length;
	const nodes = new Array(len);
	const values = new Array(len);
	const present = new Array(len);
	let i = 0;
	try {
		for (; i < len; i++) {
			present[i] = i in current;
			if (present[i]) values[i] = current[i];
		}
		handleChildPromises(values);
		for (i = 0; i < len; i++) {
			let node;
			if (present[i]) {
				node = parseValueAsync(ctx, depth, values[i]);
				nodes[i] = node instanceof Promise ? await node : node;
			} else nodes[i] = 0;
		}
	} catch (error) {
		throw require_parser.addErrorPath(error, i);
	}
	return nodes;
}
async function parseArray$1(ctx, depth, id, current) {
	return require_parser.createArrayNode(id, current, await parseItems(ctx, depth, current));
}
/**
* The values behind the iterator symbols get the symbol as their path
* segment, as in `$.items["Symbol.iterator"][2]`.
*/
async function parseIteratorEntry$1(ctx, depth, properties) {
	try {
		return await parseAsync(ctx, depth, require_opaque_reference.createSequenceFromIterable(properties));
	} catch (error) {
		throw require_parser.addErrorPath(error, "Symbol.iterator");
	}
}
async function parseAsyncIteratorEntry$1(ctx, depth, properties) {
	try {
		return await parseAsyncIterable$1(ctx, depth, properties);
	} catch (error) {
		throw require_parser.addErrorPath(error, "Symbol.asyncIterator");
	}
}
async function parseProperties$1(ctx, depth, properties) {
	const keys = Object.keys(properties);
	const len = keys.length;
	const keyNodes = new Array(len);
	const valueNodes = new Array(len);
	const values = new Array(len);
	let i = 0;
	try {
		for (; i < len; i++) values[i] = properties[keys[i]];
		handleChildPromises(values);
		for (i = 0; i < len; i++) {
			keyNodes[i] = require_opaque_reference.serializeString(keys[i]);
			const node = parseValueAsync(ctx, depth, values[i]);
			valueNodes[i] = node instanceof Promise ? await node : node;
		}
	} catch (error) {
		throw require_parser.addErrorPath(error, keys[i]);
	}
	if (require_opaque_reference.SYM_ITERATOR in properties) {
		keyNodes.push(require_parser.parseWellKnownSymbol(ctx.base, require_opaque_reference.SYM_ITERATOR));
		valueNodes.push(require_parser.createIteratorFactoryInstanceNode(28, require_parser.parseIteratorFactory(ctx.base), await parseIteratorEntry$1(ctx, depth, properties)));
	}
	if (require_opaque_reference.SYM_ASYNC_ITERATOR in properties) {
		keyNodes.push(require_parser.parseWellKnownSymbol(ctx.base, require_opaque_reference.SYM_ASYNC_ITERATOR));
		valueNodes.push(require_parser.createIteratorFactoryInstanceNode(30, require_parser.parseAsyncIteratorFactory(ctx.base), await parseAsyncIteratorEntry$1(ctx, depth, properties)));
	}
	if (require_opaque_reference.SYM_TO_STRING_TAG in properties) {
		keyNodes.push(require_parser.parseWellKnownSymbol(ctx.base, require_opaque_reference.SYM_TO_STRING_TAG));
		valueNodes.push(require_parser.createStringNode(properties[require_opaque_reference.SYM_TO_STRING_TAG]));
	}
	if (require_opaque_reference.SYM_IS_CONCAT_SPREADABLE in properties) {
		keyNodes.push(require_parser.parseWellKnownSymbol(ctx.base, require_opaque_reference.SYM_IS_CONCAT_SPREADABLE));
		valueNodes.push(properties[require_opaque_reference.SYM_IS_CONCAT_SPREADABLE] ? require_parser.TRUE_NODE : require_parser.FALSE_NODE);
	}
	return {
		k: keyNodes,
		v: valueNodes
	};
}
async function parsePlainObject$1(ctx, depth, id, current, empty) {
	return require_parser.createObjectNode(id, current, empty, await parseProperties$1(ctx, depth, current));
}
async function parseBoxed$1(ctx, depth, id, current) {
	try {
		const node = parseValueAsync(ctx, depth, current.valueOf());
		return require_parser.createBoxedNode(id, node instanceof Promise ? await node : node);
	} catch (error) {
		throw require_parser.addErrorPath(error, "valueOf");
	}
}
async function parseView$1(ctx, depth, type, id, current) {
	const view = require_parser.getArrayBufferView(ctx.base, current, type === 20);
	try {
		return require_parser.createViewNode(type, id, current, view, await parseAsync(ctx, depth, view.buffer));
	} catch (error) {
		throw require_parser.addErrorPath(error, "buffer");
	}
}
async function parseError$1(ctx, depth, type, id, current) {
	const options = require_error.getErrorOptions(current, ctx.base.features, type === 14);
	return require_parser.createErrorNode(type, id, current, options ? await parseProperties$1(ctx, depth, options) : void 0);
}
async function parseMap$1(ctx, depth, id, current) {
	const sentinel = require_parser.parseMapSentinel(ctx.base);
	const entries = [...current.entries()];
	const keyNodes = new Array(entries.length);
	const valueNodes = new Array(entries.length);
	const keys = new Array(entries.length);
	const values = new Array(entries.length);
	for (let i = 0; i < entries.length; i++) {
		keys[i] = entries[i][0];
		values[i] = entries[i][1];
	}
	handleChildPromises(keys);
	handleChildPromises(values);
	let i = 0;
	try {
		for (let node; i < entries.length; i++) {
			node = parseValueAsync(ctx, depth, keys[i]);
			keyNodes[i] = node instanceof Promise ? await node : node;
			node = parseValueAsync(ctx, depth, values[i]);
			valueNodes[i] = node instanceof Promise ? await node : node;
		}
	} catch (error) {
		throw require_parser.addErrorPath(error, i, i in keyNodes ? "value" : "key");
	}
	return require_parser.createMapNode(id, current, sentinel, keyNodes, valueNodes);
}
async function parseSet$1(ctx, depth, id, current) {
	const values = [...current.keys()];
	const items = new Array(values.length);
	handleChildPromises(values);
	let i = 0;
	try {
		for (let node; i < values.length; i++) {
			node = parseValueAsync(ctx, depth, values[i]);
			items[i] = node instanceof Promise ? await node : node;
		}
	} catch (error) {
		throw require_parser.addErrorPath(error, i);
	}
	return require_parser.createSetNode(id, current, items);
}
/**
* Keeps the node a plugin gets back from its context, without delaying the
* promise the plugin awaits.
*/
function recordParsedNode(nodes, result) {
	result.then((node) => {
		nodes.add(node);
	}, ignoreRejection);
	return result;
}
async function parsePlugin$1(ctx, depth, id, current, currentPlugins) {
	if (currentPlugins) for (let i = 0, len = currentPlugins.length; i < len; i++) {
		const plugin = currentPlugins[i];
		if (plugin.parse.async && plugin.test(current)) {
			const info = await plugin.parse.async(current, {
				parse: (value) => recordParsedNode(ctx.pluginNodes, parseAsync(ctx, depth, value)),
				parseStreamSource(source) {
					if (depth >= ctx.base.depthLimit) throw new require_opaque_reference.SerovalDepthLimitError(ctx.base.depthLimit);
					return recordParsedNode(ctx.pluginNodes, parseAsyncIterable$1(ctx, depth + 1, source));
				}
			}, { id });
			return require_parser.createPluginNode(id, plugin.tag, info);
		}
	}
}
async function parsePromise$1(ctx, depth, id, current) {
	const [status, result] = await promiseToResult(current);
	return require_parser.createSerovalNode(12, id, status, void 0, void 0, void 0, void 0, void 0, await parseAsync(ctx, depth, result));
}
function parseStreamHandle(depth, id, current, resolve, reject) {
	const sequence = [];
	let unparsed = 0;
	let ended = false;
	let settled = false;
	const fail = (error) => {
		if (!settled) {
			settled = true;
			try {
				cleanup(error);
			} catch {}
			reject(error);
		}
	};
	const handle = (type) => (value, accept) => {
		if (settled) return;
		this.base.marked.add(id);
		if (unparsed > 0) this.overlapped = true;
		const slot = sequence.push(void 0) - 1;
		unparsed++;
		if (type !== 32) ended = true;
		parseAsync(this, depth, value).then((data) => {
			if (!settled) {
				sequence[slot] = require_parser.createStreamEventNode(type, id, data);
				unparsed--;
				accept?.();
				if (ended && unparsed === 0) {
					settled = true;
					try {
						cleanup();
					} catch (error) {
						reject(error);
						return;
					}
					resolve(sequence);
				}
			}
		}, fail);
	};
	const listener = {
		next: handle(32),
		throw: handle(33),
		return: handle(34)
	};
	const cleanup = require_opaque_reference.isLiveStream(current) ? current.pump(listener) : current.on(listener);
}
async function parseStream$1(ctx, depth, id, current) {
	return require_parser.createStreamConstructorNode(id, require_parser.parseSpecialReference(ctx.base, 4), await new Promise(parseStreamHandle.bind(ctx, depth, id, current)));
}
/**
* Collects an async iterable into a replay node, one value at a time.
*/
async function parseAsyncIterable$1(ctx, depth, current) {
	const id = require_parser.createIndexForValue(ctx.base, {});
	const reference = require_parser.parseSpecialReference(ctx.base, 4);
	const iterator = current[require_opaque_reference.SYM_ASYNC_ITERATOR]();
	const sequence = [];
	for (;;) {
		let result;
		ctx.base.marked.add(id);
		try {
			result = await iterator.next();
		} catch (error) {
			sequence.push(require_parser.createStreamEventNode(33, id, await parseAsync(ctx, depth, error)));
			break;
		}
		let parsed;
		try {
			parsed = await parseAsync(ctx, depth, result.value);
		} catch (error) {
			Promise.resolve().then(() => iterator.return?.()).catch(() => {});
			throw error;
		}
		sequence.push(require_parser.createStreamEventNode(result.done ? 34 : 32, id, parsed));
		if (result.done) break;
	}
	return require_parser.createStreamConstructorNode(id, reference, sequence);
}
async function parseSequence$1(ctx, depth, id, current) {
	const len = current.v.length;
	const nodes = new Array(len);
	let i = 0;
	try {
		for (let node; i < len; i++) {
			node = parseValueAsync(ctx, depth, current.v[i]);
			nodes[i] = node instanceof Promise ? await node : node;
		}
	} catch (error) {
		throw require_parser.addErrorPath(error, i);
	}
	return require_parser.createSequenceNode(id, nodes, current.t, current.d);
}
async function parseObjectAsync(ctx, depth, id, current) {
	if (Array.isArray(current)) return parseArray$1(ctx, depth, id, current);
	if (require_opaque_reference.isStream(current)) return parseStream$1(ctx, depth, id, current);
	if (require_opaque_reference.isSequence(current)) return parseSequence$1(ctx, depth, id, current);
	const currentClass = require_parser.getObjectClass(current);
	if (currentClass === require_opaque_reference.OpaqueReference) return parseAsync(ctx, depth, current.replacement);
	const parsed = await parsePlugin$1(ctx, depth, id, current, require_parser.getObjectPlugins(ctx.base, current, currentClass));
	if (parsed) return parsed;
	if (currentClass === Object) return parsePlainObject$1(ctx, depth, id, current, false);
	switch (require_parser.getObjectKind(current, currentClass, ctx.base.features)) {
		case 2: return parsePlainObject$1(ctx, depth, id, current, true);
		case 3: return require_parser.createDateNode(id, current);
		case 4: return parseError$1(ctx, depth, 13, id, current);
		case 5: return parseError$1(ctx, depth, 14, id, current);
		case 6: return parseBoxed$1(ctx, depth, id, current);
		case 7: return require_parser.createArrayBufferNode(ctx.base, id, current);
		case 8: return parseView$1(ctx, depth, 15, id, current);
		case 9: return parseView$1(ctx, depth, 16, id, current);
		case 10: return parseView$1(ctx, depth, 20, id, current);
		case 11: return parseMap$1(ctx, depth, id, current);
		case 12: return parseSet$1(ctx, depth, id, current);
		case 13: return parsePromise$1(ctx, depth, id, current);
		case 14: return require_parser.createRegExpNode(id, current);
		case 15: return require_parser.createTemporalNode(id, require_parser.getTemporalType(currentClass), currentClass, current);
		case 16: return parsePlainObject$1(ctx, depth, id, current, !!currentClass);
		default: throw new require_opaque_reference.SerovalUnsupportedTypeError(current);
	}
}
async function parseFunctionAsync(ctx, depth, current) {
	const ref = require_parser.getReferenceNode(ctx.base, current);
	if (typeof ref !== "number") return ref;
	const plugin = await parsePlugin$1(ctx, depth, ref, current, ctx.base.plugins);
	if (plugin) return plugin;
	throw new require_opaque_reference.SerovalUnsupportedTypeError(current);
}
/**
* Parses primitives and already-seen values synchronously; only objects and
* functions come back as a Promise. Errors are thrown synchronously, which
* an async caller turns into a rejection as before.
*/
function parseValueAsync(ctx, depth, current) {
	if (depth >= ctx.base.depthLimit) throw new require_opaque_reference.SerovalDepthLimitError(ctx.base.depthLimit);
	switch (typeof current) {
		case "boolean": return current ? require_parser.TRUE_NODE : require_parser.FALSE_NODE;
		case "undefined": return require_parser.UNDEFINED_NODE;
		case "string": return require_parser.createStringNode(current);
		case "number": return require_parser.createNumberNode(current);
		case "bigint": return require_parser.createBigIntNode(current);
		case "object":
			if (current) {
				const ref = require_parser.getReferenceNode(ctx.base, current);
				return typeof ref === "number" ? parseObjectAsync(ctx, depth + 1, ref, current) : ref;
			}
			return require_parser.NULL_NODE;
		case "symbol": return require_parser.parseWellKnownSymbol(ctx.base, current);
		case "function": return parseFunctionAsync(ctx, depth, current);
		default: throw new require_opaque_reference.SerovalUnsupportedTypeError(current);
	}
}
async function parseAsync(ctx, depth, current) {
	return await parseValueAsync(ctx, depth, current);
}
async function parseTopAsync(ctx, current) {
	const refs = ctx.base.refs;
	const size = refs.size;
	try {
		const node = await parseAsync(ctx, 0, current);
		if (ctx.overlapped && ctx.base.sharedRefs > 0) orderNodes(node, ctx.pluginNodes, ctx.base.depthLimit);
		return node;
	} catch (error) {
		require_parser.rollbackRefs(refs, size);
		throw error instanceof require_opaque_reference.SerovalParserError ? error : new require_opaque_reference.SerovalParserError(error);
	}
}
//#endregion
//#region src/core/function-string.ts
const RETURN = () => T;
const IS_MODERN = /* @__PURE__ */ (/* @__PURE__ */ RETURN.toString()).includes("=>");
function createFunction(parameters, body) {
	if (IS_MODERN) return (parameters.length === 1 ? parameters[0] : "(" + parameters.join(",") + ")") + "=>" + (body.startsWith("{") ? "(" + body + ")" : body);
	return "function(" + parameters.join(",") + "){return " + body + "}";
}
function createEffectfulFunction(parameters, body) {
	if (IS_MODERN) return (parameters.length === 1 ? parameters[0] : "(" + parameters.join(",") + ")") + "=>{" + body + "}";
	return "function(" + parameters.join(",") + "){" + body + "}";
}
//#endregion
//#region src/core/utils/get-identifier.ts
const REF_START_CHARS = "hjkmoquxzABCDEFGHIJKLNPQRTUVWXYZ$_";
const REF_START_CHARS_LEN = 34;
const REF_CHARS = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789$_";
const REF_CHARS_LEN = 64;
function getIdentifier(index) {
	let mod = index % REF_START_CHARS_LEN;
	let ref = REF_START_CHARS[mod];
	index = (index - mod) / REF_START_CHARS_LEN;
	while (index > 0) {
		mod = index % REF_CHARS_LEN;
		ref += REF_CHARS[mod];
		index = (index - mod) / REF_CHARS_LEN;
	}
	return ref;
}
//#endregion
//#region src/core/utils/is-valid-identifier.ts
function isValidIdentifier(name) {
	const len = name.length;
	for (let i = 0; i < len; i++) {
		const code = name.charCodeAt(i);
		if (!(code >= 97 && code <= 122 || code >= 65 && code <= 90 || code >= 48 && code <= 57 && i > 0 || code === 95 || code === 36)) return false;
	}
	return len > 0;
}
//#endregion
//#region src/core/context/serializer.ts
function getAssignmentExpression(assignment) {
	switch (assignment.t) {
		case 0: return assignment.s + "=" + assignment.v;
		case 2: return assignment.s + ".set(" + assignment.k + "," + assignment.v + ")";
		case 1: return assignment.s + ".add(" + assignment.v + ")";
		case 3: return assignment.s + ".delete(" + assignment.k + ")";
		case 5: return assignment.s + "." + assignment.k + "(" + assignment.v + ")";
		case 4: return "Object.defineProperty(" + assignment.s + ",\"__proto__\",{value:" + assignment.k + ",configurable:!0,enumerable:!0,writable:!0})";
	}
}
const MAX_ASSIGNMENT_CHAIN_LENGTH = 100;
function resolveAssignments(assignments, chainValues = true) {
	if (!assignments.length) return void 0;
	let previous = assignments[0];
	let expression = getAssignmentExpression(previous);
	let result = "";
	let chainLength = 1;
	for (let index = 1, length = assignments.length; index < length; index++) {
		const assignment = assignments[index];
		if (chainLength === MAX_ASSIGNMENT_CHAIN_LENGTH) {
			result += expression + ",";
			expression = getAssignmentExpression(assignment);
			chainLength = 0;
		} else if (chainValues && assignment.t === 0 && previous.t === 0 && assignment.v === previous.v) expression = assignment.s + "=" + expression;
		else if (assignment.t === 2 && previous.t === 2 && assignment.s === previous.s) expression += ".set(" + assignment.k + "," + assignment.v + ")";
		else if (assignment.t === 1 && previous.t === 1 && assignment.s === previous.s) expression += ".add(" + assignment.v + ")";
		else if (assignment.t === 3 && previous.t === 2 && assignment.s === previous.s) expression += ".delete(" + assignment.k + ")";
		else {
			result += expression + ",";
			expression = getAssignmentExpression(assignment);
			chainLength = 0;
		}
		chainLength++;
		previous = assignment;
	}
	return result + expression + ",";
}
const NULL_CONSTRUCTOR = "Object.create(null)";
const SET_CONSTRUCTOR = "new Set";
const MAP_CONSTRUCTOR = "new Map";
const PROMISE_RESOLVE = "Promise.resolve";
const PROMISE_REJECT = "Promise.reject";
const OBJECT_FLAG_CONSTRUCTOR = {
	[3]: "Object.freeze",
	[2]: "Object.seal",
	[1]: "Object.preventExtensions",
	[0]: void 0
};
function createBaseSerializerContext(mode, options) {
	return {
		mode,
		plugins: options.plugins,
		features: options.features,
		marked: Array.isArray(options.markedRefs) ? new Set(options.markedRefs) : options.markedRefs,
		stack: [],
		flags: [],
		assignments: [],
		assignAll: mode === 2 && !options.assignSharedRefsOnly
	};
}
function createVanillaSerializerState() {
	return {
		valid: /* @__PURE__ */ new Map(),
		vars: [],
		sentinels: /* @__PURE__ */ new Set()
	};
}
function createVanillaSerializerContext(options) {
	return {
		mode: 1,
		base: createBaseSerializerContext(1, options),
		state: createVanillaSerializerState()
	};
}
function createCrossSerializerContext(options) {
	return {
		mode: 2,
		base: createBaseSerializerContext(2, options),
		state: options
	};
}
/**
* Creates the reference param (identifier) from the given reference ID
* Calling this function means the value has been referenced somewhere
*/
function getVanillaRefParam(state, index) {
	/**
	* Creates a new reference ID from a given reference ID
	* This new reference ID means that the reference itself
	* has been referenced at least once, and is used to generate
	* the variables
	*/
	let actualIndex = state.valid.get(index);
	if (actualIndex == null) {
		actualIndex = state.valid.size;
		state.valid.set(index, actualIndex);
	}
	let identifier = state.vars[actualIndex];
	if (identifier == null) {
		identifier = getIdentifier(actualIndex);
		state.vars[actualIndex] = identifier;
	}
	return identifier;
}
function getCrossRefParam(id) {
	return "$R[" + id + "]";
}
/**
* Converts the ID of a reference into a identifier string
* that is used to refer to the object instance in the
* generated script.
*/
function getRefParam(ctx, id) {
	return ctx.mode === 1 ? getVanillaRefParam(ctx.state, id) : getCrossRefParam(id);
}
function markSerializerRef(ctx, id) {
	ctx.marked.add(id);
}
function isSerializerRefMarked(ctx, id) {
	return ctx.marked.has(id);
}
function pushObjectFlag(ctx, flag, id) {
	if (flag !== 0) {
		markSerializerRef(ctx.base, id);
		ctx.base.flags.push({
			type: flag,
			value: getRefParam(ctx, id)
		});
	}
}
function resolveFlags(ctx) {
	let result = "";
	for (let i = 0, current = ctx.flags, len = current.length; i < len; i++) {
		const flag = current[i];
		result += OBJECT_FLAG_CONSTRUCTOR[flag.type] + "(" + flag.value + "),";
	}
	return result;
}
function resolvePatches(ctx) {
	const assignments = resolveAssignments(ctx.assignments);
	const flags = resolveFlags(ctx);
	if (assignments) {
		if (flags) return assignments + flags;
		return assignments;
	}
	return flags;
}
/**
* Generates the inlined assignment for the reference
* This is different from the assignments array as this one
* signifies creation rather than mutation
*/
function createAssignment(ctx, source, value) {
	ctx.assignments.push({
		t: 0,
		s: source,
		k: void 0,
		v: value
	});
}
function createAddAssignment(ctx, ref, value) {
	ctx.base.assignments.push({
		t: 1,
		s: getRefParam(ctx, ref),
		k: void 0,
		v: value
	});
}
function createSetAssignment(ctx, ref, key, value) {
	ctx.base.assignments.push({
		t: 2,
		s: getRefParam(ctx, ref),
		k: key,
		v: value
	});
}
function createDeleteAssignment(ctx, ref, key) {
	ctx.base.assignments.push({
		t: 3,
		s: getRefParam(ctx, ref),
		k: key,
		v: void 0
	});
}
function createArrayAssign(ctx, ref, index, value) {
	createAssignment(ctx.base, getRefParam(ctx, ref) + "[" + index + "]", value);
}
function createObjectAssign(ctx, ref, key, value) {
	if (key === "__proto__") {
		ctx.base.assignments.push({
			t: 4,
			s: getRefParam(ctx, ref),
			k: value,
			v: void 0
		});
		return;
	}
	createAssignment(ctx.base, getRefParam(ctx, ref) + "." + key, value);
}
function createSequenceAssign(ctx, ref, index, value) {
	createAssignment(ctx.base, getRefParam(ctx, ref) + ".v[" + index + "]", value);
}
function getKeyKind(key) {
	const first = key.charCodeAt(0);
	if (first >= 48 && first <= 57) {
		const check = Number(key);
		return check >= 0 && check.toString() === key ? 2 : 0;
	}
	if (key === "Infinity") return 2;
	return isValidIdentifier(key) ? 1 : 0;
}
/**
* Checks if the value is in the stack. Stack here is a reference
* structure to know if a object is to be accessed in a TDZ.
*/
function isIndexedValueInStack(ctx, node) {
	return node.t === 4 && ctx.stack.includes(node.i);
}
/**
* Checks if the node, or any node inside it, is read from more than one
* place. Such a node must not be created inside a deferred assignment,
* because the places that read it may run before the assignment does.
*/
function hasMarkedNode(ctx, node) {
	if (Array.isArray(node)) {
		for (let i = 0, len = node.length; i < len; i++) if (hasMarkedNode(ctx, node[i])) return true;
		return false;
	}
	if (node == null || typeof node !== "object") return false;
	const current = node;
	if (current.t !== 4 && typeof current.i === "number" && isSerializerRefMarked(ctx, current.i)) return true;
	for (const key in current) if (hasMarkedNode(ctx, current[key])) return true;
	return false;
}
/**
* Produces an assignment expression. `id` generates a reference
* parameter (through `getRefParam`) and has the option to
* return the reference parameter directly or assign a value to
* it.
*/
function assignIndexedValue(ctx, index, value) {
	if (!ctx.base.assignAll && !isSerializerRefMarked(ctx.base, index)) return value;
	/**
	* In cross-reference, we have to assume that
	* every reference are going to be referenced
	* in the future, and so we need to store
	* all of it into the reference array.
	*
	* otherwise in vanilla, we only do this if it
	* is actually referenced. `assignSharedRefsOnly` gives cross-reference
	* output the vanilla behavior.
	*/
	return getRefParam(ctx, index) + "=" + value;
}
function serializeReference(node) {
	return require_opaque_reference.REFERENCES_KEY + ".get(\"" + node.s + "\")";
}
function serializeArrayItem(ctx, id, item, index) {
	if (item) {
		if (isIndexedValueInStack(ctx.base, item)) {
			markSerializerRef(ctx.base, id);
			createArrayAssign(ctx, id, index, getRefParam(ctx, item.i));
			return "";
		}
		return serialize$1(ctx, item);
	}
	return "";
}
function serializeArray(ctx, node) {
	const id = node.i;
	const list = node.a;
	const len = list.length;
	if (len > 0) {
		ctx.base.stack.push(id);
		let values = serializeArrayItem(ctx, id, list[0], 0);
		let isHoley = values === "";
		for (let i = 1, item; i < len; i++) {
			item = serializeArrayItem(ctx, id, list[i], i);
			values += "," + item;
			isHoley = item === "";
		}
		ctx.base.stack.pop();
		pushObjectFlag(ctx, node.o, node.i);
		return "[" + values + (isHoley ? ",]" : "]");
	}
	pushObjectFlag(ctx, node.o, node.i);
	return "[]";
}
/**
* Finds the last key that is created where the object is created. A string
* key whose value is a parent is assigned later, and a key before the last
* held key needs a placeholder to keep its place.
*/
function findLastHeldKey(ctx, keys, values) {
	let last = keys.length - 1;
	while (last > 0 && typeof keys[last] === "string" && isIndexedValueInStack(ctx, values[last])) last--;
	return last;
}
function serializeProperty(ctx, source, key, val, hasLaterKey) {
	if (typeof key === "string") {
		const kind = getKeyKind(key);
		let serializedKey;
		if (key === "__proto__") serializedKey = "[\"" + key + "\"]";
		else serializedKey = kind === 0 ? "\"" + key + "\"" : key;
		if (isIndexedValueInStack(ctx.base, val)) {
			const refParam = getRefParam(ctx, val.i);
			markSerializerRef(ctx.base, source.i);
			createKeyAssign(ctx, source.i, kind, key, refParam);
			return hasLaterKey ? serializedKey + ":0" : "";
		}
		return serializedKey + ":" + serialize$1(ctx, val);
	}
	return "[" + serialize$1(ctx, key) + "]:" + serialize$1(ctx, val);
}
function serializeProperties(ctx, source, record) {
	const keys = record.k;
	const len = keys.length;
	if (len > 0) {
		const values = record.v;
		ctx.base.stack.push(source.i);
		const last = findLastHeldKey(ctx.base, keys, values);
		let result = serializeProperty(ctx, source, keys[0], values[0], last > 0);
		for (let i = 1, item; i < len; i++) {
			item = serializeProperty(ctx, source, keys[i], values[i], i < last);
			result += (item && result && ",") + item;
		}
		ctx.base.stack.pop();
		return "{" + result + "}";
	}
	return "{}";
}
function serializeObject(ctx, node) {
	pushObjectFlag(ctx, node.o, node.i);
	return serializeProperties(ctx, node, node.p);
}
function serializeWithObjectAssign(ctx, source, value, serialized) {
	const fields = serializeProperties(ctx, source, value);
	if (fields !== "{}") return "Object.assign(" + serialized + "," + fields + ")";
	return serialized;
}
function serializeStringKeyAssignment(ctx, source, mainAssignments, key, value, hasLaterKey) {
	const base = ctx.base;
	const serialized = serialize$1(ctx, value);
	const parentAssignment = base.assignments;
	const kind = getKeyKind(key);
	if (isIndexedValueInStack(base, value)) {
		if (hasLaterKey) {
			base.assignments = mainAssignments;
			createKeyAssign(ctx, source.i, kind, key, "0");
			base.assignments = parentAssignment;
		}
	} else base.assignments = mainAssignments;
	createKeyAssign(ctx, source.i, kind, key, serialized);
	base.assignments = parentAssignment;
}
function createKeyAssign(ctx, ref, kind, key, value) {
	if (kind === 1) createObjectAssign(ctx, ref, key, value);
	else createArrayAssign(ctx, ref, kind === 2 ? key : "\"" + key + "\"", value);
}
function serializeAssignment(ctx, source, mainAssignments, key, value, hasLaterKey) {
	if (typeof key === "string") serializeStringKeyAssignment(ctx, source, mainAssignments, key, value, hasLaterKey);
	else {
		const base = ctx.base;
		const parent = base.stack;
		base.stack = [];
		const serialized = serialize$1(ctx, value);
		base.stack = parent;
		const parentAssignment = base.assignments;
		base.assignments = mainAssignments;
		createArrayAssign(ctx, source.i, serialize$1(ctx, key), serialized);
		base.assignments = parentAssignment;
	}
}
function serializeAssignments(ctx, source, node) {
	const keys = node.k;
	const len = keys.length;
	if (len > 0) {
		const mainAssignments = [];
		const values = node.v;
		ctx.base.stack.push(source.i);
		const last = findLastHeldKey(ctx.base, keys, values);
		for (let i = 0; i < len; i++) serializeAssignment(ctx, source, mainAssignments, keys[i], values[i], i < last);
		ctx.base.stack.pop();
		return resolveAssignments(mainAssignments, false);
	}
}
function serializeDictionary(ctx, node, init) {
	if (node.p) {
		const base = ctx.base;
		if (base.features & 8 && !node.p.k.includes("__proto__")) init = serializeWithObjectAssign(ctx, node, node.p, init);
		else {
			markSerializerRef(base, node.i);
			const assignments = serializeAssignments(ctx, node, node.p);
			if (assignments) return "(" + assignIndexedValue(ctx, node.i, init) + "," + assignments + getRefParam(ctx, node.i) + ")";
		}
	}
	return init;
}
function serializeNullConstructor(ctx, node) {
	pushObjectFlag(ctx, node.o, node.i);
	return serializeDictionary(ctx, node, NULL_CONSTRUCTOR);
}
function serializeDate(node) {
	return "new Date(\"" + require_opaque_reference.serializeString(node.s) + "\")";
}
function serializeTemporal(ctx, node) {
	if (ctx.base.features & 64) return "Temporal." + require_opaque_reference.TEMPORAL_TYPE_NAME[node.c] + ".from(\"" + require_opaque_reference.serializeString(node.s) + "\")";
	throw new require_opaque_reference.SerovalUnsupportedNodeError(node, "Temporal is not enabled");
}
function serializeRegExp(ctx, node) {
	if (ctx.base.features & 32) {
		if (node.c.includes("\\x3C")) return "new RegExp(\"" + node.c + "\",\"" + node.m + "\")";
		return "/" + require_opaque_reference.deserializeString(node.c) + "/" + node.m;
	}
	throw new require_opaque_reference.SerovalUnsupportedNodeError(node, "RegExp is not enabled");
}
/**
* Checks if the node needs to be created in place. It, or a node inside it, is
* read from more than one place, and those places may run before an
* assignment does.
*/
function isSharedCreation(base, node) {
	return node.t !== 4 && node.i != null && hasMarkedNode(base, node);
}
function serializeSetItem(ctx, id, item, deferred) {
	const base = ctx.base;
	if (isIndexedValueInStack(base, item)) {
		markSerializerRef(base, id);
		createAddAssignment(ctx, id, getRefParam(ctx, item.i));
		return "";
	}
	if (!deferred) return serialize$1(ctx, item);
	markSerializerRef(base, id);
	if (isSharedCreation(base, item)) {
		markSerializerRef(base, item.i);
		const serialized = serialize$1(ctx, item);
		createDeleteAssignment(ctx, id, getRefParam(ctx, item.i));
		createAddAssignment(ctx, id, getRefParam(ctx, item.i));
		return serialized;
	}
	const parent = base.stack;
	base.stack = [];
	createAddAssignment(ctx, id, serialize$1(ctx, item));
	base.stack = parent;
	return "";
}
function serializeSet(ctx, node) {
	pushObjectFlag(ctx, node.o, node.i);
	let serialized = SET_CONSTRUCTOR;
	const items = node.a;
	const size = items.length;
	const id = node.i;
	if (size > 0) {
		let deferred = false;
		ctx.base.stack.push(id);
		let result = serializeSetItem(ctx, id, items[0], deferred);
		deferred = isIndexedValueInStack(ctx.base, items[0]);
		for (let i = 1, item; i < size; i++) {
			item = serializeSetItem(ctx, id, items[i], deferred);
			deferred || (deferred = isIndexedValueInStack(ctx.base, items[i]));
			result += (item && result && ",") + item;
		}
		ctx.base.stack.pop();
		if (result) serialized += "([" + result + "])";
	}
	return serialized;
}
function serializeMapEntry(ctx, id, key, val, getSentinel, deferred) {
	const base = ctx.base;
	if (isIndexedValueInStack(base, key)) {
		const keyRef = getRefParam(ctx, key.i);
		markSerializerRef(base, id);
		if (isIndexedValueInStack(base, val)) {
			createSetAssignment(ctx, id, keyRef, getRefParam(ctx, val.i));
			return "";
		}
		if (val.t !== 4 && val.i != null && hasMarkedNode(base, val)) {
			markSerializerRef(base, val.i);
			const sentinel = getSentinel();
			const serialized = "(" + serialize$1(ctx, val) + ",[" + sentinel + "," + sentinel + "])";
			createSetAssignment(ctx, id, keyRef, getRefParam(ctx, val.i));
			createDeleteAssignment(ctx, id, sentinel);
			return serialized;
		}
		const parent = base.stack;
		base.stack = [];
		createSetAssignment(ctx, id, keyRef, serialize$1(ctx, val));
		base.stack = parent;
		return "";
	}
	if (isIndexedValueInStack(base, val)) {
		const valueRef = getRefParam(ctx, val.i);
		markSerializerRef(base, id);
		if (key.t !== 4 && key.i != null && hasMarkedNode(base, key)) {
			markSerializerRef(base, key.i);
			const sentinel = getSentinel();
			const serialized = "(" + serialize$1(ctx, key) + ",[" + sentinel + "," + sentinel + "])";
			createSetAssignment(ctx, id, getRefParam(ctx, key.i), valueRef);
			createDeleteAssignment(ctx, id, sentinel);
			return serialized;
		}
		const parent = base.stack;
		base.stack = [];
		createSetAssignment(ctx, id, serialize$1(ctx, key), valueRef);
		base.stack = parent;
		return "";
	}
	if (deferred) {
		markSerializerRef(base, id);
		const keyShared = isSharedCreation(base, key);
		const valShared = isSharedCreation(base, val);
		let created = "";
		let keyText;
		let valText;
		if (keyShared) {
			markSerializerRef(base, key.i);
			created += serialize$1(ctx, key);
			keyText = getRefParam(ctx, key.i);
		}
		if (valShared) {
			markSerializerRef(base, val.i);
			created += (created && ",") + serialize$1(ctx, val);
			valText = getRefParam(ctx, val.i);
		}
		const parent = base.stack;
		base.stack = [];
		keyText ?? (keyText = serialize$1(ctx, key));
		valText ?? (valText = serialize$1(ctx, val));
		base.stack = parent;
		createSetAssignment(ctx, id, keyText, valText);
		if (created) {
			const sentinel = getSentinel();
			createDeleteAssignment(ctx, id, sentinel);
			return "(" + created + ",[" + sentinel + "," + sentinel + "])";
		}
		return "";
	}
	return "[" + serialize$1(ctx, key) + "," + serialize$1(ctx, val) + "]";
}
function serializeMap(ctx, node) {
	pushObjectFlag(ctx, node.o, node.i);
	let serialized = MAP_CONSTRUCTOR;
	const keys = node.e.k;
	const size = keys.length;
	const id = node.i;
	const sentinel = node.f;
	let sentinelRef;
	const getSentinel = () => {
		if (sentinelRef == null) {
			sentinelRef = getRefParam(ctx, sentinel.i);
			if (ctx.mode === 1) ctx.state.sentinels.add(ctx.state.valid.get(sentinel.i));
		}
		return sentinelRef;
	};
	const base = ctx.base;
	if (size > 0) {
		const vals = node.e.v;
		let deferred = false;
		base.stack.push(id);
		let result = serializeMapEntry(ctx, id, keys[0], vals[0], getSentinel, deferred);
		deferred = isIndexedValueInStack(base, keys[0]) || isIndexedValueInStack(base, vals[0]);
		for (let i = 1, item; i < size; i++) {
			item = serializeMapEntry(ctx, id, keys[i], vals[i], getSentinel, deferred);
			deferred || (deferred = isIndexedValueInStack(base, keys[i]) || isIndexedValueInStack(base, vals[i]));
			result += (item && result && ",") + item;
		}
		base.stack.pop();
		if (result) serialized += "([" + result + "])";
	}
	if (ctx.mode === 2 && sentinel.t === 26) {
		markSerializerRef(base, sentinel.i);
		serialized = "(" + serialize$1(ctx, sentinel) + "," + serialized + ")";
	}
	return serialized;
}
function serializeArrayBuffer(ctx, node) {
	return getConstructor(ctx, node.f) + "(\"" + node.s + "\")";
}
function serializeView(ctx, node) {
	let construct;
	if (node.t === 20) construct = "DataView";
	else if (node.t === 16) construct = require_opaque_reference.BIG_INT_TYPED_ARRAY_CONSTRUCTOR_STRING[node.s];
	else construct = require_opaque_reference.TYPED_ARRAY_CONSTRUCTOR_STRING[node.s];
	return "new " + construct + "(" + serialize$1(ctx, node.f) + "," + +node.b + "," + +node.l + ")";
}
function serializeAggregateError(ctx, node) {
	const id = node.i;
	ctx.base.stack.push(id);
	const serialized = serializeDictionary(ctx, node, "new AggregateError([],\"" + node.m + "\")");
	ctx.base.stack.pop();
	return serialized;
}
function serializeError(ctx, node) {
	return serializeDictionary(ctx, node, "new " + require_opaque_reference.ERROR_CONSTRUCTOR_STRING[node.s] + "(\"" + node.m + "\")");
}
function wrapHandled(promise) {
	return "(" + createFunction(["p"], "(p.catch(" + createEffectfulFunction([], "") + "),p)") + ")(" + promise + ")";
}
function serializePromise(ctx, node) {
	let serialized;
	const fulfilled = node.f;
	const id = node.i;
	const promiseConstructor = node.s ? PROMISE_RESOLVE : PROMISE_REJECT;
	const base = ctx.base;
	if (isIndexedValueInStack(base, fulfilled)) {
		const ref = getRefParam(ctx, fulfilled.i);
		serialized = node.s ? promiseConstructor + "().then(" + createFunction([], ref) + ")" : wrapHandled(promiseConstructor + "().catch(" + createEffectfulFunction([], "throw " + ref) + ")");
	} else {
		base.stack.push(id);
		const result = serialize$1(ctx, fulfilled);
		base.stack.pop();
		serialized = promiseConstructor + "(" + result + ")";
		if (!node.s) serialized = wrapHandled(serialized);
	}
	return serialized;
}
function serializeBoxed(ctx, node) {
	return "Object(" + serialize$1(ctx, node.f) + ")";
}
function getConstructor(ctx, node) {
	const current = serialize$1(ctx, node);
	return node.t === 4 ? current : "(" + current + ")";
}
function serializePromiseConstructor(ctx, node) {
	if (ctx.mode === 1) throw new require_opaque_reference.SerovalUnsupportedNodeError(node, "promise constructors need a cross mode");
	return "(" + assignIndexedValue(ctx, node.s, getConstructor(ctx, node.f) + "()") + ").p";
}
function serializePromiseResult(ctx, node) {
	if (ctx.mode === 1) throw new require_opaque_reference.SerovalUnsupportedNodeError(node, "promise results need a cross mode");
	return getConstructor(ctx, node.a[0]) + "(" + getRefParam(ctx, node.i) + "," + serialize$1(ctx, node.a[1]) + ")";
}
function serializePlugin(ctx, node) {
	const currentPlugins = ctx.base.plugins;
	if (currentPlugins) for (let i = 0, len = currentPlugins.length; i < len; i++) {
		const plugin = currentPlugins[i];
		if (plugin.tag === node.c) return plugin.serialize(node.s, { serialize: (current) => serialize$1(ctx, current) }, { id: node.i });
	}
	throw new require_opaque_reference.SerovalMissingPluginError(node.c);
}
function serializeIteratorFactory(ctx, node) {
	let result = "";
	let initialized = false;
	if (node.f.t !== 4) {
		markSerializerRef(ctx.base, node.f.i);
		result = "(" + serialize$1(ctx, node.f) + ",";
		initialized = true;
	}
	result += assignIndexedValue(ctx, node.i, "(" + require_opaque_reference.SERIALIZED_ITERATOR_CONSTRUCTOR + ")(" + getRefParam(ctx, node.f.i) + ")");
	if (initialized) result += ")";
	return result;
}
function serializeIteratorFactoryInstance(ctx, node) {
	return getConstructor(ctx, node.a[0]) + "(" + serialize$1(ctx, node.a[1]) + ")";
}
function serializeAsyncIteratorFactory(ctx, node) {
	const promise = node.a[0];
	const symbol = node.a[1];
	const base = ctx.base;
	let result = "";
	if (promise.t !== 4) {
		markSerializerRef(base, promise.i);
		result += "(" + serialize$1(ctx, promise);
	}
	if (symbol.t !== 4) {
		markSerializerRef(base, symbol.i);
		result += (result ? "," : "(") + serialize$1(ctx, symbol);
	}
	if (result) result += ",";
	const iterator = assignIndexedValue(ctx, node.i, "(" + require_opaque_reference.SERIALIZED_ASYNC_ITERATOR_CONSTRUCTOR + ")(" + getRefParam(ctx, symbol.i) + "," + getRefParam(ctx, promise.i) + ")");
	if (result) return result + iterator + ")";
	return iterator;
}
function serializeStreamConstructor(ctx, node) {
	const result = assignIndexedValue(ctx, node.i, getConstructor(ctx, node.f) + (node.l === 1 ? "(1)" : "()"));
	const items = node.a;
	let values = "";
	let deferred = false;
	for (const item of items) {
		const call = isStreamCallNode(item) ? item : void 0;
		if (call && !deferred && isIndexedValueInStack(ctx.base, call.f)) {
			deferred = true;
			markSerializerRef(ctx.base, node.i);
		}
		const inline = call && deferred ? deferStreamCall(ctx, call) : serialize$1(ctx, item);
		if (inline) values += (values ? "," : "") + inline;
	}
	if (values) return "(" + result + "," + values + "," + getRefParam(ctx, node.i) + ")";
	return result;
}
function isStreamCallNode(node) {
	return node.t === 32 || node.t === 33 || node.t === 34;
}
function getStreamMethod(node) {
	switch (node.t) {
		case 33: return "throw";
		case 34: return "return";
		default: return "next";
	}
}
function deferStreamCall(ctx, node) {
	const base = ctx.base;
	const value = node.f;
	const call = {
		t: 5,
		s: getRefParam(ctx, node.i),
		k: getStreamMethod(node),
		v: ""
	};
	if (value.t === 4 && base.stack.includes(value.i)) {
		call.v = getRefParam(ctx, value.i);
		base.assignments.push(call);
		return "";
	}
	const id = value.i;
	if (id != null && isSharedCreation(base, value)) {
		markSerializerRef(base, id);
		const created = serialize$1(ctx, value);
		call.v = getRefParam(ctx, id);
		base.assignments.push(call);
		return created;
	}
	base.assignments.push(call);
	const parent = base.stack;
	base.stack = [];
	call.v = serialize$1(ctx, value);
	base.stack = parent;
	return "";
}
function serializeStreamCall(ctx, node, method) {
	return getRefParam(ctx, node.i) + "." + method + "(" + serialize$1(ctx, node.f) + ")";
}
function serializeSequenceItem(ctx, id, index, item) {
	const base = ctx.base;
	if (isIndexedValueInStack(base, item)) {
		markSerializerRef(base, id);
		createSequenceAssign(ctx, id, index, getRefParam(ctx, item.i));
		return "";
	}
	return serialize$1(ctx, item);
}
function serializeSequence(ctx, node) {
	const items = node.a;
	const size = items.length;
	const id = node.i;
	if (size > 0) {
		ctx.base.stack.push(id);
		let result = serializeSequenceItem(ctx, id, 0, items[0]);
		let lastDeferred = result === "";
		for (let i = 1, item; i < size; i++) {
			item = serializeSequenceItem(ctx, id, i, items[i]);
			result += "," + item;
			lastDeferred = item === "";
		}
		ctx.base.stack.pop();
		if (lastDeferred) result += ",";
		return "{__SEROVAL_SEQUENCE__:!0,v:[" + result + "],t:" + +node.s + ",d:" + +node.l + "}";
	}
	return "{__SEROVAL_SEQUENCE__:!0,v:[],t:-1,d:0}";
}
function serializeAssignable(ctx, node) {
	switch (node.t) {
		case 17: return require_opaque_reference.SYMBOL_STRING[node.s];
		case 18: return serializeReference(node);
		case 9: return serializeArray(ctx, node);
		case 10: return serializeObject(ctx, node);
		case 11: return serializeNullConstructor(ctx, node);
		case 5: return serializeDate(node);
		case 6: return serializeRegExp(ctx, node);
		case 7: return serializeSet(ctx, node);
		case 8: return serializeMap(ctx, node);
		case 19: return serializeArrayBuffer(ctx, node);
		case 16:
		case 15:
		case 20: return serializeView(ctx, node);
		case 14: return serializeAggregateError(ctx, node);
		case 13: return serializeError(ctx, node);
		case 12: return serializePromise(ctx, node);
		case 21: return serializeBoxed(ctx, node);
		case 22: return serializePromiseConstructor(ctx, node);
		case 25: return serializePlugin(ctx, node);
		case 26: return require_parser.SPECIAL_REF_STRING[node.s];
		case 35: return serializeSequence(ctx, node);
		case 36: return serializeTemporal(ctx, node);
		default: throw new require_opaque_reference.SerovalUnsupportedNodeError(node, "unknown node type");
	}
}
function serialize$1(ctx, node) {
	switch (node.t) {
		case 2: return require_opaque_reference.CONSTANT_STRING[node.s];
		case 0: return "" + node.s;
		case 1: return "\"" + node.s + "\"";
		case 3: return node.s + "n";
		case 4: return getRefParam(ctx, node.i);
		case 23:
		case 24: return serializePromiseResult(ctx, node);
		case 27: return serializeIteratorFactory(ctx, node);
		case 28:
		case 30: return serializeIteratorFactoryInstance(ctx, node);
		case 29: return serializeAsyncIteratorFactory(ctx, node);
		case 31: return serializeStreamConstructor(ctx, node);
		case 32: return serializeStreamCall(ctx, node, "next");
		case 33: return serializeStreamCall(ctx, node, "throw");
		case 34: return serializeStreamCall(ctx, node, "return");
		default: return assignIndexedValue(ctx, node.i, serializeAssignable(ctx, node));
	}
}
function serializeVanilla(ctx, tree) {
	const result = serialize$1(ctx, tree);
	if (tree.i != null && ctx.state.vars.length) {
		const patches = resolvePatches(ctx.base);
		let body = result;
		if (patches) {
			const index = getRefParam(ctx, tree.i);
			body = result + "," + patches + index;
			if (!result.startsWith(index + "=")) body = index + "=" + body;
			body = "(" + body + ")";
		}
		const sentinels = ctx.state.sentinels;
		if (sentinels.size) {
			let declarations = "";
			for (const index of sentinels) declarations += ctx.state.vars[index] + "=[],";
			body = "(" + declarations + body + ")";
		}
		return "(" + createFunction(ctx.state.vars, body) + ")()";
	}
	if (tree.t === 10) return "(" + result + ")";
	return result;
}
function serializeCross(ctx, tree) {
	const result = serialize$1(ctx, tree);
	const id = tree.i;
	if (id == null) return result;
	const patches = resolvePatches(ctx.base);
	const ref = getRefParam(ctx, id);
	let body = result;
	if (patches) {
		if (!ctx.base.assignAll && !result.startsWith(ref + "=")) body = ref + "=" + result;
		body = "(" + body + "," + patches + ref + ")";
	}
	const scopeId = ctx.state.scopeId;
	if (scopeId == null) {
		if (tree.t === 10 && !patches) return "(" + body + ")";
		return body;
	}
	return "(" + createFunction(["$R"], body) + ")($R[\"" + require_opaque_reference.serializeString(scopeId) + "\"])";
}
function wrapSerializationError(error) {
	return error instanceof require_opaque_reference.SerovalSerializationError ? error : new require_opaque_reference.SerovalSerializationError(error);
}
function serializeTopVanilla(ctx, tree) {
	try {
		return serializeVanilla(ctx, tree);
	} catch (error) {
		throw wrapSerializationError(error);
	}
}
function serializeTopCross(ctx, tree) {
	try {
		return serializeCross(ctx, tree);
	} catch (error) {
		throw wrapSerializationError(error);
	}
}
//#endregion
//#region src/core/context/sync-parser.ts
function createSyncParserContext(options) {
	return {
		type: 1,
		base: require_parser.createBaseParserContext(options)
	};
}
function parseArray(ctx, depth, id, current) {
	require_parser.assertArrayHoles(current);
	const len = current.length;
	const nodes = new Array(len);
	let i = 0;
	try {
		for (; i < len; i++) if (i in current) nodes[i] = parseSOS(ctx, depth, current[i]);
		else nodes[i] = 0;
	} catch (error) {
		throw require_parser.addErrorPath(error, i);
	}
	return require_parser.createArrayNode(id, current, nodes);
}
/**
* The values behind the iterator symbols get the symbol as their path
* segment, as in `$.items["Symbol.iterator"][2]`.
*/
function parseIteratorEntry(ctx, depth, properties) {
	try {
		return parseSOS(ctx, depth, require_opaque_reference.createSequenceFromIterable(properties));
	} catch (error) {
		throw require_parser.addErrorPath(error, "Symbol.iterator");
	}
}
function parseAsyncIteratorEntry(ctx, depth, properties) {
	try {
		return parseAsyncIterable(ctx, depth, properties);
	} catch (error) {
		throw require_parser.addErrorPath(error, "Symbol.asyncIterator");
	}
}
function parseProperties(ctx, depth, properties) {
	const keys = Object.keys(properties);
	const len = keys.length;
	const keyNodes = new Array(len);
	const valueNodes = new Array(len);
	let i = 0;
	try {
		for (let key; i < len; i++) {
			key = keys[i];
			keyNodes[i] = require_opaque_reference.serializeString(key);
			valueNodes[i] = parseSOS(ctx, depth, properties[key]);
		}
	} catch (error) {
		throw require_parser.addErrorPath(error, keys[i]);
	}
	if (require_opaque_reference.SYM_ITERATOR in properties) {
		keyNodes.push(require_parser.parseWellKnownSymbol(ctx.base, require_opaque_reference.SYM_ITERATOR));
		valueNodes.push(require_parser.createIteratorFactoryInstanceNode(28, require_parser.parseIteratorFactory(ctx.base), parseIteratorEntry(ctx, depth, properties)));
	}
	if (require_opaque_reference.SYM_ASYNC_ITERATOR in properties) {
		keyNodes.push(require_parser.parseWellKnownSymbol(ctx.base, require_opaque_reference.SYM_ASYNC_ITERATOR));
		valueNodes.push(require_parser.createIteratorFactoryInstanceNode(30, require_parser.parseAsyncIteratorFactory(ctx.base), parseAsyncIteratorEntry(ctx, depth, properties)));
	}
	if (require_opaque_reference.SYM_TO_STRING_TAG in properties) {
		keyNodes.push(require_parser.parseWellKnownSymbol(ctx.base, require_opaque_reference.SYM_TO_STRING_TAG));
		valueNodes.push(require_parser.createStringNode(properties[require_opaque_reference.SYM_TO_STRING_TAG]));
	}
	if (require_opaque_reference.SYM_IS_CONCAT_SPREADABLE in properties) {
		keyNodes.push(require_parser.parseWellKnownSymbol(ctx.base, require_opaque_reference.SYM_IS_CONCAT_SPREADABLE));
		valueNodes.push(properties[require_opaque_reference.SYM_IS_CONCAT_SPREADABLE] ? require_parser.TRUE_NODE : require_parser.FALSE_NODE);
	}
	return {
		k: keyNodes,
		v: valueNodes
	};
}
function parseAsyncIterable(ctx, depth, current) {
	if (ctx.type !== 2) throw new require_opaque_reference.SerovalUnsupportedTypeError(current);
	const id = require_parser.createIndexForValue(ctx.base, {});
	const result = require_parser.createStreamConstructorNode(id, require_parser.parseSpecialReference(ctx.base, 4), []);
	ctx.state.iterable(ctx, depth, id, current);
	return result;
}
function parsePlainObject(ctx, depth, id, current, empty) {
	return require_parser.createObjectNode(id, current, empty, parseProperties(ctx, depth, current));
}
function parseBoxed(ctx, depth, id, current) {
	try {
		return require_parser.createBoxedNode(id, parseSOS(ctx, depth, current.valueOf()));
	} catch (error) {
		throw require_parser.addErrorPath(error, "valueOf");
	}
}
function parseView(ctx, depth, type, id, current) {
	const view = require_parser.getArrayBufferView(ctx.base, current, type === 20);
	try {
		return require_parser.createViewNode(type, id, current, view, parseSOS(ctx, depth, view.buffer));
	} catch (error) {
		throw require_parser.addErrorPath(error, "buffer");
	}
}
function parseError(ctx, depth, type, id, current) {
	const options = require_error.getErrorOptions(current, ctx.base.features, type === 14);
	return require_parser.createErrorNode(type, id, current, options ? parseProperties(ctx, depth, options) : void 0);
}
function parseMap(ctx, depth, id, current) {
	const sentinel = require_parser.parseMapSentinel(ctx.base);
	const keyNodes = new Array(current.size);
	const valueNodes = new Array(current.size);
	let i = 0;
	try {
		for (const [key, value] of current.entries()) {
			keyNodes[i] = parseSOS(ctx, depth, key);
			valueNodes[i] = parseSOS(ctx, depth, value);
			i++;
		}
	} catch (error) {
		throw require_parser.addErrorPath(error, i, i in keyNodes ? "value" : "key");
	}
	return require_parser.createMapNode(id, current, sentinel, keyNodes, valueNodes);
}
function parseSet(ctx, depth, id, current) {
	const items = new Array(current.size);
	let i = 0;
	try {
		for (const item of current.keys()) {
			items[i] = parseSOS(ctx, depth, item);
			i++;
		}
	} catch (error) {
		throw require_parser.addErrorPath(error, i);
	}
	return require_parser.createSetNode(id, current, items);
}
/**
* Sends the events of a stream that has ended, so the copy gets all of them.
* A stream that is still open throws, because the other sync modes cannot
* send its later events.
*/
function parseEndedStream(ctx, depth, id, current) {
	const events = current.endedEvents();
	if (!events) throw new require_opaque_reference.SerovalUnsupportedTypeError(current);
	const values = events.values;
	const last = values.length - 1;
	const sequence = new Array(values.length);
	if (last >= 0) require_parser.markParserRef(ctx.base, id);
	let i = 0;
	try {
		for (; i <= last; i++) sequence[i] = require_parser.createStreamEventNode(i < last ? 32 : events.success ? 34 : 33, id, parseSOS(ctx, depth, values[i]));
	} catch (error) {
		throw require_parser.addErrorPath(error, i);
	}
	return sequence;
}
function parseStream(ctx, depth, id, current) {
	const reference = require_parser.parseSpecialReference(ctx.base, 4);
	if (ctx.type === 2) {
		const result = require_parser.createStreamConstructorNode(id, reference, []);
		ctx.state.stream(ctx, depth, id, current);
		return result;
	}
	return require_parser.createStreamConstructorNode(id, reference, parseEndedStream(ctx, depth, id, current));
}
function parseLiveStream(ctx, depth, id, current) {
	if (ctx.type !== 2) throw new require_opaque_reference.SerovalUnsupportedTypeError(current);
	const result = require_parser.createStreamConstructorNode(id, require_parser.parseSpecialReference(ctx.base, 4), [], 1);
	ctx.state.live(ctx, depth, id, current);
	return result;
}
function parsePromise(ctx, depth, id, current) {
	if (ctx.type !== 2) throw new require_opaque_reference.SerovalUnsupportedTypeError(current);
	const resolver = require_parser.createIndexForValue(ctx.base, {});
	ctx.state.promise(ctx, resolver, depth, current);
	return require_parser.createPromiseConstructorNode(ctx.base, id, resolver);
}
function parsePluginSync(ctx, depth, id, current, currentPlugins) {
	for (let i = 0, len = currentPlugins.length; i < len; i++) {
		const plugin = currentPlugins[i];
		if (plugin.parse.sync && plugin.test(current)) return require_parser.createPluginNode(id, plugin.tag, plugin.parse.sync(current, { parse: (value) => parseSOS(ctx, depth, value) }, { id }));
	}
}
function parsePlugin(ctx, depth, id, current, currentPlugins) {
	if (currentPlugins) return ctx.type === 1 ? parsePluginSync(ctx, depth, id, current, currentPlugins) : ctx.state.plugin(ctx, depth, id, current, currentPlugins);
}
function parseSequence(ctx, depth, id, current) {
	const len = current.v.length;
	const nodes = new Array(len);
	let i = 0;
	try {
		for (; i < len; i++) nodes[i] = parseSOS(ctx, depth, current.v[i]);
	} catch (error) {
		throw require_parser.addErrorPath(error, i);
	}
	return require_parser.createSequenceNode(id, nodes, current.t, current.d);
}
function parseObjectPhase2(ctx, depth, id, current, currentClass) {
	if (currentClass === Object) return parsePlainObject(ctx, depth, id, current, false);
	switch (require_parser.getObjectKind(current, currentClass, ctx.base.features)) {
		case 2: return parsePlainObject(ctx, depth, id, current, true);
		case 3: return require_parser.createDateNode(id, current);
		case 4: return parseError(ctx, depth, 13, id, current);
		case 5: return parseError(ctx, depth, 14, id, current);
		case 6: return parseBoxed(ctx, depth, id, current);
		case 7: return require_parser.createArrayBufferNode(ctx.base, id, current);
		case 8: return parseView(ctx, depth, 15, id, current);
		case 9: return parseView(ctx, depth, 16, id, current);
		case 10: return parseView(ctx, depth, 20, id, current);
		case 11: return parseMap(ctx, depth, id, current);
		case 12: return parseSet(ctx, depth, id, current);
		case 13: return parsePromise(ctx, depth, id, current);
		case 14: return require_parser.createRegExpNode(id, current);
		case 15: return require_parser.createTemporalNode(id, require_parser.getTemporalType(currentClass), currentClass, current);
		case 16: return parsePlainObject(ctx, depth, id, current, !!currentClass);
		default: throw new require_opaque_reference.SerovalUnsupportedTypeError(current);
	}
}
function parseObject(ctx, depth, id, current) {
	if (Array.isArray(current)) return parseArray(ctx, depth, id, current);
	if (require_opaque_reference.isLiveStream(current)) return parseLiveStream(ctx, depth, id, current);
	if (current instanceof require_opaque_reference.Stream) return parseStream(ctx, depth, id, current);
	if (require_opaque_reference.isSequence(current)) return parseSequence(ctx, depth, id, current);
	const currentClass = require_parser.getObjectClass(current);
	if (currentClass === require_opaque_reference.OpaqueReference) return parseSOS(ctx, depth, current.replacement);
	const parsed = parsePlugin(ctx, depth, id, current, require_parser.getObjectPlugins(ctx.base, current, currentClass));
	if (parsed) return parsed;
	return parseObjectPhase2(ctx, depth, id, current, currentClass);
}
function parseFunction(ctx, depth, current) {
	const ref = require_parser.getReferenceNode(ctx.base, current);
	if (typeof ref !== "number") return ref;
	const plugin = parsePlugin(ctx, depth, ref, current, ctx.base.plugins);
	if (plugin) return plugin;
	throw new require_opaque_reference.SerovalUnsupportedTypeError(current);
}
function parseSOS(ctx, depth, current) {
	if (depth >= ctx.base.depthLimit) throw new require_opaque_reference.SerovalDepthLimitError(ctx.base.depthLimit);
	switch (typeof current) {
		case "boolean": return current ? require_parser.TRUE_NODE : require_parser.FALSE_NODE;
		case "undefined": return require_parser.UNDEFINED_NODE;
		case "string": return require_parser.createStringNode(current);
		case "number": return require_parser.createNumberNode(current);
		case "bigint": return require_parser.createBigIntNode(current);
		case "object":
			if (current) {
				const ref = require_parser.getReferenceNode(ctx.base, current);
				return typeof ref === "number" ? parseObject(ctx, depth + 1, ref, current) : ref;
			}
			return require_parser.NULL_NODE;
		case "symbol": return require_parser.parseWellKnownSymbol(ctx.base, current);
		case "function": return parseFunction(ctx, depth, current);
		default: throw new require_opaque_reference.SerovalUnsupportedTypeError(current);
	}
}
function parseTop(ctx, current) {
	const refs = ctx.base.refs;
	const size = refs.size;
	try {
		return parseSOS(ctx, 0, current);
	} catch (error) {
		require_parser.rollbackRefs(refs, size);
		throw error instanceof require_opaque_reference.SerovalParserError ? error : new require_opaque_reference.SerovalParserError(error);
	}
}
//#endregion
//#region src/core/context/stream-parser.ts
/**
* Streaming parse mode. Everything here is reached through the function
* fields of the stream parser state, which only `createStreamParserContext`
* sets, so synchronous consumers (`serialize`, `toJSON`) never bundle it.
*/
function createStreamParsePluginContext(ctx, depth) {
	const state = ctx.state;
	function parse(current) {
		state.parsing++;
		try {
			return parseSOS(ctx, depth, current);
		} finally {
			state.parsing--;
			if (!state.alive) releaseParserValues(ctx);
		}
	}
	return {
		parse,
		parseStreamSource(current) {
			state.parsing++;
			try {
				if (depth >= ctx.base.depthLimit) throw new require_opaque_reference.SerovalDepthLimitError(ctx.base.depthLimit);
				const id = require_parser.createIndexForValue(ctx.base, {});
				const node = require_parser.createStreamConstructorNode(id, require_parser.parseSpecialReference(ctx.base, 4), [], 1);
				iterateAsync(ctx, depth + 1, id, current, true);
				return node;
			} finally {
				state.parsing--;
				if (!state.alive) releaseParserValues(ctx);
			}
		},
		parseWithError(current) {
			try {
				return parse(current);
			} catch (error) {
				stopStreamParse(ctx, 1, error);
				return;
			}
		},
		isAlive: () => state.alive,
		pushPendingState: () => {
			pushPendingState(ctx);
		},
		popPendingState: () => {
			popPendingState(ctx);
		},
		onParse(node) {
			if (state.alive) {
				state.queue.push({
					node,
					initial: false,
					accept: void 0,
					refs: ctx.base.refs.size
				});
				if (state.parsing === 0) flushDeferred(ctx);
				drainOutput(ctx);
			}
		},
		onError(error) {
			stopStreamParse(ctx, 1, error);
		},
		addCleanup(callback) {
			addCleanup(ctx, callback);
		}
	};
}
function getStreamParsePluginContext(ctx, depth) {
	const contexts = ctx.state.pluginContexts;
	return contexts[depth] ?? (contexts[depth] = createStreamParsePluginContext(ctx, depth));
}
function addCleanup(ctx, callback) {
	if (ctx.state.alive) ctx.state.cleanups.push(callback);
	else callback();
}
function parsePluginStream(ctx, depth, id, current, currentPlugins) {
	for (let i = 0, len = currentPlugins.length; i < len; i++) {
		const plugin = currentPlugins[i];
		if (plugin.parse.stream && plugin.test(current)) return require_parser.createPluginNode(id, plugin.tag, plugin.parse.stream(current, getStreamParsePluginContext(ctx, depth), { id }));
	}
}
/**
* One listener shape serves both `Stream.on` (no accept) and
* `LiveStream.pump` (accept tied to record acceptance). Handlers return the
* parse error so the pump can stop the source.
*/
function streamListener(ctx, depth, id, subscription) {
	function handleEvent(type, terminal, value, accept) {
		let failure = void 0;
		if (ctx.state.alive) failure = parseEvent(ctx, depth, value, require_parser.createStreamEventNode.bind(null, type, id), accept);
		if (terminal && !accept) popPendingState(ctx);
		return failure;
	}
	const handle = (type, terminal) => (value, accept) => {
		if (subscription?.active) {
			ctx.state.deferred.push(() => {
				handleEvent(type, terminal, value, accept);
			});
			return;
		}
		return handleEvent(type, terminal, value, accept);
	};
	return {
		next: handle(32, false),
		throw: handle(33, true),
		return: handle(34, true),
		done() {
			popPendingState(ctx);
		},
		error(reason) {
			if (ctx.state.alive) stopStreamParse(ctx, 1, reason);
		}
	};
}
function subscribeStream(ctx, depth, id, current) {
	pushPendingState(ctx);
	const subscription = {
		active: true,
		failure: void 0
	};
	let cleanup;
	try {
		cleanup = current.on(streamListener(ctx, depth, id, subscription));
	} finally {
		subscription.active = false;
	}
	try {
		addCleanup(ctx, cleanup);
	} catch (error) {
		subscription.failure ?? (subscription.failure = { value: error });
	}
	const failure = subscription.failure;
	subscription.failure = void 0;
	if (failure) throw failure.value;
}
function consumeLiveStream(ctx, depth, id, current) {
	const cancel = current.pump(streamListener(ctx, depth, id));
	pushPendingState(ctx);
	addCleanup(ctx, () => {
		cancel(ctx.state.reason);
	});
}
function wrapPromiseResult(ctx, type, id, node) {
	return require_parser.createSerovalNode(type, id, void 0, void 0, void 0, void 0, void 0, [require_parser.parseSpecialReference(ctx.base, type === 23 ? 2 : 3), node]);
}
function handlePromise(type, id, depth, data) {
	if (this.state.alive) parseEvent(this, depth, data, wrapPromiseResult.bind(null, this, type, id), void 0);
	popPendingState(this);
}
function watchPromise(ctx, resolver, depth, current) {
	pushPendingState(ctx);
	let settled = false;
	current.then((data) => {
		if (!settled) {
			settled = true;
			handlePromise.call(ctx, 23, resolver, depth, data);
		}
	}, (data) => {
		if (!settled) {
			settled = true;
			handlePromise.call(ctx, 24, resolver, depth, data);
		}
	});
}
function returnIterator(iterator) {
	Promise.resolve().then(() => iterator.return?.()).catch(() => {});
}
/**
* Drives an async iterator directly. The next value is pulled only after the
* record for the previous one has been accepted, and cancellation returns
* the iterator once.
*/
function iterateAsync(ctx, depth, id, current, forwardReason) {
	const iterator = current[require_opaque_reference.SYM_ASYNC_ITERATOR]();
	const listener = streamListener(ctx, depth, id);
	let active = true;
	function stop() {
		if (active) {
			active = false;
			if (forwardReason) try {
				Promise.resolve(iterator.return?.(ctx.state.reason)).catch(() => {});
			} catch {}
			else returnIterator(iterator);
		}
	}
	function pull() {
		if (active) iterator.next().then((result) => {
			if (active) {
				if (result.done) {
					active = false;
					listener.return(result.value, void 0);
				} else if (listener.next(result.value, pull) !== void 0) {
					stop();
					listener.done();
				}
			}
		}, (error) => {
			if (active) {
				active = false;
				listener.throw(error, void 0);
			}
		});
	}
	pushPendingState(ctx);
	addCleanup(ctx, stop);
	pull();
}
function createStreamParserState(options) {
	return {
		alive: true,
		pending: 0,
		parsing: 0,
		queue: [],
		head: 0,
		writing: false,
		inFlight: void 0,
		deferred: [],
		reason: void 0,
		starting: false,
		onParse: options.onParse,
		onError: options.onError,
		onDone: options.onDone,
		cleanups: [],
		pluginContexts: [],
		stream: subscribeStream,
		live: consumeLiveStream,
		promise: watchPromise,
		iterable: iterateAsync,
		plugin: parsePluginStream
	};
}
function createStreamParserContext(options) {
	return {
		type: 2,
		base: require_parser.createBaseParserContext(options),
		state: createStreamParserState(options)
	};
}
function pushPendingState(ctx) {
	if (ctx.state.alive) ctx.state.pending++;
}
function popPendingState(ctx) {
	if (ctx.state.alive) {
		ctx.state.pending--;
		if (ctx.state.parsing === 0) flushDeferred(ctx);
		checkStreamParse(ctx);
	}
}
/**
* Parses the replayed events that were held back while their parent value was
* parsed. The list is taken out first, so an event that holds another replay
* stream collects its own held-back events, which its parse flushes in turn.
*/
function flushDeferred(ctx) {
	const state = ctx.state;
	while (state.alive && state.deferred.length > 0) {
		const list = state.deferred;
		state.deferred = [];
		for (let i = 0, len = list.length; i < len && state.alive; i++) list[i]();
	}
}
/**
* Parses a value that arrived after the root. Its record is queued before
* parsing starts so that records discovered inside it follow it, and it is
* dropped again if parsing fails. Returns the parse error after reporting
* it, or `undefined`.
*/
function parseEvent(ctx, depth, value, wrap, accept) {
	const state = ctx.state;
	if (state.parsing === 0) flushDeferred(ctx);
	const record = {
		node: void 0,
		initial: false,
		accept,
		refs: ctx.base.refs.size
	};
	let failure;
	state.queue.push(record);
	state.parsing++;
	try {
		record.node = wrap(parseSOS(ctx, depth, value));
	} catch (error) {
		failure = { value: error };
	} finally {
		state.parsing--;
		if (!state.alive) releaseParserValues(ctx);
	}
	if (failure) {
		state.deferred = [];
		stopStreamParse(ctx, 1, failure.value);
	} else {
		flushDeferred(ctx);
		drainOutput(ctx);
	}
	return failure?.value;
}
function takeRecord(state) {
	const record = state.queue[state.head];
	state.queue[state.head++] = void 0;
	if (state.head === state.queue.length) {
		state.queue.length = 0;
		state.head = 0;
	} else if (state.head > 1024 && state.head * 2 > state.queue.length) {
		state.queue.splice(0, state.head);
		state.head = 0;
	}
	return record;
}
/**
* Emits queued records one at a time. A callback that returns a promise
* pauses emission until it settles; the source event behind the record is
* accepted only after that.
*/
function drainOutput(ctx) {
	const state = ctx.state;
	if (state.writing || state.parsing > 0) return;
	while (state.alive && state.head < state.queue.length) {
		const record = takeRecord(state);
		if (!record.node) continue;
		let pending;
		state.writing = true;
		state.inFlight = record;
		state.parsing++;
		try {
			if (!state.onParse) throw new require_opaque_reference.SerovalStreamOutputError();
			const result = state.onParse(record.node, record.initial);
			if (result !== null && (typeof result === "object" || typeof result === "function")) {
				const then = Reflect.get(result, "then");
				if (typeof then === "function") pending = new Promise((resolve, reject) => {
					Reflect.apply(then, result, [resolve, reject]);
				});
			}
		} catch (error) {
			releaseRecord(record);
			stopStreamParse(ctx, 1, error);
			return;
		} finally {
			state.parsing--;
			if (!state.alive) releaseParserValues(ctx);
		}
		record.node = void 0;
		if (pending) {
			if (!state.alive) releaseRecord(record);
			pending.then(() => {
				state.writing = false;
				state.inFlight = void 0;
				if (state.alive) {
					const accept = record.accept;
					releaseRecord(record);
					accept?.();
					drainOutput(ctx);
				}
			}, (error) => {
				state.writing = false;
				state.inFlight = void 0;
				releaseRecord(record);
				stopStreamParse(ctx, 1, error);
			});
			return;
		}
		if (!state.alive) {
			releaseRecord(record);
			return;
		}
		state.writing = false;
		state.inFlight = void 0;
		const accept = record.accept;
		releaseRecord(record);
		accept?.();
	}
	checkStreamParse(ctx);
}
function checkStreamParse(ctx) {
	const state = ctx.state;
	if (state.alive && state.parsing === 0 && state.deferred.length === 0 && state.pending <= 0 && state.head === state.queue.length && !state.writing) stopStreamParse(ctx, 0);
}
function startStreamParse(ctx, current) {
	const state = ctx.state;
	let parsed;
	let failure;
	const refs = ctx.base.refs;
	const size = refs.size;
	state.starting = true;
	try {
		state.parsing++;
		try {
			parsed = parseSOS(ctx, 0, current);
		} catch (error) {
			failure = { value: error };
		} finally {
			state.parsing--;
			if (!state.alive) releaseParserValues(ctx);
		}
		if (failure) {
			require_parser.rollbackRefs(refs, size);
			state.deferred = [];
			if (state.alive) stopStreamParse(ctx, 1, failure.value);
			else throw require_parser.unwrapPathError(failure.value);
		} else if (parsed && state.alive) {
			state.queue.unshift({
				node: parsed,
				initial: true,
				accept: void 0,
				refs: size
			});
			flushDeferred(ctx);
			drainOutput(ctx);
		}
	} finally {
		state.starting = false;
	}
}
function runCleanups(state) {
	const cleanups = state.cleanups;
	let failure;
	state.cleanups = [];
	for (const record of state.queue) if (record) releaseRecord(record);
	state.queue.length = 0;
	state.head = 0;
	if (state.inFlight) releaseRecord(state.inFlight);
	state.inFlight = void 0;
	for (let i = 0, len = cleanups.length; i < len; i++) try {
		cleanups[i]();
	} catch (error) {
		failure ?? (failure = { value: error });
	}
	if (failure) throw failure.value;
}
function releaseRecord(record) {
	record.node = void 0;
	record.accept = void 0;
}
function releaseParserValues(ctx) {
	ctx.base.refs = /* @__PURE__ */ new Map();
	ctx.base.marked.clear();
	ctx.base.plugins = void 0;
	ctx.base.plainObjectPlugins = void 0;
	ctx.state.pluginContexts = [];
	if (ctx.state.parsing === 0) ctx.state.reason = void 0;
}
/**
* Ends the parse once: `onDone` on success, `onError` on failure, and every
* cleanup either way.
*/
function stopStreamParse(ctx, mode, reason) {
	const state = ctx.state;
	if (state.alive) {
		state.alive = false;
		const unsent = state.queue[state.head];
		if (mode !== 0 && unsent) require_parser.rollbackRefs(ctx.base.refs, unsent.refs);
		const onError = state.onError;
		const onDone = state.onDone;
		if (mode === 1 && onError) reason = require_parser.unwrapPathError(reason);
		if (mode === 1 && !onError && !(reason instanceof require_opaque_reference.SerovalParserError)) reason = new require_opaque_reference.SerovalParserError(reason);
		state.reason = reason;
		state.onParse = void 0;
		state.onError = void 0;
		state.onDone = void 0;
		state.writing = false;
		state.parsing++;
		let failure;
		try {
			if (mode === 1) {
				if (onError) onError(reason);
				else if (state.starting) throw reason;
			} else if (mode === 0) onDone?.();
		} catch (error) {
			failure = { value: error };
		}
		try {
			runCleanups(state);
		} catch (error) {
			failure ?? (failure = { value: error });
		} finally {
			state.parsing--;
			releaseParserValues(ctx);
			state.pending = 0;
		}
		if (failure) throw failure.value;
	}
}
function destroyStreamParse(ctx, reason) {
	stopStreamParse(ctx, 2, reason);
}
//#endregion
//#region src/core/cross/write.ts
/**
* Cross-reference variant of {@link serialize}. The output references a shared
* `$R` reference table on the target realm instead of being fully
* self-contained, so several payloads that share a `refs` map (and optionally a
* `scopeId`) can point at the same instances after evaluation - the basis for
* streaming a value across a network boundary in multiple chunks.
*
* Synchronous: use {@link crossSerializeAsync} for values containing Promises,
* or {@link crossSerializeStream} to emit chunks as they resolve.
*/
function crossSerialize(source, options = {}) {
	const plugins = require_opaque_reference.resolvePlugins(options.plugins);
	const ctx = createSyncParserContext({
		compactArrayBufferViews: options.compactArrayBufferViews,
		depthLimit: options.depthLimit,
		plugins,
		disabledFeatures: options.disabledFeatures,
		refs: options.refs
	});
	const tree = parseTop(ctx, source);
	return serializeTopCross(createCrossSerializerContext({
		plugins,
		features: ctx.base.features,
		scopeId: options.scopeId,
		markedRefs: ctx.base.marked,
		assignSharedRefsOnly: options.assignSharedRefsOnly
	}), tree);
}
/**
* Asynchronous variant of {@link crossSerialize}: awaits every reachable
* `Promise` before producing the cross-referenced string.
*/
async function crossSerializeAsync(source, options = {}) {
	const plugins = require_opaque_reference.resolvePlugins(options.plugins);
	const ctx = createAsyncParserContext({
		compactArrayBufferViews: options.compactArrayBufferViews,
		depthLimit: options.depthLimit,
		plugins,
		disabledFeatures: options.disabledFeatures,
		refs: options.refs
	});
	const tree = await parseTopAsync(ctx, source);
	return serializeTopCross(createCrossSerializerContext({
		plugins,
		features: ctx.base.features,
		scopeId: options.scopeId,
		markedRefs: ctx.base.marked,
		assignSharedRefsOnly: options.assignSharedRefsOnly
	}), tree);
}
/**
* Cross-reference variant of {@link toJSON}. Produces a single
* {@link SerovalNode} tree (not wrapped with feature/marked metadata) meant to
* be rebuilt with {@link fromCrossJSON} using a shared `refs` map.
*
* Synchronous: use {@link toCrossJSONAsync} for Promises, or
* {@link toCrossJSONStream} to emit nodes as they resolve.
*/
function toCrossJSON(source, options = {}) {
	const plugins = require_opaque_reference.resolvePlugins(options.plugins);
	return parseTop(createSyncParserContext({
		compactArrayBufferViews: options.compactArrayBufferViews,
		depthLimit: options.depthLimit,
		plugins,
		disabledFeatures: options.disabledFeatures,
		refs: options.refs
	}), source);
}
/**
* Asynchronous variant of {@link toCrossJSON}: awaits every reachable `Promise`
* before producing the node tree.
*/
async function toCrossJSONAsync(source, options = {}) {
	const plugins = require_opaque_reference.resolvePlugins(options.plugins);
	return await parseTopAsync(createAsyncParserContext({
		compactArrayBufferViews: options.compactArrayBufferViews,
		depthLimit: options.depthLimit,
		plugins,
		disabledFeatures: options.disabledFeatures,
		refs: options.refs
	}), source);
}
/**
* Streaming variant of {@link crossSerialize}. Emits the synchronous portion of
* the value immediately through `onSerialize`, then one further chunk each time
* a reachable `Promise` or `ReadableStream` produces a value, calling `onDone`
* when everything has settled.
*
* @returns A function that aborts the stream and releases its resources.
*/
function crossSerializeStream(source, options) {
	const plugins = require_opaque_reference.resolvePlugins(options.plugins);
	const onSerialize = options.onSerialize;
	const scopeId = options.scopeId;
	const ctx = createStreamParserContext({
		compactArrayBufferViews: options.compactArrayBufferViews,
		depthLimit: options.depthLimit,
		plugins,
		refs: options.refs,
		disabledFeatures: options.disabledFeatures,
		onParse(node, initial) {
			const serial = createCrossSerializerContext({
				plugins,
				features: ctx.base.features,
				scopeId,
				markedRefs: ctx.base.marked
			});
			return onSerialize(serializeTopCross(serial, node), initial);
		},
		onError: options.onError,
		onDone: options.onDone
	});
	startStreamParse(ctx, source);
	return destroyStreamParse.bind(null, ctx);
}
/**
* Streaming variant of {@link toCrossJSON}. Delivers {@link SerovalNode} chunks
* through `onParse` - the synchronous part first, then one per resolving
* `Promise` / `ReadableStream` - and calls `onDone` when the value has fully
* settled.
*
* @returns A function that aborts the stream and releases its resources.
*/
function toCrossJSONStream(source, options) {
	const plugins = require_opaque_reference.resolvePlugins(options.plugins);
	const ctx = createStreamParserContext({
		compactArrayBufferViews: options.compactArrayBufferViews,
		plugins,
		refs: options.refs,
		disabledFeatures: options.disabledFeatures,
		depthLimit: options.depthLimit,
		onParse: options.onParse,
		onError: options.onError,
		onDone: options.onDone
	});
	startStreamParse(ctx, source);
	return destroyStreamParse.bind(null, ctx);
}
//#endregion
//#region src/core/Serializer.ts
/**
* A stateful, incremental cross-serializer. Feed it values one at a time with
* {@link Serializer.write} or {@link Serializer.push}; each produces cross-
* referenced chunks through `onData` that assign onto the `globalIdentifier`
* object on the target realm. Call {@link Serializer.flush} once every value
* has been written, or {@link Serializer.close} to abort. It shares one `refs`
* map across all writes, so values repeated between them are emitted once.
*/
var Serializer = class {
	constructor(options) {
		this.alive = true;
		this.flushed = false;
		this.done = false;
		this.pending = 0;
		this.cleanups = [];
		this.refs = /* @__PURE__ */ new Map();
		this.keys = /* @__PURE__ */ new Set();
		this.ids = 0;
		this.options = options;
		this.plugins = require_opaque_reference.resolvePlugins(options.plugins);
	}
	/**
	* Serializes `value` and assigns the result to `globalIdentifier[key]` on the
	* target realm, streaming chunks through `onData` as async parts resolve.
	*/
	write(key, value) {
		const options = this.options;
		if (this.alive && !this.flushed && options) {
			this.pending++;
			this.keys.add(key);
			let starting = true;
			const cleanup = crossSerializeStream(value, {
				plugins: this.plugins,
				scopeId: options.scopeId,
				refs: this.refs,
				disabledFeatures: options.disabledFeatures,
				compactArrayBufferViews: options.compactArrayBufferViews,
				depthLimit: options.depthLimit,
				onError: (error) => {
					let failure;
					try {
						if (options.onError) options.onError(error);
						else if (starting) throw error instanceof require_opaque_reference.SerovalParserError ? error : new require_opaque_reference.SerovalParserError(error);
					} catch (handlerError) {
						failure = { value: handlerError };
					}
					try {
						this.finishWrite();
					} catch (finishError) {
						failure ?? (failure = { value: finishError });
					}
					if (failure) throw failure.value;
				},
				onSerialize: (data, initial) => {
					const current = this.options;
					if (this.alive && current) current.onData(initial ? current.globalIdentifier + "[\"" + require_opaque_reference.serializeString(key) + "\"]=" + data : data);
				},
				onDone: () => {
					this.finishWrite();
				}
			});
			starting = false;
			if (this.alive) this.cleanups.push(cleanup);
			else cleanup();
		}
	}
	finishWrite() {
		if (this.alive) {
			this.pending--;
			if (this.pending <= 0 && this.flushed && !this.done) this.close();
		}
	}
	getNextID() {
		while (this.keys.has("" + this.ids)) this.ids++;
		return "" + this.ids;
	}
	/**
	* Like {@link Serializer.write} but generates a fresh key for the value.
	* @returns The generated key the value was assigned to.
	*/
	push(value) {
		const newID = this.getNextID();
		this.write(newID, value);
		return newID;
	}
	/**
	* Signals that no more values will be written. Once every pending async value
	* has settled, `onDone` is called. Writes after this are ignored.
	*/
	flush() {
		if (this.alive) {
			this.flushed = true;
			if (this.pending <= 0 && !this.done) this.close();
		}
	}
	/**
	* Aborts serialization immediately, cancelling any pending async values and
	* releasing their resources, then calls `onDone`.
	*/
	close() {
		this.finish();
	}
	finish() {
		if (this.alive) {
			this.alive = false;
			const options = this.options;
			this.options = void 0;
			this.plugins = void 0;
			const cleanups = this.cleanups;
			this.cleanups = [];
			let failure;
			for (let index = 0, length = cleanups.length; index < length; index++) try {
				cleanups[index]();
			} catch (error) {
				failure ?? (failure = { value: error });
			}
			this.refs.clear();
			if (!this.done) {
				this.done = true;
				try {
					options?.onDone?.();
				} catch (error) {
					failure ?? (failure = { value: error });
				}
			}
			if (failure) throw failure.value;
		}
	}
};
//#endregion
//#region src/core/tree/write.ts
/**
* Serializes a JavaScript value into a self-contained JavaScript expression
* string. Turn it back into a value with {@link deserialize} (or by evaluating
* it in a `<script>`). Preserves cyclic and repeated references and supports
* many built-in types (`Date`, `RegExp`, `Map`, `Set`, typed arrays, `Error`,
* boxed primitives, and more).
*
* This is the synchronous variant: asynchronous values such as `Promise` or
* `ReadableStream` are not supported - use {@link serializeAsync} for those.
*
* @param source The value to serialize.
* @param options Plugins and disabled feature flags.
* @returns A JavaScript expression string.
*/
function serialize(source, options = {}) {
	const plugins = require_opaque_reference.resolvePlugins(options.plugins);
	const ctx = createSyncParserContext({
		compactArrayBufferViews: options.compactArrayBufferViews,
		depthLimit: options.depthLimit,
		plugins,
		disabledFeatures: options.disabledFeatures
	});
	const tree = parseTop(ctx, source);
	return serializeTopVanilla(createVanillaSerializerContext({
		plugins,
		features: ctx.base.features,
		markedRefs: ctx.base.marked
	}), tree);
}
/**
* Asynchronous variant of {@link serialize}. Awaits every `Promise` and drains
* every `ReadableStream` / async iterable reachable from `source`, inlining the
* resolved values, before producing the final JavaScript expression string.
*
* @param source The value to serialize.
* @param options Plugins and disabled feature flags.
* @returns A promise for a JavaScript expression string.
*/
async function serializeAsync(source, options = {}) {
	const plugins = require_opaque_reference.resolvePlugins(options.plugins);
	const ctx = createAsyncParserContext({
		compactArrayBufferViews: options.compactArrayBufferViews,
		depthLimit: options.depthLimit,
		plugins,
		disabledFeatures: options.disabledFeatures
	});
	const tree = await parseTopAsync(ctx, source);
	return serializeTopVanilla(createVanillaSerializerContext({
		plugins,
		features: ctx.base.features,
		markedRefs: ctx.base.marked
	}), tree);
}
/**
* Serializes a value into a plain, JSON-serializable tree ({@link SerovalJSON})
* rather than a JavaScript string. Send the tree with `JSON.stringify`, then
* rebuild the value with {@link fromJSON} - a pipeline that never evaluates
* code and is therefore safe across an untrusted boundary.
*
* Synchronous: use {@link toJSONAsync} for values containing Promises.
*/
function toJSON(source, options = {}) {
	const plugins = require_opaque_reference.resolvePlugins(options.plugins);
	const ctx = createSyncParserContext({
		compactArrayBufferViews: options.compactArrayBufferViews,
		depthLimit: options.depthLimit,
		plugins,
		disabledFeatures: options.disabledFeatures
	});
	return {
		t: parseTop(ctx, source),
		f: ctx.base.features,
		m: Array.from(ctx.base.marked)
	};
}
/**
* Asynchronous variant of {@link toJSON}. Awaits every reachable `Promise`
* before producing the {@link SerovalJSON} tree.
*/
async function toJSONAsync(source, options = {}) {
	const plugins = require_opaque_reference.resolvePlugins(options.plugins);
	const ctx = createAsyncParserContext({
		compactArrayBufferViews: options.compactArrayBufferViews,
		depthLimit: options.depthLimit,
		plugins,
		disabledFeatures: options.disabledFeatures
	});
	return {
		t: await parseTopAsync(ctx, source),
		f: ctx.base.features,
		m: Array.from(ctx.base.marked)
	};
}
/**
* Compiles a {@link SerovalJSON} tree into a JavaScript expression string - the
* same output {@link serialize} produces - which can then be evaluated with
* {@link deserialize}.
*
* The compiler assumes the tree was produced by this library's parser: it
* interpolates the tree's already-escaped string fields verbatim and does not
* re-escape them. Only pass trees you produced yourself, never an untrusted
* tree - for that, rebuild the value with {@link fromJSON} instead.
*/
function compileJSON(source, options = {}) {
	require_validate_json.assertSerovalJSON(source);
	return serializeTopVanilla(createVanillaSerializerContext({
		plugins: require_opaque_reference.resolvePlugins(options.plugins),
		features: source.f,
		markedRefs: source.m
	}), source.t);
}
//#endregion
Object.defineProperty(exports, "Serializer", {
	enumerable: true,
	get: function() {
		return Serializer;
	}
});
Object.defineProperty(exports, "compileJSON", {
	enumerable: true,
	get: function() {
		return compileJSON;
	}
});
Object.defineProperty(exports, "crossSerialize", {
	enumerable: true,
	get: function() {
		return crossSerialize;
	}
});
Object.defineProperty(exports, "crossSerializeAsync", {
	enumerable: true,
	get: function() {
		return crossSerializeAsync;
	}
});
Object.defineProperty(exports, "crossSerializeStream", {
	enumerable: true,
	get: function() {
		return crossSerializeStream;
	}
});
Object.defineProperty(exports, "serialize", {
	enumerable: true,
	get: function() {
		return serialize;
	}
});
Object.defineProperty(exports, "serializeAsync", {
	enumerable: true,
	get: function() {
		return serializeAsync;
	}
});
Object.defineProperty(exports, "toCrossJSON", {
	enumerable: true,
	get: function() {
		return toCrossJSON;
	}
});
Object.defineProperty(exports, "toCrossJSONAsync", {
	enumerable: true,
	get: function() {
		return toCrossJSONAsync;
	}
});
Object.defineProperty(exports, "toCrossJSONStream", {
	enumerable: true,
	get: function() {
		return toCrossJSONStream;
	}
});
Object.defineProperty(exports, "toJSON", {
	enumerable: true,
	get: function() {
		return toJSON;
	}
});
Object.defineProperty(exports, "toJSONAsync", {
	enumerable: true,
	get: function() {
		return toJSONAsync;
	}
});
