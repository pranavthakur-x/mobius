import React, { useMemo, useState } from 'react';
import ReactMarkdown from 'react-markdown';
import remarkGfm from 'remark-gfm';
import hljs from 'highlight.js/lib/core';
import go from 'highlight.js/lib/languages/go';
import typescript from 'highlight.js/lib/languages/typescript';
import javascript from 'highlight.js/lib/languages/javascript';
import python from 'highlight.js/lib/languages/python';
import bash from 'highlight.js/lib/languages/bash';
import json from 'highlight.js/lib/languages/json';
import yaml from 'highlight.js/lib/languages/yaml';
import css from 'highlight.js/lib/languages/css';
import xml from 'highlight.js/lib/languages/xml';
import sql from 'highlight.js/lib/languages/sql';
import diff from 'highlight.js/lib/languages/diff';
import markdown from 'highlight.js/lib/languages/markdown';
import { Box, Check, Copy } from 'lucide-react';

hljs.registerLanguage('go', go);
hljs.registerLanguage('golang', go);
hljs.registerLanguage('ts', typescript);
hljs.registerLanguage('typescript', typescript);
hljs.registerLanguage('tsx', typescript);
hljs.registerLanguage('js', javascript);
hljs.registerLanguage('javascript', javascript);
hljs.registerLanguage('jsx', javascript);
hljs.registerLanguage('py', python);
hljs.registerLanguage('python', python);
hljs.registerLanguage('sh', bash);
hljs.registerLanguage('bash', bash);
hljs.registerLanguage('shell', bash);
hljs.registerLanguage('json', json);
hljs.registerLanguage('yaml', yaml);
hljs.registerLanguage('yml', yaml);
hljs.registerLanguage('css', css);
hljs.registerLanguage('html', xml);
hljs.registerLanguage('xml', xml);
hljs.registerLanguage('sql', sql);
hljs.registerLanguage('diff', diff);
hljs.registerLanguage('md', markdown);
hljs.registerLanguage('markdown', markdown);

interface MarkdownContentProps {
  text: string;
  onOpenArtifact?: (ref: string) => void;
}

const ARTIFACT_RE = /artifact:\/\/[^\s)\]"'`]+/g;

export const MarkdownContent: React.FC<MarkdownContentProps> = ({ text, onOpenArtifact }) => {
  const artifactRefs = Array.from(new Set(text.match(ARTIFACT_RE) ?? []));

  return (
    <div className="text-[14.5px] leading-[1.78] text-[var(--text-primary)] space-y-4 break-words">
      <ReactMarkdown
        remarkPlugins={[remarkGfm]}
        components={{
          h1: ({ children }) => (
            <h1 className="font-display text-[19px] font-semibold tracking-[-0.02em] text-[var(--text-strong)] mt-6 mb-2.5 first:mt-0 pb-1.5 border-b border-[var(--border-subtle)] leading-[1.35]">
              {children}
            </h1>
          ),
          h2: ({ children }) => (
            <h2 className="font-display text-[16.5px] font-semibold tracking-[-0.015em] text-[var(--text-strong)] mt-5 mb-2 first:mt-0 leading-[1.4]">
              {children}
            </h2>
          ),
          h3: ({ children }) => (
            <h3 className="font-display text-[14.5px] font-semibold text-[var(--text-strong)] mt-4 mb-1.5 first:mt-0 leading-[1.45]">
              {children}
            </h3>
          ),
          h4: ({ children }) => (
            <h4 className="text-[13.5px] font-semibold uppercase tracking-[0.03em] text-[var(--text-secondary)] mt-4 mb-1.5 first:mt-0">
              {children}
            </h4>
          ),
          p: ({ children }) => <p className="leading-[1.78] text-[var(--text-primary)]">{children}</p>,
          strong: ({ children }) => (
            <strong className="font-semibold text-[var(--text-strong)]">{children}</strong>
          ),
          em: ({ children }) => <em className="italic text-[var(--text-primary)]">{children}</em>,
          ul: ({ children }) => (
            <ul className="list-disc pl-6 space-y-2 my-3 [&_ul]:my-1.5 [&_ol]:my-1.5 marker:text-[var(--text-muted)]">
              {children}
            </ul>
          ),
          ol: ({ children }) => (
            <ol className="list-decimal pl-6 space-y-2 my-3 [&_ul]:my-1.5 [&_ol]:my-1.5 marker:text-[var(--text-muted)] marker:font-mono marker:text-[12.5px]">
              {children}
            </ol>
          ),
          li: ({ children }) => (
            <li className="leading-[1.72] pl-1 text-[var(--text-primary)]">{children}</li>
          ),
          blockquote: ({ children }) => (
            <blockquote className="border-l-2 border-[var(--accent)] pl-4 pr-3.5 py-2.5 my-3.5 text-[var(--text-secondary)] bg-[var(--bg-surface)]/75 rounded-r-lg space-y-2">
              {children}
            </blockquote>
          ),
          hr: () => <hr className="border-[var(--border-subtle)] my-5" />,
          a: ({ href, children }) => (
            <a
              href={href}
              target="_blank"
              rel="noreferrer"
              className="text-[var(--accent)] hover:text-[var(--accent-hover)] hover:underline underline-offset-3 decoration-[var(--accent-border)] font-medium transition-colors"
            >
              {children}
            </a>
          ),
          table: ({ children }) => (
            <div className="overflow-x-auto rounded-xl border border-[var(--border-subtle)] my-4 bg-[var(--bg-surface)]">
              <table className="w-full text-left text-[13px] leading-[1.6] border-collapse [&_tbody_tr:last-child_td]:border-b-0">
                {children}
              </table>
            </div>
          ),
          thead: ({ children }) => (
            <thead className="bg-[var(--bg-code-header)] text-[var(--text-secondary)] text-[11px] uppercase tracking-[0.04em]">
              {children}
            </thead>
          ),
          tr: ({ children }) => (
            <tr className="hover:bg-[var(--bg-hover)] transition-colors">{children}</tr>
          ),
          th: ({ children }) => (
            <th className="px-4 py-2.5 border-b border-[var(--border-subtle)] font-semibold text-[var(--text-strong)]">
              {children}
            </th>
          ),
          td: ({ children }) => (
            <td className="px-4 py-2.5 border-b border-[var(--border-subtle)] text-[var(--text-primary)] align-top">
              {children}
            </td>
          ),
          code: ({ className, children, ...props }) => {
            const match = /language-(\w+)/.exec(className || '');
            const raw = String(children).replace(/\n$/, '');
            const isBlock = Boolean(match) || raw.includes('\n');
            if (!isBlock) {
              return (
                <code
                  className="px-1.5 py-[1.5px] mx-[1px] rounded-[5px] bg-[var(--bg-surface-2)] border border-[var(--border-subtle)] font-mono text-[12.5px] text-[var(--text-code-inline)]"
                  {...props}
                >
                  {children}
                </code>
              );
            }
            return <CodeBlock language={match?.[1] || ''} code={raw} />;
          },
          pre: ({ children }) => <>{children}</>,
        }}
      >
        {text}
      </ReactMarkdown>

      {artifactRefs.length > 0 && onOpenArtifact && (
        <div className="flex flex-wrap gap-2 pt-2">
          {artifactRefs.map((ref) => (
            <button
              key={ref}
              type="button"
              onClick={() => onOpenArtifact(ref)}
              className="inline-flex items-center gap-1.5 px-2.5 py-1 rounded-lg bg-[var(--accent-soft)] border border-[var(--accent-border)] text-[var(--accent)] hover:opacity-85 text-[11.5px] font-mono font-medium transition-opacity cursor-pointer"
            >
              <Box className="w-3 h-3" />
              <span>{ref}</span>
            </button>
          ))}
        </div>
      )}
    </div>
  );
};

const CodeBlock: React.FC<{ language: string; code: string }> = ({ language, code }) => {
  const [copied, setCopied] = useState(false);

  const highlightedHTML = useMemo(() => {
    try {
      if (language && hljs.getLanguage(language)) {
        return hljs.highlight(code, { language }).value;
      }
      return hljs.highlightAuto(code).value;
    } catch {
      return null;
    }
  }, [code, language]);

  const lineCount = code.split('\n').length;

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(code);
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1500);
    } catch {
      // ignore
    }
  };

  return (
    <div className="my-4 rounded-xl overflow-hidden bg-[var(--bg-code)] border border-[var(--border-subtle)]">
      <div className="flex items-center justify-between px-4 py-2 bg-[var(--bg-code-header)] border-b border-[var(--border-subtle)]">
        <div className="flex items-center gap-2 text-[11px] font-mono text-[var(--text-muted)]">
          <span className="font-semibold text-[var(--text-secondary)]">
            {language || 'code'}
          </span>
          <span>·</span>
          <span>
            {lineCount} {lineCount === 1 ? 'line' : 'lines'}
          </span>
        </div>
        <button
          type="button"
          onClick={() => void copy()}
          className="inline-flex items-center gap-1.5 px-2 py-0.5 rounded-md text-[11px] font-medium text-[var(--text-secondary)] hover:text-[var(--text-primary)] hover:bg-[var(--bg-hover)] transition-colors cursor-pointer"
          aria-label="Copy code"
        >
          {copied ? (
            <>
              <Check className="w-3 h-3 text-[var(--emerald)]" />
              <span className="text-[var(--emerald)]">Copied</span>
            </>
          ) : (
            <>
              <Copy className="w-3 h-3" />
              <span>Copy</span>
            </>
          )}
        </button>
      </div>
      <pre className="p-4 overflow-x-auto text-[13px] leading-[1.7] font-mono text-[var(--text-primary)]">
        {highlightedHTML ? (
          <code dangerouslySetInnerHTML={{ __html: highlightedHTML }} />
        ) : (
          <code>{code}</code>
        )}
      </pre>
    </div>
  );
};
