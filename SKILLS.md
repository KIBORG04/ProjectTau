# Практические проверки ProjectTau

Это справочник для разработчиков и агентов. Общие правила находятся в [AGENTS.md](AGENTS.md), карта пакетов в [ARCHITECTURE.md](ARCHITECTURE.md).

## Проверить изменение итогов

Выполняй из корня репозитория с версией Go из `go.mod`. Для этих проверок запуск сервиса не нужен. Команды `node --check` и `node --test` требуют Node.js 18+ в `PATH` (если `node` недоступен в среде, явно укажи в отчёте, что JS-проверки не выполнялись).

```sh
go test -count=1 -skip Integration ./internal/controller ./internal/errodb ./internal/service/stats/wrapped
go build ./internal/controller ./internal/service/stats/wrapped
node --check web/static/scripts/wrapped.js
node --check web/static/scripts/personnel.js
node --test web/tests/personnel.test.cjs
git diff --check
```

Для проверки с настроенной локальной PostgreSQL используй отдельный запуск и проверь в выводе, выполнился ли тест.

```sh
go test -v -count=1 -run ^TestWrappedReadOnlyIntegration$ ./internal/service/stats/wrapped
```

Сервис читает `config/config.yaml`, но переменные окружения `POSTGRES_HOST` и остальные `POSTGRES_*` перекрывают секцию `db` из файла. Ориентир для локальной настройки — `config/config-example.yaml`. Используй изолированные настройки БД и интеграций. При существующей схеме можно указать `DB_AUTO_MIGRATE=skip`. Этот флаг управляет только миграциями.

## Проверить число новичков

В `internal/service/stats/wrapped/erro_source.go` приоритет источников такой: `WRAPPED_ERRO_STATS_DIR` (по умолчанию `config/erro_stats`) дополняет/перекрывает витрины сообщества, а основная телеметрия берётся из `WRAPPED_ERRO_CSV_DIR`, затем `WRAPPED_ERRO_CONFIG` (по умолчанию `config/online_stats.yaml`) и далее локального dev-fallback `localDevErroCSVDir` (`C:\Users\Alexey\Downloads\results`).

1. Возьми выгрузки одного среза. Разделитель CSV — точка с запятой. Проверь уникальность пары год и месяц и наличие всех ожидаемых месяцев. `findNewestCSV` выбирает файл лексикографически (`sort.Strings`), поэтому не смешивай в одном каталоге `*_preview.csv` и датированные выгрузки (`preview` сортируется позже цифр).
2. В `erro_monthly_online` сложи `new_players` за выбранный `active_year`. Сумма `unique_players` повторно учитывает людей между месяцами. `logins_count` считает входы.
3. В `erro_player_cohorts` найди строку с `join_year = active_year` для этого года. Сверь `active_players` с результатом шага 2. Если числа различаются, проверь даты снимков и пропуски. Не подменяй одно число другим.
4. В `erro_player_cohorts` основная схема использует вложенные группы `active_5d_players` (≥5 дней) и `regular_20d_players` (20+ дней), а legacy-схема (`fallbackColumns`) — стаж `1 000`, `10 000` и `50 000` минут. В обоих случаях не складывай вложенные группы. Из агрегатов нельзя восстановить число разных людей, отсеять вторые аккаунты или доказать участие в раунде.

## Проверить ожидание и кэш

В PowerShell на локальном сервере наблюдай заголовки и события по мере поступления. Финальный объект может занимать несколько мегабайт. В Windows PowerShell 5.1 двойные кавычки внутри одинарных для нативного `curl.exe` нужно экранировать как `\"` (в PowerShell 7.3+ работает `'{"year":2026}'`).

```powershell
curl.exe -N -i -H 'Content-Type: application/json' -H 'Accept: application/x-ndjson' --data-raw '{\"year\":2026}' http://127.0.0.1:8080/api/wrapped/server
```

Выбери доступный год. Сравни первый и повторный запросы, затем проверь обычный JSON без специального Accept. Если события приходят одновременно, сравни прямое подключение и прокси. При добавлении или изменении этапа обнови `serverPhases` в `server.go` и/или `total` в `player.go`, а также индексы последующих этапов. В `wrapped.js` шкала прогресса и счётчик `Этап X из Y` должны обновляться только по реальным NDJSON-кадрам (`done`/`total`) — не имитируй движение прогресса таймером (таймер `phraseTimer` управляет только ротацией текстовых фраз из `LOADING_PHRASES_*`).

## Проверить карточку

Открой профиль, перейди к итогам и сравни портрет с экспортом. Проверь 390 и 1240 пикселей, одну и три номинации, общий ранг и пустой список. Скачай PNG, проверь размер 1200 × 630, кириллицу и то, что в отчёте по `ckey` на карточке выводится `ckey` без имён кукол (для отчёта только по персонажу без `ckey` `playerIdentity` выводит имя первого персонажа). Для новой картинки добавь геометрию в `personnel.js`. Сохрани фиксированный viewBox, локальные заливки и независимость от внешних ресурсов.
