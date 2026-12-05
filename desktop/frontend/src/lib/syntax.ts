import hljs from 'highlight.js';

const MAX_HIGHLIGHT_CHARS = 180_000;

export interface LangInfo {
  id: string;
  label: string;
}

const EXT_MAP: Record<string, LangInfo> = {
  go: { id: 'go', label: 'Go' },
  ts: { id: 'typescript', label: 'TypeScript' },
  tsx: { id: 'typescript', label: 'TSX' },
  js: { id: 'javascript', label: 'JavaScript' },
  jsx: { id: 'javascript', label: 'JSX' },
  mjs: { id: 'javascript', label: 'JavaScript' },
  cjs: { id: 'javascript', label: 'JavaScript' },
  json: { id: 'json', label: 'JSON' },
  yml: { id: 'yaml', label: 'YAML' },
  yaml: { id: 'yaml', label: 'YAML' },
  toml: { id: 'ini', label: 'TOML' },
  ini: { id: 'ini', label: 'INI' },
  css: { id: 'css', label: 'CSS' },
  scss: { id: 'scss', label: 'SCSS' },
  html: { id: 'xml', label: 'HTML' },
  xml: { id: 'xml', label: 'XML' },
  svg: { id: 'xml', label: 'SVG' },
  sh: { id: 'bash', label: 'Shell' },
  bash: { id: 'bash', label: 'Bash' },
  zsh: { id: 'bash', label: 'Zsh' },
  py: { id: 'python', label: 'Python' },
  rs: { id: 'rust', label: 'Rust' },
  md: { id: 'markdown', label: 'Markdown' },
  sql: { id: 'sql', label: 'SQL' },
  c: { id: 'c', label: 'C' },
  h: { id: 'c', label: 'C Header' },
  cpp: { id: 'cpp', label: 'C++' },
  java: { id: 'java', label: 'Java' },
  rb: { id: 'ruby', label: 'Ruby' },
};

export function detectLanguage(filePath: string): LangInfo | null {
  const base = (filePath.split('/').pop() || '').toLowerCase();
  if (base === 'makefile' || base.endsWith('.mk')) return { id: 'makefile', label: 'Makefile' };
  if (base === 'dockerfile' || base.startsWith('dockerfile.')) {
    return { id: 'dockerfile', label: 'Dockerfile' };
  }
  if (base === 'go.mod' || base === 'go.sum') return { id: 'ini', label: 'Go Mod' };
  if (base === '.gitignore' || base === '.env' || base.endsWith('.env')) {
    return { id: 'bash', label: 'Config' };
  }
  const dot = base.lastIndexOf('.');
  if (dot < 0) return null;
  const ext = base.slice(dot + 1);
  return EXT_MAP[ext] ?? null;
}

export function escapeHTML(str: string): string {
  return str
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;');
}

/**
 * Splits highlight.js HTML across newlines while balancing open <span> tags
 * so multi-line comments and template literals stay highlighted per line.
 */
function splitHighlightedHTML(html: string): string[] {
  const rawLines = html.split('\n');
  const out: string[] = [];
  const openTags: string[] = [];

  for (const line of rawLines) {
    const prefix = openTags.join('');
    const tagRe = /<\/?span[^>]*>/g;
    let m: RegExpExecArray | null;
    while ((m = tagRe.exec(line)) !== null) {
      if (m[0].startsWith('</')) {
        openTags.pop();
      } else {
        openTags.push(m[0]);
      }
    }
    const suffix = '</span>'.repeat(openTags.length);
    out.push(prefix + line + suffix);
  }
  return out;
}

export function highlightFileLines(code: string, filePath: string): string[] {
  if (!code) return [];
  const lang = detectLanguage(filePath);
  if (!lang || code.length > MAX_HIGHLIGHT_CHARS || !hljs.getLanguage(lang.id)) {
    return code.split('\n').map(escapeHTML);
  }
  try {
    const res = hljs.highlight(code, { language: lang.id, ignoreIllegals: true });
    return splitHighlightedHTML(res.value);
  } catch {
    return code.split('\n').map(escapeHTML);
  }
}

export function highlightLineHTML(line: string, filePath: string): string {
  if (!line) return '';
  const lang = detectLanguage(filePath);
  if (!lang || line.length > 2000 || !hljs.getLanguage(lang.id)) {
    return escapeHTML(line);
  }
  try {
    return hljs.highlight(line, { language: lang.id, ignoreIllegals: true }).value;
  } catch {
    return escapeHTML(line);
  }
}

export interface WordDiffPair {
  delHtml: string;
  addHtml: string;
}

/**
 * Computes crisp intra-line word highlight for a paired deleted + added line
 * by locating the longest common prefix & suffix (GitHub/Cursor diff style).
 */
export function computeWordDiff(oldLine: string, newLine: string): WordDiffPair | null {
  if (!oldLine || !newLine || oldLine === newLine) return null;
  if (oldLine.length > 800 || newLine.length > 800) return null;

  let prefix = 0;
  const minLen = Math.min(oldLine.length, newLine.length);
  while (prefix < minLen && oldLine[prefix] === newLine[prefix]) {
    prefix++;
  }

  let suffix = 0;
  while (
    suffix < minLen - prefix &&
    oldLine[oldLine.length - 1 - suffix] === newLine[newLine.length - 1 - suffix]
  ) {
    suffix++;
  }

  // Only highlight intra-line when the two lines actually share meaningful similarity
  const shared = prefix + suffix;
  if (shared < Math.max(oldLine.length, newLine.length) * 0.28) {
    return null;
  }

  const delMid = oldLine.slice(prefix, oldLine.length - suffix);
  const addMid = newLine.slice(prefix, newLine.length - suffix);

  const delHtml =
    escapeHTML(oldLine.slice(0, prefix)) +
    (delMid
      ? `<mark style="background:var(--diff-del-word);color:inherit;border-radius:2px;padding:0 1px">${escapeHTML(delMid)}</mark>`
      : '') +
    escapeHTML(oldLine.slice(oldLine.length - suffix));

  const addHtml =
    escapeHTML(newLine.slice(0, prefix)) +
    (addMid
      ? `<mark style="background:var(--diff-add-word);color:inherit;border-radius:2px;padding:0 1px">${escapeHTML(addMid)}</mark>`
      : '') +
    escapeHTML(newLine.slice(newLine.length - suffix));

  return { delHtml, addHtml };
}
