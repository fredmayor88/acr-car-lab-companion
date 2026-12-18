// Test script, run by Node: the site's analysis answering in Node, to set against the same questions answered by the
// app (QuickJS, through mcp.Serve). Not part of the app.
//
//   node answers.mjs <the site's folder> <an empty runs folder>
//
// It writes two made-up runs into the runs folder (the site's own testlib/analysisRun.js: madeRun at 100 records a
// second, and a copy with 1 s cut out, 1 minute later), with set file times, then asks every tool with a host made the
// way the app makes its own (internal/analysis/host.go): the runs newest first, their size and time in ms; every car's
// data; no save file and no writeSave. It prints { questions: [{ tool, args }], answers: [text] } as JSON.
import { readFileSync, readdirSync, statSync, utimesSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';

const [site, runsDir] = process.argv.slice(2);
const from = path => import(pathToFileURL(join(site, path)).href);
const { madeRun, cutCols, allCarData } = await from('testlib/analysisRun.js');
const { decodeRun, encodeRun, runFileName } = await from('js/setups/runfile.js');
const { answer } = await from('js/analysis/tools.js');

// the runs: the made-up one, and the same with 1 s cut out at 10 s (in the corner), started a minute later
const made = madeRun({ step: 0.01 }); // 100 records a second: a small run (the game sends about 333)
const started = new Date(made.started.getTime() + 60000);
const cut = {
  name: runFileName({ carModel: made.carModel, track: made.track, started, setupName: made.setup?.name, stageMs: made.known.stage.ms - 1000 }),
  bytes: encodeRun({ cols: cutCols(decodeRun(made.bytes).cols, 10, 1, true), carModel: made.carModel, track: made.track, started, setup: made.setup }),
};
for (const [k, r] of [made, cut].entries()) {
  const p = join(runsDir, r.name);
  writeFileSync(p, r.bytes);
  const t = Date.UTC(2026, 11, 16, 10, k) / 1000;
  utimesSync(p, t, t);
}

// the host, as the app's
const files = readdirSync(runsDir).filter(n => n.endsWith('.acrdrive')).map(name => {
  const st = statSync(join(runsDir, name));
  return { name, size: st.size, modified: Math.floor(st.mtimeMs) };
}).sort((a, b) => b.modified - a.modified || (a.name < b.name ? -1 : a.name > b.name ? 1 : 0));
const cars = allCarData();
const logs = [];
const host = {
  runs: () => files.map(f => ({ ...f })),
  runBytes: name => (files.some(f => f.name === name) ? new Uint8Array(readFileSync(join(runsDir, name))) : null),
  cars: () => Object.keys(cars).sort(),
  carData: slug => (Object.hasOwn(cars, slug) ? cars[slug] : null),
  saveBytes: () => null,
  log: text => logs.push(text),
};

const run = made.name, other = cut.name;
const questions = [
  { tool: 'list_runs', args: {} },
  { tool: 'run_overview', args: { run } },
  { tool: 'list_measurements', args: { search: 'clearance' } },
  { tool: 'measure', args: { run, values: ['motion.speed', 'suspension.floorClearance'], stats: ['mean', 'min', 'max', 'p10', 'p90'] } },
  { tool: 'series', args: { run, values: ['motion.speed', 'driver.throttle'], points: 12 } },
  { tool: 'corners', args: { run } },
  { tool: 'corners', args: { run, corner: 1 } },
  { tool: 'events', args: { run } },
  { tool: 'shifts', args: { run, road: 'dry' } },
  { tool: 'shifts', args: { run: other, most: 2 } },
  { tool: 'unused_grip', args: { run, road: 'dry', tyre: 'TarmacSoft' } },
  { tool: 'unused_grip', args: { run, road: 'wet', tyre: 'TarmacWet' } },
  { tool: 'unused_grip', args: { run: other, road: 'snow', tyre: 'FullSnow' } },
  { tool: 'compare_runs', args: { run, other, values: ['suspension.wheelTravel'], points: 10 } },
  { tool: 'setup', args: { run } },
  { tool: 'setup', args: { car: 'lancia-stratos', setup: 'Tarmac · Balanced', against: 'Gravel · Balanced' } },
  // no host.writeSave, as the app without a save folder: refused with cannot-save in both
  { tool: 'save_setup', args: { car: 'lancia-stratos', name: 'Mine', stage: 'Munster', surface: 'Tarmac', from: 'Tarmac · Balanced' } },
];
const answers = questions.map(q => answer(q.tool, JSON.stringify(q.args), host));
if (logs.length) process.stderr.write(`the analysis logged:\n${logs.join('\n')}\n`);
process.stdout.write(JSON.stringify({ questions, answers }));
