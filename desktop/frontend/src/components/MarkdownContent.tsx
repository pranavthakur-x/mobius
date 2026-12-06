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
    <div className="text-[14px] leading-[1.72] text-[var(--text-primary)] space-y-2.5 break-words">
      <ReactMarkdown
        remarkPlugins={[remarkGfm]}
        components={{
          h1: ({ children }) => (
            <h1 className="font-display text-[18px] font-semibold tracking-[-0.025em] mt-4 mb-1.5">
              {children}
            </h1>
          ),
          h2: ({ children }) => (
            <h2 className="font-display text-[15.5px] font-semibold tracking-[-0.02em] mt-3.5 mb-1">
              {children}
            </h2>
          ),
          h3: ({ children }) => (
            <h3 className="font-display text-[14px] font-semibold mt-3 mb-1">{children}</h3>
          ),
          p: ({ children }) => <p className="leading-[1.72]">{children}</p>,
          ul: ({ children }) => <ul className="list-disc pl-5 space-y-1">{children}</ul>,
          ol: ({ children }) => <ol className="list-decimal pl-5 space-y-1">{children}</ol>,
          li: ({ children }) => <li className="leading-[1.65]">{children}</li>,
          blockquote: ({ children }) => (
            <blockquote className="border-l-2 border-[var(--accent)] pl-3.5 py-1 text-[var(--text-secondary)] italic bg-[var(--bg-surface-2)] rounded-r-lg">
              {children}
            </blockquote>
          ),
          hr: () => <hr className="border-[var(--border-subtle)] my-4" />,
          a: ({ href, children }) => (
            <a
              href={href}
              target="_blank"
              rel="noreferrer"
              className="text-[var(--accent)] hover:underline underline-offset-2 font-medium"
            >
              {children}
            </a>
          ),
          table: ({ children }) => (
            <div className="overflow-x-auto rounded-xl border border-[var(--border-subtle)] my-2.5 bg-[var(--bg-surface)]">
              <table className="w-full text-left text-[12.5px] border-collapse">{children}</table>
            </div>
          ),
          thead: ({ children }) => (
            <thead className="bg-[var(--bg-code-header)] text-[var(--text-secondary)] text-[11px] uppercase tracking-wider">
              {children}
            </thead>
          ),
          th: ({ children }) => (
            <th className="px-3.5 py-2 border-b border-[var(--border-subtle)] font-semibold">
              {children}
            </th>
          ),
          td: ({ children }) => (
            <td className="px-3.5 py-2 border-b border-[var(--border-subtle)]">{children}</td>
          ),
          code: ({ className, children, ...props }) => {
            const match = /language-(\w+)/.exec(className || '');
            const raw = String(children).replace(/\n$/, '');
            const isBlock = Boolean(match) || raw.includes('\n');
            if (!isBlock) {
              return (
                <code
                  className="px-1.5 py-0.5 rounded-md bg-[var(--bg-code)] border border-[var(--border-subtle)] font-mono text-[12px] text-[var(--accent)]"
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
        <div className="flex flex-wrap gap-1.5 pt-1">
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
    <div className="my-3 rounded-xl overflow-hidden bg-[var(--bg-code)] border border-[var(--border-subtle)]">
      <div className="flex items-center justify-between px-3.5 py-2 bg-[var(--bg-code-header)] border-b border-[var(--border-subtle)]">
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
      <pre className="p-4 overflow-x-auto text-[12.5px] leading-[1.65] font-mono text-[var(--text-primary)]">
        {highlightedHTML ? (
          <code dangerouslySetInnerHTML={{ __html: highlightedHTML }} />
        ) : (
          <code>{code}</code>
        )}
      </pre>
    </div>
  );
};
