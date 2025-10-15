#!/bin/bash

set -e  # Выход при ошибке

# Цвета для вывода
RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
NC='\033[0m' # No Color

# Настройки логирования
LOG_FILE="/tmp/qween-deploy-$(date +%Y%m%d_%H%M%S).log"
RSYNC_AVAILABLE=false

# Функция логирования
log() {
    local message="[$(date '+%Y-%m-%d %H:%M:%S')] $1"
    echo -e "${GREEN}${message}${NC}"
    echo "$message" >> "$LOG_FILE"
}

warn() {
    local message="[$(date '+%Y-%m-%d %H:%M:%S')] WARNING: $1"
    echo -e "${YELLOW}${message}${NC}"
    echo "$message" >> "$LOG_FILE"
}

error() {
    local message="[$(date '+%Y-%m-%d %H:%M:%S')] ERROR: $1"
    echo -e "${RED}${message}${NC}"
    echo "$message" >> "$LOG_FILE"
    echo "Лог сохранен в: $LOG_FILE"
    exit 1
}

# Справка по использованию
show_help() {
    echo -e "${GREEN}Использование:${NC}"
    echo "  $0                 - Полный деплой (компиляция + загрузка + перезапуск)"
    echo "  $0 --quick         - Быстрый перезапуск сервиса без пересборки"
    echo "  $0 --help          - Показать эту справку"
    echo ""
    echo -e "${YELLOW}Описание:${NC}"
    echo "  Полный деплой:"
    echo "    1. Компилирует Go приложение"
    echo "    2. Загружает файлы на удаленный сервер w:/opt/nginx-proxy/"
    echo "    3. Пересобирает Docker контейнер"
    echo "    4. Перезапускает сервис qween"
    echo ""
    echo "  Быстрый перезапуск:"
    echo "    1. Только перезапускает существующий контейнер"
    echo "    2. Полезно для применения изменений конфигурации"
    echo ""
    echo -e "${GREEN}Примеры:${NC}"
    echo "  ./deploy.sh                # Полный деплой с компиляцией"
    echo "  ./deploy.sh --quick        # Быстрый перезапуск"
}

# Проверка наличия необходимых команд
check_requirements() {
    log "Проверка требований..."

    if ! command -v go &> /dev/null; then
        error "Go не установлен"
    fi

    if ! command -v scp &> /dev/null; then
        error "scp не установлен"
    fi

    if ! command -v ssh &> /dev/null; then
        error "ssh не установлен"
    fi

    # Проверяем подключение к удаленному серверу
    log "Проверка подключения к удаленному серверу..."
    if ! ssh w "echo 'Подключение успешно'" &> /dev/null; then
        error "Не удается подключиться к удаленному серверу w"
    fi
    log "Подключение к удаленному серверу установлено"

    # Проверяем rsync локально и на удаленном сервере
    if command -v rsync &> /dev/null; then
        log "rsync доступен локально"
        # Проверяем rsync на удаленном сервере
        if ssh w "command -v rsync &> /dev/null"; then
            RSYNC_AVAILABLE=true
            log "rsync доступен на удаленном сервере"
        else
            RSYNC_AVAILABLE=false
            warn "rsync недоступен на удаленном сервере, будет использован scp для storage"
        fi
    else
        RSYNC_AVAILABLE=false
        warn "rsync недоступен локально, будет использован scp для storage"
    fi
}

# Переход в директорию проекта
cd_to_project() {
    log "Переход в директорию qween..."
    cd /root/qween 2>/dev/null || {
        if [[ $(basename "$PWD") == "qween" ]]; then
            log "Уже в директории qween"
        else
            error "Директория qween не найдена"
        fi
    }
}


# Компиляция проекта
compile_project() {
    log "Компиляция проекта..."

    # Проверяем наличие go.mod
    if [[ ! -f "go.mod" ]]; then
        error "go.mod не найден в текущей директории"
    fi

    # Компилируем
    CGO_ENABLED=0 go build -trimpath -v -a -o qween  -ldflags="-w -s" || error "Ошибка компиляции"

    log "Компиляция завершена успешно"
}

# Отправка Docker файла с новым именем
upload_dockerfile() {
    log "Отправка Dockerfile с новым именем..."

    if [[ ! -f "Dockerfile" ]]; then
        error "Dockerfile не найден"
    fi

    NEW_DOCKERFILE_NAME="Dockerfile.qween"

    log "Новое имя Dockerfile: $NEW_DOCKERFILE_NAME"

    scp Dockerfile "w:/opt/nginx-proxy/$NEW_DOCKERFILE_NAME" || error "Ошибка отправки Dockerfile"
    log "Dockerfile отправлен как $NEW_DOCKERFILE_NAME"
}

# Отправка бинарного файла
upload_binary() {
    log "Отправка бинарного файла..."

    if [[ ! -f "qween" ]]; then
        error "Бинарный файл qween не найден"
    fi

    scp qween w:/opt/nginx-proxy/ || error "Ошибка отправки бинарного файла"
    log "Бинарный файл отправлен"
}

# Перезапуск сервиса на удаленном сервере
restart_service() {
    log "Перезапуск qween на удаленном сервере..."

    # Переходим в директорию nginx-proxy на удаленном сервере
    ssh w "cd /opt/nginx-proxy && docker-compose stop qween" || warn "Не удалось остановить qween (возможно, уже остановлен)"

    # Пересобираем контейнер с новыми файлами
    log "Пересборка контейнера qween..."
    ssh w "cd /opt/nginx-proxy && docker-compose build --no-cache qween" || error "Ошибка пересборки контейнера"

    # Запускаем обновленный контейнер
    log "Запуск обновленного контейнера..."
    ssh w "cd /opt/nginx-proxy && docker-compose up -d qween" || error "Ошибка запуска контейнера"

    # Ждем немного и проверяем статус
    log "Проверка статуса сервиса..."
    sleep 10

    if ssh w "cd /opt/nginx-proxy && docker-compose ps qween | grep -q 'Up'"; then
        log "Сервис qween успешно запущен"

        # Дополнительная проверка через HTTP
        log "Проверка HTTP ответа..."
        if ssh w "curl -f -s https://api.averis-prime.ru > /dev/null"; then
            log "HTTP проверка прошла успешно - сервис отвечает"
        else
            warn "HTTP проверка не прошла - возможно, сервис еще запускается"
        fi
    else
        error "Сервис qween не запустился"
    fi

    log "Перезапуск завершен"
}

# Быстрый перезапуск без пересборки (только перезапуск контейнера)
quick_restart() {
    log "Быстрый перезапуск qween без пересборки..."

    ssh w "cd /opt/nginx-proxy && docker-compose restart qween" || error "Ошибка перезапуска контейнера"

    # Ждем немного и проверяем статус
    log "Проверка статуса сервиса..."
    sleep 5

    if ssh w "cd /opt/nginx-proxy && docker-compose ps qween | grep -q 'Up'"; then
        log "Сервис qween успешно перезапущен"

        # Дополнительная проверка через HTTP
        log "Проверка HTTP ответа..."
        if ssh w "curl -f -s https://api.averis-prime.ru > /dev/null"; then
            log "HTTP проверка прошла успешно - сервис отвечает"
        else
            warn "HTTP проверка не прошла - возможно, сервис еще запускается"
        fi
    else
        error "Сервис qween не перезапустился"
    fi

    log "Быстрый перезапуск завершен"
}

# Основная функция
main() {
    # Проверяем параметры командной строки
    if [[ "$1" == "--quick" ]]; then
        log "=== Быстрый перезапуск qween ==="
        check_requirements
        quick_restart
        log "=== Быстрый перезапуск завершен ==="
        return 0
    fi

    if [[ "$1" == "--help" ]]; then
        show_help
        return 0
    fi

    log "=== Начало деплоя qween ==="

    check_requirements
    cd_to_project
    compile_project
    upload_dockerfile
    upload_binary
    restart_service

    log "=== Деплой завершен успешно ==="
    log "Сервис qween обновлен и перезапущен на w:/opt/nginx-proxy/"
}

# Запуск основной функции
main "$@"