# Неделя 17: включение и пауза Managed Redis

[Чеклист недели 17](week-17-queue-worker.md) · [Terraform Redis](../../infra/terraform-staging-redis/redis.tf)

Redis вынесен в отдельный Terraform root `infra/terraform-staging-redis` и отдельный state `staging-redis/terraform.tfstate`. Он читает ID существующей staging-подсети из state `staging/terraform.tfstate`, но не управляет VM, PostgreSQL и самой подсетью. Команда `destroy` **только с `--environment staging-redis`** удаляет Redis и его security group. Перед каждым apply/destroy проверяй список ресурсов в plan.

## Конфигурация

- Selectel ru-3, Redis 8, Standard 2 vCPU / 4 ГБ RAM / 30 ГБ SSD, 1 нода.
- Приватная подсеть staging `10.30.0.0/24`; входящий TLS-порт 6380 только от `10.30.0.10/32` и `10.30.0.20/32`.
- Секрет Redis создаётся один раз локально в `.terraform-credentials.json` с правами 600 и повторно используется после пересоздания. Значение не выводится в чат, shell history и Terraform output. Terraform state всё равно содержит секрет и требует ограниченного доступа.
- В форме Selectel 10 декабря 2026 показано 5,59 ₽/ч или 4 081 ₽/мес; счёт зависит от фактического времени существования. Одна нода не даёт HA.
- Фактическая read-only проверка `INFO memory`: `maxmemory=3073376256` байт и `maxmemory_policy=noeviction`. При переполнении новая запись должна завершиться ошибкой, а не незаметным удалением задач; издатель оставит outbox-строку неопубликованной и повторит позже.

## Первый запуск

Из корня репозитория; команды выполняет участник:

```bash
scripts/terraform --environment staging-redis configure-redis
scripts/terraform --environment staging-redis init
scripts/terraform --environment staging-redis plan
scripts/terraform --environment staging-redis apply
scripts/terraform --environment staging-redis output staging_redis_connections
```

Перед `apply` убедиться, что plan содержит только новый Redis, security group и два правила, **не** содержит изменений PostgreSQL, VM или сети. Пароль и endpoint не публиковать. После `apply` проверить адрес, TLS и связь с обеих VM; пока эти проверки не выполнены, пункт развёртывания открыт.

Для read-only проверки `AUTH`, `PING`, `maxmemory-policy` и `maxmemory` без установленного `redis-cli` используй из корня репозитория `python3 scripts/check-staging-redis.py`. Скрипт берёт DNS из Terraform output и пароль из локального файла, передаёт его первой VM по SSH stdin, проверяет TLS с CA и не печатает пароль. На второй VM сетевой доступ и TLS проверяем отдельно через SSH ProxyJump.

Первый учебный опыт Streams: `python3 scripts/check-staging-redis.py --demo-stream`. Он создаёт отдельный Stream с префиксом `tickets:week17:lab:`, добавляет фиктивный `booking_id`, читает задачу группой, показывает pending до/после `XACK` и удаляет учебный Stream. Он не меняет PostgreSQL и не запускает рабочий worker. Если соединение оборвётся до очистки, имя Stream видно в выводе для последующей уборки.

## Пауза между занятиями

Если staging должен продолжать принимать брони без Redis, сначала вернуть `tickets_queue_enabled: false` и применить staging Ansible: он остановит publisher/consumer, обе API перестанут писать outbox, а polling-worker снова будет подтверждать брони.

**Если все staging VM тоже замораживаются**, переключать приложение не требуется. Порядок: прекратить пользовательский трафик → остановить обе VM → только после этого удалить Redis. Пока VM остановлены, API, publisher и consumer не создают новых задач. Перед паузой 12 декабря проверены `active_unconfirmed=0` и `unpublished_outbox=0` в managed PostgreSQL. Это снимок состояния, поэтому не создавать новые брони после проверки. Содержимое Redis Streams и DLQ при destroy пропадёт; если там были задачи, они не восстановятся автоматически. Код, PostgreSQL, локальный файл `.terraform-credentials.json` и Terraform state остаются.

```bash
scripts/terraform --environment staging-redis plan -destroy
scripts/terraform --environment staging-redis destroy
```

В destroy plan должны быть **только** Redis, его security group и два правила. После удаления проверить в панели Selectel, что кластер больше не активен и начисления за него прекратились. Не использовать `scripts/terraform --environment staging destroy`: этот root управляет PostgreSQL, VM и сетью.

Проверенный `plan -destroy` перед паузой 12 декабря: `0 to add, 0 to change, 4 to destroy` — только `selectel_dbaas_redis_datastore_v1.staging`, `openstack_networking_secgroup_v2.redis` и два `redis_tls` правила. Сами VM и PostgreSQL не перечислены.

## Возобновление

```bash
scripts/terraform --environment staging-redis plan
scripts/terraform --environment staging-redis apply
scripts/terraform --environment staging-redis output staging_redis_connections
```

Если VM были заморожены с `tickets_queue_enabled: true`, **сначала создать Redis**, а затем возвращать VM в работу. Terraform создаст тот же тип кластера и сетевые правила. DNS-адрес/ID могут измениться: обновить `staging_redis_addr` в Ansible, заново проверить TLS/AUTH и `INFO memory`, применить Ansible после запуска VM. Пароль останется прежним, если локальный `.terraform-credentials.json` сохранён.

**Удаление не сохраняет сообщения Redis Streams и DLQ.** Outbox-строки с `published_at` уже заполненным сами повторно не публикуются. Перед включением очереди после пересоздания нужно вернуть `published_at=NULL` для активных неподтверждённых броней и дать издателю опубликовать их заново. Предикат восстановления: `status='active' AND confirmation_at IS NULL AND expires_at > clock_timestamp()`; обновлять только связанные outbox-строки. Проверить количество кандидатов до UPDATE и состояние после публикации. Если fallback polling-worker уже подтвердил все такие брони, кандидатов будет 0. Бэкапы Selectel — отдельный механизм восстановления кластера, не автоматическое продолжение очереди после обычного `apply`. До проверки этой процедуры не удалять Redis с важными незавершёнными задачами.
