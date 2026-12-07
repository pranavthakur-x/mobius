import React, { useEffect, useState } from 'react';
import {
  MOBIUS_DARK_SHADES,
  MOBIUS_LIGHT_SHADES,
  MOBIUS_PIXELS,
} from '../lib/mobiusPixels';

interface StartupSplashProps {
  ready: boolean;
  resolvedTheme: 'light' | 'dark';
  onDone: () => void;
}

const MIN_SPLASH_MS = 1650;
const FADE_OUT_MS = 380;

export const StartupSplash: React.FC<StartupSplashProps> = ({
  ready,
  resolvedTheme,
  onDone,
}) => {
  const [minElapsed, setMinElapsed] = useState(false);
  const [fading, setFading] = useState(false);

  useEffect(() => {
    const reduced =
      typeof window !== 'undefined' &&
      window.matchMedia &&
      window.matchMedia('(prefers-reduced-motion: reduce)').matches;
    const t = window.setTimeout(() => setMinElapsed(true), reduced ? 320 : MIN_SPLASH_MS);
    return () => window.clearTimeout(t);
  }, []);

  useEffect(() => {
    if (!minElapsed || !ready) return;
    setFading(true);
    const t = window.setTimeout(onDone, FADE_OUT_MS);
    return () => window.clearTimeout(t);
  }, [minElapsed, ready, onDone]);

  const isDark = resolvedTheme !== 'light';
  const shades = isDark ? MOBIUS_DARK_SHADES : MOBIUS_LIGHT_SHADES;

  return (
    <div
      aria-label="Starting Mobius"
      className={`fixed inset-0 z-[100] flex flex-col items-center justify-center select-none transition-all duration-[380ms] ease-[cubic-bezier(0.16,1,0.3,1)] ${
        fading ? 'opacity-0 scale-[1.018] pointer-events-none' : 'opacity-100 scale-100'
      }`}
      style={{
        backgroundColor: isDark ? '#121214' : '#F2F4F8',
        backgroundImage: isDark
          ? 'radial-gradient(circle at 50% 45%, rgba(255,255,255,0.045) 0%, rgba(18,18,20,0) 56%)'
          : 'radial-gradient(circle at 50% 45%, rgba(74,108,247,0.05) 0%, rgba(242,244,248,0) 56%)',
      }}
    >
      {/* Subtle architectural pixel dot field */}
      <div
        className="pointer-events-none absolute inset-0"
        style={{
          backgroundImage: isDark
            ? 'radial-gradient(rgba(255,255,255,0.075) 1px, transparent 1px)'
            : 'radial-gradient(rgba(9,9,11,0.075) 1px, transparent 1px)',
          backgroundSize: '28px 28px',
          maskImage: 'radial-gradient(circle at 50% 48%, black 0%, transparent 64%)',
          WebkitMaskImage: 'radial-gradient(circle at 50% 48%, black 0%, transparent 64%)',
        }}
      />

      <div className="relative flex flex-col items-center">
        <div className="relative w-[144px] h-[144px] mobius-splash-tile">
          <svg
            viewBox="24 24 976 976"
            className="w-full h-full"
            fill="none"
            xmlns="http://www.w3.org/2000/svg"
            shapeRendering="crispEdges"
          >
            {MOBIUS_PIXELS.map(([x, y, size, shade, phase], idx) => (
              <rect
                key={idx}
                x={x}
                y={y}
                width={size}
                height={size}
                rx={size * 0.14}
                fill={shades[shade]}
                className="mobius-splash-pixel"
                style={{
                  animationDelay: `${Math.round(phase * 860 + 70)}ms`,
                }}
              />
            ))}
          </svg>
        </div>
      </div>
    </div>
  );
};
