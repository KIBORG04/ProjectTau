# SS13 Statistics

* **Tau Ceti:** https://github.com/TauCetiStation/TauCetiClassic/
* **Code:** https://github.com/KIBORG04/ProjectTau
* **Поддержать проект (и посмотреть на кошку):** [Boosty](https://boosty.to/kib.org) 

---

## Описание
SS13 Statistics - это система для агрегации и обработки статистики по билду игры SS13 Tau Ceti. Сейчас реализовано множество разнообразных представлений данных, личная статистика игроков, тепловые карты и другое.

## Тепловая карта смертей
<p align="center">
  <img src="https://github.com/KIBORG04/ProjectTau/blob/master/deaths.png?raw=true" alt="Diagram"/>
</p>

## Развёртывание 
```shell
git clone https://github.com/KIBORG04/ProjectTau.git
```

Свои настройки конфигурации вы можете указать в `./config/config.yaml` и `docker-compose.yml` (переменные окружения `POSTGRES_*` перекрывают секцию `db` из `config.yaml`). Для воркера `online_stats_worker` и подключения к MySQL ERRO используйте `./config/online_stats.yaml` (ориентир — `./config/online_stats-example.yaml`).

> [!IMPORTANT]
> Для работы конфигов, вам необходимо убрать из названия файла `./config/config-example.yaml` 
> постфикс `-example`. Затем вписать свои настройки.

Запуск через Docker Compose:
```shell
docker compose build
docker compose up
```

Сервис запустится по адресу `localhost:8080`.

### Дополнительная статистика в итогах станции

Итоги читают агрегаты из представлений MySQL `erro_monthly_online`, `erro_player_cohorts`, `erro_ban_stats`, `erro_ban_job_stats`, `erro_whitelist_stats`, `erro_library_stats` и `erro_library_books`. Если представлений нет, можно положить выгрузки в `config/erro_stats/`. В текущем `docker-compose.yml` том `./config:/usr/src/taustats/config` примонтирован только к `online_stats_worker`, а в образ `projecttau` каталог `config` попадает при сборке; чтобы обновлять CSV в `config/erro_stats/` без пересборки образа, добавьте этот том и в сервис `projecttau`.

Для явного выбора каталога с агрегатами задайте `WRAPPED_ERRO_STATS_DIR` перед запуском. Этот параметр сохраняет основной источник телеметрии. Переменная `WRAPPED_ERRO_CSV_DIR` переключает на CSV всю телеметрию. После замены файлов перезапустите приложение для сброса кеша.

Поддерживаются CSV с заголовками и разделителем `;`. Для каждого представления берётся последний файл по имени (лексикографическая сортировка `sort.Strings`), например `erro_monthly_online_202612132207.csv` — не оставляйте в том же каталоге файлы `*_preview.csv`, иначе они перекроют датированные выгрузки. Данные библиотеки (`erro_library_stats` и `erro_library_books`) отображаются за всё время, остальные данные фильтруются по выбранному году.
