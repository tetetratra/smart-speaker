import React, { useState } from 'react'
import type { Display, DeviceFeature, DeviceRoutes } from '../conversation/protocol'
import { readDisplayName, saveDisplayName } from './displayName'
import './DisplaySelect.css'

// 機能ごとの端末と自動選択順を一つの表で表示する。この端末の名前もここで登録する。
// 一覧は /ws/chat で届くので、接続していない間は選べない。名前は接続していなくても保存でき、次の接続から使われる。
export function DisplaySelect(props: {
  displays: Display[]
  routes?: DeviceRoutes
  error?: string
  onSelect: (feature:DeviceFeature, id:string) => void
  onRename: (name: string) => void
}) {
  const { displays, routes, error, onSelect, onRename } = props
  const [name, setName] = useState(readDisplayName)
  const self = routes?.devices.find(device => device.self) ?? displays.find(display => display.self)
  const save = (event: React.FormEvent) => {
    event.preventDefault()
    saveDisplayName(name)
    setName(name.trim())
    onRename(name.trim())
  }
  return (
    <div className="display-select">
      <div className="device-matrix-scroll">
        <table className="device-matrix">
          <thead><tr><th scope="col">機能</th><th scope="col">自動</th>
            {routes?.devices.map(device => <th key={device.id} scope="col">{device.name}{device.self && <small>この端末</small>}</th>)}
          </tr></thead>
          <tbody>{([
            ['voice', 'マイク／スピーカー'],
            ['screen', '画面キャプチャ'],
            ['browser', 'ブラウザ操作'],
            ['camera', 'カメラ（未対応）'],
          ] as const).map(([feature,label]) => {
            const route = routes?.features[feature]
            return <tr key={feature}>
              <th scope="row">{label}</th>
              <td><input type="radio" name={feature} aria-label={label+' 自動'} checked={!route?.selected} disabled={!routes || feature==='camera'} onChange={() => onSelect(feature,'')} /></td>
              {routes?.devices.map(device => {
                const priority = device.priorities[feature]
                return <td key={device.id}><label className="device-radio">
                  <input type="radio" name={feature} aria-label={label+' '+device.name} checked={route?.selected === device.id} disabled={priority===undefined} onChange={() => onSelect(feature,device.id)} />
                  {priority !== undefined && <small className="device-priority" aria-label={`優先度 ${priority}`}>{priority}</small>}
                </label></td>
              })}
            </tr>
          })}</tbody>
        </table>
      </div>
      {error && <div role="alert" className="error-banner">{error}</div>}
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
