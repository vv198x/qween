package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

// WBCacheEntry структура записи в кэше
type WBCacheEntry struct {
	Data       []byte              // Данные ответа
	StatusCode int                 // HTTP статус код
	Headers    map[string][]string // Заголовки ответа
	Timestamp  time.Time           // Время последнего обновления
}

// WBCache менеджер кэша для WB API
type WBCache struct {
	cache *sync.Map
	ttl   time.Duration // Время жизни записи в кэше
}

// NewWBCache создает новый менеджер кэша
func NewWBCache(ttl time.Duration) *WBCache {
	return &WBCache{
		cache: &sync.Map{},
		ttl:   ttl,
	}
}

// generateKey генерирует ключ для кэша на основе URL, параметров, авторизации и body
func (c *WBCache) generateKey(domain, path, query, authHeader string, body []byte) string {
	// Извлекаем уникальную часть из авторизации (например, последние 8 символов API ключа)
	userID := extractUserID(authHeader)

	normalizedQuery := normalizeQueryForCache(path, query)
	normalizedBody := normalizeBodyForCache(path, body)

	bodyHash := sha256.Sum256(normalizedBody)
	raw := fmt.Sprintf("%s:%s:%s:%s:%x", domain, path, normalizedQuery, userID, bodyHash)
	sum := sha256.Sum256([]byte(raw))
	return fmt.Sprintf("%x", sum)
}

// extractUserID извлекает уникальный идентификатор пользователя из заголовка авторизации
func extractUserID(authHeader string) string {
	if authHeader == "" {
		return "anonymous"
	}

	// WB API использует прямой API ключ в заголовке Authorization
	// Убираем возможные префиксы (Bearer, ApiKey, etc.)
	token := strings.TrimSpace(authHeader)
	if strings.HasPrefix(token, "Bearer ") {
		token = token[7:]
	} else if strings.HasPrefix(token, "ApiKey ") {
		token = token[7:]
	}

	token = strings.TrimSpace(token)

	// Берем последние 8 символов как уникальный ID пользователя
	if len(token) > 8 {
		return token[len(token)-8:]
	}

	return token
}

// Get получает данные из кэша
func (c *WBCache) Get(domain, path, query, authHeader string, body []byte) (*WBCacheEntry, bool) {
	key := c.generateKey(domain, path, query, authHeader, body)

	value, exists := c.cache.Load(key)
	if !exists {
		return nil, false
	}

	entry := value.(*WBCacheEntry)
	return entry, true
}

// Set сохраняет данные в кэш
func (c *WBCache) Set(domain, path, query, authHeader string, body []byte, data []byte, statusCode int, headers map[string][]string) {
	key := c.generateKey(domain, path, query, authHeader, body)

	entry := &WBCacheEntry{
		Data:       data,
		StatusCode: statusCode,
		Headers:    headers,
		Timestamp:  time.Now(),
	}

	c.cache.Store(key, entry)
}

// IsExpired проверяет, истекла ли запись в кэше
func (c *WBCache) IsExpired(entry *WBCacheEntry) bool {
	return time.Since(entry.Timestamp) > c.ttl
}

// Clear полностью очищает кэш
func (c *WBCache) Clear() {
	c.cache = &sync.Map{}
}

// Size возвращает приблизительное количество записей в кэше
func (c *WBCache) Size() int {
	count := 0
	c.cache.Range(func(key, value interface{}) bool {
		count++
		return true
	})
	return count
}

// normalizeQueryForCache приводит порядок параметров к устойчивому виду для чувствительных эндпоинтов
func normalizeQueryForCache(path, raw string) string {
	if raw == "" {
		return ""
	}

	if !shouldNormalizeParamOrder(path) {
		return raw
	}

	values, err := url.ParseQuery(raw)
	if err != nil {
		return raw
	}

	for key, vals := range values {
		// Значения вроде "1,2,3" сортируем побайтно, чтобы состав списков был инвариантен к порядку
		for i, val := range vals {
			if strings.Contains(val, ",") {
				parts := strings.Split(val, ",")
				sort.Strings(parts)
				vals[i] = strings.Join(parts, ",")
			}
		}
		sort.Strings(vals)
		values[key] = vals
	}

	return values.Encode()
}

// normalizeBodyForCache приводит тело запроса к детерминированному виду, чтобы порядок элементов не влиял на кэш
func normalizeBodyForCache(path string, body []byte) []byte {
	if len(body) == 0 || !shouldNormalizeParamOrder(path) {
		return body
	}

	var payload interface{}
	if err := json.Unmarshal(body, &payload); err != nil {
		return body
	}

	normalizeJSONValue(payload)

	normalized, err := json.Marshal(payload)
	if err != nil {
		return body
	}

	return normalized
}

// normalizeJSONValue рекурсивно сортирует срезы простых типов для устойчивости
func normalizeJSONValue(v interface{}) {
	switch current := v.(type) {
	case map[string]interface{}:
		for key, child := range current {
			normalizeJSONValue(child)
			current[key] = child
		}
	case []interface{}:
		for i := range current {
			normalizeJSONValue(current[i])
		}

		if allStrings(current) {
			sort.Slice(current, func(i, j int) bool {
				return current[i].(string) < current[j].(string)
			})
			return
		}

		if allNumbers(current) {
			sort.Slice(current, func(i, j int) bool {
				return current[i].(float64) < current[j].(float64)
			})
		}
	}
}

func allStrings(values []interface{}) bool {
	if len(values) == 0 {
		return false
	}
	for _, v := range values {
		if _, ok := v.(string); !ok {
			return false
		}
	}
	return true
}

func allNumbers(values []interface{}) bool {
	if len(values) == 0 {
		return false
	}
	for _, v := range values {
		if _, ok := v.(float64); !ok {
			return false
		}
	}
	return true
}

// shouldNormalizeParamOrder возвращает true для WB эндпоинтов, где порядок параметров не влияет на ответ
func shouldNormalizeParamOrder(path string) bool {
	path = strings.ToLower(path)
	return strings.Contains(path, "/adv/v3/fullstats") ||
		strings.Contains(path, "/nm-report/detail/history") ||
		strings.Contains(path, "/list/history")
}
