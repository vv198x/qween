package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strconv"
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

	// Фрагменты fullstats по пользователю/кампании/дате
	fragments *sync.Map
}

// NewWBCache создает новый менеджер кэша
func NewWBCache(ttl time.Duration) *WBCache {
	return &WBCache{
		cache:     &sync.Map{},
		ttl:       ttl,
		fragments: &sync.Map{},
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
	// Фрагменты считаем отдельно и добавляем
	c.fragments.Range(func(key, value interface{}) bool {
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

// ------------------------------
// Fullstats fragmentation support
// ------------------------------

type FullstatsNM struct {
	NmID     int64   `json:"nmId"`
	Name     string  `json:"name"`
	Views    float64 `json:"views"`
	Clicks   float64 `json:"clicks"`
	Orders   float64 `json:"orders"`
	Shks     float64 `json:"shks"`
	Atbs     float64 `json:"atbs"`
	Canceled float64 `json:"canceled"`
	Sum      float64 `json:"sum"`
	SumPrice float64 `json:"sum_price"`
	Cpc      float64 `json:"cpc"`
	Cr       float64 `json:"cr"`
	Ctr      float64 `json:"ctr"`
}

type FullstatsApp struct {
	AppType  int           `json:"appType"`
	Views    float64       `json:"views"`
	Clicks   float64       `json:"clicks"`
	Orders   float64       `json:"orders"`
	Shks     float64       `json:"shks"`
	Atbs     float64       `json:"atbs"`
	Canceled float64       `json:"canceled"`
	Sum      float64       `json:"sum"`
	SumPrice float64       `json:"sum_price"`
	Cpc      float64       `json:"cpc"`
	Cr       float64       `json:"cr"`
	Ctr      float64       `json:"ctr"`
	Nms      []FullstatsNM `json:"nms"`
}

type FullstatsDay struct {
	Date     string         `json:"date"`
	Views    float64        `json:"views"`
	Clicks   float64        `json:"clicks"`
	Orders   float64        `json:"orders"`
	Shks     float64        `json:"shks"`
	Atbs     float64        `json:"atbs"`
	Canceled float64        `json:"canceled"`
	Sum      float64        `json:"sum"`
	SumPrice float64        `json:"sum_price"`
	Cpc      float64        `json:"cpc"`
	Cr       float64        `json:"cr"`
	Ctr      float64        `json:"ctr"`
	Apps     []FullstatsApp `json:"apps"`
}

type FullstatsAdvert struct {
	AdvertID int64          `json:"advertId"`
	Views    float64        `json:"views"`
	Clicks   float64        `json:"clicks"`
	Orders   float64        `json:"orders"`
	Shks     float64        `json:"shks"`
	Atbs     float64        `json:"atbs"`
	Canceled float64        `json:"canceled"`
	Sum      float64        `json:"sum"`
	SumPrice float64        `json:"sum_price"`
	Cpc      float64        `json:"cpc"`
	Cr       float64        `json:"cr"`
	Ctr      float64        `json:"ctr"`
	Days     []FullstatsDay `json:"days"`
}

type fullstatsFragment struct {
	userID   string
	advertID int64
	dateKey  string // YYYY-MM-DD
	day      FullstatsDay
	ts       time.Time
}

func fragmentKey(userID string, advertID int64, dateKey string) string {
	return fmt.Sprintf("fullstats|%s|%d|%s", userID, advertID, dateKey)
}

func normalizeDateKey(dateStr string) string {
	if len(dateStr) >= 10 {
		return dateStr[:10]
	}
	return dateStr
}

// StoreFullstatsFragments парсит ответ fullstats и сохраняет фрагменты по дню и кампании
func (c *WBCache) StoreFullstatsFragments(authHeader string, body []byte) {
	if len(body) == 0 {
		return
	}
	var adverts []FullstatsAdvert
	if err := json.Unmarshal(body, &adverts); err != nil {
		return
	}
	userID := extractUserID(authHeader)
	now := time.Now()
	for _, adv := range adverts {
		for _, d := range adv.Days {
			dk := normalizeDateKey(d.Date)
			key := fragmentKey(userID, adv.AdvertID, dk)
			frag := &fullstatsFragment{
				userID:   userID,
				advertID: adv.AdvertID,
				dateKey:  dk,
				day:      d,
				ts:       now,
			}
			c.fragments.Store(key, frag)
		}
	}
}

// AssembleFullstatsFromFragments собирает ответ из фрагментов по диапазону дат и списку кампаний
func (c *WBCache) AssembleFullstatsFromFragments(authHeader string, rawQuery string) ([]byte, bool, int, map[int64]int) {
	values, err := url.ParseQuery(rawQuery)
	if err != nil {
		return nil, false, 0, nil
	}
	userID := extractUserID(authHeader)

	// Получаем диапазон дат
	dateFrom := values.Get("dateFrom")
	dateTo := values.Get("dateTo")
	if dateFrom == "" && dateTo == "" {
		return nil, false, 0, nil
	}
	if dateFrom == "" {
		dateFrom = dateTo
	}
	if dateTo == "" {
		dateTo = dateFrom
	}
	df := normalizeDateKey(dateFrom)
	dt := normalizeDateKey(dateTo)

	// Список кампаний, поддерживаем несколько возможных ключей
	advertIDs := parseAdvertIDs(values)

	// Собираем фрагменты
	// advertID -> days
	perAdvert := make(map[int64][]FullstatsDay)
	c.fragments.Range(func(key, value interface{}) bool {
		k := key.(string)
		if !strings.HasPrefix(k, "fullstats|") {
			return true
		}
		frag := value.(*fullstatsFragment)
		if frag.userID != userID {
			return true
		}
		// TTL не применяем к фрагментам, ими управляет retention
		if frag.dateKey < df || frag.dateKey > dt {
			return true
		}
		if len(advertIDs) > 0 && !advertIDs[frag.advertID] {
			return true
		}
		perAdvert[frag.advertID] = append(perAdvert[frag.advertID], frag.day)
		return true
	})

	if len(perAdvert) == 0 {
		return nil, false, 0, nil
	}

	// Ожидаемое число дней в диапазоне (включительно)
	daysExpected := 0
	if start, err1 := time.Parse("2006-01-02", df); err1 == nil {
		if end, err2 := time.Parse("2006-01-02", dt); err2 == nil {
			for d := start; !d.After(end); d = d.AddDate(0, 0, 1) {
				daysExpected++
			}
		}
	}

	// Строим ответ
	result := make([]FullstatsAdvert, 0, len(perAdvert))
	perAdvertDays := make(map[int64]int, len(perAdvert))
	for advID, days := range perAdvert {
		// Сортировка по дате
		sort.Slice(days, func(i, j int) bool { return days[i].Date < days[j].Date })
		perAdvertDays[advID] = len(days)

		var totalViews, totalClicks, totalOrders, totalShks, totalAtbs, totalCanceled, totalSum, totalSumPrice float64
		var cpcWeightedSum float64
		for _, d := range days {
			totalViews += d.Views
			totalClicks += d.Clicks
			totalOrders += d.Orders
			totalShks += d.Shks
			totalAtbs += d.Atbs
			totalCanceled += d.Canceled
			totalSum += d.Sum
			totalSumPrice += d.SumPrice
			cpcWeightedSum += d.Cpc * d.Clicks
		}
		var avgCpc, crPct, ctrPct float64
		if totalClicks > 0 {
			avgCpc = cpcWeightedSum / totalClicks
			crPct = (totalOrders / totalClicks) * 100
		}
		if totalViews > 0 {
			ctrPct = (totalClicks / totalViews) * 100
		}

		result = append(result, FullstatsAdvert{
			AdvertID: advID,
			Views:    totalViews,
			Clicks:   totalClicks,
			Orders:   totalOrders,
			Shks:     totalShks,
			Atbs:     totalAtbs,
			Canceled: totalCanceled,
			Sum:      totalSum,
			SumPrice: totalSumPrice,
			Cpc:      avgCpc,
			Cr:       crPct,
			Ctr:      ctrPct,
			Days:     days,
		})
	}

	// Стабильный порядок по advertId
	sort.Slice(result, func(i, j int) bool { return result[i].AdvertID < result[j].AdvertID })

	b, err := json.Marshal(result)
	if err != nil {
		return nil, false, 0, nil
	}
	return b, true, daysExpected, perAdvertDays
}

// PruneOldFragments удаляет фрагменты старше retentionDays
func (c *WBCache) PruneOldFragments(retentionDays int) int {
	if retentionDays <= 0 {
		return 0
	}
	cutoff := time.Now().AddDate(0, 0, -retentionDays)
	removed := 0
	c.fragments.Range(func(key, value interface{}) bool {
		frag := value.(*fullstatsFragment)
		// по дате фрагмента
		if t, err := time.Parse("2006-01-02", frag.dateKey); err == nil {
			if t.Before(cutoff) {
				c.fragments.Delete(key)
				removed++
				return true
			}
		}
		return true
	})
	return removed
}

func parseAdvertIDs(values url.Values) map[int64]bool {
	ids := make(map[int64]bool)
	keys := []string{"advertIds", "advertId", "adverts", "id", "ids", "advert_id"}
	for _, k := range keys {
		if v := values.Get(k); v != "" {
			parts := strings.Split(v, ",")
			for _, p := range parts {
				p = strings.TrimSpace(p)
				if p == "" {
					continue
				}
				if id, err := strconv.ParseInt(p, 10, 64); err == nil {
					ids[id] = true
				}
			}
		}
	}
	return ids
}
