import React, { useEffect, useState } from 'react';

interface MascotProps {
  className?: string;
  interactive?: boolean;
}

// Authentic 7-segment Mobius figure-8 pixel emblem from internal/tui/mascot.go
const SEGMENTS: { id: number; rects: [number, number, number, number][] }[] = [
  { id: 0, rects: [[3, 2, 4, 2], [2, 3, 2, 2]] },
  { id: 1, rects: [[7, 4, 2, 4], [6, 5, 4, 2]] },
  { id: 2, rects: [[9, 8, 4, 2], [12, 7, 2, 2]] },
  { id: 3, rects: [[13, 4, 2, 4]] },
  { id: 4, rects: [[9, 2, 4, 2], [12, 3, 2, 2]] },
  { id: 5, rects: [[3, 8, 4, 2], [2, 7, 2, 2]] },
  { id: 6, rects: [[1, 4, 2, 4]] },
];

const ORBIT_ORDER = [0, 1, 2, 3, 4, 1, 5, 6];

export const MobiusMascot: React.FC<MascotProps> = ({
  className = 'w-6 h-[18px]',
  interactive = false,
}) => {
  const [step, setStep] = useState<number | null>(null);

  useEffect(() => {
    if (step === null) return;
    if (step >= ORBIT_ORDER.length * 2) {
      setStep(null);
      return;
    }
    const timer = window.setTimeout(() => setStep((s) => (s === null ? null : s + 1)), 70);
    return () => window.clearTimeout(timer);
  }, [step]);

  const activeSeg = step !== null ? ORBIT_ORDER[step % ORBIT_ORDER.length] : -1;
  const trailSeg =
    step !== null ? ORBIT_ORDER[(step + ORBIT_ORDER.length - 1) % ORBIT_ORDER.length] : -1;

  const fillFor = (segId: number) => {
    if (segId === activeSeg) return 'var(--text-primary)';
    if (segId === trailSeg) return 'var(--violet)';
    return 'var(--accent)';
  };

  return (
    <svg
      viewBox="0 0 16 12"
      fill="none"
      xmlns="http://www.w3.org/2000/svg"
      shapeRendering="crispEdges"
      onClick={interactive ? () => setStep(0) : undefined}
      className={`${className} ${interactive ? 'cursor-pointer' : ''}`}
      aria-hidden="true"
    >
      {SEGMENTS.map((seg) => (
        <g key={seg.id} style={{ fill: fillFor(seg.id), transition: 'fill 90ms ease' }}>
          {seg.rects.map(([x, y, w, h], i) => (
            <rect key={i} x={x} y={y} width={w} height={h} />
          ))}
        </g>
      ))}
    </svg>
  );
};
