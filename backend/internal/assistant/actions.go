package assistant

import (
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"os"
	"sort"
	"sync"
	"time"
)

type Action struct {
	ID        string          `json:"action_id"`
	Kind      string          `json:"kind"`
	BranchID  string          `json:"branch_id"`
	WorkID    string          `json:"work_id,omitempty"`
	Title     string          `json:"title"`
	Input     json.RawMessage `json:"input"`
	Before    json.RawMessage `json:"before,omitempty"`
	Status    string          `json:"status"`
	Result    json.RawMessage `json:"result,omitempty"`
	Created   time.Time       `json:"created_at"`
	Updated   time.Time       `json:"updated_at"`
	Owner     string          `json:"-"`
	Authority string          `json:"-"`
}
type storedAction struct {
	Action
	Owner     string `json:"owner"`
	Authority string `json:"authority"`
}
type Actions struct {
	mu      sync.Mutex
	entries map[string]storedAction
	storage vault
	dirty   bool
}

func NewActions(path, secret string) (*Actions, error) {
	s := &Actions{entries: map[string]storedAction{}, storage: newVault(path, secret)}
	if path != "" {
		raw, err := s.storage.load()
		if err == nil {
			if err = json.Unmarshal(raw, &s.entries); err != nil {
				return nil, err
			}
		} else if !os.IsNotExist(err) {
			return nil, err
		}
	}
	for id, a := range s.entries {
		if a.Status == "running" {
			a.Status = "pending"
			s.entries[id] = a
		}
	}
	return s, nil
}
func (s *Actions) saveLocked() error {
	raw, err := json.Marshal(s.entries)
	if err != nil {
		return err
	}
	err = s.storage.save(raw)
	s.dirty = err != nil
	return err
}
func (s *Actions) Propose(a Action) (Action, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	for id, entry := range s.entries {
		if now.Sub(entry.Created) > 7*24*time.Hour && entry.Status != "running" {
			delete(s.entries, id)
			continue
		}
		if entry.Status == "pending" && entry.Owner == a.Owner && entry.Authority == a.Authority && entry.Kind == a.Kind && entry.BranchID == a.BranchID && entry.WorkID == a.WorkID && string(entry.Input) == string(a.Input) && string(entry.Before) == string(a.Before) && now.Sub(entry.Created) < 15*time.Minute {
			return entry.Action, nil
		}
	}
	if len(s.entries) >= 1000 {
		return Action{}, errors.New("action journal is full")
	}
	a.ID = uuid.NewString()
	a.Created = now
	a.Updated = now
	a.Status = "pending"
	s.entries[a.ID] = storedAction{Action: a, Owner: a.Owner, Authority: a.Authority}
	if err := s.saveLocked(); err != nil {
		delete(s.entries, a.ID)
		return Action{}, err
	}
	return a, nil
}
func (s *Actions) Claim(id, owner, authority string) (Action, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[id]
	if !ok || entry.Owner != owner || entry.Authority != authority {
		return Action{}, ErrAccess
	}
	if entry.Status == "applied" {
		return entry.Action, nil
	}
	if entry.Status != "pending" || time.Since(entry.Created) > 15*time.Minute {
		return Action{}, ErrConversation
	}
	entry.Status = "running"
	entry.Updated = time.Now()
	s.entries[id] = entry
	if err := s.saveLocked(); err != nil {
		entry.Status = "pending"
		s.entries[id] = entry
		return Action{}, err
	}
	return entry.Action, nil
}
func (s *Actions) Finish(id, owner string, result any, applyErr error) (Action, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[id]
	if !ok || entry.Owner != owner {
		return Action{}, ErrAccess
	}
	if applyErr != nil {
		entry.Status = "pending"
	} else {
		entry.Status = "applied"
		raw, err := json.Marshal(result)
		if err != nil {
			return Action{}, err
		}
		entry.Result = raw
	}
	entry.Updated = time.Now()
	s.entries[id] = entry
	return entry.Action, s.saveLocked()
}
func (s *Actions) List(owner, authority string) []Action {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := []Action{}
	for _, entry := range s.entries {
		if entry.Owner == owner && entry.Authority == authority {
			result = append(result, entry.Action)
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Created.After(result[j].Created) })
	return result
}
func (s *Actions) Prune() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	changed := s.dirty
	for id, entry := range s.entries {
		if entry.Status != "running" && time.Since(entry.Created) > 7*24*time.Hour {
			delete(s.entries, id)
			changed = true
		}
	}
	if changed {
		return s.saveLocked()
	}
	return nil
}
