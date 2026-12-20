const require_opaque_reference = require("./opaque-reference-CNq1dgY8.cjs");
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
	if (typeof source !== "object" || source === null || Array.isArray(source)) throw new require_opaque_reference.SerovalMalformedNodeError(source, "payload is not an object");
	const features = Reflect.get(source, "f");
	const marked = Reflect.get(source, "m");
	if (typeof features !== "number" || !Number.isInteger(features)) throw new require_opaque_reference.SerovalMalformedNodeError(source, "features are not an integer");
	if (!Array.isArray(marked)) throw new require_opaque_reference.SerovalMalformedNodeError(source, "marked ids are not an array");
	for (const id of marked) if (!isNonNegativeInteger(id)) throw new require_opaque_reference.SerovalMalformedNodeError(source, "marked id is not a non-negative integer");
}
//#endregion
Object.defineProperty(exports, "assertSerovalJSON", {
	enumerable: true,
	get: function() {
		return assertSerovalJSON;
	}
});
