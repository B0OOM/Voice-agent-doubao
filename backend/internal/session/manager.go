package session

import (
	"sync"

	"github.com/google/uuid"

	"voice-agent-backend/internal/model"
)

// Manager 会话状态管理器
type Manager struct {
	mu          sync.RWMutex
	states      map[string]*model.TranslationState
	subscribers map[string]chan model.SessionEnvelope
}

// NewManager 创建会话状态管理器。
func NewManager() *Manager {
	return &Manager{
		states:      make(map[string]*model.TranslationState),
		subscribers: make(map[string]chan model.SessionEnvelope),
	}
}

// PublishTask 把任务状态写入会话，并立即广播给所有订阅者。
func (m *Manager) PublishTask(eventType string, task model.TaskStatus) {
	m.mu.Lock()
	defer m.mu.Unlock()

	stateCopy := m.applyStateUpdateLocked(task.TaskID, func(state *model.TranslationState) {
		state.Task = model.TaskToStartTaskResponse(task)
	})
	m.broadcastStateLocked(eventType, cloneTask(task), nil, stateCopy)
}

// PublishEvent 把统一事件合并进会话状态，并广播最新结果。
func (m *Manager) PublishEvent(event model.NormalizedEvent) model.TranslationState {
	m.mu.Lock()
	defer m.mu.Unlock()

	stateCopy := m.applyStateUpdateLocked(event.TaskID, func(state *model.TranslationState) {
		model.ApplyNormalizedEvent(state, event)
	})
	m.broadcastStateLocked(model.SessionTypeEvent, nil, cloneEvent(event), stateCopy)
	return stateCopy
}

// DeleteTask 删除某个任务对应的聚合状态。
func (m *Manager) DeleteTask(taskID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.states, taskID)
}

// SetRTCConnected 更新 RTC 连接状态，并广播 state 消息。
func (m *Manager) SetRTCConnected(taskID string, connected bool) model.TranslationState {
	m.mu.Lock()
	defer m.mu.Unlock()

	stateCopy := m.applyStateUpdateLocked(taskID, func(state *model.TranslationState) {
		state.RTCConnected = connected
	})
	m.broadcastStateLocked(model.SessionTypeState, nil, nil, stateCopy)
	return stateCopy
}

// AppendLog 往指定任务的会话状态里追加一条日志。
func (m *Manager) AppendLog(taskID string, level string, message string, detail string) model.TranslationState {
	m.mu.Lock()
	defer m.mu.Unlock()

	stateCopy := m.applyStateUpdateLocked(taskID, func(state *model.TranslationState) {
		model.AppendLog(state, level, message, detail)
	})
	m.broadcastStateLocked(model.SessionTypeState, nil, nil, stateCopy)
	return stateCopy
}

// SetMicState 更新麦克风音量和 VAD，仅在状态有明显变化时广播。
func (m *Manager) SetMicState(taskID string, level int, vad int) model.TranslationState {
	m.mu.Lock()
	defer m.mu.Unlock()

	var shouldBroadcast bool
	stateCopy := m.applyStateUpdateLocked(taskID, func(state *model.TranslationState) {
		previousBucket := micBucket(state.MicLevel)
		previousVAD := state.MicVAD
		state.MicLevel = level
		state.MicVAD = vad
		shouldBroadcast = previousBucket != micBucket(level) || previousVAD != vad
	})
	if !shouldBroadcast {
		return stateCopy
	}
	m.broadcastStateLocked(model.SessionTypeState, nil, nil, stateCopy)
	return stateCopy
}

// Subscribe 创建一个新的会话订阅者，并先推送当前快照。
func (m *Manager) Subscribe() (string, <-chan model.SessionEnvelope, func()) {
	m.mu.Lock()
	defer m.mu.Unlock()

	id := uuid.NewString()
	ch := make(chan model.SessionEnvelope, 128)
	m.subscribers[id] = ch

	for _, state := range m.snapshotLocked() {
		ch <- state
	}

	cancel := func() {
		m.mu.Lock()
		defer m.mu.Unlock()
		subscriber, ok := m.subscribers[id]
		if !ok {
			return
		}
		delete(m.subscribers, id)
		close(subscriber)
	}

	return id, ch, cancel
}

// broadcastLocked 把消息尽力广播给所有订阅者，不阻塞主流程。
func (m *Manager) broadcastLocked(envelope model.SessionEnvelope) {
	for _, subscriber := range m.subscribers {
		select {
		case subscriber <- envelope:
		default:
		}
	}
}

// ensureStateLocked 确保某个任务一定有对应的会话状态。
func (m *Manager) ensureStateLocked(taskID string) *model.TranslationState {
	state, ok := m.states[taskID]
	if ok {
		return state
	}

	newState := model.NewTranslationState()
	m.states[taskID] = &newState
	return &newState
}

// applyStateUpdateLocked 统一处理“取状态、更新状态、克隆结果”这套固定动作。
func (m *Manager) applyStateUpdateLocked(taskID string, update func(*model.TranslationState)) model.TranslationState {
	state := m.ensureStateLocked(taskID)
	update(state)
	return cloneState(*state)
}

// broadcastStateLocked 把最新状态包装成 SessionEnvelope 后广播出去。
func (m *Manager) broadcastStateLocked(envelopeType string, task *model.TaskStatus, event *model.NormalizedEvent, state model.TranslationState) {
	stateCopy := state
	m.broadcastLocked(model.SessionEnvelope{
		Type:      envelopeType,
		Task:      task,
		Event:     event,
		State:     &stateCopy,
		Timestamp: model.NowMillis(),
	})
}

// snapshotLocked 生成当前所有任务的状态快照，供新订阅者初始化使用。
func (m *Manager) snapshotLocked() []model.SessionEnvelope {
	snapshots := make([]model.SessionEnvelope, 0, len(m.states))
	for _, state := range m.states {
		stateCopy := cloneState(*state)
		snapshots = append(snapshots, model.SessionEnvelope{
			Type:      model.SessionTypeSnapshot,
			State:     &stateCopy,
			Timestamp: model.NowMillis(),
		})
	}
	return snapshots
}

// cloneTask 复制任务对象，避免把内部可变状态直接暴露给外部。
func cloneTask(task model.TaskStatus) *model.TaskStatus {
	copy := task
	return &copy
}

// cloneEvent 复制事件对象，避免外部误改内部状态。
func cloneEvent(event model.NormalizedEvent) *model.NormalizedEvent {
	copy := event
	return &copy
}

// cloneState 深拷贝当前会话状态，供广播和快照使用。
func cloneState(state model.TranslationState) model.TranslationState {
	copy := state
	if state.Task != nil {
		taskCopy := *state.Task
		copy.Task = &taskCopy
	}
	copy.FinalSubtitles = append([]model.TranscriptLine{}, state.FinalSubtitles...)
	copy.Translations = append([]model.TranscriptLine{}, state.Translations...)
	copy.Logs = append([]model.LogEntry{}, state.Logs...)
	copy.PendingSubtitleTexts = cloneStringMap(state.PendingSubtitleTexts)
	copy.PendingTranslationTexts = cloneStringMap(state.PendingTranslationTexts)
	return copy
}

func cloneStringMap(source map[string]string) map[string]string {
	if len(source) == 0 {
		return map[string]string{}
	}

	copy := make(map[string]string, len(source))
	for key, value := range source {
		copy[key] = value
	}
	return copy
}

// micBucket 把细粒度音量压缩成较粗的区间，减少无意义高频广播。
func micBucket(level int) int {
	if level <= 0 {
		return 0
	}
	if level > 255 {
		level = 255
	}
	return level / 16
}
