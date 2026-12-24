import React, { useEffect, useState } from 'react'
import { PageLayout } from '../../shared/ui/PageLayout'
import { deleteAction, executeAction, listActions, saveAction, type Action } from './api'
import { filterActions, filtersFromSearch, searchWithFilters, parseTags, tagsFromActions, type ActionAIFilter, type ActionFilters, type ActionKindFilter } from './filter'
import { needsArguments } from './arguments'
import { executableActions } from './availability'
import { ActionRunDialog, type Execution } from './ActionRunDialog'
import './ActionScreen.css'

type Editor = { id?: string; name: string; description: string; short_description: string; tagText: string; parameters: string; script: string; ai_callable: boolean }
const newEditor = (): Editor => ({ name: '', description: '', short_description: '', tagText: '', parameters: '{\n  "type": "object",\n  "properties": {},\n  "additionalProperties": false\n}', script: 'return {};', ai_callable: false })

// 開いたときと「更新」を押したときに、内蔵と自作のアクションを取得する。
export function ActionScreen({ onBack }: { onBack: () => void }) {
  const [actions, setActions] = useState<Action[]>([])
  const [revision, setRevision] = useState(0)
  const [error, setError] = useState('')
  const [pending, setPending] = useState(false)
  const [editor, setEditor] = useState<Editor>()
  const [filters, setFilters] = useState<ActionFilters>(() => filtersFromSearch(window.location.search))
  const [execution, setExecution] = useState<Execution>()
  const patchFilters = (changes: Partial<ActionFilters>) => {
    const next = { ...filters, ...changes }
    const url = new URL(window.location.href)
    url.search = searchWithFilters(url.search, next)
    window.history.replaceState(window.history.state, '', url)
    setFilters(next)
  }
  useEffect(() => {
    const restore = () => setFilters(filtersFromSearch(window.location.search))
    window.addEventListener('popstate', restore)
    return () => window.removeEventListener('popstate', restore)
  }, [])
  const visibleActions = filterActions(actions, filters.query, filters.kind, filters.tag, filters.ai)
  const executableIDs = new Set(executableActions(actions).map(action => action.id))
  const tags = tagsFromActions(actions)
  if (filters.tag && !tags.includes(filters.tag)) tags.push(filters.tag)
  const run = async (action: Action, args: Record<string, unknown>) => {
    setExecution({ action, status: 'running' })
    try {
      const { result } = await executeAction(action.id, args)
      setExecution({ action, status: 'done', result })
      setRevision(value => value + 1)
    } catch (err) {
      setExecution({ action, status: 'failed', error: err instanceof Error ? err.message : 'アクションを実行できませんでした' })
    }
  }
  const requestRun = (action: Action) => {
    if (needsArguments(action.parameters)) setExecution({ action, status: 'input' })
    else void run(action, {})
  }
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
      {!editor && <>
        {tags.length > 0 && <div className="action-tag-filters" aria-label="タグで絞り込み">
          <button type="button" aria-pressed={!filters.tag} onClick={() => patchFilters({ tag: '' })}>すべて</button>
          {tags.map(tag => <button type="button" key={tag} aria-pressed={filters.tag === tag} onClick={() => patchFilters({ tag: filters.tag === tag ? '' : tag })}>{tag}</button>)}
        </div>}
        <div className="actions-filters">
          <input type="search" aria-label="名前・説明で絞り込み" placeholder="名前・説明" value={filters.query} onChange={event => patchFilters({ query: event.currentTarget.value })} />
          <select aria-label="種類で絞り込み" value={filters.kind} onChange={event => patchFilters({ kind: event.currentTarget.value as ActionKindFilter })}>
            <option value="all">全種類</option>
            <option value="custom">自作</option>
            <option value="builtin">内蔵</option>
          </select>
          <select aria-label="AI可否で絞り込み" value={filters.ai} onChange={event => patchFilters({ ai: event.currentTarget.value as ActionAIFilter })}>
            <option value="all">AI可否</option>
            <option value="callable">AI可</option>
            <option value="restricted">AI不可</option>
          </select>
        </div>
      </>}
      {error && <p role="alert" className="actions-error">{error}</p>}
      {editor && <form className="action-card action-editor" onSubmit={event => {
        event.preventDefault()
        try {
          const parameters: unknown = JSON.parse(editor.parameters)
          if (!parameters || typeof parameters !== 'object' || Array.isArray(parameters)) throw new Error('引数定義はJSONオブジェクトで指定してください')
          void mutate(() => saveAction({ name: editor.name, description: editor.description, short_description: editor.short_description, tags: parseTags(editor.tagText), parameters: parameters as Record<string, unknown>, script: editor.script, ai_callable: editor.ai_callable }, editor.id))
        } catch (err) { setError(err instanceof Error ? err.message : '引数定義のJSONを確認してください') }
      }}>
        <label>関数名<input required maxLength={64} value={editor.name} onChange={event => patch({ name: event.currentTarget.value })} /></label>
        <label>簡潔な説明<input value={editor.short_description} onChange={event => patch({ short_description: event.currentTarget.value })} placeholder="例：帰宅時の照明・暖房を調整する" /></label>
        <label>タグ（1行に1つ）<textarea rows={3} value={editor.tagText} onChange={event => patch({ tagText: event.currentTarget.value })} placeholder="例：家電" /></label>
        <label>説明<textarea required rows={3} value={editor.description} onChange={event => patch({ description: event.currentTarget.value })} /></label>
        <label>引数定義（JSON Schema）<textarea required className="action-code" rows={8} value={editor.parameters} onChange={event => patch({ parameters: event.currentTarget.value })} /></label>
        <label>処理（JavaScript）<textarea required className="action-code" rows={8} value={editor.script} onChange={event => patch({ script: event.currentTarget.value })} /></label>
        <p>引数は <code>args</code> で受け取り、JSONオブジェクトを <code>return</code> します。他のアクションは <code>set_whiteboard({'{ content: args.text }'})</code> のように直接呼びます。</p>
        <label className="action-checkbox"><input type="checkbox" checked={editor.ai_callable} onChange={event => patch({ ai_callable: event.currentTarget.checked })} />頭脳AIから直接呼べるようにする</label>
        <p>オフでも、画面、スケジュールやほかのアクションからは呼び出せます。名前を変更した場合は、呼び出し元のスクリプトも更新してください。</p>
        <div className="action-buttons">
          {editor.id && <button type="button" disabled={pending} onClick={() => {
            if (window.confirm(`「${editor.name}」を削除しますか？ 呼び出し元のスクリプトは自動では変更されません。`)) void mutate(() => deleteAction(editor.id!))
          }}>削除</button>}
          <button type="button" disabled={pending} onClick={() => setEditor(undefined)}>一覧に戻る</button>
          <button disabled={pending}>{pending ? '保存中…' : '保存'}</button>
        </div>
      </form>}
      {!editor && visibleActions.length === 0 && actions.length > 0 && <p>該当するアクションはありません</p>}
      {!editor && <ul className="actions-list">
        {visibleActions.map(action => <li className="action-card action-list-card" key={action.id}>
          <details>
            <summary className="action-title">
              <span className="action-label">
                <span className="action-name" title={action.name}>{action.name}</span>
                <span className="action-line-description" title={action.short_description || action.description}>{action.short_description || action.description}</span>
              </span>
              <span className={`action-badge ${action.kind}`} title={action.kind === 'custom' ? '自作ツール' : '内蔵ツール'}>{action.kind === 'custom' ? '自作' : '内蔵'}</span>
              <span className={`action-badge ${!action.name_conflict && action.ai_callable ? 'callable' : 'restricted'}`} title={action.name_conflict ? '名前の重複により実行できません' : action.ai_callable ? '頭脳AIから直接呼び出し可能' : '画面・スクリプトから呼び出し可能'}>{action.name_conflict ? '重複' : action.ai_callable ? 'AI可' : 'AI不可'}</span>
            </summary>
            <div className="action-details">
              {action.short_description && <p>{action.short_description}</p>}
              {(action.tags ?? []).length > 0 && <div className="action-tags">{action.tags.map(tag => <span className="action-tag" key={tag}>{tag}</span>)}</div>}
              <p className="action-description">{action.description}</p>
              <pre>{JSON.stringify(action.parameters, null, 2)}</pre>
              {action.kind === 'custom' && <pre>{action.script}</pre>}
              {action.kind === 'custom' && <div className="action-buttons">
                <button disabled={pending} onClick={() => setEditor({ ...action, short_description: action.short_description ?? '', tagText: (action.tags ?? []).join('\n'), parameters: JSON.stringify(action.parameters, null, 2) })}>編集</button>
              </div>}
            </div>
          </details>
          <button className="action-run-button" type="button" disabled={pending || !!execution || !executableIDs.has(action.id)} aria-label={`${action.name} を実行`} onClick={() => requestRun(action)}>実行</button>
        </li>)}
      </ul>}
      {execution && <ActionRunDialog execution={execution} onExecute={args => void run(execution.action, args)} onClose={() => setExecution(undefined)} />}
    </section>
  </PageLayout>
}
