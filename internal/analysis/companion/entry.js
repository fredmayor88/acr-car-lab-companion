// The app's way into the site's analysis, served by internal/analysis beside the site's files as companion/entry.js.
// Go can call only exported functions, so the tools' list comes through one; the host is globalThis.host, where
// internal/jsengine puts the app's host functions.
import { TOOLS, answer } from '../js/analysis/tools.js';

/**
 * The tools as the MCP lists them: name, description and the JSON Schema of the arguments, and writes: true for a tool
 * that writes (absent for any other, whatever its own value).
 */
export const tools = () => TOOLS.map(({ name, description, input, writes }) =>
  (writes === true ? { name, description, input, writes } : { name, description, input }));

/** The answer of one tool as JSON text. */
export const ask = (tool, argsJson) => answer(tool, argsJson, globalThis.host);

/** 64 KB made and let go: whether the engine can still take memory after an "internal" answer. */
export const probe = () => new Uint8Array(1 << 16).length;
