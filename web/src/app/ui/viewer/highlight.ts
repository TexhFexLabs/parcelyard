/** Kinds of words that get a tone of their own. */
export type Tone = 'key' | 'text' | 'number' | 'note' | 'plus' | 'minus';
export interface Mark {
  tone: Tone;
  from: number;
  to: number;
}

interface Language {
  /** Starts of notes up to the end of the line. */
  line?: string[];
  /** Start and end of notes over several lines. */
  block?: [string, string][];
  /** Quotes that end on the same line. */
  quotes?: string;
  /** Quotes that may go over several lines. */
  long?: string[];
  words?: Set<string>;
  /** SQL and batch files do not care about capitals. */
  loose?: boolean;
}

const words = (s: string) => new Set(s.split(/\s+/));
const C = { line: ['//'], block: [['/*', '*/']] as [string, string][], quotes: `"'` };
const common = 'if else for while do switch case default break continue return new try catch finally throw class interface enum extends implements public private protected static final void int long short byte char float double boolean bool true false null this super import package';

const SCRIPT: Language = { ...C, long: ['`'], words: words(`${common} const let var function async await export from of in typeof instanceof undefined readonly type as is keyof yield delete declare namespace abstract get set`) };
const GO: Language = { ...C, long: ['`'], words: words('break case chan const continue default defer else fallthrough for func go goto if import interface map package range return select struct switch type var nil true false iota string int int64 int32 uint uint8 uint64 byte rune bool error any float64') };
const RUST: Language = { ...C, quotes: '"', words: words('as async await break const continue crate dyn else enum extern false fn for if impl in let loop match mod move mut pub ref return self Self static struct super trait true type unsafe use where while') };
const CLIKE: Language = { ...C, words: words(`${common} struct union typedef const unsigned signed sizeof goto include define ifdef endif auto namespace using template typename virtual override operator delete nullptr string var val fun func let guard when object companion data sealed suspend lateinit internal open where in is as out ref params foreach echo function use trait abstract nil self init deinit protocol extension weak`) };
const PYTHON: Language = { line: ['#'], quotes: `"'`, long: ['"""', "'''"], words: words('and as assert async await break class continue def del elif else except False finally for from global if import in is lambda None nonlocal not or pass raise return True try while with yield match case self') };
const RUBY: Language = { line: ['#'], quotes: `"'`, words: words('alias and begin break case class def do else elsif end ensure false for if in module next nil not or redo rescue retry return self super then true undef unless until when while yield require attr_reader attr_accessor') };
const SHELL: Language = { line: ['#'], quotes: `"'`, words: words('if then else elif fi for while until do done case esac in function return exit local export set unset readonly echo cd source trap shift param foreach begin process end') };
const CONFIG: Language = { line: ['#', ';'], quotes: `"'`, words: words('true false null yes no on off') };
const SQL: Language = { line: ['--'], block: C.block, quotes: `'"`, loose: true, words: words('select from where and or not null is in as on join left right inner outer full cross group by order having limit offset insert into values update set delete create table index view trigger drop alter add column primary key foreign references unique default check constraint union all distinct case when then else end exists between like begin commit rollback with recursive returning integer text real blob varchar') };
const CSS: Language = { ...C, words: words('important inherit initial unset none auto') };
const MARKUP: Language = { block: [['<!--', '-->']], quotes: `"'` };

const LANGUAGES: Record<string, Language> = {
  js: SCRIPT, mjs: SCRIPT, ts: SCRIPT, tsx: SCRIPT, jsx: SCRIPT, go: GO, rs: RUST, py: PYTHON, rb: RUBY,
  php: CLIKE, java: CLIKE, kt: CLIKE, swift: CLIKE, c: CLIKE, h: CLIKE, cpp: CLIKE, hpp: CLIKE, cc: CLIKE, cs: CLIKE, gradle: CLIKE,
  sh: SHELL, bash: SHELL, zsh: SHELL, ps1: SHELL, env: SHELL, yaml: CONFIG, yml: CONFIG, toml: CONFIG, ini: CONFIG, cfg: CONFIG, conf: CONFIG, properties: CONFIG,
  json: { quotes: '"', words: words('true false null') }, sql: SQL, css: CSS, scss: CSS, xml: MARKUP, html: MARKUP, htm: MARKUP, svg: MARKUP,
  tex: { line: ['%'] }, bat: { line: ['REM ', 'rem ', '::'], quotes: '"', loose: true, words: words('echo set if else goto call exit for in do not exist') },
};
const ALIAS: Record<string, string> = { javascript: 'js', typescript: 'ts', golang: 'go', python: 'py', ruby: 'rb', rust: 'rs', kotlin: 'kt', shell: 'sh', console: 'sh', powershell: 'ps1', csharp: 'cs', 'c++': 'cpp', markup: 'html', yml: 'yaml', patch: 'diff' };

export const languageOf = (name: string): string => {
  const end = /([^.]*)$/.exec(name.toLowerCase())![1];
  return ALIAS[end] ?? end;
};

/** Finds what to colour. It goes through the text once and never looks back, so odd files cannot make it slow. */
export function highlight(text: string, language: string): Mark[] {
  if (language === 'diff') return diff(text);
  const l = LANGUAGES[language];
  if (!l) return [];
  const out: Mark[] = [];
  const add = (tone: Tone, from: number, to: number) => out.push({ tone, from, to });
  const word = /[\p{L}_$][\p{L}\p{N}_$]*/uy;
  const number = /\d[\w.]*/y;
  const lineEnd = (i: number) => {
    const n = text.indexOf('\n', i);
    return n < 0 ? text.length : n;
  };
  let i = 0;
  next: while (i < text.length) {
    const c = text[i];
    if (c === ' ' || c === '\n' || c === '\t') {
      i++;
      continue;
    }
    for (const [open, close] of l.block ?? []) {
      if (!text.startsWith(open, i)) continue;
      const end = text.indexOf(close, i + open.length);
      const to = end < 0 ? text.length : end + close.length;
      add('note', i, to);
      i = to;
      continue next;
    }
    for (const open of l.line ?? []) {
      // A # or ; inside a word is no note, as in colours and addresses.
      if (!text.startsWith(open, i) || (open.length === 1 && i > 0 && !/\s/.test(text[i - 1]))) continue;
      const to = lineEnd(i);
      add('note', i, to);
      i = to;
      continue next;
    }
    for (const q of l.long ?? []) {
      if (!text.startsWith(q, i)) continue;
      let end = text.indexOf(q, i + q.length);
      while (end > 0 && text[end - 1] === '\\') end = text.indexOf(q, end + 1);
      const to = end < 0 ? text.length : end + q.length;
      add('text', i, to);
      i = to;
      continue next;
    }
    if (l.quotes?.includes(c)) {
      let j = i + 1;
      while (j < text.length && text[j] !== c && text[j] !== '\n') j += text[j] === '\\' ? 2 : 1;
      const to = Math.min(text.length, text[j] === c ? j + 1 : j);
      // In JSON the names in front of a colon are something else than the values.
      add(language === 'json' && /^\s{0,8}:/.test(text.slice(to, to + 9)) ? 'key' : 'text', i, to);
      i = to;
      continue;
    }
    if (l === MARKUP && c === '<') {
      const tag = /<[/!?]?[\w:-]*/y;
      tag.lastIndex = i;
      const to = i + tag.exec(text)![0].length;
      add('key', i, to);
      i = to;
      continue;
    }
    number.lastIndex = i;
    const n = number.exec(text);
    if (n) {
      add('number', i, i + n[0].length);
      i += n[0].length;
      continue;
    }
    word.lastIndex = i;
    const w = word.exec(text);
    if (w) {
      const end = i + w[0].length;
      if (l.words?.has(l.loose ? w[0].toLowerCase() : w[0])) add('key', i, end);
      else if (l === CONFIG && /^[ \t]{0,20}(:(\s|$)|=)/.test(text.slice(end, end + 21))) add('key', i, end);
      i = end;
      continue;
    }
    i++;
  }
  return out;
}

function diff(text: string): Mark[] {
  const out: Mark[] = [];
  for (let i = 0; i < text.length; ) {
    let to = text.indexOf('\n', i);
    if (to < 0) to = text.length;
    const c = text[i];
    if (to > i && '+-@'.includes(c)) out.push({ tone: c === '+' ? 'plus' : c === '-' ? 'minus' : 'note', from: i, to });
    i = to + 1;
  }
  return out;
}
