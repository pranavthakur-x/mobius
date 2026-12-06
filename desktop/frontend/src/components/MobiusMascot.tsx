import React, { useEffect, useState } from 'react';
import {
  MOBIUS_DARK_SHADES,
  MOBIUS_LIGHT_SHADES,
  MOBIUS_PIXELS,
} from '../lib/mobiusPixels';

interface MascotProps {
  className?: string;
  interactive?: boolean;
  framed?: boolean;
}

export const MobiusMascot: React.FC<MascotProps> = ({
  className = 'w-6 h-6',
  interactive = false,
  framed = true,
}) => {
  const [pulsePhase, setPulsePhase] = useState<number | null>(null);
  const [isDark, setIsDark] = useState<boolean>(() =>
    typeof document !== 'undefined'
      ? document.documentElement.getAttribute('data-theme') !== 'light'
      : true
  );

  useEffect(() => {
    if (typeof document === 'undefined') return;
    const sync = () => {
      setIsDark(document.documentElement.getAttribute('data-theme') !== 'light');
    };
    sync();
    const obs = new MutationObserver(sync);
    obs.observe(document.documentElement, {
      attributes: true,
      attributeFilter: ['data-theme'],
    });
    return () => obs.disconnect();
  }, []);

  useEffect(() => {
    if (pulsePhase === null) return;
    if (pulsePhase >= 1.25) {
      setPulsePhase(null);
      return;
    }
    const id = window.setTimeout(() => {
      setPulsePhase((p) => (p === null ? null : p + 0.055));
    }, 28);
    return () => window.clearTimeout(id);
  }, [pulsePhase]);

  const shades = isDark ? MOBIUS_DARK_SHADES : MOBIUS_LIGHT_SHADES;

  return (
    <svg
      viewBox="24 24 976 976"
      fill="none"
      xmlns="http://www.w3.org/2000/svg"
      shapeRendering="crispEdges"
      onClick={interactive ? () => setPulsePhase(0) : undefined}
      className={`${className} ${interactive ? 'cursor-pointer' : ''}`}
      aria-hidden="true"
    >
      {framed && (
        <>
          <rect
            x="24"
            y="24"
            width="976"
            height="976"
            rx="224"
            fill={isDark ? '#0B0B0D' : '#FFFFFF'}
          />
          <rect
            x="30"
            y="30"
            width="964"
            height="964"
            rx="218"
            fill="none"
            stroke={isDark ? 'rgba(255,255,255,0.16)' : 'rgba(9,9,11,0.12)'}
            strokeWidth="12"
          />
        </>
      )}
      <g>
        {MOBIUS_PIXELS.map(([x, y, size, shade, phase], idx) => {
          let fill: string = shades[shade] ?? shades[0];
          if (pulsePhase !== null) {
            const dist = Math.abs(phase - pulsePhase);
            if (dist < 0.11) {
              fill = isDark ? '#FFFFFF' : '#000000';
            }
          }
          return (
            <rect
              key={idx}
              x={x}
              y={y}
              width={size}
              height={size}
              rx={size * 0.14}
              fill={fill}
            />
          );
        })}
      </g>
    </svg>
  );
};
