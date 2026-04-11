package nativertc

import (
	"testing"
	"time"

	"voice-agent-backend/internal/session"
)

func TestDispatchHelperEventJoinedSignalsReadyAndUpdatesSession(t *testing.T) {
	sessions := session.NewManager()
	manager := NewManager(sessions)
	process := &helperProcess{
		taskID: "task-1",
		ready:  make(chan error, 1),
	}

	manager.dispatchHelperEvent(process, helperEvent{
		Type:   "joined",
		RoomID: " room-1 ",
	})

	select {
	case err := <-process.ready:
		if err != nil {
			t.Fatalf("expected nil ready signal, got %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("expected ready signal after joined event")
	}

	_, events, cancel := sessions.Subscribe()
	defer cancel()

	envelope := <-events
	if envelope.State == nil || !envelope.State.RTCConnected {
		t.Fatalf("expected snapshot state to be connected, got %+v", envelope.State)
	}
	if len(envelope.State.Logs) == 0 || envelope.State.Logs[0].Message != "native rtc joined room" {
		t.Fatalf("expected joined log entry, got %+v", envelope.State.Logs)
	}
}

func TestHelperEventErrorBuildsReadyErrorWithDetail(t *testing.T) {
	err := helperEventError(helperEvent{
		Message: "join failed",
		Detail:  "token invalid",
	})

	if err == nil {
		t.Fatal("expected ready error")
	}
	if got := err.Error(); got != "join failed: token invalid" {
		t.Fatalf("unexpected ready error: %q", got)
	}
}
