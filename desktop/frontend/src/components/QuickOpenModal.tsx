import React, { useEffect, useRef, useState } from 'react';
import { FileCode2, FileJson, FileText, Search, X } from 'lucide-react';
import { transport } from '../lib/transport';

interface QuickOpenModalProps {
  open: boolean;
  workDir: string;
  onClose: () => void;
  onSelectFile: (relPath: string) => void;
}

function quickIcon(name: string) {
  const lower = name.toLowerCase();
  if (lower.endsWith('.go')) return <FileCode2 className="w-3.5 h-3.5 text-[#38bdf8] shrink-0" />;
  if (lower.endsWith('.ts') || lower.endsWith('.tsx'))
    return <FileCode2 className="w-3.5 h-3.5 text-[var(--accent)] shrink-0" />;
  if (lower.endsWith('.js') || lower.endsWith('.jsx') || lower.endsWith('.mjs'))
    return <FileCode2 className="w-3.5 h-3.5 text-[var(--amber)] shrink-0" />;
  if (lower.endsWith('.json') || lower.endsWith('.yml') || lower.endsWith('.yaml'))
    return <FileJson className="w-3.5 h-3.5 text-[var(--amber)] shrink-0" />;
  if (lower.endsWith('.md')) return <FileText className="w-3.5 h-3.5 text-[var(--emerald)] shrink-0" />;
  if (lower.endsWith('.css') || lower.endsWith('.scss'))
    return <FileCode2 className="w-3.5 h-3.5 text-[var(--violet)] shrink-0" />;
  return <FileText className="w-3.5 h-3.5 text-[var(--text-muted)] shrink-0" />;
}

export const QuickOpenModal: React.FC<QuickOpenModalProps> = ({
  open,
  workDir,
  onClose,
  onSelectFile,
}) => {
  const [query, setQuery] = useState('');
  const [files, setFiles] = useState<string[]>([]);
  const [selectedIdx, setSelectedIdx] = useState(0);
  const inputRef = useRef<HTMLInputElement | null>(null);

  useEffect(() => {
    if (!open) return;
    setQuery('');
    setSelectedIdx(0);
    window.setTimeout(() => inputRef.current?.focus(), 10);
  }, [open]);

  useEffect(() => {
    if (!open) return;
    let cancelled = false;
    const timer = window.setTimeout(() => {
      void transport
        .listFiles(query.trim())
        .then((list) => {
          if (!cancelled) {
            setFiles(list);
            setSelectedIdx(0);
          }
        })
        .catch(() => {
          if (!cancelled) setFiles([]);
        });
    }, 40);
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [open, query, workDir]);

  if (!open) return null;

  const rootName = workDir.split('/').filter(Boolean).pop() || workDir;

  const handleKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === 'Escape') {
      e.preventDefault();
      onClose();
    } else if (e.key === 'ArrowDown') {
      e.preventDefault();
      setSelectedIdx((i) => Math.min(Math.max(0, files.length - 1), i + 1));
    } else if (e.key === 'ArrowUp') {
      e.preventDefault();
      setSelectedIdx((i) => Math.max(0, i - 1));
    } else if (e.key === 'Enter' && files[selectedIdx]) {
      e.preventDefault();
      onSelectFile(files[selectedIdx]);
      onClose();
    }
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-start justify-center pt-[12vh] bg-black/45 backdrop-blur-[1px]"
      onMouseDown={(e) => {
        if (e.target === e.currentTarget) onClose();
      }}
    >
      <div
        role="dialog"
        aria-label="Quick Open File"
        className="w-full max-w-lg mx-4 rounded-xl bg-[var(--bg-surface)] border border-[var(--border-strong)] overflow-hidden animate-in"
        style={{ boxShadow: 'var(--shadow-float)' }}
      >
        <div className="px-3.5 py-2.5 border-b border-[var(--border-subtle)] flex items-center gap-2.5">
          <Search className="w-4 h-4 text-[var(--accent)] shrink-0" />
          <input
            ref={inputRef}
            type="text"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={handleKeyDown}
            placeholder={`Go to file in ${rootName}…`}
            className="flex-1 bg-transparent text-[13px] text-[var(--text-primary)] placeholder-[var(--text-muted)] focus:outline-none font-mono"
          />
          <button
            type="button"
            onClick={onClose}
            className="p-1 rounded hover:bg-[var(--bg-hover)] text-[var(--text-muted)] cursor-pointer"
          >
            <X className="w-3.5 h-3.5" />
          </button>
        </div>

        <div className="max-h-80 overflow-y-auto py-1">
          {files.length === 0 ? (
            <div className="px-4 py-6 text-center text-[12px] text-[var(--text-muted)]">
              No matching files in {rootName}
            </div>
          ) : (
            files.map((path, idx) => {
              const parts = path.split('/');
              const base = parts.pop() || path;
              const dir = parts.join('/');
              const active = idx === selectedIdx;
              return (
                <button
                  key={path}
                  type="button"
                  onMouseEnter={() => setSelectedIdx(idx)}
                  onClick={() => {
                    onSelectFile(path);
                    onClose();
                  }}
                  className={`w-full px-3.5 py-1.5 text-left flex items-center gap-2.5 cursor-pointer transition-colors ${
                    active
                      ? 'bg-[var(--bg-active)] text-[var(--text-primary)]'
                      : 'text-[var(--text-secondary)] hover:bg-[var(--bg-hover)]'
                  }`}
                >
                  {quickIcon(base)}
                  <span className="font-mono text-[12px] font-medium shrink-0">{base}</span>
                  {dir && (
                    <span className="font-mono text-[11px] text-[var(--text-muted)] truncate">
                      {dir}
                    </span>
                  )}
                </button>
              );
            })
          )}
        </div>

        <div className="px-3.5 py-1.5 border-t border-[var(--border-subtle)] bg-[var(--bg-surface-2)]/40 flex items-center justify-between text-[10.5px] font-mono text-[var(--text-muted)]">
          <span>↑↓ navigate · ↵ open in editor</span>
          <span>esc close</span>
        </div>
      </div>
    </div>
  );
};
