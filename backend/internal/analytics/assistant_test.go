package analytics

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"postcode.energy/backend/internal/metering"
)

func TestYandexRecommendationContext(t *testing.T) {
	quantity, priority := "28", "302.40"
	card := Alert{
		Key: metering.Key{BranchID: "internal-branch", ResourceID: "water", Period: "2026-10"},
		ID:  "internal-alert", CalculationID: "internal-calculation",
		Quantity: &quantity, Unit: "м³", Priority: &priority, MoneyStatus: "complete",
		Queue: "check_consumption", Recommendation: "Проверить расход воды.",
		Signals: []Signal{{Basis: "similar_branches", Expected: "23", Excess: "5", Cost: &priority}},
	}
	question := "Как получили 302,40 ₽?"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/v1/chat/completions" ||
			r.Header.Get("Authorization") != "Api-Key test-key" ||
			r.Header.Get("OpenAI-Project") != "test-folder" ||
			r.Header.Get("x-data-logging-enabled") != "false" {
			t.Error("unexpected Yandex request headers")
		}
		var request chatRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		if request.Model != "gpt://test-folder/deepseek-v4.1-flash" ||
			request.ReasoningEffort != "none" || request.MaxCompletionTokens != 512 ||
			len(request.Messages) != 2 || request.Messages[0].Role != "system" || request.Messages[1].Role != "user" {
			t.Errorf("unexpected completion request: %+v", request)
			w.WriteHeader(400)
			return
		}
		prompt := request.Messages[1].Content
		var got recommendationContext
		if err := json.Unmarshal([]byte(prompt), &got); err != nil {
			t.Error(err)
		}
		if got.Question != question || got.ResourceID != "water" || got.Period != "2026-10" ||
			got.Quantity == nil || *got.Quantity != quantity || got.Priority == nil || *got.Priority != priority ||
			len(got.Signals) != 1 || got.Signals[0].Expected != "23" ||
			strings.Contains(prompt, "internal-") {
			t.Errorf("unexpected card context: %s", prompt)
		}
		fmt.Fprint(w, `{"choices":[{"finish_reason":"stop","message":{"content":"  Превышение составило 5 м³. "}}]}`)
	}))
	defer server.Close()
	client := yandexClient{apiKey: "test-key", folderID: "test-folder", endpoint: server.URL + "/v1/chat/completions", http: server.Client()}
	assistant := Assistant{Generate: client.generate, Reserve: func(context.Context) (bool, error) { return true, nil }}
	got := assistant.Recommend(context.Background(), card, question)
	if got != (Recommendation{Answer: "Превышение составило 5 м³.", Source: "llm"}) {
		t.Fatalf("recommendation: %+v", got)
	}
}

func TestRecommendationFallback(t *testing.T) {
	card := Alert{Recommendation: "Сверить показания."}
	want := Recommendation{Answer: card.Recommendation, Source: "rules"}
	t.Run("disabled", func(t *testing.T) {
		assistant := NewYandexAssistant(nil, "test-key", "")
		if got := assistant.Recommend(context.Background(), card, ""); got != want {
			t.Fatalf("disabled: %+v", got)
		}
	})
	t.Run("daily limit", func(t *testing.T) {
		assistant := Assistant{
			Reserve: func(context.Context) (bool, error) { return false, nil },
			Generate: func(context.Context, Alert, string) (string, error) {
				t.Fatal("provider called after exhausting the limit")
				return "", nil
			},
		}
		if got := assistant.Recommend(context.Background(), card, ""); got != want {
			t.Fatalf("limit reached: %+v", got)
		}
	})
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"rate limited", 429, "rate limit"},
		{"invalid response", 200, "not JSON"},
		{"truncated response", 200, `{"choices":[{"finish_reason":"length","message":{"content":"Часть"}}]}`},
		{"timeout", 0, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if tc.status == 0 {
					select {
					case <-r.Context().Done():
					case <-time.After(time.Second):
					}
					return
				}
				w.WriteHeader(tc.status)
				fmt.Fprint(w, tc.body)
			}))
			defer server.Close()
			client := yandexClient{endpoint: server.URL, http: server.Client()}
			client.http.Timeout = 70 * time.Millisecond
			reservations := 0
			assistant := Assistant{Generate: client.generate, Reserve: func(context.Context) (bool, error) {
				reservations++
				return true, nil
			}}
			if got := assistant.Recommend(context.Background(), card, ""); got != want || reservations != 1 {
				t.Fatalf("provider failure: %+v, reservations = %d", got, reservations)
			}
		})
	}
}
