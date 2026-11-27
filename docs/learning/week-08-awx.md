# Неделя 8. Деплой и откат staging через AWX

AWX даёт оператору форму запуска Ansible и журнал выполненных заданий. В нашем стенде оператору нужны две возможности — выбрать точную версию API и проверить, восстановилось ли бронирование. Ниже разобрана настройка шаблона для существующего плейбука. Практические запуски этой недели проходили в GitHub Actions.

## От команды на Mac к шаблону AWX

На Mac мы запускали:

```bash
ansible-playbook -i infra/ansible/inventory.ini infra/ansible/site.yml --ask-vault-pass
```

В AWX те же решения принимаются при настройке **Job Template**.

| Что выбираем | Настройка нашего стенда | Зачем |
|---|---|---|
| Project | `booking-infra`, Git, `https://github.com/kinzaz/booking.git`, ветка `master` | Синхронизация получает плейбук и файлы, которые он копирует на VM |
| Inventory | `booking-staging`, источник `Sourced from a Project`, проект `booking-infra`, файл `infra/ansible/inventory.ini` | После синхронизации внутри inventory есть группа `staging` с хостом `tickets-staging`. Эту группу выбирает `hosts: staging` |
| Machine credential | SSH-пользователь `root` и приватный ключ, публичная часть которого разрешена на учебной VM | Исполнитель AWX подключается к VM. Ему также нужны сетевой доступ к порту 22 и доверенный ключ хоста |
| Vault credential | Пароль расшифровки Ansible Vault | Ansible читает зашифрованные переменные staging, в том числе пароль PostgreSQL и учётные данные чтения реестра |
| Execution Environment | Образ среды исполнения с Ansible и коллекциями из `infra/ansible/requirements.yml` | Модули `community.docker` должны быть доступны процессу, исполняющему плейбук |

В **Templates** создать Job Template с именем `Деплой API на staging`, типом `Run`, указанными выше проектом, inventory, средой и двумя credentials. В поле **Playbook** выбрать `infra/ansible/site.yml`. Во вкладке **Survey** добавить обязательное поле версии с переменной `api_image`. Для упражнения подойдёт список разрешённых полных URI с digest. Через **Access** выдать команде операторов роль **Execute** для этого шаблона. Оператор сможет запустить подготовленное задание без выдачи ему приватного SSH-ключа.

[Плейбук стенда](../../infra/ansible/site.yml) · [Inventory](../../infra/ansible/inventory.ini) · [Коллекции проекта](../../infra/ansible/requirements.yml) · [Создание проекта в AWX](https://docs.ansible.com/projects/awx/en/24.6.1/quickstart/create_project.html)

## Как оператор откатывает API

1. В нашем эксперименте образ `a48ed4e0…` прошёл проверку готовности, но создание брони вернуло HTTP 503. После ошибки smoke-теста на VM сохранился прежний файл `/opt/tickets-staging/last-good-release.env`. [Запуск с учебной поломкой №16](https://github.com/kinzaz/booking/actions/runs/45835320095)
2. В AWX оператор открывает шаблон и нажимает **Launch**. В Survey выбирает значение `API_IMAGE` из записи последнего рабочего релиза. Для этого отката полное значение переменной `api_image` — `cr.selcloud.ru/tickets-lab/tickets-api@sha256:05093681f16585bc3a952881633096a3197b551f266e5d6c784a3b1e729ceb1f`. Эксперимент менял только API.
3. В **Jobs** оператор открывает созданное задание. В **Details** сверяет инициатора, шаблон, inventory и SCM Revision. Ревизия Git определяет, какой плейбук выполнился. Переданный `api_image` в переменных задания определяет, какой образ попросили запустить. В **Output** видны результат задачи Compose и итоговый PLAY RECAP.
4. Проверка восстановления состоит из двух частей. На VM сверяем ссылку работающего контейнера API через `docker inspect`, затем выполняем [smoke-тест](../../deploy/smoke.sh) через Nginx. Успех означает, что приложение создало бронь, вернуло тот же ID при повторе запроса и отменило бронь. В GitHub Actions это отдельный шаг после плейбука. Для такой же автоматической проверки в AWX потребуется добавить её в плейбук или связать деплой с отдельным проверочным заданием. [Успешный откат №17](https://github.com/kinzaz/booking/actions/runs/45836378174)
