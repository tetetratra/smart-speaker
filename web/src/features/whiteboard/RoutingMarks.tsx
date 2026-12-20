import React from 'react'
import type { HistoryEntry } from './history'
import { activeRoutingMarks, routingMarks } from './routing'
import './RoutingMarks.css'

type Mark = (typeof routingMarks)[number]

function markHelp(mark: Mark) {
  return 'help' in mark ? mark.help : undefined
}

function Glyph({ mark }: { mark: Mark }) {
  return <svg aria-hidden="true" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round">
    <path d={mark.path} />
  </svg>
}

export function RoutingMarks({ entry }: { entry: HistoryEntry }) {
  return <span className="history-routing-marks">
    {activeRoutingMarks(entry).map(mark =>
      <span key={mark.key} role="img" aria-label={mark.label} aria-description={markHelp(mark)} title={markHelp(mark) ?? mark.label}
        style={{ gridColumn: routingMarks.indexOf(mark) + 1 }}>
        <Glyph mark={mark} />
      </span>
    )}
  </span>
}

export function RoutingLegend() {
  return <p className="history-routing-legend" aria-label="会話履歴の印">
    {routingMarks.map(mark => <span key={mark.key} title={markHelp(mark)}><Glyph mark={mark} />{mark.label}</span>)}
    <span>印がない項目は無効または記録なし</span>
  </p>
}
