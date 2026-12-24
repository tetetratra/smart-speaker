import React, { useEffect, useRef, useState } from 'react'
import type { Action } from './api'
import { argumentFields, buildArguments, fieldInputKind, initialFieldValue, needsRawArguments, parseArgumentObject, type ArgumentField, type FieldValue } from './arguments'

export type Execution = { action: Action; status: 'input' | 'running' | 'done' | 'failed'; result?: Record<string, unknown>; error?: string }

function ArgumentInput({ field, value, onChange }: { field: ArgumentField; value: FieldValue; onChange: (value: FieldValue) => void }) {
  const kind = fieldInputKind(field.schema)
  const name = field.name
  const disabled = !field.required && !value.provided
  const change = (text: string) => onChange({ ...value, text })
  const label = field.required ? `${name}（必須）` : name
  const id = `argument-${name}`
  return <div className="action-argument-field">
    <div className="action-argument-heading">
      <label htmlFor={id}>{label}</label>
      {!field.required && <label className="action-argument-option"><input type="checkbox" aria-label={`${name} を指定する`} checked={value.provided} onChange={event => onChange({ ...value, provided: event.currentTarget.checked })} />指定する</label>}
    </div>
    {typeof field.schema.description === 'string' && <small>{field.schema.description}</small>}
    {kind === 'enum' ? <select id={id} disabled={disabled} value={value.text} onChange={event => change(event.currentTarget.value)}>
      <option value="">選択してください</option>
      {(field.schema.enum as unknown[]).map((item, index) => <option key={index} value={String(index)}>{typeof item === 'string' ? item : JSON.stringify(item)}</option>)}
    </select> : kind === 'boolean' ? <select id={id} disabled={disabled} value={value.text} onChange={event => change(event.currentTarget.value)}>
      <option value="">選択してください</option><option value="true">true</option><option value="false">false</option>
    </select> : kind === 'json' ? <textarea id={id} disabled={disabled} className="action-code" rows={4} value={value.text} placeholder="JSON" onChange={event => change(event.currentTarget.value)} />
      : <input id={id} disabled={disabled} value={value.text} type={kind === 'number' ? 'number' : 'text'} step={kind === 'number' ? (field.schema.type === 'integer' ? 1 : 'any') : undefined} onChange={event => change(event.currentTarget.value)} />}
  </div>
}

export function ActionRunDialog({ execution, onExecute, onClose }: { execution: Execution; onExecute: (args: Record<string, unknown>) => void; onClose: () => void }) {
  const dialog = useRef<HTMLDialogElement>(null)
  const fields = argumentFields(execution.action.parameters)
  const rawRequired = needsRawArguments(execution.action.parameters)
  const [raw, setRaw] = useState(rawRequired)
  const [json, setJSON] = useState('{}')
  const [values, setValues] = useState<Record<string, FieldValue>>(() => Object.fromEntries(fields.map(field => [field.name, initialFieldValue(field)])))
  const [error, setError] = useState('')
  useEffect(() => {
    dialog.current?.showModal()
  }, [])
  const submit = (event: React.FormEvent) => {
    event.preventDefault()
    try {
      const args = raw ? parseArgumentObject(json) : buildArguments(fields, values)
      setError('')
      onExecute(args)
    } catch (err) {
      setError(err instanceof Error ? err.message : '引数を確認してください')
    }
  }
  return <dialog ref={dialog} className="action-run-dialog" aria-labelledby="action-run-title" onCancel={event => { event.preventDefault(); if (execution.status !== 'running') onClose() }}>
    <h2 id="action-run-title">{execution.status === 'input' ? 'アクションを実行' : '実行結果'}</h2>
    <p className="action-run-name">{execution.action.short_description || execution.action.name}</p>
    {execution.status === 'input' ? <form className="action-run-form" onSubmit={submit}>
      {!rawRequired && <label className="action-argument-option"><input type="checkbox" checked={raw} onChange={event => {
        if (event.currentTarget.checked) {
          try {
            setJSON(JSON.stringify(buildArguments(fields, values), null, 2))
          } catch {
            setJSON('{}')
          }
        }
        setError('')
        setRaw(event.currentTarget.checked)
      }} />JSONで編集</label>}
      {raw ? <label className="action-argument-field">引数（JSON）<textarea className="action-code" rows={7} value={json} onChange={event => setJSON(event.currentTarget.value)} /></label> :
        fields.map(field => <ArgumentInput key={field.name} field={field} value={values[field.name]} onChange={value => setValues(prior => ({ ...prior, [field.name]: value }))} />)}
      {error && <p className="actions-error" role="alert">{error}</p>}
      <div className="action-buttons">
        <button type="button" onClick={onClose}>キャンセル</button>
        <button type="submit" className="action-primary">実行</button>
      </div>
    </form> : <>
      {execution.status === 'running' && <p role="status">実行中…</p>}
      {execution.status === 'done' && <><p role="status">実行しました</p><pre>{JSON.stringify(execution.result, null, 2)}</pre></>}
      {execution.status === 'failed' && <p role="alert" className="actions-error">{execution.error}</p>}
      <div className="action-buttons"><button disabled={execution.status === 'running'} onClick={onClose}>閉じる</button></div>
    </>}
  </dialog>
}
