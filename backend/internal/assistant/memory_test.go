package assistant

import (
	"errors"
	"testing"
	"time"
)

func TestConversationIsolationExpiryAndLease(t *testing.T) {
	m := NewMemory()
	now := time.Now()
	m.now = func() time.Time { return now }
	id, history, err := m.Begin("", "alice", "branch-a:permissions-v1")
	if err != nil || len(history) != 0 {
		t.Fatal(err)
	}
	if _, _, err = m.Begin(id, "alice", "branch-a:permissions-v1"); !errors.Is(err, ErrBusy) {
		t.Fatal("parallel request accepted")
	}
	m.Finish(id, "alice", "branch-a:permissions-v1", "Почему рост?", "Ответ [calculation]", true)
	for _, identity := range [][2]string{{"bob", "branch-a:permissions-v1"}, {"alice", "branch-b:permissions-v1"}, {"alice", "branch-a:permissions-v2"}} {
		if _, _, err = m.Begin(id, identity[0], identity[1]); !errors.Is(err, ErrConversation) {
			t.Fatal("scope/owner not isolated")
		}
	}
	_, history, err = m.Begin(id, "alice", "branch-a:permissions-v1")
	if err != nil || len(history) != 2 || history[0].Content != "Почему рост?" {
		t.Fatal("history not preserved")
	}
	history[0].Content = "tampered copy"
	m.Finish(id, "alice", "branch-a:permissions-v1", "", "", false)
	m.Forget(id, "bob")
	_, history, err = m.Begin(id, "alice", "branch-a:permissions-v1")
	if err != nil || history[0].Content != "Почему рост?" {
		t.Fatal("history mutable or other user deleted it")
	}
	m.Finish(id, "alice", "branch-a:permissions-v1", "", "", false)
	now = now.Add(31 * time.Minute)
	if _, _, err = m.Begin(id, "alice", "branch-a:permissions-v1"); !errors.Is(err, ErrConversation) {
		t.Fatal("expired history survived")
	}
}
func TestConversationBoundsAndDeletion(t *testing.T) {
	m := NewMemory()
	id, _, _ := m.Begin("", "a", "s")
	for i := 0; i < 10; i++ {
		m.Finish(id, "a", "s", "q", "answer", true)
		_, history, err := m.Begin(id, "a", "s")
		if err != nil || len(history) > 12 {
			t.Fatal("unbounded history")
		}
	}
	m.Finish(id, "a", "s", "", "", false)
	m.Forget(id, "a")
	if _, _, err := m.Begin(id, "a", "s"); !errors.Is(err, ErrConversation) {
		t.Fatal("deleted history survived")
	}
	for i := 0; i < 300; i++ {
		id, _, err := m.Begin("", "a", "s")
		if err != nil {
			t.Fatal(err)
		}
		m.Finish(id, "a", "s", "q", "a", true)
	}
	if len(m.entries) > 256 {
		t.Fatal("unbounded sessions")
	}
}
