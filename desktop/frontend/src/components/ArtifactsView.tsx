import React, { useEffect, useMemo, useState } from 'react';
import { ArrowUpRight, Check, Copy, Loader2, WrapText } from 'lucide-react';
import { transport } from '../lib/transport';

interface ArtifactsViewProps {
  initialRef?: string | null;
  onAskAboutArtifact: (ref: string) => void;
}

/**
 * Clean single-output reader opened on-demand when clicking an inline artifact:// chip.
 */
export const ArtifactsView: React.FC<ArtifactsViewProps> = ({
  initialRef,
  onAskAboutArtifact,
}) => {
  const [content, setContent] = useState('');
  const [reading, setReading] = useState(false);
  const [copied, setCopied] = useState(false);
  const [wrap, setWrap] = useState(true);

  useEffect(() => {
    if (!initialRef) return;
    let cancelled = false;
    setReading(true);
    transport
      .readArtifact(initialRef)
      .then((res) => {
        if (!cancelled) setContent(res);
      })
      .catch((err) => {
        if (!cancelled) setContent(err instanceof Error ? err.message : 'Unable to read output');
      })
      .finally(() => {
        if (!cancelled) setReading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [initialRef]);

  const lines = useMemo(() => content.split('\n'), [content]);

  const copy = async () => {
    if (!content) return;
    await navigator.clipboard.writeText(content);
    setCopied(true);
    window.setTimeout(() => setCopied(false), 1500);
  };

  return (
    <div className="flex-1 flex flex-col min-w-0 bg-[var(--bg-canvas)] overflow-hidden">
      <div className="h-10 px-4 border-b border-[var(--border-subtle)] flex items-center justify-between gap-3 bg-[var(--bg-surface-2)]/30">
        <span className="text-[12px] font-mono text-[var(--text-secondary)] truncate">
          {initialRef || 'Output'} · {lines.length} lines
        </span>

        {initialRef && (
          <div className="flex items-center gap-1.5 shrink-0">
            <button
              type="button"
              onClick={() => setWrap((v) => !v)}
              title={wrap ? 'Disable line wrap' : 'Enable line wrap'}
              className={`p-1.5 rounded-md border transition-colors cursor-pointer ${
                wrap
                  ? 'bg-[var(--bg-active)] border-[var(--border-strong)] text-[var(--text-primary)]'
                  : 'bg-[var(--bg-surface)] border-[var(--border-subtle)] text-[var(--text-muted)] hover:text-[var(--text-primary)]'
              }`}
            >
              <WrapText className="w-3.5 h-3.5" />
            </button>

            {content && (
              <button
                type="button"
                onClick={() => void copy()}
                className="inline-flex items-center gap-1 px-2 py-1 rounded-md bg-[var(--bg-surface)] hover:bg-[var(--bg-hover)] border border-[var(--border-subtle)] text-[11.5px] text-[var(--text-primary)] transition-colors cursor-pointer"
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
            )}

            <button
              type="button"
              onClick={() => onAskAboutArtifact(initialRef)}
              className="inline-flex items-center gap-1 px-2.5 py-1 rounded-md bg-[var(--accent)] hover:bg-[var(--accent-hover)] text-[var(--accent-fg)] text-[11.5px] font-medium transition-colors cursor-pointer"
            >
              <span>Ask agent</span>
              <ArrowUpRight className="w-3 h-3" />
            </button>
          </div>
        )}
      </div>

      <div className="flex-1 overflow-auto bg-[var(--bg-code)]">
        {reading ? (
          <div className="p-6 flex items-center gap-2 text-[var(--text-muted)] text-[12.5px]">
            <Loader2 className="w-4 h-4 animate-spin text-[var(--accent)]" />
            <span>Reading…</span>
          </div>
        ) : (
          <div className="py-3 font-mono text-[12px] leading-[1.65]">
            {lines.slice(0, 1500).map((line, i) => (
              <div key={i} className="flex hover:bg-[var(--bg-hover)] px-3">
                <span className="w-11 shrink-0 select-none text-right pr-4 text-[var(--text-muted)] opacity-55 tabular-nums">
                  {i + 1}
                </span>
                <span
                  className={`text-[var(--text-primary)] flex-1 ${
                    wrap ? 'whitespace-pre-wrap break-words' : 'whitespace-pre'
                  }`}
                >
                  {line || ' '}
                </span>
              </div>
            ))}
            {lines.length > 1500 && (
              <div className="px-4 pt-3 text-[11.5px] text-[var(--text-muted)]">
                Showing first 1,500 of {lines.length} lines. Click Copy for full content.
              </div>
            )}
          </div>
        )}
      </div>
    </div>
  );
};
