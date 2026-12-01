package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestLargeNetworkSourceContinuesModelLoop(t *testing.T) {
	rows := []map[string]any{}
	for i := 0; i < 100; i++ {
		rows = append(rows, map[string]any{"branch_id": fmt.Sprint(i), "quantity": "12", "unit": "м³", "raw_debug": strings.Repeat("private-extra", 300)})
	}
	src := Source{ID: "network", Title: "Обзор", Data: map[string]any{"usage": rows, "alerts": []any{}}}
	raw, _ := json.Marshal(src)
	if len(raw) <= 48<<10 {
		t.Fatal("test source is too small")
	}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var input struct {
			Messages []Message `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
			t.Error(err)
		}
		msg := Message{Content: "Проверьте данные [network]"}
		finish := "stop"
		if calls == 1 {
			msg = Message{Calls: []Call{{ID: "network-1", Type: "function", Function: Function{Name: "network", Arguments: `{}`}}}}
			finish = "tool_calls"
		} else {
			last := input.Messages[len(input.Messages)-1]
			if last.Role != "tool" || len(last.Content) > 48<<10 || strings.Contains(last.Content, "private-extra") || !strings.Contains(last.Content, `"truncated":true`) {
				t.Errorf("unbounded or incomplete projection: len=%d", len(last.Content))
			}
		}
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": msg, "finish_reason": finish}}})
	}))
	defer server.Close()
	s := Service{Clients: map[string]Client{"live": {Config: Config{Endpoint: server.URL}, HTTP: server.Client()}}, Reserve: func(context.Context) (bool, error) { return true, nil }, Call: func(context.Context, string, json.RawMessage) (Source, error) { return src, nil }, FallbackTools: []string{"network"}}
	reply, err := s.Ask(context.Background(), "live", "Проверь сеть", func(context.Context, string) (Source, error) { t.Error("unexpected fallback"); return src, nil }, func(context.Context) error { return nil })
	if err != nil || reply.Mode != "llm" || calls != 2 {
		t.Fatalf("model did not continue: %s %d %v", reply.Mode, calls, err)
	}
	if len(reply.Sources[0].Data.(map[string]any)["usage"].([]map[string]any)) != 100 {
		t.Fatal("full inspection source lost")
	}
}

func TestRemoteFallbackDoesNotAskToSelectAlreadySelectedModel(t *testing.T) {
	s := Service{Clients: map[string]Client{"live": {}}, Reserve: func(context.Context) (bool, error) { return false, nil }, FallbackTools: []string{"network"}}
	reply, err := s.Ask(context.Background(), "live", "Проверь", func(context.Context, string) (Source, error) { return Source{ID: "network"}, nil }, func(context.Context) error { return nil })
	if err != nil || strings.Contains(reply.Answer, "выберите") || !strings.Contains(reply.Notice, "Лимит") {
		t.Fatalf("misleading fallback: %+v %v", reply, err)
	}
}
