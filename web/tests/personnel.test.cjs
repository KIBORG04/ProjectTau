const {test} = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const api = {};
vm.runInNewContext(fs.readFileSync(path.join(__dirname, "../static/scripts/personnel.js"), "utf8"), api);
const draw = data => decodeURIComponent(api.personnelPortrait("test", data));
const crew = name => ({crew: {top_jobs: [{name}], total_shifts: 10}});
const antag = name => ({antag: {top_roles: [{name}], antag_rounds: 20}});

test("crew and antagonist costumes render independently of the account seed", () => {
    const jobs = ["Detective", "Clown", "Mime", "Chef", "Bartender", "Captain", "Blueshield Officer",
        "Security Officer", "Station Engineer", "Shaft Miner", "Medical Doctor", "Chemist", "Scientist",
        "Cyborg", "Botanist", "Xenobiologist", "Janitor", "Chaplain", "Cargo Technician", "Assistant"];
    const roles = ["Wizard", "Cultist", "Xenomorph", "Changeling", "Vampire", "Traitor", "Shadowling",
        "Cortical Borer", "Spider", "Abductor Agent", "Space Ninja", "Gangster", "Revolutionary",
        "Nuclear Operative", "Vox Raider"];
    const variants = [...jobs.map(crew), ...roles.map(antag)].map(draw);
    assert.equal(new Set(variants).size, variants.length);
    for (const svg of variants) {
        assert.match(svg, /<svg .*<\/svg>$/s);
        assert.doesNotMatch(svg, /undefined|NaN/);
    }
});

test("one morgue rank earns a single detail, even at first place", () => {
    const data = crew("Detective");
    const base = draw(data);
    data.rankings = [{title: "Постоянный клиент Морга", rank: 1}];
    const notes = [];
    api.personnelPortrait("test", data, notes);
    assert.notEqual(draw(data), base);
    assert.equal(notes.length, 2);
    assert.match(notes[1], /Швы.*Морга/);
});

test("crew identity survives a rare antagonist win and decorations are capped", () => {
    const data = {crew: {top_jobs: [{name: "Blueshield Officer"}], total_shifts: 399},
        antag: {top_roles: [{name: "Vox Raider", rank: 1}], antag_rounds: 38},
        targeted: {medals: [{title: "NanoTrasen Exclusive award"}]},
        rankings: ["Боевой счёт (фраги)", "Роль: Vox Raider", "Постоянный клиент Морга",
            "Мастер криосна", "Контракты на твою голову"].map(title => ({title, rank: 1}))};
    const notes = [];
    api.personnelPortrait("test", data, notes);
    assert.equal(notes.length, 3);
    assert.match(notes[0], /Blueshield/);
    assert.match(notes[1], /Vox Raider/);
    assert.match(notes[2], /Пять засечек/);
});

test("names and achievement text cannot inject SVG markup", () => {
    const name = "<script>alert(1)</script>";
    assert.doesNotMatch(draw({...crew(name), ...antag(name), targeted: {achievements: [{title: name}]}}), /<script/);
    assert.equal(api.personnelPortrait("Foo.Bar"), api.personnelPortrait("foobar"));
});

test("the legend follows visible layers, including mutually exclusive shoulder items", () => {
    const notes = [];
    const data = {...crew("Detective"), rankings: [
        {title: "Мастер криосна", rank: 2},
        {title: "Богатейший чек смены", rank: 1},
        {title: "Посещаемость", rank: 3},
    ]};
    assert.equal(api.personnelPortrait("test", data, notes), api.personnelPortrait("test", data));
    assert.ok(notes.some(line => line.includes("Иней") && line.includes("#2")));
    assert.ok(!notes.some(line => line.includes("Купюры")));
    assert.ok(notes.some(line => line.includes("Монета Каргонии")));
    assert.ok(!notes.some(line => line.includes("Пропуск")));
});

test("every poster award has a distinct detail and podium trim follows placement", () => {
    const script = fs.readFileSync(path.join(__dirname, "../static/scripts/wrapped.js"), "utf8");
    const awards = script.split("const posterAwards = new Map([")[1].split("]);")[0];
    const titles = Array.from(awards.matchAll(/\["([^"]+)", \[/g), m => m[1]);
    assert.equal(titles.length, 22);
    const render = (title, rank) => draw({...crew("Assistant"), rankings: [{title, rank}]});
    const images = titles.map(title => render(title, 1));
    assert.equal(new Set([...images, draw(crew("Assistant"))]).size, titles.length + 1);
    assert.equal(new Set([1,2,3,4].map(rank => render("Прирост MMR за год", rank))).size, 4);
});

test("job and antagonist patches use the ranking title independently of costume", () => {
    const titles = ["Должность: Мим", "Должность: Клоун", "Должность: Врач", "Должность: Инженер",
        "Должность: Капитан", "Роль: Вампир", "Роль: Культист", "Роль: Маг"];
    const patches = titles.map(title => draw({...crew("Assistant"), rankings: [{title, rank: 1}]}));
    assert.equal(new Set(patches).size, titles.length);
});

test("antagonist props share one slot with podium insignia", () => {
    for (const [role, prop] of [["Cultist","Сердце"], ["Wizard","фамильяр"], ["Vampire","трубочкой"],
        ["Nuclear Operative","Диск"], ["Traitor","банановая"], ["Changeling","Кишки"]]) {
        const data = {...antag(role), rankings: [{title: "Активность на рольках", rank: 143}]};
        const notes = [];
        api.personnelPortrait("actor", data, notes);
        assert.equal(notes.length, 2);
        assert.ok(notes[1].includes(prop), role);
        data.rankings[0].rank = 1;
        const ranked = [];
        api.personnelPortrait("actor", data, ranked);
        assert.equal(ranked.length, 2);
        assert.match(ranked[1], /Маска агента/);
    }
});

test("civilian base follows the main persona, not the account-wide species", () => {
    const species = ["Human", "Tajaran", "Machine", "Unathi", "Pluvian", "Vox", "Diona", "Skrell"];
    const render = (name, race) => draw({crew: {...crew(name).crew, favorite_species: "Human",
        favorite_bio: {species: race}}});
    for (const job of ["Medical Doctor", "Clown", "Mime", "Scientist", "Detective", "Engineer", "Roboticist"]) {
        const images = species.map(race => render(job, race));
        assert.equal(new Set(images).size, species.length, job);
        assert.equal(images[0], draw(crew(job)));
        assert.equal(render(job, "<script>"), images[0]);
        assert.equal(render(job, "  IPC "), images[2]);
        assert.ok(images.every(svg => !/undefined|NaN/.test(svg)));
    }
    const data = {...crew("Chef"), ...antag("Cultist")};
    const base = draw(data);
    data.crew.favorite_bio = {species: "Tajaran"};
    assert.equal(draw(data), base);
    assert.equal(render("Cyborg", "Skrell"), render("Cyborg", "Human"));
});

test("weak morgue and cryo results do not replace the two best results", () => {
    const data = crew("Chef");
    data.rankings = ["Прирост MMR за год", "Корреспондент Центкома", "Постоянный клиент Морга",
        "Мастер криосна"].map((title,i) => ({title, rank: [5,8,400,500][i]}));
    const notes = [];
    const svg = api.personnelPortrait("demo", data, notes);
    assert.match(notes[1], /Факс.*#8/);
    assert.match(notes[2], /Взлёт MMR.*#5/);
    assert.equal(svg, api.personnelPortrait("demo", {...data, rankings:data.rankings.slice(0,2)}));
});

test("department and repeated ranks never spend both slots on the same result", () => {
    const item = {title:"Отдел: Инженерия", rank:7};
    const data = {...crew("Assistant"), rankings:[item,item,{title:"Мастер криосна",rank:8}]};
    const notes = [];
    api.personnelPortrait("demo", data, notes);
    assert.equal(notes.filter(n => n.includes("Инженерия")).length,1);
    assert.match(notes[1], /Иней/);
});

test("poster keeps the report order instead of promoting morgue and cryo", () => {
    const script = fs.readFileSync(path.join(__dirname, "../static/scripts/wrapped.js"), "utf8");
    const code = script.slice(script.indexOf("const posterAwards ="),script.indexOf('portrait.addEventListener("load"'));
    const poster = vm.runInNewContext(code + "\nposterNominations");
    const entries = poster(["Должность: Врач","Прирост MMR за год","Голос интеркома и факсов",
        "Мастер криосна","Постоянный клиент Морга"].map((title,i) => ({
        title, rank:i+1, total_peers:100, value_label:"12 смен", category:i ? "crew" : "job"
    })));
    assert.deepEqual(Array.from(entries, e => e.rank.rank), [1,2,3]);
    assert.equal(entries[0].title, "Есть пульс");
});

test("a third result supplies the stamp while a Vox feather replaces the duplicate ear disc", () => {
    const print = {}, notes = [];
    const rankings = ["Боевой счёт (фраги)", "Роль: Vox Raider", "Мастер криосна"].map((title,i) => ({title,rank:i+1}));
    const svg = decodeURIComponent(api.personnelPortrait("actor", {...crew("Assistant"),rankings}, notes, print));
    assert.match(notes[1], /Перо рейдера/);
    assert.doesNotMatch(svg, /<circle cx="411" cy="259"|<circle cx="0" cy="0" r="46"/);
    assert.equal(print.stamp.label,"ЗАМОРОЖЕН");
    assert.equal(print.stamp.rank,rankings[2]);
    api.personnelPortrait("actor",{...crew("Assistant"),rankings:rankings.slice(0,1)},[],print);
    assert.equal(print.stamp.label,"ОПАСЕН");
    api.personnelPortrait("actor",crew("Mime"),[],print);
    assert.equal(print.stamp.label,"БЕЗ СЛОВ");
});

test("portrait uses the main character gender without changing awards or guessing from names", () => {
    for (const species of ["Human","Machine","Skrell","Unathi","Pluvian","Tajaran","Vox","Diona"]) {
        const drawCadet = (gender, notes = []) => {
            const data = crew("Security Cadet");
            data.crew.favorite_bio = {species, gender};
            data.rankings = [{title:"Губка для урона (рекорд)",rank:2}];
            return api.personnelPortrait("cadet",data,notes);
        };
        const male = [], female = [];
        assert.notEqual(drawCadet("male",male),drawCadet("female",female),species);
        assert.deepEqual(male.slice(1),female.slice(1));
        assert.match(female[0], /Security Cadet/);
        assert.equal(drawCadet("female"),drawCadet(" Female "));
        assert.equal(drawCadet("unknown"),drawCadet(undefined));
    }
});

test("poster and dashboard identify character-only reports by character name", () => {
    const script = fs.readFileSync(path.join(__dirname, "../static/scripts/wrapped.js"), "utf8");
    const code = script.slice(script.indexOf("function playerIdentity("),script.indexOf("function renderPlayerDashboard("));
    const identity = vm.runInNewContext(code + "\nplayerIdentity");
    assert.equal(identity({ckey:"",characters:["Alex Doe"]}), "Alex Doe");
    assert.equal(identity({characters:["Alex Doe","Sam Doe"]}), "Alex Doe");
    assert.equal(identity({ckey:"account",characters:["Alex Doe"]}), "account");
    assert.equal(identity({characters:[]}), "Сотрудник станции");
});

test("each civilian species has distinct female geometry independent of uniform and eye lines", () => {
    for (const species of ["tajaran","unathi","machine","pluvian","skrell","diona","vox"]) {
        for (const seed of [0,1]) {
            const shapes = female => api.personnelSpecies(species,seed,female).svg
                .match(/<path d="[^"]+" fill="(?!none)[^"]+"/g);
            assert.notDeepEqual(shapes(true), shapes(false), species);
        }
    }
});

const reportSource = fs.readFileSync(path.join(__dirname, "../static/scripts/wrapped.js"), "utf8");
function reportHelper(name, next) {
    const start = reportSource.indexOf("function " + name + "(");
    const end = reportSource.indexOf("function " + next + "(",start);
    assert.ok(start >= 0 && end > start);
    return reportSource.slice(start,end);
}

test("station and personal quote batches cover the whole pool before repeating", () => {
    const next = vm.runInNewContext(reportHelper("shufflePhrases","showCount") +
        reportHelper("nextQuotes","renderQuoteBatch") + "\nnextQuotes");
    for (const size of [3,4]) {
        for (const count of [0,1,3,4,5,7,16,17,81,160]) {
            const list = Object.freeze(Array.from({length:count},(_,id) => ({id})));
            const deck = [], seen = [];
            for (let i=0; i<2*count+1; i++) {
                const page = next(list, deck, size);
                assert.equal(new Set(page).size, Math.min(size,count));
                seen.push(...page);
            }
            for (let i=0; i<2; i++) {
                assert.equal(new Set(seen.slice(i*count,(i+1)*count)).size,count);
            }
        }
    }
});

test("personal notes use measured values and do not invent rankings", () => {
    const marks = vm.runInNewContext(reportHelper("personalDistinctions","renderDistinctions") +
        "\npersonalDistinctions");
    assert.equal(marks({}).length,0);
    assert.equal(marks({crew:{active_days:29}, deaths:{death_maps:[{total_deaths:0}]}}).length,0);
    const items = marks({crew:{active_days:30},targeted:{survived_target:2}});
    assert.equal(items.length,2);
    assert.ok(items.every(item => !item.rank && item.sketch && item.value));
});

test("ID cards select department colors, chief trim and special issues by profession", () => {
    const source = reportSource.slice(reportSource.indexOf("const idSeries ="),reportSource.indexOf("function drawPlayerPoster("));
    const {playerIdSeries, idSeries} = vm.runInNewContext(source + "\n({playerIdSeries,idSeries})");
    for (const [job, series] of Object.entries({
        "Captain":"gold", "Head of Personnel":"civGold", "Head of Security":"secGold",
        "Blueshield Officer":"blueshield", "Internal Affairs Agent":"int", "Chief Engineer":"engGold",
        "Station Engineer":"eng", "Security Cadet":"sec", "Medical Doctor":"med",
        "Chief Medical Officer":"medGold", "Research Director":"scienceGold", "Roboticist":"science",
        "Quartermaster":"cargoGold", "Shaft Miner":"cargo", "Clown":"clown", "Mime":"mime",
        "Assistant":"id", "Chef":"civ", "":"guest"
    })) assert.equal(playerIdSeries(job),series,job);
    for (const [department, color, emblem] of Object.values(idSeries)) {
        assert.ok(department);
        assert.match(color, /^#[0-9a-f]{6}$/i);
        assert.match(emblem, /^M/);
    }
    assert.doesNotMatch(reportHelper("drawPlayerPoster","drawPosterNanotrasenEmblem"), /TAU CETI|idAtlas/);
});

test("silicon portraits use separate chassis without changing roboticists", () => {
    assert.match(draw(crew("Cyborg")), /cyborg-chassis/);
    assert.match(draw(crew("AI")), /station-core/);
    assert.match(draw(antag("Malf AI")), /station-core/);
    assert.notEqual(draw(crew("AI")), draw(antag("Malf AI")));
    assert.doesNotMatch(draw(crew("Roboticist")), /station-core|cyborg-chassis/);
});
