import React, { useEffect, useState } from 'react'
import { PageLayout } from '../../shared/ui/PageLayout'
import { deleteAction, listActions, saveAction, type Action } from './api'
import './ActionScreen.css'

type Editor = { id?: string; name: string; description: string; parameters: string; script: string; ai_callable: boolean }
const newEditor = (): Editor => ({ name: '', description: '', parameters: '{\n  "type": "object",\n  "properties": {},\n  "additionalProperties": false\n}', script: 'return {};', ai_callable: false })

// 開いたときと「更新」を押したときに、内蔵と自作のアクションを取得する。
export function ActionScreen({ onBack }: { onBack: () => void }) {
  const [actions, setActions] = useState<Action[]>([])
  const [revision, setRevision] = useState(0)
  const [error, setError] = useState('')
  const [pending, setPending] = useState(false)
  const [editor, setEditor] = useState<Editor>()
  useEffect(() => {
    const controller = new AbortController()
    listActions(controller.signal).then(data => {
      if (!controller.signal.aborted) { setActions(data.actions); setError('') }
    }).catch(err => { if (!controller.signal.aborted) setError(err instanceof Error ? err.message : 'アクションを取得できませんでした') })
    return () => controller.abort()
  }, [revision])
  const mutate = async (operation: () => Promise<void>) => {
    setPending(true)
    try { await operation(); setEditor(undefined); setError(''); setRevision(value => value + 1) }
    catch (err) { setError(err instanceof Error ? err.message : 'アクションを更新できませんでした') }
    finally { setPending(false) }
  }
  const patch = (changes: Partial<Editor>) => setEditor(value => value ? { ...value, ...changes } : value)
  return <PageLayout key={editor ? 'detail' : 'list'} onBack={onBack}>
    <section className="actions-view" aria-label="アクション">
      <div className="actions-header">
        <h1>{editor ? (editor.id ? 'アクションを編集' : 'アクションを追加') : 'アクション'}</h1>
        {!editor && <button disabled={pending} onClick={() => setRevision(value => value + 1)}>更新</button>}
        {!editor && <button disabled={pending} onClick={() => setEditor(newEditor())}>追加</button>}
      </div>
      {!editor && <p>スケジュールやほかのアクションから、名前を指定して呼び出せます。自作アクションは編集と削除ができます。</p>}
      {error && <p role="alert" className="actions-error">{error}</p>}
      {editor && <form className="action-card action-editor" onSubmit={event => {
        event.preventDefault()
        try {
          const parameters: unknown = JSON.parse(editor.parameters)
          if (!parameters || typeof parameters !== 'object' || Array.isArray(parameters)) throw new Error('引数定義はJSONオブジェクトで指定してください')
          void mutate(() => saveAction({ name: editor.name, description: editor.description, parameters: parameters as Record<string, unknown>, script: editor.script, ai_callable: editor.ai_callable }, editor.id))
        } catch (err) { setError(err instanceof Error ? err.message : '引数定義のJSONを確認してください') }
      }}>
        <label>関数名<input required maxLength={64} value={editor.name} onChange={event => patch({ name: event.currentTarget.value })} /></label>
        <label>説明<textarea required rows={3} value={editor.description} onChange={event => patch({ description: event.currentTarget.value })} /></label>
        <label>引数定義（JSON Schema）<textarea required className="action-code" rows={8} value={editor.parameters} onChange={event => patch({ parameters: event.currentTarget.value })} /></label>
        <label>処理（JavaScript）<textarea required className="action-code" rows={8} value={editor.script} onChange={event => patch({ script: event.currentTarget.value })} /></label>
        <p>引数は <code>args</code> で受け取り、JSONオブジェクトを <code>return</code> します。他のアクションは <code>set_whiteboard({'{ content: args.text }'})</code> のように直接呼びます。</p>
        <label className="action-checkbox"><input type="checkbox" checked={editor.ai_callable} onChange={event => patch({ ai_callable: event.currentTarget.checked })} />頭脳AIから直接呼べるようにする</label>
        <p>オフでも、スケジュールやほかのアクションからは呼び出せます。名前を変更した場合は、呼び出し元のスクリプトも更新してください。</p>
        <div className="action-buttons">
          {editor.id && <button type="button" disabled={pending} onClick={() => {
            if (window.confirm(`「${editor.name}」を削除しますか？ 呼び出し元のスクリプトは自動では変更されません。`)) void mutate(() => deleteAction(editor.id!))
          }}>削除</button>}
          <button type="button" disabled={pending} onClick={() => setEditor(undefined)}>一覧に戻る</button>
          <button disabled={pending}>{pending ? '保存中…' : '保存'}</button>
        </div>
      </form>}
      {!editor && <ul className="actions-list">
        {[...actions].sort((a, b) => Number(a.kind === 'custom') - Number(b.kind === 'custom') || a.name.localeCompare(b.name, 'ja')).map(action => <li className="action-card" key={action.id}>
          <div className="action-title"><h2>{action.name}</h2>
            <span className={`action-badge ${action.kind}`}>{action.kind === 'custom' ? '自作ツール' : '内蔵ツール'}</span>
            <span className={`action-badge ${action.ai_callable ? 'callable' : 'restricted'}`}>{action.ai_callable ? '頭脳AIから直接呼び出し可能' : action.kind === 'builtin' ? '名前の重複により実行できません' : 'スクリプトからのみ呼び出し可能'}</span>
          </div>
          <details><summary>説明と引数定義{action.kind === 'custom' ? '、処理' : ''}</summary>
            <p className="action-description">{action.description}</p>
            <pre>{JSON.stringify(action.parameters, null, 2)}</pre>
            {action.kind === 'custom' && <pre>{action.script}</pre>}
          </details>
          {action.kind === 'custom' && <div className="action-buttons">
            <button disabled={pending} onClick={() => setEditor({ ...action, parameters: JSON.stringify(action.parameters, null, 2) })}>編集</button>
          </div>}
        </li>)}
      </ul>}
    </section>
  </PageLayout>
}
