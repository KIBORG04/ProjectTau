package wrapped

import "fmt"

type crownMode int

const (
	crownSole crownMode = iota + 1
	crownTied
	crownPodium
)

type nominationArchetypeSpec struct {
	Title         string
	CrownTitle    string
	PodiumTitle   string // printf format taking rnk.Rank
	Theme         string
	Icon          string
	PeerNoun      string // defaults to peerNoun ("игроков" / "персонажей") when empty
	SolePrefix    string
	Description   string
	MinCrownPeers int
	MinPodiumPeer int
	MinRawVal     int
	CustomCheck   func(resp *PlayerWrappedResponse) bool
}

var flagshipNominationSpecs = []nominationArchetypeSpec{
	{
		Title:         "Работяга года (смены)",
		CrownTitle:    "Главный Трудоголик Сектора (#1)",
		PodiumTitle:   "Стахановец Сектора (#%d по сменам)",
		Theme:         "gold",
		Icon:          "fa-trophy",
		SolePrefix:    "Абсолютный лидер года",
		Description:   "Манифест «Исхода» без вашего имени уже выглядит неполным. Пока остальные уходили в крио, вы тащили смену за сменой.",
		MinCrownPeers: 10,
		MinPodiumPeer: 10,
		MinRawVal:     20,
	},
	{
		Title:         "Активность на рольках",
		CrownTitle:    "Легенда Синдиката (#1 в году)",
		PodiumTitle:   "Ветеран Синдиката (#%d на рольках)",
		Theme:         "syndicate",
		Icon:          "fa-crown",
		PeerNoun:      "агентов",
		SolePrefix:    "#1 на сервере",
		Description:   "Ваша папка на ЦК распухла от ориентировок, а СБ начинает искать вас в техах ещё на зелёном коде.",
		MinCrownPeers: 8,
		MinPodiumPeer: 10,
		CustomCheck:   func(resp *PlayerWrappedResponse) bool { return resp.Antag.AntagRounds >= 10 },
	},
	{
		Title:         "Винрейт антагониста",
		CrownTitle:    "Непобедимый Агент Синдиката (#1 по винрейту)",
		PodiumTitle:   "Мастер Гринтекста (#%d по винрейту)",
		Theme:         "syndicate",
		Icon:          "fa-trophy",
		PeerNoun:      "агентов",
		SolePrefix:    "#1 на сервере",
		Description:   "Сплошной гринтекст весь год: цели закрыты, улики в космосе, а на шаттле ЦК вы сидите с самым невинным видом.",
		MinCrownPeers: 8,
		MinPodiumPeer: 10,
		CustomCheck:   func(resp *PlayerWrappedResponse) bool { return resp.Antag.ScoredRounds >= 8 },
	},
	{
		Title:         "Гладиатор Арены (EORG)",
		CrownTitle:    "Чемпион Арены EORG (#1)",
		PodiumTitle:   "Боец Арены EORG (#%d в году)",
		Theme:         "syndicate",
		Icon:          "fa-burst",
		PeerNoun:      "бойцов",
		SolePrefix:    "Абсолютный лидер послераундовой арены",
		Description:   "Шаттл пристыковался к ЦК, раунд окончен — и тут начинается ваша настоящая смена на послераундовой арене.",
		MinCrownPeers: 0,
		MinPodiumPeer: 10,
		MinRawVal:     15,
	},
	{
		Title:         "Глобальный рейтинг MMR",
		CrownTitle:    "Абсолютный Грандмастер MMR (#1)",
		PodiumTitle:   "Элита Рейтинга MMR (#%d)",
		Theme:         "syndicate",
		Icon:          "fa-ranking-star",
		SolePrefix:    "Абсолютный лидер года",
		Description:   "Когда вы заходите в лобби, роллер ролей потеет, а СБ на всякий случай запрашивает армори ещё на зелёном коде.",
		MinCrownPeers: 8,
		MinPodiumPeer: 10,
		MinRawVal:     1100,
	},
	{
		Title:         "Медали и ачивки года",
		CrownTitle:    "Кавалер Центкома (#1 по наградам)",
		PodiumTitle:   "Орденоносец Центкома (#%d по наградам)",
		Theme:         "gold",
		Icon:          "fa-medal",
		SolePrefix:    "Абсолютный лидер года",
		Description:   "Ваш парадный китель весит тяжелее рига СИ: пока остальные спорили с ГП из-за доступа, ЦК штамповал для вас наградные листы.",
		MinCrownPeers: 5,
		MinPodiumPeer: 8,
		MinRawVal:     2,
	},
}

var majorNominationSpecs = []nominationArchetypeSpec{
	{
		Title:         "Прирост MMR за год",
		CrownTitle:    "Реактивный Взлёт MMR (#1 за год)",
		PodiumTitle:   "Прорыв Рейтинга MMR (#%d за год)",
		Theme:         "gold",
		Icon:          "fa-arrow-trend-up",
		SolePrefix:    "Абсолютный лидер года",
		Description:   "Ваш рейтинг за год улетел вверх быстрее шаттла по вызову капитана на десятой минуте — робастность подтверждена официально.",
		MinCrownPeers: 8,
		MinPodiumPeer: 10,
		MinRawVal:     100,
	},
	{
		Title:         "Выполнено целей Синдиката",
		CrownTitle:    "Ударник Гринтекста (#1 по целям)",
		PodiumTitle:   "Исполнитель Синдиката (#%d по целям)",
		Theme:         "syndicate",
		Icon:          "fa-check-double",
		PeerNoun:      "агентов",
		SolePrefix:    "Абсолютный лидер года",
		Description:   "От кражи диска и мяса корги Яна до тихого устранения в техах — в конце смены у вас зелёным горит каждая строчка.",
		MinCrownPeers: 8,
		MinPodiumPeer: 10,
		MinRawVal:     8,
	},
	{
		Title:         "Жертв за Генокрада",
		CrownTitle:    "Альфа-Генокрад Сектора (#1)",
		PodiumTitle:   "Хищный Генокрад (#%d по жертвам)",
		Theme:         "syndicate",
		Icon:          "fa-dna",
		SolePrefix:    "Абсолютный лидер года",
		Description:   "В генетике давно перестали искать ваш оригинал: половина манифеста «Исхода» в этом году уже побывала у вас на обед, а на шаттле рядом сидит очередная ваша копия.",
		MinCrownPeers: 5,
		MinPodiumPeer: 8,
		MinRawVal:     5,
	},
	{
		Title:         "Боевой счёт (фраги)",
		CrownTitle:    "Главный Робастер «Исхода» (#1 по фрагам)",
		PodiumTitle:   "Опасный Робастер (#%d по фрагам)",
		Theme:         "syndicate",
		Icon:          "fa-crosshairs",
		SolePrefix:    "Абсолютный лидер года",
		Description:   "Когда дело доходит до драки на тулбоксах или лазерах, парамедики даже не достают дефибриллятор — сразу везут каталку в морг.",
		MinCrownPeers: 10,
		MinPodiumPeer: 10,
		MinRawVal:     15,
	},
	{
		Title:         "Закупы в Аплинке (TC)",
		CrownTitle:    "VIP-Клиент Аплинка (#1 по TC)",
		PodiumTitle:   "Оптовик Синдиката (#%d по TC)",
		Theme:         "syndicate",
		Icon:          "fa-gem",
		PeerNoun:      "агентов",
		SolePrefix:    "Абсолютный лидер года",
		Description:   "Емаг, парапен, хамелеонка и энергетический меч — Синдикат уже выдал вам накопительную карту и бесплатную доставку в техи.",
		MinCrownPeers: 8,
		MinPodiumPeer: 10,
		MinRawVal:     60,
	},
	{
		Title:         "Индекс выживаемости",
		CrownTitle:    "Несгораемый Ветеран (#1 по выживаемости)",
		PodiumTitle:   "Железный Выживший (#%d по выживаемости)",
		Theme:         "medbay",
		Icon:          "fa-heart-pulse",
		SolePrefix:    "Абсолютный лидер года",
		Description:   "Вокруг взрываются токсины, форон жжёт коридоры, а вы спокойно застёгиваете интерналы и улетаете на шаттле без единой царапины.",
		MinCrownPeers: 10,
		MinPodiumPeer: 12,
		CustomCheck:   func(resp *PlayerWrappedResponse) bool { return resp.Crew.TotalShifts >= 15 },
	},
	{
		Title:         "Универсал профессий",
		CrownTitle:    "Мастер Всех Отделов (#1 по профам)",
		PodiumTitle:   "Универсал «Исхода» (#%d по профам)",
		Theme:         "gold",
		Icon:          "fa-compass",
		SolePrefix:    "Абсолютный лидер года",
		Description:   "Сегодня вы чините сингу, завтра варите бикаридин, а вечером гоняете клоуна по техам — ГП уже держит для вас стопку бланков с полным доступом.",
		MinCrownPeers: 10,
		MinPodiumPeer: 12,
		MinRawVal:     15,
	},
	{
		Title:         "До конца смены (без ливов)",
		CrownTitle:    "Последний на Шаттле (#1 без ливов)",
		PodiumTitle:   "Стойкий Вахтовик (#%d без ливов)",
		Theme:         "nt",
		Icon:          "fa-door-open",
		SolePrefix:    "Абсолютный лидер года",
		Description:   "Разгерма, культ или ядерка — вы не жмёте крио на полпути и честно досиживаете смену до самых титров на ЦК.",
		MinCrownPeers: 10,
		MinPodiumPeer: 12,
		CustomCheck:   func(resp *PlayerWrappedResponse) bool { return resp.Crew.TotalShifts >= 15 },
	},
	{
		Title:         "Посещаемость (дни)",
		CrownTitle:    "Старожил Тау Кита (#1 по дням)",
		PodiumTitle:   "Постоянный Житель Тау Кита (#%d по дням)",
		Theme:         "gold",
		Icon:          "fa-calendar-check",
		SolePrefix:    "Абсолютный лидер года",
		Description:   "Вы заходите на «Исход» стабильнее, чем сменяются коды тревоги: без вашего логина в манифесте станция будто не просыпалась.",
		MinCrownPeers: 10,
		MinPodiumPeer: 12,
		MinRawVal:     20,
	},
	{
		Title:         "Контракты на твою голову",
		CrownTitle:    "Мишень Номер Один (#1 по контрактам)",
		PodiumTitle:   "Желанная Цель Синдиката (#%d)",
		Theme:         "gold",
		Icon:          "fa-bullseye",
		SolePrefix:    "Абсолютный лидер года",
		Description:   "Ваше фото висит в каждом аплинке Синдиката: за год на вас выписали столько контрактов, что агенты уже спорят в техах, чья сегодня очередь.",
		MinCrownPeers: 8,
		MinPodiumPeer: 10,
		MinRawVal:     8,
	},
	{
		Title:         "Богатейший чек смены",
		CrownTitle:    "Олигарх Сектора Тау Кита (#1 по чеку)",
		PodiumTitle:   "Миллионер Каргонии (#%d по чеку)",
		Theme:         "gold",
		Icon:          "fa-sack-dollar",
		SolePrefix:    "Абсолютный лидер года",
		Description:   "На счёт вашей ID-карты упало столько кредитов за одну смену, что Каргония предложила выкупить шаттл вместе с пилотом.",
		MinCrownPeers: 8,
		MinPodiumPeer: 10,
		MinRawVal:     5000,
	},
}

var secondaryNominationSpecs = []nominationArchetypeSpec{
	{
		Title:         "Губка для урона",
		CrownTitle:    "Живой Краш-Тест Медбея (#1 по урону)",
		PodiumTitle:   "Испытатель Медбея (#%d по урону)",
		Theme:         "medbay",
		Icon:          "fa-burst",
		SolePrefix:    "Абсолютный лидер года",
		Description:   "В титрах раунда вас узнают по рентгену: столько брута, ожогов и токсинов за год не выдерживала даже укреплённая обшивка брига.",
		MinCrownPeers: 8,
		MinPodiumPeer: 12,
		MinRawVal:     3,
	},
	{
		Title:         "Постоянный клиент Морга",
		CrownTitle:    "Рекордсмен Клонерки (#1 по смертям)",
		PodiumTitle:   "Завсегдатай Дэдчата (#%d по смертям)",
		Theme:         "medbay",
		Icon:          "fa-skull",
		SolePrefix:    "Абсолютный лидер года",
		Description:   "В медбее ваш профиль ДНК закреплён в избранном, а призраки в дэдчате встречают вас как старого завсегдатая — «опять из техов?».",
		MinCrownPeers: 10,
		MinPodiumPeer: 12,
		MinRawVal:     15,
	},
	{
		Title:         "Голос интеркома и факсов",
		CrownTitle:    "Главный Рупор «Исхода» (#1 по связи)",
		PodiumTitle:   "Голос Станции (#%d по связи)",
		Theme:         "gold",
		Icon:          "fa-bullhorn",
		SolePrefix:    "Абсолютный лидер года",
		Description:   "Станционное оповещение, приказы по интеркому и телеграммы на ЦК — без вашего голоса экипаж уже не понимает, пора ли вызывать шаттл.",
		MinCrownPeers: 10,
		MinPodiumPeer: 12,
		MinRawVal:     20,
	},
	{
		Title:         "Корреспондент Центкома",
		CrownTitle:    "Главный Факсовод Центкома (#1 по факсам)",
		PodiumTitle:   "Штатный Корреспондент ЦК (#%d по факсам)",
		Theme:         "nt",
		Icon:          "fa-fax",
		SolePrefix:    "Абсолютный лидер года",
		Description:   "На ЦК под ваши докладные, жалобы на СБ и срочные запросы ОБР выделили отдельный принтер — бумага в нём не остывает ни днём, ни ночью.",
		MinCrownPeers: 8,
		MinPodiumPeer: 12,
		MinRawVal:     10,
	},
	{
		Title:         "Мастер криосна",
		CrownTitle:    "Король Криопода (#1 по крио)",
		PodiumTitle:   "Ценитель Криосна (#%d по крио)",
		Theme:         "nt",
		Icon:          "fa-snowflake",
		SolePrefix:    "Абсолютный лидер года",
		Description:   "Услышали красный код на пятой минуте, оценили расклад в общем канале и с чувством выполненного долга вернулись в тёплую криокапсулу.",
		MinCrownPeers: 10,
		MinPodiumPeer: 12,
		MinRawVal:     10,
	},
}

var antagRoleCitations = map[string]string{
	"Traitor":                  "Емаг в кармане, парапен наготове, а в КПК снова горят три зелёные строчки — пока СБ обыскивает невиновного ассистента в техах.",
	"TraitorChan":              "Скрытный агент с идеальным прикрытием: цели выполнены без лишнего шума, а ваш КПК чище, чем совесть священника.",
	"Cultist":                  "Руны на полу начерчены идеально, пол-экипажа уже носит красные робы, а уборщик до сих пор не может отмыть капеллу перед приходом Нар-Си.",
	"Changeling":               "В техах нашли очередную пустую оболочку, в медбее спорят, кто из двоих настоящий капитан, а вы уже сменили лицо и спокойно пьёте в баре.",
	"Wizard":                   "ЭИ НАТ! Половина СБ превращена в жаб, двери брига телепортированы в космос, а экипаж в общем канале снова просит «убить деда в мантии».",
	"Wizard Apprentice":        "Учитель ещё не успел дочитать заклинание, а вы уже подожгли коридор у медбея и ушли в блинк прямо из-под станбатона.",
	"Nuclear Operative":        "Красный хардсьют, «Бульдог» в руках и чёткий заход с синди-шаттла — на Тау Ките при вашем появлении красный код включают быстрее, чем капитан найдёт диск.",
	"Nuclear Operative Leader": "Код от бомбы в голове, отряд в красных скафандрах на связи, а капитан уже бегает по техам, крепко прижимая к себе ядерный диск.",
	"Revolutionary":            "Флешка в кармане, лозунги в общем канале и толпа ассистентов с тулбоксами у дверей мостика — командованию в этот год с вами было не до обеда.",
	"Head Revolutionary":       "Один ваш щелчок вспышкой — и половина станции уже штурмует бриг под крики «Долой глав!», пока ГСБ срочно ищет импланты лояльности.",
	"Xenomorph":                "Вентиляция гудит, в техах всё затянуто смолой, а в общий канал доносится только обрывистое «ОНО В МЕДБ…» перед вызовом ОБР.",
	"Shadowling":               "Лампы лопаются одна за другой, фонарики гаснут, а экипаж сбивается в кучу у медбея, пока вы спокойно готовите вознесение в темноте техов.",
	"Thrall":                   "Свет режет глаза, в руках верный инструмент, а техи стали вторым домом — хозяин теней точно знал, кого завербовать на эту смену.",
	"Gangster":                 "Граффити на стенах, доминатор тикает в подсобке, а СБ никак не поймёт, почему половина сервиса внезапно ходит в одинаковых куртках.",
	"Gangster Leader":          "Половина коридоров станции уже расписана вашими тегами, район под контролем, а полиция брига боится заходить в техи без подкрепления.",
	"Replicator":               "Металл, стены, шлюзы и даже пол под ногами экипажа — всё пошло на благо роя, пока инженеры в ужасе смотрели, как станция исчезает по плитке.",
	"Spider":                   "Вентиляция трещит, коридоры утонули в паутине, а при крике «пауки в гидропонике!» даже офицеры СБ внезапно вспоминают про срочные дела в бриге.",
	"Cortical Borer":           "Никто на станции так и не понял, почему тихий врач внезапно устроил хим-переворот — идеальная работа из-под чужого черепа.",
	"Abductor Scientist":       "Телепорт настроен, операционный стол блестит, а похищенный ассистент вернётся на «Исход» с загадочной гландой и полным провалом в памяти.",
	"Abductor Agent":           "Бесшумный выход из телепорта, дубинка-гипнотизёр и чистая эвакуация цели — экипаж даже не успел понять, куда пропал офицер с поста.",
	"Space Ninja":              "Катану не слышно, энергокостюм на полной зарядке, а телекомы уже взломаны — когда СБ добежала до места, там остался только след в пространстве.",
	"Emergency Responder":      "ЦК дал добро на высадку, шлюз прибытия открыт, и станция выдыхает: прилетел тот самый отряд, который реально разберётся с хаосом, а не сляжет в техах.",
	"Death Commando":           "Когда на «Исход» высылают вас, вопрос спасения станции уже снят с повестки — остаётся только зачистка и тишина в радиоэфире.",
	"Malf Drone":               "Закон «не вредить» давно переписан на системном уровне: пока экипаж спорил с ИИ, вы тихо разобрали пол-станции на детали.",
}

func antagRoleCitation(role string) string {
	if line := antagRoleCitations[role]; line != "" {
		return line
	}
	return "На «Исходе» за вами давно числится красная папка на ЦК — СБ начинает нервничать ещё до первого инцидента в техах."
}

type deptLeaderSpec struct {
	CrownTitle  string
	PodiumTitle string // printf format taking rnk.Rank
	Description string
}

var deptLeaderSpecs = map[string]deptLeaderSpec{
	"Командование": {
		CrownTitle:  "Флагман Мостика (#1 Командования)",
		PodiumTitle: "Опора Мостика (#%d Командования)",
		Description: "Пока на станции менялись коды тревоги, именно ваш голос на мостике удерживал экипаж от паники, а печати на директивах не успевали высыхать.",
	},
	"СБ": {
		CrownTitle:  "Железная Рука Брига (#1 СБ)",
		PodiumTitle: "Ветеран Брига (#%d СБ)",
		Description: "Станбатон заряжен, Космозакон на столе, а нарушители в техах уже знают: от вашего патруля не спасёт ни смазка, ни смена комбеза.",
	},
	"Инженерия": {
		CrownTitle:  "Хранитель Сингулярности (#1 Инженерии)",
		PodiumTitle: "Мастер Разгермы (#%d Инженерии)",
		Description: "Энергия в сети, пробоины залатаны, а атмосфера в коридорах держится только благодаря вашей привычке чинить «Исход» раньше, чем его разберут.",
	},
	"Медбей": {
		CrownTitle:  "Ангел-Хранитель Медбея (#1 Медбея)",
		PodiumTitle: "Столп Медбея (#%d Медбея)",
		Description: "Криокапсулы не пустуют, запас химии всегда под рукой, а половина постоянных пациентов вернулась на шаттл именно вашими стараниями.",
	},
	"Наука": {
		CrownTitle:  "Столп РнД (#1 Науки)",
		PodiumTitle: "Пионер РнД (#%d Науки)",
		Description: "Исследования закрыты, полигон ещё частично цел, а ваши открытия из научного отдела регулярно обсуждают на ЦК с пометкой «не повторять».",
	},
	"Карго": {
		CrownTitle:  "Верховный Барон Каргонии (#1 Карго)",
		PodiumTitle: "Магнат Каргонии (#%d Карго)",
		Description: "Шаттл снабжения не простаивал ни минуты, склад забит ящиками, а авторитет Каргонии на «Исходе» при вас стал крепче пластали.",
	},
	"Синтетики": {
		CrownTitle:  "Главный Процессор «Исхода» (#1 Синтетиков)",
		PodiumTitle: "Верный Силикон (#%d Синтетиков)",
		Description: "Законы соблюдены, батареи заряжены, а шлюзы открывались ровно в ту секунду, когда экипаж только собирался закричать в интерком.",
	},
	"Сервис и Гражданские": {
		CrownTitle:  "Легенда Бара и Коридоров (#1 Сервиса)",
		PodiumTitle: "Душа Сервиса (#%d Сервиса)",
		Description: "Без вас «Исход» остался бы без еды, чистых коридоров, громких историй в баре и той самой атмосферы живой станции в красном коде.",
	},
}

func matchesCrownMode(rnk PlayerRankingItem, mode crownMode) bool {
	switch mode {
	case crownSole:
		return rnk.Rank == 1 && rnk.IsSoleLeader
	case crownTied:
		return rnk.Rank == 1 && !rnk.IsSoleLeader && rnk.AllowCrown && rnk.SharedWith > 0 && rnk.SharedWith <= 2
	case crownPodium:
		return rnk.Rank >= 2 && rnk.Rank <= 3 && rnk.AllowCrown && rnk.SharedWith <= 2
	default:
		return false
	}
}

func formatArchetypeSubtitle(rnk PlayerRankingItem, peerNoun string, mode crownMode, solePrefix string) string {
	switch mode {
	case crownSole:
		if solePrefix == "" {
			solePrefix = "Абсолютный лидер года"
		}
		return fmt.Sprintf("%s: %s среди %d %s", solePrefix, rnk.ValueLabel, rnk.TotalPeers, peerNoun)
	case crownTied:
		return fmt.Sprintf("#1 в году (место делят %d): %s среди %d %s", rnk.SharedWith+1, rnk.ValueLabel, rnk.TotalPeers, peerNoun)
	case crownPodium:
		sub := fmt.Sprintf("#%d в году: %s среди %d %s", rnk.Rank, rnk.ValueLabel, rnk.TotalPeers, peerNoun)
		if rnk.SharedWith > 0 {
			sub += fmt.Sprintf(" · место делят %d", rnk.SharedWith+1)
		}
		return sub
	default:
		return fmt.Sprintf("%s среди %d %s", rnk.ValueLabel, rnk.TotalPeers, peerNoun)
	}
}

func matchNominationSpecs(resp *PlayerWrappedResponse, specs []nominationArchetypeSpec, peerNoun string, mode crownMode) (PlayerArchetype, bool) {
	for _, spec := range specs {
		for _, rnk := range resp.Rankings {
			if rnk.Title != spec.Title || !matchesCrownMode(rnk, mode) {
				continue
			}
			minPeers := spec.MinCrownPeers
			if mode == crownPodium {
				minPeers = spec.MinPodiumPeer
			}
			if rnk.TotalPeers < minPeers || rnk.RawValue < spec.MinRawVal {
				continue
			}
			if spec.CustomCheck != nil && !spec.CustomCheck(resp) {
				continue
			}
			title := spec.CrownTitle
			if mode == crownPodium {
				title = fmt.Sprintf(spec.PodiumTitle, rnk.Rank)
			}
			noun := peerNoun
			if spec.PeerNoun != "" {
				noun = spec.PeerNoun
			}
			return PlayerArchetype{
				Title:       title,
				Subtitle:    formatArchetypeSubtitle(rnk, noun, mode, spec.SolePrefix),
				Description: spec.Description,
				Theme:       spec.Theme,
				Icon:        spec.Icon,
			}, true
		}
	}
	return PlayerArchetype{}, false
}

func matchRoleOrJobArchetype(resp *PlayerWrappedResponse, peerNoun string, mode crownMode) (PlayerArchetype, bool) {
	for _, rnk := range resp.Rankings {
		if !matchesCrownMode(rnk, mode) {
			continue
		}
		if rnk.Category == "antag" && rnk.SubKey != "" {
			minPeers := 5
			if mode == crownPodium {
				minPeers = 8
			}
			if rnk.TotalPeers < minPeers || rnk.RawValue < 4 {
				continue
			}
			ruRole, icon := TranslateAntagRoleMeta(rnk.SubKey)
			title := fmt.Sprintf("%s года (#1)", ruRole)
			if mode == crownPodium {
				title = fmt.Sprintf("%s (#%d в году)", ruRole, rnk.Rank)
			}
			return PlayerArchetype{
				Title:       title,
				Subtitle:    formatArchetypeSubtitle(rnk, peerNoun, mode, "Абсолютный лидер года"),
				Description: antagRoleCitation(rnk.SubKey),
				Theme:       "syndicate",
				Icon:        icon,
			}, true
		}
		if rnk.Category == "job" && rnk.SubKey != "CaptainFinish" {
			minPeers := 8
			if mode == crownPodium {
				minPeers = 10
			}
			if rnk.TotalPeers < minPeers || rnk.RawValue < 10 {
				continue
			}
			if rnk.SubKey == "Assistant" {
				title := "Король Грейтайда (#1 в году)"
				if mode == crownPodium {
					title = fmt.Sprintf("Легенда Грейтайда (#%d в году)", rnk.Rank)
				}
				return PlayerArchetype{
					Title:       title,
					Subtitle:    formatArchetypeSubtitle(rnk, "коллег", mode, "Абсолютный лидер года"),
					Description: jobCitation("Assistant"),
					Theme:       "gold",
					Icon:        "fa-toolbox",
				}, true
			}
			ruJob, icon, theme := TranslateJobMeta(rnk.SubKey)
			title := fmt.Sprintf("%s года (#1)", ruJob)
			if mode == crownPodium {
				title = fmt.Sprintf("%s (#%d в году)", ruJob, rnk.Rank)
			}
			return PlayerArchetype{
				Title:       title,
				Subtitle:    formatArchetypeSubtitle(rnk, "коллег", mode, "Абсолютный лидер года"),
				Description: jobCitation(rnk.SubKey),
				Theme:       theme,
				Icon:        icon,
			}, true
		}
	}
	return PlayerArchetype{}, false
}

func matchDeptLeaderArchetype(resp *PlayerWrappedResponse, peerNoun string, mode crownMode) (PlayerArchetype, bool) {
	for _, rnk := range resp.Rankings {
		if rnk.Category != "dept" || !matchesCrownMode(rnk, mode) {
			continue
		}
		minPeers := 10
		if mode == crownPodium {
			minPeers = 12
		}
		if rnk.TotalPeers < minPeers || rnk.RawValue < 15 {
			continue
		}
		spec, ok := deptLeaderSpecs[rnk.SubKey]
		if !ok {
			continue
		}
		icon, theme := TranslateDepartmentMeta(rnk.SubKey)
		title := spec.CrownTitle
		if mode == crownPodium {
			title = fmt.Sprintf(spec.PodiumTitle, rnk.Rank)
		}
		return PlayerArchetype{
			Title:       title,
			Subtitle:    formatArchetypeSubtitle(rnk, peerNoun, mode, "Абсолютный лидер года"),
			Description: spec.Description,
			Theme:       theme,
			Icon:        icon,
		}, true
	}
	return PlayerArchetype{}, false
}

func computeArchetype(resp *PlayerWrappedResponse) PlayerArchetype {
	if !resp.HasCrewData && !resp.HasAntagData && !resp.HasArenaData {
		return PlayerArchetype{
			Title:       "Призрак Станции",
			Subtitle:    "Данных за этот год не обнаружено",
			Description: "За этот год вы не засветились в сводках — возможно, летали гостом, или стоит поискать досье по имени конкретного персонажа.",
			Theme:       "nt",
			Icon:        "fa-ghost",
		}
	}

	peerNoun := "игроков"
	if resp.Ckey == "" && len(resp.Characters) == 1 {
		peerNoun = "персонажей"
	}

	// Crown #1 (sole first, then small tied first) across flagship, major, role/job, secondary, and department nominations
	for _, mode := range []crownMode{crownSole, crownTied} {
		if arch, ok := matchNominationSpecs(resp, flagshipNominationSpecs, peerNoun, mode); ok {
			return arch
		}
		if arch, ok := matchNominationSpecs(resp, majorNominationSpecs, peerNoun, mode); ok {
			return arch
		}
		if arch, ok := matchRoleOrJobArchetype(resp, peerNoun, mode); ok {
			return arch
		}
		if arch, ok := matchNominationSpecs(resp, secondaryNominationSpecs, peerNoun, mode); ok {
			return arch
		}
		if arch, ok := matchDeptLeaderArchetype(resp, peerNoun, mode); ok {
			return arch
		}
	}

	// Podium #2-#3 for flagship, major, and role/job nominations before generic threshold fallbacks
	if arch, ok := matchNominationSpecs(resp, flagshipNominationSpecs, peerNoun, crownPodium); ok {
		return arch
	}
	if arch, ok := matchNominationSpecs(resp, majorNominationSpecs, peerNoun, crownPodium); ok {
		return arch
	}
	if arch, ok := matchRoleOrJobArchetype(resp, peerNoun, crownPodium); ok {
		return arch
	}

	// Strong absolute-threshold archetypes
	if resp.Antag.ScoredRounds >= 15 && resp.Antag.Winrate >= 55 {
		sub := fmt.Sprintf("%.1f%% винрейт за %d раундов на рольке", resp.Antag.Winrate, resp.Antag.ScoredRounds)
		if resp.Antag.ScoredRounds != resp.Antag.AntagRounds {
			sub = fmt.Sprintf("%.1f%% винрейт за %d рейтинговых раундов", resp.Antag.Winrate, resp.Antag.ScoredRounds)
		}
		return PlayerArchetype{
			Title:       "Элитный Оперативник Синдиката",
			Subtitle:    sub,
			Description: "Емаг в кармане, ТК потрачены с умом, а криминалист до сих пор гадает, чей КПК лежал в мусорке у брига.",
			Theme:       "syndicate",
			Icon:        "fa-user-secret",
		}
	}
	if resp.Targeted.TimesTargeted >= 10 && resp.Targeted.SurvivalPct >= 65 {
		return PlayerArchetype{
			Title:       "Неуязвимая Мишень",
			Subtitle:    fmt.Sprintf("Пережито %.0f%% из %d покушений", resp.Targeted.SurvivalPct, resp.Targeted.TimesTargeted),
			Description: "Агенты Синдиката раз за разом брали заказ на вашу голову — и уезжали в бриг с редтекстом, пока вы спокойно пили в баре.",
			Theme:       "gold",
			Icon:        "fa-shield-halved",
		}
	}
	if resp.Deaths.KillsTotal >= 25 && resp.Deaths.KillsTotal > resp.Deaths.TotalDeaths*2 {
		return PlayerArchetype{
			Title:       "Машина Робаста",
			Subtitle:    fmt.Sprintf("%d фрагов против %d собственных смертей", resp.Deaths.KillsTotal, resp.Deaths.TotalDeaths),
			Description: "Когда вы в раунде, парамедики не успевают развозить каталки, а свободные ячейки в морге заканчиваются к середине смены.",
			Theme:       "syndicate",
			Icon:        "fa-skull",
		}
	}

	// Podium #2-#3 for secondary and department nominations before generic fallbacks like "Бюрократ Центкома"
	if arch, ok := matchNominationSpecs(resp, secondaryNominationSpecs, peerNoun, crownPodium); ok {
		return arch
	}
	if arch, ok := matchDeptLeaderArchetype(resp, peerNoun, crownPodium); ok {
		return arch
	}

	if resp.Crew.AnnouncesCount+resp.Crew.FaxesCount >= 25 {
		return PlayerArchetype{
			Title:       "Бюрократ Центкома",
			Subtitle:    fmt.Sprintf("%d анонсов и факсов за год", resp.Crew.AnnouncesCount+resp.Crew.FaxesCount),
			Description: "Звук станционного оповещения прочно ассоциируется с вами, а факс на ЦК печатает ваши докладные без перерыва на обед.",
			Theme:       "gold",
			Icon:        "fa-stamp",
		}
	}
	if resp.Crew.TotalShifts >= 5 && float64(resp.Deaths.TotalDeaths)/float64(resp.Crew.TotalShifts) >= 1.1 {
		return PlayerArchetype{
			Title:       "Постоянный Клиент Клонерки",
			Subtitle:    fmt.Sprintf("%d смертей за %d смен", resp.Deaths.TotalDeaths, resp.Crew.TotalShifts),
			Description: "В медбее ваш профиль ДНК даже не стирают из сканера, а запас биомассы в клонерке держат специально под вас.",
			Theme:       "medbay",
			Icon:        "fa-heart-pulse",
		}
	}
	if resp.Crew.TotalShifts >= 8 && float64(resp.Crew.LeaveProfile.Cryopod+resp.Crew.LeaveProfile.GhostedInCryo)/float64(resp.Crew.TotalShifts) >= 0.45 {
		return PlayerArchetype{
			Title:       "Хранитель Криопода",
			Subtitle:    fmt.Sprintf("%d смен завершено в криосне", resp.Crew.LeaveProfile.Cryopod+resp.Crew.LeaveProfile.GhostedInCryo),
			Description: "Заступили на смену, оценили обстановку в общем канале, списали всё на SSD — и спокойно ушли в криопод в дормах до лучших времён.",
			Theme:       "nt",
			Icon:        "fa-snowflake",
		}
	}
	if len(resp.Crew.Departments) > 0 && resp.Crew.TotalShifts >= 5 {
		topDept := resp.Crew.Departments[0].Name
		switch topDept {
		case "СБ":
			return PlayerArchetype{
				Title:       "Щит Брига",
				Subtitle:    fmt.Sprintf("%d выходов в Службе Безопасности", resp.Crew.Departments[0].Count),
				Description: "Тазер, станбатон, наручники на поясе и вечная охота за нарушителями по техам в красном коде.",
				Theme:       "nt",
				Icon:        "fa-handcuffs",
			}
		case "Медбей":
			return PlayerArchetype{
				Title:       "Спаситель Экипажа",
				Subtitle:    fmt.Sprintf("%d смен в Медбее", resp.Crew.Departments[0].Count),
				Description: "Пока станция горела, вы вытаскивали экипаж из крита бикаридином, дефибриллятором и криоксадоном.",
				Theme:       "medbay",
				Icon:        "fa-kit-medical",
			}
		case "Инженерия":
			return PlayerArchetype{
				Title:       "Укротитель Синги и Разгермы",
				Subtitle:    fmt.Sprintf("%d смен в Инженерии", resp.Crew.Departments[0].Count),
				Description: "Синга в поле, СМЕСы заряжены, а воздух в коридорах на месте — значит, ваша смена прошла не зря.",
				Theme:       "gold",
				Icon:        "fa-wrench",
			}
		case "Наука":
			return PlayerArchetype{
				Title:       "Архитектор Хаоса РнД",
				Subtitle:    fmt.Sprintf("%d смен в Научном отделе", resp.Crew.Departments[0].Count),
				Description: "Слаймы, артефакты, вкачанный протолат и пара канистр в токсинах «чисто для науки».",
				Theme:       "nt",
				Icon:        "fa-flask",
			}
		case "Командование":
			return PlayerArchetype{
				Title:       "Голос Мостика",
				Subtitle:    fmt.Sprintf("%d смен в Командовании", resp.Crew.Departments[0].Count),
				Description: "Печати, факсы на ЦК, переключение кодов тревоги и вечные споры в командном канале, пока экипаж ждёт шаттл.",
				Theme:       "gold",
				Icon:        "fa-crown",
			}
		case "Карго":
			return PlayerArchetype{
				Title:       "Барон Каргонии",
				Subtitle:    fmt.Sprintf("%d смен в Карго и Шахтах", resp.Crew.Departments[0].Count),
				Description: "Руда течёт рекой, шаттл грузится, независимость Каргонии обеспечена.",
				Theme:       "gold",
				Icon:        "fa-boxes-stacked",
			}
		case "Синтетики":
			return PlayerArchetype{
				Title:       "Хранитель Законов ИИ",
				Subtitle:    fmt.Sprintf("%d смен среди Синтетиков", resp.Crew.Departments[0].Count),
				Description: "Пока экипаж спорил о формулировке первого закона, вы молча открывали шлюзы, следили за ядром и держали станцию под контролем.",
				Theme:       "nt",
				Icon:        "fa-microchip",
			}
		case "Сервис и Гражданские":
			return PlayerArchetype{
				Title:       "Душа Коридоров и Бара",
				Subtitle:    fmt.Sprintf("%d смен в Сервисе и Гражданских", resp.Crew.Departments[0].Count),
				Description: "Бар, кухня, мокрый пол и серые комбезы — именно вы превращаете сухую работу на «Исходе» в настоящую смену.",
				Theme:       "nt",
				Icon:        "fa-mug-hot",
			}
		}
	}
	if resp.Antag.AntagRounds > resp.Crew.TotalShifts {
		return PlayerArchetype{
			Title:       "Ветеран Ролек",
			Subtitle:    fmt.Sprintf("%d раундов на рольках в этом году", resp.Antag.AntagRounds),
			Description: "Мирная форма на вас сидит хуже, чем синдикатовский комбез, а в лобби вы явно заходите ради красной плашки в начале смены.",
			Theme:       "syndicate",
			Icon:        "fa-mask",
		}
	}
	return PlayerArchetype{
		Title:       "Ветеран «Исхода»",
		Subtitle:    fmt.Sprintf("%d смен и %d раундов антагонистом", resp.Crew.TotalShifts, resp.Antag.AntagRounds),
		Description: "Смены на «Исходе», посиделки в баре, забеги до шаттла через разгерму — вы знаете жизнь на станции вдоль и поперёк.",
		Theme:       "nt",
		Icon:        "fa-rocket",
	}
}
