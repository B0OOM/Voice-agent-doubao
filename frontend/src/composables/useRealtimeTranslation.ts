import { reactive, ref } from 'vue'

import type { ClientConfig, LogEntry, NormalizedEvent, StartTaskResponse, TranslationState } from '../lib/types'
import {
  applyNormalizedEvent,
  appendLog,
  createTranslationState,
  resetTranscriptState,
} from '../lib/translation-state'

export function useRealtimeTranslation() {
  const config = ref<ClientConfig | null>(null)
  const state = reactive(createTranslationState())

  function setConfig(value: ClientConfig) {
    config.value = value
  }

  function setTask(task: StartTaskResponse | null) {
    state.task = task
  }

  function clearTask() {
    state.task = null
  }

  function clearTranscripts() {
    resetTranscriptState(state)
  }

  function replaceState(next: TranslationState) {
    state.rtcConnected = next.rtcConnected
    state.micLevel = next.micLevel ?? 0
    state.micVad = next.micVad ?? -1
    state.task = next.task
    state.partialSubtitle = next.partialSubtitle
    state.partialTranslation = next.partialTranslation
    state.finalSubtitles = [...(next.finalSubtitles ?? [])]
    state.translations = [...(next.translations ?? [])]
    state.logs = [...(next.logs ?? [])]
  }

  function pushNormalizedEvent(event: NormalizedEvent) {
    applyNormalizedEvent(state, event)
  }

  function pushLog(level: LogEntry['level'], message: string, detail?: string) {
    appendLog(state, level, message, detail)
  }

  return {
    config,
    state,
    setConfig,
    setTask,
    clearTask,
    clearTranscripts,
    replaceState,
    pushNormalizedEvent,
    pushLog,
  }
}
