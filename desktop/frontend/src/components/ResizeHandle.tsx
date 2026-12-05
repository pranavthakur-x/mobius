import React, { useRef } from 'react';

interface ResizeHandleProps {
  /** Called with horizontal delta (in pixels) from drag start or incremental step. */
  onDelta: (dx: number) => void;
  onReset?: () => void;
  className?: string;
  ariaLabel?: string;
}

/**
 * VS Code / Antigravity crisp 1px splitter with a 7px invisible grab hit-area.
 * Drag horizontally to resize adjacent panes; double-click to reset width.
 */
export const ResizeHandle: React.FC<ResizeHandleProps> = ({
  onDelta,
  onReset,
  className = '',
  ariaLabel = 'Resize pane',
}) => {
  const lastXRef = useRef<number | null>(null);

  const onPointerDown = (e: React.PointerEvent<HTMLDivElement>) => {
    e.preventDefault();
    e.currentTarget.setPointerCapture(e.pointerId);
    lastXRef.current = e.clientX;
    document.body.style.cursor = 'col-resize';
    document.body.style.userSelect = 'none';
  };

  const onPointerMove = (e: React.PointerEvent<HTMLDivElement>) => {
    if (lastXRef.current === null) return;
    const dx = e.clientX - lastXRef.current;
    if (dx !== 0) {
      lastXRef.current = e.clientX;
      onDelta(dx);
    }
  };

  const endDrag = (e: React.PointerEvent<HTMLDivElement>) => {
    if (lastXRef.current === null) return;
    lastXRef.current = null;
    if (e.currentTarget.hasPointerCapture(e.pointerId)) {
      e.currentTarget.releasePointerCapture(e.pointerId);
    }
    document.body.style.cursor = '';
    document.body.style.userSelect = '';
  };

  return (
    <div
      role="separator"
      aria-orientation="vertical"
      aria-label={ariaLabel}
      onPointerDown={onPointerDown}
      onPointerMove={onPointerMove}
      onPointerUp={endDrag}
      onPointerCancel={endDrag}
      onDoubleClick={onReset}
      className={`group relative w-[5px] -mx-[2px] shrink-0 cursor-col-resize z-20 flex justify-center touch-none select-none ${className}`}
    >
      <div className="w-[1px] h-full bg-transparent group-hover:bg-[var(--accent)] group-active:bg-[var(--accent)] transition-colors" />
    </div>
  );
};
