package main

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"
	"golang.org/x/time/rate"
)

// WBProxy структура прокси для Wildberries API
type WBProxy struct {
	config *Config
	client *http.Client
	cache  *WBCache

	// Rate limiting для /history эндпоинта
	limMu    sync.Mutex
	limiters map[string]*rate.Limiter

	// Singleflight для дедупликации фоновых обновлений
	sf singleflight.Group
}

// NewWBProxy создает новый экземпляр WB прокси
func NewWBProxy(config *Config) *WBProxy {
	if !config.WBConfig.Enabled {
		return nil
	}

	cacheTTL := time.Duration(config.WBConfig.CacheTTL) * time.Hour
	cache := NewWBCache(cacheTTL)

	proxy := &WBProxy{
		config: config,
		client: &http.Client{
			Timeout: time.Duration(config.RequestTimeout) * time.Second,
		},
		cache:    cache,
		limiters: make(map[string]*rate.Limiter),
	}

	// Запускаем очистку кэша по расписанию
	proxy.startCacheCleaner()

	return proxy
}

// HandleWBRequest обрабатывает запросы к WB API с SWR стратегией
func (p *WBProxy) HandleWBRequest(w http.ResponseWriter, r *http.Request) {
	if p.config.EnableLogging {
		log.Printf("WB API request: %s %s", r.Method, r.URL.Path)
	}

	// Определяем домен WB по пути
	domain, newPath, err := p.resolveDomain(r.URL.Path)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Получаем Authorization заголовок для кэша
	authHeader := r.Header.Get("Authorization")
	if authHeader == "" {
		http.Error(w, "Authorization header required", http.StatusUnauthorized)
		return
	}

	// Формируем query string
	query := r.URL.RawQuery

	// Сохраняем body для фонового обновления
	var savedBody []byte
	if r.Body != nil {
		b, err := io.ReadAll(r.Body)
		if err == nil {
			savedBody = b
			r.Body = io.NopCloser(bytes.NewReader(b))
		}
	}

	cached, ok := p.cache.Get(domain, newPath, query, authHeader, savedBody)
	needRefresh := r.URL.Query().Get("refresh") == "1" || (ok && p.cache.IsExpired(cached))

	if ok {
		// 1) Отдаём кэш сразу (stale-while-revalidate)
		if p.cache.IsExpired(cached) {
			w.Header().Set("X-Cache", "STALE")
		} else {
			w.Header().Set("X-Cache", "HIT")
		}
		w.Header().Set("X-Cache-Time", cached.Timestamp.Format(time.RFC3339))

		// 2) Копируем заголовки из кэша и отправляем ответ
		for key, values := range cached.Headers {
			lowerKey := strings.ToLower(key)
			if lowerKey == "access-control-allow-origin" ||
				lowerKey == "access-control-allow-methods" ||
				lowerKey == "access-control-allow-headers" ||
				lowerKey == "access-control-expose-headers" ||
				lowerKey == "access-control-allow-credentials" {
				continue
			}
			for _, value := range values {
				w.Header().Add(key, value)
			}
		}

		// 3) Запускаем фоновое обновление если нужно
		if needRefresh {
			key := domain + "|" + newPath + "|" + query + "|" + extractUserID(authHeader)
			w.Header().Set("X-Refresh-Started", "true")
			go func() {
				_, _, _ = p.sf.Do(key, func() (any, error) {
					ctx, cancel := context.WithTimeout(context.Background(), time.Duration(p.config.RequestTimeout)*time.Second)
					defer cancel()
					q := query
					if p.config.WBConfig.FullstatsFragmented && p.config.WBConfig.FullstatsRefreshLastNDays > 0 && strings.Contains(newPath, "/adv/v3/fullstats") {
						q = limitQueryToRecentDays(query, p.config.WBConfig.FullstatsRefreshLastNDays)
					}
					return nil, p.fetchAndCacheWith(ctx, domain, newPath, q, authHeader, r.Method, r.Header, savedBody)
				})
			}()
		} else {
			w.Header().Set("X-Refresh-Started", "false")
		}

		w.WriteHeader(cached.StatusCode)
		w.Write(cached.Data)

		if p.config.EnableLogging {
			cacheStatus := "HIT"
			if p.cache.IsExpired(cached) {
				cacheStatus = "STALE"
			}
			log.Printf("WB API cache %s: %s%s", cacheStatus, domain, newPath)
		}
		return
	}

	// Кэша нет → работаем синхронно (первое получение)
	// Попробуем собрать из фрагментов для fullstats, если включено
	if p.config.WBConfig.FullstatsPreferAssembly && r.Method == "GET" && strings.Contains(newPath, "/adv/v3/fullstats") {
		if assembled, okAsm, daysExpected, perAdvDays := p.cache.AssembleFullstatsFromFragments(authHeader, query); okAsm {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("X-Cache", "ASSEMBLED")
			w.Header().Set("X-Refresh-Started", "false")
			w.Header().Set("X-Cache-Time", time.Now().Format(time.RFC3339))
			// X-Cache-Completeness: суммарно полученных дней / ожидаемых
			totalDays := 0
			for _, n := range perAdvDays {
				totalDays += n
			}
			if daysExpected > 0 && len(perAdvDays) > 0 {
				w.Header().Set("X-Cache-Completeness", fmt.Sprintf("%d/%d days", totalDays, daysExpected*len(perAdvDays)))
			}

			// Запишем также в основной кэш для ускорения последующих обращений
			hs := map[string][]string{"Content-Type": {"application/json"}}
			p.cache.Set(domain, newPath, query, authHeader, savedBody, assembled, http.StatusOK, hs)

			w.WriteHeader(http.StatusOK)
			w.Write(assembled)
			if p.config.EnableLogging {
				for advID, got := range perAdvDays {
					if daysExpected > 0 && got != daysExpected {
						log.Printf("[WARN] Incomplete fragments for advertId=%d: got %d, expected %d", advID, got, daysExpected)
					}
				}
				log.Printf("WB API served assembled fullstats from fragments: %s%s", domain, newPath)
			}
			return
		}
	}

	// Кэша нет → работаем синхронно (первое получение)
	if err := p.fetchAndCacheWith(r.Context(), domain, newPath, query, authHeader, r.Method, r.Header, savedBody); err != nil {
		// Если ничего нет в кэше → отдать пустой ответ вместо 504
		empty := []byte(`{"status":"empty","data":[]}`)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-Cache", "EMPTY")
		w.WriteHeader(http.StatusOK)
		w.Write(empty)

		// Фон: попробовать ещё раз обновить
		go func() {
			_, _, _ = p.sf.Do(domain+"|"+newPath+"|"+query+"|"+extractUserID(authHeader),
				func() (any, error) {
					ctx, cancel := context.WithTimeout(context.Background(),
						time.Duration(p.config.RequestTimeout)*time.Second)
					defer cancel()
					q := query
					if p.config.WBConfig.FullstatsFragmented && p.config.WBConfig.FullstatsRefreshLastNDays > 0 && strings.Contains(newPath, "/adv/v3/fullstats") {
						q = limitQueryToRecentDays(query, p.config.WBConfig.FullstatsRefreshLastNDays)
					}
					return nil, p.fetchAndCacheWith(ctx, domain, newPath, q,
						authHeader, r.Method, r.Header, savedBody)
				})
		}()
		return
	}

	if entry, exists := p.cache.Get(domain, newPath, query, authHeader, savedBody); exists {
		w.Header().Set("X-Cache", "MISS")
		w.Header().Set("X-Refresh-Started", "false")
		w.Header().Set("X-Cache-Time", entry.Timestamp.Format(time.RFC3339))

		for key, values := range entry.Headers {
			lowerKey := strings.ToLower(key)
			if lowerKey == "access-control-allow-origin" ||
				lowerKey == "access-control-allow-methods" ||
				lowerKey == "access-control-allow-headers" ||
				lowerKey == "access-control-expose-headers" ||
				lowerKey == "access-control-allow-credentials" {
				continue
			}
			for _, value := range values {
				w.Header().Add(key, value)
			}
		}

		w.WriteHeader(entry.StatusCode)
		w.Write(entry.Data)

		if p.config.EnableLogging {
			log.Printf("WB API cache miss, fetched: %s%s", domain, newPath)
		}
		return
	}

	http.Error(w, "Failed to retrieve cached data", http.StatusInternalServerError)
}

// limiterFor возвращает rate limiter для конкретного токена, метода и пути
func (p *WBProxy) limiterFor(token, method, path string) *rate.Limiter {
	userID := extractUserID(token)

	// Лимитируем /history эндпоинты
	if strings.Contains(path, "nm-report/detail/history") {
		key := "history::" + userID
		p.limMu.Lock()
		defer p.limMu.Unlock()

		if l, ok := p.limiters[key]; ok {
			return l
		}

		// 3 запроса в минуту = 1 запрос каждые 20 секунд, burst=1
		l := rate.NewLimiter(rate.Every(20*time.Second), 1)
		p.limiters[key] = l
		return l
	}

	// Лимитируем только GET /adv/v3/fullstats
	if method == "GET" && (path == "/adv/v3/fullstats" || strings.HasPrefix(path, "/adv/v3/fullstats?")) {
		key := "advert::" + userID + "::fullstats"
		p.limMu.Lock()
		defer p.limMu.Unlock()

		if l, ok := p.limiters[key]; ok {
			return l
		}

		// 1 запрос в минуту = 1 запрос каждые 60 секунд, burst=1
		l := rate.NewLimiter(rate.Every(60*time.Second), 1)
		p.limiters[key] = l
		return l
	}

	return nil
}

// resolveDomain определяет домен WB и новый путь по входящему пути
func (p *WBProxy) resolveDomain(path string) (string, string, error) {
	path = strings.TrimPrefix(path, "/")

	for prefix, domain := range p.config.WBConfig.DomainMapping {
		if strings.HasPrefix(path, prefix+"/") {
			newPath := strings.TrimPrefix(path, prefix)
			return domain, newPath, nil
		}
	}

	return "", "", fmt.Errorf("unknown WB API path: %s", path)
}

// limitQueryToRecentDays модифицирует dateFrom/dateTo в query на последние N дней
func limitQueryToRecentDays(raw string, lastNDays int) string {
	if lastNDays <= 0 {
		return raw
	}
	vals, err := url.ParseQuery(raw)
	if err != nil {
		return raw
	}
	end := time.Now().UTC()
	start := end.AddDate(0, 0, -lastNDays+1)
	vals.Set("dateFrom", start.Format("2006-01-02"))
	vals.Set("dateTo", end.Format("2006-01-02"))
	return vals.Encode()
}

// fetchAndCacheWith выполняет запрос к WB API без зависимости от originalReq.Body
func (p *WBProxy) fetchAndCacheWith(
	ctx context.Context,
	domain, path, query, authHeader, method string,
	headers http.Header, body []byte,
) error {
	url := "https://" + domain + path
	if query != "" {
		url += "?" + query
	}

	// Rate limiting
	if limiter := p.limiterFor(authHeader, method, path); limiter != nil {
		if err := limiter.Wait(ctx); err != nil {
			return err
		}
	}

	isHistory := strings.Contains(path, "nm-report/detail/history")

	var lastErr error
	for attempt := 0; attempt < p.config.WBConfig.RetryAttempts; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(p.config.WBConfig.RetryDelay) * time.Second):
			}
			if p.config.EnableLogging {
				log.Printf("WB API retry attempt %d for %s", attempt+1, url)
			}
		}

		if p.config.EnableLogging && isHistory {
			log.Printf("[DEBUG] history attempt %d → %s", attempt+1, url)
			if body != nil {
				log.Printf("[DEBUG] history body size: %d bytes", len(body))
			}
		}

		req, err := http.NewRequestWithContext(ctx, method, url, bytes.NewReader(body))
		if err != nil {
			lastErr = err
			if p.config.EnableLogging && isHistory {
				log.Printf("[DEBUG] history req creation error: %v", err)
			}
			continue
		}

		for k, vs := range headers {
			for _, v := range vs {
				req.Header.Add(k, v)
			}
		}
		if body != nil {
			req.ContentLength = int64(len(body))
		}

		if p.config.EnableLogging && isHistory && attempt == 0 {
			// Генерируем curl команду только для первой попытки
			curlCmd := fmt.Sprintf("curl -X %s '%s'", method, url)
			for k, vs := range req.Header {
				for _, v := range vs {
					curlCmd += fmt.Sprintf(" -H '%s: %s'", k, v)
				}
			}
			if body != nil {
				curlCmd += fmt.Sprintf(" -d '%s'", string(body))
			}
			log.Printf("[DEBUG] curl command: %s", curlCmd)
		}

		start := time.Now()
		resp, err := p.client.Do(req)
		elapsed := time.Since(start)

		if err != nil {
			lastErr = err
			if p.config.EnableLogging && isHistory {
				log.Printf("[DEBUG] history HTTP error after %s: %v", elapsed, err)
			}
			continue
		}

		respBody, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			lastErr = err
			if p.config.EnableLogging && isHistory {
				log.Printf("[DEBUG] history body read error: %v", err)
			}
			continue
		}

		// Проверяем на rate limit ошибки
		if resp.StatusCode == 429 || resp.StatusCode == 503 {
			lastErr = fmt.Errorf("rate limit error: %d", resp.StatusCode)
			if p.config.EnableLogging && isHistory {
				log.Printf("[DEBUG] history rate limit: %d", resp.StatusCode)
			}
			continue
		}

		// Кэшируем только успешные ответы
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			hs := make(map[string][]string)
			for k, vs := range resp.Header {
				hs[k] = vs
			}
			p.cache.Set(domain, path, query, authHeader, body, respBody, resp.StatusCode, hs)

			// Если это fullstats и фрагментация включена — разложим ответ на фрагменты
			if p.config.WBConfig.FullstatsFragmented && method == "GET" && strings.Contains(path, "/adv/v3/fullstats") {
				p.cache.StoreFullstatsFragments(authHeader, respBody)
			}
			if p.config.EnableLogging && isHistory {
				log.Printf("[DEBUG] history cached successfully")
			}
			return nil
		}

		lastErr = fmt.Errorf("WB API returned status %d", resp.StatusCode)
		if p.config.EnableLogging && isHistory {
			log.Printf("[DEBUG] history bad status: %d", resp.StatusCode)
		}
		continue
	}

	if p.config.EnableLogging && isHistory {
		log.Printf("[DEBUG] history failed after all attempts: %v", lastErr)
	}
	return lastErr
}

// fetchAndCache выполняет запрос к WB API с retry логикой и кэширует результат
func (p *WBProxy) fetchAndCache(domain, path, query, authHeader string, originalReq *http.Request) error {
	url := fmt.Sprintf("https://%s%s", domain, path)
	if query != "" {
		url += "?" + query
	}

	var lastErr error
	for attempt := 0; attempt < p.config.WBConfig.RetryAttempts; attempt++ {
		if attempt > 0 {
			time.Sleep(time.Duration(p.config.WBConfig.RetryDelay) * time.Second)
			if p.config.EnableLogging {
				log.Printf("WB API retry attempt %d for %s", attempt+1, url)
			}
		}

		// Создаем запрос
		req, err := http.NewRequestWithContext(originalReq.Context(), originalReq.Method, url, nil)
		if err != nil {
			lastErr = err
			continue
		}

		// Копируем заголовки
		for key, values := range originalReq.Header {
			for _, value := range values {
				req.Header.Add(key, value)
			}
		}

		// Копируем тело запроса если есть
		if originalReq.Body != nil {
			body, err := io.ReadAll(originalReq.Body)
			if err != nil {
				lastErr = err
				continue
			}
			req.Body = io.NopCloser(bytes.NewReader(body))
			req.ContentLength = int64(len(body))

			// Восстанавливаем тело оригинального запроса для следующих попыток
			originalReq.Body = io.NopCloser(bytes.NewReader(body))
		}

		// Выполняем запрос
		resp, err := p.client.Do(req)
		if err != nil {
			lastErr = err
			continue
		}

		// Читаем ответ
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			lastErr = err
			continue
		}

		// Проверяем на rate limit ошибки
		if resp.StatusCode == 429 || resp.StatusCode == 503 {
			lastErr = fmt.Errorf("rate limit error: %d", resp.StatusCode)
			continue
		}

		// Проверяем код ответа
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			// Кэшируем успешный ответ
			headers := make(map[string][]string)
			for key, values := range resp.Header {
				headers[key] = values
			}

			p.cache.Set(domain, path, query, authHeader, []byte{}, body, resp.StatusCode, headers)
			return nil
		}

		// Не кэшируем ошибки
		lastErr = fmt.Errorf("WB API returned status %d", resp.StatusCode)
		continue
	}

	return lastErr
}

// startCacheCleaner запускает горутину для очистки кэша
func (p *WBProxy) startCacheCleaner() {
	go func() {
		clearInterval := time.Duration(p.config.WBConfig.CacheClearHours) * time.Hour
		ticker := time.NewTicker(clearInterval)
		defer ticker.Stop()

		for range ticker.C {
			oldSize := p.cache.Size()
			p.cache.Clear()
			if p.config.EnableLogging {
				log.Printf("WB cache cleared, removed %d entries", oldSize)
			}
			// Параллельно прунить старые фрагменты (retention)
			if p.config.WBConfig.FullstatsFragmented && p.config.WBConfig.FullstatsFragmentRetentionDays > 0 {
				removed := p.cache.PruneOldFragments(p.config.WBConfig.FullstatsFragmentRetentionDays)
				if p.config.EnableLogging && removed > 0 {
					log.Printf("WB fragment cache pruned, removed %d fragments older than %d days", removed, p.config.WBConfig.FullstatsFragmentRetentionDays)
				}
			}
		}
	}()
}
