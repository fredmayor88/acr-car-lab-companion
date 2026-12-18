// Test module: a made-up save file of setups through the site's own savefile.js, as base64 for Go. Not a real save of
// the game: its head is "GVAS", four zero bytes and the name of the save's class, as far as savefile.js and the app's
// bridge.CheckSave read a head.
import { addSetup, parseSave, serializeSave } from '../js/setups/savefile.js';

const MARK = 'CarSetupsSaveGameData';

/** A save file with the setups of entries, in order: each { slug, name, from (a default setup's name), track, surface,
 *  values (changed values, optional), drop (keys of the file the setup lacks, optional) }, made one minute apart from
 *  2026-12-01 09:00 UTC. data: each car's setups-data JSON by slug. */
export function saveBase64(data, entries) {
  const name = new TextEncoder().encode(`${MARK}\0`);
  const head = new Uint8Array(8 + 4 + name.length);
  head.set(new TextEncoder().encode('GVAS'), 0);
  new DataView(head.buffer).setInt32(8, name.length, true);
  head.set(name, 12);
  let save = parseSave(serializeSave({ head, version: 1, cars: [] }));
  let t = Date.UTC(2026, 11, 1, 9);
  for (const e of entries) {
    const d = data[e.slug], base = d.setups.find(x => x.name === e.from);
    if (!base) throw new Error(`no default setup ${e.from} of ${e.slug}`);
    save = addSetup(save, d.params, { ...base.values, ...e.values }, { name: e.name, track: e.track, surface: e.surface ?? base.surface,
      carId: d.saveId, version: '0.7.0.1', author: 'someone' }, new Date(t += 60000));
    if (e.drop) {
      // the keys of the file (per wheel, such as "Suspensions.FrontLeft.SpringStiffness") the new setup lacks
      const car = save.cars.find(c => (typeof c.id === 'string' ? c.id : c.id.s) === d.saveId), s = car.setups.at(-1);
      s.params = s.params.filter(([k]) => !e.drop.includes(typeof k === 'string' ? k : k.s));
    }
  }
  return serializeSave(save).toBase64();
}

/** The setups of the save (base64) as [{ car (the save's id), names: [...] }], in the file's order. */
export function setupsOf(b64) {
  const save = parseSave(Uint8Array.fromBase64(b64));
  const text = x => (typeof x === 'string' ? x : x.s);
  return save.cars.map(c => ({ car: text(c.id), names: c.setups.map(s => text(s.name)), tracks: c.setups.map(s => text(s.track)) }));
}
