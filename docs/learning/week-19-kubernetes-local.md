# Неделя 19. Первый локальный кластер Kubernetes

[Roadmap](../../roadmap.md) · [Неделя 18](week-18-overload.md) · [Архитектура приложения](../architecture/application.md)

Цель: понять модель Kubernetes на собственном приложении, запустить API и фоновые процессы в локальном kind, настроить доступ и конфигурацию, затем самостоятельно найти причины нескольких типовых отказов. Облачный кластер, Helm, GitOps и масштабирование оставляем следующим неделям.

## Как работаем

Начинаем с нуля: сначала подробная теория на простых примерах и схеме нашего приложения, затем проверка понимания своими словами, только потом команды. Идём по одному шагу: объяснение → твой прогноз → твоя команда или правка → разбор вывода → запись наблюдения и галочка. Команды и изменения приложения выполняешь ты; я объясняю, проверяю результаты и веду конспект. Галочка означает проверенный результат, а не только написанный манифест. Секреты и строки подключения с паролями в конспект не копируем. Для каждого опыта записываем команду, симптом, доказательство, причину и исправление.

## Исходная точка

- [x] Текущий staging размещён в Selectel: первая VM `178.72.184.147` с frontend, HAProxy, API и фоновыми процессами; вторая VM с ещё одной API. PostgreSQL и Redis — отдельные managed-сервисы. Это существующий облачный стенд, а не локальный Compose.
- [x] Изучены roadmap и устройство проекта до недели 19. По конспектам: staging использует две реплики API за HAProxy, managed PostgreSQL и Redis Streams; отдельные worker, outbox publisher и confirmation consumer. Часть практики недель 17–18 оставлена открытой и не считается доказанной.
- [x] Локальный Compose изучен как отдельная учебная конфигурация: PostgreSQL, API, polling worker и frontend. Локально `QUEUE_CONFIRMATIONS=false`; publisher и consumer в этом Compose не запущены. API имеет `/health`, `/ready`, `/metrics`; `/ready` проверяет БД. Образ `app/Dockerfile` собирает отдельные targets `api` и `worker`, внутри worker-образа есть также publisher и consumer.
- [x] После вводного разбора проверить на своей машине версии и доступность Docker, `kind`, `kubectl`; записать вывод без личных данных. Проверить свободные CPU, память и диск до запуска кластера. Проверено 13 декабря: Docker 27.3.1, kind 0.33.0, kubectl сначала 1.32.2, после обновления 1.37.4; Docker Desktop выделяет 8 CPU и 3.83 GiB RAM, свободно 21 GiB на файловой системе.
- [ ] Зафиксировать исходное состояние Git и выбрать имя локального кластера и namespace. Не менять живой staging ради этой недели.

## 1. Понять модель до запуска

- [x] Теоретически разобрать исходную задачу на знакомом Compose: размещение реплик, поиск готового экземпляра, замена при сбое и обновление версии. Практика отказа VM относится к прежним неделям.
- [x] Теоретически разобрать желаемое и фактическое состояние и работу контроллеров; изменение числа реплик и смена Pod template подтверждены на API Deployment. Потеря Pod по решению участника не воспроизводилась.
- [x] Разобрать устройство кластера: control plane (API server, etcd, scheduler, controllers) и узел (kubelet, containerd, сеть). В kind сопоставлены Docker-контейнер узла и системные Pod в `kube-system`; создан Pod приложения.
- [x] Нарисовать путь запроса: Mac через port-forward → API Pod → локальная PostgreSQL; внутри кластера проверен Service. Внешний Ingress пропущен, поэтому полный внешний путь не проверен.
- [ ] Своими словами объяснить: кластер, control plane, node, Pod, container, Deployment, ReplicaSet, Service, EndpointSlice, namespace, label и selector. Показать, какие объекты желаемого состояния создаём мы и какие поддерживает контроллер.
- [x] Разобрать цикл `kubectl apply` → API server → scheduler → kubelet → готовность Pod → Service. На PostgreSQL увидели Pending → Running/PVC Bound; на API — Pod Ready и ответ пользовательского сценария.
- [x] Сопоставить Compose и Kubernetes: разные конфигурации и тома; `service` Compose не равен Kubernetes Service. Отсутствие `depends_on` разобрано; фактическое поведение при потере БД/Redis отдельно не проверено.
- [ ] Проверить reconciliation на своём приложении: удалить один API Pod при двух репликах и увидеть создание замены и обновление EndpointSlice. **Пропущено по решению участника:** механизм подробно разобран, но опыт не выполнялся.

## 2. Создать локальный кластер и освоить диагностику

- [x] Создать kind-кластер и отдельный namespace; записать context и узлы. Кластер `tickets-week19`: один узел `tickets-week19-control-plane` Ready, context `kind-tickets-week19`, namespace `tickets-week19` Active.
- [x] Сверить minor-версии `kubectl` и API server: после обновления клиент v1.37.4, API server v1.37.0. Обе версии в одной minor-линии и соответствуют официальной политике совместимости.
- [ ] Исследовать системные Pod и события командами `kubectl get`, `describe`, `logs`, `get events`; объяснить, какую информацию даёт каждая команда.
- [x] Зафиксировать способ загрузки локально собранных образов в kind и проверить их наличие. `kind load docker-image ... --name tickets-week19`; API-образ подтверждён `crictl images`, worker-образ фактически запустился в Pod. Теги `tickets-api:week19` и `tickets-worker:week19`.

## 3. Перенести минимальный рабочий путь

- [x] Выбрать локальную PostgreSQL для учебного кластера, определить хранение данных и правило удаления учебной среды. Использованы отдельная PostgreSQL 16, PVC 1Gi и local-path StorageClass с Delete при удалении PVC; managed staging БД не подключалась. Одиночный PostgreSQL Deployment — только учебная схема, не production HA.
- [x] Подготовить манифесты конфигурации, PostgreSQL, API Deployment и внутренних Service. Namespace создан, ConfigMap передаёт несекретные параметры API/worker, пароль PostgreSQL находится в Secret без значения в Git. Secret требует контроля доступа; его название само по себе не гарантирует шифрование.
- [ ] Собрать и загрузить API-образ, применить манифесты, дождаться готовности. `/health` через Service, `/ready` и `/api/events` через port-forward проверены; **`/metrics` пропущен по решению участника**. Сквозная проверка Prometheus не выполнялась.
- [x] Увеличить API Deployment с одной до двух реплик через манифест. Проверено: два Pod `1/1 Running` на одном kind-узле, ReplicaSet desired/current/ready 2, EndpointSlice с двумя адресами.
- [x] Развернуть polling worker как отдельный Deployment с `QUEUE_CONFIRMATIONS=false`; проверить по логам и GET брони, что он действительно работает. Подтверждена одна учебная отметка `confirmation_at`; входящий Service worker не нужен.
- [ ] Разобрать и устранить локальную ошибку экспорта трасс: API/worker пытаются отправлять OTLP на `localhost:4317` внутри собственного Pod, где collector отсутствует. **Оставлено открытым:** участник решил пропустить мониторинг; ошибка известна, экспорт трасс в kind не работает.
- [ ] Если переносим полный путь недели 17: отдельно подключить локальный Redis, publisher и consumer, включить очередь лишь после сквозной проверки. Для них использовать отдельные Deployment и команды запуска из worker-образа. Зафиксировать проверку брони → outbox → очередь → подтверждение; до этого не считать очередь перенесённой.

## 4. Сеть и HTTP-маршрутизация

- [x] Проверить DNS-имя Service, selector и EndpointSlice. Запрос из Pod к `http://tickets-api/health` успешен; EndpointSlice после rollout содержал только два новых готовых API Pod.
- [ ] Настроить локальный HTTP-вход (Ingress с установленным controller либо Gateway с подходящей реализацией). **Пропущено по решению участника:** controller и Ingress не установлены, внешний маршрут не проверен. Разобрана схема Ingress → Service → Pod.
- [ ] Проверить запрос к API по внешнему локальному маршруту. Если подключаем frontend, проверить также `/api` и выдачу статических файлов. Сравнить `port-forward`, ClusterIP и HTTP-вход.

## 5. Ресурсы, жизненный цикл и probes

- [x] Задать CPU и memory requests/limits для API и worker как стартовые учебные значения. Теоретически разобраны размещение, CPU throttling и OOM; значения не измерены как оптимальные, опыт `Pending` пропущен.
- [ ] Настроить API startup, readiness и liveness probes. Связать их с существующими `/health` и `/ready`; проверить, что liveness не перезапускает процесс лишь из-за временной недоступности БД.
- [ ] Для worker выбрать осмысленную проверку жизни процесса; не копировать HTTP-probe API. Проверить поведение при выключении процесса и при временной ошибке зависимости.
- [ ] Проверить graceful termination: сигнал остановки, время завершения, удаление API из endpoints, отсутствие лишних ошибок на одном учебном запросе. Записать, что действительно наблюдали.

## 6. Преднамеренные неисправности и разбор

Для каждого опыта сначала запиши прогноз, затем симптом, команды диагностики, корневую причину, исправление и повторную проверку. После опыта верни рабочую конфигурацию.

- [ ] Ошибка конфигурации: неверное имя ключа ConfigMap/Secret или DSN. **Пропущено по решению участника:** отдельный Pod с неверным ключом Secret не создавали, симптом и событие в кластере не наблюдали.
- [ ] Ошибка selector или порта Service: Pod готов, но HTTP через Service не работает. Проверить Service, EndpointSlice и прямой запрос к Pod.
- [ ] Нехватка ресурсов для размещения: сделать учебный Pod `Pending` из-за завышенного request. **Пропущено по решению участника:** манифест не создавали, `FailedScheduling` в локальном кластере не наблюдали; теоретическая разница request/limit разобрана.
- [ ] Превышение memory limit или сбой процесса: увидеть restart count и причину завершения; отличить `OOMKilled` от `CrashLoopBackOff` и ошибки probe. Не нагружать рабочие сервисы ради этого опыта, если достаточно отдельного учебного Pod.
- [ ] Неверная probe: увидеть, как readiness убирает Pod из endpoints, а liveness перезапускает его. Исправить интервалы/путь и повторно проверить.

## 7. Итог и критерий завершения

- [x] Сохранить манифесты, команды запуска и очистки, схему трафика и краткий runbook диагностики в репозитории. Значения секретов не сохранены. [Runbook локального kind](../runbooks/kind-week19.md).
- [ ] Запустить smoke после чистого создания кластера и после исправления каждого сбоя. Записать версии образов, число готовых Pod, результат HTTP и логи фонового процесса.
- [ ] Ответить без подсказки: почему Pod `Pending`, почему контейнер перезапускается, почему `Running` не значит `Ready`, почему Service без endpoints не доставляет запрос, чем различаются три probe и requests/limits.
- [x] Записать судьбу кластера: `tickets-week19` пока оставлен для продолжения недели 19 и проверки манифестов; удалить командой из runbook после завершения локальных опытов, перед переходом к облачному кластеру. Удаление пока не выполнялось.

## Журнал практики

### Промежуточный итог 13 декабря 2026

На одном локальном kind-узле работают PostgreSQL с PVC 1Gi, две API-реплики и один polling worker. Пароль находится в локальном Kubernetes Secret, общие несекретные параметры — в ConfigMap. Подтверждены DNS/Service/EndpointSlice, смена ReplicaSet при изменении шаблона API, штатное завершение старого worker при Recreate и один сквозной сценарий брони с `confirmation_at`, подтверждённый GET и логом worker. Внешний Ingress, полный поток Redis/outbox/consumer, мониторинг, искусственные сбои и опыт потери Pod не проверялись (часть пропущена по решению участника). Локальный кластер оставлен для продолжения, данные синтетические. Команды повторения и очистки — в [runbook](../runbooks/kind-week19.md). Неделя не помечена как полностью пройденная по практическим критериям roadmap.

### 12 декабря 2026 — подготовка

Создан план по roadmap и устройству текущего репозитория. Участник уточнил, что Kubernetes ранее не изучал: начинаем с подробной теории с нуля, без команд до разбора модели и проверки понимания. Также уточнена текущая облачная топология staging: две VM в Selectel, managed PostgreSQL и Redis. Локальный kind — учебная лабораторная недели 19 по roadmap; Managed Kubernetes и подключение существующих managed-сервисов — неделя 20. Живой локальный кластер, версии инструментов и работоспособность манифестов ещё не проверены.

| Шаг | Прогноз | Команда/изменение | Наблюдение | Причина/вывод | Статус |
|---|---|---|---|---|---|

### 13 декабря 2026 — начало теории

Участник уточнил модель: в облачном кластере VM может быть рабочим узлом; несколько Pod могут работать на одном узле. Увеличение числа Pod и увеличение числа VM — разные операции. Существующие Selectel Managed PostgreSQL и Redis при будущем переносе остаются внешними сервисами. Первая тема по чеклисту — какие задачи текущего staging уже решены вручную через VM, Compose, Ansible и HAProxy, и какую часть управления берёт Kubernetes. Практические галочки пока не ставим.

Теоретический пример: Deployment требует две реплики API, фактически осталась одна. Контроллеры видят расхождение и создают новый Pod; scheduler выбирает узел с подходящими ресурсами; kubelet на узле запускает контейнер через container runtime. Если места нет, Pod остаётся Pending. Service должен направлять трафик только к готовым Pod. Этот пример пока объяснён помощником, проверка понимания и практика впереди.

Разобрана топология учебного кластера: control plane содержит API server, etcd, controllers и scheduler; на рабочих узлах работают kubelet, container runtime и Pod приложения. Deployment и Service — объекты управления, не отдельные VM. Managed PostgreSQL и Redis остаются вне кластера. Следующая тема — Pod и его отличие от контейнера.

Pod — единица размещения на одном узле. В простом случае в нём один контейнер API; контейнеры одного Pod делят сеть и могут использовать localhost. Pod имеет временный IP и может быть заменён. При падении процесса kubelet может перезапустить контейнер в том же Pod; при потере Pod ReplicaSet создаёт замену. API и worker требуют разных Deployment, так как их число копий и жизненный цикл различаются. Теорию объяснили; практическая проверка впереди.

Deployment описывает число реплик и шаблон Pod. Он управляет ReplicaSet; ReplicaSet поддерживает число подходящих Pod. Смена шаблона, например версии образа, создаёт новый ReplicaSet и позволяет постепенно заменять Pod. Labels и selectors определяют принадлежность Pod, но две реплики сами по себе не гарантируют размещение на разных узлах. Слово «плечо» — разговорное название независимой ветви/пути обработки, не объект Kubernetes: в текущем staging им могут называть путь HAProxy → API на конкретной VM. Значение всегда уточняем по контексту.

Service даёт стабильное имя и адрес для группы Pod, выбираемой по labels/selector. EndpointSlice отражает текущие адреса и готовность адресатов. Внутренний Service не создаёт внешний HTTP-вход: внешний клиент сначала должен попасть на компонент маршрутизации, который направит запрос к Service. Отсутствие endpoints ищем в selector, метках и readiness. Теория Service изложена; проверка в локальном кластере впереди.

Путь HTTP-запроса: браузер → внешний адрес/входной HTTP-компонент → правило маршрутизации `/api` → внутренний Service `tickets-api` → готовый Pod API → внешний Managed PostgreSQL. В локальной лаборатории доступ будет с компьютера участника, без публичного облачного адреса. Worker, publisher и consumer инициируют исходящие подключения и не требуют входящего Service для пользовательских запросов.

Namespace группирует имена объектов, но сам по себе не создаёт отдельную VM или сетевую изоляцию. Labels — метки объектов; selectors — условия выбора по меткам. Service с selector `app=tickets-api` должен находить Pod API с той же меткой. `port` Service может отличаться от `targetPort` приложения; для текущего Go API ожидается 8080. Ошибка selector может оставить работающие Pod без адресатов Service.

Цепочка применения YAML: `kubectl` отправляет объект API server, состояние сохраняется, контроллер Deployment создаёт ReplicaSet, ReplicaSet создаёт Pod, scheduler выбирает узел, kubelet через container runtime запускает контейнер, readiness допускает Pod к трафику через Service. Успешный `kubectl apply` означает принятие описания, но не готовность API или успешный пользовательский сценарий. Для диагностики ищем первое нарушенное звено.

Три probes: startup даёт время на первоначальный запуск и при длительной неудаче ведёт к перезапуску; readiness управляет допуском Pod к трафику Service без перезапуска; liveness перезапускает контейнер при повторной неудаче. Для API `/ready` проверяет БД и является кандидатом на readiness, `/health` — кандидатом на liveness после проверки фактической семантики. Зависимость от БД нельзя бездумно делать liveness: общий сбой БД вызовет перезапуск всех API, не исправив причину. `Running`, `Ready` и успешный smoke — разные уровни доказательства.

Requests и limits разобраны на примере API: scheduler учитывает requests при размещении Pod на узле; limits ограничивают работу контейнера. Недостаток места по request даёт Pending/FailedScheduling до запуска. CPU limit может вызвать throttling и рост задержки; превышение memory limit может завершить контейнер с OOMKilled. Значения для проекта пока не выбраны и не измерены.

Первый локальный вывод участника: macOS arm64, Docker CLI/Engine 27.3.1, Docker Desktop 4.35.1, context `desktop-linux`, сервер Docker отвечает (`linux/arm64`). `kubectl` client v1.32.2 установлен; `kind` отсутствует (`command not found`). `docker system df`: 34 образа, 20.64 GB (18.45 GB reclaimable); build cache 21.44 GB; эти числа показывают занятое Docker место, но не свободный диск или выделенную Docker память. Проверка инструментов остаётся открытой до установки kind и проверки ресурсов. Ничего не удаляли.

Участник сообщил, что установил `kind`. Версия и успешный запуск команды ещё не показаны; CPU/память Docker и свободный диск также не проверены. Следующий шаг — read-only проверка этих трёх параметров до создания кластера.

Проверка выполнена: `kind v0.33.0` на darwin/arm64; Docker Engine видит 8 CPU и 4 109 737 984 байт памяти (около 3.83 GiB); на файловой системе `/System/Volumes/Data` доступно 21 GiB, занято 89%. Первый кластер планируем с одним kind-узлом, чтобы не расходовать ограниченную память на дополнительные узлы. Перед созданием проверяем текущие kube-контексты и существующие kind-кластеры.

Проверка контекстов: в kubeconfig есть `docker-desktop` и `minikube`; текущий context — `minikube`. `kind get clusters` вернул `No kind clusters found`. При ограничении Docker памяти около 3.83 GiB перед созданием kind проверяем, не работает ли одновременно minikube.

`minikube status` завершился ошибкой `No such container: minikube`: текущий kube-context существует, но сам minikube сейчас не запущен. `docker ps` показал четыре работающих контейнера локального Compose: frontend, worker, API (healthy), PostgreSQL (healthy). Это не облачный staging. Перед созданием kind проверяем их фактическое потребление памяти, ничего не останавливая.

Снимок `docker stats --no-stream`: frontend 13.37 MiB, worker 13.52 MiB, API 12.17 MiB, PostgreSQL 51.61 MiB; сумма около 90.67 MiB. Это память самих четырёх контейнеров в момент снимка, а не весь расход Docker Desktop. Переходим к созданию одного kind-узла с именем кластера `tickets-week19`.

Участник выполнил `kind create cluster --name tickets-week19`: kind сообщил успех всех этапов, включая запуск control plane, CNI и StorageClass, и переключил context на `kind-tickets-week19`. Образ узла `kindest/node:v1.37.0`. Фактический вывод `kubectl get nodes` и Docker-контейнер узла ещё не получены. Обнаружен разрыв версий: `kubectl` 1.32.2 против Kubernetes 1.37.0; официальная политика поддерживает клиент в пределах ±1 minor от API server. Перед дальнейшей работой обновляем клиент до 1.36 или 1.37 (либо 1.38 при доступности) и проверяем фактическую версию API server.

`command -v kubectl` показал `/opt/homebrew/bin/kubectl`; `brew list --versions kubectl kubernetes-cli` дважды показал Homebrew formula `kubernetes-cli 1.32.2` (два имени одной формулы). Источник клиента установлен; следующий шаг — обновление этой формулы и проверка версии.

После `brew upgrade kubernetes-cli` участник получил `kubectl Client Version: v1.37.4`, Kustomize v5.8.1. Версия клиента теперь соответствует minor 1.37 образа kind-узла. Фактическую версию API server и статус узла ещё проверяем.

Проверка кластера: current-context `kind-tickets-week19`; `kubectl version` — client v1.37.4, server v1.37.0. `kubectl get nodes -o wide`: один узел `tickets-week19-control-plane`, роль control-plane, статус Ready, internal IP 172.25.0.2, Debian 13, runtime containerd 2.3.4. `docker ps` показывает одноимённый Docker-контейнер `kindest/node:v1.37.0`, Up 4 minutes. Namespace приложения ещё не создан.

Участник сообщил результат создания namespace: `namespace/tickets-week19 created`; read-only проверка показала `tickets-week19 Active`. Для дальнейших изменений используем явный context `kind-tickets-week19` и namespace `tickets-week19`.

Первый снимок `kube-system`: запущены и Ready `kube-apiserver`, `etcd`, `kube-controller-manager`, `kube-scheduler`, два CoreDNS, kindnet и kube-proxy; у всех 0 рестартов, все на единственном узле `tickets-week19-control-plane`. Управляющие static Pod, kindnet и kube-proxy показали IP узла 172.25.0.2; CoreDNS получили Pod IP 10.244.0.2 и 10.244.0.4. Две копии CoreDNS на одном узле не дают защиты от отказа этого узла. Проверка событий/логов и namespace приложения ещё впереди.

Проверка namespace приложения: `kubectl get pods -n tickets-week19` и `kubectl get events -n tickets-week19` оба вернули `No resources found`. Это ожидаемо: namespace существует, но манифесты приложения ещё не применялись. Следующий read-only опыт — `describe` и `logs` работающего системного Pod, чтобы освоить диагностический порядок до намеренных сбоев.

Участник направил работу дальше без опыта `describe`/`logs` CoreDNS. Этот диагностический опыт остаётся открытым, вернёмся к нему на объектах собственного приложения. Код проверен перед проектированием: API требует `DATABASE_URL`; по умолчанию запускает миграции, `/health` отвечает без БД, `/ready` делает DB Ping. Локальный Compose использует PostgreSQL 16 с отдельным volume и `QUEUE_CONFIRMATIONS=false`. Следующий шаг — спроектировать изолированную локальную PostgreSQL в кластере и конфигурацию API, не подключая kind к managed staging БД.

Проверка хранилища kind: StorageClass `standard` (default), provisioner `rancher.io/local-path`, reclaimPolicy `Delete`, volumeBindingMode `WaitForFirstConsumer`, allowVolumeExpansion `false`. Для локальной PostgreSQL выбрано отдельное учебное хранилище в kind; фактический PVC/PV и сохранность данных ещё не проверены. Из-за WaitForFirstConsumer PVC может оставаться Pending до появления Pod-потребителя — не считать это ошибкой без событий.

Участник создал `deploy/k8s/week19/postgres-pvc.yaml` с PVC `postgres-data`, namespace `tickets-week19`, StorageClass `standard`, `ReadWriteOnce`, `1Gi`. Файл просмотрен в репозитории; `kubectl apply --dry-run=client -f ... -o name` вернул `persistentvolumeclaim/postgres-data`. Первая sandbox-попытка не смогла подключиться к локальному API server; dry-run повторён с разрешённым доступом и прошёл. Манифест ещё не применён. Разъяснено: PVC просит дисковое хранилище, не оперативную память; выделение тома в этом классе ожидает первого Pod-потребителя.

После применения PVC участник показал `postgres-data Pending`, StorageClass `standard`, без связанного VOLUME/CAPACITY в возрасте 0 секунд. Это согласуется с `WaitForFirstConsumer`, но событие PVC ещё не просмотрено; фактическое выделение PV не проверено. Следующий шаг — `kubectl describe pvc` и чтение Events.

`kubectl describe pvc postgres-data` подтвердил `Status: Pending`, `Volume:` пустой, `Used By: <none>` и событие `WaitForFirstConsumer: waiting for first consumer to be created before binding`. Следовательно, ожидание объясняется политикой StorageClass, а не наблюдаемой ошибкой provisioner. `pvc-protection` finalizer защищает PVC от удаления, пока объект используется. Следующий шаг — создать локальный Secret для пароля PostgreSQL без записи значения в Git.

Участник создал Secret `postgres-auth` в namespace `tickets-week19`; безопасная проверка `kubectl get secret` показала `TYPE Opaque`, `DATA 1`. Сам пароль в чат и конспект не выводился. Удаление временного файла `/tmp/tickets-week19-pg-password` участник отдельно не подтвердил. Следующий шаг — манифесты локальной PostgreSQL: Service с постоянным DNS-именем и одиночный учебный Deployment с PVC и ссылкой на ключ `password` Secret.

Участник создал `deploy/k8s/week19/postgres.yaml`. Файл просмотрен: Service `postgres` выбирает `app: tickets-postgres`; Deployment `postgres` создаёт один Pod с той же меткой, `strategy: Recreate`, образ `postgres:16-alpine`, пароль из `postgres-auth/password`, PVC `postgres-data` монтируется в `/var/lib/postgresql/data`, readiness — `pg_isready`; requests/limits указаны. `git diff --check` прошёл. Манифест ещё не применён, работа PostgreSQL и PVC Bound не проверены. Участник спросил о роли Dockerfile/Compose: объясняем цепочку Dockerfile → image → Kubernetes Pod и отдельную роль Compose как локального способа запуска.

Уточнена граница Compose/Kubernetes: Kubernetes не читает существующий `deploy/compose.yaml` и не подхватывает его volume автоматически. Общими могут быть контейнерный образ и исходный код; настройки сети, переменные, проверки, том и жизненный цикл описываются отдельными Kubernetes-объектами. Данные существующего Compose volume не переносятся в PVC без отдельной миграции. Текущие Compose и kind — две независимые локальные среды.

Участник применил `postgres.yaml`: созданы Service `postgres` (ClusterIP 10.96.132.156:5432) и Deployment `postgres`. Немедленный снимок в возрасте 0 секунд: Pod `postgres-6ccbbfb67f-q5d7c` 0/1 Pending, PVC `postgres-data` Pending без VOLUME. Это пока не доказательство ошибки: scheduler и local-path provisioner ещё должны назначить узел и привязать том. Следующий шаг — повторный снимок и при необходимости события Pod/PVC.

Повторная проверка через 2m46s: Pod PostgreSQL `1/1 Running`, рестартов 0; PVC `postgres-data Bound` к PV `pvc-c8db7728-f77e-44a2-b846-549a7de23a6e`, 1Gi, RWO, StorageClass `standard`; PV `Bound`, claim `tickets-week19/postgres-data`, reclaim policy `Delete`. Это подтверждает работу provisioning/binding после появления первого потребителя. SQL-запрос и EndpointSlice Service ещё не проверены.

Участник направил работу к API без предложенных SQL-проверки PostgreSQL и просмотра EndpointSlice Service `postgres`. Эти проверки остаются открытыми; статус Pod 1/1 и Bound PVC не доказывают полный сетевой путь API → БД. Следующий шаг — собрать API-образ из существующего `app/Dockerfile` и загрузить его в kind.

`docker image inspect tickets-api:week19` подтвердил локальный образ Docker Desktop: ID `sha256:3094351447a8a5bbf878b8970f921166af763c008d1806185c5125d9651f344a`, architecture arm64, size 14,918,917 байт (~14.2 MiB). Вывод `docker build` не прислан, поэтому фиксируем наличие образа, но не журнал сборки. Образ ещё не загружен в узел kind и Deployment API не создан.

`kind load docker-image tickets-api:week19 --name tickets-week19` сообщил, что образ с тем же ID ранее отсутствовал на узле `tickets-week19-control-plane`, и начал загрузку; ошибки в присланном выводе нет. Наличие образа в containerd узла ещё проверим read-only командой до Deployment API.

`docker exec tickets-week19-control-plane crictl images tickets-api` показал строку `docker.io/library/tickets-api:week19` (14.9 MB) в containerd узла; команда также вывела другие образы. Образ доступен для Pod kind. Далее готовим API Deployment с одной репликой для первого запуска и Service; пароль PostgreSQL читаем из Secret перед сборкой `DATABASE_URL` через подстановку переменной окружения Kubernetes. После проверки первого Pod масштабируем API до двух.

Участник создал `deploy/k8s/week19/api.yaml`; файл прочитан. Service `tickets-api` выбирает `app: tickets-api`, порт 80 → 8080. Deployment с одной репликой имеет ту же метку, локальный образ `tickets-api:week19` с `imagePullPolicy: Never`, `POSTGRES_PASSWORD` из `postgres-auth/password`, затем `DATABASE_URL` с `$(POSTGRES_PASSWORD)` и адресом Service `postgres`; startup/liveness используют `/health`, readiness `/ready`; requests/limits указаны. `git diff --check` прошёл. Манифест ещё не применён, работу API не проверяли.

После применения `api.yaml` участник показал: Deployment `tickets-api` 1/1 Ready/Available, ReplicaSet `tickets-api-55458c6866` desired/current/ready 1, Pod `tickets-api-55458c6866-dsngk` 1/1 Running, 0 рестартов; Service `tickets-api` ClusterIP 10.96.92.70:80. PostgreSQL Deployment/Pod также 1/1, 0 рестартов. Это подтверждает, что API запустился и прошёл `/ready` (в коде DB Ping), но HTTP через Service, список EndpointSlice, логи миграции и пользовательский сценарий ещё не проверены.

`kubectl get endpointslice -o wide` показал адресатов: `postgres-pmwg5` → 10.244.0.6:5432, `tickets-api-xpnhm` → 10.244.0.7:8080. Значит, selectors нашли Pod и сформированы EndpointSlice. Статус готовности в этом кратком выводе не показан; отдельный `get pods` ранее дал 1/1. Логи API участник не прислал, поэтому их проверка остаётся открытой. Следующий шаг — доступ с Mac через port-forward и HTTP smoke.

Попытка HTTP-проверки `127.0.0.1:18080` вернула 200 для `/health`, `/ready`, `/api/events`, но ответы содержали `Server: nginx/1.31.10`, `X-Request-ID` и пустой список `[]`. Это не доказательство ответа Pod API в kind: наш Go API не содержит Nginx, а seed ожидает учебные события. Вероятно, порт 18080 обслуживает другой локальный процесс либо port-forward не смог привязать порт; причину ещё проверяем через вывод port-forward и слушающий процесс. Галочку HTTP smoke не ставить.

Причина подтверждена `lsof` и `docker ps`: Docker Desktop слушает IPv4 `127.0.0.1:18080` и публикует туда `tickets-roadmap-frontend-1` (Nginx Compose); `kubectl` PID 71009 слушает IPv6 `[::1]:18080`. Поэтому `curl 127.0.0.1` попал в Compose. Port-forward активен на IPv6, проверяем `http://[::1]:18080` либо позже выбираем свободный порт с явным адресом. Это полезный пример диагностики неверной точки входа, не сбоя Kubernetes API.

Повторные HTTP-запросы через IPv6 port-forward `http://[::1]:18080` дали `/ready` 200 и `/api/events` 200 с четырьмя учебными событиями (`night-jazz`, `city-layers`, `print-studio`, `last-seat`). В ответе нет заголовка `Server: nginx`; виден Go API `X-Request-Id`. Это подтверждает путь Mac → kubectl port-forward → Pod API → локальная PostgreSQL и выполнение миграций/seed. Начало присланного вывода `/health` отсутствует, поэтому его статус отдельно не зафиксирован. Port-forward не проверяет обычную маршрутизацию Service или Ingress; следующим шагом запросим Service по DNS из Pod внутри кластера.

Внутренний запрос из API Pod командой `wget -qO- http://tickets-api/health` вернул `{"status":"ok"}`. Это подтверждает DNS-разрешение имени Service `tickets-api` в namespace и доставку запроса через ClusterIP к готовому Pod. Пока реплика одна, распределение между Pod не проверено. Следующий шаг — изменить `replicas` в манифесте с 1 на 2, применить и наблюдать ReplicaSet/Pod/EndpointSlice; оба Pod будут на единственном kind-узле.

После изменения `api.yaml` файл действительно содержит `replicas: 2` (`git diff --check` прошёл). Участник показал Deployment `tickets-api` 2/2 Ready/Available, прежний ReplicaSet `tickets-api-55458c6866` desired/current/ready 2, Pod `dsngk` 10.244.0.7 и новый `jxr9b` 10.244.0.8, оба 1/1 Running с 0 рестартов. Оба назначены на `tickets-week19-control-plane`. EndpointSlice `tickets-api-xpnhm` содержит 10.244.0.7 и 10.244.0.8 на порту 8080. `kubectl apply` сообщил unchanged, так как на момент команды объект уже соответствовал файлу; переход 1→2 подтверждён состоянием и возрастом второго Pod, но точный момент изменения кластера не зафиксирован. Масштабирование числа реплик не меняло шаблон Pod, поэтому новый ReplicaSet не появился. Отказоустойчивость к потере узла этим опытом не достигнута.

Участник сообщил, что выполнил сборку `tickets-worker:week19` из target `worker` и `kind load docker-image` для кластера `tickets-week19`; вывод команд не прислан, поэтому наличие образа на узле пока не подтверждено отдельной проверкой. Следующий шаг — подготовить worker Deployment с одной репликой, локальным DATABASE_URL и `QUEUE_CONFIRMATIONS=false`; Service для входящего HTTP ему не нужен.

Файл `deploy/k8s/week19/worker.yaml` создан и прочитан: Deployment `tickets-worker`, replicas 1, image `tickets-worker:week19`/Never, Secret `postgres-auth/password`, `DATABASE_URL` с Service `postgres`, `QUEUE_CONFIRMATIONS=false`, grace period 15s, requests/limits указаны. Входящего Service нет. `git diff --check` прошёл. Манифест ещё не применён, работу процесса и доступ к БД не проверяли.

После применения worker-манифеста участник показал Deployment `tickets-worker` 1/1 Ready/Available, ReplicaSet `tickets-worker-7c64f6c849` desired/current/ready 1, Pod `tickets-worker-7c64f6c849-lflxf` 1/1 Running, 0 рестартов, IP 10.244.0.9 на единственном kind-узле. Это подтверждает доступность локального worker-образа и запуск контейнера. У worker нет readiness probe, поэтому `READY 1/1` не доказывает обработку задач; сквозной опыт с бронью и логи ещё впереди.

Через новый локальный port-forward API участник создал одну учебную бронь: ID `4448f8aa-5ab2-4155-abf8-740c3188a573`, событие `night-jazz`, quantity 1, status `active`, expires_at `2026-12-13T20:20:35.014682Z`, начальный `confirmation_at: null`. Полный HTTP-статус POST не прислан. Это исходная точка для проверки асинхронного результата; следующий шаг — GET той же брони и логи worker, без создания второй.

GET этой же брони в 20:06:14 UTC вернул HTTP 200 и `confirmation_at=2026-12-13T20:05:36.60742Z` при `status=active`. Это подтверждает изменение записи после исходного ответа с `confirmation_at:null`; в режиме `QUEUE_CONFIRMATIONS=false` такой эффект ожидается от polling worker. Строки логов worker в присланном фрагменте отсутствуют, поэтому прямое подтверждение обработанного пакета по логу остаётся открытым. Проверяем короткий вывод логов с timestamp.

Следующий вывод логов подтвердил `worker batch processed` в `2026-12-13T20:05:36.608530793Z`, `expired=0`, `simulated_confirmations=1`; время почти совпадает с `confirmation_at` учебной брони (`20:05:36.60742Z`). Таким образом, и прикладной результат, и работа именно worker подтверждены. В тех же логах повторяется ошибка OTLP: экспорт трасс на 127.0.0.1/[::1]:4317 возвращает `connection refused`. В `app/internal/telemetry/tracing.go` exporter создаётся без явного endpoint; в staging Compose задан `OTEL_EXPORTER_OTLP_TRACES_ENDPOINT=http://tempo:4317`, а в kind-манифестах collector/endpoint не настроен. `localhost` внутри worker Pod — сам Pod, не Tempo из staging. Ошибка экспорта не помешала этой броне, но наблюдаемость в локальном кластере неполна. Добавлен отдельный открытый пункт для её устранения.

Участник создал `deploy/k8s/week19/settings.yaml` с ConfigMap `tickets-common`, namespace `tickets-week19`, строковыми `APP_ENV: "local-k8s"` и `QUEUE_CONFIRMATIONS: "false"`. Редактор предупредил о некавыченном значении `data`; после добавления кавычек файл просмотрен и `git diff --check` прошёл. `local-k8s` — произвольная метка окружения в логах/трассах приложения, не Kubernetes namespace или context. ConfigMap ещё не применён и пока не подключён к Pod.

Участник применил settings.yaml: `configmap/tickets-common created`; read-only проверка показала `DATA 2`. Значения пока не потребляются работающими Pod, так как Deployment ещё содержат встроенные `APP_ENV` и `QUEUE_CONFIRMATIONS`. Следующий учебный опыт — подключить ConfigMap сначала к API, наблюдать смену шаблона Pod и появление нового ReplicaSet; worker обновить отдельно.

Участник изменил `deploy/k8s/week19/api.yaml`; файл прочитан: `envFrom.configMapRef.name=tickets-common` на уровне контейнера, встроенные APP_ENV и QUEUE_CONFIRMATIONS удалены, Secret и DATABASE_URL сохранены в правильном порядке, replicas 2 и probes/resources не изменены. `git diff --check` прошёл. Изменение ещё не применено. При проверке Git видно, что индекс для новых файлов пока содержит пустые версии (`AM`); перед будущим коммитом нужно будет повторно `git add`, чтобы в коммит попали текущие данные.

API ConfigMap rollout: `kubectl apply` сообщил Deployment configured; `rollout status` завершился `successfully rolled out`. Появился новый ReplicaSet `tickets-api-587b94cdb8` desired/current/ready 2; старый `tickets-api-55458c6866` desired/current/ready 0. Немедленный `get pods` показал два новых Pod `1/1 Running` (10.244.0.10/.11) и два старых Pod `1/1 Terminating` (10.244.0.7/.8). Четыре строки — переходный момент: старые Pod завершаются, желаемое число новых остаётся 2. Проверяем исчезновение старых Pod и актуальный EndpointSlice; окончательная конфигурация worker ещё встроена в его Deployment.

Через примерно 3 минуты после rollout участник показал только два новых API Pod `tickets-api-587b94cdb8-*` 1/1 Running, 0 рестартов, IP 10.244.0.10/.11; EndpointSlice `tickets-api-xpnhm` содержит только эти адреса на 8080. Старые Pod исчезли; смена шаблона через ConfigMap проверена. Перед обновлением одиночного worker проверен `booking.Process`: выборка использует `FOR UPDATE SKIP LOCKED`, что снижает риск двойного изменения при параллельных worker, но краткое перекрытие процессов во время rollout не нужно. Для учебного worker выбираем стратегию Recreate, объясняя краткую паузу в обработке.

Участник изменил `worker.yaml`; файл прочитан: `strategy: Recreate`, `envFrom.configMapRef.name=tickets-common`, встроенные APP_ENV и QUEUE_CONFIRMATIONS удалены, пароль и DATABASE_URL сохранены. `git diff --check` прошёл. Изменение ещё не применено; новый ReplicaSet/Pod и его фактическая обработка не проверены.

Worker ConfigMap rollout: `kubectl apply` сообщил configured, `rollout status` завершился успешно. Старый ReplicaSet `tickets-worker-7c64f6c849` desired/current/ready 0; новый `tickets-worker-8488dbd84c` 1/1/1. Старый Pod `lflxf` в снимке `0/1 Completed` (0 рестартов), новый Pod `m4m6c` 1/1 Running (0 рестартов), IP 10.244.0.12. Это согласуется со стратегией Recreate и штатным завершением старого процесса. Значения ConfigMap внутри нового контейнера и обработка новой задачи после обновления ещё не проверены.

Новый worker Pod через `printenv APP_ENV QUEUE_CONFIRMATIONS` вернул `local-k8s` и `false`: ссылка на ConfigMap реально работает. Участник решил пропустить повторную учебную бронь после обновления; функциональность нового Pod после rollout не проверена отдельным эффектом. Переходим к HTTP-входу. По актуальной документации kind современный cloud-provider-kind поддерживает Ingress, но требует отдельного запущенного компонента; обычный Ingress-объект без controller не маршрутизирует запросы. Для macOS/Docker Desktop внешний доступ отличается от прямого доступа к IP Docker-сети; перед установкой проверяем текущие IngressClass и существующие контроллеры.

Проверка входного HTTP: `kubectl get ingressclass` и `kubectl get ingress -A` оба вернули `No resources found`; `command -v cloud-provider-kind` не нашёл исполняемый файл. По официальным инструкциям kind/cloud-provider-kind v0.9+ может обслуживать Ingress без стороннего controller; на macOS провайдер запускается как отдельный процесс с sudo и создаёт контейнер прокси/port mapping для доступа с Mac. Перед установкой/запуском объясняем состав компонентов и проверяем фактическую версию Homebrew formula. Кластер и приложение пока не менялись.

Участник решил пропустить практическую настройку локального Ingress. `cloud-provider-kind` не установлен, Ingress/controller отсутствуют, внешний HTTP-вход не доказан. Перейти к разделу ресурсов и сбоев: сначала посмотреть Capacity/Allocatable/Allocated на единственном узле, затем создать отдельный учебный Pod с request больше доступной памяти и разобрать Pending/FailedScheduling. Рабочие API, worker и PostgreSQL не меняем ради этого опыта.

Участник посмотрел `kubectl describe node`, но значения Capacity/Allocatable/Allocated resources не прислал. Их не записываем как измеренные. Для опыта Pending достаточно ранее подтверждённого лимита Docker Desktop ~3.83 GiB: отдельный учебный Pod с memory request 8Gi не должен поместиться на единственном kind-узле. После применения проверяем статус и событие FailedScheduling, затем удаляем только этот учебный Pod.

Участник решил пропустить опыт `memory-pending-lab` до создания манифеста. В кластере не было подтверждённого Pod Pending/FailedScheduling по этой причине; галочка остаётся открытой. Следующий раздел — безопасная ошибка конфигурации в отдельном учебном Pod, без изменений рабочих Deployment.

Участник решил пропустить и опыт `bad-secret-lab` до создания манифеста. Для ошибки конфигурации в кластере нет наблюдения `CreateContainerConfigError` или соответствующего события; пункт открыт. Чтобы не предлагать подряд искусственные неисправности, возвращаемся к работающему приложению: проверка `/metrics` завершит обзор базовых маршрутов API, после чего разберём реальные открытые наблюдения и итог недели.

Участник решил пропустить мониторинг: запрос к `/metrics` не выполнялся, локальный OTLP exporter на `localhost:4317` остаётся неисправленным и периодически пишет `connection refused`. Эти пункты открыты. Следующий учебный опыт — основной механизм reconciliation на работающем API: удалить ровно один локальный Pod из двух, наблюдать замену ReplicaSet и изменение EndpointSlice, не затрагивая облачный staging.

Участник решил пропустить и опыт удаления одного API Pod, сообщив, что механизм понятен. Reconciliation после потери Pod в этом кластере не наблюдали; пункт без галочки. Продолжаем теоретический разбор на уже выполненном ConfigMap rollout: изменение Pod template вызвало новый ReplicaSet, а изменение только данных ConfigMap при передаче через env не обновит уже запущенные процессы без пересоздания Pod.

Теория остановки Pod: API server помечает Pod Terminating и задаёт grace period; одновременно kubelet начинает завершение, а EndpointSlice помечает завершающийся endpoint `ready=false`, чтобы обычный новый трафик не шёл туда. При штатном stop container runtime посылает SIGTERM процессу 1; после истечения grace возможен SIGKILL. В `api.yaml` grace не задан, значит стандартно 30s; Go API по SIGTERM вызывает `http.Server.Shutdown` с тайм-аутом 10s. Worker Deployment явно задаёт 15s; worker получает SIGTERM через context и выходит из цикла, старый Pod при Recreate был виден как Completed, но длительность завершения и отсутствие потерянных задач не измерялись. Теория сверена с официальной документацией Kubernetes; отдельный опыт остановки под нагрузкой пропущен.
