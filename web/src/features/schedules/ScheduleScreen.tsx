import React, { useEffect, useState } from 'react'
import { PageLayout } from '../../shared/ui/PageLayout'
import { listActions, type Action } from '../actions/api'
import { scheduleActions, actionDisplayDescription } from '../actions/schedule'
import { HTTPError } from '../../shared/backend'
import { createSchedule, deleteSchedule, listSchedules, testSchedule, updateSchedule, type TriggerSource, type Schedule, type ScheduleSpec } from './api'
import { compareSchedules, describeTrigger, triggerKind } from './trigger'
import './ScheduleScreen.css'

// スケジュールを一覧・追加・編集・削除する画面。開いたときと「更新」を押したときに一覧を取得する。
export function ScheduleScreen({ onBack }: { onBack: () => void }) {
  const [schedules, setSchedules] = useState<Schedule[]>([])
  const [actions, setActions] = useState<Action[]>([])
  const [sources, setSources] = useState<TriggerSource[]>([])
  const [error, setError] = useState('')
  const [revision, setRevision] = useState(0)
  const [pending, setPending] = useState(false)
  const [editor, setEditor] = useState<{ id?: string; spec: ScheduleSpec }>()
  const [tester, setTester] = useState<{ schedule: Schedule; eventJSON: string }>()
  useEffect(() => {
    const controller = new AbortController()
    Promise.all([listSchedules(controller.signal), listActions(controller.signal)])
      .then(([data, actionData]) => {
        if (controller.signal.aborted) return
        setSchedules(data.schedules)
        setSources(data.sources)
        setActions(actionData.actions)
        setError('')
      })
      .catch((err) => {
        if (!controller.signal.aborted) setError(err instanceof Error ? err.message : 'スケジュールを取得できませんでした')
      })
    return () => controller.abort()
  }, [revision])
  const mutate = async (operation: () => Promise<void>) => {
    setPending(true)
    try {
      await operation()
      setError('')
      setEditor(undefined)
      setTester(undefined)
      setRevision(value => value + 1)
    } catch (err) {
      setError(err instanceof Error ? err.message : 'スケジュールを更新できませんでした')
    } finally {
      setPending(false)
    }
  }
  const save = (target: { id?: string; spec: ScheduleSpec }) => {
    const { id, spec } = target
    void mutate(() => id ? updateSchedule(id, spec) : createSchedule(spec))
  }
  const eligibleActions = scheduleActions(actions)
  const describeAction = (id: string) => {
    const action = actions.find(a => a.id === id)
    return action ? actionDisplayDescription(action) : `未登録のアクション（${id}）`
  }
  const remove = (schedule: Schedule) => {
    if (window.confirm(`「${describeAction(schedule.action_id)}」を削除しますか？`)) void mutate(() => deleteSchedule(schedule.id))
  }
  const runTest = async (schedule: Schedule, event?: Record<string, unknown>) => {
    setPending(true)
    setError('')
    try {
      await testSchedule(schedule.id, event)
      setTester(undefined)
    } catch (err) {
      // 実行後の失敗（500）はホワイトボードに記録される。入力や通信の失敗は、この画面で直せるように表示する。
      if (err instanceof HTTPError && err.status === 500) setTester(undefined)
      else setError(err instanceof Error ? err.message : 'スケジュールのテストを開始できませんでした')
    } finally {
      setPending(false)
    }
  }
  const startTest = (schedule: Schedule) => {
    if (schedule.trigger.source) {
      setTester({ schedule, eventJSON: JSON.stringify({ source: schedule.trigger.source, ...(schedule.trigger.title ? { title: schedule.trigger.title } : {}), metadata: {} }, null, 2) })
    } else {
      void runTest(schedule)
    }
  }
  const patchSpec = (changes: Partial<ScheduleSpec>) => setEditor(previous => previous ? { ...previous, spec: { ...previous.spec, ...changes } } : previous)
  return (
    <PageLayout key={editor ? (tester ? 'test' : 'detail') : 'list'} onBack={onBack}>
      <section aria-label="スケジュール" className="schedules-view">
        <div className="schedules-header">
          <h1>{editor ? (editor.id ? 'スケジュールを編集' : 'スケジュールを追加') : 'スケジュール'}</h1>
          {!editor && <button className="schedule-btn plain" onClick={() => setRevision(value => value + 1)}>更新</button>}
          {!editor && <button className="schedule-btn primary" onClick={() => setEditor({ spec: { action_id: '', trigger: { cron: '0 8 * * 1-5', timezone: 'Asia/Tokyo' } } })}>追加</button>}
        </div>
        {editor?.id && <p className="schedules-hint">テストは紐付けたアクションを今すぐ実行します。家電操作や音声通知も実行されます。次回の実行日時は変わりません。</p>}
        {error && <p role="alert" className="schedule-error">{error}</p>}
        {tester && <form className="schedule-card schedule-editor" onSubmit={event => {
          event.preventDefault()
          try {
            const payload: unknown = JSON.parse(tester.eventJSON)
            if (!payload || typeof payload !== 'object' || Array.isArray(payload)) throw new Error('イベントはJSONオブジェクトで入力してください')
            void runTest(tester.schedule, payload as Record<string, unknown>)
          } catch (err) {
            setError(err instanceof Error ? err.message : '有効なJSONを入力してください')
          }
        }}>
          <strong>「{describeAction(tester.schedule.action_id)}」をテスト</strong>
          <label>テスト用イベント（metadataに場所や温度などの条件を入力）<textarea required className="schedule-script-input" rows={8} value={tester.eventJSON} onChange={event => setTester({ ...tester, eventJSON: event.currentTarget.value })} /></label>
          <div className="schedule-actions end">
            <button type="button" className="schedule-btn plain" disabled={pending} onClick={() => setTester(undefined)}>キャンセル</button>
            <button className="schedule-btn primary" disabled={pending}>{pending ? '実行中…' : 'テスト実行'}</button>
          </div>
        </form>}
        {editor && <form className="schedule-card schedule-editor" onSubmit={event => { event.preventDefault(); save(editor) }}>
          <label>実行のきっかけ<select value={triggerKind(editor.spec.trigger)} onChange={event => { const kind = event.currentTarget.value; patchSpec({ trigger: kind === 'cron' ? { cron: '0 8 * * 1-5', timezone: 'Asia/Tokyo' } : kind === 'source' ? { source: sources[0]?.name ?? '' } : { at: '' } }) }}><option value="cron">繰り返し（cron）</option><option value="at">日時指定（1回）</option><option value="source">記録が届いたとき</option></select></label>
          {triggerKind(editor.spec.trigger) === 'source' ? <><label>記録の種類<select required value={editor.spec.trigger.source ?? ''} onChange={event => patchSpec({ trigger: { source: event.currentTarget.value } })}>
            <option value="" disabled>選んでください</option>
            {sources.map(e => <option key={e.name} value={e.name}>{e.description}（{e.name}）</option>)}
            {editor.spec.trigger.source && !sources.some(e => e.name === editor.spec.trigger.source) && <option value={editor.spec.trigger.source}>使えない記録の種類（{editor.spec.trigger.source}）</option>}
          </select></label>
            <label>記録の見出し（任意・完全一致）<input value={editor.spec.trigger.title ?? ''} placeholder="空欄ならすべての見出し" onChange={event => patchSpec({ trigger: { ...editor.spec.trigger, title: event.currentTarget.value } })} /></label>
          </> : editor.spec.trigger.cron !== undefined ? <>
            <label>cron（分 時 日 月 曜日）<input required value={editor.spec.trigger.cron} onChange={event => patchSpec({ trigger: { ...editor.spec.trigger, cron: event.currentTarget.value } })} /></label>
            <label>タイムゾーン<input required value={editor.spec.trigger.timezone ?? 'Asia/Tokyo'} onChange={event => patchSpec({ trigger: { ...editor.spec.trigger, timezone: event.currentTarget.value } })} /></label>
          </> : <label>日時（例: 2026-11-10T08:00:00+09:00）<input required value={editor.spec.trigger.at ?? ''} onChange={event => patchSpec({ trigger: { at: event.currentTarget.value } })} /></label>}
          <label>実行するアクション<select required value={editor.spec.action_id} onChange={event => patchSpec({ action_id: event.currentTarget.value })}>
            <option value="" disabled>event引数を持つアクションを選んでください</option>
            {eligibleActions.map(a => <option key={a.id} value={a.id}>{actionDisplayDescription(a)}（{a.name}）</option>)}
            {editor.spec.action_id && !eligibleActions.some(a => a.id === editor.spec.action_id) && <option value={editor.spec.action_id} disabled>紐付けできないアクション（{describeAction(editor.spec.action_id)}）</option>}
          </select></label>
          <div className="schedule-actions end">
            {editor.id && <>
              <button type="button" className="schedule-btn plain" disabled={pending} onClick={() => startTest(schedules.find(schedule => schedule.id === editor.id)!)}>テスト</button>
              <button type="button" className="schedule-btn danger" disabled={pending} onClick={() => remove(schedules.find(schedule => schedule.id === editor.id)!)}>削除</button>
            </>}
            <button type="button" className="schedule-btn plain" disabled={pending} onClick={() => { setEditor(undefined); setTester(undefined); setError('') }}>一覧に戻る</button>
            <button className="schedule-btn primary" disabled={pending || !eligibleActions.some(a => a.id === editor.spec.action_id)}>保存</button>
          </div>
        </form>}
        {!editor && schedules.length === 0 && !error && <p className="schedules-hint">登録済みのスケジュールはありません</p>}
        {!editor && <ul className="schedules-list">
          {[...schedules].sort(compareSchedules).map(schedule => <li className="schedule-card" key={schedule.id}>
            <div className="schedule-row">
              <div className="schedule-main">
                <span className="schedule-meta">{describeTrigger(schedule)}</span>
                <h2 className="schedule-name">{describeAction(schedule.action_id)}</h2>
              </div>
              <div className="schedule-actions">
                <button className="schedule-btn edit" disabled={pending} onClick={() => setEditor({ id: schedule.id, spec: { action_id: schedule.action_id, trigger: { ...schedule.trigger } } })}>編集</button>
              </div>
            </div>
          </li>)}
        </ul>}
      </section>
    </PageLayout>
  )
}
