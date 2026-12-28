import test from 'node:test'
import assert from 'node:assert/strict'
import { captureRotation, captureFrameGeometry, drawCaptureFrame, readCameraRotation, saveCameraRotation } from './rotation.ts'

test('設置端末の追加回転だけ縦横を入れ替え、長辺制限を維持する', () => {
  assert.deepEqual(captureFrameGeometry(1280,720,0),{width:1280,height:720,canvasWidth:1280,canvasHeight:720})
  assert.deepEqual(captureFrameGeometry(1280,720,90),{width:1280,height:720,canvasWidth:720,canvasHeight:1280})
  assert.deepEqual(captureFrameGeometry(1280,720,180),{width:1280,height:720,canvasWidth:1280,canvasHeight:720})
  assert.deepEqual(captureFrameGeometry(720,1280,270),{width:720,height:1280,canvasWidth:1280,canvasHeight:720})
  assert.deepEqual(captureFrameGeometry(3840,2160,90),{width:1920,height:1080,canvasWidth:1080,canvasHeight:1920})
  assert.equal(captureRotation(90),90)
  assert.equal(captureRotation(180),180)
  assert.equal(captureRotation(270),270)
  for(const invalid of [-90,45,360,NaN,'90',undefined]) assert.equal(captureRotation(invalid),0)
})

test('ブラウザ内の設定を保存し、読み戻せる', () => {
  const original=Object.getOwnPropertyDescriptor(globalThis,'localStorage')
  const store=new Map<string,string>()
  try {
    Object.defineProperty(globalThis,'localStorage',{configurable:true,value:{getItem:(key:string)=>store.get(key)??null,setItem:(key:string,value:string)=>store.set(key,value)}})
    assert.equal(readCameraRotation(),0)
    saveCameraRotation(90)
    assert.equal(readCameraRotation(),90)
    saveCameraRotation(270)
    assert.equal(readCameraRotation(),270)
    saveCameraRotation(0)
  } finally {
    if(original)Object.defineProperty(globalThis,'localStorage',original)
    else delete (globalThis as any).localStorage
  }
})

test('非対称な映像の四隅に回転を適用する（180度でも寸法だけで判定しない）', () => {
  const original=Object.getOwnPropertyDescriptor(globalThis,'OffscreenCanvas')
  const frame={displayWidth:1280,displayHeight:720} as VideoFrame
  let corners:number[][]=[]
  class FakeCanvas {
    width:number
    height:number
    constructor(width:number,height:number) { this.width=width; this.height=height }
    getContext() {
      let angle=0,tx=0,ty=0
      const transform=(x:number,y:number)=>[Math.round(tx+x*Math.cos(angle)-y*Math.sin(angle))+0,Math.round(ty+x*Math.sin(angle)+y*Math.cos(angle))+0]
      return {
        translate(x:number,y:number){tx=x;ty=y},
        rotate(radians:number){angle=radians},
        drawImage(source:VideoFrame,x:number,y:number,w:number,h:number){
          assert.equal(source,frame)
          corners=[[x,y],[x+w,y],[x,y+h],[x+w,y+h]].map(([a,b])=>transform(a,b))
        }
      }
    }
  }
  try {
    Object.defineProperty(globalThis,'OffscreenCanvas',{configurable:true,value:FakeCanvas})
    const cases=[
      [0,[[0,0],[1280,0],[0,720],[1280,720]]],
      [90,[[720,0],[720,1280],[0,0],[0,1280]]],
      [180,[[1280,720],[0,720],[1280,0],[0,0]]],
      [270,[[0,1280],[0,0],[720,1280],[720,0]]],
    ] as const
    for(const [rotation,expected] of cases){
      drawCaptureFrame(frame,rotation)
      assert.deepEqual(corners,expected)
    }
  } finally {
    if(original)Object.defineProperty(globalThis,'OffscreenCanvas',original)
    else delete (globalThis as any).OffscreenCanvas
  }
})
