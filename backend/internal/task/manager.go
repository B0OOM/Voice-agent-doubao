package task

import (
	"sync"

	"voice-agent-backend/internal/model"
)

type Manager struct {
	mu    sync.RWMutex
	tasks map[string]model.TaskStatus
}

func NewManager() *Manager {
	return &Manager{
		tasks: make(map[string]model.TaskStatus),
	}
}

func (m *Manager) Save(task model.TaskStatus) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.tasks[task.TaskID] = task
}

func (m *Manager) Get(taskID string) (model.TaskStatus, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	task, ok := m.tasks[taskID]
	return task, ok
}

func (m *Manager) Delete(taskID string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.tasks, taskID)
}
