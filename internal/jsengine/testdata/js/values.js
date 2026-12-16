// Test module for engine_test.go: values in and out, exceptions, bytes, the host, long calls.
import { twice } from './lib/util.js';

export const echo = (...args) => args.length === 1 ? args[0] : args;

export const nothing = () => undefined;

export const double = x => twice(x);

export function fail(code) {
  const e = new RangeError(`failed with ${code}`);
  e.code = code;
  throw e;
}

export function failPlain() {
  throw 'just text';
}

export class CodedError extends Error {
  constructor(code, message) {
    super(message);
    this.name = 'CodedError';
    this.code = code;
  }
}

export function failCoded() {
  throw new CodedError('not-a-run', 'too short');
}

// what the code received: a Uint8Array over its own ArrayBuffer, and its bytes as base64
export function bytesInfo(u8) {
  return {
    uint8: u8 instanceof Uint8Array,
    own: u8.byteOffset === 0 && u8.buffer.byteLength === u8.length,
    length: u8.length,
    base64: u8.toBase64(),
  };
}

export function bytesPair(a, x, b) {
  return [a.length, x, b.length, a[0], b[b.length - 1]];
}

// tells the test it has started, when the test gave a host function for that
const started = () => { if (typeof host.started === 'function') host.started(); };

// runs until it is interrupted
export function spin() {
  started();
  let n = 0;
  for (;;) n++;
}

export function busy(ms) {
  started();
  const end = Date.now() + ms;
  let n = 0;
  while (Date.now() < end) n++;
  return ms;
}

export async function later(x) {
  await null;
  await Promise.resolve();
  return { later: x };
}

export async function laterFail() {
  await null;
  throw new CodedError('async', 'failed later');
}

export async function spinLater() {
  started();
  await null;
  let n = 0;
  for (;;) n++;
}

// three promise chains that feed themselves, and a promise that never settles: what is left of them when the call is
// cancelled must not run on in the next call
let ticks = 0;
export function chains() {
  started();
  const loop = async () => {
    for (;;) {
      ticks++;
      await null;
    }
  };
  loop();
  loop();
  loop();
  return new Promise(() => {});
}

export const tickCount = () => ticks;

// returns at once, and leaves behind promise chains that feed themselves
export function leaveChains() {
  const loop = async () => {
    for (;;) await null;
  };
  loop();
  loop();
  return 'left';
}

// state a module keeps between calls
let bumps = 0;
export const bump = () => ++bumps;

// a host function, called from JavaScript
export function useHost(name, ...args) {
  const r = host[name](...args);
  return r instanceof Uint8Array ? { bytes: bytesInfo(r) } : { value: r === undefined ? 'undefined' : r };
}

export function hostError(name) {
  try {
    host[name]();
    return 'no error';
  } catch (e) {
    return { name: e.name, message: e.message, code: e.code ?? null, isError: e instanceof Error };
  }
}

export function unknownHost() {
  return typeof host.nope;
}

// a value JSON cannot hold
export const cyclic = () => {
  const o = {};
  o.o = o;
  return o;
};

export const big = () => 10n;
