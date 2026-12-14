# SS13 Statistics

* **Tau Ceti:** https://github.com/TauCetiStation/TauCetiClassic/
* **Code:** https://github.com/KIBORG04/ProjectTau
* **Поддержать проект (и посмотреть на кошку):** [Boosty](https://boosty.to/kib.org) 

---

## Описание
SS13 Statistics - это система для агрегации и обработке статистики по билду игры SS13 Tau Ceti. Сейчас реализовано множество разнообразных представлений данных, личная статистика игроков, тепловые карты и другое.

## Тепловая карта смертей
<p align="center">
  <img src="https://github.com/KIBORG04/ProjectTau/blob/master/deaths.png?raw=true" alt="Diagram"/>
</p>

## Развёртывание 
```shell
git clone https://github.com/KIBORG04/ProjectTau.git
```

Свои настройки конфигурации вы можете указать в `./config/config.yaml` и `docker-compose.yml`.

> [!IMPORTANT]
> Для работы конфигов, вам необходимо убрать из названия файла `./config/config-example.yaml` 
> постфикс `-example`. Затем вписать свои настройки.

Запуск через docker-compose:
```shell
docker-compose build
docker-compose up
```

Сервис запустится по адресу `localhost:8080`.

### Дополнительная статистика в итогах станции

Итоги читают агрегаты из представлений MySQL `erro_monthly_online`, `erro_player_cohorts`, `erro_ban_stats`, `erro_whitelist_stats` и `erro_library_stats`. Если представлений нет, можно положить выгрузки в `config/erro_stats/`. В Docker эта папка доступна через существующий том `config`.

Для явного выбора каталога с агрегатами задайте `WRAPPED_ERRO_STATS_DIR` перед запуском. Этот параметр сохраняет основной источник телеметрии. Переменная `WRAPPED_ERRO_CSV_DIR` переключает на CSV всю телеметрию. После замены файлов перезапустите приложение для сброса кеша.

Поддерживаются CSV с заголовками и разделителем `;`. Для каждого представления берётся последний файл по имени, например `erro_monthly_online_202612132207.csv`. Библиотека отображается за всё время, остальные данные фильтруются по выбранному году.
