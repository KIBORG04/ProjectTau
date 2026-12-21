[К обзору](README.md) · [Источники](sources.md)

# Имена для ачивок • RU / EN

Авторские варианты для годового досье. В конце строк указаны источники вдохновения. Игра и сайт этих наград автоматически не выдают. Поля сверены с [моделями ProjectTau](../../internal/service/stats/wrapped/models.go) и [расчётом досье](../../internal/service/stats/wrapped/player.go).

- Показатели относятся к выбранному году и текущему досье. Порог «много» выбирается отдельно для каждой номинации. Для процента проверь размер выборки. Пустое поле не даёт основания вручать награду.
- Для профессий смотри имя и число смен в `crew.top_jobs`. Список ограничен шестью позициями. Звание лидера требует проверки `rank` и `shared_with`. Название само по себе не заявляет единоличное первое место.
- Факсы за год и смены клоуном не доказывают, что игрок отправлял факс в роли клоуна. Нужна связь по раунду. То же ограничение касается причин смерти, содержимого анонсов и конкретных покупок.
- У урона по итогам смены и накопленного урона по типам разные источники. Для быстрой смерти значение в минутах имеет смысл только при известном раунде. Покупка заклинания не доказывает его применение.
- Английские варианты адаптированы под короткий заголовок. Подпись в соседней колонке — художественное дополнение. Варианты на одно и то же поле лучше чередовать.

## Документы и эфир

| Название | Запись в деле | Когда подходит | Истоки |
| --- | --- | --- | --- |
| **Второй лист пищит** · Page Two Squeaks | ЦК приняло факс. Теперь пытается его успокоить. | Много факсов · `crew.faxes_count` | [P01] [G05] |
| **Подпись круглая** · Signed in Red Nose | Эксперт не смог отличить печать капитана от носа клоуна. | Много факсов · `crew.faxes_count` | [F02] [P01] |
| **Отправлено с моего банана** · Sent from My Banana | Оригинал просьба вернуть в кожуре. | Много факсов · `crew.faxes_count` | [P01] [G07] |
| **Красным по ушам** · Loud and Red | Вам убавили громкость. Пришлось убавить ещё и яркость. | Много объявлений · `crew.announces_count` | [F03] |
| **Радио «Датчики»** · Sensor FM | Через час повторим для тех, кого всё ещё не видно. | Много объявлений · `crew.announces_count` | [F09] [W16] |
| **Попугай подал в отставку** · The Parrot Resigned | Он попробовал повторить за вами всю смену. | Много объявлений · `crew.announces_count` | [G03] |
| **Копия в общий** · CC’d to Common | Кому не слышно, тому уже едет бумажка. | Много и тех и других · `crew.faxes_count` + `crew.announces_count` | [P01] [F03] |

## Трудовая книжка

| Название | Запись в деле | Когда подходит | Истоки |
| --- | --- | --- | --- |
| **Здесь был ещё пол** · I Remember the Floor | Пока вам оформляли выслугу лет, заменили станцию. | Много смен · `crew.total_shifts` | [W08] [G01] |
| **Дубликат ключей от «Исхода»** · Spare Keys to Exodus | Утром открываете станцию. Вечером запираете космос. | Много разных дней · `crew.active_days` | [W01] [W04] |
| **ГП, ещё строчку** · Another Line, HoP | Оборот айдишки закончился на слове «и». | Много разных профессий · `crew.unique_jobs_count` | [W14] |
| **Сам себе отдел кадров** · A One-Person Job Fair | В очереди к ГП вы стояли с обеих сторон стекла. | Много разных профессий · `crew.unique_jobs_count` | [W14] |
| **Вахта до титров** · Last One in the Credits | Музыка уже кончилась. Вы всё ещё на рабочем месте. | Много смен до конца · `crew.leave_profile.stayed_until_end` | [G01] |
| **В морозилке есть свет** · The Light Stays On | За столько смен в крио вы успели это проверить. | Часто уходит в крио · `crew.leave_profile.cryopod` | [F02] |
| **Не будить до сиквела** · Wake Me for the Sequel | Крышку закрыли изнутри. | Выходы в призрака в крио · `crew.leave_profile.ghosted_in_cryo` | [F02] [G08] |
| **Капитан, распишитесь за станцию** · Sign for One Station | В графе «состояние при возврате» капитан нарисовал план обломков. | Много капитанских финишей · `crew.captain_finishes` | [F02] [G01] |

## Деньги и травмы

| Название | Запись в деле | Когда подходит | Истоки |
| --- | --- | --- | --- |
| **Сдачи нет даже у ЦК** · CentCom Can’t Break That | Весь шаттл скидывался, чтобы разменять вам одну купюру. | Крупный рекорд по деньгам в итогах смены · `crew.best_cash` | [G01] |
| **Куплю ГрузТорг. Целиком** · Buying CargoMart. All of It | На вопрос «какой лот?» вы обвели каталог. | Крупный рекорд по деньгам в итогах смены · `crew.best_cash` | [F07] [G09] |
| **Ручная кладь дороже шаттла** · Carry-On Worth More Than the Shuttle | Вас снова взвешивали отдельно от кошелька. | Часто самый богатый эвакуировавшийся · `crew.richest_count` | [G01] |
| **Принят по частям** · Some Assembly Required | В графе «количество пассажиров» медик написал дробь. | Большой разовый урон по итогам смены · `crew.worst_damage` | [G01] [W15] |
| **Сохраните чек и конечность** · Keep Receipt and Limb | Без заводской комплектации гарантия не действует. | Большой разовый урон по итогам смены · `crew.worst_damage` | [G01] [W15] |
| **Ёлка многоразовая** · Reusable Christmas Tree | С каждым рейсом на вас зажигается новая лампочка. | Часто самый избитый эвакуировавшийся · `crew.most_damaged_count` | [G01] [F03] |
| **Багаж приехал целее** · Baggage in Better Shape | Перевозчик опять советует ехать в чемодане. | Часто самый избитый эвакуировавшийся · `crew.most_damaged_count` | [G01] |

## Судмедэкспертиза

| Название | Запись в деле | Когда подходит | Истоки |
| --- | --- | --- | --- |
| **Бирка на резинке** · A Reusable Toe Tag | В морге решили больше не портить вам палец клеем. | Много смертей · `deaths.total_deaths` | [W15] |
| **Постоянный состав вскрытия** · Recurring Cast of the Autopsy | В титрах вы уже выше патологоанатома. | Много раундов со смертью · `deaths.rounds_died` | [W15] |
| **Я здесь случайно. Снова** · Wrong Shuttle. Again | На этот раз вы ошиблись дверью прямо в морг. | Много смертей · `deaths.total_deaths` | [W01] |
| **Сразу к сути** · Straight to the Autopsy | Врач не успел договорить «включите датчики». | Очень ранняя смерть при известном раунде · `deaths.fastest_death.value` + `deaths.fastest_death.round_id` | [F09] [W16] |
| **На одном вдохе** · One Breath Run | Вскрытие установило, что второго не было. | Много кислородного урона · `deaths.damage.oxy` | [W15] |
| **Всё тело — особая примета** · Distinguishing Marks Everywhere | Для опознания показали тот участок, где синяка нет. | Много физического урона · `deaths.damage.brute` | [W15] [W12] |
| **С обеих сторон до корочки** · Crispy on Both Sides | Повар опознал вас по степени прожарки. | Много ожогового урона · `deaths.damage.fire` | [W15] [F01] |
| **Проба положительная. На всё** · Positive for Everything | Химик забрал анализы вместо таблицы Менделеева. | Много токсического урона · `deaths.damage.toxin` | [W15] |
| **Копия копии копии** · Photocopy of a Photocopy | Левое ухо с каждым тиражом чуть светлее. | Много генетического урона · `deaths.damage.clone` | [W15] |
| **Мысль была одна** · Last Thought, First Casualty | Судя по снимку, удар пришёлся точно по ней. | Много урона мозгу · `deaths.damage.brain` | [W15] |
| **Здесь уже есть мой контур** · Same Chalk Outline | Детектив велел не смывать мел до следующей смены. | Несколько смертей в одной комнате · `deaths.top_death_rooms` | [W12] |
| **Второй ключ у нападавшего** · The Attacker Has a Spare Key | Незнакомцем в протоколе его давно не называют. | Один противник повторяется · `deaths.top_nemesis` | [W12] |
| **Показания кончились** · End of Statement | В протоколе осталась очень длинная строка с тире. | Есть записанные последние фразы · `deaths.last_phrases` | [F04] [W12] |
| **Очередь на опознание** · The Lineup Is Horizontal | В морге попросили выдавать талончики. | Много фрагов вне арены · `deaths.kills_total` | [W12] [W15] |

## Особые поручения

| Название | Запись в деле | Когда подходит | Истоки |
| --- | --- | --- | --- |
| **Фото в каждом конверте** · Every Envelope Has Your Face | Агент открыл задание. Уже здоровается. | Часто фигурирует как цель · `targeted.times_targeted` | [W09] |
| **Срок годности заказа истёк** · Contract Expired First | Печать выцвела раньше, чем вы умерли. | Много раз выжил как цель · `targeted.survived_target` | [W09] |
| **Мишень с обратным адресом** · Return to Sender | Вам опять прислали соболезнования. Вы опять ответили лично. | Часто выживает при достаточном числе покушений · `targeted.survival_pct` + `targeted.times_targeted` | [W09] |
| **Второй табель** · Double Payroll | НТ просит объяснить, кто ещё ставит вам смены. | Много раундов антагонистом · `antag.antag_rounds` | [W01] [W09] |
| **Дело закрыто изнутри** · Closed from the Inside | На последней странице дела вы поставили галочку. | Много выполненных целей · `antag.completed_objectives` | [G10] [W09] |
| **Получено. Исполнено. Съедено** · Read. Done. Eaten. | Вы уничтожаете инструкции строго после выполнения. | Высокая доля выполненных целей, достаточно заданий · `antag.objective_rate` + `antag.total_objectives` | [W09] |
| **Вам опять поверили** · They Bought It Again | В личном деле самая толстая папка — рекомендательные письма. | Много побед антагонистом · `antag.wins` | [W09] |
| **Повышен за подрывную работу** · Promoted for Undermining | Начальство довольно. Какое именно, не уточняется. | Большой положительный прирост MMR · `antag.year_mmr_delta` | [G01] [W09] |
| **Кассовый чек длиннее алиби** · Receipt Longer Than Your Alibi | На допросе вы попросили вернуть хотя бы бонусные ТК. | Много потраченных ТК · `antag.total_tc_spent` | [P03] [W12] |
| **Повторить заказ?** · The Usual? | Аплинк узнаёт вас раньше, чем сканер отпечатков. | Товар повторяется в сводке покупок · `antag.top_uplink_items` | [P03] [W09] |
| **Групповое фото на паспорт** · Group Passport Photo | В кадре один человек. Подписи заняли оборот. | Несколько поглощений генокрада · `antag.ling_victims` | [W10] |
| **Чужие лица по размеру** · Made-to-Measure Faces | В примерочной нашли семь комплектов зубов. | Несколько поглощений генокрада · `antag.ling_victims` | [W10] |
| **На бис, но за шлюзом** · Encore Outside the Airlock | Зрители просят повторить любимое заклинание с безопасного расстояния. | Одно заклинание покупали в нескольких раундах за мага · `antag.top_wizard_spells` | [W11] |
| **После титров тоже стреляют** · Post-Credits Shootout | Экипаж разошёлся. Вы остались на дополнительный сеанс. | Много фрагов именно на арене · `arena.kills` | [G01] |

## По профессии

| Название | Запись в деле | Когда подходит | Истоки |
| --- | --- | --- | --- |
| **Квента длиннее Яна** · Longer Than the Dog | Ваша автобиография кончилась на слове «ассистент». У Яна там ещё пролог. | Ассистент · `crew.top_jobs` | [F01] [W06] |
| **Уполномочен пищать** · Licensed to Squeak | Хонкоматерь заверила оба ботинка. | Клоун · `crew.top_jobs` | [W02] [G06] |
| **Свидетель промолчал письменно** · Silent in Writing | В протоколе оставили место для невидимых чернил. | Мим · `crew.top_jobs` | [W03] [W12] |
| **Допрос на блюдце** · Interview over Cheese | Свидетель № 349 согласился на сделку со следствием за сыр. | Детектив · `crew.top_jobs` | [F04] [W12] |
| **Задержан до выяснения вида** · Species Pending | В графе «приметы» кто-то написал «вчера был выше». | Офицер СБ · `crew.top_jobs` | [W13] [W10] |
| **Посол независимого карго** · Ambassador of Cargonia | Границу провели скотчем. Таможню открыли в окошке. | Квартирмейстер или грузчик · `crew.top_jobs` | [F01] [F07] [F08] |
| **Датчики, мать вашу** · Sensors, for the Love of Med | Последний раз прошу сегодня. Через минуту полночь. | Врач или главврач · `crew.top_jobs` | [F09] [W16] |
| **Не трогайте ириску** · Step Away from the Toffee | Инструктаж пришлось провести отдельно для ИИ. | Инженер · `crew.top_jobs` | [G02] |
| **Уточните дверь** · Which Door? | За смену вас попросили открыть всё, кроме вакансии второго ИИ. | ИИ · `crew.top_jobs` | [F11] [F12] [W04] |
| **Зарядка по закону** · Lawful Charging | Выполню приказ через три процента. | Киборг · `crew.top_jobs` | [W05] |
| **Гарантия до первой искры** · Warranty Void if Sparkling | Каждому клиенту выдаётся схема и запасная гирлянда. | Робототехник · `crew.top_jobs` | [F03] [F10] |
| **Гречка в кружке** · Buckwheat in a Mug | Экспертиза всё ещё не решила, пить ваш обед или резать. | Повар · `crew.top_jobs` | [F01] |
| **Улика смыта по графику** · Evidence Removed on Schedule | Детектив опоздал на место уборки. | Уборщик · `crew.top_jobs` | [F04] [W12] |
| **Отказано по собачьим причинам** · Denied by the Dog | Ян погрыз заявление. Решение обжалованию не подлежит. | Глава персонала · `crew.top_jobs` | [F01] [W14] |
| **Литургия в три гудка** · Three Honks for the Faithful | В первом ряду опять сидит мех. | Священник или капеллан · `crew.top_jobs` | [G06] [W02] |

[F01]: https://forum.taucetistation.org/t/ajsberg-tau-seti-2/46488/15
[F02]: https://forum.taucetistation.org/t/vrednye-sovety-space-station-edition/21909
[F03]: https://forum.taucetistation.org/t/prikolnye-i-zabavnye-czitaty-iz-igry/3096?page=273
[F04]: https://forum.taucetistation.org/t/prikolnye-i-zabavnye-czitaty-iz-igry/3096?page=114
[F07]: https://forum.taucetistation.org/t/gruztorg/42721
[F08]: https://forum.taucetistation.org/t/menya-zastavili-rasskazat-o-vendomatah/37684
[F09]: https://forum.taucetistation.org/t/kak-stat-krutym-medikom/17154?page=2
[F10]: https://forum.taucetistation.org/t/gajd-po-robototehnike/29053?page=2
[F11]: https://forum.taucetistation.org/t/banhamer-vzvod-malfohanterov/15445
[F12]: https://forum.taucetistation.org/t/rolkohant-ii-dva-metagejmera/16011
[G01]: https://github.com/TauCetiStation/TauCetiClassic/blob/6f27f23b2f066b2bcfabc97ce47a888218501bb7/code/game/gamemodes/scoreboard.dm#L184-L212
[G02]: https://github.com/TauCetiStation/TauCetiClassic/blob/6f27f23b2f066b2bcfabc97ce47a888218501bb7/code/modules/events/ion_storm.dm#L52-L74
[G03]: https://github.com/TauCetiStation/TauCetiClassic/blob/6f27f23b2f066b2bcfabc97ce47a888218501bb7/code/modules/mob/living/simple_animal/parrot.dm#L29-L154
[G05]: https://github.com/TauCetiStation/TauCetiClassic/blob/6f27f23b2f066b2bcfabc97ce47a888218501bb7/code/modules/paperwork/paperbin.dm#L60-L68
[G06]: https://github.com/TauCetiStation/TauCetiClassic/blob/6f27f23b2f066b2bcfabc97ce47a888218501bb7/code/modules/religion/bible_info.dm#L108-L115
[G07]: https://github.com/TauCetiStation/TauCetiClassic/blob/6f27f23b2f066b2bcfabc97ce47a888218501bb7/code/game/objects/items/weapons/clown_items.dm#L12-L74
[G08]: https://github.com/TauCetiStation/TauCetiClassic/blob/6f27f23b2f066b2bcfabc97ce47a888218501bb7/code/modules/flufftext/Dreaming.dm#L5-L54
[G09]: https://github.com/TauCetiStation/TauCetiClassic/blob/6f27f23b2f066b2bcfabc97ce47a888218501bb7/code/modules/cargo/shop.dm#L221
[G10]: https://github.com/TauCetiStation/TauCetiClassic/blob/6f27f23b2f066b2bcfabc97ce47a888218501bb7/code/game/gamemodes/objectives/custom.dm#L31-L32
[P01]: https://github.com/TauCetiStation/TauCetiClassic/issues/11528
[P03]: https://github.com/TauCetiStation/TauCetiClassic/issues/8968
[W01]: https://wiki.taucetistation.org/Foreigners_Guide
[W02]: https://wiki.taucetistation.org/Clown
[W03]: https://wiki.taucetistation.org/Mime
[W04]: https://wiki.taucetistation.org/AI
[W05]: https://wiki.taucetistation.org/Cyborg
[W06]: https://wiki.taucetistation.org/Assistant
[W08]: https://wiki.taucetistation.org/Jobs
[W09]: https://wiki.taucetistation.org/Traitor
[W10]: https://wiki.taucetistation.org/Changeling
[W11]: https://wiki.taucetistation.org/Wizard
[W12]: https://wiki.taucetistation.org/Detective
[W13]: https://wiki.taucetistation.org/Security_Officer
[W14]: https://wiki.taucetistation.org/Head_of_Personnel
[W15]: https://wiki.taucetistation.org/Guide_to_Medicine
[W16]: https://wiki.taucetistation.org/Medical_Doctor
