import React, { useState } from 'react'
import type { Display } from '../conversation/protocol'
import { readDisplayName, saveDisplayName } from './displayName'
import './DisplaySelect.css'

// 会話の音声（マイク入力と読み上げ）を受け持つ端末を、接続中の端末から選ぶ。この端末の名前もここで登録する。
// 一覧は /ws/chat で届くので、接続していない間は選べない。名前は接続していなくても保存でき、次の接続から使われる。
export function DisplaySelect(props: {
  displays: Display[]
  onSelect: (name: string) => void
  onRename: (name: string) => void
}) {
  const { displays, onSelect, onRename } = props
  const [name, setName] = useState(readDisplayName)
  const active = displays.find((display) => display.active)
  const self = displays.find((display) => display.self)
  const save = (event: React.FormEvent) => {
    event.preventDefault()
    saveDisplayName(name)
    setName(name.trim())
    onRename(name.trim())
  }
  return (
    <div className="display-select">
      <select
        aria-label="会話する端末"
        value={active?.name ?? ''}
        disabled={displays.length === 0}
        onChange={(event) => onSelect(event.currentTarget.value)}
      >
        {displays.length === 0 && <option value="">接続すると選べます</option>}
        {displays.map((display) => (
          <option key={display.name} value={display.name}>
            {display.name}{display.self ? '（この端末）' : ''}
          </option>
        ))}
      </select>
      <form className="display-select-name" onSubmit={save}>
        <input
          aria-label="この端末の名前"
          value={name}
          placeholder={self?.name ?? '未登録なら機種名を使います'}
          onChange={(event) => setName(event.currentTarget.value)}
        />
        <button type="submit" className="live-admin-btn">名前を保存</button>
      </form>
    </div>
  )
}
