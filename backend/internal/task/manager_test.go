package task

import (
	"testing"

	"voice-agent-backend/internal/model"
)

func TestSaveGetDeleteTask(t *testing.T) {
	manager := NewManager()
	task := model.TaskStatus{TaskID: "task-1", Status: "running"}

	manager.Save(task)

	saved, ok := manager.Get("task-1")
	if !ok {
		t.Fatal("expected task to exist")
	}
	if saved.Status != "running" {
		t.Fatalf("unexpected task status: %s", saved.Status)
	}

	manager.Delete("task-1")

	if _, ok := manager.Get("task-1"); ok {
		t.Fatal("expected task to be deleted")
	}
}
