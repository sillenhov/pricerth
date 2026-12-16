// golden.mjs — runs internal/htc's engine.js and glue.js under Node (V8) and writes the golden files
// internal/htc/golden_test.go compares the Go wrapper (goja) against.
//
// For every internal/htc/testdata/golden/<name>.input.json (written by
// `go test ./internal/htc -run TestGolden -htc.write-inputs`), it writes <name>.json: the reading
// (htcRead) and, when the engine has an item, every step's table (htcAll): the modifiers the tables
// name, once each and one per line, then each step's table with one outcome row per line, so a change
// to the engine or its data shows as a change to the rows it touches.
//
// The two scripts run in a fresh vm context with nothing but the language's own globals — no
// require, process or fetch — as under goja. Run it with Node's permission model, reading only
// internal/htc and writing only the golden directory; it spawns nothing and opens no socket:
//
//   node --permission \
//     --allow-fs-read="$PWD/internal/htc" \
//     --allow-fs-write="$PWD/internal/htc/testdata/golden" \
//     tools/htc/golden.mjs
import { readFileSync, readdirSync, writeFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';
import { createContext, runInContext } from 'node:vm';
import { gunzipSync } from 'node:zlib';

const htc = join(dirname(fileURLToPath(import.meta.url)), '..', '..', 'internal', 'htc');
const golden = join(htc, 'testdata', 'golden');

const context = createContext({});
for (const name of ['engine.js', 'glue.js']) {
  runInContext(readFileSync(join(htc, name), 'utf8'), context, { filename: name });
}
const gz = (name) => gunzipSync(readFileSync(join(htc, 'data', name))).toString('utf8');
context.__args = [gz('mods.json.gz'), gz('base_items.json.gz'), gz('essences.json.gz')];
runInContext('htcInit(__args[0], __args[1], __args[2]); delete globalThis.__args;', context);

const call = (fn, ...args) => {
  context.__args = args;
  const out = runInContext(`${fn}(...__args)`, context);
  delete context.__args;
  return out;
};

const inputs = readdirSync(golden).filter((f) => f.endsWith('.input.json')).sort();
if (inputs.length === 0) throw new Error(`no inputs in ${golden}`);
// One step's table: its fields on the first line, then one outcome row per line.
const table = (t) => {
  if (t.outcomes === undefined) return JSON.stringify(t);
  const head = JSON.stringify(Object.assign({}, t, { outcomes: undefined }));
  const rows = t.outcomes.map((r) => JSON.stringify(r)).join(',\n');
  return `${head.slice(0, -1)},"outcomes":[${rows === '' ? '' : `\n${rows}\n`}]}`;
};

for (const file of inputs) {
  const name = file.slice(0, -'.input.json'.length);
  const read = call('htcRead', readFileSync(join(golden, file), 'utf8'));
  const state = JSON.parse(read).item.state;
  let body = '"mods": null,\n"steps": null';
  let count = 'read only';
  if (state !== null) {
    const all = JSON.parse(call('htcAll', JSON.stringify(state)));
    body = `"mods": [\n${all.mods.map((m) => JSON.stringify(m)).join(',\n')}\n],\n` +
      `"steps": [\n${all.steps.map(table).join(',\n')}\n]`;
    count = `${all.steps.length} steps, ${all.mods.length} modifiers`;
  }
  writeFileSync(join(golden, `${name}.json`), `{"read": ${JSON.stringify(JSON.parse(read), null, 1)},\n${body}}\n`);
  console.log(`${name}: ${count}`);
}
