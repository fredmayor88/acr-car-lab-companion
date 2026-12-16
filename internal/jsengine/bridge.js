// The JavaScript half of internal/jsengine: runs once as a global script after polyfill.js. It takes the three Go
// functions the engine registered (and removes their global names), and leaves two globals: `host`, where Engine.Host
// puts the host functions, and `__jsengine`, which only the engine calls.
//
// Values from Go arrive as slots (bytes.go): slot(id) gives 'j' + JSON, 't' + text or 'b' + a length of bytes, whose
// pieces come as base64 from piece(id, at). Results go back as text: 'r' + JSON, 'e' + an error as JSON, or 'p' while a
// promise has not settled.
(() => {
  const g = globalThis;
  const slot = g.__jsengine_slot, piece = g.__jsengine_piece, hostCall = g.__jsengine_host;
  delete g.__jsengine_slot;
  delete g.__jsengine_piece;
  delete g.__jsengine_host;

  const take = id => {
    const head = slot(id), kind = head[0];
    if (kind === 'j') return JSON.parse(head.slice(1));
    if (kind === 't') return head.slice(1);
    const n = Number(head.slice(1)), u8 = new Uint8Array(n);
    for (let at = 0; at < n;) {
      const { written } = u8.subarray(at).setFromBase64(piece(id, at));
      if (!written) throw new Error('jsengine: a piece of bytes was empty');
      at += written;
    }
    return u8;
  };

  const text = (v, fallback) => {
    try { return v == null ? fallback : String(v); } catch { return fallback; }
  };
  const errorOf = e => (e !== null && typeof e === 'object'
    ? { name: text(e.name, 'Error'), message: text(e.message, ''), code: text(e.code, ''), stack: text(e.stack, '') }
    : { name: 'Error', message: text(e, ''), code: '', stack: '' });
  const fail = e => 'e' + JSON.stringify(errorOf(e));
  const ok = v => {
    try {
      const s = JSON.stringify(v);
      return 'r' + (s === undefined ? 'null' : s);
    } catch (e) {
      return fail(e);
    }
  };
  const thenable = v => v !== null && (typeof v === 'object' || typeof v === 'function') && typeof v.then === 'function';

  const modules = new Map(), loading = new Map(), results = new Map();

  Object.defineProperty(g, 'host', { value: {}, enumerable: false });

  Object.defineProperty(g, '__jsengine', {
    enumerable: false,
    value: Object.freeze({
      // starts importing `spec`; loaded(name) says when it is done
      load(name, spec) {
        const state = { done: false, error: null };
        loading.set(name, state);
        import(spec).then(m => { modules.set(name, m); state.done = true; },
          e => { state.error = e; state.done = true; });
      },
      loaded(name) {
        const state = loading.get(name);
        if (!state) return fail(new Error(`jsengine: nothing is loading as ${name}`));
        if (!state.done) return 'p';
        loading.delete(name);
        return state.error ? fail(state.error) : 'rnull';
      },
      // calls the export fn of the module loaded as name with the slots first .. first + n - 1 as arguments
      call(id, name, fn, first, n) {
        const m = modules.get(name);
        if (!m) return fail(new Error(`jsengine: no module is loaded as ${name}`));
        const f = m[fn];
        if (typeof f !== 'function') return fail(new Error(`jsengine: the module loaded as ${name} has no function ${fn}`));
        let r;
        try {
          const args = [];
          for (let i = 0; i < n; i++) args.push(take(first + i));
          r = f(...args);
        } catch (e) {
          return fail(e);
        }
        if (!thenable(r)) return ok(r);
        Promise.resolve(r).then(v => results.set(id, ok(v)), e => results.set(id, fail(e)));
        return 'p';
      },
      result(id) {
        if (!results.has(id)) return 'p';
        const r = results.get(id);
        results.delete(id);
        return r;
      },
      forget(id) {
        results.delete(id);
      },
      // host[name](...args): the arguments go to Go as one JSON array
      defineHost(name) {
        g.host[name] = (...args) => {
          const r = hostCall(name, JSON.stringify(args.map(a => (a === undefined ? null : a))));
          if (r[0] === 'e') {
            const { name: errorName, message, code } = JSON.parse(r.slice(1));
            const e = new Error(message);
            e.name = errorName;
            if (code !== '') e.code = code;
            throw e;
          }
          return take(Number(r.slice(1)));
        };
      },
    }),
  });
})();
