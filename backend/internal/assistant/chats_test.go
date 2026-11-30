package assistant

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestNamedChatPersistencePermissionsAndBoundedProviderHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "chats.enc")
	m, err := NewPersistentMemory(path, "secret", func() Policy { return DefaultPolicy() })
	if err != nil {
		t.Fatal(err)
	}
	c, err := m.CreateChat("owner", "permissions")
	if err != nil {
		t.Fatal(err)
	}
	id, _, err := m.Begin(c.ID, "owner", "permissions")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = m.Begin(id, "owner", "permissions"); !errors.Is(err, ErrBusy) {
		t.Fatal("concurrent request accepted")
	}
	reply := Reply{Answer: "Ответ", Mode: "local", Sources: []Source{{ID: "works", Title: "Работы", Data: map[string]string{"secret_display": "Источник только для UI"}}}}
	if err = m.FinishChat(id, "owner", "permissions", "Вопрос", reply); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), "Вопрос") || strings.Contains(string(raw), "secret_display") {
		t.Fatal("unencrypted history")
	}
	m, err = NewPersistentMemory(path, "secret", func() Policy { return DefaultPolicy() })
	if err != nil {
		t.Fatal(err)
	}
	restored, err := m.Chat(id, "owner", "permissions")
	if err != nil || len(restored.Turns) != 1 || len(restored.Turns[0].Reply.Sources) != 1 {
		t.Fatal("chat not restored", err)
	}
	_, history, err := m.Begin(id, "owner", "permissions")
	if err != nil {
		t.Fatal(err)
	}
	for _, msg := range history {
		if strings.Contains(msg.Content, "Источник") {
			t.Fatal("tool result replayed")
		}
	}
	m.Finish(id, "owner", "permissions", "", "", false)
	if len(m.Chats("other", "permissions")) != 0 || len(m.Chats("owner", "new-permissions")) != 0 {
		t.Fatal("chat list leaked")
	}
	if _, err = m.Chat(id, "owner", "new-permissions"); !errors.Is(err, ErrConversation) {
		t.Fatal("old permission history visible")
	}
	m.ForgetOwner("owner")
	if _, err = m.Chat(id, "owner", "permissions"); err != nil {
		t.Fatal("named chat lost at logout")
	}
	m.now = func() time.Time { return time.Now().Add(48 * time.Hour) }
	if _, err = m.Chat(id, "owner", "permissions"); !errors.Is(err, ErrConversation) {
		t.Fatal("expired chat visible")
	}
	if err = m.Prune(); err != nil {
		t.Fatal(err)
	}
}
