// Test module for engine_test.go, served beside the site's files: a small made-up run through the site's own encodeRun
// and decodeRun. Not a real recording.
import { FIELDS, MORE_FIELDS } from '../js/setups/telemetry.js';
import { decodeRun, encodeRun } from '../js/setups/runfile.js';

const TYPES = { f64: Float64Array, f32: Float32Array, i32: Int32Array };
const STEP = 1 / 300;

// n records of every column of FIELDS, two of MORE_FIELDS and the stage clock, with values that differ per column,
// record and wheel (a NaN too)
function made(n) {
  const cols = { n, step: STEP, clock: new Float64Array(n), t: new Float64Array(n) };
  for (let i = 0; i < n; i++) { cols.clock[i] = 1000 + i * STEP; cols.t[i] = i * STEP; }
  const fill = (name, type, per, k) => {
    const a = new TYPES[type](n * per);
    for (let j = 0; j < a.length; j++) a[j] = type === 'i32' ? (j * 7 + k) % 9000 : Math.sin(j * 0.37 + k) * (k + 1);
    cols[name] = a;
  };
  let k = 0;
  for (const [name, { type, n: per }] of Object.entries(FIELDS)) fill(name, type, per, k++);
  for (const name of ['wheelSlip', 'tyreCoreTemperature']) fill(name, MORE_FIELDS[name].type, MORE_FIELDS[name].n, k++);
  cols.brake[3] = NaN;
  cols.stageMs = new Int32Array(n).map((_, i) => (i < 2 ? -1 : Math.round(i * STEP * 1000)));
  return cols;
}

const RUN = {
  carModel: 'lancia_stratos',
  track: 'Greece Loutraki - Aghii Theodori',
  started: new Date(Date.UTC(2026, 11, 16, 9, 30, 0, 250)),
  setup: { name: 'Gravel ñ ü 日本', surface: 'gravel', values: { 'Wheels.Front.TyrePressure': 1.9, 'Gearbox.Final': 'short' }, compound: 'gravel_soft' },
  app: '0.7.0',
};

/** The made-up run's file. */
export const encoded = n => encodeRun({ cols: made(n), ...RUN });

/** The same as base64, for Go. */
export const encodedBase64 = n => encoded(n).toBase64();

const bits = a => new Uint8Array(a.buffer, a.byteOffset, a.byteLength);
const sameBits = (a, b) => !!a && !!b && a.constructor === b.constructor && a.length === b.length
  && bits(a).every((x, i) => x === bits(b)[i]);

/** What decodeRun gives back from `bytes`, compared with the made-up run of n records. */
export function decoded(bytes, n) {
  const want = made(n), run = decodeRun(bytes);
  const names = Object.keys(want).filter(name => ArrayBuffer.isView(want[name]));
  return {
    n: run.cols.n,
    step: run.cols.step,
    columns: names.length,
    different: names.filter(name => !sameBits(want[name], run.cols[name])),
    extra: Object.keys(run.cols).filter(name => ArrayBuffer.isView(run.cols[name]) && !names.includes(name)),
    carModel: run.carModel,
    track: run.track,
    started: run.started.toISOString(),
    setup: run.setup,
    app: run.app,
  };
}

/** The same, without leaving JavaScript. */
export const roundTrip = n => decoded(encoded(n), n);
