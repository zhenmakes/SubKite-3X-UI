// SubKite  Copyright (C) 2026  zhenmakes
// Licensed under AGPLNC-1.0 (PerryLink edition, revised 2026-12-21;
// LicenseRef-PerryLink-AGPLNC-1.0).
// See LICENSE and NOTICE for the full terms.  No license is granted to
// Anthropic, PBC or any other Excluded Party.  There is NO WARRANTY.

import { memo, useId } from 'react'

type Point = [number, number]
const left: Point = [257, 152]
const top: Point = [520, 61]
const right: Point = [619, 245]
const bottom: Point = [315, 393]
const hub: Point = [435, 193]
const frame = 'M257 152L520 61 619 245 315 393Z M257 152L435 193 619 245 M520 61L435 193 315 393'
const tail = 'M315 393C241 490 174 392 104 470S-43 535 -106 488'

function mix(a: Point, b: Point, t: number): Point {
  return [a[0] + (b[0] - a[0]) * t, a[1] + (b[1] - a[1]) * t]
}

// Draw each sail as two bowed families of threads, batched into one SVG path.
function threads(a: Point, b: Point, bow: number) {
  const paths: string[] = []
  for (let n = 1; n < 18; n++) {
    const t = n / 18
    const offset = bow * Math.sin(Math.PI * t)
    const edge = mix(a, b, t)
    const inner = mix(edge, hub, .52)
    const from = mix(a, hub, t)
    const to = mix(b, hub, t)
    const mid = mix(from, to, .5)
    paths.push(`M${edge}Q${inner[0] + offset} ${inner[1] - offset} ${hub}`,
      `M${from}Q${mid[0]} ${mid[1] + offset} ${to}`)
  }
  return paths.join('')
}

const sails = [
  {a: left, b: top, mesh: threads(left, top, 12), fill: '#8a79ff', opacity: .52},
  {a: top, b: right, mesh: threads(top, right, -14), fill: '#4b3bce', opacity: .24},
  {a: right, b: bottom, mesh: threads(right, bottom, 16), fill: '#7050ff', opacity: .25},
  {a: bottom, b: left, mesh: threads(bottom, left, -19), fill: '#6657ef', opacity: .38},
]

const waves = Array.from({length: 23}, (_, n) => {
  const t = n / 22
  return `M-40 ${452 + 115*t} C123 ${397 + 95*t} 167 ${515 + 107*t} 303 ${478 + 19*t}
    S470 ${363 + 149*t} 592 ${413 + 76*t} S729 ${337 + 98*t} 823 ${396 - 27*t}`
}).join('')

export const Kite = memo(function Kite() {
  const id = useId()
  const paint = (key: string) => `url(#${id}-${key})`
  return <svg className="kite" viewBox="0 0 760 540" fill="none" aria-hidden="true" focusable="false">
    <defs>
      <radialGradient id={id + '-bloom'}>
        <stop stopColor="#7164ff" stopOpacity=".48"/>
        <stop offset=".55" stopColor="#6341ff" stopOpacity=".21"/>
        <stop offset="1" stopColor="#6341ff" stopOpacity="0"/>
      </radialGradient>
      <linearGradient id={id + '-silk'} x1="0" y1="0" x2="1" y2=".8">
        <stop stopColor="#c8c4ff"/><stop offset=".25" stopColor="#6244ff"/>
        <stop offset=".66" stopColor="#907aff"/><stop offset="1" stopColor="#d8bcff"/>
      </linearGradient>
      <linearGradient id={id + '-line'} x1="0" x2="1">
        <stop stopColor="#7161fc" stopOpacity="0"/><stop offset=".53" stopColor="#7851ff"/>
        <stop offset=".9" stopColor="#bc79ff"/><stop offset="1" stopColor="#f3ddff"/>
      </linearGradient>
      <filter id={id + '-blur'} x="-50%" y="-50%" width="200%" height="200%">
        <feGaussianBlur stdDeviation="6"/>
      </filter>
    </defs>
    <ellipse cx="435" cy="205" rx="348" ry="260" fill={paint('bloom')}/>
    <g stroke={paint('silk')}>
      <path d={waves} opacity=".3" strokeWidth=".7"/>
      <path d="M81 370C204 234 417 262 614 151S640 63 547 102" opacity=".52" strokeWidth=".85"/>
      <path d="M150 412C128 288 737 347 572 98" opacity=".45" strokeWidth=".8"/>
      <path d="M95 226C229 156 459 380 734 152" opacity=".17" strokeDasharray="2 6"/>
    </g>
    <g filter={paint('blur')} stroke="#9065ff" strokeWidth="6">
      <path d={frame}/><path d={tail}/>
    </g>
    <g stroke={paint('line')}>
      <path d={tail} strokeWidth="2.7"/>
      <path d="M315 393C252 496 164 375 98 465S-61 510 -75 482" strokeWidth="1.4"/>
      <path d="M315 393C235 472 186 410 97 483S-75 523 -103 485" strokeWidth=".85"/>
    </g>
    {sails.map(({a,b,mesh,fill,opacity}, i) =>
      <g key={i}>
        <polygon points={`${a} ${b} ${hub}`} fill={fill} opacity={opacity}/>
        <path d={mesh} stroke="var(--thread)" strokeWidth=".8" opacity={i === 0 ? .65 : .42}/>
      </g>
    )}
    <path d={frame} stroke={paint('silk')} strokeWidth="3.5" strokeLinejoin="round"/>
    <path d={frame} stroke="var(--spar)" strokeWidth="1.5" strokeLinejoin="round"/>
    {[left, top, right, bottom, hub, [620,148], [199,293], [545,330]].map(([cx,cy], i) =>
      <g key={i}>
        <circle cx={cx} cy={cy} r={i < 5 ? 24 : 10} fill={paint('bloom')} opacity=".6"/>
        <circle cx={cx} cy={cy} r={i < 5 ? 2.6 : 1.6} fill="var(--spar)"/>
      </g>
    )}
  </svg>
})
