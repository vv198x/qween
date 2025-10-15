# Настройка Cursor для работы с OpenAI Proxy

## Шаг 1: Запуск прокси

Запустите прокси с помощью скрипта:

```bash
./start-proxy.sh
```

Или вручную:

```bash
export OPENAI_BASE_URL="https://foundation-models.api.cloud.ru/v1"
export DEFAULT_MODEL="Qwen/Qwen3-Coder-480B-A35B-Instruct"
export PORT="8080"
nohup ./openai-proxy > proxy.log 2>&1 &
```

## Шаг 2: Настройка Cursor

1. Откройте Cursor
2. Перейдите в настройки (Settings)
3. Найдите раздел "OpenAI API Key"
4. Включите "Override OpenAI Base URL"
5. Установите URL: `http://localhost:8080`
6. Включите "OpenAI API Key" 
7. Введите ваш API ключ: `MWVkNDE3YzEtNGUwYi00ODZlLWJiYzQtOGMyMDUxZjcwMDRi.aca87162f1cf4ffa164d97a9095d53d6`

## Шаг 3: Проверка работы

После настройки все запросы к OpenAI API будут:
- Перехватываться прокси на `localhost:8080`
- Автоматически заменять модель на `Qwen/Qwen3-Coder-480B-A35B-Instruct`
- Пересылаться к `https://foundation-models.api.cloud.ru`

## Логирование

Прокси ведет подробные логи в файле `proxy.log`:

```bash
# Просмотр логов в реальном времени
tail -f proxy.log

# Просмотр последних записей
tail -20 proxy.log
```

## Остановка прокси

```bash
pkill openai-proxy
```

## Тестирование

Проверьте работу прокси:

```bash
# Health check
curl http://localhost:8080/health

# Тестовый запрос
curl -X POST http://localhost:8080/v1/chat/completions \
  -H "Content-Type: application/json" \
  -H "Authorization: Bearer MWVkNDE3YzEtNGUwYi00ODZlLWJiYzQtOGMyMDUxZjcwMDRi.aca87162f1cf4ffa164d97a9095d53d6" \
  -d '{
    "model": "gpt-4",
    "messages": [{"role": "user", "content": "Привет!"}],
    "max_tokens": 50
  }'
```

## Замена моделей

**Любая модель** в запросе автоматически заменяется на `Qwen/Qwen3-Coder-480B-A35B-Instruct`.

Примеры:
- `gpt-4` → `Qwen/Qwen3-Coder-480B-A35B-Instruct`
- `claude-3-opus` → `Qwen/Qwen3-Coder-480B-A35B-Instruct`
- `llama-3-70b` → `Qwen/Qwen3-Coder-480B-A35B-Instruct`
- `random-model-name` → `Qwen/Qwen3-Coder-480B-A35B-Instruct`

## Устранение неполадок

1. **Прокси не запускается**: Проверьте, что порт 8080 свободен
2. **Ошибки подключения**: Убедитесь, что прокси запущен (`curl http://localhost:8080/health`)
3. **Ошибки API**: Проверьте правильность API ключа
4. **Логи**: Изучите `proxy.log` для диагностики проблем 