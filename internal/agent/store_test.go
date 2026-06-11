package agent

import (
	"testing"
	"time"
)

func TestMemorySessionStore_RoundTrip(t *testing.T) {
	store := NewMemorySessionStore()

	// Check loading non-existent branch
	ctx, err := store.LoadBranchContext("main")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(ctx) != 0 {
		t.Errorf("expected empty context, got %d items", len(ctx))
	}

	// Create a deterministic sequence of messages
	t1 := time.Date(2026, 6, 11, 12, 0, 0, 0, time.UTC)
	t2 := t1.Add(time.Second)
	t3 := t2.Add(time.Second)

	msg1 := Message{
		ID:        "msg_1",
		ParentID:  "",
		TurnID:    "turn_1",
		Role:      "user",
		CreatedAt: t1,
		Content: []ContentPart{
			{Type: PartText, Text: "hello"},
		},
		Status: StatusComplete,
	}

	msg2 := Message{
		ID:        "msg_2",
		ParentID:  "msg_1",
		TurnID:    "turn_1",
		Role:      "assistant",
		CreatedAt: t2,
		Content: []ContentPart{
			{Type: PartText, Text: "hi"},
		},
		Status: StatusComplete,
	}

	msg3 := Message{
		ID:        "msg_3",
		ParentID:  "msg_2",
		TurnID:    "turn_2",
		Role:      "user",
		CreatedAt: t3,
		Content: []ContentPart{
			{Type: PartText, Text: "how are you?"},
		},
		Status: StatusComplete,
	}

	// Append msg1 and msg2, and point head of 'main' to msg2
	_ = store.AppendNode(msg1)
	_ = store.AppendNode(msg2)
	_ = store.UpdateHead("main", "msg_2")

	// Append msg3 and update branch 'dev' (forking or continuation)
	_ = store.AppendNode(msg3)
	_ = store.UpdateHead("dev", "msg_3")

	// Round-trip check on 'main'
	ctxMain, err := store.LoadBranchContext("main")
	if err != nil {
		t.Fatalf("failed loading main context: %v", err)
	}
	if len(ctxMain) != 2 {
		t.Fatalf("expected 2 messages on main, got %d", len(ctxMain))
	}
	if ctxMain[0].ID != "msg_1" || ctxMain[1].ID != "msg_2" {
		t.Errorf("incorrect chronological order on main: %+v", ctxMain)
	}

	// Round-trip check on 'dev'
	ctxDev, err := store.LoadBranchContext("dev")
	if err != nil {
		t.Fatalf("failed loading dev context: %v", err)
	}
	if len(ctxDev) != 3 {
		t.Fatalf("expected 3 messages on dev, got %d", len(ctxDev))
	}
	if ctxDev[0].ID != "msg_1" || ctxDev[1].ID != "msg_2" || ctxDev[2].ID != "msg_3" {
		t.Errorf("incorrect chronological order on dev: %+v", ctxDev)
	}
}
