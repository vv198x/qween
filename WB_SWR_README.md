# WB API Stale-While-Revalidate Implementation

## Что реализовано

### 1. Per-token Rate Limiting для /history
- **Лимит**: 3 запроса в минуту на токен (1 запрос каждые 20 секунд)
- **Scope**: Только для эндпоинтов содержащих "/history"
- **Ключ лимитера**: `history::{userID из токена}`
- **Burst**: 1 (можно сделать один запрос сразу, потом ждать)

### 2. Stale-While-Revalidate (SWR) стратегия
- **Мгновенный ответ**: Кэш отдается сразу, даже если устарел
- **Фоновое обновление**: Запрос к WB API идёт в background
- **Smart refresh**: Обновление только при `?refresh=1` или expired кэше

### 3. Singleflight для дедупликации
- **Защита от "стада"**: Несколько одинаковых запросов объединяются в один
- **Ключ**: `domain|path|query|userID`
- **Background execution**: Фоновые обновления не блокируют друг друга

### 4. Cache status headers
```http
X-Cache: HIT|STALE|MISS
X-Cache-Time: 2025-01-15T10:30:00Z
X-Refresh-Started: true|false
```

## Как использовать на фронтенде

### Быстрая загрузка страницы

```javascript
// 1) Первый запрос - мгновенный из кэша
fetch('/advert/list/history', {
  headers: { 'Authorization': token }
})
.then(response => {
  // Рендерим UI сразу
  renderData(response);

  // Проверяем статус кэша
  const cacheStatus = response.headers.get('X-Cache');
  if (cacheStatus === 'STALE') {
    // Данные устарели, но UI уже показан
    scheduleRefresh();
  }
});

// 2) Опциональный refresh через 500ms
setTimeout(() => {
  fetch('/advert/list/history?refresh=1', {
    headers: { 'Authorization': token }
  })
  .then(response => {
    // Обновляем UI новыми данными если нужно
    if (response.headers.get('X-Refresh-Started') === 'true') {
      // Обновление запущено, можно показать индикатор
    }
  });
}, 500);
```

### Rate limiting на фронте

```javascript
class WBApiClient {
  constructor(token) {
    this.token = token;
    this.lastRefresh = new Map(); // по эндпоинту
  }

  async fetchHistory(params = {}, forceRefresh = false) {
    const key = 'history';
    const now = Date.now();

    // Throttling для refresh запросов (30 сек)
    if (forceRefresh) {
      const lastTime = this.lastRefresh.get(key) || 0;
      if (now - lastTime < 30000) {
        console.log('Refresh throttled');
        forceRefresh = false;
      } else {
        this.lastRefresh.set(key, now);
      }
    }

    const url = `/advert/list/history${forceRefresh ? '?refresh=1' : ''}`;
    return fetch(url, {
      headers: { 'Authorization': this.token }
    });
  }
}
```

## Архитектурные особенности

### Множественные токены
- Каждый токен имеет свой rate limiter
- 5 токенов = 15 запросов/мин к /history (5×3)
- Кэш изолирован по токенам (userID в ключе)

### Производительность
- **Cold start**: ~100-200ms (первый запрос к WB)
- **Warm cache**: ~1-5ms (мгновенный ответ)
- **Stale cache**: ~1-5ms ответ + background refresh

### Fallback стратегия
1. Есть свежий кэш → возвращаем сразу
2. Есть устаревший кэш → возвращаем + обновляем в фоне
3. Нет кэша → синхронный запрос к WB
4. Ошибка WB → возвращаем старый кэш если есть

## Конфигурация

В `config.json` можно настроить:
```json
{
  "wb_config": {
    "cache_ttl": 1,           // часы
    "retry_attempts": 3,
    "retry_delay": 2,         // секунды
    "request_timeout": 180    // секунды для фоновых запросов
  }
}
```

## Мониторинг

Логи содержат информацию о cache status:
```
WB API cache HIT: content-v2.wildberries.ru/advert/list/history
WB API cache STALE: content-v2.wildberries.ru/advert/list/history
WB API cache miss, fetched: content-v2.wildberries.ru/advert/list/history
```

Headers для анализа производительности:
- `X-Cache`: статус кэша
- `X-Cache-Time`: время последнего обновления
- `X-Refresh-Started`: запущено ли фоновое обновление

## Тестирование

Откройте `frontend_example.html` и:

1. **Fast Load Example** - демонстрирует SWR стратегию
2. **Normal Load** - обычный запрос с кэшем
3. **Force Refresh** - принудительное обновление (с throttling)

## Что дальше

1. **Метрики**: Добавить prometheus метрики для cache hit/miss rate
2. **Webhooks**: Invalidation кэша по webhook от WB
3. **Compression**: Gzip сжатие ответов кэша
4. **Persistent cache**: Redis вместо in-memory для кластера