package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSettingsSecretsRolesAndOriginBoundary(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.enc")
	runtime, err := NewRuntime(path, "deployment-secret", Service{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	settings := runtime.Settings()
	settings.Models = []ManagedModel{{Config: Config{ID: "own", Name: "Local", Endpoint: "http://localhost:11434/v1/chat/completions", Model: "qwen", AuthScheme: "Bearer"}, APIKey: "secret-key", Enabled: true, Roles: []string{"operations"}}}
	settings.Policy.Defaults["operations"] = "own"
	if err = runtime.Save(settings); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), "secret-key") || strings.Contains(string(raw), "qwen") {
		t.Fatal("plaintext on disk")
	}
	visible, _ := json.Marshal(runtime.Settings())
	if strings.Contains(string(visible), "secret-key") || strings.Contains(string(visible), "api_key") {
		t.Fatal("key in API settings")
	}
	if len(runtime.ServiceFor("employee").Models()) != 1 || len(runtime.ServiceFor("operations").Models()) != 2 {
		t.Fatal("model role boundary")
	}
	loaded, err := NewRuntime(path, "deployment-secret", Service{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.ServiceFor("operations").Clients["own"].key != "secret-key" {
		t.Fatal("key not restored")
	}
	settings = loaded.Settings()
	settings.Models[0].Endpoint = "http://127.0.0.1:11434/v1/chat/completions"
	if err = loaded.Save(settings); err != nil {
		t.Fatal(err)
	}
	if loaded.ServiceFor("operations").Clients["own"].key != "" {
		t.Fatal("blank key transferred to different origin")
	}
	settings = loaded.Settings()
	settings.Models[0].Endpoint = "http://169.254.169.254/v1/chat/completions"
	if loaded.Save(settings) == nil {
		t.Fatal("metadata origin accepted")
	}
	settings = loaded.Settings()
	settings.Revision--
	if loaded.Save(settings) == nil {
		t.Fatal("stale write accepted")
	}
	if _, err = NewRuntime(path, "different-key", Service{}, nil); err == nil {
		t.Fatal("wrong encryption key accepted")
	}
}
func TestPersistentConversationIsolationAndLogout(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.enc")
	policy := func() Policy { return DefaultPolicy() }
	memory, err := NewPersistentMemory(path, "secret", policy)
	if err != nil {
		t.Fatal(err)
	}
	id, _, _ := memory.Begin("", "owner", "token-and-permissions")
	if err = memory.Finish(id, "owner", "token-and-permissions", "Запомни мой вопрос", "Ответ", true); err != nil {
		t.Fatal(err)
	}
	memory, err = NewPersistentMemory(path, "secret", policy)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = memory.Begin(id, "other", "token-and-permissions"); !errors.Is(err, ErrConversation) {
		t.Fatal("foreign history")
	}
	if _, _, err = memory.Begin(id, "owner", "different-session"); !errors.Is(err, ErrConversation) {
		t.Fatal("cross-session history")
	}
	_, history, err := memory.Begin(id, "owner", "token-and-permissions")
	if err != nil || len(history) != 2 {
		t.Fatal("history not persisted", err)
	}
	if err = memory.ForgetOwner("owner"); err != nil {
		t.Fatal(err)
	}
	memory, _ = NewPersistentMemory(path, "secret", policy)
	if _, _, err = memory.Begin(id, "owner", "token-and-permissions"); !errors.Is(err, ErrConversation) {
		t.Fatal("logout did not erase history")
	}
}
func TestActionLeasePersistenceAndReplay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "actions.enc")
	actions, err := NewActions(path, "secret")
	if err != nil {
		t.Fatal(err)
	}
	input := Action{Owner: "owner", Authority: "scope", BranchID: "branch-b", Kind: "prepare_work", Input: json.RawMessage(`{"title":"Проверка"}`)}
	a, err := actions.Propose(input)
	if err != nil {
		t.Fatal(err)
	}
	duplicate, _ := actions.Propose(input)
	if duplicate.ID != a.ID {
		t.Fatal("duplicate proposal")
	}
	if _, err = actions.Claim(a.ID, "other", "scope"); !errors.Is(err, ErrAccess) {
		t.Fatal("foreign action")
	}
	if _, err = actions.Claim(a.ID, "owner", "other-session"); !errors.Is(err, ErrAccess) {
		t.Fatal("cross-session action")
	}
	if _, err = actions.Claim(a.ID, "owner", "scope"); err != nil {
		t.Fatal(err)
	}
	if _, err = actions.Claim(a.ID, "owner", "scope"); err == nil {
		t.Fatal("double execution")
	}
	actions, err = NewActions(path, "secret")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = actions.Claim(a.ID, "owner", "scope"); err != nil {
		t.Fatal("restart did not release lease", err)
	}
	if _, err = actions.Finish(a.ID, "owner", map[string]string{"work_id": "saved"}, nil); err != nil {
		t.Fatal(err)
	}
	actions, _ = NewActions(path, "secret")
	replay, err := actions.Claim(a.ID, "owner", "scope")
	if err != nil || replay.Status != "applied" || !strings.Contains(string(replay.Result), "saved") {
		t.Fatal("cached action lost", err)
	}
}
func TestExpiredHistoryIsErasedOnDiskWithoutAnotherQuestion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "history.enc")
	policy := func() Policy { return DefaultPolicy() }
	memory, _ := NewPersistentMemory(path, "secret", policy)
	id, _, _ := memory.Begin("", "owner", "scope")
	memory.Finish(id, "owner", "scope", "Вопрос", "Ответ", true)
	memory.now = func() time.Time { return time.Now().Add(25 * time.Hour) }
	if _, _, err := memory.Begin(id, "owner", "scope"); !errors.Is(err, ErrConversation) {
		t.Fatal("expired context accepted")
	}
	reloaded, err := NewPersistentMemory(path, "secret", policy)
	if err != nil || len(reloaded.entries) != 0 {
		t.Fatal("expired text still on disk", err)
	}
}
func TestProviderTimeoutLeavesFallbackContextAlive(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { time.Sleep(time.Second) }))
	defer server.Close()
	service := Service{Clients: map[string]Client{"slow": {Config: Config{Endpoint: server.URL}, HTTP: server.Client()}}, Reserve: func(context.Context) (bool, error) { return true, nil }}
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	reads := 0
	reply, err := service.Ask(ctx, "slow", "Вопрос", func(ctx context.Context, name string) (Source, error) { reads++; return Source{ID: name}, ctx.Err() }, func(ctx context.Context) error { return ctx.Err() })
	if err != nil || reply.Mode != "local" || reads != 3 || ctx.Err() != nil {
		t.Fatalf("fallback lost its budget: %+v %d %v", reply, reads, err)
	}
}
func TestStreamingDeliversTextBeforeCompletion(t *testing.T) {
	delivered := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var input map[string]any
		json.NewDecoder(r.Body).Decode(&input)
		if input["stream"] != true {
			t.Error("stream disabled")
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Начало \"}}]}\n\n")
		w.(http.Flusher).Flush()
		select {
		case <-delivered:
		case <-r.Context().Done():
			return
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"ответа\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n")
	}))
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	count := 0
	client := Client{Config: Config{Endpoint: server.URL}, HTTP: server.Client()}
	result, err := client.Stream(ctx, nil, func(e Event) {
		if e.Type == "delta" {
			count++
			if count == 1 {
				close(delivered)
			}
		}
	})
	if err != nil || result.Content != "Начало ответа" || count != 2 {
		t.Fatalf("not streaming: %+v %v", result, err)
	}
}
