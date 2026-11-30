package assistant

import (
	"errors"
	"github.com/google/uuid"
	"sync"
	"time"
)

var ErrConversation = errors.New("conversation unavailable or scope changed")
var ErrBusy = errors.New("conversation already has an active request")

type conversation struct {
	owner, scope string
	updated      time.Time
	messages     []Message
	busy         bool
}

// Memory retains bounded text in process memory, never tool results or logs.
type Memory struct {
	mu      sync.Mutex
	entries map[string]*conversation
	now     func() time.Time
}

func NewMemory() *Memory { return &Memory{entries: map[string]*conversation{}, now: time.Now} }
func (m *Memory) Begin(id, owner, scope string) (string, []Message, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	for key, c := range m.entries {
		if now.Sub(c.updated) > 30*time.Minute && !c.busy {
			delete(m.entries, key)
		}
	}
	if id == "" {
		if len(m.entries) >= 256 {
			oldest := ""
			for key, c := range m.entries {
				if !c.busy && (oldest == "" || c.updated.Before(m.entries[oldest].updated)) {
					oldest = key
				}
			}
			if oldest == "" {
				return "", nil, ErrBusy
			}
			delete(m.entries, oldest)
		}
		id = uuid.NewString()
		m.entries[id] = &conversation{owner: owner, scope: scope, updated: now}
	}
	c, ok := m.entries[id]
	if !ok || c.owner != owner || c.scope != scope {
		return "", nil, ErrConversation
	}
	if c.busy {
		return "", nil, ErrBusy
	}
	c.busy = true
	c.updated = now
	return id, append([]Message(nil), c.messages...), nil
}
func (m *Memory) Finish(id, owner, scope, question, answer string, save bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.entries[id]
	if !ok || c.owner != owner || c.scope != scope {
		return
	}
	c.busy = false
	c.updated = m.now()
	if !save {
		return
	}
	c.messages = append(c.messages, Message{Role: "user", Content: question}, Message{Role: "assistant", Content: answer})
	for len(c.messages) > 12 || textBytes(c.messages) > 12000 {
		c.messages = c.messages[2:]
	}
}
func textBytes(messages []Message) int {
	n := 0
	for _, msg := range messages {
		n += len(msg.Content)
	}
	return n
}
func (m *Memory) Forget(id, owner string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if c, ok := m.entries[id]; ok && c.owner == owner {
		delete(m.entries, id)
	}
}
