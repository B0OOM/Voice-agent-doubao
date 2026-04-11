package session

import (
	"testing"

	"voice-agent-backend/internal/model"
)

func TestSetRTCConnectedPublishesStateEnvelope(t *testing.T) {
	manager := NewManager()
	_, events, cancel := manager.Subscribe()
	defer cancel()

	state := manager.SetRTCConnected("task-1", true)

	if !state.RTCConnected {
		t.Fatal("expected returned state to be connected")
	}

	envelope := <-events
	if envelope.Type != "state" {
		t.Fatalf("expected state envelope, got %q", envelope.Type)
	}
	if envelope.State == nil || !envelope.State.RTCConnected {
		t.Fatalf("expected envelope state to be connected, got %+v", envelope.State)
	}
}

func TestPublishTaskCopiesTaskIntoState(t *testing.T) {
	manager := NewManager()
	_, events, cancel := manager.Subscribe()
	defer cancel()

	manager.PublishTask("task.started", model.TaskStatus{
		TaskID:         "task-2",
		RoomID:         "room-1",
		UserID:         "user-1",
		AIUserID:       "ai-1",
		SourceLanguage: "en",
		TargetLanguage: "zh",
		Status:         "running",
	})

	envelope := <-events
	if envelope.Type != "task.started" {
		t.Fatalf("expected task.started envelope, got %q", envelope.Type)
	}
	if envelope.State == nil || envelope.State.Task == nil {
		t.Fatalf("expected task to be copied into state, got %+v", envelope.State)
	}
	if envelope.State.Task.TaskID != "task-2" {
		t.Fatalf("unexpected task id in state: %+v", envelope.State.Task)
	}
}
