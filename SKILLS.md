# Практические проверки ProjectTau

Это справочник для разработчиков и агентов. Общие правила находятся в [AGENTS.md](AGENTS.md), карта пакетов в [ARCHITECTURE.md](ARCHITECTURE.md).

## Проверить изменение итогов

Выполняй из корня репозитория с версией Go из `go.mod`. Для этих проверок запуск сервиса не нужен. Команды `node --check` и `node --test` требуют Node.js 18+ в `PATH` (если `node` недоступен в среде, явно укажи в отчёте, что JS-проверки не выполнялись).

```sh
go test -count=1 -skip Integration ./internal/controller ./internal/errodb ./internal/service/stats/wrapped
go test -count=1 -run "TestMapTiles" ./internal/controller
go build ./internal/controller ./internal/service/stats/wrapped
node --check web/static/scripts/map-tiles.js
node --check web/static/scripts/wrapped-feed-cache.js
node --check web/static/scripts/wrapped.js
node --check web/static/scripts/personnel.js
node --test web/tests/map-tiles.test.cjs web/tests/personnel.test.cjs web/tests/wrapped-feed-cache.test.cjs
python -m py_compile scripts/generate_map_tiles.py
docker compose config --quiet
git diff --check
```

Для проверки с настроенной локальной PostgreSQL используй отдельный запуск и проверь в выводе, выполнился ли тест.

```sh
go test -v -count=1 -run ^TestWrappedReadOnlyIntegration$ ./internal/service/stats/wrapped
```

Сервис читает `config/config.yaml`, но переменные окружения `POSTGRES_HOST` и остальные `POSTGRES_*` перекрывают секцию `db` из файла. Ориентир для локальной настройки — `config/config-example.yaml`. Используй изолированные настройки БД и интеграций. При существующей схеме можно указать `DB_AUTO_MIGRATE=skip`. Этот флаг управляет только миграциями.

## Проверить число новичков

В `internal/service/stats/wrapped/erro_source.go` приоритет источников такой: `WRAPPED_ERRO_STATS_DIR` (по умолчанию `config/erro_stats`) дополняет/перекрывает витрины сообщества, а основная телеметрия берётся из `WRAPPED_ERRO_CSV_DIR`, затем `WRAPPED_ERRO_CONFIG` (по умолчанию `config/online_stats.yaml`) и далее локального dev-fallback `config/erro_csv` (в `.gitignore` и `.dockerignore`). Если `WRAPPED_ERRO_CSV_DIR` задан явно, но каталог недоступен, код не откатывается к MySQL.

- Проверь `TestArchivedStationLists`. При `WRAPPED_ERRO_ARCHIVE_FALLBACK=1` с недоступной MySQL и подходящим CSV-снимком проверь дату в подсказках заголовков лобби и реагентов. Для старой схемы подсказка указывает доли среди сохранённых профессий. Без снимка обе колонки должны скрыться.
- В `/wrapped` переключись со станции на досье и обратно. PNG доступен только в досье. Проверь четыре цитаты, перенос длинного имени, отсутствие нападавшего, прокрутку книг и реагентов и переключение между рекордным и обычным взрывами. Проверь пустой отчёт и повторное открытие непустого, шесть цветов урона и одинаковую цитату на превью и в PNG, если нет номинаций.

1. Возьми выгрузки одного среза. Разделитель CSV — точка с запятой. Проверь уникальность пары год и месяц и наличие всех ожидаемых месяцев. `findNewestCSV` выбирает файл лексикографически (`sort.Strings`), поэтому не смешивай в одном каталоге `*_preview.csv` и датированные выгрузки (`preview` сортируется позже цифр).
2. В `erro_monthly_online` сложи `new_players` за выбранный `active_year`. Сумма `unique_players` повторно учитывает людей между месяцами. `logins_count` считает входы.
3. В `erro_player_cohorts` найди строку с `join_year = active_year` для этого года. Сверь `active_players` с результатом шага 2. Если числа различаются, проверь даты снимков и пропуски. Не подменяй одно число другим.
4. В `erro_player_cohorts` основная схема использует вложенные группы `active_5d_players` (≥5 дней) и `regular_20d_players` (20+ дней), а legacy-схема (`fallbackColumns`) — стаж `1 000`, `10 000` и `50 000` минут. В обоих случаях не складывай вложенные группы. Из агрегатов нельзя восстановить число разных людей, отсеять вторые аккаунты или доказать участие в раунде.

## Проверить ожидание и кэш

При проверке NDJSON допускай одинаковый done при одновременном старте двух этапов. Проверь, что счётчик не убывает и после обеих частей приходит итоговый ответ. Для проверки частичной выдачи добавь к запросу NDJSON заголовок `-H "X-Wrapped-Preview: 1"`. На холодном запросе проверь section и partial, при смене года исключи показ старого ответа. Из кэша допустим один кадр data. Для досье замеряй поиск персонажей, время до service и время до data по отдельности. Сверяй сумму crew_shifts по месяцам с total_shifts. При отказе удалённого ERRO проверь первое открытие с холодным кэшем игрока и повторное после восстановления источника.

В PowerShell на локальном сервере наблюдай заголовки и события по мере поступления. Финальный объект может занимать несколько мегабайт. В Windows PowerShell 5.1 двойные кавычки внутри одинарных для нативного `curl.exe` нужно экранировать как `\"` (в PowerShell 7.3+ работает `'{"year":2026}'`).

```powershell
curl.exe -N -i -H 'Content-Type: application/json' -H 'Accept: application/x-ndjson' --data-raw '{\"year\":2026}' http://127.0.0.1:8080/api/wrapped/server
```

Выбери доступный год. Сравни первый и повторный запросы, затем проверь обычный JSON без специального Accept. Если события приходят одновременно, сравни прямое подключение и прокси. При добавлении или изменении этапа обнови `serverPhases` в `server.go` и/или `total` в `player.go`, а также индексы последующих этапов. В `wrapped.js` шкала прогресса и счётчик `Этап X из Y` должны обновляться только по реальным NDJSON-кадрам (`done`/`total`) — не имитируй движение прогресса таймером (таймер `phraseTimer` управляет только ротацией текстовых фраз из `LOADING_PHRASES_*`).

## Проверить карточку

Открой профиль, перейди к итогам и сравни портрет с экспортом. Проверь 390 и 1240 пикселей, одну и три номинации, общий ранг и пустой список. Скачай PNG, проверь размер 1200 × 630, кириллицу и то, что в отчёте по `ckey` на карточке выводится `ckey` без имён кукол (для отчёта только по персонажу без `ckey` `playerIdentity` выводит имя первого персонажа). Для новой картинки добавь геометрию в `personnel.js`. Сохрани фиксированный viewBox, локальные заливки и независимость от внешних ресурсов.

## Проверить архив досье

Запусти `go test -count=1 -run "TestDossier|TestRemoteDossierCacheRecovery" ./internal/service/stats/wrapped`. Проверь пороги 99/100 смен и 49/50 раундов, ничью, пустой год, перекрытие двух категорий и отсутствие совпадения у чужого ckey.

После завершения фонового расчёта посмотри размер без выгрузки персональных данных.

```sql
SELECT year, kind, schema_version, octet_length(payload) AS bytes
FROM wrapped_snapshots WHERE kind IN ('server', 'erro', 'dossiers')
ORDER BY year DESC, kind;
```

При повторном запуске дождись записи `restored` в журнале. Сравни время обоих POST-запросов поиска персонажей и досье. Отдельно проверь ручной выбор одной куклы и досье ниже порога. Для отказавшего ERRO проверь обновление после возвращения источника. Не запускай полный импорт ради этой проверки.

## Проверить хеши снимков

Запусти `go test -count=1 -run "TestReportFingerprint|TestCSVContentFingerprint|TestCSVRefreshInvalidatesLoadedBundle" ./internal/service/stats/wrapped`. Проверь `SHOW track_counts` и сравни версии в PostgreSQL до и после фонового прохода.

```sql
SELECT kind, year, source_round_count, source_tag, updated_at
FROM wrapped_snapshots
WHERE kind IN ('server', 'dossiers')
ORDER BY year DESC, kind;
```

В процессе обновления хеши могут временно различаться. По завершении оба снимка одного года должны иметь одинаковый тег. Без изменений входных данных время записи не должно меняться. Проверяй правки CSV на синтетических файлах, включая замену строки той же длины с сохранением времени файла. Не меняй рабочие данные и не сбрасывай статистику PostgreSQL ради теста.

## Проверка титров и ролей

В тестах пакета wrapped сценарии `TestDamageCreditsByIdentity` и `TestCharacterAntagScope` проверяют ничью, пустую выборку и разные области сравнения. В `TestWrappedReadOnlyIntegration` сверяй лидеров среди персонажей с личным досье без ckey. На узком экране переключи режим до ответа сервера, проверь сброс списка ожидания и прогресса. При спорном имени в счётчике ролей должен быть прочерк.

## Голосование за карточки

Проверь `go test -skip Integration ./internal/service/cardvotes ./internal/controller` и `node --check web/static/scripts/card-votes.js`. После миграции в тестовой PostgreSQL из `config/config.yaml` можно запустить в PowerShell `$env:TEST_CARD_VOTES='1'; go test -count=1 -run TestVotesIntegration ./internal/service/cardvotes`. Тест подменяет таблицы голосов, ключей и смертей временными внутри откатываемой транзакции. Нужны права на временные таблицы.

На тестовом стенде открой одну карточку дважды. После оценки проверь сумму и недоступность обеих кнопок в обеих копиях. Проверь откат и восстановление в журнале, отказ при повторном голосовании, узкий экран и пустую категорию рейтинга. Не оставляй тестовые оценки в рабочей базе.

В рейтинге последних слов сравни карточку в обеих десятках с той же смертью в итогах. Проверь отсутствие строки damages и две должности нападавшего в одном раунде. Эти случаи покрыты в `TestVotesIntegration/RankedPhraseContexts`.

Проверь /api/random_last_phrase и обновление карточки на главной с полным и отсутствующим context.

## Telegram-бот для игроков

Запускай go test ./cmd/ProjectTauBot и тесты internal/service/cardvotes. TestVotesIntegration проверяет стабильность десятки дня и малую выборку ленты. Для ручной проверки в личном чате открой /daily, пролистай вперёд и назад, проверь /top и /feed. Не оставляй тестовые голоса в рабочей базе.

TestSwipeWithoutDatabase проверяет пролистывание без обращения к БД, защиту следующей карточки от двойного нажатия и отказ при записи голоса.

В go test ./cmd/ProjectTauBot тест TestStationPhoto проверяет четыре плана, маркер, длинную подпись и отказ отправки через имитацию Telegram. Для запуска нужны PNG из web/static/images.

TestRecordWithoutMap проверяет короткую запись, длинные имена и перенос фразы без пробелов. TestStationPhoto сверяет центр карты в составе выписки. `TestDailyDeckCache`, `TestLeadersDeckCache` и `TestFeedResetCooldown` проверяют кэши `/daily`, `/top` и паузу сброса `/feed`.

## Проверить защиту API, админки и ERRO

```sh
go test -count=1 -run "TestWrappedSecurityLimitsAndHeaders|TestAdminSecretsCSRFAndNoAnalytics|TestStaticFileGuard|TestBallotCookieForwardedProtoRequiresProxy|TestCardVotesRateLimitMiddleware" ./internal/controller
go test -count=1 -run "TestBuildMySQLDSN|TestBuildSSHHostKeyCallback" ./internal/errodb
go test -count=1 -run "TestEscapeLikePattern|TestEmptyErroYearNegativeCachedForMySQLOnly" ./internal/service/stats/wrapped
```

Убедись, что `/web/static/data/state.json` и `*.yaml` под `/web/static/` отдают 404, формы `/admin/secrets` и `/admin/add_chronicle` отклоняют запросы без `csrf_token` и с `Sec-Fetch-Site: cross-site`, а на `/admin/*` нет `mc.yandex.ru`. При изменении `web/static/scripts/main.js` обнови параметр версии `?v=` в `web/templates/index.html`.
