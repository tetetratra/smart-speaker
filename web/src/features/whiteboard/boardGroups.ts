import type { WhiteboardBlocks } from './useWhiteboard.ts'

export type BoardGroup = { kind: 'blocks'; blocks: WhiteboardBlocks } | { kind: 'html'; html: string }

// Block Kit の連続したブロックは従来のライブラリにまとめて渡す。HTMLは元の並び順のまま独立表示する。
export function groupBoardBlocks(blocks: WhiteboardBlocks): BoardGroup[] {
  const groups: BoardGroup[] = []
  for (const block of blocks) {
    if (block.type === 'html') {
      if (typeof block.html === 'string') groups.push({ kind: 'html', html: block.html })
      continue
    }
    const last = groups[groups.length - 1]
    if (last?.kind === 'blocks') last.blocks.push(block)
    else groups.push({ kind: 'blocks', blocks: [block] })
  }
  return groups
}
