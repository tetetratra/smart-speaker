type Schema = Record<string, unknown>
export type ArgumentField = { name: string; schema: Schema; required: boolean }
export type FieldInputKind = 'enum' | 'string' | 'number' | 'boolean' | 'json'
export type FieldValue = { provided: boolean; text: string }

function asObject(value: unknown): Schema | undefined {
  return value && typeof value === 'object' && !Array.isArray(value) ? value as Schema : undefined
}

// トップレベルの引数は型ごとの入力にし、複合型や参照を含む引数はJSONで入力する。
export function argumentFields(schema: Schema): ArgumentField[] {
  const required = Array.isArray(schema.required) ? schema.required : []
  const properties = asObject(schema.properties) ?? {}
  return [...new Set([...Object.keys(properties), ...required.filter((name): name is string => typeof name === 'string')])]
    .map(name => ({ name, schema: asObject(properties[name]) ?? {}, required: required.includes(name) }))
}

export function needsArguments(schema: Schema): boolean {
  return argumentFields(schema).length > 0 || needsRawArguments(schema)
}

// 固定フィールドだけでは表現できないスキーマは、引数オブジェクト自体をJSONで入力できるようにする。
export function needsRawArguments(schema: Schema): boolean {
  return (schema.type !== undefined && schema.type !== 'object') ||
    ['oneOf', 'anyOf', 'allOf', '$ref', '$dynamicRef', 'if', 'enum', 'const', 'patternProperties', 'dependentSchemas', 'dependentRequired'].some(key => key in schema) ||
    (!argumentFields(schema).length && (schema.additionalProperties === true || !!asObject(schema.additionalProperties))) ||
    (typeof schema.minProperties === 'number' && schema.minProperties > argumentFields(schema).length)
}

export function fieldInputKind(schema: Schema): FieldInputKind {
  if (Array.isArray(schema.enum) && schema.enum.length > 0) return 'enum'
  if (schema.type === 'string') return 'string'
  if (schema.type === 'integer' || schema.type === 'number') return 'number'
  if (schema.type === 'boolean') return 'boolean'
  return 'json'
}

export function initialFieldValue(field: ArgumentField): FieldValue {
  const { required, schema } = field
  const fallback = schema.default
  const kind = fieldInputKind(schema)
  let text = ''
  if (fallback !== undefined) {
    if (kind === 'enum') {
      const index = (schema.enum as unknown[]).findIndex(value => JSON.stringify(value) === JSON.stringify(fallback))
      if (index >= 0) text = String(index)
    } else if (kind === 'json') text = JSON.stringify(fallback, null, 2)
    else text = String(fallback)
  }
  return { provided: required, text }
}

function fieldValue(field: ArgumentField, text: string): unknown {
  const kind = fieldInputKind(field.schema)
  if (kind === 'string') return text
  if (kind === 'enum') {
    const values = field.schema.enum as unknown[]
    if (text !== '' && Number.isInteger(Number(text)) && Number(text) >= 0 && Number(text) < values.length) return values[Number(text)]
    throw new Error(`${field.name} の値を選択してください`)
  }
  if (kind === 'boolean') {
    if (text === 'true' || text === 'false') return text === 'true'
    throw new Error(`${field.name} の値を選択してください`)
  }
  if (kind === 'number') {
    const value = Number(text)
    if (text.trim() && Number.isFinite(value) && (field.schema.type !== 'integer' || Number.isInteger(value))) return value
    throw new Error(`${field.name} に${field.schema.type === 'integer' ? '整数' : '数値'}を入力してください`)
  }
  try { return JSON.parse(text) }
  catch { throw new Error(`${field.name} に有効なJSONを入力してください`) }
}

// requiredは値の有無を指定する。空文字、false、0も入力された値として扱う。
// 詳細なJSON Schemaの検証は、既存のサーバー側の実行経路に任せる。
export function buildArguments(fields: readonly ArgumentField[], values: Record<string, FieldValue>): Record<string, unknown> {
  return Object.fromEntries(fields.flatMap(field => {
    const value = values[field.name] ?? initialFieldValue(field)
    return field.required || value.provided ? [[field.name, fieldValue(field, value.text)]] : []
  }))
}

export function parseArgumentObject(text: string): Record<string, unknown> {
  let parsed: unknown
  try { parsed = JSON.parse(text) } catch { throw new Error('引数に有効なJSONを入力してください') }
  const object = asObject(parsed)
  if (!object) throw new Error('引数はJSONオブジェクトで入力してください')
  return object
}
