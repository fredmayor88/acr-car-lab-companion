// Test module for polyfill.js: checks gives the cases that came out other than expected (none is good). The same file
// runs in Node, whose TextDecoder, TextEncoder, atob and btoa are the reference for what is expected here.

const codes = s => Array.from(s, c => c.codePointAt(0).toString(16));
const same = (a, b) => JSON.stringify(a) === JSON.stringify(b);

export function checks() {
  const out = [];
  const want = (label, got, expected) => { if (!same(got, expected)) out.push({ label, got, expected }); };
  const throwsName = f => { try { f(); return 'no throw'; } catch (e) { return e.name; } };
  const u8 = a => new Uint8Array(a);
  const dec = (bytes, label = 'utf-8', opts = {}) => new TextDecoder(label, opts).decode(u8(bytes));

  // UTF-8
  const text = 'héllo €𝄞 ñandú ü 日本';
  const bytes = new TextEncoder().encode(text);
  want('utf-8 round trip', new TextDecoder().decode(bytes), text);
  want('utf-8 encode bytes', Array.from(new TextEncoder().encode('é€𝄞')), [0xc3, 0xa9, 0xe2, 0x82, 0xac, 0xf0, 0x9d, 0x84, 0x9e]);
  want('lone surrogate encodes as U+FFFD', Array.from(new TextEncoder().encode('a\ud800b')), [0x61, 0xef, 0xbf, 0xbd, 0x62]);
  want('encode nothing', new TextEncoder().encode().length, 0);
  want('encoder encoding', new TextEncoder().encoding, 'utf-8');
  want('decoder encoding', new TextDecoder().encoding, 'utf-8');
  want('label case and spaces', new TextDecoder(' UTF8 ').encoding, 'utf-8');
  want('fatal flag', [new TextDecoder().fatal, new TextDecoder('utf-8', { fatal: true }).fatal], [false, true]);
  want('BOM dropped', dec([0xef, 0xbb, 0xbf, 0x61]), 'a');
  want('BOM kept', dec([0xef, 0xbb, 0xbf, 0x61], 'utf-8', { ignoreBOM: true }), '﻿a');
  want('only the first BOM', dec([0xef, 0xbb, 0xbf, 0xef, 0xbb, 0xbf]), '﻿');
  want('bad byte', dec([0x61, 0xff, 0x62]), 'a�b');
  want('cut 4-byte sequence', codes(dec([0xf0, 0x90, 0x80])), ['fffd']);
  want('cut then ASCII', codes(dec([0xe2, 0x82, 0x61])), ['fffd', '61']);
  want('E0 80', codes(dec([0xe0, 0x80])), ['fffd', 'fffd']);
  want('surrogate in UTF-8', codes(dec([0xed, 0xa0, 0x80])), ['fffd', 'fffd', 'fffd']);
  want('overlong', codes(dec([0xc0, 0xaf])), ['fffd', 'fffd']);
  want('above U+10FFFF', codes(dec([0xf4, 0x90, 0x80, 0x80])), ['fffd', 'fffd', 'fffd', 'fffd']);
  want('lone continuation', codes(dec([0x80, 0xbf])), ['fffd', 'fffd']);
  want('fatal throws', throwsName(() => dec([0x61, 0xff], 'utf-8', { fatal: true })), 'TypeError');
  want('fatal on a cut end', throwsName(() => dec([0xe2, 0x82], 'utf-8', { fatal: true })), 'TypeError');
  want('fatal good text', dec(Array.from(bytes), 'utf-8', { fatal: true }), text);
  want('decode nothing', new TextDecoder().decode(), '');
  want('decode an ArrayBuffer', new TextDecoder().decode(u8([0x68, 0x69]).buffer), 'hi');
  const inside = u8([0x78, 0x68, 0x69, 0x78]);
  want('decode a view with an offset', new TextDecoder().decode(inside.subarray(1, 3)), 'hi');
  want('decode a DataView', new TextDecoder().decode(new DataView(inside.buffer, 1, 2)), 'hi');
  const long = 'abc€'.repeat(30000);
  want('long text', new TextDecoder().decode(new TextEncoder().encode(long)) === long, true);
  want('unknown label', throwsName(() => new TextDecoder('nonsense')), 'RangeError');
  want('not bytes', throwsName(() => new TextDecoder().decode('text')), 'TypeError');

  // UTF-16LE
  const le = s => { const a = []; for (let i = 0; i < s.length; i++) { const c = s.charCodeAt(i); a.push(c & 255, c >> 8); } return a; };
  want('utf-16le', dec(le('aé𝄞日'), 'utf-16le'), 'aé𝄞日');
  want('utf-16le encoding', new TextDecoder('utf-16le').encoding, 'utf-16le');
  want('utf-16 label', new TextDecoder('utf-16').encoding, 'utf-16le');
  want('utf-16le BOM dropped', dec([0xff, 0xfe, 0x61, 0x00], 'utf-16le'), 'a');
  want('utf-16le BOM kept', dec([0xff, 0xfe, 0x61, 0x00], 'utf-16le', { ignoreBOM: true }), '﻿a');
  want('utf-16le lone high surrogate', codes(dec([0x00, 0xd8, 0x61, 0x00], 'utf-16le')), ['fffd', '61']);
  want('utf-16le lone low surrogate', codes(dec([0x00, 0xdc], 'utf-16le')), ['fffd']);
  want('utf-16le odd byte', codes(dec([0x61, 0x00, 0x62], 'utf-16le')), ['61', 'fffd']);
  want('utf-16le fatal', throwsName(() => dec([0x00, 0xd8], 'utf-16le', { fatal: true })), 'TypeError');

  // atob and btoa
  want('btoa', btoa('\x00\xff hi'), 'AP8gaGk=');
  want('atob', atob('AP8gaGk='), '\x00\xff hi');
  want('atob without padding', atob('AP8'), '\x00\xff');
  want('atob with spaces', atob(' AP 8=\n'), '\x00\xff');
  want('atob empty', atob(''), '');
  want('atob bad length', throwsName(() => atob('A')), 'InvalidCharacterError');
  want('atob bad letter', throwsName(() => atob('A*==')), 'InvalidCharacterError');
  want('btoa above 255', throwsName(() => btoa('€')), 'InvalidCharacterError');

  // console says nothing and returns nothing
  want('console', [console.log('x'), console.warn('x'), console.error('x'), console.info('x'), console.debug('x')],
    [undefined, undefined, undefined, undefined, undefined]);
  return out;
}
