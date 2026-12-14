# Локальная лаборатория

Выполнять из каталога проекта в Bash. Для этой ВМ предварительно выполнить `source ~/practice/state/env`. Установлены Go 1.27.5, Docker, Python 3 и openssl.

## Проверка без кластера
```bash
go test -v ./...
go vet ./...
scripts/build
scripts/smoke
docker save lab/gateway:local -o app.tar
sha256sum app.tar >app.tar.sha256
```
Временная сеть и три контейнера удаляются обработчиком EXIT. Проверка выполняется по 127.0.0.1:18080. Порт должен быть свободен. Пример подписания временного JWT находится в scripts/check.py. Не передавать ключ в параметрах командной строки и не запускать с xtrace.
Для раздельного запуска использовать один образ с ROLE=catalog, orders или gateway. В gateway нужны JWT_KEY от 32 байт и HTTP-адреса CATALOG, ORDERS через запятую. Встроенный лимит RPS=50 общий на экземпляр. Для проверки использовать GET /catalog и POST /orders с JSON {"sku":"book","quantity":2}. Статусы 200 и 201. Заказ не сохраняется. /metrics, /health и /ready доступны без токена.

## Первый локальный запуск K3s на учебной ВМ
Перед установкой убедиться, что нет существующего кластера, доступен sudo, не было проброса 6443 наружу, PSI и свободное место позволяют запуск. scripts/bootstrap сверяет хеш установщика и создает systemd-службу. При изменении хеша проверить новую версию вручную. Не открывать kubeconfig для всех пользователей.
```bash
scripts/local-lab
```
Запускается установка только при отсутствии службы. Ожидается узел Ready, CoreDNS, импорт локального TAR в k8s.io, три успешных rollout, проверка HTTP через локальный port-forward. Этот запуск предназначен только для отдельной ВМ без существующего развертывания gateway-lab. Не применять к чужому кластеру. Установку и сетевое взаимодействие предстоит подтвердить. При отказе проверить
```bash
systemctl status k3s --no-pager
sudo k3s kubectl get nodes
sudo k3s kubectl -n gateway-lab get pods,svc,networkpolicy
sudo k3s kubectl -n gateway-lab get events --sort-by=.lastTimestamp
sudo k3s ctr -n k8s.io images ls -q
```
Не публиковать неочищенные журналы systemd. Для повторной версии использовать новый тег из 40 символов SHA коммита, чтобы изменить шаблон Pod.
```bash
tag=$(git rev-parse HEAD)
scripts/build "$tag"
scripts/smoke "$tag"
docker save "lab/gateway:$tag" -o "$tag.tar"
scripts/deploy "$tag" "$tag.tar"
scripts/verify
```
Для отката сначала проверить историю для каждого Deployment. Если есть предыдущие версии, выполнить rollout undo по одному для нужных компонентов и повторить scripts/verify.
```bash
sudo k3s kubectl -n gateway-lab rollout history deployment/gateway
sudo k3s kubectl -n gateway-lab rollout undo deployment/gateway
sudo k3s kubectl -n gateway-lab rollout status deployment/gateway
```
Для паузы на выделенном стенде сначала сохранить состояние и количество реплик, затем уменьшить число реплик и остановить службу. Системные контейнеры следует проверить отдельно. Не выполнять uninstall.
```bash
sudo k3s kubectl -n gateway-lab scale deployment gateway catalog orders --replicas=0
sudo systemctl stop k3s
sudo systemctl start k3s
sudo k3s kubectl -n gateway-lab scale deployment gateway catalog orders --replicas=1
scripts/verify
```
Каталог fixtures предназначен только для анализа. Не применять его через kubectl и не запускать тестовые образы.

## Защищенная доставка с GitHub

На машине оператора используются gh и локальная авторизация sudo. Проверить права на выбранный репозиторий. На выделенной ВМ перед продолжением убедиться, что namespace gateway-lab принадлежит проекту. Команда выбирает последний завершившийся push. При ошибке workflow или несовпадении текущей вершины main скрипт отказывает в выпуске.
```bash
run=$(gh run list -w security.yml --event push -b main -L 1 --json databaseId --jq '.[0].databaseId')
gh run watch "$run" --exit-status && scripts/pull-release "$run"
```
Скрипт извлекает только approved-<sha> из успешного Gateway security. Архив и сумма находятся в одном артефакте. Это проверка целостности при передаче, без независимой подписи. Без доверия к коду workflow и доступу на запись в main автоматическая установка недопустима. Проверка выполняется при запуске оператором. Постоянного процесса с правами root нет.
Для получения отчетов при отказе использовать отдельный каталог. Пример команды
```bash
python3 scripts/collect.py "$run" ~/practice/logs/v24
```
Для учебных экспериментов используется Controlled fixtures. Он не загружает релиз и не запускает старый образ. Проверка зависимостей Trivy в этом задании дополнительная. Обязательный Dependency-Check выполняется в Gateway security.

## Эксперимент runtime

Только для выделенного стенда K3s. Установка Falco требует доступа к ядру хоста. Нужны BTF, поддержка modern eBPF, Helm, заранее загруженный busybox:1.37.0 и чарт Falco 9.2.2. Проверка хеша встроена в scripts/incident. Перед запуском проверить RAM, PSI, свободное место и отсутствие namespace lab-security и incident-lab. Не запускать одновременно с тяжелыми сканированиями.
```bash
curl -fsSL https://github.com/falcosecurity/charts/releases/download/falco-9.2.2/falco-9.2.2.tgz -o ../../logs/v24/falco.tgz
scripts/response-build
scripts/incident install
scripts/incident status
scripts/incident test
```
Контрольный процесс sh -c true запускается исключительно в incident-lab/target. Сначала проверяется журнал dry-run, затем меняется DRY_RUN и запускается второе событие. После PATCH требуются реальные отказы двух новых соединений. Сценарий возвращает режим имитации и метку online через EXIT. При прерывании проверить состояние и выполнить scripts/incident restore. Не применять манифест заново для имитации восстановления. Для временной остановки выделенного стенда сначала восстановить метку, затем остановить службу K3s по инструкции выше. Удаление namespaces и томов сценарием не предусмотрено.
