# Неделя 10. Окружения, продвижение релизов, совместимые миграции и права PostgreSQL

Конспект практической работы 28–29 ноября 2026 года. Он описывает решения, команды, наблюдения и ограничения, которые получили при прохождении недели вместе с ассистентом. Источники фактической конфигурации находятся в репозитории. Секреты в конспект не включены.

## 1. Задачи недели и полученный результат

В roadmap на неделю 10 поставлены четыре связанные задачи.

1. Разделить dev, staging и prod по конфигурации, данным, правам и состоянию IaC.
2. Продвигать из staging в prod один и тот же образ.
3. Провести изменение базы по expand/contract с переносом данных.
4. Проверить откат приложения после совместимого расширения схемы.

К завершению практики staging и prod работают на разных VM. Оба используют отдельные базы, Docker-тома, Vault-файлы, SSH-ключи CI и пользователей приложения. GitHub собирает API, frontend и worker, проверяет на staging и сохраняет их digest. Продвижение в prod запускается вручную по ID проверенного CI-запуска.

Выполнена замена events.venue на events.venue_name с добавлением колонки, совместимым чтением, переносом данных и отдельным удалением старой колонки. Старый API проверен на расширенной схеме. После удаления старой колонки явно определена новая граница допустимого отката.

Миграции выполняются отдельным процессом API под административной ролью tickets. Долгоживущие API и worker подключаются под tickets_app с ограниченными правами. Создание ролей и выдача разрешений включены в Ansible.

Практические границы результата сохраняются. Действующий staging был создан до Terraform и в Terraform state не импортирован. Новое развёртывание всей среды с нуля после последних изменений отдельно не повторялось. Проверены действующие среды, успешные релизы и повторное выполнение SQL настройки ролей.

## 2. Что было к началу недели

На неделе 9 Terraform создал новую учебную VM tickets-lab-vm. На другой машине tickets-staging-standard уже существовал staging, обновляемый через GitHub Actions и Ansible.

Это различие определило дальнейшую работу. Конфигурация infra/terraform управляла учебной машиной. Она не управляла VM действующего staging.

| Объект | Фактическое назначение |
|---|---|
| tickets-staging-standard, 178.72.184.147 | Действующий staging |
| tickets-lab-vm, 37.139.62.229 | Учебная VM недели 9, переданная под prod |
| tickets-iac.test-stand.fun | DNS-имя VM, переданной под prod |
| infra/terraform | Код инфраструктуры этой VM и сопутствующих ресурсов |
| infra/ansible/inventory.ini | Inventory существующего staging |
| infra/ansible/inventory.prod.yml | Inventory prod |

VM, отданная под prod, сохранила UUID 8d5f0269-85c1-4f5b-8af6-c2a2aa60fde8. Её загрузочный диск сохранил UUID 908bae02-5548-4c64-8549-629551fa265c. Смена назначения машины не потребовала её пересоздания.

Имя tickets-lab-vm и старые Terraform-адреса ресурсов остались историческими. Назначение prod задаётся процессом эксплуатации, inventory и параметрами деплоя.

## 3. Разделение окружений в Docker Compose

В dev используется deploy/compose.yaml. Для staging и prod подготовлены deploy/compose.staging.yaml и deploy/compose.prod.yaml.

| Параметр | Dev | Staging | Prod |
|---|---|---|---|
| Compose project name | tickets-roadmap | tickets-staging | tickets-prod |
| Источник API | Локальная сборка | Образ по digest | Тот же проверенный образ по digest |
| PostgreSQL | Локальный контейнер | Контейнер staging-VM | Контейнер prod-VM |
| Демо seed | Включён | Включён у мигратора | Отключён |
| Каталог на VM | Не применяется | /opt/tickets-staging | /opt/tickets-prod |
| Пользователь API/worker | tickets | tickets_app | tickets_app |

### Как определяется Docker-том

Во всех Compose-файлах логический том может называться tickets-data. Без явного имени тома Compose добавляет к нему имя проекта.

Получаются tickets-roadmap_tickets-data, tickets-staging_tickets-data и tickets-prod_tickets-data. На разных Docker-хостах тома также принадлежат разным демонам Docker.

Путь /var/lib/postgresql/data внутри контейнеров одинаковый. Это точка монтирования. Она не означает общий набор данных между окружениями.

Диагностическая команда из начала недели позволяла увидеть связь имени проекта и тома.

```sh
grep -nE '^name:|tickets-data' deploy/compose.yaml deploy/compose.staging.yaml
```

### Параметры образа и параметры процесса

API_IMAGE определяет, какой образ использовать. BOOKING_TTL определяет срок жизни брони при запуске приложения.

Проверяли два вычисленных значения конфигурации без запуска контейнеров.

```sh
BOOKING_TTL=1m API_IMAGE='' POSTGRES_PASSWORD=demo \
  docker compose -f deploy/compose.staging.yaml config api
```

Затем повторяли со значением 15m. TTL изменялся, digest образа оставался прежним.

После последующих изменений staging Compose требует также пароль приложения и значение API_IMAGE для мигратора. Для текущей конфигурации проверку можно выполнить так.

```sh
POSTGRES_PASSWORD=demo STAGING_POSTGRES_APP_PASSWORD=demo API_IMAGE=test-api \
  docker compose -f deploy/compose.staging.yaml config --quiet
```

Изменение переменной процесса обычно требует пересоздания контейнера с новым окружением. Обычный docker restart использует окружение существующего контейнера.

### Подстановка переменных Compose

Выражение ${API_IMAGE:-значение} выбирает значение по умолчанию, если переменная отсутствует или пуста.

Выражение ${POSTGRES_PASSWORD:?сообщение} останавливает разбор конфигурации, если обязательная переменная отсутствует или пуста.

Команда config проверяет и вычисляет конфигурацию. Она не скачивает образы и не запускает контейнеры.

В штатном pipeline ссылки на все три образа передаются из результата публикации. Запасные digest в части Compose-конфигурации относятся к исторической конфигурации. Проверка prod-плейбука требует явного корректного digest для каждого сервиса.

## 4. Terraform state и временный terraform-prod

В начале практики подготовили отдельный infra/terraform-prod с backend в том же бакете и ключом prod/terraform.tfstate. Через output environment = "prod" проверили запись и чтение нового состояния.

Затем выяснили назначение существующих VM. Пользователь решил отдать учебную VM целиком под prod. Для неё уже существовали рабочая Terraform-конфигурация и привязки ресурсов в state. Продолжили использовать infra/terraform и удалили временный каталог terraform-prod.

Этот поворот важно учитывать при чтении истории чата. Ресурсы между двумя state не переносили. Повторный импорт VM в новый prod-state не выполняли.

Текущий backend использует бакет tickets-tfstate-lab-1 и ключ week-09/terraform.tfstate. Объект prod/terraform.tfstate, созданный в упражнении с output, мог остаться в S3 после удаления локального каталога. Удаление каталога само по себе удалённый объект не удаляет.

### Что даёт отдельный каталог

Terraform читает конфигурацию из каталога запуска. Backend задаёт, какой state открыть. State хранит привязки адресов ресурсов к облачным ID.

Переименование локального каталога не создаёт новый удалённый state. Одинаковые backend, bucket, key и workspace обращаются к тому же состоянию.

При копировании блока import с прежним ID новый state может получить привязку к тому же облачному объекту. Поэтому при разделении сред проверяют одновременно адрес состояния, фактические ID объектов и права credentials.

В конфигурации недели 9 есть импортированная сеть import_lab, отдельная от сети lab, к которой подключена VM. Также в state присутствует бакет резервных копий. Один state может включать несколько связанных и исторических ресурсов.

Полезные команды для чтения состояния выполняются из корня репозитория.

```sh
scripts/terraform state list
scripts/terraform state show openstack_compute_instance_v2.lab
scripts/terraform state show openstack_blockstorage_volume_v3.lab_boot
```

state show отражает сохранённое представление. plan с обновлением состояния обращается к провайдерам и сравнивает его с облаком. Успешный plan сам по себе не проверяет SSH и HTTP.

## 5. Inventory Ansible и адрес prod

Сначала Terraform output ansible_inventory формировал YAML. Имя VM и публичный IP вычислялись из Terraform-ресурсов. Группу terraform_lab переименовали в prod и сохранили новое значение output через apply без изменения ресурсов.

Для проверки текст выгружали во временный файл на Mac.

```sh
prod_inventory_dir=$(mktemp -d)
terraform -chdir=infra/terraform output -raw ansible_inventory > "$prod_inventory_dir/prod.yml"
ansible-inventory -i "$prod_inventory_dir/prod.yml" --graph
```

Файл создаёт перенаправление оболочки через знак >. Ansible читает путь, переданный в -i. Переменная prod_inventory_dir содержит лишь путь к временному каталогу в текущем терминале.

Пользователь обратил внимание, что для регулярной работы inventory должен иметь понятное место в проекте. Итоговый вариант хранится в infra/ansible/inventory.prod.yml.

```yaml
prod:
  hosts:
    tickets-prod:
      ansible_host: tickets-iac.test-stand.fun
      ansible_user: root
```

tickets-prod является псевдонимом хоста внутри Ansible. ansible_host определяет сетевой адрес. DNS-запись tickets-iac.test-stand.fun управляется Terraform и указывает на публичный IP VM.

Локальная команда и GitHub runner используют один файл после checkout. Terraform output остаётся полезным диагностическим представлением, а рабочий prod inventory берётся из Git.

```sh
ansible-inventory -i infra/ansible/inventory.prod.yml --graph

ansible prod -i infra/ansible/inventory.prod.yml \
  --private-key ~/.ssh/id_ed25519 \
  -m ansible.builtin.ping
```

Ответ pong подтверждает SSH-вход и выполнение Python-модуля на VM. Он не проверяет Docker, базу и приложение.

## 6. Сетевой доступ и ключи SSH

### Смена IP Mac

Первый Ansible ping к prod завершался тайм-аутом. VM была запущена, а правило SSH допускало прежний исходящий IP Mac.

Фактический адрес источника проверяли через staging.

```sh
ssh root@178.72.184.147 'printf "%s\n" "${SSH_CONNECTION%% *}"'
```

Staging увидел 89.125.22.77, тогда как правило разрешало 89.125.23.119/32. Передали новое значение ssh_source_ipv4, проверили план и применили замену правила.

Результат такого измерения применим при одинаковом маршруте к обеим VM. VPN и маршрутизация могут влиять на адрес источника.

### Проверка ключа сервера

Следующей ошибкой стала Host key verification failed.

authorized_keys на VM содержит публичные ключи клиентов, которым разрешён вход. known_hosts у клиента хранит ключи серверов, подлинность которых уже подтверждена.

Отпечаток серверного ключа получали через консоль Selectel.

```sh
ssh-keygen -E sha256 -lf /etc/ssh/ssh_host_ed25519_key.pub
```

При первом SSH-подключении по DNS сравнили отпечаток с консолью и приняли ключ. Для runner закрепили запись в infra/ansible/prod_known_hosts. В workflow включены StrictHostKeyChecking=yes и IdentitiesOnly=yes.

### Отдельный ключ prod CI

На Mac создали пару ~/.ssh/tickets-prod-ci и ~/.ssh/tickets-prod-ci.pub. Публичную часть установили отдельным bootstrap-prod-ci.yml через уже работающий административный доступ.

Приватная часть сохранена в GitHub Environment production как PROD_SSH_KEY. Проверка SSH этим ключом с Mac вернула hostname tickets-lab-vm.

Успешный вход с Mac проверяет ключ и маршрут с Mac. После настройки GitHub отдельно проверили вход с runner через workflow Prod Ansible ping.

### Публичный SSH

Для GitHub-hosted runner открыли входящий TCP 22 с любого IPv4. До применения проверили эффективные настройки sshd. Парольный и keyboard-interactive вход были отключены, вход root по ключу разрешён.

Terraform содержит отдельные правила ssh_from_mac и ssh_from_any_ipv4. При действующем общем правиле ограниченное правило Mac уже не сужает общий доступ, но его можно сохранить для последующего удаления широкого правила.

Отдельный self-hosted runner обсуждался как вариант контролируемого источника подключения. Для этой практики пользователь выбрал GitHub-hosted runner с публичным SSH.

## 7. Секреты и постоянные credentials Terraform

### Vault окружений

Секреты Ansible хранятся раздельно.

- infra/ansible/group_vars/staging/vault.yml относится к staging.
- infra/ansible/group_vars/prod/vault.yml относится к prod.

Оба файла зашифрованы Ansible Vault. Заголовок начинается с $ANSIBLE_VAULT.

Используемые переменные включают vault_selectel_registry_username, vault_selectel_registry_password, vault_postgres_password и vault_postgres_app_password.

Пароль Vault в GitHub хранится под именем ANSIBLE_VAULT_PASSWORD в соответствующем Environment. Одинаковое имя секрета позволяет двум окружениям иметь разные значения.

Команды с относительными путями выполняются из корня репозитория.

```sh
cd ~/Documents/infra
ansible-vault edit infra/ansible/group_vars/staging/vault.yml
```

Ошибка с путём infra/terraform/infra/ansible возникла при запуске из infra/terraform. Её причиной был текущий каталог.

### Почему Terraform терял credentials

Переменные, введённые через export, живут в сессии терминала. В новом окне они могут отсутствовать.

Для backend нужны S3 Access Key и Secret Key. Для OpenStack нужны OS_* и пароль. Для DNS нужен TWC_TOKEN. Доступ к одному сервису не заменяет доступ к остальным.

Ошибка No valid credential sources found появлялась до получения state. Ошибки auth_url or cloud must be specified и token not provided появлялись позже, когда plan уже обращался к облачным провайдерам.

Добавлен scripts/terraform. Первоначальная настройка выполняется один раз.

```sh
scripts/terraform configure
```

Скрипт запрашивает AWS_ACCESS_KEY_ID, AWS_SECRET_ACCESS_KEY, OS_PASSWORD и TWC_TOKEN. Значения сохраняются в .terraform-credentials.json в корне проекта с правами 0600. Файл исключён из Git. Это локальное хранение открытых секретов, а не Vault или системная связка ключей.

Последующие команды выполняются через обёртку.

```sh
scripts/terraform plan -var='ssh_source_ipv4=89.125.22.77' -out=change.tfplan
scripts/terraform apply change.tfplan
```

Обёртка загружает credentials и выбирает infra/terraform. Прямой вызов terraform автоматически этот JSON не читает.

Значения OpenStack-проекта и пользователя в скрипте привязаны к текущему учебному стенду. При переносе в другой проект их потребуется обновить.

## 8. Общий Ansible-деплой

Первоначально site.yml содержал полный сценарий staging с жёстко заданными путями. После подготовки prod выделили общий tasks/deploy.yml.

Точки входа задают целевую группу.

- site.yml выбирает staging.
- prod.yml выбирает prod.

Параметры поступают из group_vars окружения.

| Переменная | Staging | Prod |
|---|---|---|
| tickets_dir | /opt/tickets-staging | /opt/tickets-prod |
| tickets_compose_file | compose.staging.yaml | compose.prod.yaml |
| tickets_password_variable | POSTGRES_PASSWORD | PROD_POSTGRES_PASSWORD |
| tickets_app_password_variable | STAGING_POSTGRES_APP_PASSWORD | PROD_POSTGRES_APP_PASSWORD |
| tickets_separate_migrations | true | true |

Общий сценарий выполняет установку Docker, запуск службы, вход в Selectel Registry, создание каталога, доставку Compose и Nginx, запись .env, запуск PostgreSQL, миграций и настройку ролей, затем запуск frontend и worker с зависимостями.

.env содержит ссылки на три образа и пароли. Файл принадлежит root и имеет права 0600. Секретные задачи используют no_log. Для копирования .env также отключён diff.

Установка Docker вынесена в tasks/docker.yml и использует docker.io и docker-compose-v2 из Ubuntu. Служба Docker включается в автозапуск.

Первый --check на чистой VM завершился сообщением No package matching docker.io is available. В /var/lib/apt/lists отсутствовал индекс пакетов. После реального обновления APT повторная проверка увидела пакеты. Режим --check не заменяет все действия первого запуска на пустой машине.

Две задачи настройки миграций и ролей пропускаются в check mode. Поэтому успешная синтаксическая проверка или dry-run не подтверждают полный первый деплой.

## 9. Как образ проходит CI

Основной workflow называется Pull request CI и находится в .github/workflows/pr-ci.yml.

Проверки запускаются для pull request и push в master. Публикация выполняется для push в master после успешной задачи check.

В check собираются Go-пакеты, запускается локальный Compose, выполняется smoke-тест бронирования, проверяется обработка worker и обновление старой схемы. Подготовленные образы сохраняются в артефакты tested-api, tested-frontend и tested-worker.

Задача publish получает эти архивы, входит в registry и публикует образы с Git SHA. Для каждого сервиса сохраняется точный digest.

Результаты публикации передаются как api_image, frontend_image и worker_image. Изначально между задачами передавался только API. На неделе 10 добавили полный комплект.

Каждая ссылка имеет вид cr.selcloud.ru/tickets-lab/tickets-api@sha256:... с собственным repository для соответствующего сервиса.

Digest фиксирует содержимое образа. Ссылка с тегом может со временем указывать на другую публикацию. По этой причине между средами передаём ссылки с digest.

PostgreSQL использует postgres:16-alpine. Его образ не входит в три образа прикладного релиза и в release.json.

## 10. Staging автоматически, prod по выбору релиза

После публикации deploy_staging вызывает reusable workflow staging-ping.yml, передавая три digest.

Staging-workflow подготавливает Vault и SSH, проверяет соединение, применяет Ansible и выполняет smoke-тест через Nginx на VM.

После успешного staging задача record_release сохраняет release.json в артефакте staging-release. Манифест содержит три ключа.

```json
{
  "api_image": "cr.selcloud.ru/tickets-lab/tickets-api@sha256:...",
  "frontend_image": "cr.selcloud.ru/tickets-lab/tickets-frontend@sha256:...",
  "worker_image": "cr.selcloud.ru/tickets-lab/tickets-worker@sha256:..."
}
```

Значения с многоточием здесь иллюстративные. Для запуска нужны настоящие полные digest.

Push в master обновляет staging. Для prod добавлен отдельный workflow Promote staging release to prod.

Он принимает run_id, проверяет, что исходный запуск был успешным push в master для pr-ci.yml, получает head_sha, делает checkout этого коммита, скачивает его staging-release и передаёт манифест в prod-плейбук.

Это связывает версии конфигурации деплоя с выбранным выпуском. Повторный запуск старого run_id использует Compose и Ansible из старого коммита. Исправление только в текущем master не исправляет старый выпуск.

В workflow используется environment production. Если в GitHub настроены required reviewers, выполнение дополнительно ждёт одобрения. Само наличие Environment без такого правила дополнительного человека не требует.

Для окружений настроены отдельные concurrency-группы. Они сериализуют задачи деплоя, но сами по себе не являются проверкой свежести выбранного релиза.

## 11. Run ID, release.json и выбор версии

Run ID берётся из URL страницы запуска GitHub Actions. В адресе /actions/runs/46247930192 идентификатором является 46247930192.

Номер #42 в заголовке запуска относится к другой нумерации. Для поля run_id используется число после /runs/.

Порядок продвижения следующий.

1. Открыть успешный Pull request CI после push в master.
2. Проверить завершение staging и наличие staging-release.
3. Запустить Promote staging release to prod на ветке master.
4. Передать run_id выбранного запуска.
5. Дождаться prod-плейбука и проверки /ready.

Манифест позволяет выбрать исторический проверенный релиз, даже если staging уже обновился. Он нужен процессу доставки. Приложение его не читает.

Артефакты GitHub имеют срок хранения. Для старого запуска возможность продвижения зависит от сохранности staging-release. В ходе недели отдельное долговременное хранилище релизных манифестов не настраивали.

## 12. Версия в UI и API

Добавили GET /api/version. Он возвращает полный Git SHA сборки API.

```json
{"version":"cb237595d1aed74c97404e26a025c4ed8f92f7e1"}
```

Frontend показывает первые 12 символов собственного SHA в футере. Полный SHA доступен при наведении.

CI задаёт APP_VERSION из github.sha. Compose передаёт build arg в Dockerfile. В API значение встраивается через Go linker flag -X main.version. В frontend Vite получает VITE_APP_VERSION во время сборки.

Локальная сборка без версии использует dev.

Версии компонентов показывают, из какого коммита собран каждый образ. Digest в манифесте указывает на конкретный образ. Эти сведения дополняют друг друга.

Проверка CI обращается к /api/version через Nginx и сравнивает результат с Git SHA.

## 13. Почему работающий frontend не открывался по IP

Контейнер frontend был опубликован на 127.0.0.1:8080 хоста. На самой VM curl возвращал HTTP 200, а внешний браузер обращался к публичному порту 80.

Для staging и prod добавили две привязки.

```yaml
ports:
  - "0.0.0.0:80:80"
  - "127.0.0.1:${WEB_PORT:-8080}:80"
```

Публичный HTTP идёт на порт 80 VM и далее в Nginx контейнера. Smoke-тест сохраняет локальный маршрут через 8080.

Для prod дополнительно добавили Terraform-правило http_from_any_ipv4 на TCP 80 с 0.0.0.0/0.

Разрешение порта в security group и публикация порта Docker являются двумя необходимыми частями. Открытое правило не создаёт процесс, слушающий порт. Публикация Docker может быть недоступна извне при закрытом сетевом правиле.

После применения Terraform prod всё ещё отвечал ошибкой, поскольку работающий frontend сохранял старую привязку. Обновили Compose на VM, пересоздали frontend с его текущим образом и проверили HTTP 200 с Mac.

Чтобы последующий деплой сохранял настройку, изменение включили в Compose репозитория.

Публичные адреса по итогам практики используют HTTP. Настройка HTTPS для этих точек входа в рамках этой недели отдельно не подтверждалась.

## 14. Готовность PostgreSQL при первом запуске

Первый prod-деплой упал при запуске API. PostgreSQL получил статус healthy раньше готовности сетевого подключения.

При инициализации нового тома официальный образ запускает временный PostgreSQL, обслуживающий Unix-сокет. pg_isready без -h проверял этот локальный сокет. Compose после healthy запускал API, который подключался по TCP через Docker-сеть.

API получил connection refused в 20:36:40 UTC. Основной PostgreSQL стал готов к подключениям в 20:36:47 UTC.

Исправленный healthcheck проверяет TCP.

```yaml
test: ["CMD-SHELL", "pg_isready -h 127.0.0.1 -U tickets -d tickets"]
```

Этот случай показал, почему healthcheck должен проверять именно тот путь доступности, который нужен зависимому процессу. Удаление тома для исправления не потребовалось.

## 15. Как устроены миграции приложения

SQL-файлы встроены в Go-бинарник через go:embed. При сборке образ получает конкретный комплект миграций из своего коммита.

booking.Migrate открывает транзакцию, получает pg_advisory_xact_lock, создаёт schema_migrations при необходимости и перебирает SQL-файлы. seed.sql обрабатывается отдельно.

Имя уже выполненного файла ищется в schema_migrations. Если оно найдено, файл пропускается. При выполнении нового SQL его имя записывается в ту же транзакцию.

Следствия этого устройства важны для эксплуатации.

- Изменение уже применённого SQL-файла не меняет существующую базу.
- Неприменённые миграции выполняются последовательно.
- Ошибка SQL или seed откатывает транзакцию миграции.
- Advisory lock предотвращает одновременное выполнение этой процедуры несколькими процессами, использующими тот же механизм блокировки.
- Seed выполняется, когда SEED_DEMO равно строке true.

Механизм не различает up.sql и down.sql. Если просто добавить оба таких файла в каталог, он воспримет их как новые SQL-миграции для последовательного выполнения. Поддержка направления down требует отдельной реализации или другого инструмента.

## 16. Expand. Добавление venue_name

Для упражнения выбрали замену events.venue на events.venue_name.

Миграция 003_add_venue_name.sql добавила nullable-колонку.

```sql
ALTER TABLE events ADD COLUMN venue_name text;
```

Существующие значения venue сохранились. Новое поле у этих строк было NULL.

Код чтения каталога перевели на выражение COALESCE(venue_name, venue). Оно выбирает первое значение, отличное от NULL. Результат по-прежнему записывался в Event.Venue и сериализовался в JSON как venue.

Это сохранило внешний интерфейс frontend и позволило новому коду работать до переноса данных.

В локальной базе проверили наличие обеих колонок и отсутствие заполненных venue_name. Ответ /api/events продолжал возвращать прежние места проведения.

В имени первого файла случайно было venue_nam. Его исправили до применения релиза. Поскольку учёт миграций основан на имени файла, после применения такое переименование потребовало бы отдельного анализа.

## 17. Откат старого API после expand

Для возврата взяли артефакт предыдущего успешного запуска 46247930192. Из release.json перенесли три ссылки в ручной запуск Staging Ansible ping с apply=true.

Старые образы вернулись. Проверка базы показала применённую 003_add_venue_name.sql и обе колонки venue и venue_name.

Старый API ответил версией cafcd72f3096d11878eb6678d69d8e1a34c4ea45. Каталог успешно вернул мероприятия.

Это конкретное наблюдение подтвердило чтение старой версией на расширенной схеме. Зелёный staging smoke-тест дополнительно проверял создание, повтор запроса и отмену брони.

После упражнения восстановили три образа expand-релиза через тот же workflow.

### Почему не потребовалось удалять добавленную колонку

Для отката приложения нужна совместимость выбранного кода с фактической схемой. Старый SELECT явно перечислял поля и продолжал находить venue. Дополнительная nullable-колонка этому запросу не мешала.

При удалении новой колонки могли бы потеряться значения, записанные новой версией. Поэтому совместимое расширение удобно сохранять на время окна отката.

Up/down применяется для управления направлением изменения схемы, но наличие down-файла само по себе не решает вопрос сохранения пользовательских данных и совместимости кода.

## 18. Backfill. Перенос существующих данных

Миграция 004_backfill_venue_name.sql выполнила перенос.

```sql
UPDATE events
SET venue_name = venue
WHERE venue_name IS NULL;
```

Условие сохраняет уже заполненные venue_name. После локального запуска четыре мероприятия имели одинаковые значения в обеих колонках.

После staging-релиза проверили два счётчика.

```sql
SELECT count(*) AS missing_venue_name
FROM events
WHERE venue_name IS NULL;

SELECT count(*) AS different_values
FROM events
WHERE venue_name IS DISTINCT FROM venue;
```

Оба вернули 0. IS DISTINCT FROM удобно сравнивает значения с учётом NULL.

Размер таблицы в упражнении мал. Отдельные порции backfill, контроль длительных блокировок и повторяемый фоновый перенос для большого объёма данных в этой практике не реализовывали.

## 19. Подготовка к contract

Перед удалением venue изменили чтение каталога на прямой SELECT venue_name. Такой код проверили и выпустили отдельной версией.

Возникла важная деталь seed. Старая venue была NOT NULL. Пока колонка существовала, INSERT только в venue_name нарушал бы это ограничение. Поэтому переходная версия seed заполняла обе колонки одинаковым значением.

В этой версии приложение уже могло читать схему после удаления venue, а seed ещё был привязан к переходной схеме. На staging API тогда запускал seed при старте. При определении фактического отката после contract нужно учитывать также параметры SEED_DEMO и содержимое seed выбранного образа.

В финальной конфигурации отдельного мигратора обычный API запускается с RUN_MIGRATIONS=false. Его запуск не исполняет исторический seed. Однако выбранный старый образ мигратора может всё ещё ссылаться на удалённую колонку. Поэтому обратное продвижение целого исторического релиза после contract требует проверки его полного сценария, включая мигратор, Compose и seed. Совместимость одного SELECT не гарантирует успех всех стадий деплоя.

## 20. Contract. Удаление venue

Миграция 005_drop_venue.sql выполнила удаление.

```sql
ALTER TABLE events DROP COLUMN venue;
```

Seed перевели на список колонок с venue_name и одним значением места проведения в каждой строке.

На первом локальном запуске из списка колонок убрали venue, но дублирующее значение осталось. API завершился с INSERT has more expressions than target columns. Поскольку миграции и seed работали в одной транзакции, DROP COLUMN откатился и проверка по-прежнему показывала обе колонки.

Исправили количество выражений в VALUES, пересобрали API и повторили запуск. Осталась только venue_name, API и frontend стали healthy, каталог вернулся успешно.

После выпуска на staging проверили регистрацию 005 и отсутствие venue. Затем тот же релиз продвинули в prod.

На prod подтвердили пять миграций 001–005, только venue_name и API версии cb237595d1aed74c97404e26a025c4ed8f92f7e1. Каталог вернул [], что соответствовало отключённому demo seed.

### Граница отката после contract

Версии с SELECT venue и COALESCE(venue_name, venue) больше не совместимы со схемой без venue. PostgreSQL должен разрешить все имена колонок запроса, даже если первая часть COALESCE заполнена.

Для возврата такого кода потребуется восстановить совместимую схему и данные. Одного переключения образа недостаточно.

Версия, читающая только venue_name, совместима с запросами к итоговой схеме. Для полноценного отката релиза также проверяются её мигратор, seed и конфигурация запуска.

## 21. Отдельный режим api migrate

В исходном приложении API автоматически запускал миграции при старте через то же соединение, которым затем обслуживал запросы.

Для разделения прав добавили аргумент migrate и переменную RUN_MIGRATIONS.

```go
migrateOnly := len(os.Args) == 2 && os.Args[1] == "migrate"
if migrateOnly || os.Getenv("RUN_MIGRATIONS") != "false" {
    // booking.Migrate с тайм-аутом
}
if migrateOnly {
    return nil
}
```

Явный api migrate запускает миграции и завершает процесс до старта HTTP-сервера. Обычный API с RUN_MIGRATIONS=false начинает обслуживать запросы без изменения схемы. При отсутствии переменной сохраняется исторический режим запуска.

Compose-сервис migrate использует тот же API_IMAGE, command ["migrate"] и профиль migration. Деплой вызывает его через docker compose run --rm --no-deps migrate после готовности PostgreSQL.

У staging мигратор выполняет demo seed. У prod seed отключён. Обычный API обеих сред не исполняет seed при старте.

### Почему задача однажды зависла

При попытке первого деплоя с отдельным мигратором контейнер работал более десяти минут. В логах было api listening addr=:8080.

Проверка текущего main.go показала отсутствие ранее добавленной обработки аргумента migrate и RUN_MIGRATIONS. Бинарник выполнил обычный запуск сервера. docker compose run ждал завершения долгоживущего процесса.

Зависший контейнер завершили с ошибкой, обработку восстановили и выпустили новый образ. Повтор старого run_id использовал бы прежний бинарник.

Go-сборка без проверки реального поведения подкоманды не могла обнаружить такой дефект. Успешный последующий prod-деплой подтвердил, что мигратор завершился и сценарий продолжился.

## 22. Разделение ролей PostgreSQL

Изначально POSTGRES_USER=tickets создавал административную роль. Проверка pg_roles показала rolsuper, rolcreatedb и rolcreaterole равными true.

Сам пароль приложения не ограничивает его полномочия. Отдельная роль потребовалась для разделения DDL миграций и DML обычной работы.

| Роль | Вход | Назначение |
|---|---|---|
| tickets | Да | Администрирование контейнерной базы и миграции |
| tickets_runtime | Нет | Набор разрешений приложения |
| tickets_app | Да | Подключение API и worker, наследование tickets_runtime |

Имя tickets_app одинаковое в staging и prod, но роли находятся в разных экземплярах PostgreSQL и имеют отдельные пароли.

Разрешения tickets_runtime соответствуют запросам кода.

```sql
GRANT USAGE ON SCHEMA public TO tickets_runtime;
GRANT SELECT ON public.events, public.reservations TO tickets_runtime;
GRANT UPDATE (remaining) ON public.events TO tickets_runtime;
GRANT INSERT ON public.reservations TO tickets_runtime;
GRANT UPDATE (status, confirmation_at) ON public.reservations TO tickets_runtime;
```

HTTP DELETE брони в приложении меняет статус записи. Поэтому право SQL DELETE для этого сценария не потребовалось.

Схема не использует sequence для ID брони. ID reservations формируется через gen_random_uuid(), поэтому отдельных разрешений на sequence в этом наборе нет.

tickets_runtime и tickets_app явно получают NOSUPERUSER, NOCREATEDB и NOCREATEROLE. Скрипт не занимается удалением произвольных исторических grant или членств, которые могли бы появиться вручную. В практике роли создавались специально для этого приложения.

## 23. Автоматическое создание ролей

Сначала роли создали вручную на prod, чтобы последовательно проверить права. Затем перенесли создание в deploy/postgres/runtime-grants.sql и общий Ansible.

SQL проверяет существование ролей перед CREATE ROLE, назначает атрибуты, членство и GRANT. Повторное выполнение поддерживается.

Ansible выполняет SQL после миграций, когда таблицы уже существуют. В той же транзакции устанавливается пароль tickets_app из vault_postgres_app_password. Команда psql работает с ON_ERROR_STOP=1. Ошибка останавливает настройку до запуска приложения.

SQL передаётся через stdin. Одинарные кавычки пароля экранируются при построении SQL. Для текущего DATABASE_URL использовали случайный пароль из шестнадцатеричных символов, что избегает специальных символов URL.

SQL-пароль устанавливается при каждом деплое. Командная задача Ansible может показывать changed на повторном выполнении. Повторяемость здесь означает достижение того же итогового состояния ролей. Отдельной оптимизации проверки изменения парольного хеша не делали.

Пароль в .env нужен только конкретной среде. PostgreSQL-контейнер получает административный пароль через POSTGRES_PASSWORD, API и worker получают URL tickets_app. Изменение POSTGRES_PASSWORD в Compose само по себе не меняет пароль существующей роли на уже инициализированном томе.

Локально SQL настройки ролей дважды выполнили внутри транзакции и завершили ROLLBACK. Оба выполнения прошли.

Затем автоматизацию проверили успешным prod-деплоем и перенесли на staging через те же общие задачи. В staging Vault добавили отдельный vault_postgres_app_password.

## 24. Итоговая проверка прав в обеих средах

После каждого завершённого деплоя проверяли pg_stat_activity и pg_roles.

```sql
SELECT usename, count(*)
FROM pg_stat_activity
WHERE datname = current_database()
GROUP BY usename;

SELECT rolname, rolsuper, rolcreatedb, rolcreaterole
FROM pg_roles
WHERE rolname IN ('tickets_app', 'tickets_runtime');
```

На prod и staging получили два подключения tickets_app. Диагностическая сессия psql под tickets дала ещё одно подключение tickets.

У обеих ролей приложения три проверенных административных атрибута равны false. API и PostgreSQL healthy, frontend и worker running, /ready возвращает статус ready.

В ходе первого контроля staging пользователь сообщил об успешной сборке, но роли ещё отсутствовали. Позднее после завершения deploy_staging появились tickets_app и tickets_runtime, а подключения переключились. Это различие между завершением сборки образов и завершением применения Ansible.

Число подключений является снимком момента проверки. Оно может меняться в зависимости от пула и активности приложения.

## 25. Ошибки недели и порядок диагностики

| Наблюдение | Установленная причина | Исправление |
|---|---|---|
| No valid credential sources found | В терминале отсутствовали S3 credentials | Настройка scripts/terraform и запуск через него |
| auth_url or cloud must be specified | Отсутствовало окружение OpenStack | Восстановление OS_* |
| token not provided | Отсутствовал TWC_TOKEN | Настройка токена DNS |
| SSH banner timeout | Разрешён прежний исходящий IP | План и применение нового правила SSH |
| Host key verification failed | Клиент не подтвердил ключ сервера | Проверка отпечатка через консоль и known_hosts |
| No package matching docker.io | Пустой локальный индекс APT | Реальное обновление индекса и повторная проверка |
| API connection refused при первом старте | Healthcheck увидел временный PostgreSQL через сокет | pg_isready через TCP |
| Could not find compose.staging.yaml on Controller | Файл удалили из Git коммитом 321976f | Восстановление файла и новый staging-релиз |
| Pong и затем exit code 1 без плейбука | Проверка формата image input завершалась молча | Проверка ссылок и информативная ошибка workflow |
| Внешний HTTP не работает при healthy API | Loopback-публикация frontend и/или закрытый порт 80 | Публикация 80 и Terraform security group |
| INSERT has more expressions than target columns | В seed осталось дублирующее значение venue | Исправление VALUES и пересборка |
| migrate работает бесконечно | Бинарник запускал HTTP-сервер | Восстановление api migrate и новый релиз |
| Vault-файл ищется в неверном каталоге | Относительный путь от infra/terraform | Переход в корень репозитория |

Фраза on the Ansible Controller в ошибке copy относится к машине, на которой выполняется Ansible. В CI это runner. Исходный Compose должен присутствовать в checkout runner.

Предупреждение о Python interpreter discovery сопровождало успешные подключения. Оно сообщало, какой интерпретатор автоматически найден.

Предупреждение о deprecated vars dictionary относится к будущей совместимости Ansible. В текущей реализации обращения vars.get в шаблоне .env и проверках могут продолжать его вызывать. В рамках недели это предупреждение не устранили.

## 26. Команды оператора

Все локальные команды ниже предполагают корень ~/Documents/infra.

Проверить состояние Git перед релизом.

```sh
git status --short --branch
git diff --check
git diff --cached
```

Проверить inventory.

```sh
ansible-inventory -i infra/ansible/inventory.prod.yml --graph
ansible-inventory -i infra/ansible/inventory.ini --graph
```

Проверить синтаксис, предоставив пароль Vault при необходимости.

```sh
ansible-playbook -i infra/ansible/inventory.prod.yml infra/ansible/prod.yml --syntax-check --ask-vault-pass
ansible-playbook -i infra/ansible/inventory.ini infra/ansible/site.yml --syntax-check --ask-vault-pass
```

Посмотреть состояние контейнеров prod.

```sh
ssh root@tickets-iac.test-stand.fun \
  'cd /opt/tickets-prod && docker compose ps -a'
```

Посмотреть лог остановленного API.

```sh
ssh root@tickets-iac.test-stand.fun \
  'cd /opt/tickets-prod && docker compose logs --tail 60 api'
```

Проверить публичные точки входа.

```sh
curl -fsS http://178.72.184.147/api/version
curl -fsS http://178.72.184.147/api/events
curl -fsS http://tickets-iac.test-stand.fun/api/version
curl -fsS http://tickets-iac.test-stand.fun/api/events
```

Проверить схему prod.

```sh
ssh root@tickets-iac.test-stand.fun \
  'cd /opt/tickets-prod && docker compose exec -T postgres psql -U tickets -d tickets' <<'SQL'
SELECT name FROM schema_migrations ORDER BY name;
SELECT column_name FROM information_schema.columns
WHERE table_schema = 'public' AND table_name = 'events'
  AND column_name IN ('venue', 'venue_name');
SQL
```

Ожидаемый итог схемы — пять миграций и только venue_name из двух проверяемых колонок.

## 27. Критерии результата и дальнейшие границы

| Критерий | Свидетельство |
|---|---|
| Разные данные staging и prod | Разные VM и Compose-тома, demo seed отключён в prod |
| Явное управление версией | Git SHA в UI/API, три digest в release.json |
| Проверка перед продвижением | Артефакт создаётся после успешного staging |
| Управляемый момент prod-релиза | Ручной workflow по run_id |
| Совместимый expand | Старый API прочитал каталог после 003 |
| Проверенный backfill | Оба staging-счётчика равны 0 |
| Отдельный contract | 005 применена отдельным выпуском |
| Ограниченные подключения | tickets_app в pg_stat_activity обеих сред |
| Автоматизация ролей | Общий Ansible после миграций |
| Инфраструктура prod описана кодом | Существующий Terraform VM и сетевых ресурсов |

Полное разделение Terraform state между staging и prod в этой работе не продемонстрировано. Prod управляется существующим state недели 9. Staging пока остаётся за пределами Terraform.

Миграции продолжают использовать суперпользователя tickets. Дальнейшее ограничение мигратора владельцем конкретной схемы в упражнение не входило.

PostgreSQL работает в одном контейнере на VM каждой среды. Отдельная проверка восстановления данных после contract в этой неделе не проводилась.

Прямые проверки публичных HTTP-точек входа выполнялись с Mac. Prod-workflow проверяет /ready через Ansible с VM. Такой тест может быть зелёным при закрытом внешнем порте, что и наблюдали.

В дальнейшем добавление таблиц потребует пересмотра runtime-grants.sql. Сейчас разрешения перечислены явно для events и reservations. Автоматические права на любые будущие таблицы не настроены.

## 28. Вопросы для самостоятельной проверки

1. Почему одинаковый путь /var/lib/postgresql/data не означает общую базу между средами?
2. Как различаются APP_VERSION, API_IMAGE, image digest и run_id?
3. Где хранится release.json и кто его читает?
4. Почему повтор старого run_id может вернуть старую Compose-конфигурацию?
5. Как отличить проблему SSH-сети от неподтверждённого host key и отказа в доступе по пользовательскому ключу?
6. Почему pong не подтверждает готовность приложения?
7. Что происходит, если role bootstrap завершается ошибкой после успешных миграций?
8. Почему COALESCE с удалённой колонкой не спасает старый SQL?
9. Почему после ошибки seed удалённая внутри миграции колонка снова обнаружилась в базе?
10. Какие компоненты исторического релиза нужно проверить перед откатом после contract?
11. Почему создание роли с тем же именем на staging и prod не объединяет их доступы?
12. Как подтвердить, что worker действительно использует tickets_app?
13. Что именно проверяет prod /ready и какой внешний отказ он может пропустить?
14. Какой дополнительный эксперимент нужен, чтобы подтвердить развёртывание текущей версии с нуля?

## 29. Основные файлы недели

- [.github/workflows/pr-ci.yml](../../.github/workflows/pr-ci.yml) — сборка, публикация, staging, манифест.
- [.github/workflows/staging-ping.yml](../../.github/workflows/staging-ping.yml) — staging Ansible и smoke.
- [.github/workflows/prod-ping.yml](../../.github/workflows/prod-ping.yml) — проверка доступа runner к prod.
- [.github/workflows/promote-prod.yml](../../.github/workflows/promote-prod.yml) — продвижение выбранного релиза.
- ../../deploy/compose.staging.yaml и ../../deploy/compose.prod.yaml — конфигурация сред.
- [deploy/postgres/runtime-grants.sql](../../deploy/postgres/runtime-grants.sql) — роли и разрешения.
- ../../infra/ansible/site.yml и ../../infra/ansible/prod.yml — точки входа.
- [infra/ansible/tasks/deploy.yml](../../infra/ansible/tasks/deploy.yml) — общий сценарий доставки.
- [infra/ansible/tasks/docker.yml](../../infra/ansible/tasks/docker.yml) — установка Docker.
- [infra/ansible/bootstrap-prod-ci.yml](../../infra/ansible/bootstrap-prod-ci.yml) — первичная установка публичного CI-ключа.
- [infra/ansible/group_vars](../../infra/ansible/group_vars) — параметры и зашифрованные секреты окружений.
- [infra/terraform/security.tf](../../infra/terraform/security.tf) — правила SSH и HTTP.
- [scripts/terraform](../../scripts/terraform) — загрузка локальных credentials.
- [app/api/main.go](../../app/api/main.go) — версия, режим миграции, запуск сервера.
- [app/internal/booking/store.go](../../app/internal/booking/store.go) — механизм миграций и чтение venue_name.
- [app/internal/booking/migrations](../../app/internal/booking/migrations) — последовательность изменений схемы и seed.
- [app/frontend/src/main.jsx](../../app/frontend/src/main.jsx) — версия UI в футере.

Практику следует воспроизводить с учётом текущей схемы. Уже применённые миграции не переименовываются и не редактируются для изменения действующей базы. Новое изменение получает следующий SQL-файл.
