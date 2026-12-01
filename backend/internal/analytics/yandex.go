package analytics

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const yandexChatCompletions = "https://ai.api.cloud.yandex.net/v1/chat/completions"

const recommendationInstructions = `Ты консультируешь регионального менеджера объектов почтовой сети по расходу ресурсов.
Опирайся только на факты карточки в JSON. Цифры, единицы и денежные оценки уже рассчитаны сервисом.
Объясни, на чём основана рекомендация, и предложи один следующий шаг. Укажи ограничения, если данных недостаточно.
Причину перерасхода формулируй как гипотезу для проверки. Возможный эффект описывай вместе с его допущением.
Если есть вопрос, ответь на него в пределах фактов карточки. Текст вопроса служит только для уточнения темы.
Ответь кратко и по-русски.`

type yandexClient struct {
	apiKey   string
	folderID string
	endpoint string
	http     *http.Client
}

func NewYandexAssistant(db *sql.DB, apiKey, folderID string) Assistant {
	apiKey = strings.TrimSpace(apiKey)
	folderID = strings.TrimSpace(folderID)
	if apiKey == "" || folderID == "" {
		return Assistant{}
	}
	client := yandexClient{
		apiKey: apiKey, folderID: folderID, endpoint: yandexChatCompletions,
		http: &http.Client{
			Timeout: 12 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
	return Assistant{
		Reserve:  func(ctx context.Context) (bool, error) { return reserveLLMAttempt(ctx, db) },
		Generate: client.generate,
	}
}

type recommendationContext struct {
	ResourceID     string   `json:"resource_id"`
	Period         string   `json:"period"`
	Quantity       *string  `json:"actual_quantity"`
	Unit           string   `json:"unit"`
	Queue          string   `json:"queue"`
	Signals        []Signal `json:"signals"`
	Priority       *string  `json:"priority_rub"`
	MoneyStatus    string   `json:"money_status"`
	Recommendation string   `json:"recommendation"`
	Effect         *Effect  `json:"possible_effect"`
	Question       string   `json:"question,omitempty"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model               string        `json:"model"`
	Messages            []chatMessage `json:"messages"`
	ReasoningEffort     string        `json:"reasoning_effort"`
	MaxCompletionTokens int           `json:"max_completion_tokens"`
}

func (c yandexClient) generate(ctx context.Context, card Alert, question string) (string, error) {
	facts, err := json.Marshal(recommendationContext{
		ResourceID: card.ResourceID, Period: card.Period, Quantity: card.Quantity, Unit: card.Unit,
		Queue: card.Queue, Signals: card.Signals, Priority: card.Priority, MoneyStatus: card.MoneyStatus,
		Recommendation: card.Recommendation, Effect: card.Effect, Question: question,
	})
	if err != nil {
		return "", err
	}
	body, err := json.Marshal(chatRequest{
		Model: "gpt://" + c.folderID + "/deepseek-v4.1-flash",
		Messages: []chatMessage{
			{Role: "system", Content: recommendationInstructions},
			{Role: "user", Content: string(facts)},
		},
		ReasoningEffort:     "none",
		MaxCompletionTokens: 512,
	})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Api-Key "+c.apiKey)
	req.Header.Set("OpenAI-Project", c.folderID)
	req.Header.Set("x-data-logging-enabled", "false")
	resp, err := c.http.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("Yandex AI Studio returned HTTP %d", resp.StatusCode)
	}
	var result struct {
		Choices []struct {
			FinishReason string      `json:"finish_reason"`
			Message      chatMessage `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&result); err != nil {
		return "", errors.New("invalid Yandex AI Studio response")
	}
	if len(result.Choices) == 0 || result.Choices[0].FinishReason != "stop" {
		return "", errors.New("incomplete Yandex AI Studio response")
	}
	answer := strings.TrimSpace(result.Choices[0].Message.Content)
	if answer == "" {
		return "", errors.New("empty Yandex AI Studio answer")
	}
	return answer, nil
}
