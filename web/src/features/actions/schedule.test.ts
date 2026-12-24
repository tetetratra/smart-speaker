import test from 'node:test'
import assert from 'node:assert/strict'
import { acceptsScheduleEvent, actionDisplayDescription, scheduleActions } from './schedule.ts'
import type { Action } from './api.ts'
const valid: Action = {
 id: 'a', kind: 'custom', name: 'run', description: '詳しい説明', short_description: '短い説明', tags: [], script: '', ai_callable: false,
 parameters: { type: 'object', properties: { event: { type: 'object' } }, required: ['event'] },
}
test('eventだけが必須のアクションを選択できる', () => {
 assert.equal(acceptsScheduleEvent(valid), true)
 assert.equal(acceptsScheduleEvent({...valid, parameters: {type:'object',properties:{}}}), false)
 assert.equal(acceptsScheduleEvent({...valid,parameters:{...valid.parameters,required:[]}}),false)
 assert.equal(acceptsScheduleEvent({...valid,parameters:{...valid.parameters,properties:{event:{type:'object'},text:{type:'string'}}}}),false)
 assert.equal(acceptsScheduleEvent({...valid,kind:'builtin',ai_callable:false}),true)
 assert.equal(acceptsScheduleEvent({...valid,kind:'builtin',name_conflict:true,ai_callable:false}),false)
})
test('一覧の説明は簡潔な説明を優先し未設定なら関数名を返す',()=>{
 assert.equal(actionDisplayDescription(valid),'短い説明')
 assert.equal(actionDisplayDescription({...valid,short_description:''}),'run')
})

test('重複した名前は選択候補から外す',()=>{assert.deepEqual(scheduleActions([valid,{...valid,id:'duplicate'}]),[])})
