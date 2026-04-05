import type {
  ClientConfig,
  StartTaskResponse,
} from './types'

const API_BASE = '/api'

interface ErrorPayload {
  error?: string
  detail?: unknown
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(`${API_BASE}${path}`, {
    headers: {
      'Content-Type': 'application/json',
      ...(init?.headers ?? {}),
    },
    ...init,
  })

  if (!response.ok) {
    let payload: ErrorPayload | undefined
    try {
      payload = (await response.json()) as ErrorPayload
    } catch {
      payload = undefined
    }

    const detail =
      typeof payload?.detail === 'string'
        ? payload.detail
        : payload?.detail
          ? JSON.stringify(payload.detail)
          : response.statusText

    throw new Error(payload?.error ? `${payload.error}: ${detail}` : detail)
  }

  return (await response.json()) as T
}

export function getClientConfig() {
  return request<ClientConfig>('/config')
}

export function startVoiceChat(options?: {
  sourceLanguage?: string
  targetLanguage?: string
}) {
  return request<StartTaskResponse>('/voice-chat/start', {
    method: 'POST',
    body: JSON.stringify({
      sourceLang: options?.sourceLanguage,
      targetLang: options?.targetLanguage,
    }),
  })
}

export function stopVoiceChat(taskId: string) {
  return request<{ taskId: string; status: string }>('/voice-chat/stop', {
    method: 'POST',
    body: JSON.stringify({ taskId }),
  })
}
