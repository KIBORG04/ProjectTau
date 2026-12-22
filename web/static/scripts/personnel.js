// Layers use a shared 600 × 600 coordinate system. Only constants go into SVG markup.
function personnelCostume(hash, report, notes = [], print = {}) {
    const {crew, antag, targeted, rankings = []} = report;
    const job = crew?.top_jobs?.[0]?.name || "";
    const role = antag?.top_roles?.find(r => r.rank === 1)?.name || antag?.top_roles?.[0]?.name || "";
    const awards = [...(targeted?.achievements || []), ...(targeted?.medals || [])];
    const titles = awards.map(a => a.title || a.name).join(" ");
    const ink = "#101c26", bone = "#ffe3ae", gold = "#efad41", red = "#d63825";
    const mint = "#88dac2", steel = "#517687", blue = "#3973a4", violet = "#ae78af";
    const path = (d, fill, stroke = ink, width = 7) =>
        `<path d="${d}" fill="${fill}" stroke="${stroke}" stroke-width="${width}" stroke-linejoin="round" stroke-linecap="round"/>`;
    const line = (d, color = ink, width = 7) => path(d, "none", color, width);
    const disc = (x,y,r,color,stroke = ink,width = 6) =>
        `<circle cx="${x}" cy="${y}" r="${r}" fill="${color}" stroke="${stroke}" stroke-width="${width}"/>`;
    const group = (transform, body) => `<g transform="${transform}">${body}</g>`;
    const eye = (x,y,r) => disc(x,y,r,bone) + disc(x-4,y+2,r*.5,ink,ink,1) + disc(x-7,y-3,3,"white","none");
    const cap = color => path("M111 175 149 87 274 38 419 56 486 116 450 159 316 133 194 163Z",color)
        + path("M63 205 152 148 299 116 452 137 352 155 181 181Z",ink,bone,4)
        + line("M172 110 270 64 365 70",bone,5);
    const cross = path("M274 59H302V84H327V112H302V137H274V112H249V84H274Z",red,bone,4);
    const badge = path("M250 70 289 54 326 70 315 112 288 132 260 112Z",gold)
        + path("M288 68 296 85 315 86 301 98 303 115 288 105 272 115 275 97 262 86 282 84Z",ink,ink,1);
    const band = (color) => path("M144 175Q179 5 337 38Q461 40 485 151L390 138 280 123Z",color)
        + line("M137 172Q302 105 487 155",ink,18);
    const lamp = disc(267,109,47,steel) + disc(267,109,33,bone) + disc(257,99,12,"white","none");
    const bow = path("M265 476 195 444 195 527 265 502 334 533 334 445Z",red) + disc(265,489,19,gold);
    const tube = (d, color) => line(d,ink,29)+line(d,color,19)+line(d,"#ffd29a",3);
    const jobs = [
        [/detective|forensic|internal affairs/i,"detective"],
        [/clown/i,"clown"], [/mime/i,"mime"], [/chef/i,"chef"], [/bartender/i,"bar"],
        [/captain|head of personnel/i,"captain"], [/blueshield/i,"blue"], [/security|warden/i,"security"],
        [/miner/i,"miner"], [/engineer|atmospheric|technical/i,"engineer"],
        [/medical|paramedic|psychiatrist/i,"doctor"], [/chemist|virologist|geneticist/i,"chemist"],
        [/xeno|test subject/i,"slime"], [/research|scientist/i,"science"], [/roboticist|cyborg|^p?ai$/i,"bot"],
        [/janitor|recycler/i,"janitor"], [/botanist/i,"garden"], [/chaplain/i,"priest"],
        [/cargo|quartermaster/i,"cargo"], [/barber|librarian/i,"bar"], [/assistant/i,"grey"]
    ];
    const roles = [[/wizard|маг/i,"wizard"],[/cult|культ/i,"cult"],[/alien|xeno|чуж/i,"alien"],
        [/shadowling|thrall/i,"shadow"], [/changeling|генокрад/i,"ling"],
        [/spider/i,"spider"], [/cortical borer/i,"worm"], [/abductor/i,"greyling"],
        [/ninja/i,"ninja"], [/gangster/i,"mob"], [/revolution/i,"rebel"], [/nuclear/i,"nuke"],
        [/vox/i,"vox"], [/replicator|malf/i,"bot"], [/commando|responder/i,"security"],[/traitor|operative|предатель|синдикат/i,"agent"],[/vamp/i,"vampire"]];
    const special = roles.find(([re]) => re.test(role))?.[1];
    const regular = jobs.find(([re]) => re.test(job))?.[1] || (job ? "grey" : "");
    const fallback = ["detective","signal","orbit","alien","wizard","bot","clown","slime","cult","captain","chemist","miner"];
    const roleWins = antag?.antag_rounds > (crew?.total_shifts || 0);
    const antagonist = special && (roleWins || !regular);
    const kind = antagonist ? special : regular || fallback[hash % fallback.length];
    const species = antagonist || !job || /^(cyborg|p?ai)$/i.test(job) ? "" :
        (crew?.favorite_bio?.species || "").trim().toLowerCase();
    const female = !antagonist && !/^(cyborg|p?ai)$/i.test(job) &&
        /^(female|f|женский|ж)$/i.test((crew?.favorite_bio?.gender || "").trim());
    const archiveNames = {detective: "Детектив", signal: "Связист", orbit: "Космонавт", alien: "Чужой",
        wizard: "Маг", bot: "Киборг", clown: "Клоун", slime: "Ксенобиолог", cult: "Культист",
        captain: "Капитан", chemist: "Химик", miner: "Шахтёр"};
    if (kind === special) notes.push("Роль — " + role);
    else if (kind === regular) notes.push("Основная профессия — " + job);
    else notes.push("Архивный образ — " + archiveNames[kind]);

    let hat = "", face = "", collar = "", accent = [red,gold,mint,blue,violet][(hash >>> 5)%5];
    switch (kind) {
    case "captain":
    case "security":
    case "blue":
        accent = kind === "blue" ? blue : kind === "security" ? red : "#257575";
        hat = cap(accent) + badge;
        if (kind === "captain") hat += line("M155 130 284 99 431 115",gold,8);
        if (kind === "security" && female) {
            face = path("M132 240 215 241 206 280Q161 306 148 266ZM246 232 338 203 317 253Q269 286 254 252Z","#213343",red,6)
                +line("M213 250 248 244",ink,9)+line("M157 253 181 253M270 237 300 226",bone,5);
        } else if (kind === "security") face = path("M139 246 351 194 334 267 262 284 240 253 213 296 158 305Z",ink,red,5);
        break;
    case "clown":
        accent = "#268ac2";
        hat = path("M114 222C20 246 11 157 57 140C22 75 103 46 135 79C170 27 238 64 228 118L345 98C345 10 449 12 457 71C530 40 564 124 513 148Q540 224 434 222L341 156 186 179Z","#f57a18")
            +line("M64 138Q56 100 96 100M387 68Q416 45 433 81",gold,12);
        face = path("M123 166Q211 100 346 138L366 271Q355 386 230 409Q116 367 123 166Z","#fff0ce")
            +path("M164 249 185 178 207 247 182 286ZM246 236 272 162 299 227 272 275Z",accent,accent,3)
            +eye(183,238,21)+eye(272,225,24)
            +disc(306,282,21,"#ff8891","none")
            +path("M164 321Q247 347 315 298Q255 413 164 321Z",bone,red,14)
            +disc(201,285,38,red)+disc(190,271,10,bone,"none");
        collar = bow;
        break;
    case "mime":
        accent = "#901d28";
        hat = path("M107 182Q62 121 194 59Q353 -8 473 94L453 131Q292 111 107 182Z",accent)
            +line("M253 47 262 25",ink,14)+line("M141 135Q220 73 334 70","#ce4842",8);
        face = path("M126 186Q228 135 346 153L363 275Q351 376 225 407Q115 369 126 186Z","#fff9e6")
            +line("M155 213Q175 190 204 208M246 195Q273 165 306 190",ink,10)
            +path("M166 229H198L184 288ZM253 216H290L270 296Z",ink)
            +disc(182,240,12,"#76bd54",ink,4)+disc(271,228,14,"#76bd54",ink,4)
            +path("M208 333 230 323 242 328 259 320 279 328 246 344Z",ink);
        break;
    case "chef":
        hat = path("M154 170 138 124C34 106 102 8 195 51Q258-31 329 40C435-30 507 79 437 99L448 141 309 127Z",bone)
            +line("M206 133 186 82M272 120 268 52M356 113 374 71",steel,9);
        if (!female) face = path("M221 310Q178 282 149 323L115 308Q122 376 222 337Q297 373 331 300L290 320Q251 272 221 310Z",ink,bone,4);
        collar = bow;
        break;
    case "bar":
        hat = path("M99 177 211 133 165 34 378 12 403 119 498 124 493 150 102 204Z",ink,bone,6)
            +path("M199 101 395 80 402 119 211 141Z",red);
        face = disc(281,254,45,"#fac56555",gold,7)+line("M322 263Q398 364 341 420",gold,4);
        collar = bow;
        break;
    case "engineer":
    case "miner":
        accent = kind === "miner" ? violet : gold;
        hat = band(accent)+line("M208 126 256 38 308 30 340 111",ink,16)
            +path("M103 178Q242 94 473 136L483 170 339 149 115 205Z",accent);
        if (kind === "miner") hat += lamp;
        else face = path("M119 230 364 173 350 270 122 323Z",steel)+line("M158 263 319 222",ink,36)+line("M165 260 276 233",mint,9);
        break;
    case "doctor": accent = mint; hat = band(bone)+cross; break;
    case "chemist":
        accent = mint;
        face = disc(193,262,50,mint)+disc(302,234,56,mint)+line("M172 267 197 232M278 238 306 202",bone,10)
            +path("M193 324 278 301 310 354 214 389Z",steel)+disc(206,357,34,gold)+disc(295,338,35,gold);
        break;
    case "science":
        accent = violet;
        hat = line("M243 128 192 56 112 44M393 112 435 37 509 65",bone,7)
            +disc(111,44,19,red)+disc(509,65,19,mint)+line("M107 25 153 12 207 35 277 14 365 51 461 16 501 43",mint,6);
        face = eye(241,269,67);
        break;
    case "bot":
        if (antagonist ? /malf/i.test(role) : /^(ai|cyborg)$/i.test(job)) {
            const borg = !antagonist && /^cyborg$/i.test(job);
            accent = borg ? gold : antagonist ? "#ff5544" : "#62ecff";
            hat = borg ? cyborgChassis() : stationCore(accent, !!antagonist);
            break;
        }
        accent = red;
        face = path("M112 197 336 152 387 192 350 350 173 388 111 334Z",steel)
            +path("M132 222 329 180 360 206 328 324 176 357 131 319Z",ink)
            +disc(236,269,62,"#802c27")+disc(236,269,37,red)+disc(233,264,18,gold,"none")
            +line("M169 288 303 251",bone,4);
        break;
    case "garden":
        accent = "#65a653";
        hat = band(accent)+path("M73 182Q221 96 485 123L541 155 301 145 77 212Z",gold)
            +path("M268 87Q157 87 176 14Q248 15 268 87Q277 16 386 13Q388 85 268 87Z",accent);
        break;
    case "slime":
        accent = "#78c886";
        hat = path("M124 155Q145 38 226 43Q289-17 356 50Q467 34 486 179Q466 251 432 173Q369 117 306 163Q274 254 250 169Q173 143 149 205Q106 234 124 155Z",accent)
            +eye(237,98,20)+eye(318,90,23)+line("M258 119Q280 142 299 112");
        break;
    case "janitor":
        accent = violet;
        hat = path("M154 180 163 42 397 15 455 136Z",violet)+line("M134 178 471 129",bone,16)
            +line("M151 94Q279 287 435 73",ink,9)+line("M216 168 300 179",gold,18);
        break;
    case "cargo":
        hat = cap("#b77443")+path("M246 77 290 54 328 73 324 109 281 127 247 115Z",gold)+line("M246 77 281 93 328 73M281 93V123");
        break;
    case "priest":
        accent = "#332941";
        hat = path("M100 282 102 158 289 8 461 68 532 234 423 152 303 114 153 209Z",accent,bone,6)+cross;
        break;
    case "cult": {
        const cloth = "#58564b", trim = "#bdb28c";
        accent = "#ae2425";
        hat = path("M7 610Q18 470 89 431L139 386 80 324 105 142 192 45 372 21 462 91 521 314 459 388 541 442 610 610Z",cloth)
            +path("M95 329 140 178 222 99 346 121 438 250 409 357 251 443Z","#292329")
            +path("M144 268 208 142 320 152 373 263 314 375 218 393 155 335Z","#d79261")
            +path("M139 276 174 154 229 102 336 134 389 305 284 248Z",ink)
            +line("M167 250 202 254M258 246 305 229","#ffb458",9)
            +line("M219 266 200 301 222 304M211 334 265 329",ink,8)
            +path("M131 332 236 367 392 299 373 407 266 484 162 398Z",accent)
            +path("M104 370 253 440 463 332 410 437 291 513 312 610H209L222 502 130 446Z",cloth)
            +line("M79 322 126 164 214 82 347 101 453 241 423 343 251 459 141 399 104 358",trim,15)
            +line("M150 427 227 496 216 605M402 422 277 501 301 605",trim,12)
            +disc(251,470,39,"#4d151c",trim,6)
            +line("M251 440 275 483H227ZM229 462 251 497 273 462","#ff6747",5);
        break;
    }
    case "wizard":
        accent = "#1859a2";
        hat = path("M37 190 150 117 270 14 342 23 397 119 516 159 335 143 147 202Z",accent)
            +path("M149 119 375 89 397 119 138 151Z","#143267")
            +group("translate(266 114) scale(1.55)",'<use href="#star"/>');
        collar = path("M144 304 202 329 249 307 330 296 364 258 335 432 301 415 234 571 197 466 163 482Z","#a9b3b3")
            +line("M185 379 216 440M300 345 251 481",bone,8)
            +path("M198 354 232 340 277 344 229 368Z",ink);
        break;
    case "grey": hat = cap("#85949a"); break;
    case "agent":
        accent = "#33303a";
        hat = path("M45 205 123 145 154 46 247 64 350 32 427 127 512 152Z","#292730")
            +path("M122 143 137 116 410 93 427 127Z","#706462");
        face = path("M146 311 222 329 351 269 320 385 229 425 166 381Z",ink)
            +line("M179 341 220 360 300 322","#54454b",8);
        collar = path("M219 508 263 485 287 508 260 543 274 604H200L241 538Z",red);
        break;
    case "ninja":
        accent = mint;
        hat = band(ink) + path("M160 128 26 65 62 113 11 130 145 149Z",red);
        face = path("M121 226 386 151 366 346 215 404 132 366Z",ink,steel)
            +line("M148 265 335 209",mint,21)+line("M206 338 241 371M232 327 268 360M258 316 294 349",steel,9);
        break;
    case "shadow":
        accent = violet;
        hat = path("M70 332 89 183 248 33 440 76 555 282 439 155 232 192Z",ink,violet);
        face = path("M95 212 407 99 470 228 384 362 221 424 149 372Z",ink,ink)
            +path("M130 242 207 271 167 291ZM248 257 345 192 306 257Z","#ff5572")
            +line("M164 323Q266 390 327 285",violet,9);
        break;
    case "worm":
        hat = tube("M468 137Q509 19 389 66Q285 142 214 81T94 111Q85 151 142 156","#de7262")+eye(140,149,29);
        break;
    case "spider":
        hat = [-1,1].map(side=>group(side===1?"":"translate(600 0) scale(-1 1)",
            line("M205 143 83 57 32 216M202 129 154 12 62 118",ink,22))).join("");
        accent = "#832937";
        face = path("M112 241 253 177 374 183 382 326 252 421 147 379Z","#342938")
            +path("M161 348 214 328 202 410ZM248 324 310 299 264 398Z",bone)
            +[0,1,2,3].map(i=>disc(165+i*50,273-i*15,23,red)+disc(178+i*46,315-i*15,13,gold)).join("");
        break;
    case "greyling":
        face = path("M117 223Q231 131 352 178Q439 251 235 396Q124 365 117 223Z","#a0bdab")
            +path("M140 244Q209 231 202 305Q154 301 140 244ZM245 287Q240 216 342 201Q324 286 245 287Z",ink)
            +line("M214 340 252 329");
        hat = line("M243 118 214 22M375 126 419 42",mint)+disc(211,29,17,gold)+disc(419,42,17,gold);
        break;
    case "mob":
        hat = cap(ink);
        face = line("M174 331 45 355","#ba7045",23)+disc(49,355,13,red)
            +line("M38 331Q94 289 35 246T64 134",bone,10);
        collar = bow;
        break;
    case "rebel":
        hat = path("M107 174Q33 80 249 48T470 123Z",red)+badge;
        collar = path("M145 350 272 402 445 319 368 419 524 504 384 477 272 530Z",red);
        break;
    case "nuke":
        accent = red;
        hat = path("M95 241 106 119 201 42 356 36 458 111 481 278 396 345 331 176Z",red)
            +path("M116 119 204 52 226 159 174 177ZM355 48 433 117 391 160 333 153Z","#821e24")
            + disc(278,95,37,ink)
            +path("M278 96 256 67H300ZM278 96 244 91 259 122ZM278 96 309 87 300 121Z",gold,ink,2);
        face = path("M95 192 367 132 432 182 410 326 308 415 174 423 108 342Z",red)
            +path("M100 211 384 153 345 269 134 310Z",ink)
            +line("M135 245 331 204",gold,13)+line("M158 264 238 247",red,5)
            +path("M155 376 189 313 274 299 336 373 292 427 183 427Z","#353340")
            +line("M203 339 270 331M193 364 282 354M200 389 280 380",steel,10)
            +disc(399,256,47,"#842131")+disc(399,256,29,ink);
        break;
    case "vox":
        accent = mint;
        face = eye(255,244,53)+path("M204 256Q93 250 56 390L204 340 270 292Z",gold)+line("M83 354 217 303");
        hat = path("M217 146 164 29 272 94 293 12 327 93 452 24 380 154Z",mint);
        break;
    case "vampire":
        accent = "#921d35";
        collar = path("M187 458 67 317 134 546 224 501 375 589 521 295Z",accent);
        face = line("M153 259 202 274M271 249 330 203",red,14)
            +path("M173 322 321 289 287 354 271 310 215 320 212 366Z",bone)
            +line("M211 363V390M289 350V365",red,9);
        break;
    case "alien":
        accent = "#555483";
        hat = path("M10 607 43 467 188 403 173 326 345 261 411 409 536 449 611 607Z","#242237")
            +line("M182 434 253 479 353 420M149 487 246 536 369 471M132 548 240 594 378 524",accent,19)
            +path("M126 199 404 116 370 295 298 388 148 403 97 345Z","#303049")
            +path("M103 271 303 230 241 343 116 363Z",ink)
            +path("M109 274 139 323 149 266 182 310 191 253 223 300 238 245 269 278 297 228Z",bone,ink,4)
            +path("M119 360 141 325 166 352 189 312 204 349 238 300 239 342Z",bone,ink,4)
            +path("M60 246Q37 106 224 47Q498-29 572 186Q472 128 365 223L299 241 272 208 133 260Z","#26263f")
            +line("M94 199Q141 65 376 75",accent,18)
            +line("M326 249 304 311M363 231 341 290",accent,12)
            +line("M145 370V433M174 369V397",mint,9);
        break;
    case "ling":
        accent = "#a83742";
        face = path("M212 407 257 321 222 263 316 171 370 255 323 367Z","#851e30")
            +eye(305,248,39)+eye(345,282,17)
            +path("M155 307Q224 347 351 277L281 383 189 372Z","#461628")
            +path("M167 316 206 355 211 326 241 361 260 317 284 351 332 289Z",bone,ink,4)
            +tube("M263 370Q390 450 417 363Q431 321 466 352","#d74745");
        break;
    }
    // Shared by shoulder patches and headset pins. Symbols use local coordinates within a 90px dial.
    const symbols = [
        [/фраги/, "Пять засечек", "M-21-23-27 22M-6-23-12 22M9-23 3 22M24-23 18 22M-30-12 29 13"],
        [/Гладиатор/, "Молния арены", "M8-32-23 6H-3L-9 32 23-7H4Z"],
        [/Генокрада/, "Спираль ДНК", "M-20-30C-20 2 20-2 20 30M20-30C20 2-20-2-20 30M-17-21H17M-17 21H17"],
        [/Корреспондент/, "Письмо в ЦК", "M-29-20H29V20H-29ZM-28-18 0 5 28-18"],
        [/интеркома/, "Микрофон", "M-10-20A10 10 0 0 1 10-20V0A10 10 0 0 1-10 0ZM-22-2A22 22 0 0 0 22-2M0 20V31"],
        [/Аплинке/, "Кристалл аплинка", "M-31-8-16-23H16L31-8 0 27ZM-31-8H31M-10-8 0 25 10-8"],
        [/чек смены/, "Монета Каргонии", "M15-20H-8Q-29-12-8 0L8 2Q29 12 8 20H-16M0-30V30"],
        [/конца смены/, "Последний шаттл", "M0-32 27 23 0 11-27 23ZM0 17V30"],
        [/рольках/, "Маска агента", "M-31-16Q0-7 31-16L25 14 13 18 0 8-13 18-25 14ZM-17 0H-12M12 0H17"],
        [/Универсал/, "Ящик инструментов", "M-29-13H29V23H-29ZM-12-14V-25H12V-14M-29 2H29M0 0V9"],
        [/Работяга/, "Часы смены", "M0-28A28 28 0 1 0 .1-28ZM0-15V2L13 10"],
        [/Посещаемость/, "Табель", "M-24-18H24V24H-24ZM-12-26V-13M12-26V-13M-10 6-3 13 12-1"],
        [/выживаемост/, "Пульс", "M-34 2H-17L-8-23 5 25 16 2H34"],
        [/Медали и ачивки/, "Звезда Центкома", "M0-31 9-10 31-9 14 6 19 27 0 16-19 27-14 6-31-9-9-10Z"],
        [/Винрейт/, "Кубок антагониста", "M-17-23H17Q17 9 0 10Q-17 9-17-23ZM0 10V26M-14 26H14M-17-15H-29Q-27 2-12 2M17-15H29Q27 2 12 2"],
        [/Глобальный рейтинг/, "Орбита MMR", "M0-26A26 26 0 1 0 .1-26ZM-33 15 33-15M-10-21Q-6-7 9 22"],
        [/Прирост MMR/, "Взлёт MMR", "M-29 18-9-3 4 9 25-19M6-19H25V0"],
        [/целей Синдиката/, "Заказ выполнен", "M-26 0-6 21 27-20"],
        [/^Должность: .*клоун/i, "Гудок", "M-14-7 15-23V23L-14 7ZM-15 0H-28M25-7V7"],
        [/^Должность: .*мим/i, "Обет молчания", "M-27-9H26V10H-27ZM-13-15V16M0-15V16M13-15V16"],
        [/^Должность: .*(врач|доктор|медик|псих|хирург)/i, "Крест медбея", "M-10-28H10V-10H28V10H10V28H-10V10H-28V-10H-10Z"],
        [/^Должность: .*(инженер|техник|атмос)/i, "Гаечный ключ", "M-22 23 2-3Q-4-25 15-25L9-12 17-6 28-13Q26 7 8 5L-15 29Z"],
        [/^Должность: .*(детектив|криминалист)/i, "Лупа", "M-6-26A20 20 0 1 0-5-26ZM9 9 26 26"],
        [/^Должность: .*(химик|учёный|ученый|вирусолог|генетик|исслед)/i, "Колба", "M-12-27H12M-8-26V-6L-24 23H24L8-6V-26M-13 7H13"],
        [/^Должность: .*(ботаник|садовод)/i, "Росток", "M0 27V-3Q-27 1-27-19Q-3-19 0-3Q6-28 28-23Q27-1 0-3"],
        [/^Должность: .*(повар|шеф)/i, "Колпак", "M-17 22V3Q-38-13-14-17Q0-37 14-17Q38-13 17 3V22ZM-17 10H17"],
        [/^Должность: .*бармен/i, "Бокал", "M-28-20H28L0 6ZM0 6V26M-14 26H14"],
        [/^Должность: .*(шахт|рудокоп)/i, "Кирка", "M-21 22 15-17M-16-26Q15-25 27 15"],
        [/^Должность: .*(груз|карго|квартир|снабж)/i, "Ящик карго", "M0-29 25-14V14L0 29-25 14V-14ZM-25-14 0 0 25-14M0 0V29"],
        [/^Должность: .*капитан/i, "Якорь", "M0-29A7 7 0 1 0 .1-29ZM0-15V27M-13-7H13M-27 7Q0 46 27 7"],
        [/^Должность: .*(свящ|капеллан)/i, "Крест часовни", "M0-30V30M-21-10H21"],
        [/^Должность: .*(киборг|робот|ии$)/i, "Микросхема", "M-18-18H18V18H-18ZM-9-27V-18M9-27V-18M-9 18V27M9 18V27M-28 0H-18M18 0H28"],
        [/^Роль: .*(волшеб|маг)/i, "Шляпа мага", "M-31 20H31M-20 19 0-29 20 19M-14 6H14"],
        [/^Роль: .*вампир/i, "Клыки", "M-25-16H25L15 22 7-6H-7L-15 22Z"],
        [/^Роль: .*культ/i, "Руна", "M0-31 26 16H-26ZM-24-10 0 29 24-10"],
        [/^Роль: .*(предател|агент)/i, "Конверт Синдиката", "M-27-19H27V19H-27ZM-23-16 0 2 23-16M0 3V13"],
        [/^Роль:/, "Око антагониста", "M-34 0Q0-39 34 0Q0 39-34 0ZM0-7A7 7 0 1 0 .1-7Z"],
        [/^Отдел: .*Мед/i, "Маяк медбея", "M-27 17H27M-20 15V-3A20 20 0 0 1 20-3V15M0-12V6M-9-3H9"],
        [/^Отдел: .*Инжен/i, "Контур двигателя", "M-26-16H26V18H-26ZM-15 0H-6L0-10 7 10 13 0H17"],
        [/^Отдел: .*СБ|^Отдел: .*безопас/i, "Шеврон СБ", "M-24-24 0-11 24-24M-24-5 0 8 24-5M-24 14 0 27 24 14"],
        [/^Отдел: .*Наук|^Отдел: .*РнД/i, "Атом", "M-23-23C-4-42 42 4 23 23S-42-4-23-23ZM23-23C42-4-4 42-23 23S4-42 23-23Z"],
        [/^Отдел:/, "Ключи от отдела", "M-9 4A15 15 0 1 1 3-9L27 15 15 27 6 18 11 13Z"],
        [/клиент Морга/, "Череп", "M-14 23V12Q-40 1-18-22Q0-35 18-22Q40 1 14 12V23ZM-10-5V0M10-5V0"],
        [/криосна/, "Снежинка", "M0-31V31M-27-16 27 16M-27 16 27-16M-10-25 0-17 10-25"],
        [/Контракты/, "Мишень", "M0-23A23 23 0 1 0 .1-23ZM0-32V-12M0 12V32M-32 0H-12M12 0H32"],
        [/Губка для урона/, "Сломанная кость", "M-25-14-14-25 0-7-12-2ZM25 14 14 25 0 7 12 2Z"],
        [/^Должность:/, "Жетон отдела", "M-24-19 0-28 24-19V3L0 28-24 3ZM-11-4 0 5 11-4"]
    ];
    const metal = [null, gold, "#d0e3eb", "#cd8052"];
    // The API has already scored results against their peer groups. Keep that
    // order within each podium tier and for all other places.
    const tier = r => Math.min(4, r.rank);
    const picks = [];
    for (const rank of rankings.filter(r => Number.isInteger(r.rank) && r.rank > 0)
        .sort((a,b) => tier(a) - tier(b))) {
        const symbol = symbols.find(([pattern]) => pattern.test(rank.title));
        if (!symbol || picks.some(p => p.symbol === symbol)) continue;
        picks.push({rank, symbol});
        if (picks.length === 3) break;
    }
    print.stamp = personnelStamp((picks[2] || picks[0])?.rank, kind);
    const facial = /клиент Морга|Губка для урона|криосна|Контракты/;
    const soloProp = picks.length === 1 && picks[0].rank.rank > 3 &&
        /Прирост MMR|интеркома|Гладиатор|Аплинке|Работяга|конца смены/.test(picks[0].rank.title);
    const [pin, patch] = soloProp || facial.test(picks[0]?.rank.title) ? picks : [picks[1], picks[0]];
    const describe = (label, item) => notes.push(label + " — " + item.rank.title + " · #" + item.rank.rank);
    const has = re => patch && re.test(patch.rank.title);
    function detail(label, pattern, fallbackReason) {
        if (has(pattern)) describe(label, patch);
        else notes.push(label + " — " + fallbackReason);
    }
    let effects = "", shoulder = "";
    if (pin) {
        const title = pin.rank.title;
        let [, label, glyph] = pin.symbol;
        // A single prop on the headset leaves eyes, masks and hats readable.
        const ear = body => group("translate(411 259) rotate(-12)",body);
        if (/клиент Морга/.test(title)) {
            label = "Швы из медбея";
            effects = line("M264 335 337 284","#8c1724",11)
                +line("M268 315 288 336M292 298 312 320M315 281 335 304",ink,7);
        } else if (/криосна/.test(title)) {
            label = "Иней";
            effects = path("M379 265 458 265 442 290 431 332 416 286 398 310Z","#98d7df",bone,4);
        } else if (/Губка для урона/.test(title)) {
            label = "Гарнитура на изоленте";
            effects = ear(path("M-44-24 35-42 48-12-34 10ZM-34 9 43 13 40 42-38 36Z",gold,ink,5)
                +line("M-7-24 8-9-5 5 9 26",ink,6));
        } else if (/Контракты/.test(title)) {
            label = "Прицел";
            effects = disc(319,305,23,"none",red,5)+line("M319 274V291M319 319V336M288 305H305M333 305H350",red,5);
        } else if (/фраги/.test(title)) {
            label = "Бирка с чужой койки";
            effects = ear(line("M0 0V58",bone,6)+path("M0 35 31 58V125H-31V58Z",bone)
                +disc(0,57,6,ink)+line("M-15 79H15M-15 94H5",ink,5)+line("M15 106V134",red,10));
        } else if (/Гладиатор/.test(title)) {
            label = "Синяк после титров";
            effects = disc(305,308,24,"#904353","none")+line("M287 314 316 301",red,8);
        } else if (/Корреспондент/.test(title)) {
            label = "Факс застрял в гарнитуре";
            effects = ear(path("M-34 0H36V58L51 104 22 95 6 108-9 96-34 108Z",bone)
                +line("M-20 21H22M-20 39H10",ink,5)+disc(10,68,13,red,red));
        } else if (/интеркома/.test(title)) {
            label = "Микрофон забыт включённым";
            effects = ear(line("M0 0Q-8 102-113 85",ink,13)+disc(-114,85,20,red)+disc(-120,80,5,bone,"none"));
        } else if (/чек смены/.test(title)) {
            label = "Серьга из зарплаты отдела";
            effects = ear(line("M0 26V74",gold,9)+disc(0,87,34,gold)+line("M-8 69 10 65 18 79 7 91-8 95M-13 103 5 99M-8 67 1 110",ink,5));
        } else if (/Аплинке/.test(title)) {
            label = "Контрабанда под видом серёжки";
            effects = ear(line("M0 26V65",bone,6)+path("M0 48 31 82 0 129-31 82Z",red)+line("M0 62-11 82 0 106",bone,5));
        } else if (/Генокрада/.test(title)) {
            label = "Лишний глаз на проводе";
            effects = ear(tube("M0 5Q80 42 34 83","#ac3947")+eye(32,87,30));
        } else if (/Работяга/.test(title)) {
            label = "Кофе на капельнице";
            effects = ear(path("M-26-11H28L22 52H-19Z","#854331",bone,6)
                +line("M-34-16H35",bone,10)+line("M0 55Q30 114-40 111",bone,5));
        } else if (/конца смены/.test(title)) {
            label = "Последний билет на шаттл";
            effects = ear(path("M-32 2H37V103H-32Z",gold)+line("M-18 20H21M-18 38H10M-19 72H20M-19 84H20"));
        } else if (/выживаемост/.test(title)) {
            label = "Аварийный медипен";
            effects = ear(path("M-14 0H17V95H-14Z",bone)+path("M-14 62H17V95H-14Z",mint)
                +line("M-23 0H26M1 95V118M-7 32H10M1 23V41",red,6));
        } else if (/Прирост MMR/.test(title)) {
            label = "Реактивный ускоритель рейтинга";
            effects = ear(path("M-23 24Q-27-24 0-48Q30-24 22 24Z",bone)+disc(0,-10,12,blue)
                +path("M-16 27 0 91 16 27Z",gold,red,5));
        } else if (/vox|вокс/i.test(title)) {
            label = "Перо рейдера";
            effects = ear(line("M5 0 13 52",gold,7)
                +path("M13 31Q66 37 52 85L37 79 47 96 13 145 15 102 5 111Q-16 73 13 31Z",mint)
                +line("M16 43Q32 78 16 129",ink,5));
        } else if (/Посещаемость/.test(title)) {
            label = "Талон на следующую смену";
            effects = ear(path("M-28 5H34V127L19 115 4 127-11 115-28 127Z",bone)
                +line("M-14 31H19M-14 47H12",ink,5)+line("M-14 76 0 91 21 63",red,8));
        } else if (/рольках|Винрейт|Синдиката|^Роль:/.test(title)) {
            label = "Капсула Синдиката";
            effects = ear(line("M0 4V56",gold,6)
                +group("rotate(20 0 80)",path("M-21 64A21 21 0 0 1 21 64V106A21 21 0 0 1-21 106Z",bone)
                +path("M-21 81H21V106A21 21 0 0 1-21 106Z",red)+line("M-8 63V70",gold,5)));
        } else {
            // A hanging enamel pennant, never a second round shoulder badge.
            effects = ear(line("M0 0V57",bone,7)
                +path("M-39 44H39V143L0 121-39 143Z",ink,metal[pin.rank.rank] || accent,7)
                +group("translate(0 84) scale(.83)",line(glyph,bone,8)));
        }
        describe(label, pin);
    } else if (kind !== "clown" && /clown|honk|клоун|хонк/i.test(titles)) {
        notes.push("Красный нос — клоунская ачивка");
        effects = disc(205,305,30,red)+disc(195,296,7,bone,"none");
    }
    function drawPatch() {
        const [, label, glyph] = patch.symbol;
        describe(label, patch);
        return group("translate(483 510)", disc(0,0,67,metal[patch.rank.rank] || accent)
            +disc(0,0,51,ink,accent,6)+line(glyph,bone,7));
    }
    if (patch && (patch.rank.rank <= 3 || has(/^Должность:|^Отдел:|^Роль:|MMR|конца смены/))) {
        shoulder = drawPatch();
    } else if (has(/Гладиатор/)) {
        detail("Выбитый зуб на память", /Гладиатор/);
        shoulder = line("M425 437Q452 509 483 491T532 445",gold,9)
            +path("M481 492C420 467 436 534 460 575L484 535 507 571Q552 464 481 492Z",bone)
            +line("M459 572V586",red,9);
    } else if (has(/фраги/)) {
        detail("Засечки", /фраги/);
        shoulder = line("M458 463 441 531M479 463 462 531M500 463 483 531M521 463 504 531M435 479 529 521",bone,8);
    } else if (has(/Генокрада/) || kind === "ling" || /changeling|генокрад/i.test(titles)) {
        detail("Кишки", /Генокрада/, kind === "ling" ? "генокрад" : "ачивка генокрада");
        shoulder = tube("M404 595Q527 591 480 524C422 446 562 427 543 506S483 570 534 546Q609 513 584 413","#ca5146")
            +tube("M455 605Q589 609 570 542Q550 488 510 517Q467 545 453 471","#de745c");
    } else if (has(/интеркома/)) {
        detail("Мегафон из кабинета ГП", /интеркома/);
        shoulder = group("rotate(-20 480 505)",path("M451 508H479V570H451Z",red)
            +path("M423 479H469L542 440V552L469 516H423Z",bone)+line("M538 445V547",red,12));
    } else if (has(/Корреспондент/)) {
        detail("Донесение", /Корреспондент|интеркома/);
        shoulder = path("M423 456 545 413 591 567 455 601Z",bone)
            +line("M451 479 540 450M460 504 547 474M469 529 523 510",ink,9)+line("M505 552 560 533",red,12);
    } else if (has(/Аплинке/)) {
        detail("КПК с открытым аплинком", /Аплинке/);
        shoulder = group("rotate(12 480 505)",path("M427 432H537V577H427Z",steel)
            +path("M441 450H523V528H441Z","#661e2a")
            +path("M451 478 465 464H499L512 478 482 515Z",red,bone,4)+line("M464 549H500",bone,8));
    } else if (has(/чек смены/)) {
        detail("Купюры", /чек смены|Аплинке/);
        shoulder = [-18,2,22].map(angle=>group("rotate("+angle+" 480 587)",
            path("M448 590V425H522V590Z",mint)+disc(485,492,25,gold)+line("M468 448H502M465 546H504"))).join("");
    } else if (kind === "cult") {
        notes.push("Сердце в дар Нар-Си — донор ещё не в курсе");
        shoulder = line("M474 537V574M507 526V552",red,10)
            +path("M469 480 447 439 469 430 482 456 495 409 521 418 506 472Z","#a73536")
            +path("M477 476C422 410 391 512 475 552Q568 517 539 466Q516 436 477 476Z","#bc2435")
            +line("M435 481Q434 463 451 470","#ff9572",8)
            +line("M411 501 442 501 456 486 471 522 490 472 500 501H547",bone,6);
    } else if (kind === "wizard") {
        notes.push("Бывший ассистент — теперь фамильяр");
        shoulder = disc(483,507,55,"#739e47")
            +path("M422 474 466 440 485 387 534 448 563 458Z",accent)
            +group("translate(488 430)",'<use href="#star"/>')
            +eye(448,485,23)+eye(517,479,24)
            +line("M443 516Q481 538 528 508",ink,8)
            +line("M497 525Q528 574 563 532","#ff8371",12);
    } else if (kind === "vampire") {
        notes.push("Пакет крови с трубочкой — первая отрицательная навынос");
        shoulder = group("rotate(10 485 500)",line("M470 467V406H428",ink,20)
            +line("M470 467V406H428",bone,10)
            +path("M421 451H548L539 560 500 569V586H473V569L430 560Z",bone)
            +path("M433 476Q473 494 535 469L528 550H441Z","#a31431","none")
            +line("M484 498V534M466 516H502",bone,12));
    } else if (kind === "nuke") {
        notes.push("Диск ядерной аутентификации — капитан ищет его в другом кармане");
        shoulder = group("rotate(12 480 502)",path("M422 440H527L547 460V565H422Z",gold)
            +path("M451 440H511V473H451Z",steel)+path("M442 508H527V563H442Z",bone)
            +line("M460 524H508M460 543H490",red));
    } else if (kind === "agent") {
        notes.push("Тактическая банановая кожура — обошлась в 0 ТК");
        shoulder = path("M468 488 457 435 476 424 493 488Q559 480 570 542Q528 510 503 516Q525 563 462 578Q483 546 474 519L399 551Q411 501 468 488Z",gold)
            +line("M464 436 477 430",ink,12)+line("M439 516 473 502",bone,7);
    } else if (has(/рольках|винрейт антагониста|целей Синдиката/i)) {
        detail("Нашивка", /рольках|винрейт антагониста|целей Синдиката/i);
        shoulder = group("rotate(14 500 498)",path("M433 448H554V574H433Z","#761f23",bone,4)
            +path("M493 456 539 533 510 518 493 559 476 518 446 533Z",red)
            +eye(493,505,18));
    } else if (kind === "alien" || /xeno|alien|чуж|slime|слиз/i.test(titles)) {
        notes.push("Глаз на щупальце — " + (kind === "alien" ? "образ чужого" : "ачивка ксенобиолога"));
        shoulder = tube("M477 602Q531 566 481 486Q456 429 523 414",mint)+eye(525,415,39);
    } else if (has(/живуч|выживаемост/) || /surviv|выжив/i.test(titles)) {
        detail("Кардиограмма", /живуч|выживаемост/, "ачивка за выживание");
        shoulder = path("M412 458H568V574H412Z",mint)+line("M427 519H460L474 478 501 556 517 516H553");
    } else if (has(/Работяга/)) {
        detail("Дежурная кружка с осадком", /Работяга/);
        shoulder = disc(540,520,30,ink,bone,12)+path("M425 478H530V564H425Z",bone)
            +line("M448 459Q472 446 451 426M485 459Q508 442 488 420",bone,7)
            +line("M461 508V538M491 508V538M461 508 491 538",ink,8);
    } else if (has(/Посещаемость/)) {
        detail("Отрывной календарь без выходных", /Посещаемость/);
        shoulder = path("M421 445H548V568H421Z",bone)+path("M421 445H548V474H421Z",red)
            +line("M450 435V458M518 435V458M444 504H526M444 533H526M465 490V552M503 490V552",ink,6);
    } else if (has(/профессий/)) {
        detail("Пропуск", /профессий|Работяга|Посещаемость/);
        shoulder = group("rotate(13 500 500)",path("M421 454H573V555H421Z",bone)
            +path("M421 454H573V476H421Z",accent)+disc(458,510,19,steel)+line("M493 501H554M493 524H532"));
    } else if (patch) {
        shoulder = drawPatch();
    } else if (awards.length && !effects) {
        notes.push("Медаль — награды и достижения · " + awards.length);
        shoulder = group("translate(160 -26)",path("M281 477H350L334 534H302Z",red)
            +line("M316 482V525",bone,8)+disc(316,544,35,gold)+disc(316,544,24,"#91512c",bone,3)
            +'<use href="#star" x="316" y="544"/>');
    }
    const head = personnelSpecies(species, hash, female);
    if (head) {
        notes[0] += " · " + head.label;
        // Keep silhouettes visible under masks and large professional goggles.
        if (kind === "clown") face = disc(193,302,36,red)+disc(182,289,9,bone,"none");
        if (kind === "mime") face = path("M287 264 275 294 300 290Z",ink);
        if (kind === "science" || kind === "bot") face = "";
        if (kind === "engineer" || kind === "chemist") face = group("translate(31 -113) scale(.92)",face);
    }
    return {kind, machine: kind === "bot" && !!hat, accent, hat, face, collar, effects, shoulder, head, female};
}

// Species are a fixed palette, never raw manifest text. Each head fits the same
// hat brim, headset and collar anchors as the human portrait.
function personnelSpecies(species, hash, female) {
    const ink = "#101c26";
    const pair = (a,b) => hash & 1 ? a : b;
    const eyes = (color, rx, ry) => [[174,257],[276,238]].map(([x,y]) =>
        `<ellipse cx="${x}" cy="${y}" rx="${rx}" ry="${ry}" fill="${color}"/>
         ${female ? `<path fill="none" stroke-width="7" d="M${x-rx} ${y-4}q${rx} -${ry*1.7} ${rx*2} 0l10 -12"/>` : ""}
         <path d="M${x} ${y-ry/2}v${ry}" stroke-width="8"/>
         <circle cx="${x-5}" cy="${y-6}" r="4" stroke="none" fill="#fffbd0"/>`).join("");
    const path = (d, fill, stroke=ink, width=9) =>
        `<path d="${d}" fill="${fill}" stroke="${stroke}" stroke-width="${width}"/>`;
    const base = "M126 212Q120 68 275 69Q431 49 429 212L382 335 286 401 211 410 145 363Z";
    switch (species) {
    case "tajaran":
    case "tajara": {
        const skin = pair("#ac9891","#d4c9b7");
        return {label:"Таяран",skin,svg:
            path(female ? "M109 223Q59 155 71 22L204 129Q293 79 369 115L463 10Q499 131 430 221L403 291Q412 369 465 402L377 388 392 430 304 383 236 415Q167 395 127 350L92 395 97 297Z" :
                "M113 225 54 59 212 126Q310 66 374 109L487 26 443 231 383 305 413 340 343 338 361 373 232 418 132 375 86 380 117 335 72 328 119 282Z",skin)
            +path(female ? "M112 187 88 67 158 157ZM385 137 456 58 430 186Z" :
                "M113 193 83 104 155 158ZM386 150 458 75 435 192Z","#cf8270",ink,5)
            +path("M129 334 212 282 325 317 265 390 212 402Z","#fff0cd","none")
            +(female ? path("M92 222Q115 125 306 122Q244 196 154 212L178 180Z","#775451")
                +path("M370 313 330 343M378 337 351 359","none","#775451",10) : "")
            +eyes("#e7ae48",24,21)
            +path("M186 301 229 295 209 316Z",ink)
            +path("M209 319V337Q230 357 253 332M209 337Q190 358 167 341M141 319 59 304M144 337 55 352M276 312 354 287M284 329 370 336","none",ink,6)};
    }
    case "unathi": {
        const skin = pair("#619652","#88ad6c");
        return {label:"Унатх",skin,svg:
            path(female ? "M126 260Q102 105 236 96L338 106Q456 99 529 45L427 209 383 317 251 392 169 401 96 351 90 299Z" :
                "M144 206 80 86 187 148 333 101 485 46 433 161 497 149 438 225 400 313 284 388 162 404 71 355 61 287 126 262Z",skin)
            +(female ? path("M342 172Q455 184 552 106L520 220 557 212 509 311 528 326 426 387 365 318Z","#d3834b")
                +path("M408 228 510 162M431 278 514 241M411 316 490 333","none","#88452f",8) : "")
            +path(female ? "M99 348 221 351 323 317Q239 405 168 399Z" :
                "M78 342 215 352 332 307 264 376 159 399Z","#d1cb83")
            +path(female ? "M114 313 126 308M184 321 260 308M317 266 343 241M329 285 355 264" :
                "M84 307 98 303M163 325 253 311M317 266 357 238M333 288 369 264","none","#305a3e",9)
            +eyes("#f7ca4b",22,23)
            +path("M128 212 198 239M240 229 331 185","none")
            +path("M134 347 159 349 147 375ZM217 351 244 342 234 372Z","#fff0c1",ink,4)};
    }
    case "machine":
    case "ipc": {
        const skin = "#81939a", glow = pair("#9ae5d2","#e4a2ff");
        return {label:"СПУ",skin,svg:
            path(female ? "M104 202Q97 137 161 119L347 87Q442 79 451 169L438 292Q416 371 315 393L205 404Q137 409 117 343Z" :
                "M89 182 133 113 405 84 459 137 449 326 369 382 145 410 90 361Z",skin)
            +path(female ? "M121 222Q119 190 155 185L316 158Q349 155 350 199L359 284Q351 334 310 346L194 370Q145 379 137 344Z" :
                "M109 199 340 159 357 319 331 348 135 373 109 344Z","#18212e")
            +(female ? path("M430 274 493 358 457 348 468 409 393 336Z",glow) : "")
            +path(female ? "M142 241 164 249 168 271M288 214 273 228 277 252M197 313Q220 342 252 300" :
                "M160 245 166 278M272 225 278 258M191 316 218 324 253 306","none",glow,14)
            +path("M372 176 419 169M374 196 421 189M202 384 277 374","none",ink,7)};
    }
    case "pluvian": {
        const skin = pair("#b1abdb","#9daedd");
        return {label:female ? "Плувийка" : "Плувиец",skin,svg:
            (female ? path("M130 155Q61 302 81 426L158 387 181 234 354 201 301 424 374 392 446 431Q487 310 408 140Z",pair("#eee2d5","#403953")) : "") +
            path(base,skin)
            +path("M152 287 25 171 132 217M334 221 572 107 454 244 349 289",skin)
            +path("M367 237 505 159 421 235Z","#756d9e","none")
            +path("M130 236Q75 77 246 61Q451 21 424 211L352 269 321 164 215 211 234 170Z",pair("#eee2d5","#403953"))
            +(female ? path("M320 167Q348 246 315 370Q401 322 364 211Z",pair("#eee2d5","#403953")) : "")
            +eyes("#82d9ff",15,19)
            +path("M218 261 192 309 218 311M199 353Q236 365 274 336","none",ink,7)};
    }
    case "skrell": {
        const skin = pair("#8ecbc9","#aca7de");
        return {label:"Скрелл",skin,svg:
            path(female ? "M144 166C-4 293 136 341 42 420Q149 435 161 267M345 113C514 89 473 361 563 363Q497 432 434 328Q465 437 392 460L341 333Z" :
                "M141 171Q56 250 79 407Q162 359 170 258M358 122Q505 146 520 399L438 346Q450 410 412 441L337 321Z",skin)
            +path("M116 232C120 16 427 7 410 207Q389 337 251 414Q129 386 116 232Z",skin)
            +path(female ? "M324 172C302 291 412 359 294 442Q448 431 385 182" :
                "M325 171Q311 344 376 401Q420 281 381 190",skin)
            +(female ? path("M94 342 129 359M344 371 395 388M473 346 506 323","none","#ffd17b",13) : "")
            +eyes(ink,22,37)
            +path("M200 352 250 345M171 192 210 184","none",ink,7)};
    }
    case "diona":
    case "dionaea": {
        const skin = "#8c7442";
        return {label:"Диона",skin,svg:
            path(base,skin)
            +path(female ? "M130 296Q65 268 50 169L175 198 231 111 267 203Q384 62 526 171Q480 245 367 265Q353 375 245 407L214 318 153 405Z" :
                "M141 322 63 253 124 258 71 140 170 200 217 130 264 200 354 86 336 193 486 122 365 281 326 359 278 407 216 316 187 411Z","#526833")
            +path("M121 205 174 293 175 376M318 183 251 286 266 395M359 274 309 329","none","#b59a5e",16)
            +eyes("#ffc445",22,22)
            +path("M139 163Q39 162 40 70Q127 76 139 163ZM395 196Q506 188 510 75Q420 89 395 196Z","#91ac53")
            +(female ? path("M377 305Q492 327 496 415Q410 411 377 305ZM356 307Q421 388 354 450Q302 389 356 307Z","#88a748")
                +'<g transform="translate(-30 50)">'+path("M105 201C45 197 27 136 84 143C77 82 143 89 144 150C202 147 194 204 142 200C132 263 70 256 105 201Z","#e77751",ink,6)
                +'<circle cx="114" cy="176" r="20" fill="#ffdb68" stroke-width="6"/></g>' : "")};
    }
    case "vox": {
        const skin = "#7e964e";
        return {label:"Вокс",skin,svg:
            path(female ? "M160 192Q244 50 535 46L430 125 546 109 413 217 527 207 376 301Z" :
                "M160 192 110 40 240 115 255 9 347 99 491 37 422 137 547 106 424 221 528 210 377 301Z","#a35130")
            +path("M141 251Q167 78 390 143L411 295 298 407 263 372 213 421 164 337Z",skin)
            +path(female ? "M213 258Q62 246 30 362Q88 349 171 338L251 302Z" :
                "M210 249Q47 252 50 395L174 349 262 303Z","#c6ad62")
            +path(female ? "M58 337 186 308" :
                "M69 360 195 309","none")
            +(female ? path("M342 319Q452 337 534 265Q499 372 364 373Q425 395 473 376Q413 447 331 394Z","#d57a42") : "")
            +'<circle cx="257" cy="235" r="44" fill="#db7b35"/><circle cx="250" cy="236" r="21" fill="#101c26"/><circle cx="241" cy="227" r="7" fill="#fff" stroke="none"/>'};
    }
    default: return null;
    }
}

// Keep the same hat, mask, headset and collar anchors for both human bases.
function femalePortraitHead(skin, hair, variant, plain) {
    const styles = [
        "M128 159Q68 256 88 395L166 416 197 335 335 317 330 439 450 401Q513 90 339 74Q195 37 128 159Z",
        "M108 207Q69 83 247 68Q420 33 444 158C551 115 572 232 523 266Q501 309 563 391Q432 368 433 256L345 371 172 374Q75 343 108 207Z",
        "M111 208Q57 71 257 69Q438 24 460 215Q447 359 495 397Q387 445 317 387L162 414Q55 393 98 321Z"
    ];
    const fringe = [
        "M116 289Q63 137 168 94L335 77 446 176 392 351 338 281 319 148Q256 207 147 212Z",
        "M125 285Q71 112 193 85L338 66 426 160 374 332 341 229 294 153Q192 179 147 239Z",
        "M130 306Q54 117 213 84L365 76 431 176 370 346Q305 270 305 155Q237 233 130 214Z"
    ];
    const style = variant % styles.length;
    return `<path fill="${hair}" d="${styles[style]}"/>
        <path fill="${skin}" d="M138 197Q192 100 325 118L388 178 359 310Q344 362 239 411Q218 419 199 401L153 353 133 292Z"/>
        <path stroke="none" fill="#71382f" opacity=".3" d="M305 126 382 180 354 310 319 351 242 403 302 338 330 243Z"/>
        <path fill="${hair}" d="${fringe[style]}"/>
        <path fill="none" stroke="#f4c693" stroke-width="5" d="M344 174Q385 241 354 302"/>
        ${plain ? `<path fill="none" d="M151 232Q172 213 203 230M250 220Q285 193 312 211" stroke-width="8"/>
        <path fill="#101c26" stroke-width="5" d="M146 245 200 253Q161 270 146 245ZM251 248 314 225Q302 253 251 248Z"/>
        <path d="M178 255V267M281 244V257" stroke-width="15"/>
        <path d="M213 271 198 307 217 309" fill="none" stroke-width="6"/>
        <path fill="#a43436" stroke="#902e31" stroke-width="4" d="M198 348 219 342 230 345 241 339 268 335Q234 374 198 348Z"/>` : ""}
    `;
}

function personnelPortrait(ckey, report = {}, notes = [], print = {}) {
    let hash = 0;
    for (const c of (ckey || "").toLowerCase().replace(/[^a-z0-9]/g, "")) {
        hash = (Math.imul(hash, 31) ^ c.charCodeAt(0)) >>> 0;
    }
    const {kind, machine, accent, hat, face, collar, effects, shoulder, head, female} = personnelCostume(hash, report, notes, print);
    const variant = (hash ^ (hash >>> 12)) >>> 0;
    // Large flat shapes leave room for the costume and ranking details.
    const skies = [
        ["#344955", '<circle cx="131" cy="165" r="99" fill="#e6c995"/>'],
        ["#af6552", '<path d="M0 325 600 150V600H0Z" fill="#754451"/>'],
        ["#3b6663", '<circle cx="462" cy="147" r="188" fill="#80a694"/>'],
        ["#dbc099", '<path d="M0 356 600 246V600H0Z" fill="#ae7954"/>'],
        ["#40415c", '<path d="M0 0H142V600H0Z" fill="#696581"/>'],
        ["#284759", '<circle cx="321" cy="327" r="264" fill="#527886"/>'],
        ["#a9b7af", '<path d="M0 0H360L0 331Z" fill="#dfd6b8"/>'],
        ["#783e40", '<circle cx="115" cy="339" r="227" fill="#ba6050"/>'],
    ];
    const [background, sky] = skies[variant % skies.length];
    const gear = {
        detective:
        `<path fill="#0c1922" stroke="#e5c590" stroke-width="5" d="M141 174 176 43Q227 13 313 38L403 32 472 170Z"/>
        <path fill="#94432b" d="M165 78 184 48 245 37 309 48 244 52Z"/>
        <path fill="#be4932" d="M151 128 442 96 456 127 144 163Z"/>
        <path fill="#0a151d" stroke="#efc891" stroke-width="5" d="M42 207Q75 165 296 136T568 135Q487 135 329 170T42 207Z"/>`,
        signal: `<g stroke="#101c23" stroke-width="9" stroke-linejoin="round">
            <path d="M458 311Q532 315 538 478" fill="none" stroke="#c64329" stroke-width="31"/>
            <path fill="#b63722" d="M447 229Q524 199 532 261L550 367 529 397 483 387 480 350 501 327 490 286 455 290Z"/>
            <path d="M462 244 488 241Q510 239 509 264" fill="none" stroke="#f99560"/>
            <path fill="#f7d9a4" d="M501 453 462 404 458 336 493 291 526 289 572 333 572 403 550 453Z"/>
            <path fill="#314552" d="M462 348 503 316 555 334 572 403 543 434 491 407Z"/>
            <path d="M474 366 511 341 552 353M480 391 518 370 556 381" fill="none"/>
            <path fill="#0e1a21" d="M472 431 576 404 611 601H453Z"/>
        </g>`,
        orbit: `<path d="M459 226 507 62M481 242 555 153" stroke="#efd9aa" stroke-width="6"/>
        <circle cx="508" cy="59" r="10" fill="#f85130"/>
        <path fill="#ce5032" d="M162 258 368 221 336 261 158 278Z"/>
        <path fill="#fff0ba" d="M163 258 358 227 277 248Z"/>`
    }[kind] || hat;
    // Broad silhouettes and flat shadows keep the ID readable at thumbnail size.
    const skin = head?.skin || ["#f3bc87","#e29d71","#be7854","#ffdaaa"][(hash >>> 4) % 4];
    const hair = ["#30262b","#713b2a","#192937","#75412d"][(hash >>> 7) % 4];
    const plain = !["clown","mime","bot","shadow","nuke","greyling","alien","spider","vampire","vox","ninja","science"].includes(kind);
    const fullCostume = machine || kind === "cult" || kind === "alien";
    const stage = kind === "mime" || kind === "clown";
    const suit = "M8 611Q22 477 99 448L221 397 366 354 526 434Q584 459 610 610Z";
    const fringe = [
        "Q260 204 152 200", "L275 228 256 177 198 220 205 183 152 200",
        "Q245 118 202 181L152 176", "Q270 236 235 197Q184 232 152 200"
    ][(variant >>> 2) % 4];
    const brows = ["M159 238 199 234M254 230 308 216","M160 221 201 237M254 231 308 205",
        "M159 232Q180 207 200 227M252 215Q282 194 307 212"][variant % 3];
    const smile = (hash & 1) ? "M204 350Q244 370 281 336" : "M210 352 276 344";
    const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="600" height="600" viewBox="0 0 600 600">
    <defs>
        ${stage ? `<clipPath id="shirt"><path d="${suit}"/></clipPath>` : ""}
        <path id="star" fill="#ffebba" d="M0-17 3-3 15 0 3 3 0 17-3 3-15 0-3-3Z"/>
    </defs>
    <rect width="600" height="600" fill="${background}"/>${sky}
    ${fullCostume ? "" : `<g stroke="#101c26" stroke-width="10" stroke-linejoin="round" stroke-linecap="round">
        ${stage ? `<path fill="#fff2d7" d="${suit}"/>
        <g clip-path="url(#shirt)">
            <path stroke="${kind === "mime" ? "#111921" : "#d73024"}" stroke-width="34" d="M0 411H600M0 477H600M0 543H600M0 609H600"/>
            <path stroke="${accent}" stroke-width="35" d="M117 421 132 621M389 393 365 624"/>
            <path stroke="#ffcb72" d="M110 551H152M356 551H398"/>
        </g>` : `<path fill="#223947" d="${suit}"/>
        <path fill="${accent}" d="M341 365 525 430 555 466 404 445 362 524 300 610H184L221 459ZM29 511 86 452 174 416 111 495Z"/>
        <path fill="${skin}" d="M218 351V438L264 495 372 401 369 291Z"/>
        <path fill="#101c26" d="M221 372 352 317 226 445Z"/>
        <path fill="#f6dbac" d="M165 414 208 387 264 487 371 365 423 402 324 533 263 496 184 514Z"/>
        <path fill="#101c26" d="M231 503 263 485 293 506 260 539 278 609H193L237 535Z"/>`}
        ${head?.svg || (female ? femalePortraitHead(skin, hair, variant, plain) : `<path fill="${hair}" d="M155 252Q63 65 269 64Q515 24 454 303L367 354 286 167Z"/>
        <path fill="${skin}" d="M146 199Q168 120 305 122L393 179 381 318 318 389 231 418 165 381 137 301Z"/>
        <path stroke="none" fill="#71382f" opacity=".34" d="M303 127 393 184 375 312 314 383 237 411 301 356 344 220Z"/>
        <path fill="${hair}" d="M147 230Q72 161 149 111L210 67 362 66 445 146 430 289 368 307 355 220 308 153${plain ? fringe : "Q260 204 152 200"}Z"/>
        <path fill="none" stroke="#f3bd82" stroke-width="6" d="M153 176Q239 176 299 123"/>
        ${plain ? `<path d="${brows}" stroke-width="14"/>
        <path d="M182 259V270M280 251V263" stroke-width="16"/>
        <path d="M216 264 192 306 216 311" fill="none" stroke-width="7"/>
        ${variant & 64 ? '<path stroke="#934f38" stroke-width="6" d="M168 297h1m9 -7h1m96 2h1m11 -7h1m8 10h1"/>' : ""}
        <path d="${smile}" fill="none" stroke-width="8"/>` : ""}
        `)}
        <path fill="#263946" d="M366 233 384 201 428 193 453 212 457 274 427 305 391 309 375 290Z"/>
        <path fill="${accent}" stroke-width="6" d="M379 234 393 217 432 211 438 262 407 278 388 269Z"/>
        <path d="M398 238 419 232M401 253 422 247" stroke-width="7"/>
    </g>`}
    ${gear}${face}${collar}${effects}${shoulder}
    </svg>`;
    return "data:image/svg+xml;charset=utf-8," + encodeURIComponent(svg);
}

// Keep descriptions in the page, outside the image used by the PNG exporter.
// Only predefined labels go on the print. The original ranking stays in the tooltip.
function personnelStamp(rank, kind) {
    const red = "#992e28", blue = "#214e71", green = "#186052", purple = "#663965";
    const marks = [
        [/клиент Морга/, "В МОРГ", red], [/криосна/, "ЗАМОРОЖЕН", blue],
        [/Губка для урона/, "ПОМЯТ", red], [/Контракты/, "ЗАКАЗАН", red],
        [/Генокрада/, "ПОГЛОЩЁН", purple], [/Корреспондент/, "ФАКС ПРИНЯТ", blue],
        [/интеркома/, "В ЭФИРЕ", blue], [/Аплинке/, "КОНТРАБАНДА", red],
        [/фраги/, "ОПАСЕН", red], [/Гладиатор/, "ПОСЛЕ ГОНГА", red],
        [/чек смены/, "ОПЛАЧЕНО", green], [/конца смены/, "ДО ПОБЕДЫ", green],
        [/рольках/, "ВЕРБУЕТСЯ", purple], [/Универсал/, "ВСЕ ДОСТУПЫ", blue],
        [/Работяга/, "БЕЗ ОТПУСКА", blue], [/Посещаемость/, "БЕЗ ПРОГУЛОВ", green],
        [/выживаемост/, "ЕЩЁ ЖИВ", green], [/Медали и ачивки/, "К НАГРАДЕ", purple],
        [/Винрейт/, "ПЛАН УДАЛСЯ", red], [/Прирост MMR/, "НА ВЗЛЁТЕ", green],
        [/Глобальный рейтинг/, "ПО РЕЙТИНГУ", purple], [/целей Синдиката/, "ИСПОЛНЕНО", red],
        [/vox|вокс/i, "ДОБЫЧА", purple], [/культ|cult/i, "ДАР НАР-СИ", red],
        [/^Роль:/, "ВНЕДРЁН", red], [/^Отдел:/, "НА БАЛАНСЕ", blue],
        [/^Должность:/, "В ШТАТЕ", blue]
    ];
    const mark = rank && marks.find(([pattern]) => pattern.test(rank.title));
    if (mark) return {label: mark[1], color: mark[2], rank};
    const fallback = {
        clown: ["ХОНК!", red], mime: ["БЕЗ СЛОВ", blue], cult: ["ДАР НАР-СИ", red],
        doctor: ["ГОДЕН", green], chef: ["ПРОЖАРЕНО", red], detective: ["УЛИКА", blue],
        engineer: ["ПОД ТОКОМ", red], wizard: ["ЗАКОЛДОВАН", purple],
        cargo: ["ПОЛУЧЕНО", green], garden: ["ВЫРАЩЕНО", green]
    };
    const [label, color] = fallback[kind] || ["СЕКРЕТНО", red];
    return {label, color};
}

function setPortraitHint(element, notes) {
    bootstrap.Tooltip.getInstance(element)?.dispose();
    element.onkeydown = null;
    element.onpointerup = null;
    element.removeAttribute("tabindex");
    element.classList.remove("portrait-help");
    if (!notes.length) return;
    element.tabIndex = 0;
    element.classList.add("portrait-help");
    const tip = new bootstrap.Tooltip(element, {
        title: notes.join("\n"),
        trigger: "hover focus",
        placement: "left",
        container: document.body,
        customClass: "portrait-legend",
        animation: false,
        html: false,
    });
    element.onpointerup = event => {
        if (event.pointerType === "touch") element.focus({preventScroll: true});
    };
    element.onkeydown = event => {
        if (event.key === "Escape") tip.hide();
    };
}

function showPersonnelPortrait(image, ckey, report, preview) {
    const notes = [];
    const print = {};
    image.src = personnelPortrait(ckey, report, notes, print);
    const {label, color, rank} = print.stamp;
    image.parentElement.dataset.stamp = label;
    image.parentElement.style.setProperty("--stamp-ink", color);
    if (rank) {
        const reason = `${rank.title} · #${rank.rank}`;
        const existing = notes.findIndex(note => note.endsWith(" — " + reason));
        if (existing >= 0) notes[existing] += ` · штамп «${label}»`;
        else notes.push(`Штамп «${label}» — ${reason}`);
    }
    image.alt = notes[0];
    setPortraitHint(image.parentElement, notes);
    if (preview) setPortraitHint(preview, notes);
}

function cyborgChassis() {
    return `<g id="cyborg-chassis" stroke="#101c26" stroke-width="11" stroke-linejoin="round">
    <path fill="#46667b" d="M0 610V510L68 434 228 390H367L535 440 610 520V610Z"/>
    <path fill="#f6ac39" d="M0 573V499L65 428 151 420 95 554ZM601 573V499L531 428 450 420 508 554Z"/>
    <path fill="#162735" d="M173 360H409V463L307 523 173 459Z"/>
    <path fill="#c3d6d5" d="M98 612 118 481 281 541 454 473 493 612"/>
    <path stroke-width="15" d="M203 569h119m-119 25h119M442 191l27-132"/>
    <circle cx="469" cy="59" r="19" fill="#ff6645"/>
    <g transform="rotate(-7 295 270)">
    <path fill="#526d7b" d="M79 179H508V335H79Z"/>
    <path fill="#c6d9d9" d="M110 161 181 86H383L467 149V332L388 423H174L110 337Z"/>
    <path fill="#708c9c" d="M346 93 395 168 385 323 344 417H390L467 332V149L383 86Z"/>
    <path fill="#ffb439" d="M191 86H267L246 149H153Z"/>
    <path fill="#142232" d="M96 191 371 164 432 204 396 305 146 332 96 285Z"/>
    <path stroke="#ba3529" stroke-width="48" d="M130 251 375 226"/>
    <path stroke="#ff9563" stroke-width="19" d="M130 251 375 226"/>
    <circle cx="224" cy="241" r="26" fill="#fff4bd" stroke="#ff5829"/>
    <path d="M184 354v38m29-42v42m29-44v44m29-47v47"/>
    <circle cx="450" cy="262" r="51" fill="#efac42"/><circle cx="450" cy="262" r="24" fill="#567487"/>
    </g></g>`;
}

function stationCore(light, malfunction) {
    return `<g id="station-core" stroke="#101c26" stroke-width="12" stroke-linejoin="round">
    <path fill="none" stroke-width="34" d="M182 129Q58 123 82-20M400 123Q548 98 498-21M143 393Q-9 388 39 620M451 400Q589 405 564 620"/>
    <path fill="#344f65" d="M98 607V471L160 403H440L502 471V607"/>
    <path fill="#94acb9" d="M59 137 111 83H483L535 137V403L482 458H111L59 403Z"/>
    <rect fill="#162839" x="94" y="118" width="405" height="303" rx="42"/>
    <rect fill="#061724" stroke="${light}" stroke-width="6" x="118" y="144" width="357" height="249" rx="55"/>
    <g stroke="${light}">
    <path fill="none" d="M150 267Q295 ${malfunction ? 159 : 90} 443 267Q295 445 150 267Z"/>
    <circle cx="296" cy="267" r="65" fill="#102939"/>
    <circle cx="296" cy="267" r="32" fill="${light}"/>
    <path d="M205 55V83M246 55V83M287 55V83M328 55V83M369 55V83"/>
    ${malfunction ? '<path d="M137 211h112m83 95h129m-93 22h46M205 346h70"/>' : ""}
    </g>
    <circle cx="281" cy="250" r="13" fill="white" stroke="none"/>
    <path stroke-width="19" d="M150 507H441M150 552H441"/>
    <path stroke="${light}" d="M156 507h49m10 0h30m-89 45h30"/>
    </g>`;
}
