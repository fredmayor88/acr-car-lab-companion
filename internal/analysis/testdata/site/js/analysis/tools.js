// A stand-in for the site's js/analysis/tools.js, with the same interface, for the app's tests until the site's own file
// is in the submodule: TOOLS (name, description, input, and writes on a tool that writes) and answer(tool, argsJson,
// host = globalThis.host), which gives a JSON text and never throws (but for the tool "throws", which breaks that on
// purpose). It reads and writes only through the host, as the real one does, and opens a run with the site's own
// decodeRun.
import { decodeRun } from '../setups/runfile.js';

const object = (properties = {}, required = []) => ({ type: 'object', properties, required });
const RUN = { type: 'string', description: 'The run file\'s name, as list_runs gives it.' };

export const TOOLS = [
  { name: 'list_runs', description: 'The saved runs, newest first.', input: object() },
  { name: 'run_info', description: 'One run: car, stage and records.', input: object({ run: RUN }, ['run']) },
  { name: 'save_info', description: 'The game\'s save file: its size, or null.', input: object() },
  { name: 'car', description: 'A car\'s data.', input: object({ slug: { type: 'string' } }, ['slug']) },
  { name: 'count', description: 'Counts the calls since the modules were loaded.', input: object(), writes: false },
  {
    name: 'write_save',
    description: 'Writes next (base64) over the save file built from was (base64; without it, the file host.saveBytes gives).',
    input: object({ next: { type: 'string' }, was: { type: 'string' } }),
    writes: true,
  },
  { name: 'spin', description: 'Never ends.', input: object() },
  { name: 'fail', description: 'An unexpected error inside the analysis.', input: object() },
  { name: 'throws', description: 'Breaks the rule that answer never throws.', input: object() },
  { name: 'exit', description: 'Calls host.testExit when the test gave one.', input: object() },
  { name: 'logsOOM', description: 'Logs a line with "out of memory" in it, and answers normally.', input: object() },
  { name: 'hog', description: 'Keeps memory until there is none.', input: object() },
  { name: 'hogFreed', description: 'Takes memory until there is none, and lets it go.', input: object() },
  { name: 'hogQuiet', description: 'Keeps memory until not even 4 KB are left, and answers "internal" without a log line.', input: object() },
];

let calls = 0;
const kept = [];

const refuse = (error, message) => ({ error, message });

function run(tool, args, host) {
  switch (tool) {
    case 'list_runs':
      return { runs: host.runs() };
    case 'run_info': {
      const bytes = host.runBytes(args.run);
      if (bytes === null || bytes === undefined) {
        return refuse('unknown-run', `There is no saved run named "${args.run}". The list of saved runs gives their names.`);
      }
      let d;
      try {
        d = decodeRun(bytes);
      } catch {
        return refuse('not-a-run', `"${args.run}" is not a saved run, or the file is damaged.`);
      }
      return { run: args.run, carModel: d.carModel, track: d.track, records: d.cols.n, bytes: bytes.length };
    }
    case 'save_info': {
      const bytes = host.saveBytes();
      return { bytes: bytes === null ? null : bytes.length, head: bytes === null ? null : String.fromCharCode(...bytes.subarray(0, 4)) };
    }
    case 'car': {
      const car = host.carData(args.slug), setups = car?.data?.setups ?? null;
      return {
        slug: args.slug,
        known: car !== null,
        cars: host.cars().length,
        dataSlug: car?.data?.slug ?? null,
        gameSlug: car?.game?.slug ?? null,
        gearingSlug: car === null ? null : car.gearing?.slug ?? 'none',
        setups: setups === null ? null : setups.map(s => s.name),
      };
    }
    case 'count':
      return { calls: ++calls };
    case 'write_save': {
      if (typeof host.writeSave !== 'function') return refuse('cannot-save', 'This app cannot save.');
      const was = 'was' in args ? args.was : (host.saveBytes()?.toBase64() ?? '');
      let written;
      try {
        written = host.writeSave(args.next, was);
      } catch (e) {
        return refuse(e.code ?? 'no-code', `${e.name}: ${e.message}`);
      }
      const after = host.saveBytes();
      return { backup: written.backup, keys: Object.keys(written), after: after === null ? null : after.toBase64() };
    }
    case 'spin':
      host.log('spinning');
      for (;;) { /* until interrupted */ }
    case 'fail':
      throw new Error('a mistake, at C:\\Users\\Somebody\\Documents\\x.js');
    case 'logsOOM':
      host.log('a note that says out of memory, and nothing went wrong');
      return { calls: ++calls };
    case 'hog':
      for (;;) kept.push(new Uint8Array(1 << 20));
    case 'hogFreed': {
      const mine = [];
      for (;;) mine.push(new Uint8Array(1 << 20));
    }
    case 'exit':
      host.testExit();
      return { exited: false };
    default:
      return refuse('bad-request', `There is no tool named "${tool}".`);
  }
}

export function answer(tool, argsJson, host = globalThis.host) {
  if (tool === 'throws') throw new TypeError('the stand-in broke its rule');
  if (tool === 'hogQuiet') {
    const text = JSON.stringify(refuse('internal', 'The calculation failed inside the analysis.'));
    for (const size of [1 << 20, 1 << 16, 1 << 12]) {
      try {
        for (;;) kept.push(new Uint8Array(size));
      } catch { /* the next smaller size */ }
    }
    return text;
  }
  try {
    return JSON.stringify(run(tool, JSON.parse(argsJson), host));
  } catch (e) {
    try { host.log?.(`${tool} failed: ${e?.message ?? e}\n${e?.stack ?? ""}`); } catch { /* as the site's: no part of the answer */ }
    return JSON.stringify(refuse('internal', 'The calculation failed inside the analysis.'));
  }
}
