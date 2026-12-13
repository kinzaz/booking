# Локальный kind: приложение недели 19

[Конспект и критерии проверки](../learning/week-19-kubernetes-local.md) · [Roadmap](../../roadmap.md)

Это учебный кластер `tickets-week19` на Docker Desktop. Он не подключён к staging в Selectel. PostgreSQL здесь отдельная, с синтетическими данными. Один kind-узел одновременно выполняет роль control plane и размещает Pod приложения. Том local-path не является отказоустойчивым; удаление кластера удаляет учебную базу.

## Схема

```text
Mac --kubectl port-forward--> Service tickets-api:80 --> 2 Pod API:8080
                                                   \--> Service postgres:5432 --> Pod PostgreSQL --> PVC 1Gi
Pod worker ---------------------------------------/
```

Внешний Ingress, frontend, Redis, outbox publisher и confirmation consumer в этой лаборатории не развёрнуты. `QUEUE_CONFIRMATIONS=false`: worker подтверждает бронь через polling PostgreSQL. Локальный экспорт трасс не настроен: OTLP пытается подключиться к localhost:4317 внутри Pod и пишет `connection refused`.

## Создать кластер заново

Запускать из корня репозитория. Перед любой мутацией сверять context. Образ узла можно закрепить для повторения опыта:

```bash
kind create cluster --name tickets-week19 --image kindest/node:v1.37.0
kubectl --context kind-tickets-week19 get nodes
kubectl --context kind-tickets-week19 create namespace tickets-week19
```

Пароль этой учебной PostgreSQL создаётся локально и не попадает в Git или командную строку `kubectl`. Не печатать файл или Secret в конспект:

```bash
( umask 077; openssl rand -hex 24 | tr -d '\n' > /tmp/tickets-week19-pg-password )
kubectl --context kind-tickets-week19 -n tickets-week19 create secret generic postgres-auth --from-file=password=/tmp/tickets-week19-pg-password
rm /tmp/tickets-week19-pg-password
```

Применить хранилище, PostgreSQL и несекретные настройки:

```bash
kubectl --context kind-tickets-week19 apply -f deploy/k8s/week19/postgres-pvc.yaml
kubectl --context kind-tickets-week19 apply -f deploy/k8s/week19/postgres.yaml
kubectl --context kind-tickets-week19 apply -f deploy/k8s/week19/settings.yaml
kubectl --context kind-tickets-week19 -n tickets-week19 rollout status deployment/postgres --timeout=120s
```

При StorageClass `standard` с `WaitForFirstConsumer` PVC может быть `Pending` до появления Pod PostgreSQL. Событие `WaitForFirstConsumer` объясняет ожидание; после запуска Pod ожидается `Bound`.

Собрать два образа по существующему Dockerfile и загрузить их в containerd kind-узла:

```bash
docker build -f app/Dockerfile --target api -t tickets-api:week19 ./app
docker build -f app/Dockerfile --target worker -t tickets-worker:week19 ./app
kind load docker-image tickets-api:week19 --name tickets-week19
kind load docker-image tickets-worker:week19 --name tickets-week19
```

Применить API и worker, дождаться Pod и проверить адресатов Service:

```bash
kubectl --context kind-tickets-week19 apply -f deploy/k8s/week19/api.yaml
kubectl --context kind-tickets-week19 apply -f deploy/k8s/week19/worker.yaml
kubectl --context kind-tickets-week19 -n tickets-week19 rollout status deployment/tickets-api --timeout=120s
kubectl --context kind-tickets-week19 -n tickets-week19 rollout status deployment/tickets-worker --timeout=120s
kubectl --context kind-tickets-week19 -n tickets-week19 get deployment,pods,pvc,service -o wide
kubectl --context kind-tickets-week19 -n tickets-week19 get endpointslice -o wide
```

API стартует с миграциями и синтетическим seed. Две API-реплики используют максимум по 10 соединений PostgreSQL каждая; worker — ещё до 10. Миграции в каждой API-реплике допустимы только для этого учебного опыта; в облачном релизе планируется отдельный шаг миграций.

## Проверить приложение

В одном терминале открыть временный туннель к API. Порт 18080 занят локальным Compose frontend; использовать свободный порт, например 18081:

```bash
kubectl --context kind-tickets-week19 -n tickets-week19 port-forward --address 127.0.0.1 service/tickets-api 18081:80
```

В другом терминале:

```bash
curl -i http://127.0.0.1:18081/health
curl -i http://127.0.0.1:18081/ready
curl -i http://127.0.0.1:18081/api/events
```

Проверять в ответе путь и данные именно kind-кластера. В первом опыте запросы к `127.0.0.1:18080` попали в Nginx локального Compose, тогда как `kubectl port-forward` слушал `[::1]:18080`; наличие HTTP 200 само по себе не доказывало нужную точку входа. После проверки закрыть port-forward через `Ctrl+C`.

Запрос к Service из Pod проверяет внутренний DNS и сетевой путь к API:

```bash
kubectl --context kind-tickets-week19 -n tickets-week19 exec deployment/tickets-api -- wget -qO- http://tickets-api/health
```

## Порядок диагностики

1. `kubectl --context kind-tickets-week19 -n tickets-week19 get deployment,pods,service,endpointslice -o wide`: найти первое звено без готовности или адресатов.
2. `kubectl --context kind-tickets-week19 -n tickets-week19 describe pod POD_NAME`: прочитать назначение узла, причину завершения, probes и Events.
3. `kubectl --context kind-tickets-week19 -n tickets-week19 get events --sort-by=.lastTimestamp`: увидеть ошибки scheduler, kubelet и provisioner.
4. `kubectl --context kind-tickets-week19 -n tickets-week19 logs POD_NAME --previous`: читать предыдущую попытку при перезапусках. Для работающего процесса использовать `logs deployment/tickets-api` или `logs deployment/tickets-worker`.

`Pending/FailedScheduling` возникает до запуска контейнера; `CrashLoopBackOff` означает повторные неудачные запуски; `Running` без `Ready` требует проверки readiness и зависимостей; готовый Pod без адресатов Service требует проверки labels/selector и EndpointSlice. Эти учебные сбои в текущем прохождении не воспроизводились.

## Очистка после завершения лабораторной

Удаление кластера уничтожит его учебный PostgreSQL и local-path том. Выполнять только после сохранения нужных результатов:

```bash
kind delete cluster --name tickets-week19
kind get clusters
```

Существующий локальный Compose и ресурсы Selectel эта команда не удаляет. После удаления `kubectl` может остаться на неработающем context; перед следующей работой проверить `kubectl config current-context`.
