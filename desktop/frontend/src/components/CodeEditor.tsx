import React, { useEffect, useRef } from 'react';
import { EditorState, Compartment, type Extension } from '@codemirror/state';
import {
  EditorView,
  keymap,
  lineNumbers,
  highlightActiveLine,
  highlightActiveLineGutter,
  drawSelection,
  dropCursor,
  rectangularSelection,
  crosshairCursor,
  highlightSpecialChars,
} from '@codemirror/view';
import {
  defaultKeymap,
  history,
  historyKeymap,
  indentWithTab,
} from '@codemirror/commands';
import {
  bracketMatching,
  foldGutter,
  foldKeymap,
  indentOnInput,
  syntaxHighlighting,
  HighlightStyle,
} from '@codemirror/language';
import {
  searchKeymap,
  highlightSelectionMatches,
  openSearchPanel,
  gotoLine,
} from '@codemirror/search';
import { closeBrackets, closeBracketsKeymap } from '@codemirror/autocomplete';
import { tags as t } from '@lezer/highlight';
import { go } from '@codemirror/lang-go';
import { javascript } from '@codemirror/lang-javascript';
import { json } from '@codemirror/lang-json';
import { css } from '@codemirror/lang-css';
import { html } from '@codemirror/lang-html';
import { markdown } from '@codemirror/lang-markdown';
import { python } from '@codemirror/lang-python';
import { yaml } from '@codemirror/lang-yaml';
import { rust } from '@codemirror/lang-rust';
import { sql } from '@codemirror/lang-sql';
import { xml } from '@codemirror/lang-xml';

export interface CursorInfo {
  line: number;
  col: number;
  selectedLines: number;
  selStartLine: number;
  selEndLine: number;
  selectedText: string;
}

export interface CodeSymbol {
  name: string;
  kind: 'func' | 'type' | 'class' | 'const';
  line: number;
}

/**
 * Lightweight regex symbol extractor for VS Code–style breadcrumb & outline jumping.
 */
export function extractSymbols(content: string, filePath: string): CodeSymbol[] {
  const lower = filePath.toLowerCase();
  const out: CodeSymbol[] = [];
  const lines = content.split('\n');

  for (let i = 0; i < lines.length && out.length < 150; i++) {
    const line = lines[i];
    if (lower.endsWith('.go')) {
      const fn = /^func\s+(?:\([^)]+\)\s*)?([A-Za-z_]\w*)\s*\(/.exec(line);
      if (fn) {
        out.push({ name: fn[1], kind: 'func', line: i + 1 });
        continue;
      }
      const ty = /^type\s+([A-Za-z_]\w*)\s+(struct|interface|\w+)/.exec(line);
      if (ty) {
        out.push({ name: ty[1], kind: 'type', line: i + 1 });
        continue;
      }
    } else if (
      lower.endsWith('.ts') ||
      lower.endsWith('.tsx') ||
      lower.endsWith('.js') ||
      lower.endsWith('.jsx')
    ) {
      const fn = /^(?:export\s+)?(?:async\s+)?function\s+([A-Za-z_$][\w$]*)/.exec(line);
      if (fn) {
        out.push({ name: fn[1], kind: 'func', line: i + 1 });
        continue;
      }
      const cls = /^(?:export\s+)?(?:abstract\s+)?class\s+([A-Za-z_$][\w$]*)/.exec(line);
      if (cls) {
        out.push({ name: cls[1], kind: 'class', line: i + 1 });
        continue;
      }
      const iface = /^(?:export\s+)?(?:interface|type)\s+([A-Za-z_$][\w$]*)/.exec(line);
      if (iface) {
        out.push({ name: iface[1], kind: 'type', line: i + 1 });
        continue;
      }
      const arrow = /^(?:export\s+)?const\s+([A-Za-z_$][\w$]*)\s*(?::[^=]+)?=\s*(?:async\s*)?(?:\(|React\.FC)/.exec(line);
      if (arrow) {
        out.push({ name: arrow[1], kind: 'const', line: i + 1 });
        continue;
      }
    } else if (lower.endsWith('.py')) {
      const fn = /^\s*(?:async\s+)?def\s+([A-Za-z_]\w*)\s*\(/.exec(line);
      if (fn) {
        out.push({ name: fn[1], kind: 'func', line: i + 1 });
        continue;
      }
      const cls = /^\s*class\s+([A-Za-z_]\w*)/.exec(line);
      if (cls) {
        out.push({ name: cls[1], kind: 'class', line: i + 1 });
        continue;
      }
    } else if (lower.endsWith('.rs')) {
      const fn = /^\s*(?:pub\s+)?(?:async\s+)?fn\s+([A-Za-z_]\w*)/.exec(line);
      if (fn) {
        out.push({ name: fn[1], kind: 'func', line: i + 1 });
        continue;
      }
      const st = /^\s*(?:pub\s+)?(?:struct|enum|trait)\s+([A-Za-z_]\w*)/.exec(line);
      if (st) {
        out.push({ name: st[1], kind: 'type', line: i + 1 });
        continue;
      }
    } else if (lower.endsWith('.md')) {
      const h = /^(#{1,3})\s+(.+)$/.exec(line);
      if (h) {
        out.push({ name: h[2].trim(), kind: 'const', line: i + 1 });
      }
    }
  }
  return out;
}

function languageExtension(filePath: string): Extension {
  const lower = filePath.toLowerCase();
  if (lower.endsWith('.go')) return go();
  if (lower.endsWith('.tsx')) return javascript({ typescript: true, jsx: true });
  if (lower.endsWith('.ts')) return javascript({ typescript: true });
  if (lower.endsWith('.jsx')) return javascript({ jsx: true });
  if (lower.endsWith('.js') || lower.endsWith('.mjs') || lower.endsWith('.cjs')) return javascript();
  if (lower.endsWith('.json') || lower.endsWith('.jsonc')) return json();
  if (lower.endsWith('.css') || lower.endsWith('.scss')) return css();
  if (lower.endsWith('.html') || lower.endsWith('.htm')) return html();
  if (lower.endsWith('.md') || lower.endsWith('.mdx')) return markdown();
  if (lower.endsWith('.py')) return python();
  if (lower.endsWith('.yml') || lower.endsWith('.yaml')) return yaml();
  if (lower.endsWith('.rs')) return rust();
  if (lower.endsWith('.sql')) return sql();
  if (lower.endsWith('.xml') || lower.endsWith('.svg')) return xml();
  return [];
}

const darkHighlight = HighlightStyle.define([
  { tag: [t.keyword, t.modifier, t.operatorKeyword, t.controlKeyword], color: '#c586c0' },
  { tag: [t.function(t.variableName), t.function(t.propertyName), t.definition(t.function(t.variableName))], color: '#dcdcaa' },
  { tag: [t.typeName, t.className, t.namespace, t.labelName], color: '#4ec9b0' },
  { tag: [t.string, t.special(t.string), t.regexp], color: '#ce9178' },
  { tag: [t.number, t.integer, t.float, t.bool, t.null, t.atom], color: '#b5cea8' },
  { tag: [t.variableName, t.propertyName], color: '#9cdcfe' },
  { tag: [t.comment, t.lineComment, t.blockComment, t.docComment], color: '#6a9955', fontStyle: 'italic' },
  { tag: [t.operator, t.punctuation, t.separator], color: '#d4d4d4' },
  { tag: [t.tagName], color: '#569cd6' },
  { tag: [t.attributeName], color: '#9cdcfe' },
  { tag: [t.heading], color: '#569cd6', fontWeight: '600' },
  { tag: [t.meta, t.annotation], color: '#dcdcaa' },
]);

const lightHighlight = HighlightStyle.define([
  { tag: [t.keyword, t.modifier, t.operatorKeyword, t.controlKeyword], color: '#af00db' },
  { tag: [t.function(t.variableName), t.function(t.propertyName), t.definition(t.function(t.variableName))], color: '#795e26' },
  { tag: [t.typeName, t.className, t.namespace, t.labelName], color: '#267f99' },
  { tag: [t.string, t.special(t.string), t.regexp], color: '#a31515' },
  { tag: [t.number, t.integer, t.float, t.bool, t.null, t.atom], color: '#098658' },
  { tag: [t.variableName, t.propertyName], color: '#001080' },
  { tag: [t.comment, t.lineComment, t.blockComment, t.docComment], color: '#008000', fontStyle: 'italic' },
  { tag: [t.operator, t.punctuation, t.separator], color: '#3b3b3b' },
  { tag: [t.tagName], color: '#800000' },
  { tag: [t.attributeName], color: '#e50000' },
  { tag: [t.heading], color: '#0000ff', fontWeight: '600' },
  { tag: [t.meta, t.annotation], color: '#795e26' },
]);

function buildEditorTheme(isDark: boolean): Extension {
  return EditorView.theme(
    {
      '&': {
        height: '100%',
        backgroundColor: 'var(--bg-code)',
        color: 'var(--text-primary)',
        fontFamily: 'var(--font-mono)',
        fontSize: '12.5px',
      },
      '.cm-scroller': {
        overflow: 'auto',
        fontFamily: 'var(--font-mono)',
        lineHeight: '1.62',
      },
      '.cm-content': {
        padding: '8px 0 60px 0',
        caretColor: 'var(--accent)',
      },
      '.cm-gutters': {
        backgroundColor: 'var(--bg-code)',
        color: 'var(--text-muted)',
        borderRight: '1px solid var(--border-subtle)',
        paddingRight: '4px',
        userSelect: 'none',
      },
      '.cm-lineNumbers .cm-gutterElement': {
        minWidth: '40px',
        padding: '0 8px 0 10px',
        fontSize: '11.5px',
        opacity: '0.6',
      },
      '.cm-foldGutter .cm-gutterElement': {
        width: '14px',
        padding: '0 2px',
        fontSize: '11px',
        opacity: '0.5',
        cursor: 'pointer',
      },
      '.cm-foldGutter .cm-gutterElement:hover': {
        opacity: '1',
        color: 'var(--text-primary)',
      },
      '.cm-activeLineGutter': {
        backgroundColor: isDark ? 'rgba(255,255,255,0.04)' : 'rgba(0,0,0,0.035)',
        color: 'var(--text-primary)',
        opacity: '1 !important',
      },
      '.cm-activeLine': {
        backgroundColor: isDark ? 'rgba(255,255,255,0.03)' : 'rgba(0,0,0,0.028)',
      },
      '&.cm-focused .cm-selectionBackground, .cm-selectionBackground, ::selection': {
        backgroundColor: isDark ? 'rgba(94,106,210,0.32)' : 'rgba(79,70,229,0.18)',
      },
      '.cm-selectionMatch': {
        backgroundColor: isDark ? 'rgba(94,106,210,0.22)' : 'rgba(79,70,229,0.14)',
        borderRadius: '2px',
      },
      '.cm-matchingBracket, .cm-nonmatchingBracket': {
        backgroundColor: isDark ? 'rgba(255,255,255,0.12)' : 'rgba(0,0,0,0.08)',
        outline: `1px solid ${isDark ? 'rgba(255,255,255,0.22)' : 'rgba(0,0,0,0.2)'}`,
        borderRadius: '2px',
      },
      '.cm-panels': {
        backgroundColor: 'var(--bg-surface)',
        color: 'var(--text-primary)',
        borderColor: 'var(--border-subtle)',
      },
      '.cm-panels.cm-panels-top': {
        borderBottom: '1px solid var(--border-subtle)',
      },
      '.cm-search': {
        fontFamily: 'var(--font-sans)',
        fontSize: '12px',
        padding: '6px 10px',
        display: 'flex',
        flexWrap: 'wrap',
        alignItems: 'center',
        gap: '6px',
      },
      '.cm-search input, .cm-search button': {
        fontFamily: 'var(--font-sans)',
        fontSize: '11.5px',
        borderRadius: '5px',
        border: '1px solid var(--border-subtle)',
        backgroundColor: 'var(--bg-surface-2)',
        color: 'var(--text-primary)',
        padding: '2px 7px',
      },
      '.cm-search button:hover': {
        backgroundColor: 'var(--bg-hover)',
      },
      '.cm-search input:focus': {
        outline: 'none',
        borderColor: 'var(--accent)',
      },
      '.cm-searchMatch': {
        backgroundColor: isDark ? 'rgba(245,158,11,0.3)' : 'rgba(245,158,11,0.32)',
        borderRadius: '2px',
      },
      '.cm-searchMatch.cm-searchMatch-selected': {
        backgroundColor: isDark ? 'rgba(245,158,11,0.6)' : 'rgba(245,158,11,0.55)',
      },
      '&.cm-focused': {
        outline: 'none',
      },
    },
    { dark: isDark }
  );
}

export interface CodeEditorHandle {
  openFind: () => void;
  openGoToLine: () => void;
  jumpToLine: (line: number) => void;
  focus: () => void;
}

interface CodeEditorProps {
  filePath: string;
  value: string;
  resolvedTheme: 'light' | 'dark';
  wordWrap: boolean;
  jumpRequest?: { line: number; token: number } | null;
  editorRef?: React.MutableRefObject<CodeEditorHandle | null>;
  onChange: (nextValue: string) => void;
  onSave: () => void;
  onCursorChange?: (info: CursorInfo) => void;
}

export const CodeEditor: React.FC<CodeEditorProps> = ({
  filePath,
  value,
  resolvedTheme,
  wordWrap,
  jumpRequest,
  editorRef,
  onChange,
  onSave,
  onCursorChange,
}) => {
  const hostRef = useRef<HTMLDivElement | null>(null);
  const viewRef = useRef<EditorView | null>(null);
  const themeComp = useRef(new Compartment()).current;
  const langComp = useRef(new Compartment()).current;
  const wrapComp = useRef(new Compartment()).current;

  const onChangeRef = useRef(onChange);
  const onSaveRef = useRef(onSave);
  const onCursorRef = useRef(onCursorChange);
  onChangeRef.current = onChange;
  onSaveRef.current = onSave;
  onCursorRef.current = onCursorChange;

  // Mount CodeMirror once; reconfigure cleanly when filePath / theme / wrap change.
  useEffect(() => {
    const host = hostRef.current;
    if (!host) return;

    const isDark = resolvedTheme === 'dark';
    const saveKeymap = keymap.of([
      {
        key: 'Mod-s',
        run: () => {
          onSaveRef.current();
          return true;
        },
      },
    ]);

    const state = EditorState.create({
      doc: value,
      extensions: [
        saveKeymap,
        lineNumbers(),
        highlightActiveLineGutter(),
        highlightSpecialChars(),
        history(),
        foldGutter({ openText: '▾', closedText: '▸' }),
        drawSelection(),
        dropCursor(),
        EditorState.allowMultipleSelections.of(true),
        indentOnInput(),
        bracketMatching(),
        closeBrackets(),
        rectangularSelection(),
        crosshairCursor(),
        highlightActiveLine(),
        highlightSelectionMatches(),
        keymap.of([
          ...closeBracketsKeymap,
          ...defaultKeymap,
          ...searchKeymap,
          ...historyKeymap,
          ...foldKeymap,
          indentWithTab,
        ]),
        themeComp.of([
          buildEditorTheme(isDark),
          syntaxHighlighting(isDark ? darkHighlight : lightHighlight),
        ]),
        langComp.of(languageExtension(filePath)),
        wrapComp.of(wordWrap ? EditorView.lineWrapping : []),
        EditorView.updateListener.of((update) => {
          if (update.docChanged) {
            onChangeRef.current(update.state.doc.toString());
          }
          if (update.selectionSet || update.docChanged) {
            const sel = update.state.selection.main;
            const headLine = update.state.doc.lineAt(sel.head);
            const fromLine = update.state.doc.lineAt(sel.from);
            const toLine = update.state.doc.lineAt(sel.to);
            const selectedText = sel.empty
              ? ''
              : update.state.sliceDoc(sel.from, Math.min(sel.to, sel.from + 4000));
            onCursorRef.current?.({
              line: headLine.number,
              col: sel.head - headLine.from + 1,
              selectedLines: sel.empty ? 0 : toLine.number - fromLine.number + 1,
              selStartLine: fromLine.number,
              selEndLine: toLine.number,
              selectedText,
            });
          }
        }),
      ],
    });

    const view = new EditorView({ state, parent: host });
    viewRef.current = view;

    if (editorRef) {
      editorRef.current = {
        openFind: () => openSearchPanel(view),
        openGoToLine: () => gotoLine(view),
        jumpToLine: (line: number) => {
          const clamped = Math.max(1, Math.min(view.state.doc.lines, line));
          const info = view.state.doc.line(clamped);
          view.dispatch({
            selection: { anchor: info.from },
            effects: EditorView.scrollIntoView(info.from, { y: 'center' }),
          });
          view.focus();
        },
        focus: () => view.focus(),
      };
    }

    return () => {
      if (editorRef) editorRef.current = null;
      view.destroy();
      viewRef.current = null;
    };
    // Intentionally recreate editor state per opened file path for clean undo history.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [filePath]);

  // Sync external document reloads (e.g., first fetch completing or external refresh).
  useEffect(() => {
    const view = viewRef.current;
    if (!view) return;
    const current = view.state.doc.toString();
    if (current !== value) {
      view.dispatch({
        changes: { from: 0, to: current.length, insert: value },
      });
    }
  }, [value]);

  // Reconfigure theme live without losing cursor/undo state.
  useEffect(() => {
    const view = viewRef.current;
    if (!view) return;
    const isDark = resolvedTheme === 'dark';
    view.dispatch({
      effects: themeComp.reconfigure([
        buildEditorTheme(isDark),
        syntaxHighlighting(isDark ? darkHighlight : lightHighlight),
      ]),
    });
  }, [resolvedTheme, themeComp]);

  // Reconfigure word wrap live.
  useEffect(() => {
    const view = viewRef.current;
    if (!view) return;
    view.dispatch({
      effects: wrapComp.reconfigure(wordWrap ? EditorView.lineWrapping : []),
    });
  }, [wordWrap, wrapComp]);

  // Handle jump-to-line requests (from Search results, Outline, or Diffs).
  useEffect(() => {
    if (!jumpRequest || !viewRef.current) return;
    const view = viewRef.current;
    const clamped = Math.max(1, Math.min(view.state.doc.lines, jumpRequest.line));
    const info = view.state.doc.line(clamped);
    view.dispatch({
      selection: { anchor: info.from },
      effects: EditorView.scrollIntoView(info.from, { y: 'center' }),
    });
    view.focus();
  }, [jumpRequest, value]);

  return <div ref={hostRef} className="w-full h-full overflow-hidden" />;
};
