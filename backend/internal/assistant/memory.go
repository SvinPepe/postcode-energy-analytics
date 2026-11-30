package assistant

import (
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"os"
	"sort"
	"strings"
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
	title        string
	created      time.Time
	turns        []ChatTurn
}

// ChatTurn is display history only. Tool results are never replayed to a model.
type ChatTurn struct {
	Question string `json:"question"`
	Reply    Reply  `json:"reply"`
}
type Chat struct {
	ID      string     `json:"id"`
	Title   string     `json:"title"`
	Created time.Time  `json:"created_at"`
	Updated time.Time  `json:"updated_at"`
	Turns   []ChatTurn `json:"turns,omitempty"`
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
	Owner    string     `json:"owner"`
	Scope    string     `json:"scope"`
	Updated  time.Time  `json:"updated"`
	Messages []Message  `json:"messages"`
	Title    string     `json:"title,omitempty"`
	Created  time.Time  `json:"created,omitempty"`
	Turns    []ChatTurn `json:"turns,omitempty"`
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
		m.entries[id] = &conversation{owner: c.Owner, scope: c.Scope, updated: c.Updated, messages: c.Messages, title: c.Title, created: c.Created, turns: c.Turns}
	}
	return m, nil
}
func (m *Memory) saveLocked() error {
	if m.storage.path == "" {
		return nil
	}
	saved := map[string]savedConversation{}
	for id, c := range m.entries {
		saved[id] = savedConversation{Owner: c.owner, Scope: c.scope, Updated: c.updated, Messages: c.messages, Title: c.title, Created: c.created, Turns: c.turns}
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
				if c.title == "" && !c.busy && (oldest == "" || c.updated.Before(m.entries[oldest].updated)) {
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
	return m.finish(id, owner, scope, question, answer, save, nil)
}
func (m *Memory) FinishChat(id, owner, scope, question string, reply Reply) error {
	return m.finish(id, owner, scope, question, reply.Answer, true, &reply)
}
func (m *Memory) finish(id, owner, scope, question, answer string, save bool, reply *Reply) error {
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
	if reply != nil && c.title != "" {
		if len(c.turns) == 0 && c.title == "Новый чат" {
			c.title = chatTitle(question)
		}
		c.turns = append(c.turns, ChatTurn{Question: question, Reply: *reply})
		keep := len(c.messages) / 2
		if keep < 1 {
			keep = 1
		}
		if len(c.turns) > keep {
			c.turns = c.turns[len(c.turns)-keep:]
		}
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
		if c.owner == owner && c.title == "" {
			delete(m.entries, id)
		}
	}
	return m.saveLocked()
}

func chatTitle(value string) string {
	r := []rune(strings.Join(strings.Fields(value), " "))
	if len(r) > 80 {
		r = append(r[:79], '…')
	}
	return string(r)
}
func (m *Memory) CreateChat(owner, scope string) (Chat, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	count := 0
	for _, c := range m.entries {
		if c.owner == owner && c.title != "" {
			count++
		}
	}
	if count >= 32 || len(m.entries) >= 256 {
		return Chat{}, ErrBusy
	}
	id := uuid.NewString()
	now := m.now()
	c := &conversation{owner: owner, scope: scope, title: "Новый чат", created: now, updated: now}
	m.entries[id] = c
	if err := m.saveLocked(); err != nil {
		delete(m.entries, id)
		return Chat{}, err
	}
	return Chat{ID: id, Title: c.title, Created: now, Updated: now}, nil
}
func (m *Memory) Chats(owner, scope string) []Chat {
	m.mu.Lock()
	defer m.mu.Unlock()
	result := []Chat{}
	for id, c := range m.entries {
		if c.owner == owner && c.scope == scope && c.title != "" && !m.expired(c) {
			result = append(result, Chat{ID: id, Title: c.title, Created: c.created, Updated: c.updated})
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Updated.After(result[j].Updated) })
	return result
}
func (m *Memory) expired(c *conversation) bool {
	retention := 30 * time.Minute
	if m.policy != nil {
		retention = time.Duration(m.policy().RetentionMinutes) * time.Minute
	}
	return !c.busy && m.now().Sub(c.updated) > retention
}
func (m *Memory) Chat(id, owner, scope string) (Chat, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.entries[id]
	if !ok || c.owner != owner || c.scope != scope || c.title == "" || m.expired(c) {
		return Chat{}, ErrConversation
	}
	// Copy through JSON so callers cannot mutate the stored source maps.
	raw, err := json.Marshal(Chat{ID: id, Title: c.title, Created: c.created, Updated: c.updated, Turns: c.turns})
	var result Chat
	if err == nil {
		err = json.Unmarshal(raw, &result)
	}
	return result, err
}
func (m *Memory) RenameChat(id, owner, scope, title string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	c, ok := m.entries[id]
	if !ok || c.owner != owner || c.scope != scope || c.title == "" || m.expired(c) {
		return ErrConversation
	}
	if c.busy {
		return ErrBusy
	}
	title = chatTitle(title)
	if title == "" {
		return ErrConversation
	}
	old := c.title
	c.title = title
	if err := m.saveLocked(); err != nil {
		c.title = old
		return err
	}
	return nil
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
