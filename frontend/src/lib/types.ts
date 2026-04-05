export interface ClientConfig {
  roomId: string
  userId: string
  aiUserId: string
  sourceLanguage: string
  targetLanguage: string
}

export interface StartTaskResponse {
  taskId: string
  roomId: string
  userId: string
  aiUserId: string
  sourceLanguage: string
  targetLanguage: string
  status: string
}

export interface NormalizedEvent {
  taskId: string
  kind: 'subtitle' | 'translation' | 'conv' | 'log'
  phase: 'partial' | 'final' | 'info' | 'error'
  text: string
  segmentId?: string
  seq?: number
  timestamp: number
  sourceUserId?: string
  language?: string
}

export interface TranscriptLine {
  segmentId: string
  text: string
  seq: number
}

export interface LogEntry {
  id: string
  level: 'info' | 'success' | 'warn' | 'error'
  message: string
  detail?: string
  timestamp: number
}

export interface TranslationState {
  rtcConnected: boolean
  micLevel: number
  micVad: number
  task: StartTaskResponse | null
  partialSubtitle: string
  partialTranslation: string
  finalSubtitles: TranscriptLine[]
  translations: TranscriptLine[]
  logs: LogEntry[]
}

export interface SessionEnvelope {
  type: string
  task?: StartTaskResponse
  event?: NormalizedEvent
  state?: TranslationState
  timestamp: number
}
