# OpenAI API Proxy

Go прокси для OpenAI API, который позволяет изменять названия моделей в запросах перед их отправкой к реальному API.

## Возможности

- Проксирование всех запросов к OpenAI API (`/v1/*`)
- Маппинг моделей (замена одной модели на другую)
- Настройка через переменные окружения
- Логирование запросов
- Health check эндпоинт
- Graceful shutdown

## Установка и запуск

### Требования

- Go 1.21 или выше

### Сборка

```bash
go mod tidy
go build -o openai-proxy
```

### Запуск

```bash
./openai-proxy
```

## Конфигурация

Прокси настраивается через переменные окружения:

| Переменная | Описание | По умолчанию |
|------------|----------|--------------|
| `PORT` | Порт для запуска сервера | `8080` |
| `OPENAI_BASE_URL` | Базовый URL OpenAI API | `https://api.openai.com` |
| `DEFAULT_MODEL` | Модель по умолчанию | `gpt-3.5-turbo` |
| `MODEL_MAPPING` | Маппинг моделей | - |
| `ENABLE_LOGGING` | Включить логирование | `true` |

### Маппинг моделей

Маппинг моделей задается в формате: `исходная_модель:целевая_модель,исходная_модель2:целевая_модель2`

Пример:
```bash
export MODEL_MAPPING="gpt-4:gpt-3.5-turbo,gpt-4-turbo:gpt-3.5-turbo"
```

## Использование

### В Cursor

1. Запустите прокси:
```bash
export MODEL_MAPPING="gpt-4:gpt-3.5-turbo"
./openai-proxy
```

2. В настройках Cursor:
   - Включите "Override OpenAI Base URL"
   - Установите URL: `http://localhost:8080`
   - Включите "OpenAI API Key" и введите ваш ключ

### Тестирование

Проверьте health check:
```bash
curl http://localhost:8080/health
```

Тестовый запрос:
```bash
curl -X POST http://localhost:8080/v1/chat/completions \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer YOUR_API_KEY" \
  -d '{
    "model": "gpt-4",
    "messages": [{"role": "user", "content": "Hello"}],
    "max_tokens": 100
  }'
```

## Поддерживаемые эндпоинты

- `POST /v1/chat/completions` - чат-комплиты
- `POST /v1/completions` - текстовые комплиты  
- `POST /v1/embeddings` - эмбеддинги
- `GET /health` - проверка здоровья сервиса

## Логирование

При включенном логировании (`ENABLE_LOGGING=true`) прокси выводит:
- Входящие запросы
- Маппинг моделей
- Статус завершения запросов
- Ошибки

## Примеры конфигурации

### Замена всех GPT-4 на GPT-3.5
```bash
export MODEL_MAPPING="gpt-4:gpt-3.5-turbo,gpt-4-turbo:gpt-3.5-turbo,gpt-4-32k:gpt-3.5-turbo-16k"
./openai-proxy
```

### Использование кастомного OpenAI API
```bash
export OPENAI_BASE_URL="https://api.openai.com"
export MODEL_MAPPING="gpt-4:gpt-3.5-turbo"
./openai-proxy
```

### Отключение логирования
```bash
export ENABLE_LOGGING="false"
./openai-proxy
``` 