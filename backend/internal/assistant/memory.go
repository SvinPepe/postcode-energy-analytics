package assistant

import (
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"os"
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

// Memory retains bounded text and optionally encrypts it on disk. It never
// retains tool results; fresh authorized sources are loaded for each question.
type Memory struct {
	mu      sync.Mutex
	entries map[string]*conversation
	now     func() time.Time
	storage vault
	policy  func() Policy
	dirty   bool
}

func NewMemory() *Memory { return &Memory{entries: map[string]*conversation{}, now: time.Now} }

type savedConversation struct {
	Owner    string    `json:"owner"`
	Scope    string    `json:"scope"`
	Updated  time.Time `json:"updated"`
	Messages []Message `json:"messages"`
}

func NewPersistentMemory(path, secret string, policy func() Policy) (*Memory, error) {
	m := NewMemory()
	m.storage = newVault(path, secret)
	m.policy = policy
	raw, err := m.storage.load()
	if os.IsNotExist(err) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	var saved map[string]savedConversation
	if err = json.Unmarshal(raw, &saved); err != nil {
		return nil, err
	}
	for id, c := range saved {
		m.entries[id] = &conversation{owner: c.Owner, scope: c.Scope, updated: c.Updated, messages: c.Messages}
	}
	return m, nil
}
func (m *Memory) saveLocked() error {
	if m.storage.path == "" {
		return nil
	}
	saved := map[string]savedConversation{}
	for id, c := range m.entries {
		saved[id] = savedConversation{Owner: c.owner, Scope: c.scope, Updated: c.updated, Messages: c.messages}
	}
	raw, err := json.Marshal(saved)
	if err != nil {
		return err
	}
	err = m.storage.save(raw)
	m.dirty = err != nil
	return err
}
func (m *Memory) Begin(id, owner, scope string) (string, []Message, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := m.now()
	retention := 30 * time.Minute
	if m.policy != nil {
		retention = time.Duration(m.policy().RetentionMinutes) * time.Minute
	}
	removed := false
	for key, c := range m.entries {
		if now.Sub(c.updated) > retention && !c.busy {
			delete(m.entries, key)
			removed = true
		}
	}
	if removed {
		if err := m.saveLocked(); err != nil {
			return "", nil, err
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
func (m *Memory) Finish(id, owner, scope, question, answer string, save bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.entries[id]
	if !ok || c.owner != owner || c.scope != scope {
		return nil
	}
	c.busy = false
	c.updated = m.now()
	if !save {
		return nil
	}
	c.messages = append(c.messages, Message{Role: "user", Content: question}, Message{Role: "assistant", Content: answer})
	turns := 6
	if m.policy != nil {
		turns = m.policy().HistoryTurns
	}
	for len(c.messages) > turns*2 || textBytes(c.messages) > turns*4000 {
		c.messages = c.messages[2:]
	}
	return m.saveLocked()
}
func textBytes(messages []Message) int {
	n := 0
	for _, msg := range messages {
		n += len(msg.Content)
	}
	return n
}
func (m *Memory) Forget(id, owner string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if c, ok := m.entries[id]; ok && c.owner == owner {
		delete(m.entries, id)
	}
	return m.saveLocked()
}
func (m *Memory) ForgetOwner(owner string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for id, c := range m.entries {
		if c.owner == owner {
			delete(m.entries, id)
		}
	}
	return m.saveLocked()
}
func (m *Memory) Prune() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	retention := 30 * time.Minute
	if m.policy != nil {
		retention = time.Duration(m.policy().RetentionMinutes) * time.Minute
	}
	changed := m.dirty
	for id, c := range m.entries {
		if !c.busy && m.now().Sub(c.updated) > retention {
			delete(m.entries, id)
			changed = true
		}
	}
	if changed {
		return m.saveLocked()
	}
	return nil
}
