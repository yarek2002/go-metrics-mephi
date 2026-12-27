# Go Metrics

Учебный проект МИФИ. Go-сервис принимает синтетическую телеметрию CPU и RPS, рассчитывает скользящее среднее по 50 событиям и выявляет аномалии при |z| > 2. Приложение разворачивается в Minikube. Redis кэширует результаты анализа, Prometheus собирает метрики, Grafana отображает нагрузку и масштабирование.

## API

| Метод и путь | Назначение |
| --- | --- |
| POST /events | Принимает JSON с полями timestamp, cpu и rps. HTTP 202 означает, что событие поставлено в очередь. При заполненной очереди возвращается 503. |
| GET /analyze | Возвращает последний рассчитанный снимок. При включённом Redis заголовок X-Cache показывает HIT или MISS. |
| GET /healthz | Возвращает HTTP 204 при доступности сервиса. |
| GET /metrics | Отдаёт метрики приложения для Prometheus. |

Пример события:

    {"timestamp":"2026-12-27T12:00:00Z","cpu":50,"rps":1000}

Воркеры обрабатывают события в порядке поступления в очередь своего экземпляра. Новое значение сравнивается с предыдущими 50 наблюдениями, а возвращаемое среднее включает текущее событие. Для постоянного окна отличающееся значение считается аномалией, а неопределённый z-score возвращается как null.

## Локальный запуск

Понадобится Go 1.22 или новее. Из корня проекта:

    go test -count=1 -v ./...
    go run .

Для подключения Redis укажи адрес в переменной REDIS_ADDR. Без неё /analyze читает последний снимок из памяти. Запуск Redis, проверку кэша и измерение локальной нагрузки автоматизирует сценарий:

    powershell.exe -NoProfile -ExecutionPolicy Bypass -File ".\scripts\verify-local.ps1"

Для сценария также нужны Docker Desktop и Python 3.

## Развёртывание в Minikube

Понадобятся Docker Desktop в режиме Linux-контейнеров, Minikube, kubectl и Helm.

    docker build -t go-metrics:local .
    powershell.exe -NoProfile -ExecutionPolicy Bypass -File ".\scripts\deploy-minikube.ps1"
    powershell.exe -NoProfile -ExecutionPolicy Bypass -File ".\scripts\deploy-monitoring.ps1"

Первый сценарий создаёт профиль go-metrics-lab, устанавливает Redis и применяет манифесты Go-сервиса. HPA настроен на 2–5 реплик при целевой загрузке CPU 70%. Второй сценарий обновляет образ приложения и устанавливает Prometheus.

Установка Grafana с готовыми дашбордами:

    helm --kube-context go-metrics-lab upgrade --install grafana oci://ghcr.io/grafana-community/helm-charts/grafana -n monitoring -f k8s/grafana-values.json --wait

Проверка Ingress. Оставь проброс открытым в отдельном терминале:

    minikube -p go-metrics-lab kubectl -- -n ingress-nginx port-forward svc/ingress-nginx-controller 18081:80

    curl.exe -i -H "Host: go-metrics.local" http://127.0.0.1:18081/healthz

## Результаты экспериментов

| Эксперимент | Результат |
| --- | --- |
| Синтетическая проверка аналитики | 23 обнаруженных всплеска, 0 ложных срабатываний. Точность прогноза по 1 − WAPE — 93,9%. |
| Fortio через Ingress внутри Minikube | 1099,9 успешных RPS, 65 984 ответа HTTP 202, p99 19,73 мс. |
| HPA под нагрузкой | Число реплик выросло с 2 до 4, затем до 5. |
| Сравнение Redis и памяти | p95 составил 5,0102 мс с Redis и 4,4879 мс при чтении из памяти. |
| Профилирование ядра аналитики | 430,4 нс на событие в микробенчмарке Go. |

Логи тестов и измерений находятся в evidence. Кластерные манифесты и настройки Helm находятся в k8s.
