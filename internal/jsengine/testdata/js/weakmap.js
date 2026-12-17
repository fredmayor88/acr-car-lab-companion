// The WeakMap's behaviour, as the language gives it: checks() lists every case that comes out otherwise ([] in Node).

export function checks() {
  const bad = [];
  const expect = (name, ok) => { if (!ok) bad.push(name); };
  const throwsType = f => { try { f(); return false; } catch (e) { return e instanceof TypeError; } };

  // get, has, set, delete
  const m = new WeakMap(), k = { a: 1 };
  expect('has before set', m.has(k) === false);
  expect('get before set', m.get(k) === undefined);
  expect('delete before set', m.delete(k) === false);
  expect('set gives the map', m.set(k, 'one') === m);
  expect('has after set', m.has(k) === true);
  expect('get after set', m.get(k) === 'one');
  m.set(k, 'two');
  expect('set again replaces', m.get(k) === 'two');
  expect('delete after set', m.delete(k) === true);
  expect('has after delete', m.has(k) === false);
  expect('get after delete', m.get(k) === undefined);
  expect('delete twice', m.delete(k) === false);
  m.set(k, 'three');
  expect('set after delete', m.has(k) && m.get(k) === 'three');
  m.set(k, undefined);
  expect('an undefined value is held', m.has(k) && m.get(k) === undefined);

  // two maps on one key
  const m2 = new WeakMap(), k2 = {};
  m.set(k2, 1);
  m2.set(k2, 2);
  expect('two maps, two values', m.get(k2) === 1 && m2.get(k2) === 2);
  m.delete(k2);
  expect('delete in one map only', !m.has(k2) && m2.get(k2) === 2);
  expect('another key is not held', !m.has({}) && !m2.has({}));

  // keys of every kind of object
  const frozen = Object.freeze({ f: 1 }), sealed = Object.seal({ s: 1 }), closed = Object.preventExtensions({ p: 1 });
  const fn = () => 1, typed = new Uint8Array(4), arr = [1, 2], date = new Date(0), inner = new Map(), weak = new WeakMap();
  for (const [name, key] of [['frozen', frozen], ['sealed', sealed], ['not extensible', closed], ['function', fn],
    ['typed array', typed], ['array', arr], ['date', date], ['map', inner], ['weak map', weak], ['class', class {}]]) {
    const w = new WeakMap();
    w.set(key, name);
    expect(`${name} key`, w.has(key) && w.get(key) === name && w.delete(key) && !w.has(key));
  }
  expect('a frozen key stays frozen', Object.isFrozen(frozen));

  // a key looks the same after it is used
  const plain = { x: 1, y: [2], [Symbol.for('s')]: 3 };
  const before = [Reflect.ownKeys(plain).map(String).join(','), JSON.stringify(plain), JSON.stringify({ ...plain }),
    Object.getOwnPropertyNames(plain).join(','), Object.getOwnPropertySymbols(plain).length];
  const w = new WeakMap();
  w.set(plain, 'v');
  const after = [Reflect.ownKeys(plain).map(String).join(','), JSON.stringify(plain), JSON.stringify({ ...plain }),
    Object.getOwnPropertyNames(plain).join(','), Object.getOwnPropertySymbols(plain).length];
  expect('the key looks the same', JSON.stringify(before) === JSON.stringify(after));
  w.delete(plain);
  expect('the key looks the same after delete', Reflect.ownKeys(plain).length === 3);
  expect('typed array length', (w.set(typed, 1), typed.length === 4 && Object.keys(typed).join() === '0,1,2,3'));

  // keys that are not objects
  for (const [name, key] of [['undefined', undefined], ['null', null], ['number', 1], ['string', 's'], ['boolean', true],
    ['bigint', 1n], ['registered symbol', Symbol.for('r')]]) {
    const v = new WeakMap();
    expect(`set with a ${name} key throws`, throwsType(() => v.set(key, 1)));
    expect(`has with a ${name} key`, v.has(key) === false);
    expect(`get with a ${name} key`, v.get(key) === undefined);
    expect(`delete with a ${name} key`, v.delete(key) === false);
  }

  // the constructor
  const a = {}, b = {};
  const fromArray = new WeakMap([[a, 1], [b, 2]]);
  expect('entries from an array', fromArray.get(a) === 1 && fromArray.get(b) === 2);
  const fromMap = new WeakMap(new Map([[a, 3]]));
  expect('entries from a Map', fromMap.get(a) === 3);
  expect('no entries: undefined', !new WeakMap(undefined).has(a));
  expect('no entries: null', !new WeakMap(null).has(a));
  expect('an entry with a bad key throws', throwsType(() => new WeakMap([[1, 1]])));
  expect('without new throws', throwsType(() => WeakMap()));

  // what the built-in looks like
  expect('name', WeakMap.name === 'WeakMap');
  expect('length', WeakMap.length === 0);
  expect('toString', Object.prototype.toString.call(new WeakMap()) === '[object WeakMap]');
  expect('instanceof', new WeakMap() instanceof WeakMap);
  expect('prototype has no enumerable keys', Object.keys(WeakMap.prototype).length === 0);
  expect('method lengths', WeakMap.prototype.get.length === 1 && WeakMap.prototype.has.length === 1
    && WeakMap.prototype.set.length === 2 && WeakMap.prototype.delete.length === 1);
  expect('a method on another object throws', throwsType(() => WeakMap.prototype.get.call({}, a)));
  expect('a method on a Map throws', throwsType(() => WeakMap.prototype.has.call(new Map(), a)));
  const g = Object.getOwnPropertyDescriptor(globalThis, 'WeakMap');
  expect('the global is writable, configurable, not enumerable', g.writable && g.configurable && !g.enumerable);
  return bad;
}
