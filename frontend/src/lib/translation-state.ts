import type { LogEntry, NormalizedEvent, TranscriptLine, TranslationState } from './types'

export function createTranslationState(): TranslationState {
  return {
    rtcConnected: false,
    micLevel: 0,
    micVad: -1,
    task: null,
    partialSubtitle: '',
    partialTranslation: '',
    finalSubtitles: [],
    translations: [],
    logs: [],
  }
}

export function resetTranscriptState(state: TranslationState) {
  state.partialSubtitle = ''
  state.partialTranslation = ''
  state.finalSubtitles = []
  state.translations = []
}

export function applyNormalizedEvent(state: TranslationState, event: NormalizedEvent) {
  if (event.kind === 'conv') {
    appendLog(
      state,
      event.phase === 'error' ? 'error' : 'info',
      event.text,
    )
    return
  }

  if (event.kind === 'subtitle') {
    applyTranscript(event, {
      getPartial: () => state.partialSubtitle,
      setPartial: (value) => {
        state.partialSubtitle = value
      },
      list: state.finalSubtitles,
    })

    if (
      event.phase === 'final' &&
      state.partialTranslation &&
      !state.translations.some((item) => item.segmentId === event.segmentId)
    ) {
      state.translations.push({
        segmentId: event.segmentId ?? `${Date.now()}`,
        text: state.partialTranslation,
        seq: event.seq ?? 0,
      })
      state.partialTranslation = ''
    }
    return
  }

  if (event.kind === 'translation') {
    applyTranscript(event, {
      getPartial: () => state.partialTranslation,
      setPartial: (value) => {
        state.partialTranslation = value
      },
      list: state.translations,
    })
  }
}

function applyTranscript(
  event: NormalizedEvent,
  target: {
    getPartial: () => string
    setPartial: (value: string) => void
    list: TranscriptLine[]
  },
) {
  if (event.phase === 'partial') {
    target.setPartial(event.text)
    return
  }

  if (!target.list.some((item) => item.segmentId === event.segmentId)) {
    target.list.push({
      segmentId: event.segmentId ?? `${Date.now()}`,
      text: event.text,
      seq: event.seq ?? 0,
    })
  }

  if (target.getPartial() === event.text) {
    target.setPartial('')
  }
}

export function appendLog(
  state: TranslationState,
  level: LogEntry['level'],
  message: string,
  detail?: string,
) {
  state.logs.unshift({
    id: `${Date.now()}-${Math.random().toString(16).slice(2)}`,
    level,
    message,
    detail,
    timestamp: Date.now(),
  })

  state.logs = state.logs.slice(0, 120)
}
