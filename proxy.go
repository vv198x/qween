package main

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
)

// Proxy структура прокси
type Proxy struct {
	config  *Config
	client  *http.Client
	wbProxy *WBProxy
}

// NewProxy создает новый экземпляр прокси
func NewProxy(config *Config) *Proxy {
	return &Proxy{
		config: config,
		client: &http.Client{
			Timeout: time.Duration(config.RequestTimeout) * time.Second,
		},
		wbProxy: NewWBProxy(config),
	}
}

// HandleRequest обрабатывает входящий запрос
func (p *Proxy) HandleRequest(w http.ResponseWriter, r *http.Request) {
	// Логируем запрос если включено
	if p.config.EnableLogging {
		log.Printf("Received request: %s %s", r.Method, r.URL.Path)
	}

	// Проверяем, что это POST или GET запрос
	if r.Method != "POST" && r.Method != "GET" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	// Проверяем, что путь начинается с /v1/
	if len(r.URL.Path) < 3 || r.URL.Path[:3] != "/v1" {
		http.Error(w, "Invalid path", http.StatusBadRequest)
		return
	}

	var body []byte
	var request *GenericRequest
	var originalModel string

	// Обрабатываем только POST запросы с телом
	if r.Method == "POST" {
		// Читаем тело запроса
		var err error
		body, err = io.ReadAll(r.Body)
		if err != nil {
			log.Printf("Error reading request body: %v", err)
			http.Error(w, "Error reading request body", http.StatusBadRequest)
			return
		}
		defer r.Body.Close()

		// Парсим запрос
		request, err = ParseRequest(bytes.NewReader(body))
		if err != nil {
			log.Printf("Error parsing request: %v", err)
			http.Error(w, "Error parsing request", http.StatusBadRequest)
			return
		}

		// Применяем маппинг модели
		originalModel = request.Model
		newModel := p.mapModel(request.Model)
		request.UpdateModel(newModel)

		if p.config.EnableLogging {
			log.Printf("Model mapping: %s -> %s", originalModel, newModel)
		}
	}

	// Создаем новый запрос к OpenAI API
	// Убеждаемся, что базовый URL заканчивается на /v1/
	baseURL := p.config.OpenAIBaseURL
	if !strings.HasSuffix(baseURL, "/") {
		baseURL += "/"
	}
	if !strings.HasSuffix(baseURL, "/v1/") {
		baseURL += "v1/"
	}

	// Убираем /v1/ из пути запроса, так как он уже есть в базовом URL
	path := r.URL.Path
	if strings.HasPrefix(path, "/v1/") {
		path = path[4:] // убираем "/v1/"
	}

	openAIURL := baseURL + path
	proxyReq, err := http.NewRequestWithContext(r.Context(), r.Method, openAIURL, bytes.NewReader(body))
	if err != nil {
		log.Printf("Error creating proxy request: %v", err)
		http.Error(w, "Error creating proxy request", http.StatusInternalServerError)
		return
	}

	// Копируем заголовки
	for key, values := range r.Header {
		// Пропускаем Authorization заголовок от клиента
		if key == "Authorization" {
			continue
		}
		for _, value := range values {
			proxyReq.Header.Add(key, value)
		}
	}

	// Устанавливаем правильный API ключ для OpenAI
	if p.config.OpenAIAPIKey != "" {
		proxyReq.Header.Set("Authorization", "Bearer "+p.config.OpenAIAPIKey)
	}

	// Обновляем тело запроса с новой моделью только для POST запросов
	if r.Method == "POST" {
		updatedBody, err := request.ToJSON()
		if err != nil {
			log.Printf("Error serializing updated request: %v", err)
			http.Error(w, "Error serializing updated request", http.StatusInternalServerError)
			return
		}
		proxyReq.Body = io.NopCloser(bytes.NewReader(updatedBody))
		proxyReq.ContentLength = int64(len(updatedBody))
	}

	// Выполняем запрос к OpenAI API
	resp, err := p.client.Do(proxyReq)
	if err != nil {
		log.Printf("Error forwarding request to OpenAI: %v", err)
		http.Error(w, "Error forwarding request to OpenAI", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()

	// Копируем заголовки ответа
	for key, values := range resp.Header {
		for _, value := range values {
			w.Header().Add(key, value)
		}
	}

	// Устанавливаем статус код
	w.WriteHeader(resp.StatusCode)

	// Копируем тело ответа
	_, err = io.Copy(w, resp.Body)
	if err != nil {
		log.Printf("Error copying response body: %v", err)
	}

	if p.config.EnableLogging {
		log.Printf("Request completed: %s %s -> %d", r.Method, r.URL.Path, resp.StatusCode)
	}
}

// mapModel применяет маппинг модели
func (p *Proxy) mapModel(model string) string {
	// Возвращаем модель без изменений
	return model
}

// HealthCheck обработчик для проверки здоровья сервиса
func (p *Proxy) HealthCheck(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	fmt.Fprintf(w, `{"status":"ok","timestamp":"%s"}`, time.Now().Format(time.RFC3339))
}

// SetupRoutes настраивает маршруты
func (p *Proxy) SetupRoutes() *http.ServeMux {
	mux := http.NewServeMux()

	// Health check
	mux.HandleFunc("/health", p.HealthCheck)

	// WB API прокси роуты (без JWT аутентификации)
	if p.wbProxy != nil {
		mux.HandleFunc("/seller-analytics/", p.wbProxy.HandleWBRequest)
		mux.HandleFunc("/advert/", p.wbProxy.HandleWBRequest)
	}

	// Проксирование всех запросов к /v1/* с JWT аутентификацией
	jwtMiddleware := JWTMiddleware(p.config)
	mux.HandleFunc("/v1/", jwtMiddleware(p.HandleRequest))

	return mux
}
