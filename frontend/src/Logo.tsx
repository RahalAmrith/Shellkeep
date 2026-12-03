// Shellkeep mark: a castle keep with a terminal prompt in its doorway. Same drawing as Docs/brand/logo.svg.
import { useId } from "react";

export function Logo({ size = 28, className }: { size?: number; className?: string }) {
  const id = useId().replace(/:/g, "");
  return (<svg className={className} width={size} height={size} viewBox="100 100 824 824" role="img" aria-label="Shellkeep">
    <defs>
      <linearGradient id={`bg${id}`} x1="0" y1="0" x2="1" y2="1"><stop offset="0" stopColor="#4f7cff" /><stop offset="1" stopColor="#8a5cff" /></linearGradient>
      <linearGradient id={`tw${id}`} x1="0" y1="0" x2="0" y2="1"><stop offset="0" stopColor="#fff" /><stop offset="1" stopColor="#e6e9ff" /></linearGradient>
      <mask id={`cut${id}`} maskUnits="userSpaceOnUse" x="0" y="0" width="1024" height="1024">
        <rect width="1024" height="1024" fill="#fff" />
        <path d="M432 760 V600 a80 80 0 0 1 160 0 V760 Z" fill="#000" />
        <rect x="501" y="440" width="22" height="84" rx="11" fill="#000" />
      </mask>
    </defs>
    <rect x="100" y="100" width="824" height="824" rx="190" fill={`url(#bg${id})`} />
    <g mask={`url(#cut${id})`} fill={`url(#tw${id})`}>
      <rect x="352" y="400" width="320" height="372" rx="6" /><rect x="322" y="346" width="380" height="74" rx="8" />
      <rect x="322" y="268" width="62" height="86" rx="6" /><rect x="428" y="268" width="62" height="86" rx="6" />
      <rect x="534" y="268" width="62" height="86" rx="6" /><rect x="640" y="268" width="62" height="86" rx="6" />
      <rect x="316" y="760" width="392" height="38" rx="10" />
    </g>
    <g fill="none" stroke="#fff" strokeWidth="20" strokeLinecap="round" strokeLinejoin="round"><path d="M478 646 L508 676 L478 706" /><path d="M526 708 H562" /></g>
  </svg>);
}
