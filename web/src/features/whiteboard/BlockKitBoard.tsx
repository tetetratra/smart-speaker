import React, { useLayoutEffect, useMemo, useRef } from 'react'
import { apiURL } from '../../shared/backend'
import { isConversationImagePath } from './boardImages'
import { prepareMathBlocks } from './mathSource'
import { typesetMath } from './mathRenderer'
import { BlockKitProvider, Blocks } from '@nkootstra/block-kit'
import type { ThemeMode } from '../theme/useTheme'
import type { WhiteboardBlocks } from './useWhiteboard'
import '@nkootstra/block-kit/styles.css'

export default function BlockKitBoard({ blocks, theme }: { blocks: WhiteboardBlocks; theme?: ThemeMode }) {
  const prepared = useMemo(() => prepareMathBlocks(blocks.map(block => block.type === 'image' && isConversationImagePath(block.image_url)
    ? { ...block, image_url: apiURL(block.image_url) } : block)), [blocks])
  const frame = useRef<HTMLDivElement>(null)
  useLayoutEffect(() => {
    if (frame.current) typesetMath(frame.current, prepared)
  }, [prepared])
  return <BlockKitProvider theme={theme}>
    <div ref={frame}><Blocks blocks={prepared.blocks} /></div>
  </BlockKitProvider>
}
