import React from 'react'
import { BlockKitProvider, Blocks } from '@nkootstra/block-kit'
import type { ThemeMode } from '../theme/useTheme'
import type { WhiteboardBlocks } from './useWhiteboard'
import '@nkootstra/block-kit/styles.css'

export default function BlockKitBoard({ blocks, theme }: { blocks: WhiteboardBlocks; theme?: ThemeMode }) {
  return <BlockKitProvider theme={theme}>
    <Blocks blocks={blocks} />
  </BlockKitProvider>
}
