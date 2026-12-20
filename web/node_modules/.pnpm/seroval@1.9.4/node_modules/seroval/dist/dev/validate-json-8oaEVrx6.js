import { et as SerovalMalformedNodeError } from "./opaque-reference-DjTlud30.js";
//#region src/core/tree/validate-json.ts
function isNonNegativeInteger(value) {
	return typeof value === "number" && Number.isSafeInteger(value) && value >= 0;
}
/**
* Checks the root of a {@link SerovalJSON} payload before any field is read.
* `f` must be an integer and `m` an array of non-negative integers. The node
* in `t` is validated by the deserializer while it walks the tree.
*/
function assertSerovalJSON(source) {
	if (typeof source !== "object" || source === null || Array.isArray(source)) throw new SerovalMalformedNodeError(source, "payload is not an object");
	const features = Reflect.get(source, "f");
	const marked = Reflect.get(source, "m");
	if (typeof features !== "number" || !Number.isInteger(features)) throw new SerovalMalformedNodeError(source, "features are not an integer");
	if (!Array.isArray(marked)) throw new SerovalMalformedNodeError(source, "marked ids are not an array");
	for (const id of marked) if (!isNonNegativeInteger(id)) throw new SerovalMalformedNodeError(source, "marked id is not a non-negative integer");
}
//#endregion
export { assertSerovalJSON as t };
