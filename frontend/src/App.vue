<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'

import { useRealtimeTranslation } from './composables/useRealtimeTranslation'
import { getClientConfig, startVoiceChat, stopVoiceChat } from './lib/api'
import type { SessionEnvelope } from './lib/types'

const translation = useRealtimeTranslation()
const isLoadingConfig = ref(false)
const isStartingTask = ref(false)
const isStoppingTask = ref(false)
const stream = ref<EventSource | null>(null)
const hasLoggedStreamWarning = ref(false)

const currentTaskId = computed(() => translation.state.task?.taskId ?? null)
const configView = computed(() => translation.config.value)
const activeSourceLanguage = computed(
  () => translation.state.task?.sourceLanguage || translation.config.value?.sourceLanguage || 'en',
)
const activeTargetLanguage = computed(
  () => translation.state.task?.targetLanguage || translation.config.value?.targetLanguage || 'zh',
)
const sourceLanguageLabel = computed(() => languageLabel(activeSourceLanguage.value))
const targetLanguageLabel = computed(() => languageLabel(activeTargetLanguage.value))
const connectionText = computed(() => (translation.state.rtcConnected ? 'RTC 已连接' : 'RTC 未连接'))
const taskText = computed(() => translation.state.task?.status ?? 'idle')
const micLevelPercent = computed(() => Math.max(0, Math.min(100, Math.round((translation.state.micLevel / 255) * 100))))
const micVadText = computed(() => {
  if (translation.state.micVad === 1) {
    return '检测到人声'
  }
  if (translation.state.micVad === 0) {
    return '未检测到人声'
  }
  return '等待麦克风状态'
})
const canStartTask = computed(() => !currentTaskId.value && !isStartingTask.value)

onMounted(() => {
  connectSessionStream()
  void loadConfig()
})

onBeforeUnmount(() => {
  disconnectSessionStream()
})

async function loadConfig() {
  isLoadingConfig.value = true
  try {
    const config = await getClientConfig()
    translation.setConfig(config)
    translation.pushLog('success', '已加载前端配置')
  } catch (error) {
    translation.pushLog('error', '加载前端配置失败', asMessage(error))
  } finally {
    isLoadingConfig.value = false
  }
}

function connectSessionStream() {
  if (stream.value) {
    return
  }

  const eventSource = new EventSource('/api/voice-chat/stream')
  eventSource.onopen = () => {
    hasLoggedStreamWarning.value = false
  }
  eventSource.addEventListener('session', handleSessionEvent as EventListener)
  eventSource.onerror = () => {
    if (!hasLoggedStreamWarning.value) {
      translation.pushLog('warn', '会话事件流暂时不可用，浏览器会自动重连')
      hasLoggedStreamWarning.value = true
    }
  }

  stream.value = eventSource
}

function disconnectSessionStream() {
  if (!stream.value) {
    return
  }
  stream.value.close()
  stream.value = null
}

function handleSessionEvent(event: Event) {
  const message = event as MessageEvent<string>
  try {
    const envelope = JSON.parse(message.data) as SessionEnvelope
    if (envelope.state) {
      translation.replaceState(envelope.state)
    }
    if (envelope.task && !envelope.state) {
      translation.setTask(envelope.task)
    }
    if (envelope.event && !envelope.state) {
      translation.pushNormalizedEvent(envelope.event)
    }
    if (envelope.type === 'task.stopped') {
      translation.clearTask()
    }
  } catch (error) {
    translation.pushLog('error', '解析会话事件失败', asMessage(error))
  }
}

async function startTaskFlow() {
  if (!canStartTask.value) {
    return
  }

  isStartingTask.value = true
  translation.clearTranscripts()

  try {
    const task = await startVoiceChat()
    translation.setTask(task)
    translation.pushLog('success', `任务已启动：${task.taskId.slice(0, 8)}`)
  } catch (error) {
    translation.pushLog('error', '启动实时翻译失败', asMessage(error))
  } finally {
    isStartingTask.value = false
  }
}

async function stopTaskFlow() {
  if (!currentTaskId.value) {
    return
  }

  isStoppingTask.value = true
  try {
    await stopVoiceChat(currentTaskId.value)
    translation.pushLog('info', '任务已停止')
    translation.clearTask()
  } catch (error) {
    translation.pushLog('error', '停止实时翻译失败', asMessage(error))
  } finally {
    isStoppingTask.value = false
  }
}

function formatTime(timestamp: number) {
  return new Intl.DateTimeFormat('zh-CN', {
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  }).format(timestamp)
}

function asMessage(error: unknown) {
  return error instanceof Error ? error.message : String(error)
}

function normalizeLanguageCode(value: string | null) {
  return value?.trim().toLowerCase().replaceAll('_', '-') ?? ''
}

function languageLabel(code: string) {
  switch (normalizeLanguageCode(code)) {
    case 'zh':
    case 'zh-cn':
      return '中文'
    case 'ja':
    case 'ja-jp':
      return '日语'
    case 'es':
    case 'es-mx':
      return '西语'
    case 'en':
    case 'en-us':
      return '英语'
    default:
      return code.toUpperCase()
  }
}
</script>

<template>
  <div class="min-h-screen text-slate-50">
    <div class="mx-auto flex min-h-screen max-w-7xl flex-col gap-6 px-4 py-5 sm:px-6 lg:px-8 lg:py-8">
      <header class="grid gap-6 lg:grid-cols-[1.35fr_0.85fr]">
        <section class="panel-shell float-in overflow-hidden rounded-[30px] border border-white/10 bg-white/6">
          <div class="bg-gradient-to-r from-amber-300/10 via-transparent to-sky-300/10 px-7 py-7 sm:px-8">
            <p class="display-font text-sm uppercase tracking-[0.36em] text-amber-200/80">
              Native RTC Translation Console
            </p>
            <div class="mt-4 flex flex-col gap-5 lg:flex-row lg:items-end lg:justify-between">
              <div class="max-w-2xl">
                <h1 class="display-font text-4xl font-semibold tracking-tight text-white sm:text-5xl">
                  实时语音翻译工作台
                </h1>
                <p class="mt-4 max-w-xl text-sm leading-7 text-slate-200/78 sm:text-base">
                  页面只负责控制任务和展示状态；RTC、字幕归一化和 VoiceChat 调用都统一在本地
                  native helper 和后端里完成。
                </p>
              </div>
              <div class="grid min-w-[250px] gap-3 text-sm text-slate-200/85">
                <div class="flex items-center justify-between rounded-2xl border border-white/10 bg-slate-950/35 px-4 py-3">
                  <span>RTC</span>
                  <span class="flex items-center gap-2">
                    <span
                      :class="[
                        'pulse-dot inline-flex h-2.5 w-2.5 rounded-full',
                        translation.state.rtcConnected ? 'bg-emerald-300 text-emerald-300' : 'bg-slate-500 text-slate-500',
                      ]"
                    />
                    {{ connectionText }}
                  </span>
                </div>
                <div class="flex items-center justify-between rounded-2xl border border-white/10 bg-slate-950/35 px-4 py-3">
                  <span>Task</span>
                  <span class="rounded-full border border-amber-300/25 bg-amber-300/10 px-3 py-1 text-xs uppercase tracking-[0.22em] text-amber-100">
                    {{ taskText }}
                  </span>
                </div>
              </div>
            </div>
          </div>
        </section>

        <section class="panel-shell float-in rounded-[30px] border border-white/10 bg-slate-950/45 px-6 py-6">
          <div class="flex items-start justify-between gap-3">
            <div>
              <p class="display-font text-lg font-semibold text-white">当前会话</p>
              <p class="mt-2 text-sm leading-6 text-slate-300/80">
                终端模式和 Web 页面共用同一条后端会话流。
              </p>
            </div>
            <button
              class="rounded-full border border-white/10 bg-white/8 px-4 py-2 text-xs uppercase tracking-[0.22em] text-slate-200 transition hover:bg-white/12 disabled:cursor-not-allowed disabled:opacity-50"
              :disabled="isLoadingConfig"
              @click="loadConfig"
            >
              {{ isLoadingConfig ? '加载中' : '刷新配置' }}
            </button>
          </div>

          <dl class="mt-6 grid gap-4 text-sm text-slate-200/82">
            <div class="flex items-center justify-between border-b border-white/10 pb-3">
              <dt>Room ID</dt>
              <dd class="font-medium text-white">{{ configView?.roomId ?? '--' }}</dd>
            </div>
            <div class="flex items-center justify-between border-b border-white/10 pb-3">
              <dt>User ID</dt>
              <dd class="font-medium text-white">{{ configView?.userId ?? '--' }}</dd>
            </div>
            <div class="flex items-center justify-between">
              <dt>AI User ID</dt>
              <dd class="font-medium text-white">{{ configView?.aiUserId ?? '--' }}</dd>
            </div>
          </dl>
        </section>
      </header>

      <main class="grid flex-1 gap-6 lg:grid-cols-[0.88fr_1.12fr]">
        <section class="panel-shell float-in flex flex-col rounded-[30px] border border-white/10 bg-slate-950/42 px-6 py-6">
          <div class="flex items-start justify-between gap-3">
            <div>
              <p class="display-font text-lg font-semibold text-white">任务控制</p>
              <p class="mt-2 text-sm leading-6 text-slate-300/78">
                启动后会创建 VoiceChat 任务，并拉起本地 native RTC helper。
              </p>
            </div>
          </div>

          <div class="mt-6 flex flex-wrap gap-3">
            <button
              class="rounded-full bg-sky-300 px-5 py-3 text-sm font-semibold text-slate-950 transition hover:bg-sky-200 disabled:cursor-not-allowed disabled:bg-slate-600 disabled:text-slate-300"
              :disabled="!canStartTask"
              @click="startTaskFlow"
            >
              {{ isStartingTask ? '启动中' : '启动实时翻译' }}
            </button>
            <button
              class="rounded-full border border-rose-300/30 bg-rose-400/12 px-5 py-3 text-sm font-semibold text-rose-100 transition hover:bg-rose-400/18 disabled:cursor-not-allowed disabled:opacity-50"
              :disabled="!currentTaskId || isStoppingTask"
              @click="stopTaskFlow"
            >
              {{ isStoppingTask ? '停止中' : '停止任务' }}
            </button>
          </div>

          <div class="mt-7 rounded-[26px] border border-white/10 bg-white/5 p-5 text-sm leading-7 text-slate-300/82">
            <p class="font-semibold text-white">当前语言对</p>
            <p class="mt-3">{{ sourceLanguageLabel }} -> {{ targetLanguageLabel }}</p>
            <p class="mt-2">RTC 状态：{{ connectionText }}</p>
            <p class="mt-2">任务状态：{{ taskText }}</p>
            <p class="mt-2">麦克风：{{ translation.state.micLevel }}/255 · {{ micVadText }}</p>
            <div class="mt-3 h-2 overflow-hidden rounded-full bg-white/10">
              <div class="h-full rounded-full bg-sky-300 transition-all duration-200" :style="{ width: `${micLevelPercent}%` }" />
            </div>
          </div>

          <div class="mt-7 flex-1 rounded-[26px] border border-white/10 bg-slate-950/35 p-5">
            <div class="flex items-center justify-between">
              <p class="text-sm font-semibold text-white">事件日志</p>
              <span class="text-xs uppercase tracking-[0.22em] text-slate-400">
                {{ translation.state.logs.length }} entries
              </span>
            </div>
            <div class="mt-4 max-h-[360px] space-y-3 overflow-auto pr-1">
              <article
                v-for="item in translation.state.logs"
                :key="item.id"
                class="rounded-2xl border border-white/8 bg-white/5 px-4 py-3"
              >
                <div class="flex items-center justify-between gap-3">
                  <span
                    class="rounded-full px-2.5 py-1 text-[11px] uppercase tracking-[0.22em]"
                    :class="{
                      'bg-emerald-400/12 text-emerald-100': item.level === 'success',
                      'bg-rose-400/14 text-rose-100': item.level === 'error',
                      'bg-amber-300/12 text-amber-100': item.level === 'warn',
                      'bg-slate-200/10 text-slate-200': item.level === 'info',
                    }"
                  >
                    {{ item.level }}
                  </span>
                  <span class="text-xs text-slate-400">{{ formatTime(item.timestamp) }}</span>
                </div>
                <p class="mt-3 text-sm leading-6 text-slate-100">{{ item.message }}</p>
                <p v-if="item.detail" class="mt-2 text-xs leading-5 text-slate-400">
                  {{ item.detail }}
                </p>
              </article>
            </div>
          </div>
        </section>

        <section class="flex min-h-0 flex-col gap-6">
          <div class="grid gap-6 md:grid-cols-2">
            <article class="panel-shell float-in rounded-[30px] border border-white/10 bg-white/6 px-6 py-6">
              <div class="flex items-center justify-between">
                <p class="display-font text-lg font-semibold text-white">原文实时字幕</p>
                <span class="text-xs uppercase tracking-[0.22em] text-slate-400">{{ sourceLanguageLabel }}</span>
              </div>
              <p class="mt-5 min-h-[132px] text-lg leading-9 text-slate-100/92">
                {{ translation.state.partialSubtitle || '等待实时字幕...' }}
              </p>
            </article>

            <article class="panel-shell float-in rounded-[30px] border border-white/10 bg-white/6 px-6 py-6">
              <div class="flex items-center justify-between">
                <p class="display-font text-lg font-semibold text-white">{{ targetLanguageLabel }}实时翻译</p>
                <span class="text-xs uppercase tracking-[0.22em] text-slate-400">{{ targetLanguageLabel }}</span>
              </div>
              <p class="mt-5 min-h-[132px] text-lg leading-9 text-amber-50/96">
                {{ translation.state.partialTranslation || `等待${targetLanguageLabel}译文...` }}
              </p>
            </article>
          </div>

          <div class="panel-shell float-in grid flex-1 gap-6 rounded-[30px] border border-white/10 bg-slate-950/42 px-6 py-6 md:grid-cols-2">
            <article class="min-h-0">
              <div class="flex items-center justify-between">
                <p class="display-font text-lg font-semibold text-white">最终原文</p>
                <span class="text-xs uppercase tracking-[0.22em] text-slate-400">
                  {{ translation.state.finalSubtitles.length }} lines
                </span>
              </div>
              <div class="mt-5 space-y-3">
                <div
                  v-for="line in translation.state.finalSubtitles"
                  :key="line.segmentId"
                  class="rounded-2xl border border-white/8 bg-white/5 px-4 py-3 text-sm leading-7 text-slate-100"
                >
                  {{ line.text }}
                </div>
                <p
                  v-if="translation.state.finalSubtitles.length === 0"
                  class="rounded-2xl border border-dashed border-white/10 px-4 py-5 text-sm text-slate-400"
                >
                  任务运行后，这里会沉淀最终稳定的 {{ sourceLanguageLabel }} 原文。
                </p>
              </div>
            </article>

            <article class="min-h-0">
              <div class="flex items-center justify-between">
                <p class="display-font text-lg font-semibold text-white">最终译文</p>
                <span class="text-xs uppercase tracking-[0.22em] text-slate-400">
                  {{ translation.state.translations.length }} lines
                </span>
              </div>
              <div class="mt-5 space-y-3">
                <div
                  v-for="line in translation.state.translations"
                  :key="line.segmentId"
                  class="rounded-2xl border border-amber-300/18 bg-amber-300/8 px-4 py-3 text-sm leading-7 text-amber-50"
                >
                  {{ line.text }}
                </div>
                <p
                  v-if="translation.state.translations.length === 0"
                  class="rounded-2xl border border-dashed border-white/10 px-4 py-5 text-sm text-slate-400"
                >
                  RTC 字幕事件经后端归一化后，这里会展示最终稳定的译文。
                </p>
              </div>
            </article>
          </div>
        </section>
      </main>
    </div>
  </div>
</template>
