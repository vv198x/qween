#!/bin/bash

# deploy_pro.sh - Скрипт для отправки Docker образа в репозиторий polki.cr.cloud.ru

set -e  # Остановка при ошибке

echo "📁 Переход в папку проекта..."
cd /root/qween

echo "🧪 Сборка Go программы..."
CGO_ENABLED=0 go build -trimpath -v -a -o qween -ldflags="-w -s"

echo "🔧 Запуск Docker службы..."
sudo systemctl start docker

echo "🗑️  Удаление старых образов..."
# Удаляем все образы qween
docker rmi -f $(docker images -q "qween") 2>/dev/null || true
docker rmi -f $(docker images -q "polki.cr.cloud.ru/qween") 2>/dev/null || true

# Генерируем версию на основе timestamp
VERSION=$(date +%Y%m%d%H%M%S)

echo "🔨 Сборка новой версии v${VERSION}..."
docker build --no-cache -t qween .

echo "🏷️  Тегирование для репозитория..."
docker tag qween:latest polki.cr.cloud.ru/qween:v${VERSION}
docker tag qween:latest polki.cr.cloud.ru/qween:latest

echo "📤 Отправка версии v${VERSION} в репозиторий..."
docker push polki.cr.cloud.ru/qween:v${VERSION}

echo "📤 Отправка latest в репозиторий..."
docker push polki.cr.cloud.ru/qween:latest

echo "✅ Новая версия успешно отправлена в репозиторий!"

echo "🚀 Деплой в Kubernetes..."
kubectl set image deployment/qween qween=polki.cr.cloud.ru/qween:v${VERSION}

echo "⏳ Ожидание обновления..."
kubectl rollout status deployment/qween

echo "✅ Деплой завершен! Проверка статуса:"
kubectl get pods -l app=qween
