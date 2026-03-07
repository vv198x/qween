package main

import (
	"os"
	"strings"
)

// Config содержит настройки прокси
type Config struct {
	Port           string
	OpenAIBaseURL  string
	OpenAIAPIKey   string // API ключ для OpenAI запросов
	ModelMapping   map[string]string
	DefaultModel   string
	EnableLogging  bool
	RequestTimeout int    // в секундах
	JWTSecret      string // Секретный ключ для JWT валидации

	// WB API настройки
	WBConfig *WBAPIConfig
}

// WBAPIConfig настройки для Wildberries API
type WBAPIConfig struct {
	Enabled         bool
	CacheTTL        int // TTL кэша в часах
	CacheClearHours int // Интервал очистки кэша в часах
	RetryAttempts   int // Количество попыток при ошибках
	RetryDelay      int // Задержка между попытками в секундах

	// Маппинг доменов
	DomainMapping map[string]string

	// Управление фрагментацией fullstats
	FullstatsFragmented     bool // Разбивать кэш fullstats на фрагменты по дню и кампании
	FullstatsPreferAssembly bool // Пытаться собирать ответ из фрагментов при обработке запроса

	// Хранить фрагменты за последние N дней и обновлять только последние M дней
	FullstatsFragmentRetentionDays int // по умолчанию 7
	FullstatsRefreshLastNDays      int // по умолчанию 2
}

// LoadConfig загружает конфигурацию из переменных окружения
func LoadConfig() *Config {
	config := &Config{
		Port:           getEnv("PORT", "7772"),
		OpenAIBaseURL:  getEnv("OPENAI_BASE_URL", "https://foundation-models.api.cloud.ru/v1"),
		OpenAIAPIKey:   getEnv("OPENAI_API_KEY", ""),
		DefaultModel:   getEnv("DEFAULT_MODEL", "Qwen/Qwen3-Coder-480B-A35B-Instruct"),
		EnableLogging:  getEnv("ENABLE_LOGGING", "true") == "true",
		RequestTimeout: 300,
		JWTSecret:      getEnv("JWT_SECRET", "7a9f8e2d6c1b5a4e3f9g8h2i1j0k9l8m7n6o5p4q3r2s1t0u9v8w7x6y5z4a3b2c1d0"),
		WBConfig:       loadWBConfig(),
	}

	// Загружаем маппинг моделей из переменной окружения
	// Формат: "gpt-4:gpt-3.5-turbo,gpt-4-turbo:gpt-3.5-turbo"
	modelMappingStr := getEnv("MODEL_MAPPING", "")
	config.ModelMapping = parseModelMapping(modelMappingStr)

	return config
}

// loadWBConfig загружает конфигурацию WB API
func loadWBConfig() *WBAPIConfig {
	wbConfig := &WBAPIConfig{
		Enabled:         getEnv("WB_ENABLED", "true") == "true",
		CacheTTL:        1,  // 1 час
		CacheClearHours: 24, // 24 часа
		RetryAttempts:   3,  // 3 попытки
		RetryDelay:      30, // 30 секунд
		DomainMapping: map[string]string{
			"seller-analytics": "seller-analytics-api.wildberries.ru",
			"advert":           "advert-api.wildberries.ru",
		},
		FullstatsFragmented:            getEnv("WB_FULLSTATS_FRAGMENTED", "true") == "true",
		FullstatsPreferAssembly:        getEnv("WB_FULLSTATS_PREFER_ASSEMBLY", "true") == "true",
		FullstatsFragmentRetentionDays: 7,
		FullstatsRefreshLastNDays:      2,
	}

	return wbConfig
}

// getEnv получает значение переменной окружения или возвращает значение по умолчанию
func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

// parseModelMapping парсит строку маппинга моделей
func parseModelMapping(mappingStr string) map[string]string {
	mapping := make(map[string]string)

	if mappingStr == "" {
		return mapping
	}

	pairs := strings.Split(mappingStr, ",")
	for _, pair := range pairs {
		parts := strings.Split(strings.TrimSpace(pair), ":")
		if len(parts) == 2 {
			from := strings.TrimSpace(parts[0])
			to := strings.TrimSpace(parts[1])
			mapping[from] = to
		}
	}

	return mapping
}
