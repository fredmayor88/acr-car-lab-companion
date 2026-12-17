// What the site's modules use and the engine (QuickJS 2026-06-04) lacks: TextDecoder (utf-8 and utf-16le, with fatal
// and ignoreBOM, as the WHATWG Encoding standard decodes them), TextEncoder, atob, btoa, and a console that says nothing
// (in the app's MCP mode standard output carries only the protocol). Each of these is added only where the engine has
// none. One replaces the engine's own: WeakMap (at the end of this file), as the engine's keeps memory it should free.
// Runs once as a global script before any module. testdata/js/text.js checks it against Node, and
// testdata/js/weakmap.js checks the WeakMap against the language's.
(() => {
  const g = globalThis;
  const define = (name, value) => {
    if (typeof g[name] === 'undefined') Object.defineProperty(g, name, { value, writable: true, configurable: true });
  };

  // a run of UTF-16 code units as text, in chunks so that apply never gets too many arguments
  const unitsText = (units, n) => {
    let s = '';
    for (let i = 0; i < n; i += 8192) s += String.fromCharCode.apply(null, units.subarray(i, Math.min(n, i + 8192)));
    return s;
  };

  const bytesOf = input => {
    if (input === undefined) return new Uint8Array(0);
    if (input instanceof ArrayBuffer) return new Uint8Array(input);
    if (ArrayBuffer.isView(input)) return new Uint8Array(input.buffer, input.byteOffset, input.byteLength);
    throw new TypeError('TextDecoder.decode: the input is not an ArrayBuffer or a view of one');
  };

  const LABELS = {
    'utf-8': 'utf-8', utf8: 'utf-8', 'unicode-1-1-utf-8': 'utf-8', 'unicode11utf8': 'utf-8', 'unicode20utf8': 'utf-8',
    'x-unicode20utf8': 'utf-8',
    'utf-16le': 'utf-16le', 'utf-16': 'utf-16le', 'ucs-2': 'utf-16le', 'unicode': 'utf-16le', 'csunicode': 'utf-16le',
    'iso-10646-ucs-2': 'utf-16le', 'unicodefeff': 'utf-16le',
  };

  // UTF-8 as the Encoding standard decodes it: each maximal bad subpart is one U+FFFD, or an error when fatal
  function utf8(u8, fatal, ignoreBOM) {
    const n = u8.length, units = new Uint16Array(n + 1);
    let i = 0, o = 0;
    if (!ignoreBOM && n >= 3 && u8[0] === 0xef && u8[1] === 0xbb && u8[2] === 0xbf) i = 3;
    const bad = () => {
      if (fatal) throw new TypeError('The encoded data was not valid for encoding utf-8');
      units[o++] = 0xfffd;
    };
    let need = 0, seen = 0, cp = 0, lower = 0x80, upper = 0xbf;
    while (i < n) {
      const b = u8[i];
      if (need === 0) {
        i++;
        if (b < 0x80) units[o++] = b;
        else if (b >= 0xc2 && b <= 0xdf) { need = 1; cp = b & 0x1f; }
        else if (b >= 0xe0 && b <= 0xef) {
          if (b === 0xe0) lower = 0xa0;
          if (b === 0xed) upper = 0x9f;
          need = 2; cp = b & 0xf;
        } else if (b >= 0xf0 && b <= 0xf4) {
          if (b === 0xf0) lower = 0x90;
          if (b === 0xf4) upper = 0x8f;
          need = 3; cp = b & 0x7;
        } else bad();
        continue;
      }
      if (b < lower || b > upper) {
        // the byte is read again as the start of what follows
        need = seen = cp = 0; lower = 0x80; upper = 0xbf;
        bad();
        continue;
      }
      i++;
      lower = 0x80; upper = 0xbf;
      cp = (cp << 6) | (b & 0x3f);
      if (++seen === need) {
        if (cp > 0xffff) { cp -= 0x10000; units[o++] = 0xd800 | (cp >> 10); units[o++] = 0xdc00 | (cp & 0x3ff); }
        else units[o++] = cp;
        need = seen = cp = 0;
      }
    }
    if (need !== 0) bad();
    return unitsText(units, o);
  }

  function utf16le(u8, fatal, ignoreBOM) {
    const n = u8.length, units = new Uint16Array((n >> 1) + 1);
    let i = 0, o = 0;
    if (!ignoreBOM && n >= 2 && u8[0] === 0xff && u8[1] === 0xfe) i = 2;
    const bad = () => {
      if (fatal) throw new TypeError('The encoded data was not valid for encoding utf-16le');
      units[o++] = 0xfffd;
    };
    while (i + 1 < n) {
      const c = u8[i] | (u8[i + 1] << 8);
      i += 2;
      if (c >= 0xd800 && c <= 0xdbff) {
        const d = i + 1 < n ? u8[i] | (u8[i + 1] << 8) : -1;
        if (d >= 0xdc00 && d <= 0xdfff) { units[o++] = c; units[o++] = d; i += 2; } else bad();
      } else if (c >= 0xdc00 && c <= 0xdfff) bad();
      else units[o++] = c;
    }
    if (i < n) bad();
    return unitsText(units, o);
  }

  class TextDecoder {
    #encoding; #fatal; #ignoreBOM;
    constructor(label = 'utf-8', options = {}) {
      const encoding = LABELS[String(label).trim().toLowerCase()];
      if (!encoding) throw new RangeError(`TextDecoder: the encoding ${label} is not supported`);
      this.#encoding = encoding;
      this.#fatal = !!options?.fatal;
      this.#ignoreBOM = !!options?.ignoreBOM;
    }
    get encoding() { return this.#encoding; }
    get fatal() { return this.#fatal; }
    get ignoreBOM() { return this.#ignoreBOM; }
    decode(input, options) {
      if (options?.stream) throw new TypeError('TextDecoder: streaming is not supported here');
      const u8 = bytesOf(input);
      return (this.#encoding === 'utf-8' ? utf8 : utf16le)(u8, this.#fatal, this.#ignoreBOM);
    }
  }

  class TextEncoder {
    get encoding() { return 'utf-8'; }
    encode(input = '') {
      const s = String(input), n = s.length, out = new Uint8Array(3 * n);
      let o = 0;
      for (let i = 0; i < n; i++) {
        let c = s.charCodeAt(i);
        if (c < 0x80) { out[o++] = c; continue; }
        if (c < 0x800) { out[o++] = 0xc0 | (c >> 6); out[o++] = 0x80 | (c & 0x3f); continue; }
        if (c >= 0xd800 && c <= 0xdfff) {
          const d = c <= 0xdbff && i + 1 < n ? s.charCodeAt(i + 1) : 0;
          if (d >= 0xdc00 && d <= 0xdfff) {
            i++;
            c = 0x10000 + ((c - 0xd800) << 10) + (d - 0xdc00);
            out[o++] = 0xf0 | (c >> 18); out[o++] = 0x80 | ((c >> 12) & 0x3f);
            out[o++] = 0x80 | ((c >> 6) & 0x3f); out[o++] = 0x80 | (c & 0x3f);
            continue;
          }
          c = 0xfffd; // a lone surrogate
        }
        out[o++] = 0xe0 | (c >> 12); out[o++] = 0x80 | ((c >> 6) & 0x3f); out[o++] = 0x80 | (c & 0x3f);
      }
      return out.slice(0, o);
    }
  }

  const invalidCharacter = message => Object.assign(new Error(message), { name: 'InvalidCharacterError' });

  // forgiving-base64 decode (HTML): spaces dropped, padding optional, any other letter refused
  function atob(data) {
    const s = String(data).replace(/[\t\n\f\r ]/g, '');
    if (!/^[A-Za-z0-9+/]*={0,2}$/.test(s)) throw invalidCharacter('atob: the text is not base64');
    const body = s.length % 4 === 0 ? s.replace(/={1,2}$/, '') : s;
    if (body.length % 4 === 1 || body.includes('=')) throw invalidCharacter('atob: the text is not base64');
    const u8 = Uint8Array.fromBase64(body, { lastChunkHandling: 'loose' });
    return unitsText(new Uint16Array(u8), u8.length);
  }

  function btoa(data) {
    const s = String(data), u8 = new Uint8Array(s.length);
    for (let i = 0; i < s.length; i++) {
      const c = s.charCodeAt(i);
      if (c > 0xff) throw invalidCharacter('btoa: a character is above U+00FF');
      u8[i] = c;
    }
    return u8.toBase64();
  }

  const quiet = () => undefined;

  define('TextDecoder', TextDecoder);
  define('TextEncoder', TextEncoder);
  define('atob', atob);
  define('btoa', btoa);
  define('console', { log: quiet, info: quiet, warn: quiet, error: quiet, debug: quiet, trace: quiet });
})();

// WeakMap, in place of the engine's own. The engine's holds each value strongly as long as the map lives, so a value
// that refers back to its key (directly or through a closure) keeps the key and itself for ever. The site's caches are
// module-level WeakMaps of that kind (run columns or an axle -> what was worked out from them), so every run asked about
// stayed in memory. Here each map has a class of its own, and the value is kept on the key in that class's private
// field: the value lives with the key, and the engine's garbage collector frees the two together. A private field can
// be put on any object, a frozen one too, and Reflect.ownKeys, spread and JSON of the key do not show it. Unlike the
// language's, a value stays on its key when the map is dropped and the key lives on: the site's maps live as long as
// the engine. Keys are objects and functions only (the language also takes symbols that are not registered).
(() => {
  const canBeKey = k => (typeof k === 'object' && k !== null) || typeof k === 'function';
  // its constructor gives back the object handed to it, so a class extending it puts its private fields on that object
  class Stamp { constructor(o) { return o; } }
  class WeakMap {
    #slot;
    constructor(entries = undefined) {
      class Slot extends Stamp {
        #held = true;
        #value;
        static has(k) { return canBeKey(k) && #held in k && k.#held; }
        static get(k) { return Slot.has(k) ? k.#value : undefined; }
        static set(k, v) {
          if (!(#held in k)) new Slot(k);
          k.#held = true;
          k.#value = v;
        }
        static delete(k) {
          if (!Slot.has(k)) return false;
          k.#held = false;
          k.#value = undefined;
          return true;
        }
      }
      this.#slot = Slot;
      if (entries === undefined || entries === null) return;
      const add = this.set;
      if (typeof add !== 'function') throw new TypeError('WeakMap: set is not a function');
      for (const entry of entries) {
        if (!canBeKey(entry)) throw new TypeError('WeakMap: an entry is not an object');
        add.call(this, entry[0], entry[1]);
      }
    }
    has(k) { return this.#slot.has(k); }
    get(k) { return this.#slot.get(k); }
    set(k, v) {
      if (!canBeKey(k)) throw new TypeError('WeakMap: the key is not an object');
      this.#slot.set(k, v);
      return this;
    }
    delete(k) { return this.#slot.delete(k); }
  }
  Object.defineProperty(WeakMap.prototype, Symbol.toStringTag, { value: 'WeakMap', configurable: true });
  Object.defineProperty(globalThis, 'WeakMap', { value: WeakMap, writable: true, configurable: true });
})();
