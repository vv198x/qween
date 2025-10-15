package main

import (
	"encoding/json"
	"io"
)

// ChatCompletionRequest структура запроса для чат-комплита
type ChatCompletionRequest struct {
	Model            string                 `json:"model"`
	Messages         []ChatMessage          `json:"messages"`
	Temperature      *float64               `json:"temperature,omitempty"`
	TopP             *float64               `json:"top_p,omitempty"`
	N                *int                   `json:"n,omitempty"`
	Stream           *bool                  `json:"stream,omitempty"`
	Stop             []string               `json:"stop,omitempty"`
	MaxTokens        *int                   `json:"max_tokens,omitempty"`
	PresencePenalty  *float64               `json:"presence_penalty,omitempty"`
	FrequencyPenalty *float64               `json:"frequency_penalty,omitempty"`
	LogitBias        map[string]interface{} `json:"logit_bias,omitempty"`
	User             string                 `json:"user,omitempty"`
	Functions        []Function             `json:"functions,omitempty"`
	FunctionCall     interface{}            `json:"function_call,omitempty"`
	Tools            []Tool                 `json:"tools,omitempty"`
	ToolChoice       interface{}            `json:"tool_choice,omitempty"`
}

// ChatMessage структура сообщения в чате
type ChatMessage struct {
	Role         string        `json:"role"`
	Content      interface{}   `json:"content"`
	Name         string        `json:"name,omitempty"`
	FunctionCall *FunctionCall `json:"function_call,omitempty"`
	ToolCalls    []ToolCall    `json:"tool_calls,omitempty"`
}

// Function структура функции
type Function struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description,omitempty"`
	Parameters  map[string]interface{} `json:"parameters"`
}

// FunctionCall структура вызова функции
type FunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// Tool структура инструмента
type Tool struct {
	Type     string   `json:"type"`
	Function Function `json:"function"`
}

// ToolCall структура вызова инструмента
type ToolCall struct {
	ID       string       `json:"id"`
	Type     string       `json:"type"`
	Function FunctionCall `json:"function"`
}

// CompletionRequest структура запроса для текстового комплита
type CompletionRequest struct {
	Model            string                 `json:"model"`
	Prompt           interface{}            `json:"prompt"`
	Suffix           string                 `json:"suffix,omitempty"`
	MaxTokens        *int                   `json:"max_tokens,omitempty"`
	Temperature      *float64               `json:"temperature,omitempty"`
	TopP             *float64               `json:"top_p,omitempty"`
	N                *int                   `json:"n,omitempty"`
	Stream           *bool                  `json:"stream,omitempty"`
	Logprobs         *int                   `json:"logprobs,omitempty"`
	Echo             *bool                  `json:"echo,omitempty"`
	Stop             []string               `json:"stop,omitempty"`
	PresencePenalty  *float64               `json:"presence_penalty,omitempty"`
	FrequencyPenalty *float64               `json:"frequency_penalty,omitempty"`
	BestOf           *int                   `json:"best_of,omitempty"`
	LogitBias        map[string]interface{} `json:"logit_bias,omitempty"`
	User             string                 `json:"user,omitempty"`
}

// EmbeddingRequest структура запроса для эмбеддингов
type EmbeddingRequest struct {
	Model string      `json:"model"`
	Input interface{} `json:"input"`
	User  string      `json:"user,omitempty"`
}

// GenericRequest общая структура для всех типов запросов
type GenericRequest struct {
	Model string                 `json:"model"`
	Data  map[string]interface{} `json:"-"`
}

// ParseRequest парсит JSON запрос и извлекает модель
func ParseRequest(body io.Reader) (*GenericRequest, error) {
	var data map[string]interface{}
	if err := json.NewDecoder(body).Decode(&data); err != nil {
		return nil, err
	}

	model, ok := data["model"].(string)
	if !ok {
		model = ""
	}

	return &GenericRequest{
		Model: model,
		Data:  data,
	}, nil
}

// UpdateModel обновляет модель в запросе
func (r *GenericRequest) UpdateModel(newModel string) {
	r.Model = newModel
	r.Data["model"] = newModel
}

// ToJSON преобразует запрос обратно в JSON
func (r *GenericRequest) ToJSON() ([]byte, error) {
	return json.Marshal(r.Data)
}
