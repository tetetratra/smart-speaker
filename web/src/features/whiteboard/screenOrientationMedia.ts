// orientationだけを画面側で確定し、not・and・orや他のメディア条件はそのまま残す。
// 幅は負にならないため、0px以上は常に真、-1px以下は常に偽になる。
export function screenOrientationMedia(media: string, portrait: boolean): string {
  return media.replace(/\(\s*orientation\s*:\s*(portrait|landscape)\s*\)/gi, (_feature, direction: string) =>
    (direction.toLowerCase() === 'portrait') === portrait ? '(min-width: 0px)' : '(max-width: -1px)')
}
