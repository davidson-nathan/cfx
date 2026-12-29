"use strict";
let binding;
const native = new Proxy(Object.create(null), {
  get(_target, key) {
    if (!binding)
      throw new Error(
        "CFX WebAssembly is not initialized. Call await init() first.",
      );
    if (key === "parseFile" || key === "parseSyntaxFile") {
      return () => {
        const error = new Error(
          "Browser file paths are unavailable. Read a File with arrayBuffer() and use parseBytes or parseSyntaxBytes.",
        );
        error.status = 9;
        error.category = "io-failure";
        throw error;
      };
    }
    return binding[key];
  },
});
module.exports = {
  native,
  setNative(value) {
    binding = value;
  },
};
