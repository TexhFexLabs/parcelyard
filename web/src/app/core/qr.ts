/**
 * QR codes, made right here so that no link leaves the browser. Bytes only, error correction M, versions 1 to 12: that is
 * enough for 287 characters. Follows ISO/IEC 18004.
 */

// Per version: blocks of the first kind, data bytes in each, blocks of the second kind (one byte longer), check bytes.
const BLOCKS = [[1, 16, 0, 10], [1, 28, 0, 16], [1, 44, 0, 26], [2, 32, 0, 18], [2, 43, 0, 24], [4, 27, 0, 16], [4, 31, 0, 18], [2, 38, 2, 22], [3, 36, 2, 22], [4, 43, 1, 26], [1, 50, 4, 30], [6, 36, 2, 22]];
const ALIGN = [[], [6, 18], [6, 22], [6, 26], [6, 30], [6, 34], [6, 22, 38], [6, 24, 42], [6, 26, 46], [6, 28, 50], [6, 30, 54], [6, 32, 58]];

const EXP = new Uint8Array(512);
const LOG = new Uint8Array(256);
for (let i = 0, x = 1; i < 255; i++) {
  EXP[i] = EXP[i + 255] = x;
  LOG[x] = i;
  x = (x << 1) ^ (x & 128 ? 0x11d : 0);
}
const times = (a: number, b: number) => (a && b ? EXP[LOG[a] + LOG[b]] : 0);

function checkBytes(data: number[], count: number): number[] {
  let poly = [1];
  for (let i = 0; i < count; i++) {
    const next = new Array<number>(poly.length + 1).fill(0);
    poly.forEach((c, j) => {
      next[j] ^= c;
      next[j + 1] ^= times(c, EXP[i]);
    });
    poly = next;
  }
  const rest = [...data, ...new Array<number>(count).fill(0)];
  for (let i = 0; i < data.length; i++) {
    const f = rest[i];
    if (f) poly.forEach((c, j) => (rest[i + j] ^= times(c, f)));
  }
  return rest.slice(data.length);
}

function codewords(bytes: Uint8Array): { version: number; words: number[] } {
  const room = ([n1, size, n2]: number[]) => n1 * size + n2 * (size + 1);
  const at = BLOCKS.findIndex((b, i) => bytes.length + (i >= 9 ? 3 : 2) <= room(b));
  if (at < 0) throw new Error('too long for a QR code');
  const [n1, size, n2, checks] = BLOCKS[at];
  const bits: number[] = [];
  const put = (value: number, length: number) => {
    for (let i = length - 1; i >= 0; i--) bits.push((value >> i) & 1);
  };
  put(4, 4);
  put(bytes.length, at >= 9 ? 16 : 8);
  bytes.forEach((b) => put(b, 8));
  const all = room(BLOCKS[at]);
  put(0, Math.min(4, all * 8 - bits.length));
  while (bits.length % 8) bits.push(0);
  const data = Array.from({ length: bits.length / 8 }, (_, i) => parseInt(bits.slice(i * 8, i * 8 + 8).join(''), 2));
  for (let pad = 0xec; data.length < all; pad ^= 0xec ^ 0x11) data.push(pad);
  const parts: number[][] = [];
  for (let i = 0, from = 0; i < n1 + n2; i++) {
    const length = size + (i >= n1 ? 1 : 0);
    parts.push(data.slice(from, (from += length)));
  }
  const sums = parts.map((p) => checkBytes(p, checks));
  const words: number[] = [];
  for (let i = 0; i <= size; i++) for (const p of parts) if (i < p.length) words.push(p[i]);
  for (let i = 0; i < checks; i++) for (const s of sums) words.push(s[i]);
  return { version: at + 1, words };
}

const MASKS: ((r: number, c: number) => boolean)[] = [
  (r, c) => (r + c) % 2 === 0,
  (r) => r % 2 === 0,
  (_, c) => c % 3 === 0,
  (r, c) => (r + c) % 3 === 0,
  (r, c) => (Math.floor(r / 2) + Math.floor(c / 3)) % 2 === 0,
  (r, c) => ((r * c) % 2) + ((r * c) % 3) === 0,
  (r, c) => (((r * c) % 2) + ((r * c) % 3)) % 2 === 0,
  (r, c) => (((r + c) % 2) + ((r * c) % 3)) % 2 === 0,
];

function penalty(m: boolean[][]): number {
  const n = m.length;
  let sum = 0;
  let dark = 0;
  for (const turned of [false, true]) {
    const at = (a: number, b: number) => (turned ? m[b][a] : m[a][b]);
    for (let a = 0; a < n; a++) {
      let run = 0;
      let line = '';
      for (let b = 0; b < n; b++) {
        run = b && at(a, b) === at(a, b - 1) ? run + 1 : 1;
        if (run === 5) sum += 3;
        else if (run > 5) sum++;
        line += at(a, b) ? '1' : '0';
      }
      for (let i = 0; i + 11 <= n; i++) if (['10111010000', '00001011101'].includes(line.slice(i, i + 11))) sum += 40;
    }
  }
  for (let r = 0; r < n; r++)
    for (let c = 0; c < n; c++) {
      if (m[r][c]) dark++;
      if (r && c && m[r][c] === m[r - 1][c] && m[r][c] === m[r][c - 1] && m[r][c] === m[r - 1][c - 1]) sum += 3;
    }
  return sum + Math.floor(Math.abs((dark * 100) / (n * n) - 50) / 5) * 10;
}

const remainder = (value: number, poly: number, bits: number) => {
  let rest = value << bits;
  for (let i = 31 - Math.clz32(rest); i >= bits; i--) if ((rest >> i) & 1) rest ^= poly << (i - bits);
  return rest;
};

/** The squares of the code, true for dark, without the quiet zone around it. */
export function qrCode(text: string): boolean[][] {
  const { version, words } = codewords(new TextEncoder().encode(text));
  const n = version * 4 + 17;
  const base: (boolean | null)[][] = Array.from({ length: n }, () => new Array<boolean | null>(n).fill(null));
  for (const [r0, c0] of [[0, 0], [0, n - 7], [n - 7, 0]])
    for (let r = -1; r <= 7; r++)
      for (let c = -1; c <= 7; c++) {
        if (base[r0 + r]?.[c0 + c] === undefined) continue;
        const ring = Math.max(Math.abs(r - 3), Math.abs(c - 3));
        base[r0 + r][c0 + c] = ring !== 2 && ring !== 4;
      }
  for (let i = 8; i < n - 8; i++) base[6][i] = base[i][6] = i % 2 === 0;
  for (const r of ALIGN[version - 1])
    for (const c of ALIGN[version - 1]) {
      if ((r === 6 && (c === 6 || c === n - 7)) || (r === n - 7 && c === 6)) continue;
      for (let a = -2; a <= 2; a++) for (let b = -2; b <= 2; b++) base[r + a][c + b] = Math.max(Math.abs(a), Math.abs(b)) !== 1;
    }
  if (version >= 7) {
    const info = (version << 12) | remainder(version, 0x1f25, 12);
    for (let i = 0; i < 18; i++) base[Math.floor(i / 3)][n - 11 + (i % 3)] = base[n - 11 + (i % 3)][Math.floor(i / 3)] = !!((info >> i) & 1);
  }
  const format = (m: (boolean | null)[][], mask: number) => {
    const info = ((mask << 10) | remainder(mask, 0x537, 10)) ^ 0x5412; // level M has the bits 00
    for (let i = 0; i < 15; i++) {
      const bit = !!((info >> i) & 1);
      if (i < 6) m[i][8] = bit;
      else if (i < 8) m[i + 1][8] = bit;
      else m[n - 15 + i][8] = bit;
      if (i < 8) m[8][n - 1 - i] = bit;
      else if (i === 8) m[8][7] = bit;
      else m[8][14 - i] = bit;
    }
    m[n - 8][8] = true;
  };
  format(base, 0); // reserves the place
  const free = base.map((row) => row.map((x) => x === null));
  let best: { m: boolean[][]; p: number } | undefined;
  for (let mask = 0; mask < 8; mask++) {
    const m = base.map((row) => [...row]);
    let bit = 0;
    for (let right = n - 1; right > 0; right -= 2) {
      if (right === 6) right--;
      const up = ((right + 1) & 2) === 0;
      for (let i = 0; i < n; i++)
        for (const c of [right, right - 1]) {
          const r = up ? n - 1 - i : i;
          if (!free[r][c]) continue;
          const dark = bit < words.length * 8 && !!((words[bit >> 3] >> (7 - (bit & 7))) & 1);
          m[r][c] = dark !== MASKS[mask](r, c);
          bit++;
        }
    }
    format(m, mask);
    const done = m as boolean[][];
    const p = penalty(done);
    if (!best || p < best.p) best = { m: done, p };
  }
  return best!.m;
}

/** One path for all dark squares, with the quiet zone of four squares that readers need. */
export function qrPath(text: string): { path: string; size: number } {
  const m = qrCode(text);
  let path = '';
  m.forEach((row, r) => {
    for (let c = 0; c < row.length; c++) {
      let length = 0;
      while (row[c + length]) length++;
      if (length) path += `M${c + 4} ${r + 4}h${length}v1h-${length}z`;
      c += length;
    }
  });
  return { path, size: m.length + 8 };
}
