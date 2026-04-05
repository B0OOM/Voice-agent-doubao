import { describe, expect, it } from 'vitest'

import { applyNormalizedEvent, createTranslationState } from './translation-state'

describe('translation state', () => {
  it('promotes partial translation when subtitle final arrives first', () => {
    const state = createTranslationState()

    applyNormalizedEvent(state, {
      taskId: 'task-1',
      kind: 'translation',
      phase: 'partial',
      text: '你好，世界',
      segmentId: 'segment-1',
      seq: 1,
      timestamp: Date.now(),
    })

    applyNormalizedEvent(state, {
      taskId: 'task-1',
      kind: 'subtitle',
      phase: 'final',
      text: 'hello world',
      segmentId: 'segment-1',
      seq: 1,
      timestamp: Date.now(),
    })

    expect(state.finalSubtitles).toHaveLength(1)
    expect(state.translations).toHaveLength(1)
    expect(state.translations[0].text).toBe('你好，世界')
    expect(state.partialTranslation).toBe('')
  })
})
