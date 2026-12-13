import React, { useEffect, useState } from 'react'
import { PageLayout } from '../../shared/ui/PageLayout'
import { createMemory, deleteMemory, listMemories, updateMemory, type Memory } from './api'
import './MemoryScreen.css'

function formatMemoryDate(value: string): string {
  const date = new Date(value)
  if (Number.isNaN(date.getTime())) return value
  return new Intl.DateTimeFormat('ja-JP', { dateStyle: 'medium', timeStyle: 'short' }).format(date)
}

// 一覧から追加・編集画面を開く。保存に成功したら一覧へ戻る。
export function MemoryScreen({ onBack }: { onBack: () => void }) {
  const [memories, setMemories] = useState<Memory[]>([])
  const [loading, setLoading] = useState(true)
  const [error, setError] = useState('')
  const [editor, setEditor] = useState<{ id?: string; content: string }>()
  const [pending, setPending] = useState(false)
  useEffect(() => {
    const controller = new AbortController()
    listMemories(controller.signal)
      .then(setMemories)
      .catch(err => { if (!controller.signal.aborted) setError(err instanceof Error ? err.message : 'メモリ一覧を取得できませんでした') })
      .finally(() => { if (!controller.signal.aborted) setLoading(false) })
    return () => controller.abort()
  }, [])
  const run = async (operation: () => Promise<void>) => {
    setPending(true)
    setError('')
    try { await operation(); setEditor(undefined) }
    catch (err) { setError(err instanceof Error ? err.message : 'メモリを保存できませんでした') }
    finally { setPending(false) }
  }
  const save = () => {
    if (!editor?.content.trim()) return
    void run(async () => {
      const memory = editor.id ? await updateMemory(editor.id, editor.content.trim()) : await createMemory(editor.content.trim())
      setMemories(previous => editor.id ? previous.map(item => item.id === memory.id ? memory : item) : [memory, ...previous])
    })
  }
  const remove = (memory: Memory) => {
    if (!window.confirm('このメモリを削除しますか？')) return
    void run(async () => {
      await deleteMemory(memory.id)
      setMemories(previous => previous.filter(item => item.id !== memory.id))
    })
  }
  return (
    <PageLayout key={editor ? 'detail' : 'list'} onBack={onBack}>
      {error && <div role="alert" className="error-banner">{error}</div>}
      <section className="panel">
        <div className="memory-header">
          <h1>{editor ? (editor.id ? 'メモリを編集' : 'メモリを追加') : 'メモリ'}</h1>
          {!editor && <button className="memory-btn primary" disabled={pending} onClick={() => setEditor({ content: '' })}>追加</button>}
        </div>
        {editor ? <form className="memory-new" onSubmit={event => { event.preventDefault(); save() }}>
          <label>メモリ文<textarea className="memory-textarea" required rows={8} value={editor.content} onChange={event => setEditor({ ...editor, content: event.currentTarget.value })} /></label>
          <div className="memory-item-actions">
            <button type="button" className="memory-btn" disabled={pending} onClick={() => { setEditor(undefined); setError('') }}>一覧に戻る</button>
            <button className="memory-btn primary" disabled={pending || !editor.content.trim()}>{pending ? '保存中…' : '保存'}</button>
          </div>
        </form> : <div className="memory-list">
          {loading && <p>読み込み中…</p>}
          {!loading && !error && memories.length === 0 && <div className="memory-empty">保存済みメモリはありません</div>}
          {memories.map(memory => <div key={memory.id} className="memory-item">
            <div className="memory-item-main">
              <div className="memory-item-content">{memory.content}</div>
              <div className="memory-item-dates"><span>作成: {formatMemoryDate(memory.created_at)}</span><span>更新: {formatMemoryDate(memory.updated_at)}</span></div>
            </div>
            <div className="memory-item-actions">
              <button className="memory-btn" disabled={pending} onClick={() => { setError(''); setEditor({ id: memory.id, content: memory.content }) }}>編集</button>
              <button className="memory-btn danger" disabled={pending} onClick={() => remove(memory)}>削除</button>
            </div>
          </div>)}
        </div>}
      </section>
    </PageLayout>
  )
}
