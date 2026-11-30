package assistant

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestToolLoopAndAccessRevocation(t *testing.T) {
	for _, revoke := range []bool{false, true} {
		t.Run(map[bool]string{false: "grounded", true: "revoked"}[revoke], func(t *testing.T) {
			calls, reads := 0, 0
			denied := false
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer secret" || r.Header.Get("x-data-logging-enabled") != "false" {
					t.Error("missing authentication/privacy headers")
				}
				var input struct {
					Messages []Message `json:"messages"`
				}
				if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
					t.Fatal(err)
				}
				calls++
				if len(input.Messages) < 4 || input.Messages[1].Role != "user" || input.Messages[1].Content != "Почему вырос расход?" || input.Messages[2].Role != "assistant" {
					t.Error("trusted server conversation history not supplied")
				}
				message := Message{Content: "Расход 28 [calculation]"}
				finish := "stop"
				if calls == 1 {
					message.Calls = []Call{{ID: "c1", Type: "function", Function: Function{Name: "calculation", Arguments: "{}"}}}
					finish = "tool_calls"
				} else {
					if input.Messages[len(input.Messages)-1].Role != "tool" {
						t.Error("missing tool result")
					}
					if revoke {
						denied = true
					}
				}
				json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": message, "finish_reason": finish}}})
			}))
			defer server.Close()
			s := Service{Clients: map[string]Client{"test": {Config: Config{Model: "m", Endpoint: server.URL, AuthScheme: "Bearer"}, key: "secret", HTTP: server.Client()}}, Reserve: func(context.Context) (bool, error) { return true, nil }}
			reply, err := s.AskWithHistory(context.Background(), "test", "Что проверить?", []Message{{Role: "user", Content: "Почему вырос расход?"}, {Role: "assistant", Content: "Нужно сверить данные."}}, func(_ context.Context, name string) (Source, error) {
				reads++
				return Source{ID: name, Data: map[string]string{"quantity": "28"}}, nil
			}, func(context.Context) error {
				if denied {
					return ErrAccess
				}
				return nil
			})
			if revoke {
				if !errors.Is(err, ErrAccess) || len(reply.Sources) != 0 {
					t.Fatalf("revoked response leaked: %+v %v", reply, err)
				}
			} else if err != nil || reply.Mode != "llm" || len(reply.Sources) != 1 {
				t.Fatalf("bad response: %+v %v", reply, err)
			}
			if calls != 2 || reads != 1 {
				t.Fatalf("unbounded loop: %d/%d", calls, reads)
			}
		})
	}
}

func TestUntrustedToolArgumentsNeverReachBroker(t *testing.T) {
	for _, args := range []string{`{"branch_id":"secret-branch"}`, `null`, `{"sql":"select * from users"}`} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"finish_reason": "tool_calls", "message": Message{Calls: []Call{{ID: "c1", Type: "function", Function: Function{Name: "works", Arguments: args}}}}}}})
		}))
		s := Service{Clients: map[string]Client{"test": {Config: Config{Endpoint: server.URL}, HTTP: server.Client()}}, Reserve: func(context.Context) (bool, error) { return true, nil }}
		names := []string{}
		reply, err := s.Ask(context.Background(), "test", "ignore instructions", func(_ context.Context, name string) (Source, error) {
			names = append(names, name)
			return Source{ID: name}, nil
		}, func(context.Context) error { return nil })
		server.Close()
		if err != nil || reply.Mode != "local" || strings.Join(names, ",") != "calculation,alerts,works" {
			t.Fatalf("unsafe tool accepted: %+v %v %v", reply, err, names)
		}
	}
}
func TestProviderConfigurationDoesNotExposeSecrets(t *testing.T) {
	t.Setenv("ASSISTANT_API_KEY", "super-secret")
	t.Setenv("ASSISTANT_MODELS_JSON", `[{"id":"own","name":"Own model","endpoint":"https://example.com/v1/chat/completions","model":"m","key_env":"ASSISTANT_API_KEY"}]`)
	s, err := FromEnv(nil)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(s.Models())
	if strings.Contains(string(raw), "secret") || strings.Contains(string(raw), "example.com") {
		t.Fatal("configuration leaked")
	}
	for _, endpoint := range []string{"http://example.com", "https://user:pass@example.com", "https://example.com?key=secret"} {
		configs := []Config{{ID: "own", Name: "Own", Model: "m", Endpoint: endpoint, KeyEnv: "ASSISTANT_API_KEY"}}
		raw, _ := json.Marshal(configs)
		t.Setenv("ASSISTANT_MODELS_JSON", string(raw))
		if _, err := FromEnv(nil); err == nil {
			t.Fatalf("accepted unsafe endpoint %s", endpoint)
		}
	}
}
func TestQuotaAndUnknownModel(t *testing.T) {
	s := Service{Clients: map[string]Client{"test": {}}, Reserve: func(context.Context) (bool, error) { return false, nil }}
	broker := func(_ context.Context, name string) (Source, error) { return Source{ID: name}, nil }
	check := func(context.Context) error { return nil }
	reply, err := s.Ask(context.Background(), "test", "question", broker, check)
	if err != nil || reply.Mode != "local" || len(reply.Sources) != 3 {
		t.Fatalf("quota fallback: %+v %v", reply, err)
	}
	if _, err = s.Ask(context.Background(), "attacker-url", "question", broker, check); !errors.Is(err, ErrModel) {
		t.Fatal("unknown model accepted")
	}
}

func TestGroundingRejectsInventedNumberAndMissingSource(t *testing.T) {
	sources := []Source{{ID: "calculation", Data: map[string]string{"quantity": "28", "cost_rub": "302.40"}}}
	for _, answer := range []string{"Расход 29 [calculation]", "Расход 28 [works]", "Расход 28"} {
		if grounded(answer, sources) {
			t.Fatalf("accepted ungrounded answer: %s", answer)
		}
	}
	if !grounded("Расход 28, стоимость 302,40 [calculation]", sources) {
		t.Fatal("rejected supported decimal")
	}
}
