// Test module: a small made-up run file through the site's own encodeRun, as base64 for Go. Not a real recording.
import { FIELDS } from '../js/setups/telemetry.js';
import { encodeRun } from '../js/setups/runfile.js';

const TYPES = { f64: Float64Array, f32: Float32Array, i32: Int32Array };
const STEP = 1 / 300;

function made(n) {
  const cols = { n, step: STEP, clock: new Float64Array(n), t: new Float64Array(n) };
  for (let i = 0; i < n; i++) { cols.clock[i] = 1000 + i * STEP; cols.t[i] = i * STEP; }
  let k = 0;
  for (const [name, { type, n: per }] of Object.entries(FIELDS)) {
    const a = new TYPES[type](n * per);
    for (let j = 0; j < a.length; j++) a[j] = type === 'i32' ? (j * 7 + k) % 9000 : Math.sin(j * 0.37 + k) * (k + 1);
    cols[name] = a;
    k++;
  }
  return cols;
}

/** A run of n records of the car carModel, as base64. */
export const runBase64 = (n, carModel) => encodeRun({
  cols: made(n),
  carModel,
  track: 'Greece Loutraki - Aghii Theodori',
  started: new Date(Date.UTC(2026, 11, 16, 9, 30, 0)),
  setup: null,
  app: '0.7.0',
}).toBase64();
