import state from "./state.cjs";
import api from "../src/index.mjs";
import { loadBinding } from "./runtime.mjs";
export * from "../src/index.mjs";
export async function init(options) {
  state.setNative(await loadBinding(options));
}

export default { ...api, init };
