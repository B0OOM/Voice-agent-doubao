package session

import (
	"sync"

	"github.com/google/uuid"

	"voice-agent-backend/internal/model"
)

type Manager struct {
	mu          sync.RWMutex
	states      map[string]*model.TranslationState
	subscribers map[string]chan model.SessionEnvelope
}

func NewManager() *Manager {
	return &Manager{
		states:      make(map[string]*model.TranslationState),
		subscribers: make(map[string]chan model.SessionEnvelope),
	}
}

func (m *Manager) PublishTask(eventType string, task model.TaskStatus) {
	m.mu.Lock()
	defer m.mu.Unlock()

	stateCopy := m.applyStateUpdateLocked(task.TaskID, func(state *model.TranslationState) {
		state.Task = model.TaskToStartTaskResponse(task)
	})
	m.broadcastStateLocked(eventType, cloneTask(task), nil, stateCopy)
}

func (m *Manager) PublishEvent(event model.NormalizedEvent) model.TranslationState {
	m.mu.Lock()
	defer m.mu.Unlock()

	stateCopy := m.applyStateUpdateLocked(event.TaskID, func(state *model.TranslationState) {
		model.ApplyNormalizedEvent(state, event)
	})
	m.broadcastStateLocked(model.SessionTypeEvent, nil, cloneEvent(event), stateCopy)
	return stateCopy
}

func (m *Manager) DeleteTask(taskID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.states, taskID)
}

func (m *Manager) SetRTCConnected(taskID string, connected bool) model.TranslationState {
	m.mu.Lock()
	defer m.mu.Unlock()

	stateCopy := m.applyStateUpdateLocked(taskID, func(state *model.TranslationState) {
		state.RTCConnected = connected
	})
	m.broadcastStateLocked(model.SessionTypeState, nil, nil, stateCopy)
	return stateCopy
}

func (m *Manager) AppendLog(taskID string, level string, message string, detail string) model.TranslationState {
	m.mu.Lock()
	defer m.mu.Unlock()

	stateCopy := m.applyStateUpdateLocked(taskID, func(state *model.TranslationState) {
		model.AppendLog(state, level, message, detail)
	})
	m.broadcastStateLocked(model.SessionTypeState, nil, nil, stateCopy)
	return stateCopy
}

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

func (m *Manager) broadcastLocked(envelope model.SessionEnvelope) {
	for _, subscriber := range m.subscribers {
		select {
		case subscriber <- envelope:
		default:
		}
	}
}

func (m *Manager) ensureStateLocked(taskID string) *model.TranslationState {
	state, ok := m.states[taskID]
	if ok {
		return state
	}

	newState := model.NewTranslationState()
	m.states[taskID] = &newState
	return &newState
}

func (m *Manager) applyStateUpdateLocked(taskID string, update func(*model.TranslationState)) model.TranslationState {
	state := m.ensureStateLocked(taskID)
	update(state)
	return cloneState(*state)
}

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

func cloneTask(task model.TaskStatus) *model.TaskStatus {
	copy := task
	return &copy
}

func cloneEvent(event model.NormalizedEvent) *model.NormalizedEvent {
	copy := event
	return &copy
}

func cloneState(state model.TranslationState) model.TranslationState {
	copy := state
	if state.Task != nil {
		taskCopy := *state.Task
		copy.Task = &taskCopy
	}
	copy.FinalSubtitles = append([]model.TranscriptLine{}, state.FinalSubtitles...)
	copy.Translations = append([]model.TranscriptLine{}, state.Translations...)
	copy.Logs = append([]model.LogEntry{}, state.Logs...)
	return copy
}

func micBucket(level int) int {
	if level <= 0 {
		return 0
	}
	if level > 255 {
		level = 255
	}
	return level / 16
}
