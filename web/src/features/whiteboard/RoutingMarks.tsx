import React from 'react'
import type { ConversationRouting } from '../conversation/protocol'
import { activeRoutingMarks, routingMarks } from './routing'
import './RoutingMarks.css'

type Mark = (typeof routingMarks)[number]

function Glyph({ mark }: { mark: Mark }) {
  return <svg aria-hidden="true" viewBox="0 0 20 20" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round">
    <path d={mark.path} />
  </svg>
}

export function RoutingMarks({ routing }: { routing?: ConversationRouting }) {
  return <span className="history-routing-marks">
    {activeRoutingMarks(routing).map(mark =>
      <span key={mark.key} role="img" aria-label={mark.label} title={mark.label}
        style={{ gridColumn: routingMarks.indexOf(mark) + 1 }}>
        <Glyph mark={mark} />
      </span>
    )}
  </span>
}

export function RoutingLegend() {
  return <p className="history-routing-legend" aria-label="会話履歴の印">
    {routingMarks.map(mark => <span key={mark.key}><Glyph mark={mark} />{mark.label}</span>)}
    <span>印がない項目は無効または記録なし</span>
  </p>
}
