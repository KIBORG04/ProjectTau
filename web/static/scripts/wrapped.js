(function () {
    "use strict";

    const MONTHS_RU = ["Янв", "Фев", "Мар", "Апр", "Май", "Июн", "Июл", "Авг", "Сен", "Окт", "Ноя", "Дек"];
    const MONTHS_RU_GEN = [
        "января", "февраля", "марта", "апреля", "мая", "июня",
        "июля", "августа", "сентября", "октября", "ноября", "декабря",
    ];
    const MONO_FONT = "ui-monospace, Consolas, 'Liberation Mono', monospace";

    function fmtDayMonthRu(isoDate) {
        const raw = String(isoDate || "").trim();
        const m = /^(\d{4})-(\d{2})-(\d{2})/.exec(raw);
        if (!m) return raw;
        const monthIdx = parseInt(m[2], 10) - 1;
        const day = parseInt(m[3], 10);
        if (monthIdx < 0 || monthIdx > 11 || day < 1 || day > 31) return raw;
        return `${day} ${MONTHS_RU_GEN[monthIdx]}`;
    }

    function roundDateLink(roundId, isoDate, fallbackLabel = "смена") {
        const label = fmtDayMonthRu(isoDate);
        const id = Number(roundId) || 0;
        if (id > 0) {
            return `<a class="wrapped-link" href="/round/${id}" title="Открыть раунд">${esc(label || fallbackLabel)}</a>`;
        }
        return label ? esc(label) : "";
    }

    function makeFeedSeed() {
        try {
            if (window.crypto && typeof window.crypto.randomUUID === "function") {
                return window.crypto.randomUUID();
            }
        } catch { /* ignore */ }
        return `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 10)}`;
    }
    const ARCHIVAL_INK = {
        blue: "#1c587f",
        teal: "#246c68",
        green: "#2f6949",
        amber: "#9b6520",
        stamp: "#943746",
        crimson: "#b32d32",
        violet: "#6d4a8a",
        steel: "#5a6e7d",
    };
    const DAMAGE_INK = ["#b52b3b", "#c45d18", "#2b7a4b", "#1b6599", "#794299", "#1f7a75"];

    const state = {
        year: 2026,
        newestYear: 2026,
        mode: "server", // "server" | "player" | "ratings"
        ckey: "",
        chars: [],
        discoveredChars: [],
        serverData: null,
        playerData: null,
        heatmapMapKey: "box",
        heatmapMode: "deaths",        // "deaths" | "explosions" | "emps"
        heatmapSubFilter: "all",      // "all" | "antags" | "sec" | "heavy"
        heatmapStyle: "heat",         // "heat" | "tiles"
        heatmapShowPins: true,
        heatmapActiveHotspot: -1,
        playerHeatmapMapKey: "",
        playerHeatmapActiveHotspot: -1,
        charts: {},
        nanomapCache: {},
        mapTilesManifest: null,
        phraseDeck: [],
        srvPhrasesFeed: {
            year: 0,
            seed: "",
            fetchOffset: 0,
            cursorOffset: 0,
            total: 0,
            hasMore: true,
            buffer: [],
            seenIds: new Set(),
            shownCount: 0,
            hasPersistedState: false,
            loading: false,
            reqSeq: 0,
        },
        srvAnnounces: {
            year: 0,
            kind: "all",              // "all" | "fax" | "centcomm" | "station"
            seed: "",
            fetchOffset: 0,
            cursorOffset: 0,
            total: 0,
            allCount: 0,
            announcesCount: 0,
            faxesCount: 0,
            centcommCount: 0,
            hasMore: true,
            buffer: [],
            currentBatch: [],
            seenIds: new Set(),
            shownCount: 0,
            hasPersistedState: false,
            loading: false,
            reqSeq: 0,
        },
        renderedQuoteBatches: { srv: [], plr: [], rtg: [] },
        lastQuoteTapes: { srv: [], plr: [], rtg: [] },
        lastRatingsPhrasesKey: "",
        srvAwardsFilter: "all",
        srvAwardsQuery: "",
        banJobsMode: "single",
        libBooksTab: "featured",
        playerPhraseDeck: [],
        playerPhraseReqSeq: 0,
        ratings: {
            pageCache: new Map(),     // key: `${year}:${apiKind}:${order}:${offset}:${limit}` -> response JSON
            pageInflight: new Map(),  // key: `${year}:${apiKind}:${order}:${offset}:${limit}` -> Promise
            pageErrors: {},           // key: `${year}:${apiKind}:${order}:${offset}:${limit}` -> string
            reqSeq: 0,
            sectionReqSeq: { phrases: 0, awards: 0, announces: 0 },
            yearLoaded: 0,
            phrasesPolarity: "top",
            phrasesPage: 1,
            awardsFilter: "all",
            awardsPolarity: "top",
            awardsPage: 1,
            announcesPolarity: "top",
            announcesPage: 1,
        },
        playerAnnounces: {
            expanded: false,
            kind: "all",
            items: [],
            offset: 0,
            total: 0,
            announcesCount: 0,
            faxesCount: 0,
            hasMore: false,
            loading: false,
            error: "",
            reqSeq: 0,
        },
        recalcTimer: null,
    };

    const STATION_CROP_BOUNDS = {
        box: { x: 44, y: 176, size: 780 },
        gamma: { x: 56, y: 74, size: 896 },
        falcon: { x: 185, y: 215, size: 750 },
        prometheus: { x: 145, y: 155, size: 700 },
    };

    const STATION_FALLBACK_MAP_URLS = {
        box: "/web/static/images/nanomap_exodus_1.png",
        gamma: "/web/static/images/nanomap_gamma_1.png",
        falcon: "/web/static/images/nanomap_falcon_1.png",
        prometheus: "/web/static/images/nanomap_prometheus_1.png",
    };

    const srvCam = createHeatmapCam("srv");
    const plrCam = createHeatmapCam("plr");
    const qmdCam = createHeatmapCam("qmd");
    const mapTileCache = typeof createTileImageCache === "function" ? createTileImageCache(160) : null;
    let srvRedrawRaf = 0;
    let plrRedrawRaf = 0;
    let quoteMapRedrawRaf = 0;
    let qmdRedrawRaf = 0;
    let quoteMapResizeTimer = 0;
    const qmdState = { scope: "", quote: null, year: 0 };

    function activeTileMap(mapKey, year) {
        if (typeof resolveTileMapFromManifest !== "function" || !state.mapTilesManifest) return null;
        return resolveTileMapFromManifest(state.mapTilesManifest, mapKey, year);
    }

    function activeProjection(tileMap) {
        if (typeof createMapProjection === "function") {
            return createMapProjection(!!tileMap);
        }
        return {
            isTiled: false,
            tileLeft: tx => tx * 4 - 5,
            tileTop: ty => 1025 - ty * 4,
            tileCenterX: tx => tx * 4 - 3,
            tileCenterY: ty => 1027 - ty * 4,
            toTileX: mx => Math.max(1, Math.min(255, Math.floor((mx + 5) / 4))),
            toTileY: my => Math.max(1, Math.min(255, Math.floor((1029 - my - 1e-6) / 4))),
            blastX: tx => tx - 0.75,
            blastY: ty => 256.75 - ty,
        };
    }

    function scheduleSrvMapRedraw() {
        if (srvRedrawRaf) return;
        srvRedrawRaf = requestAnimationFrame(() => {
            srvRedrawRaf = 0;
            if (state.serverData?.heatmap) {
                drawServerHeatmapFrame(getServerHeatmapViewData(state.serverData.heatmap));
            }
        });
    }

    function schedulePlrMapRedraw() {
        if (plrRedrawRaf) return;
        plrRedrawRaf = requestAnimationFrame(() => {
            plrRedrawRaf = 0;
            if (state.playerData?.deaths) {
                const pm = getActivePlayerDeathMap(state.playerData.deaths);
                if (pm.points?.length) {
                    drawPlayerDeathMapFrame(pm.points, pm.image_url, pm.title, pm.map_key, getPlayerDeathMapHotspots(pm));
                }
            }
        });
    }

    function formatTileMapMeta(tileMap) {
        if (!tileMap) return "";
        const parts = ["Рендер из исходников TauCetiClassic"];
        if (tileMap.date) parts.push(tileMap.date);
        if (tileMap.commit) parts.push(`#${tileMap.commit}`);
        return parts.join(" · ");
    }

    function drawBaseMapLayer(ctx, cam, img, tileMap, onTileLoaded) {
        ctx.fillStyle = "#050a10";
        ctx.fillRect(0, 0, 1024, 1024);

        ctx.save();
        ctx.imageSmoothingEnabled = !!tileMap && cam.viewSize > 512;
        ctx.drawImage(img, cam.viewX, cam.viewY, cam.viewSize, cam.viewSize, 0, 0, 1024, 1024);
        ctx.restore();

        if (!tileMap || !mapTileCache || typeof chooseTileZoomLevel !== "function" || typeof visibleTileRange !== "function") {
            return;
        }
        const targetZ = chooseTileZoomLevel(cam.viewSize, tileMap.maxZoom);
        if (targetZ < 1) return;

        const scale = 1024 / cam.viewSize;
        const drawZoomLevel = (z, requestMissing) => {
            const range = visibleTileRange(cam.viewX, cam.viewY, cam.viewSize, z);
            for (let ty = range.ty0; ty <= range.ty1; ty++) {
                for (let tx = range.tx0; tx <= range.tx1; tx++) {
                    if (!tileMap.hasTile(z, tx, ty)) continue;
                    const url = tileMap.tileUrl(z, tx, ty);
                    const ready = mapTileCache.getReady(url);
                    if (ready) {
                        const x0 = Math.round((tx * range.span - cam.viewX) * scale);
                        const y0 = Math.round((ty * range.span - cam.viewY) * scale);
                        const x1 = Math.round(((tx + 1) * range.span - cam.viewX) * scale);
                        const y1 = Math.round(((ty + 1) * range.span - cam.viewY) * scale);
                        const dw = x1 - x0;
                        const dh = y1 - y0;
                        if (dw <= 0 || dh <= 0) continue;
                        ctx.save();
                        ctx.imageSmoothingEnabled = dw < tileMap.tileSize;
                        ctx.drawImage(ready, x0, y0, dw, dh);
                        ctx.restore();
                    } else if (requestMissing) {
                        mapTileCache.request(url, onTileLoaded);
                    }
                }
            }
        };

        // Progressive LOD: paint cached parent tiles first so zooming never flashes blurry z=0.
        if (targetZ > 1) {
            drawZoomLevel(targetZ - 1, false);
        }
        drawZoomLevel(targetZ, true);
    }

    const rootEl = document.getElementById("wrapped-app");
    if (!rootEl) return;

    function esc(str) {
        if (str === null || str === undefined) return "";
        return String(str)
            .replace(/&/g, "&amp;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;")
            .replace(/"/g, "&quot;")
            .replace(/'/g, "&#39;");
    }

    function fmtNum(n) {
        return Number(n || 0).toLocaleString("ru-RU");
    }

    const decFmt = new Intl.NumberFormat("ru-RU", { maximumFractionDigits: 2 });

    function fmtDec(n, digits) {
        const v = Number(n || 0);
        if (!Number.isFinite(v)) return "0";
        if (digits !== undefined) {
            return v.toLocaleString("ru-RU", { minimumFractionDigits: digits, maximumFractionDigits: digits });
        }
        return decFmt.format(v);
    }

    function fmtPct(n, digits) {
        return `${fmtDec(n, digits)}%`;
    }

    function fmtRuDecimals(str) {
        if (str === null || str === undefined) return "";
        return String(str).replace(/(^|[^\d.])(\d+)\.(\d+)(?!\d|\.\d)/g, "$1$2,$3");
    }

    function pluralRu(n, one, few, many) {
        const abs = Math.abs(Math.trunc(Number(n) || 0));
        const mod100 = abs % 100;
        const mod10 = abs % 10;
        let form = many;
        if (mod10 === 1 && mod100 !== 11) {
            form = one;
        } else if (mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14)) {
            form = few;
        }
        return `${fmtNum(n)} ${form}`;
    }

    const ROMAN_NUMERALS = ["I", "II", "III", "IV", "V", "VI", "VII", "VIII", "IX", "X"];

    function dottedRow(keyHtml, valHtml, valCls = "") {
        const cls = valCls ? ` ${valCls}` : "";
        return `<div class="dotted-row">
            <span class="dotted-key">${keyHtml}</span>
            <span class="dotted-leader" aria-hidden="true"></span>
            <span class="dotted-val${cls}">${valHtml}</span>
        </div>`;
    }

    function crtKvRow(keyHtml, valHtml, valCls = "") {
        const cls = valCls ? ` ${valCls}` : "";
        return `<div class="crt-kv-row">
            <span>${keyHtml}</span>
            <span class="crt-dots" aria-hidden="true"></span>
            <span class="crt-kv-val${cls}">${valHtml}</span>
        </div>`;
    }

    function syncDossierToc() {
        const $toc = $("#dossier-toc");
        const containerId = state.mode === "server"
            ? "#server-dashboard"
            : (state.mode === "ratings" ? "#ratings-dashboard" : "#player-dashboard");
        const container = document.querySelector(containerId);
        if (!container || container.classList.contains("d-none")) {
            $toc.addClass("d-none").empty();
            return;
        }
        const sections = Array.from(container.querySelectorAll("section.dossier-case:not(.d-none)"));
        if (!sections.length) {
            $toc.addClass("d-none").empty();
            return;
        }
        let html = "";
        sections.forEach((sec, idx) => {
            const num = String(idx + 1).padStart(2, "0");
            const roman = ROMAN_NUMERALS[idx] || String(idx + 1);
            const codeEl = sec.querySelector("[data-case-code]");
            if (codeEl) {
                codeEl.textContent = `ДЕЛО ${roman}`;
            }
            const title = sec.dataset.tocTitle || `Дело ${roman}`;
            html += `<a class="dossier-toc-tab" href="#${esc(sec.id)}"><span class="toc-num">${num}</span><span>${esc(title)}</span></a>`;
        });
        if (!$("#poster-section").hasClass("d-none")) {
            html += `<a class="dossier-toc-tab toc-poster-tab" href="#poster-section"><span class="toc-num">PNG</span><span>ID-карта</span></a>`;
        }
        $toc.html(html).removeClass("d-none");
    }

    function formatTotalDaysFromHours(hours) {
        const h = Number(hours || 0);
        if (h >= 24) {
            return pluralRu(Math.round(h / 24), "день", "дня", "дней");
        }
        return `${fmtNum(h)} ч.`;
    }

    function postJSON(url, payload) {
        return $.ajax({
            url: url,
            method: "POST",
            contentType: "application/json; charset=utf-8",
            dataType: "json",
            data: JSON.stringify(payload || {}),
        });
    }

    function destroyChart(id) {
        if (state.charts[id]) {
            state.charts[id].destroy();
            delete state.charts[id];
        }
        const existing = Chart.getChart(id);
        if (existing) existing.destroy();
    }

    // Use the same hatch for a series or the individual damage types.
    function pencilPattern(ctx, tone) {
        const tile = document.createElement("canvas");
        tile.width = 36;
        tile.height = 12;
        const pen = tile.getContext("2d");
        pen.fillStyle = pen.strokeStyle = tone;
        pen.globalAlpha = 0.50;
        pen.fillRect(0, 0, 36, 12);
        pen.lineCap = "round";
        pen.globalAlpha = 0.9;
        pen.lineWidth = 1.35;
        pen.stroke(new Path2D("M-5 12q4-6 7-12M1 12q2-6 7-12M7 12q3-5 5-12M11 12q5-7 7-12M17 12q4-6 8-12M23 12q3-6 6-12M28 12q4-6 7-12M33 12q2-6 7-12"));
        pen.globalAlpha = 0.55;
        pen.lineWidth = 0.75;
        pen.stroke(new Path2D("m3 11 4-6m7 6 4-6m3 5 5-8m3 9 5-8"));
        return ctx.createPattern(tile, "repeat");
    }

    function renderInventory(ce, previousYear) {
        const number = new Intl.NumberFormat("ru-RU", {maximumFractionDigits: 2});
        const compare = previousYear && Object.values(ce.previous_per_shift || {}).some(n => n > 0);
        const items = [
            ["gem", "Добыто руды", "ore_mined"],
            ["box", "Отгружено ящиков", "stuff_shipped"],
            ["seedling", "Собрано урожая", "stuff_harvested"],
            ["utensils", "Приготовлено блюд", "meals_cooked"],
            ["bowl-food", "Съедено порций", "food_eaten"],
            ["flask", "Исследований", "research_done"],
            ["bolt", "Обесточиваний", "power_loss_events"],
            ["triangle-exclamation", "Событий", "events_endured"],
            ["face-grin", "Ударов по клоуну", "clown_abuse"],
            ["broom", "Не отмыто пятен", "mess_uncleaned"],
        ];
        const rows = items.filter(([, , key]) => Number.isFinite(ce.per_shift?.[key]) &&
            (ce.per_shift[key] > 0 || ce.previous_per_shift?.[key] > 0));
        $("#srv-inventory .sheet-col:first").toggleClass("d-none", !rows.length);
        $("#srv-economy-ledger").html(`<div class="inventory-row inventory-head"><span>Показатель</span>
            <span>За смену</span><span>За год</span>${compare ? `<span>К ${previousYear}</span>` : ""}</div>` +
            rows.map(([icon, title, key]) => {
                const rate = ce.per_shift[key];
                const previous = ce.previous_per_shift?.[key];
                let delta = "—";
                if (previous > 0) {
                    const change = Math.round((rate / previous - 1) * 1000) / 10;
                    const tone = change > 0 ? "delta-up" : change < 0 ? "delta-down" : "delta-flat";
                    delta = `<span class="delta-pill ${tone}" title="${previousYear} · ${number.format(previous)} за смену">${change > 0 ? "+" : ""}${number.format(change)}%</span>`;
                }
                const avg = rate > 0 && rate < .01 ? "&lt;0,01" : number.format(rate);
                return `<div class="inventory-row">
                    <span><i class="fa-solid fa-${icon}" aria-hidden="true"></i>${title}</span>
                    <b>${avg}</b><span>${fmtNum(ce[key])}</span>${compare ? `<span>${delta}</span>` : ""}
                </div>`;
            }).join(""));
    }

    // Compare logged radii, not an estimate of the tiles actually destroyed.
    function renderBlast(ce, example = false, preferCap = false, showStation = true) {
        const panel = $("#srv-blast").empty();
        const record = ce.blast;
        const typical = ce.median_blast;
        const b = example && typical ? typical : record;
        panel.toggleClass("d-none", !record);
        if (!record) return;
        // TauCetiClassic, explosions.dm (2026). Older builds and admin overrides
        // may use different limits. The log only contains pre-cap radii.
        const zones = [
            ["Разрушение", "dev", "#ff645e", 3],
            ["Тяжёлый урон", "heavy", "#ffb638", 7],
            ["Лёгкий урон", "light", "#65dcfc", 14],
        ];
        const canCap = zones.some(([, key,, limit]) => b[key] > limit);
        const capped = canCap && preferCap;
        const radius = (blast, key, limit) => capped ? Math.min(blast[key], limit) : blast[key];
        const mapped = !!b.image_url;
        const mapKey = mapped && typeof mapKeyFromMapName === "function" ? mapKeyFromMapName(b.map) : "";
        const tileMap = mapped && mapKey ? activeTileMap(mapKey, state.serverData?.year || state.year) : null;
        const proj = activeProjection(tileMap);
        const blastImgUrl = tileMap ? tileMap.overviewUrl : b.image_url;
        const outer = Math.max(...zones.map(([, key,, limit]) => radius(b, key, limit)), 1);
        const span = Math.max(20, outer * 2.18);
        const x = mapped ? proj.blastX(b.x) : 128;
        const y = mapped ? proj.blastY(b.y) : 128;
        // The inner, more destructive zone wins when multiple circles coincide.
        const rings = new Map();
        for (const [, key, color, limit] of [...zones].reverse()) {
            const r = radius(b, key, limit);
            if (r > 0) rings.set(r, color);
        }
        const circles = [...rings].map(([r, color]) =>
            `<circle cx="${x}" cy="${y}" r="${r}" fill="${color}" fill-opacity=".13" stroke="${color}" stroke-width="2" vector-effect="non-scaling-stroke"/>`).join("");
        const view = `${x - span/2} ${y - span/2} ${span} ${span}`;
        // A schematic has no station view, but keep the choice for the next mapped blast.
        const fit = mapped && showStation;
        const whole = "0 0 256 256";
        const cell = (blast, key, limit) => {
            const value = radius(blast, key, limit);
            return value > 0 ? fmtNum(value) : "—";
        };
        panel.html(`<div class="sheet-header">
            <div class="sheet-header-left"><span class="sheet-form-code">ВЗРЫВОТЕХНИКА</span>
            <h3 class="sheet-title">Рекордный взрыв</h3></div>
            ${roundDateLink(b.round_id, b.date)}
        </div>
        ${typical || canCap ? `<div class="blast-controls">
            ${typical ? `<div class="blast-switch" role="group" aria-label="Взрыв на карте">
                <button type="button" aria-pressed="${!example}" data-blast="record">Рекорд</button>
                <button type="button" aria-pressed="${example}" data-blast="median">Медианный</button>
            </div>` : ""}
            ${canCap ? `<label class="blast-cap" title="Ограничить радиусы до 3, 7 и 14 тайлов">
                <input type="checkbox" ${capped ? "checked" : ""}> С капом
            </label>` : ""}
        </div>` : ""}
        <div class="blast-layout">
            <div class="blast-map">
                <svg viewBox="${fit ? whole : view}" role="img" aria-label="Эпицентр и радиусы ${capped ? "со стандартным лимитом" : "из журнала"}">
                    ${mapped ? `<image href="${esc(blastImgUrl)}" width="256" height="256"/>` : ""}
                    ${circles}
                    <g transform="translate(${x} ${y}) scale(${fit ? 1 : span / 256})" stroke="white" fill="none">
                        <circle r="4" stroke-width="1.5" vector-effect="non-scaling-stroke"/>
                        <path d="M-9 0H9M0 -9V9" stroke-width="2" vector-effect="non-scaling-stroke"/>
                    </g>
                </svg>
                ${mapped ? `<button class="btn btn-sm btn-dossier-outline" type="button" aria-pressed="${!fit}">${fit ? "Все радиусы" : "Вся станция"}</button>` : ""}
            </div>
            <div class="blast-info">
                <b>${esc(b.map)} · X ${b.x} · Y ${b.y} · Z ${b.z}</b>
                ${mapped ? "" : '<div class="sheet-note">Для этого уровня нет карты. Показана схема.</div>'}
                <table class="wrapped-table"><thead><tr><th>Радиус, тайлы</th><th class="${!example ? "blast-active" : ""}">Рекорд</th>${typical ? `<th class="${example ? "blast-active" : ""}">Медианный</th>` : ""}</tr></thead>
                <tbody>${zones.map(([label,key,color,limit]) =>
                    `<tr><td><i style="background:${color}"></i>${label}</td><td class="${!example ? "blast-active" : ""}">${cell(record, key, limit)}</td>${typical ? `<td class="${example ? "blast-active" : ""}">${cell(typical, key, limit)}</td>` : ""}</tr>`).join("")}</tbody></table>
                ${!example && !capped && record.matches > 1 ? `<p>Такой рекорд в журнале встречается ${pluralRu(record.matches,"раз","раза","раз")}.</p>` : ""}
                ${!capped && typical ? `<p>Радиус разрушения — <b>${fmtNum(Math.round(record.dev / typical.dev * 10) / 10)}×</b> от медианы за год. Учтены только взрывы с разрушениями.</p>` : ""}
                ${b.dev === b.heavy && b.heavy === b.light ? `<p class="blast-note">Все три радиуса в журнале совпадают. Источник взрыва неизвестен.</p>` : ""}
                <div class="sheet-note">${capped
                    ? "Применён стандартный кап 2026 года — 3 / 7 / 14 тайлов. В этом раунде ограничения могли отличаться."
                    : "В журнале указаны радиусы до применения капа."}</div>
            </div>
        </div>`);
        panel.find("[data-blast]").on("click", function () {
            if (this.getAttribute("aria-pressed") === "true") return;
            renderBlast(ce, this.dataset.blast === "median", preferCap, showStation);
            panel.find('[data-blast][aria-pressed="true"]')[0].focus({preventScroll: true});
        });
        panel.find(".blast-cap input").on("change", function () {
            renderBlast(ce, example, this.checked, showStation);
            panel.find(".blast-cap input")[0].focus({preventScroll: true});
        });
        panel.find(".blast-map button").on("click", function () {
            showStation = !showStation;
            this.setAttribute("aria-pressed", String(!showStation));
            this.textContent = showStation ? "Все радиусы" : "Вся станция";
            panel.find("svg").attr("viewBox", showStation ? whole : view);
            panel.find("svg g").attr("transform", `translate(${x} ${y}) scale(${showStation ? 1 : span / 256})`);
        });
    }

    function makeChart(id, config) {
        destroyChart(id);
        const canvas = document.getElementById(id);
        if (!canvas) return null;
        const ctx = canvas.getContext("2d");
        if (id.startsWith("chart-plr-") && !config.data.datasets.some(series => series.data.some(n => n > 0))) {
            return null;
        }
        const isHorizontal = config.options?.indexAxis === "y";
        // Chart.js draws higher orders first, so the lines stay above the bars.
        for (const series of config.data.datasets) {
            const kind = series.type || config.type;
            if (kind === "bar") {
                const raw = series.backgroundColor || ARCHIVAL_INK.blue;
                series.order = 2;
                series.backgroundColor = Array.isArray(raw)
                    ? raw.map(ink => pencilPattern(ctx, ink))
                    : pencilPattern(ctx, raw);
                series.borderColor = raw;
                series.borderWidth = 1;
                series.hoverBorderWidth = 1.5;
                series.borderRadius = isHorizontal ? { topRight: 2, bottomRight: 2 } : { topLeft: 2, topRight: 2 };
                series.borderSkipped = isHorizontal ? "left" : "bottom";
                series.maxBarThickness = series.maxBarThickness ?? (isHorizontal ? 22 : 34);
            } else if (kind === "line") {
                const lineColor = series.borderColor || ARCHIVAL_INK.stamp;
                series.order = 1;
                series.fill = false;
                series.backgroundColor = "#fbf3e5";
                series.borderWidth = series.borderWidth ?? 2.2;
                series.tension = series.tension ?? 0.28;
                series.pointRadius = series.pointRadius ?? 3;
                series.pointHoverRadius = series.pointHoverRadius ?? 5;
                series.pointBackgroundColor = "#fbf3e5";
                series.pointBorderColor = lineColor;
                series.pointBorderWidth = 2;
                series.pointHoverBackgroundColor = lineColor;
                series.pointHoverBorderColor = "#fbf3e5";
            }
        }
        const plugins = Array.isArray(config.plugins) ? config.plugins.slice() : [];
        if (config.options?.plugins?.legend?.display !== false) {
            plugins.push(legendSpacingPlugin);
        }
        state.charts[id] = new Chart(ctx, Object.assign({}, config, { plugins }));
        return state.charts[id];
    }

    function loadNanomap(url, cb, fallbackUrl) {
        const defaultUrl = "/web/static/images/nanomap_exodus_1.png";
        const target = url || fallbackUrl || defaultUrl;
        const cached = state.nanomapCache[target];
        if (cached && cached.complete && cached.naturalWidth > 0) {
            cb(cached);
            return;
        }
        const img = new Image();
        img.onload = function () {
            state.nanomapCache[target] = img;
            cb(img);
        };
        img.onerror = function () {
            const next = fallbackUrl && fallbackUrl !== target ? fallbackUrl : defaultUrl;
            if (target !== next) {
                loadNanomap(next, cb, next === defaultUrl ? "" : defaultUrl);
            }
        };
        img.src = target;
    }

    async function loadMapTilesManifest() {
        try {
            const manifest = await $.getJSON("/map-tiles/manifest.json");
            if (manifest && typeof manifest === "object" && manifest.maps && Object.keys(manifest.maps).length > 0) {
                state.mapTilesManifest = manifest;
                if (state.serverData?.heatmap) {
                    const srvLayer = getActiveHeatmapLayer(state.serverData.heatmap);
                    const srvTileMap = activeTileMap(srvLayer.map_key, state.serverData.year || state.year);
                    if (srvTileMap) {
                        const atBase = srvCam.viewSize >= srvCam.baseSize - 1;
                        srvCam.setMap(srvLayer.map_key, atBase, srvTileMap);
                    }
                    renderServerHeatmap(state.serverData.heatmap);
                    if (state.serverData.chaos_economy) renderBlast(state.serverData.chaos_economy);
                }
                if (state.playerData?.deaths) {
                    const pm = getActivePlayerDeathMap(state.playerData.deaths);
                    if (pm.points?.length) {
                        const plrTileMap = activeTileMap(pm.map_key, state.playerData.year || state.year);
                        if (plrTileMap) {
                            const atBase = plrCam.viewSize >= plrCam.baseSize - 1;
                            plrCam.setMap(pm.map_key, atBase, plrTileMap);
                        }
                        renderPlayerDeathMap(pm.points, pm.image_url, pm.title, pm.map_key, getPlayerDeathMapHotspots(pm));
                    }
                }
                redrawVisibleQuoteMaps();
                if (qmdState.quote) {
                    const dlg = document.getElementById("quote-map-dialog");
                    if (dlg && dlg.open) {
                        const qTileMap = activeTileMap(qmdState.quote.map_key, qmdState.year);
                        if (qTileMap) {
                            qmdCam.setMap(qmdState.quote.map_key, false, qTileMap);
                        }
                        drawQuoteMapDialogFrame();
                    }
                }
            }
        } catch (e) {
            // Silent fallback to static nanomap PNGs.
        }
    }

    const LOADING_PHRASE_INTERVAL_MS = 3500;
    const LOADING_PHRASES_SHARED = [
        "Считаем раунды и ущерб. Бухгалтер уже вышел покурить.",
        "Раскладываем смены по месяцам. Где тут кнопка отпуска?",
        "Наносим происшествия на карту. Красного карандаша хватит впритык.",
        "Изучаем отчёты антагов. СБ просит копию.",
        "Собираем рекорды и последние слова. Диктофон пережил всех.",
        "Поднимаем манифесты за год. У ГП закончились скрепки.",
        "Сверяем архивы смен. ГП опять всё подшил задом наперёд.",
        "Сводим топы профессий. Кто опять забрал все смены?",
        "Сравниваем результаты антагов. Синдикат требует пересчёта.",
    ];
    const LOADING_PHRASES_SERVER = [
        ...LOADING_PHRASES_SHARED,
        "Сверяем архив. Сколько народу пришло на станцию?",
        "Пересчитываем голоса. Даже за клоуна.",
    ];
    const LOADING_PHRASES_PLAYER = [
        "Ищем личное дело. Оно под папкой «Не открывать».",
        "Сверяем смены экипажа. Табель слегка обгорел.",
        "Считаем смерти и покушения. Морг на второй линии.",
        "Проверяем награды и рольки. Медали подозрительно звенят.",
        "Читаем сводки чёрного ящика. После шаттла тоже есть жизнь.",
        "Сверяем ваши места в топах. Печать уже наготове.",
        ...LOADING_PHRASES_SHARED,
    ];
    let reportId = 0;
    let stageTimer;
    let phraseTimer;

    function shufflePhrases(list) {
        const copy = list.slice();
        for (let i = copy.length - 1; i > 0; i--) {
            const j = Math.floor(Math.random() * (i + 1));
            [copy[i], copy[j]] = [copy[j], copy[i]];
        }
        return copy;
    }

    function showCount(prefix = "") {
        clearInterval(stageTimer);
        const started = performance.now();
        const tick = () => {
            const seconds = Math.floor((performance.now() - started) / 1000);
            $("#report-count").text(prefix + "Прошло " + seconds + " с");
        };
        tick();
        stageTimer = setInterval(tick, 1000);
    }

    function stopPhraseRotation() {
        clearInterval(phraseTimer);
        phraseTimer = null;
    }

    function startPhraseRotation(mode) {
        stopPhraseRotation();
        const pool = mode === "player" ? LOADING_PHRASES_PLAYER : LOADING_PHRASES_SERVER;
        let deck = shufflePhrases(pool);
        let idx = 0;
        let lastPhrase = "";
        $("#report-stage").text("Запрашиваем архив ЦК. Дежурный ищет ключи…");
        phraseTimer = setInterval(() => {
            if (idx >= deck.length) {
                deck = shufflePhrases(pool);
                if (deck.length > 1 && deck[0] === lastPhrase) {
                    [deck[0], deck[1]] = [deck[1], deck[0]];
                }
                idx = 0;
            }
            const nextPhrase = deck[idx++];
            lastPhrase = nextPhrase;
            $("#report-stage").text(nextPhrase);
        }, LOADING_PHRASE_INTERVAL_MS);
    }

    async function requestReport(url, payload, id) {
        const response = await fetch(url, {
            method: "POST", headers: {"Content-Type": "application/json", Accept: "application/x-ndjson", "X-Wrapped-Preview": "1"},
            body: JSON.stringify(payload),
        });
        if (!response.ok) throw {responseJSON: await response.json()};
        if (!response.headers.get("content-type")?.includes("application/x-ndjson")) return response.json();
        const reader = response.body.pipeThrough(new TextDecoderStream()).getReader();
        let pending = "";
        for (;;) {
            const {value, done} = await reader.read();
            if (id !== reportId) { await reader.cancel(); return; }
            if (done) throw new Error("Incomplete report");
            pending += value;
            const lines = pending.split("\n");
            pending = lines.pop();
            for (const line of lines) {
                if (!line) continue;
                const frame = JSON.parse(line);
                if (frame.error) throw {responseJSON: frame};
                if (frame.partial) {
                    showPartial(frame.section, frame.partial);
                    continue;
                }
                if (frame.data) {
                    clearPartial();
                    stopPhraseRotation();
                    $("#report-progress").attr({max: 1, value: 1});
                    $("#report-stage").text("Сводка получена. Раскладываем улики по столу…");
                    showCount("");
                    return frame.data;
                }
                showCount(`Этап ${frame.done + 1} из ${frame.total} · `);
                $("#report-progress").attr({max: frame.total, value: frame.done});
            }
        }
    }

    function clearPartial() {
        const open = $(".report-partial");

        open.addClass("d-none").removeClass("report-partial has-activity has-record");
        $(".partial-service").prop("hidden", true);
        $("#wrapped-status").insertBefore("#wrapped-error").find(".pending-files").empty();
    }

    function showPending(station, section) {
        const labels = station
            ? ["Сводка станции", "Хронография смен", "Карта происшествий", "Награды и последние слова"]
            : ["Служба", "Медкарта и роли", "Аттестация", "ID-карта"];
        const ready = {overview: 1, activity: 2, service: 1, record: 2}[section] || 0;
        const list = $("#wrapped-status .pending-files").empty();
        for (const title of labels.slice(ready)) $("<li>").text(title).appendTo(list);
    }

    function showPartial(section, data) {
        const station = state.mode === "server";
        const dashboard = $(station ? "#server-dashboard" : "#player-dashboard");
        dashboard.addClass("report-partial").removeClass("d-none");
        $("#wrapped-status").insertAfter(dashboard);
        showPending(station, section);
        if (station) {
            if (section === "overview") {
                renderOverview(data);
            } else if (section === "activity") {
                dashboard.addClass("has-activity");
                renderActivity(data);
            }
        } else {
            const crew = data.crew || data;
            const card = $(".partial-service").prop("hidden", false);
            card.find("h3").text(playerIdentity(data) + " · " + pluralRu(crew.total_shifts, "смена", "смены", "смен"));
            card.find(".service-jobs").text((crew.top_jobs || []).slice(0, 5)
                .map(j => translateBanJob(j.name) + " × " + fmtNum(j.count)).join("   ·   "));
            if (section === "record") {
                renderPlayerNumbers(data);
                dashboard.addClass("has-record");
            }
        }
    }

    function setLoading(loading, errMsg) {
        clearPartial();
        reportId++;
        clearInterval(stageTimer);
        stopPhraseRotation();
        if (loading) {
            $("#dossier-toc").addClass("d-none");
            $("#report-progress").removeAttr("value");
            showPending(state.mode === "server");
            startPhraseRotation(state.mode);
            showCount("");
        }
        $("#wrapped-status").toggleClass("d-none", !loading);
        if (errMsg) {
            $("#wrapped-error").text(errMsg).removeClass("d-none");
        } else {
            $("#wrapped-error").addClass("d-none");
        }
    }

    function syncActionButtons(hasContent) {
        $("#btn-copy-poster-top, #btn-jump-poster, #poster-section")
            .toggleClass("d-none", !hasContent || state.mode !== "player");
    }

    function syncModeButtons() {
        setLoading(false);
        const isServer = state.mode === "server";
        const isPlayer = state.mode === "player";
        const isRatings = state.mode === "ratings";
        $("#btn-mode-server").toggleClass("active", isServer).attr("aria-pressed", String(isServer));
        $("#btn-mode-player").toggleClass("active-syndie", isPlayer).attr("aria-pressed", String(isPlayer));
        $("#btn-mode-ratings").toggleClass("active-gold", isRatings).attr("aria-pressed", String(isRatings));
        $("#player-search-panel").toggleClass("d-none", !isPlayer);
        $("#dossier-cover-stamp").text(
            isServer ? "УТВЕРЖДЕНО ЦК" : (isRatings ? "ВЫБОР ЭКИПАЖА" : "ЛИЧНОЕ ДЕЛО")
        );
        if (!isServer) $("#server-dashboard").addClass("d-none");
        if (!isPlayer) $("#player-dashboard").addClass("d-none");
        if (!isRatings) {
            state.ratings.reqSeq++;
            $("#ratings-dashboard").addClass("d-none");
            $("#rtg-status").addClass("d-none");
        }
        syncActionButtons(isPlayer && !!state.playerData && state.playerData.year === state.year);
        syncDossierToc();
    }

    async function init() {
        const initYear = parseInt(rootEl.dataset.initialYear || "2026", 10) || 2026;
        state.year = initYear;
        state.ckey = "";
        state.chars = [];

        if (window.location.search || window.location.hash) {
            window.history.replaceState({}, "", "/wrapped");
        }

        let pendingCkey = "";
        try {
            pendingCkey = (sessionStorage.getItem("wrapped_pending_ckey") || "").trim();
            if (pendingCkey) {
                sessionStorage.removeItem("wrapped_pending_ckey");
            }
        } catch (e) { /* ignore storage errors */ }

        if (pendingCkey) {
            state.ckey = pendingCkey;
            state.mode = "player";
        }

        bindEvents();
        loadMapTilesManifest();
        await loadYears();
        syncModeButtons();

        if (state.mode === "player" && state.ckey) {
            $("#player-search-input").val(state.ckey);
            await runPlayerLookup(state.ckey, []);
        } else {
            await loadServerWrapped(state.year);
        }
    }

    async function loadYears() {
        try {
            const years = await $.getJSON("/api/wrapped/years");
            if (!Array.isArray(years) || years.length === 0) return;
            state.newestYear = years[0].year;
            if (!years.some(y => y.year === state.year)) {
                state.year = years[0].year;
            }
            let html = "";
            for (const y of years) {
                const active = y.year === state.year ? "active" : "";
                html += `<button type="button" class="btn btn-sm wrapped-year-pill ${active}" data-year="${y.year}" title="${y.rounds} раундов">${y.year}</button>`;
            }
            $("#year-selector").html(html);
            $("#header-year-badge").text(state.year);
            $("#cta-year-span").text(state.year);
            $("#rtg-banner-year").text(state.year);
        } catch (e) {
            console.error("Failed to load years:", e);
        }
    }

    function bindEvents() {
        $(document).on("click", ".wrapped-year-pill", async function () {
            const yr = parseInt($(this).data("year"), 10);
            if (!yr || yr === state.year) return;
            state.year = yr;
            state.phraseDeck = [];
            resetServerPhrasesFeed(0);
            resetServerAnnouncesState(0);
            state.srvAwardsFilter = "all";
            state.srvAwardsQuery = "";
            $("#srv-awards-search").val("");
            state.playerPhraseDeck = [];
            $(".wrapped-year-pill").removeClass("active");
            $(this).addClass("active");
            $("#header-year-badge").text(yr);
            $("#cta-year-span").text(yr);
            $("#rtg-banner-year").text(yr);
            if (state.mode === "server") {
                await loadServerWrapped(yr);
            } else if (state.mode === "ratings") {
                await loadRatingsMode(yr);
            } else if (state.ckey) {
                await runPlayerLookup(state.ckey, []);
            } else if (state.chars.length > 0) {
                await loadPlayerWrapped("", state.chars);
            }
        });

        $("#btn-mode-server").on("click", async function () {
            closeQuoteMapDialog();
            state.mode = "server";
            syncModeButtons();
            if (state.serverData && state.serverData.year === state.year) {
                setLoading(false);
                $("#server-dashboard").removeClass("d-none");
                syncActionButtons(false);
                syncDossierToc();
                redrawVisibleQuoteMaps();
                if (state.srvAnnounces.currentBatch.length === 0 && !state.srvAnnounces.loading && state.srvAnnounces.hasMore) {
                    loadMoreServerAnnounces({ animate: false, persist: false });
                }
            } else {
                await loadServerWrapped(state.year);
            }
        });

        $("#btn-mode-player").on("click", function () {
            closeQuoteMapDialog();
            state.mode = "player";
            syncModeButtons();
            if (state.playerData && state.playerData.year === state.year) {
                setLoading(false);
                $("#player-dashboard").removeClass("d-none");
                syncBioFlavorOverflow();
                syncActionButtons(true);
                syncDossierToc();
                drawPoster();
                redrawVisibleQuoteMaps();
            } else {
                syncActionButtons(false);
                syncDossierToc();
            }
        });

        $("#btn-mode-ratings").on("click", () => {
            openRatingsMode();
        });

        $("#btn-rtg-retry-all").on("click", () => {
            loadRatingsMode(state.year, true);
        });

        $(document).on("click", ".rtg-polarity-btn", function () {
            const section = $(this).data("section");
            const polarity = $(this).data("polarity") === "bottom" ? "bottom" : "top";
            if (!section) return;
            const prop = section === "phrases"
                ? "phrasesPolarity"
                : (section === "awards" ? "awardsPolarity" : "announcesPolarity");
            if (state.ratings[prop] === polarity) return;
            state.ratings[prop] = polarity;
            setRatingsSectionPage(section, 1);
            $(`.rtg-polarity-btn[data-section="${section}"]`).each(function () {
                const active = $(this).data("polarity") === polarity;
                $(this).toggleClass("active", active).attr("aria-pressed", String(active));
            });
            loadRatingsSection(section);
        });

        $(document).on("click", ".rtg-awards-tab", function () {
            const flt = $(this).data("filter") || "all";
            if (flt === state.ratings.awardsFilter) return;
            state.ratings.awardsFilter = flt;
            state.ratings.awardsPage = 1;
            $(".rtg-awards-tab").each(function () {
                const active = $(this).data("filter") === flt;
                $(this).toggleClass("active", active).attr("aria-pressed", String(active));
            });
            loadRatingsSection("awards");
        });

        $(document).on("click", ".rtg-page-btn", function () {
            const section = $(this).data("section");
            const page = parseInt($(this).data("page"), 10);
            if (!section || !Number.isInteger(page) || page < 1 || this.disabled) return;
            if (getRatingsSectionPage(section) === page) return;
            setRatingsSectionPage(section, page);
            loadRatingsSection(section, { scrollToTop: true });
        });

        $(document).on("click", ".rtg-retry-kind-btn", function () {
            const section = $(this).data("section");
            if (section) {
                loadRatingsSection(section, { force: true });
                return;
            }
            loadRatingsMode(state.year, true);
        });

        $(document).on("click", ".rtg-jump-srv-btn", async function () {
            const target = $(this).data("target") || "";
            await $("#btn-mode-server").triggerHandler("click");
            if (target) {
                setTimeout(() => {
                    const el = document.querySelector(target);
                    if (el) el.scrollIntoView({ behavior: "smooth", block: "center" });
                }, 80);
            }
        });

        $(document).on("click", ".srv-announces-filter-btn", function () {
            const kind = $(this).data("kind") || "all";
            if (kind === state.srvAnnounces.kind) return;
            state.srvAnnounces.kind = kind;
            resetServerAnnouncesFeedKeepCounts(state.year, kind);
            loadMoreServerAnnounces({ animate: true, persist: false });
        });

        $("#btn-shuffle-srv-announces").on("click", () => {
            if (!state.serverData) return;
            loadMoreServerAnnounces({ animate: true, persist: true });
        });

        document.addEventListener("card-voted", e => {
            const kind = e?.detail?.kind;
            const cardId = Number(e?.detail?.id);
            const year = state.year;
            if (Number.isSafeInteger(cardId) && cardId > 0) {
                if (kind === "phrase") {
                    handleServerPhraseVoted(year, cardId);
                } else if (kind === "announcement") {
                    handleServerAnnounceVoted(year, cardId);
                }
            }
            invalidateRatingsPageCache(year, kind);
            if (state.mode === "ratings") {
                const sections = (!kind || !RATINGS_KINDS.includes(kind))
                    ? ["phrases", "awards", "announces"]
                    : (kind === "phrase"
                        ? ["phrases"]
                        : (kind === "announcement" ? ["announces"] : ["awards"]));
                for (const s of sections) {
                    loadRatingsSection(s, { force: true, silent: true });
                }
            }
        });

        // Unified Omnibox (top bar + server CTA bar)
        setupOmnibox("#player-search-input", "#omnibox-dropdown", function (type, value) {
            $("#player-search-input").val(value);
            if (type === "ckey") {
                runPlayerLookup(value, []);
            } else {
                openCharacterDossier([value]);
            }
        });

        setupOmnibox("#cta-player-input", "#cta-omnibox-dropdown", function (type, value) {
            state.mode = "player";
            syncModeButtons();
            $("#player-search-input").val(value);
            if (type === "ckey") {
                runPlayerLookup(value, []);
            } else {
                openCharacterDossier([value]);
            }
        });

        $("#btn-load-player").on("click", () => {
            $("#omnibox-dropdown").addClass("d-none");
            triggerSmartSearch($("#player-search-input").val().trim());
        });

        $("#player-search-input").on("keypress", function (e) {
            if (e.which === 13) {
                e.preventDefault();
                $("#omnibox-dropdown").addClass("d-none");
                triggerSmartSearch($(this).val().trim());
            }
        });

        $("#btn-cta-open-player").on("click", () => {
            const val = $("#cta-player-input").val().trim();
            if (!val) {
                $("#btn-mode-player").click();
                $("#player-search-input").focus();
                return;
            }
            $("#cta-omnibox-dropdown").addClass("d-none");
            state.mode = "player";
            syncModeButtons();
            $("#player-search-input").val(val);
            triggerSmartSearch(val);
        });

        $("#cta-player-input").on("keypress", function (e) {
            if (e.which === 13) {
                e.preventDefault();
                $("#btn-cta-open-player").click();
            }
        });

        // Auto-recalc character chips with debounce
        $(document).on("click", ".char-chip", function () {
            const idx = parseInt($(this).data("idx"), 10);
            if (isNaN(idx) || !state.discoveredChars[idx]) return;
            const ch = state.discoveredChars[idx];
            if (ch.active && state.discoveredChars.filter(c => c.active).length <= 1) {
                return;
            }
            ch.active = !ch.active;
            $(this).toggleClass("active", ch.active).attr("aria-pressed", String(ch.active));
            scheduleCharsRecalc();
        });

        $("#btn-recalc-chars").on("click", async function () {
            clearTimeout(state.recalcTimer);
            await applySelectedChars();
        });

        // Clickable Hall of Fame / Buddies / Nemesis / Victims triggers
        $(document).on("click", ".wrapped-char-trigger", async function () {
            const name = this.dataset.char;
            if (!name) return;
            state.mode = "player";
            syncModeButtons();
            $("#player-search-input").val(name);
            window.scrollTo({ top: 0, behavior: "smooth" });
            await openCharacterDossier([name]);
        });

        $(document).on("click", ".wrapped-ckey-trigger", async function () {
            const ckey = this.dataset.ckey;
            if (!ckey) return;
            state.mode = "player";
            syncModeButtons();
            $("#player-search-input").val(ckey);
            window.scrollTo({ top: 0, behavior: "smooth" });
            await runPlayerLookup(ckey, []);
        });

        const toggleBioFlavor = ($box) => {
            const $quote = $box.find(".bio-quote.is-collapsible");
            if (!$quote.length) return;
            const $btn = $box.find(".bio-toggle-btn");
            const expand = $quote.hasClass("is-collapsed");
            $quote.toggleClass("is-collapsed", !expand)
                .attr("title", expand ? "Нажмите, чтобы свернуть" : "Нажмите, чтобы развернуть");
            $btn.text(expand ? "Свернуть" : "Показать полностью")
                .attr("aria-expanded", String(expand));
        };

        $(document).on("click", "#plr-bio-box .bio-toggle-btn", function () {
            toggleBioFlavor($(this).closest("#plr-bio-box"));
        });

        $(document).on("click", "#plr-bio-box .bio-quote.is-collapsible", function () {
            const sel = window.getSelection ? window.getSelection().toString() : "";
            if (sel) return;
            toggleBioFlavor($(this).closest("#plr-bio-box"));
        });

        window.addEventListener("resize", scheduleBioFlavorOverflowSync, { passive: true });
        if (document.fonts && document.fonts.ready) {
            document.fonts.ready.then(scheduleBioFlavorOverflowSync);
        }

        $(document).on("click", ".announce-toggle-btn", function () {
            const $card = $(this).closest(".quote-card");
            const $preview = $card.find(".announce-preview");
            const $full = $card.find(".announce-full");
            const isExpanded = !$full.hasClass("d-none");
            if (isExpanded) {
                $full.addClass("d-none");
                $preview.removeClass("d-none");
                $(this).text("Показать полностью");
            } else {
                $preview.addClass("d-none");
                $full.removeClass("d-none");
                $(this).text("Свернуть");
            }
        });

        $("#btn-plr-announces-expand").on("click", function () {
            if (!state.playerData) return;
            const pa = state.playerAnnounces;
            if (pa.expanded) {
                pa.expanded = false;
                pa.reqSeq++;
                pa.loading = false;
                pa.error = "";
                renderPlayerAnnouncesPreview(state.playerData);
            } else {
                pa.expanded = true;
                pa.kind = "all";
                loadPlayerAnnounces({ kind: "all", append: false });
            }
        });

        $(document).on("click", ".announces-filter-btn", function () {
            const kind = $(this).data("kind");
            if (!kind || !state.playerData) return;
            if (state.playerAnnounces.kind === kind && !state.playerAnnounces.error) return;
            loadPlayerAnnounces({ kind, append: false });
        });

        $(document).on("click", "#btn-plr-announces-more", function () {
            if (!state.playerData || state.playerAnnounces.loading) return;
            loadPlayerAnnounces({ kind: state.playerAnnounces.kind, append: state.playerAnnounces.items.length > 0 });
        });

        // Heatmap map, layer, sub-filter & style switches
        $(document).on("click", "#hm-map-pills .hm-map-pill", function () {
            const key = $(this).data("map-key");
            if (!key || key === state.heatmapMapKey) return;
            state.heatmapMapKey = key;
            state.heatmapActiveHotspot = -1;
            const srvTileMap = activeTileMap(key, state.serverData?.year || state.year);
            srvCam.setMap(key, true, srvTileMap);
            if (state.serverData) {
                renderServerHeatmap(state.serverData.heatmap);
                renderServerSurvivalBriefing(state.serverData);
            }
        });

        $("#btn-hm-deaths").on("click", () => setHeatmapLayer("deaths"));
        $("#btn-hm-explosions").on("click", () => setHeatmapLayer("explosions"));
        $("#btn-hm-emps").on("click", () => setHeatmapLayer("emps"));
        $("#btn-hm-safety").on("click", () => setHeatmapLayer("safety"));

        $("#btn-jump-safety-layer").on("click", () => {
            if (!state.serverData) return;
            const layer = getActiveHeatmapLayer(state.serverData.heatmap);
            const zones = layer?.safety?.safe_zones || [];
            setHeatmapLayer("safety");
            if (zones.length > 0) {
                const srvTileMap = activeTileMap(layer.map_key, state.serverData.year || state.year);
                state.heatmapActiveHotspot = 0;
                srvCam.zoomToTile(zones[0].x, zones[0].y, srvTileMap ? 160 : 240, srvTileMap);
                renderServerHeatmap(state.serverData.heatmap);
            }
            const consoleEl = document.querySelector(".heatmap-console");
            if (consoleEl) consoleEl.scrollIntoView({ behavior: "smooth", block: "center" });
        });

        $(document).on("click", ".safety-locate-btn", function () {
            const x = parseInt($(this).data("x"), 10);
            const y = parseInt($(this).data("y"), 10);
            const sf = $(this).data("subfilter") || "all";
            if (!x || !y || !state.serverData) return;
            const layer = getActiveHeatmapLayer(state.serverData.heatmap);
            const srvTileMap = activeTileMap(layer.map_key, state.serverData.year || state.year);
            state.heatmapMode = "safety";
            state.heatmapSubFilter = sf;
            state.heatmapActiveHotspot = -1;
            syncHeatmapLayerButtons("safety");
            srvCam.zoomToTile(x, y, srvTileMap ? 160 : 220, srvTileMap);
            renderServerHeatmap(state.serverData.heatmap);
            const consoleEl = document.querySelector(".heatmap-console");
            if (consoleEl) consoleEl.scrollIntoView({ behavior: "smooth", block: "center" });
        });

        $(document).on("click", ".hm-subfilter-btn", function () {
            const sf = $(this).data("subfilter");
            if (!sf || sf === state.heatmapSubFilter) return;
            state.heatmapSubFilter = sf;
            state.heatmapActiveHotspot = -1;
            if (state.serverData) renderServerHeatmap(state.serverData.heatmap);
        });

        $("#btn-hm-style-heat").on("click", () => setHeatmapStyle("heat"));
        $("#btn-hm-style-tiles").on("click", () => setHeatmapStyle("tiles"));
        $("#btn-hm-pins").on("click", function () {
            state.heatmapShowPins = !state.heatmapShowPins;
            $(this).toggleClass("active", state.heatmapShowPins);
            if (state.serverData) renderServerHeatmap(state.serverData.heatmap);
        });

        $(document).on("click", "#srv-hm-hotspots .hm-hotspot-card", function () {
            const idx = parseInt($(this).data("hotspot-idx"), 10);
            if (isNaN(idx) || !state.serverData) return;
            const ctxData = getServerHeatmapViewData(state.serverData.heatmap);
            const h = ctxData.hotspots[idx];
            if (!h) return;
            const srvTileMap = activeTileMap(ctxData.layer.map_key, state.serverData.year || state.year);
            state.heatmapActiveHotspot = idx;
            srvCam.zoomToTile(h.x, h.y, srvTileMap ? 160 : 240, srvTileMap);
            renderServerHeatmap(state.serverData.heatmap);
        });

        $(document).on("click", ".plr-hm-map-pill", function () {
            const key = $(this).data("map-key");
            if (!key || key === state.playerHeatmapMapKey) return;
            state.playerHeatmapMapKey = key;
            state.playerHeatmapActiveHotspot = -1;
            const plrTileMap = activeTileMap(key, state.playerData?.year || state.year);
            plrCam.setMap(key, true, plrTileMap);
            if (state.playerData) {
                const pm = getActivePlayerDeathMap(state.playerData.deaths);
                const hotspots = getPlayerDeathMapHotspots(pm);
                $("#plr-deathmap-title").text(pm.title || "Box Station");
                renderPlayerDeathMapControls(state.playerData.deaths, pm);
                renderPlayerDeathMap(pm.points || [], pm.image_url, pm.title, pm.map_key, hotspots);
            }
        });

        $(document).on("click", "#plr-hm-topspots .plr-hm-hotspot-card", function () {
            const idx = parseInt($(this).data("plr-hotspot-idx"), 10);
            if (isNaN(idx) || !state.playerData) return;
            const pm = getActivePlayerDeathMap(state.playerData.deaths);
            const hotspots = getPlayerDeathMapHotspots(pm);
            const h = hotspots[idx];
            if (!h) return;
            const plrTileMap = activeTileMap(pm.map_key, state.playerData.year || state.year);
            state.playerHeatmapActiveHotspot = idx;
            plrCam.zoomToTile(h.x, h.y, plrTileMap ? 160 : 240, plrTileMap);
            renderPlayerDeathMapControls(state.playerData.deaths, pm);
            renderPlayerDeathMap(pm.points || [], pm.image_url, pm.title, pm.map_key, hotspots);
        });

        bindHeatmapCameraControls("srv", srvCam, () => {
            if (state.serverData) renderServerHeatmap(state.serverData.heatmap);
        });
        bindHeatmapCameraControls("plr", plrCam, () => {
            if (state.playerData) {
                const pm = getActivePlayerDeathMap(state.playerData.deaths);
                const hotspots = getPlayerDeathMapHotspots(pm);
                renderPlayerDeathMapControls(state.playerData.deaths, pm);
                renderPlayerDeathMap(pm.points || [], pm.image_url, pm.title, pm.map_key, hotspots);
            }
        });

        bindHeatmapCanvasInteraction("#srv-heatmap-canvas", "#srv-hm-wrap", "#srv-hm-tooltip", srvCam, () => {
            if (!state.serverData) return { pts: [], unit: "смертей", redraw: null };
            const view = getServerHeatmapViewData(state.serverData.heatmap);
            const tileMap = activeTileMap(view.layer.map_key, state.serverData.year || state.year);
            return {
                pts: view.pts,
                unit: view.unit,
                mode: view.mode,
                layer: view.layer,
                tileMap,
                hullKey: tileMap ? `${view.layer.map_key}:${tileMap.revId}` : view.layer.map_key,
                redraw: () => drawServerHeatmapFrame(view),
            };
        });

        bindHeatmapCanvasInteraction("#plr-deathmap-canvas", "#plr-hm-wrap", "#plr-hm-tooltip", plrCam, () => {
            if (!state.playerData) return { pts: [], unit: "смертей", redraw: null };
            const pm = getActivePlayerDeathMap(state.playerData.deaths);
            const pmHotspots = getPlayerDeathMapHotspots(pm);
            const srvMapLayer = (state.serverData?.heatmap?.maps || []).find(m => m.map_key === pm.map_key);
            const tileMap = activeTileMap(pm.map_key, state.playerData.year || state.year);
            return {
                pts: pm.points || [],
                unit: "смертей",
                isPersonal: true,
                tileMap,
                hullKey: tileMap ? `${pm.map_key}:${tileMap.revId}` : pm.map_key,
                layer: {
                    hotspots: pmHotspots,
                    death_hotspots: srvMapLayer?.death_hotspots,
                    safety: srvMapLayer?.safety,
                },
                redraw: () => drawPlayerDeathMapFrame(pm.points || [], pm.image_url, pm.title, pm.map_key, pmHotspots),
            };
        });

        // Shuffle quotes & filter/search awards
        $("#btn-shuffle-srv-phrases").on("click", () => {
            if (!state.serverData) return;
            nextServerRandomQuotes({ animate: true, persist: true });
        });

        $(document).on("click", ".srv-awards-tab", function () {
            const flt = $(this).data("filter") || "all";
            if (flt === state.srvAwardsFilter) return;
            state.srvAwardsFilter = flt;
            renderServerMedalsAchievements();
        });

        $("#srv-awards-search").on("input", function () {
            state.srvAwardsQuery = $(this).val().trim();
            renderServerMedalsAchievements();
        });

        $(document).on("click", ".brig-jobs-mode-btn", function () {
            const mode = $(this).data("mode");
            if (!mode || mode === state.banJobsMode) return;
            state.banJobsMode = mode;
            const bans = state.serverData?.community?.bans;
            if (!bans) return;
            $(".brig-jobs-mode-btn").each(function () {
                $(this).toggleClass("active", $(this).data("mode") === mode);
            });
            const { html, countLabel } = buildBanJobsListHtml(bans);
            $("#brig-jobs-body").html(html);
            $("#brig-jobs-count").text(countLabel);
        });

        $(document).on("click", ".lib-books-tab-btn", function () {
            const tab = $(this).data("tab");
            if (!tab || tab === state.libBooksTab) return;
            state.libBooksTab = tab;
            const comm = state.serverData?.community;
            if (!comm) return;
            $(".lib-books-tab-btn").each(function () {
                $(this).toggleClass("active", $(this).data("tab") === tab);
            });
            $("#lib-books-body").html(buildLibraryBooksHtml(comm)).scrollTop(0);
        });

        $("#btn-shuffle-plr-phrases").on("click", () => {
            if (!state.playerData) return;
            renderPlayerLastPhrases(true);
        });

        // Poster download & clipboard copy
        $("#btn-download-poster").on("click", downloadPosterPNG);
        $("#btn-copy-poster-img").on("click", () => copyPosterToClipboard("#btn-copy-poster-img"));
        $("#btn-copy-poster-top").on("click", () => copyPosterToClipboard("#btn-copy-poster-top"));

        $(document).on("click", function (e) {
            if (!$(e.target).closest(".position-relative").length) {
                $(".autocomplete-list").addClass("d-none");
            }
        });

        initScrollTopButton();
        bindQuoteMapDialog();
    }

    function initScrollTopButton() {
        const btn = document.getElementById("btn-scroll-top");
        if (!btn) return;

        let rafId = 0;
        function updateVisibility() {
            rafId = 0;
            const y = window.scrollY || document.documentElement.scrollTop || 0;
            const visible = y > 420;
            btn.classList.toggle("is-visible", visible);
            btn.setAttribute("aria-hidden", String(!visible));
            btn.tabIndex = visible ? 0 : -1;
        }

        function scheduleUpdate() {
            if (rafId) return;
            rafId = window.requestAnimationFrame(updateVisibility);
        }

        window.addEventListener("scroll", scheduleUpdate, { passive: true });
        window.addEventListener("resize", scheduleUpdate, { passive: true });
        btn.addEventListener("click", () => {
            const reduced = window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
            window.scrollTo({ top: 0, behavior: reduced ? "auto" : "smooth" });
        });

        updateVisibility();
    }

    function syncHeatmapLayerButtons(mode) {
        $("#btn-hm-deaths").toggleClass("active", mode === "deaths").attr("aria-pressed", String(mode === "deaths"));
        $("#btn-hm-explosions").toggleClass("active", mode === "explosions").attr("aria-pressed", String(mode === "explosions"));
        $("#btn-hm-emps").toggleClass("active", mode === "emps").attr("aria-pressed", String(mode === "emps"));
        $("#btn-hm-safety").toggleClass("active", mode === "safety").attr("aria-pressed", String(mode === "safety"));
    }

    function setHeatmapLayer(mode) {
        state.heatmapMode = mode;
        state.heatmapSubFilter = "all";
        state.heatmapActiveHotspot = -1;
        syncHeatmapLayerButtons(mode);
        if (state.serverData) renderServerHeatmap(state.serverData.heatmap);
    }

    function setHeatmapStyle(style) {
        state.heatmapStyle = style;
        $("#btn-hm-style-heat").toggleClass("active", style === "heat");
        $("#btn-hm-style-tiles").toggleClass("active", style === "tiles");
        if (state.serverData) renderServerHeatmap(state.serverData.heatmap);
    }

    function setupOmnibox(inputSel, dropSel, onPick) {
        let timer = null;
        $(inputSel).on("input", function () {
            const q = $(this).val().trim();
            clearTimeout(timer);
            if (q.length < 2) {
                $(dropSel).addClass("d-none").empty();
                return;
            }
            timer = setTimeout(async () => {
                try {
                    const res = await postJSON("/api/wrapped/omnibox", { year: state.year, q });
                    const ckeys = res.ckeys || [];
                    const chars = res.characters || [];
                    if (ckeys.length === 0 && chars.length === 0) {
                        $(dropSel).addClass("d-none").empty();
                        return;
                    }
                    let html = "";
                    if (ckeys.length > 0) {
                        html += `<div class="omnibox-section-title"><i class="fa-solid fa-key me-1" aria-hidden="true"></i>Игроки (ckey)</div>`;
                        for (const c of ckeys) {
                            const meta = [];
                            if (c.antag_rounds > 0) meta.push(`${c.antag_rounds} антаг`);
                            if (c.mmr > 0) meta.push(`MMR ${c.mmr}`);
                            html += `<div class="autocomplete-item" data-pick-type="ckey" data-pick-val="${esc(c.ckey)}">
                                <span><b>${esc(c.ckey)}</b></span>
                                <span class="crt-tag">${esc(meta.join(" · ") || "ckey")}</span>
                            </div>`;
                        }
                    }
                    if (chars.length > 0) {
                        html += `<div class="omnibox-section-title"><i class="fa-solid fa-id-badge me-1" aria-hidden="true"></i>Персонажи экипажа</div>`;
                        for (const it of chars) {
                            html += `<div class="autocomplete-item" data-pick-type="char" data-pick-val="${esc(it.name)}">
                                <span>${esc(it.name)} <small>(${esc(it.top_role)})</small></span>
                                <span class="crt-tag">${it.shifts} смен</span>
                            </div>`;
                        }
                    }
                    $(dropSel).html(html).removeClass("d-none");
                } catch (e) {
                    $(dropSel).addClass("d-none");
                }
            }, 220);
        });

        $(dropSel).on("click", ".autocomplete-item", function () {
            const type = $(this).data("pick-type");
            const val = $(this).data("pick-val");
            $(dropSel).addClass("d-none").empty();
            onPick(type, val);
        });
    }

    async function triggerSmartSearch(val) {
        if (!val) return;
        const looksLikeCharOnly = /[\s'"]/.test(val) || /[а-яА-ЯёЁ]/.test(val);
        if (looksLikeCharOnly) {
            try {
                const chars = await postJSON("/api/wrapped/search_character", { year: state.year, q: val });
                if (Array.isArray(chars) && chars.length > 0) {
                    const exact = chars.find(c => c.name.toLowerCase() === val.toLowerCase());
                    await openCharacterDossier([exact ? exact.name : chars[0].name]);
                    return;
                }
            } catch (e) { /* fall through */ }
            await openCharacterDossier([val]);
            return;
        }

        // Single token: try ckey first, fall back to character name in year
        setLoading(true);
        const id = reportId;
        try {
            const disc = await postJSON("/api/wrapped/player/characters", { year: state.year, ckey: val });
            if (id !== reportId) return;
            if (disc && disc.resolved_ckey) {
                await applyDiscoveredCharacters(disc, []);
                return;
            }
        } catch (e) { /* try character fallback */ }

        try {
            const chars = await postJSON("/api/wrapped/search_character", { year: state.year, q: val });
            if (id !== reportId) return;
            if (Array.isArray(chars) && chars.length > 0) {
                const exact = chars.find(c => c.name.toLowerCase() === val.toLowerCase());
                await openCharacterDossier([exact ? exact.name : chars[0].name]);
                return;
            }
        } catch (e) { /* ignore */ }

        if (id !== reportId) return;
        setLoading(false, `Игрок (ckey) или персонаж «${val}» за ${state.year} год не найден.`);
    }

    async function openCharacterDossier(chars) {
        state.ckey = "";
        state.chars = chars;
        state.discoveredChars = chars.map(name => ({ name, shifts: null, active: true, custom: true }));
        renderCharChips();
        $("#chars-bar-title").html(`Выбранный персонаж:`);
        $("#player-chars-bar").removeClass("d-none");
        await loadPlayerWrapped("", chars);
    }

    function scheduleCharsRecalc() {
        clearTimeout(state.recalcTimer);
        $("#chars-sync-status").text("Пересчёт...");
        state.recalcTimer = setTimeout(() => {
            applySelectedChars();
        }, 450);
    }

    function isDefaultCkeySelection() {
        return Boolean(state.ckey) && state.discoveredChars.every(ch => Boolean(ch.active) === Boolean(ch.defaultActive));
    }

    async function applySelectedChars() {
        const chosen = state.discoveredChars.filter(c => c.active).map(c => c.name);
        state.chars = chosen;
        await loadPlayerWrapped(state.ckey, isDefaultCkeySelection() ? [] : chosen);
        $("#chars-sync-status").text("✓ Обновлено");
        setTimeout(() => {
            if ($("#chars-sync-status").text() === "✓ Обновлено") {
                $("#chars-sync-status").text("");
            }
        }, 1800);
    }

    async function runPlayerLookup(rawCkey, presetChars) {
        setLoading(true);
        const id = reportId;
        $("#player-dashboard").addClass("d-none");
        try {
            const disc = await postJSON("/api/wrapped/player/characters", { year: state.year, ckey: rawCkey });
            if (id !== reportId) return;
            await applyDiscoveredCharacters(disc, presetChars);
        } catch (xhr) {
            if (id !== reportId) return;
            setLoading(false, xhr.responseJSON?.error || "Не удалось найти игрока с таким ckey.");
        }
    }

    async function applyDiscoveredCharacters(disc, presetChars) {
        state.ckey = disc.resolved_ckey || "";
        $("#player-search-input").val(state.ckey);

        const presetSet = new Set((presetChars || []).map(s => s.toLowerCase()));
        const hasPreset = presetSet.size > 0;
        state.discoveredChars = (disc.characters || []).map(ch => {
            const defaultActive = Boolean(ch.selected_by_default && ch.shifts_in_year > 0);
            return {
                name: ch.name,
                shifts: ch.shifts_in_year,
                totalShifts: ch.total_shifts,
                defaultActive,
                active: hasPreset ? presetSet.has(ch.name.toLowerCase()) : defaultActive,
            };
        });

        for (const p of (presetChars || [])) {
            if (!state.discoveredChars.some(c => c.name.toLowerCase() === p.toLowerCase())) {
                state.discoveredChars.unshift({ name: p, shifts: null, defaultActive: false, active: true, custom: true });
            }
        }

        state.chars = state.discoveredChars.filter(c => c.active).map(c => c.name);
        renderCharChips();
        $("#chars-bar-title").html(`Персонажи <b>${esc(state.ckey)}</b>:`);
        $("#player-chars-bar").removeClass("d-none");
        await loadPlayerWrapped(state.ckey, isDefaultCkeySelection() ? [] : state.chars);
    }

    function renderCharChips() {
        let html = "";
        state.discoveredChars.forEach((ch, idx) => {
            if (state.ckey && ch.shifts === 0) return;
            const cls = ch.active ? "active" : "";
            const badge = ch.shifts !== null && ch.shifts !== undefined
                ? `<span class="chip-count">${pluralRu(ch.shifts, "смена", "смены", "смен")}</span>`
                : `<span class="chip-count">ручн.</span>`;
            html += `<button type="button" class="char-chip ${cls}" data-idx="${idx}" aria-pressed="${ch.active}">${esc(ch.name)} ${badge}</button>`;
        });
        if (!html) {
            html = `<span class="text-muted small">Связанных персонажей не найдено — вы можете открыть досье отдельно по имени персонажа в поиске выше.</span>`;
        }
        $("#player-chars-chips").html(html);
    }

    async function loadServerWrapped(year) {
        closeQuoteMapDialog();
        setLoading(true);
        const id = reportId;
        $("#server-dashboard").addClass("d-none");
        syncActionButtons(false);
        try {
            const data = await requestReport("/api/wrapped/server", { year }, id);
            if (id !== reportId || state.mode !== "server" || state.year !== year) return;
            state.serverData = data;
            state.phraseDeck = [];
            state.heatmapMapKey = (data.heatmap.maps && data.heatmap.maps[0]) ? data.heatmap.maps[0].map_key : "box";
            state.heatmapActiveHotspot = -1;
            srvCam.setMap(state.heatmapMapKey, true);
            renderServerDashboard(data);
            setLoading(false);
            $("#server-dashboard").removeClass("d-none");
            redrawVisibleQuoteMaps();
            syncActionButtons(false);
            syncDossierToc();
        } catch (xhr) {
            if (id !== reportId || state.mode !== "server" || state.year !== year) return;
            setLoading(false, xhr.responseJSON?.error || "Ошибка загрузки серверных итогов.");
        }
    }

    async function loadPlayerWrapped(ckey, chars) {
        closeQuoteMapDialog();
        const year = state.year;
        setLoading(true);
        const id = reportId;
        $("#player-dashboard").addClass("d-none");
        syncActionButtons(false);
        try {
            const data = await requestReport("/api/wrapped/player", {
                year,
                ckey: ckey || "",
                chars: Array.isArray(chars) ? chars : [],
            }, id);
            if (id !== reportId || state.mode !== "player" || state.year !== year) return;
            state.playerData = data;
            state.playerPhraseDeck = [];
            resetPlayerAnnouncesState();
            state.playerHeatmapMapKey = (data.deaths?.death_maps && data.deaths.death_maps[0]) ? data.deaths.death_maps[0].map_key : "box";
            state.playerHeatmapActiveHotspot = -1;
            renderPlayerDashboard(data);
            setLoading(false);
            $("#player-dashboard").removeClass("d-none");
            syncBioFlavorOverflow();
            redrawVisibleQuoteMaps();
            syncActionButtons(true);
            syncDossierToc();
            drawPoster();
        } catch (xhr) {
            if (id !== reportId || state.mode !== "player" || state.year !== year) return;
            setLoading(false, xhr.responseJSON?.error || "Ошибка загрузки личного досье.");
        }
    }

    // ==================== RENDER SERVER ====================
    function setDeltaPill(sel, deltaPct, prevYear, prefix = "") {
        const el = $(sel);
        if (!prevYear) {
            el.addClass("d-none");
            return;
        }
        const sign = deltaPct > 0 ? "+" : "";
        const cls = deltaPct > 2 ? "delta-up" : (deltaPct < -2 ? "delta-down" : "delta-flat");
        el.attr("class", `delta-pill ${cls}`)
            .text(`${prefix}${sign}${fmtPct(deltaPct)} к ${prevYear}`)
            .removeClass("d-none");
    }

    function renderOverview(ov) {
        $("#srv-total-rounds").text(fmtNum(ov.total_rounds));
        setDeltaPill("#srv-rounds-delta", ov.rounds_delta_pct, ov.has_prev_year ? ov.prev_year : 0);
        $("#srv-total-hours")
            .text(`Всего ${formatTotalDaysFromHours(ov.total_hours)} раундов · ср. ${ov.avg_duration_min} мин.`)
            .attr("title", `Суммарная длительность всех раундов года: ${fmtNum(ov.total_hours)} ч.`);

        $("#srv-total-crew").text(fmtNum(ov.total_crew_entries));
        setDeltaPill("#srv-crew-delta", ov.avg_crew_delta_pct, ov.has_prev_year ? ov.prev_year : 0, "ср. ");
        if (ov.has_prev_year && ov.prev_year) {
            $("#srv-crew-delta").attr(
                "title",
                `Сравнение среднего числа сотрудников за смену: ${fmtDec(ov.avg_crew_per_round)} против ${fmtDec(ov.prev_year_avg_crew)} в ${ov.prev_year} г.`
            );
        } else {
            $("#srv-crew-delta").removeAttr("title");
        }
        const peakLink = ov.peak_crew_round.round_id
            ? roundDateLink(ov.peak_crew_round.round_id, ov.peak_crew_round.date)
            : "";
        $("#srv-peak-crew").html(`В среднем ${fmtDec(ov.avg_crew_per_round)} за смену · Пик: ${ov.peak_crew}${peakLink ? ` (${peakLink})` : ""}`)
            .attr("title", "Среднее по сменам, в которых кто-то играл. Учитываются входы за экипаж.");

        $("#srv-survival-rate").text(fmtPct(ov.survival_rate));
        $("#srv-escape-rate").text(`На шаттле эвакуировалось: ${fmtPct(ov.escape_rate)}`);

        const blood = ov.bloodiest_round || {};
        $("#srv-blood-val").text(blood.label || "—");
        const bloodLink = blood.round_id ? roundDateLink(blood.round_id, blood.date) : "";
        const bloodParts = [bloodLink, blood.sub_text ? esc(blood.sub_text) : ""].filter(Boolean);
        $("#srv-blood-sub").html(bloodParts.length ? bloodParts.join(" · ") : "Нет данных");
        $("#srv-longest-val").text(ov.longest_round.label || "—");
        const longLink = ov.longest_round.round_id
            ? roundDateLink(ov.longest_round.round_id, ov.longest_round.date)
            : "";
        const longParts = [longLink, ov.longest_round.sub_text ? esc(ov.longest_round.sub_text) : ""].filter(Boolean);
        $("#srv-longest-sub").html(longParts.join(" · "));

        $("#srv-unique-entities").html(
            `Уникальных персонажей: <b>${fmtNum(ov.unique_characters)}</b> · ` +
            `Сикеев на рольках: <b>${fmtNum(ov.unique_antag_ckeys)}</b>`
        );
    }

    function renderActivity(d) {
        const monthlyLabels = d.monthly_activity.map(m => MONTHS_RU[m.month - 1]);
        $("#chart-srv-monthly").attr(
            "aria-label",
            d.monthly_activity.map((m, i) => `${monthlyLabels[i]}: раундов ${m.rounds}, средний экипаж ${m.avg_crew}`).join(", ")
        );
        // Monthly chart
        makeChart("chart-srv-monthly", {
            type: "bar",
            data: {
                labels: monthlyLabels,
                datasets: [
                    {
                        label: "Раундов",
                        data: d.monthly_activity.map(m => m.rounds),
                        backgroundColor: ARCHIVAL_INK.blue,
                        yAxisID: "y",
                    },
                    {
                        label: "Средний экипаж",
                        data: d.monthly_activity.map(m => m.avg_crew),
                        type: "line",
                        borderColor: ARCHIVAL_INK.stamp,
                        yAxisID: "y1",
                    }
                ]
            },
            options: paperDualAxisChartOptions("Раунды", "Ср. экипаж", {
                yColor: ARCHIVAL_INK.blue,
                y1Color: ARCHIVAL_INK.stamp,
                yInteger: true,
            }),
        });

        const hourlyLabels = d.hourly_activity.map(h => `${String(h.hour).padStart(2, "0")}:00`);
        $("#chart-srv-hourly").attr(
            "aria-label",
            d.hourly_activity.map((h, i) => `${hourlyLabels[i]}: средний экипаж ${h.avg_crew}`).join(", ")
        );
        // Hourly chart
        makeChart("chart-srv-hourly", {
            type: "bar",
            data: {
                labels: hourlyLabels,
                datasets: [{
                    label: "Ср. экипаж",
                    data: d.hourly_activity.map(h => h.avg_crew),
                    backgroundColor: ARCHIVAL_INK.amber,
                    maxBarThickness: 20,
                }]
            },
            options: paperSingleChartOptions({
                showLegend: false,
                xTicks: { maxRotation: 0, autoSkipPadding: 10 },
            }),
        });
    }

    function renderPlayerNumbers(d) {
        $("#plr-total-shifts").closest(".col-6").toggleClass("d-none", !d.crew.total_shifts);
        $("#plr-survival").closest(".col-6").toggleClass("d-none", !d.crew.total_shifts && !d.deaths.total_deaths);
        $("#plr-antag-rounds").closest(".col-6").toggleClass("d-none", !d.disputed_name && !d.antag.antag_rounds);
        $("#plr-targeted-count").closest(".col-6").toggleClass("d-none", !d.targeted.times_targeted);
        $("#plr-total-shifts").text(fmtNum(d.crew.total_shifts));
        $("#plr-active-days").text(pluralRu(d.crew.active_days, "активный день", "активных дня", "активных дней"));
        $("#plr-survival").text(fmtPct(d.crew.survival_rate));
        $("#plr-deaths-sub").text(`Смертей: ${fmtNum(d.deaths.total_deaths)} (суицидов: ${d.deaths.suicides})`);
        $("#plr-antag-rounds").text(d.disputed_name ? "—" : fmtNum(d.antag.antag_rounds));
        const deltaSign = d.antag.year_mmr_delta >= 0 ? "+" : "";
        $("#plr-antag-winrate").text(d.disputed_name ? "Несколько владельцев имени" : `WR: ${fmtPct(d.antag.winrate)} · ΔMMR: ${deltaSign}${d.antag.year_mmr_delta}`);
        $("#plr-targeted-count").text(fmtNum(d.targeted.times_targeted));
        $("#plr-targeted-surv").text(`Пережито: ${d.targeted.survived_target} (${fmtPct(d.targeted.survival_pct)})`);
    }

    function renderServerDashboard(d) {
        const ov = d.overview;
        renderOverview(ov);
        renderActivity(d);

        // Servers (hide redundant 100% bar when only 1 server was active in the year)
        const serversList = d.servers || [];
        if (serversList.length <= 1) {
            $("#srv-servers-block").addClass("d-none");
            $("#srv-maps-card-title").text("Карты года");
        } else {
            $("#srv-servers-block").removeClass("d-none");
            $("#srv-maps-card-title").text("Серверы и карты");
            renderShiftShares("#srv-servers-list", serversList, ov.total_rounds);
        }
        renderShiftShares("#srv-maps-table", d.top_maps, ov.total_rounds);
        renderShiftShares("#srv-modes-table", d.top_modes, ov.total_rounds);

        const chronicles = d.chronicles || [];
        $("#srv-col-chronicles").toggleClass("d-none", !chronicles.length);
        $("#srv-chronicles-list").html(chronicles.map(c =>
            `<div><time>${esc(fmtDayMonthRu(c.date))}</time> ${esc(c.event)}</div>`
        ).join("")).scrollTop(0);

        // Chaos, Economy & Bureaucracy split by archival domain
        const ce = d.chaos_and_economy;
        const faxPart = ce.faxes_sent > 0 && ce.faxes_answered <= ce.faxes_sent
            ? `факсов: ${fmtNum(ce.faxes_sent)} (отв. ${Math.round(ce.faxes_answered * 100 / ce.faxes_sent)}%)`
            : (ce.faxes_answered > 0
                ? `факсов: ${fmtNum(ce.faxes_sent)} (ответов ЦК: ${fmtNum(ce.faxes_answered)})`
                : `факсов: ${fmtNum(ce.faxes_sent)}`);
        const avgEmp = ov.total_rounds > 0 ? fmtDec(ce.emps_count / ov.total_rounds, 1) : "0";

        // Case II: Economy, Supply & Station Daily Life ledger
        renderInventory(ce, ov.prev_year);

        // Case IV: Chancellery header summary & Case VI: Awards summary
        $("#srv-centcom-kpis").text(
            `${faxPart} · объявлений: ${fmtNum(ce.station_announces)} · без капитана: ${fmtPct(ce.captainless_pct)}`
        );
        $("#srv-awards-totals").text(
            `медалей: ${fmtNum(ce.medals_awarded)} · ачивок: ${fmtNum(ce.achievements_got)}`
        );

        // Case III: 6 Focused Hazard Slips
        const sixthHazard = (ce.power_loss_events > 0 || ce.events_endured > 0)
            ? { val: fmtNum(ce.power_loss_events), lbl: "Обесточиваний", sub: `Событий: ${fmtNum(ce.events_endured)} · Погибло глав: ${fmtNum(ce.dead_command)}` }
            : { val: fmtPct(ce.captainless_pct), lbl: "Смены без капитана", sub: `С капитаном прошло ${fmtNum(ce.rounds_with_captain)} смен` };

        const chaosCards = [
            { alert: true, val: fmtNum(ce.total_deaths), lbl: "Смертей за год", sub: `Из них самоубийств: ${fmtNum(ce.suicides_count)}` },
            { alert: true, val: fmtNum(ce.explosions_count), lbl: "Взрывов", sub: `Мощных (≥3): ${fmtNum(ce.big_explosions_count)}` },
            { alert: false, val: fmtNum(ce.emps_count), lbl: "ЭМИ-взрывов", sub: `В среднем ${avgEmp} за смену` },
            { alert: true, val: fmtNum(ce.nuked_count), lbl: "Ядерных взрывов", sub: `Убито оперативников: ${fmtNum(ce.ops_killed)}` },
            { alert: true, val: fmtNum(ce.narsie_count), lbl: "Призывов Нар-Си", sub: `Раундов культа: ${fmtNum(d.antag_meta?.cult?.rounds || 0)}` },
            Object.assign({ alert: false }, sixthHazard),
        ];
        let chaosHtml = "";
        for (const c of chaosCards) {
            chaosHtml += `<div class="col-6 col-md-4">
                <div class="kpi-slip${c.alert ? " is-alert" : ""}">
                    <div class="kpi-label">${esc(c.lbl)}</div>
                    <div class="kpi-value${c.alert ? " is-stamp" : ""}">${esc(c.val)}</div>
                    <div class="kpi-sub">${esc(c.sub || "")}</div>
                </div>
            </div>`;
        }
        $("#srv-chaos-grid").html(chaosHtml);
        window.TauTape?.applyBatch(document.querySelectorAll("#server-dashboard .kpi-slip"));

        // Democracy, Ratings & Verdicts
        renderServerDemocracy(d.democracy || {}, d.hall_of_fame || {});

        // Heatmap & CentCom Survival Briefing
        renderServerHeatmap(d.heatmap);
        renderServerSurvivalBriefing(d);

        // Blackbox Telemetry & EORG Arena
        renderServerTelemetry(d.telemetry);
        renderCommunity(d.community || {});

        // Syndicate & Cult Meta
        renderAntagTable("#srv-factions-table", "Фракция", d.antag_meta.team_factions || []);
        renderAntagTable("#srv-solo-table", "Роль", d.antag_meta.solo_roles || []);
        renderPurchaseTable("#srv-uplink-table", "Предмет", d.antag_meta.top_uplink_items || []);
        renderStealTable("#srv-steal-table", d.antag_meta.top_steal_targets || []);
        if (d.antag_meta.ian_meat_count > 0) {
            $("#srv-ian-callout").html(
                `<div class="crt-alert-line">` +
                `Корги Яна пустили на шашлык <b>${fmtNum(d.antag_meta.ian_meat_count)}</b> раз за год` +
                `</div>`
            );
        } else {
            $("#srv-ian-callout").empty();
        }

        const renderMiniList = (sel, items) => {
            if (!items || items.length === 0) {
                $(sel).html('<span class="text-muted">Нет данных</span>');
                return;
            }
            $(sel).html(`<div class="crt-kv-list">${items.map(i =>
                crtKvRow(esc(i.name), `${i.count} <small class="text-muted">(${fmtPct(i.winrate)})</small>`, " text-warning")
            ).join("")}</div>`);
        };
        renderMiniList("#srv-ling-list", d.antag_meta.top_ling_powers);
        renderMiniList("#srv-wizard-list", d.antag_meta.top_wizard_spells);

        const cult = d.antag_meta.cult;
        const cultRows = [
            crtKvRow("Принесено жертв", fmtNum(cult.sacrificed)),
            crtKvRow("Призывов Нар-Си", fmtNum(cult.narsie_summons)),
        ];
        if (cult.anomalies_destroyed > 0) {
            cultRows.push(crtKvRow("Аномалий культа", fmtNum(cult.anomalies_destroyed)));
        }
        if (cult.banana_rituals > 0) {
            cultRows.push(crtKvRow("Банановых ритуалов", fmtNum(cult.banana_rituals)));
        }
        let cultHtml = `
            <div class="crt-stat-grid">
                <div class="crt-stat-cell"><div class="crt-stat-val text-danger">${fmtNum(cult.rounds)}</div><div class="crt-stat-lbl">культов</div></div>
                <div class="crt-stat-cell"><div class="crt-stat-val">${fmtNum(cult.converted)}</div><div class="crt-stat-lbl">обращено</div></div>
                <div class="crt-stat-cell"><div class="crt-stat-val text-success">${fmtNum(cult.runes_drawn)}</div><div class="crt-stat-lbl">рун</div></div>
            </div>
            <div class="crt-kv-list mb-2">${cultRows.join("")}</div>
            ${(cult.top_rites || []).length ? `<div class="crt-tag-row mb-1">${cult.top_rites.map(r => `<span class="crt-tag">[${esc(r.name)}: ${r.count}]</span>`).join("")}</div>` : ""}
            ${(cult.top_aspects || []).length ? `<div class="crt-tag-row">${cult.top_aspects.map(a => `<span class="crt-tag">[${esc(a.name)}: ${a.count}]</span>`).join("")}</div>` : ""}
        `;
        $("#srv-cult-summary").html(cultHtml);

        // Nominations and department leaders
        const hof = d.hall_of_fame;
        renderNominationLeaders(hof.nominations || []);
        renderJobLeaders(hof.job_leaders || []);
        renderBlast(ce);

        // Combined Deadliest & Safest Jobs tables
        renderJobRiskTable("#srv-hof-deadliest-jobs", hof.deadliest_jobs || [], false);
        renderJobRiskTable("#srv-hof-safest-jobs", hof.safest_jobs || [], true);

        // Species & Departments progress bars
        renderProgressList("#srv-species-bars", hof.species || [], "");
        renderProgressList("#srv-depts-bars", hof.departments || [], "");

        // Quotes, Medals/Achievements & Teletype
        renderServerQuotes();
        renderServerMedalsAchievements();
        initServerAnnounces(d.year || state.year);
    }

    const BAN_JOB_RU = {
        "Command": "Командование (отдел)",
        "Security": "Служба безопасности (отдел)",
        "Head of Security": "Глава службы безопасности",
        "Security Officer": "Офицер СБ",
        "Warden": "Смотритель",
        "Detective": "Детектив",
        "Forensic Technician": "Криминалист",
        "Security Cadet": "Кадет СБ",
        "Blueshield Officer": "Офицер «Синий щит»",
        "Captain": "Капитан",
        "Head of Personnel": "Глава персонала",
        "Chief Engineer": "Старший инженер",
        "Chief Medical Officer": "Главный врач",
        "Research Director": "Научный руководитель",
        "Station Engineer": "Инженер",
        "Atmospheric Technician": "Атмосферный техник",
        "Technical Assistant": "Технический ассистент",
        "Medical Doctor": "Врач",
        "Paramedic": "Парамедик",
        "Chemist": "Химик",
        "Geneticist": "Генетик",
        "Virologist": "Вирусолог",
        "Psychiatrist": "Психиатр",
        "Medical Intern": "Интерн",
        "Scientist": "Учёный",
        "Roboticist": "Робототехник",
        "Xenobiologist": "Ксенобиолог",
        "Xenoarchaeologist": "Ксеноархеолог",
        "Research Assistant": "Лаборант",
        "Quartermaster": "Квартирмейстер",
        "Cargo Technician": "Грузчик",
        "Shaft Miner": "Шахтёр",
        "Recycler": "Утилизатор",
        "Chaplain": "Священник",
        "Internal Affairs Agent": "Агент ВД",
        "Bartender": "Бармен",
        "Chef": "Повар",
        "Botanist": "Ботаник",
        "Janitor": "Уборщик",
        "Librarian": "Библиотекарь",
        "Clown": "Клоун",
        "Mime": "Мим",
        "Assistant": "Ассистент",
        "AI": "ИИ",
        "Cyborg": "Киборг",
        "pAI": "pAI",
        "Maintenance Drone": "Дрон техобслуживания",
        "Traitor": "Предатель",
        "Syndicate": "Синдикат",
        "Changeling": "Генокрад",
        "Cultist": "Культист",
        "Wizard": "Маг",
        "Revolutionary": "Революционер",
        "Abductor": "Абдуктор",
        "Blob": "Блоб",
        "Shadowling": "Тенелинг",
        "Ninja": "Ниндзя",
        "Operative": "Ядерный оперативник",
        "Raider": "Рейдер Воксов",
        "Replicator": "Репликатор",
        "Families": "Семьи",
        "Malf AI": "Сбойный ИИ",
        "Emergency Response Team": "ОБР",
        "Ghostly Roles": "Призрачные роли",
        "Mouse": "Мышь",
        "Imposter": "Самозванец",
        "Barber": "Парикмахер",
        "Test Subject": "Подопытный",
        "Xenomorph": "Ксеноморф",
        "Special": "Особые роли",
    };

    const WHITELIST_ROLE_RU = {
        unathi: "Унатхи",
        skrell: "Скреллы",
        tajaran: "Таяры",
        machine: "IPC / Синтетики",
        ipc: "IPC / Синтетики",
        vox: "Воксы",
        diona: "Дионы",
        pluvian: "Плювиане",
        ian: "Иан",
        abductor: "Абдукторы",
        command: "Главы отделов",
    };

    function translateBanJob(role) {
        return BAN_JOB_RU[role] || role;
    }

    function translateWhitelistRole(role) {
        const key = String(role || "").trim().toLowerCase();
        return WHITELIST_ROLE_RU[key] || role;
    }

    function formatBanDuration(minutes) {
        const mins = Number(minutes || 0);
        if (mins >= 525600) {
            return `${(mins / 525600).toFixed(1).replace(".", ",")} г.`;
        }
        if (mins >= 2880) {
            return pluralRu(Math.round(mins / 1440), "день", "дня", "дней");
        }
        return `${fmtNum(Math.round(mins / 60))} ч`;
    }

    function buildBanJobsListHtml(bans) {
        const detail = bans.by_job_detail || {};
        const detailEntries = Object.entries(detail);
        const hasSingle = detailEntries.some(([, st]) => (st.single || 0) > 0);
        const mode = (state.banJobsMode === "single" && hasSingle) ? "single" : "all";

        let items = [];
        if (detailEntries.length > 0) {
            items = detailEntries
                .map(([role, st]) => ({
                    role,
                    ru: translateBanJob(role),
                    count: mode === "single" ? (st.single || 0) : (st.total || 0),
                    single: st.single || 0,
                    batch: st.batch || 0,
                }))
                .filter(x => x.count > 0);
        } else {
            items = Object.entries(bans.by_job || {})
                .map(([role, count]) => ({
                    role,
                    ru: translateBanJob(role),
                    count: Number(count || 0),
                    single: 0,
                    batch: 0,
                }))
                .filter(x => x.count > 0);
        }

        items.sort((a, b) => b.count - a.count || a.ru.localeCompare(b.ru, "ru"));
        if (!items.length) {
            return {
                html: `<div class="small text-muted py-2">Нет данных по ролям в этом режиме.</div>`,
                countLabel: "0 ролей",
            };
        }

        const totalHits = items.reduce((acc, it) => acc + it.count, 0);
        const maxHits = Math.max(1, items[0].count);
        let place = 1;
        const html = items.map((it, i) => {
            if (i && items[i - 1].count !== it.count) place = i + 1;
            const sharePct = totalHits > 0 ? ((it.count * 100) / totalHits).toFixed(1).replace(".", ",") : "0";
            const meta = (mode === "all" && detailEntries.length > 0 && it.batch > 0)
                ? ` <span class="brig-job-meta">(${fmtNum(it.single)} точ. / ${fmtNum(it.batch)} пак.)</span>`
                : "";
            return `<div class="brig-job">
                <span>#${place}</span>
                <div>
                    <div class="brig-job-name">${esc(it.ru)}${meta}</div>
                    <div class="brig-track"><div style="width:${barWidthPct(it.count, maxHits).toFixed(1)}%"></div></div>
                </div>
                <b>${fmtNum(it.count)} <small>${sharePct}%</small></b>
            </div>`;
        }).join("");

        return {
            html,
            countLabel: pluralRu(items.length, "роль", "роли", "ролей"),
        };
    }

    function buildLibraryBooksHtml({ featured_books = [], recent_books = [] }) {
        const libCatRu = { Fiction: "Проза", "Non-Fiction": "Нон-фикшн", Reference: "Справочники", Religion: "Религия", Other: "Другое" };
        const hasFeatured = featured_books.length > 0;
        const hasRecent = recent_books.length > 0;
        if (!hasFeatured && !hasRecent) return "";
        const useRecent = state.libBooksTab === "recent" && hasRecent;
        const books = useRecent ? recent_books : (hasFeatured ? featured_books : recent_books);
        return books.map(b => `<div class="lib-book-item">
            <div class="lib-book-title">«${esc(b.title)}»</div>
            <div class="lib-book-meta">
                <span>${esc(b.author || "Неизвестный автор")}</span>
                <span>${esc(libCatRu[b.category] || b.category)} · ${fmtNum(b.chars)} зн.</span>
            </div>
        </div>`).join("");
    }

    function renderCommunity({
        monthly = [],
        cohorts = [],
        bans,
        whitelist,
        library,
        prev_year_new_players = 0,
        prev_year_active_players = 0,
        featured_books = [],
        recent_books = [],
    } = {}) {
        const activity = [];
        const lifeCols = [];
        const records = [];
        const sum = (rows, key) => rows.reduce((n, r) => n + (Number(r[key]) || 0), 0);
        const col = (title, content) => `<div class="sheet-col"><h4 class="sheet-col-title">${esc(title)}</h4>${content}</div>`;
        const table = (headers, rows) => `<table class="wrapped-table community-table">
            <thead><tr>${headers.map(h => `<th>${esc(h)}</th>`).join("")}</tr></thead>
            <tbody>${rows.map(row => `<tr>${row.map(cell =>
                `<td>${typeof cell === "number" ? fmtNum(cell) : esc(cell)}</td>`).join("")}</tr>`).join("")}</tbody>
        </table>`;

        destroyChart("chart-srv-newcomers");
        destroyChart("chart-srv-playtime");

        // 1. Cohorts & Generation Pyramid
        if (cohorts.length) {
            const totalActive = sum(cohorts, "active");
            const totalLogins = sum(cohorts, "logins");
            const currentCohort = cohorts.find(c => c.joined === state.year);
            const newcomersCount = currentCohort ? currentCohort.active : sum(monthly, "new");
            const hasActive5d = cohorts.some(c => (c.active_5d || 0) > 0);
            const hasRegular20d = cohorts.some(c => (c.regular_20d || 0) > 0);

            let deltaBadge = "";
            if (prev_year_new_players > 0 && newcomersCount > 0) {
                const diffPct = Math.round(((newcomersCount - prev_year_new_players) * 100) / prev_year_new_players);
                const sign = diffPct > 0 ? "+" : (diffPct < 0 ? "−" : "");
                const cls = diffPct >= 0 ? "is-up" : "is-down";
                deltaBadge = `<span class="community-delta ${cls}" title="По сравнению с ${state.year - 1} годом (${fmtNum(prev_year_new_players)})">${sign}${Math.abs(diffPct)}%</span>`;
            }

            let retVal = "—";
            let retLabel = "Остались";
            let retSub = "Нет данных";
            if (currentCohort && currentCohort.active > 0) {
                if (hasActive5d) {
                    const cnt = currentCohort.active_5d || 0;
                    retVal = `${((100 * cnt) / currentCohort.active).toFixed(1).replace(".", ",")}%`;
                    retLabel = "Остались (5+ дн.)";
                    retSub = hasRegular20d
                        ? `${fmtNum(cnt)} из ${fmtNum(currentCohort.active)} · 20+ дн.: ${fmtNum(currentCohort.regular_20d || 0)}`
                        : `${fmtNum(cnt)} из ${fmtNum(currentCohort.active)}`;
                } else {
                    const cnt = currentCohort.retained || 0;
                    retVal = `${((100 * cnt) / currentCohort.active).toFixed(1).replace(".", ",")}%`;
                    retLabel = "Набрали 1 000+ мин";
                    retSub = `${fmtNum(cnt)} из ${fmtNum(currentCohort.active)}`;
                }
            }

            const weightedTenure = cohorts.reduce((acc, c) => acc + Math.max(0, state.year - c.joined) * (c.active || 0), 0);
            const avgTenure = totalActive > 0 ? `${(weightedTenure / totalActive).toFixed(1).replace(".", ",")} г.` : "—";

            const eraDefs = [
                { key: "dino", name: "Динозавры Тау", color: ARCHIVAL_INK.blue, match: y => y <= 2017 && y < state.year },
                { key: "vets", name: "Ветераны", color: ARCHIVAL_INK.teal, match: y => y >= 2018 && y <= 2020 && y < state.year },
                { key: "core", name: "Основной костяк", color: ARCHIVAL_INK.green, match: y => y >= 2021 && y <= 2023 && y < state.year },
                { key: "wave", name: "Новая волна", color: ARCHIVAL_INK.amber, match: y => y >= 2024 && y < state.year },
                { key: "rookies", name: hasRegular20d ? "Новички года" : "Новые аккаунты", color: ARCHIVAL_INK.stamp, match: y => y === state.year },
            ];
            const eras = eraDefs.map(def => {
                const grp = cohorts.filter(c => def.match(c.joined));
                if (!grp.length) return null;
                const years = grp.map(c => c.joined);
                const minY = Math.min(...years);
                const maxY = Math.max(...years);
                return {
                    ...def,
                    range: minY === maxY ? String(minY) : `${minY}–${maxY}`,
                    active: sum(grp, "active"),
                    regular20d: sum(grp, "regular_20d"),
                    logins: sum(grp, "logins"),
                };
            }).filter(Boolean);
            const pyramidTotal = hasRegular20d ? sum(cohorts, "regular_20d") : totalActive;
            const maxEraVal = Math.max(1, ...eras.map(e => hasRegular20d ? e.regular20d : e.active));

            const pyramidHtml = eras.map(e => {
                const val = hasRegular20d ? e.regular20d : e.active;
                const sharePct = pyramidTotal > 0 ? ((100 * val) / pyramidTotal).toFixed(1).replace(".", ",") : "0";
                const loginPct = totalLogins > 0 ? ((100 * e.logins) / totalLogins).toFixed(1).replace(".", ",") : "0";
                const barW = barWidthPct(val, maxEraVal).toFixed(1);
                const metaText = hasRegular20d ? `из ${fmtNum(e.active)}` : `${loginPct}% входов`;
                return `<div class="community-pyramid-row">
                    <div class="community-pyramid-head">
                        <span><b>${esc(e.range)}</b> · ${esc(e.name)}</span>
                        <span class="community-pyramid-val"><b>${sharePct}%</b> (${fmtNum(val)}) <small>· ${metaText}</small></span>
                    </div>
                    <div class="community-pyramid-track"><div style="width:${barW}%;--pencil-tone:${e.color}"></div></div>
                </div>`;
            }).join("");

            let activeDelta = "";
            if (prev_year_active_players > 0 && totalActive > 0) {
                const diffPct = Math.round(((totalActive - prev_year_active_players) * 100) / prev_year_active_players);
                const sign = diffPct > 0 ? "+" : (diffPct < 0 ? "−" : "");
                activeDelta = ` (${sign}${Math.abs(diffPct)}% к ${state.year - 1})`;
            }
            let tenureLine = `Всего заходили: <b>${fmtNum(totalActive)}</b>${esc(activeDelta)}`;
            if (hasRegular20d) {
                if (!monthly.length) {
                    const reg20 = sum(cohorts, "regular_20d");
                    const regPct = totalActive > 0 ? ((100 * reg20) / totalActive).toFixed(1).replace(".", ",") : "0";
                    tenureLine += ` · Ядро (20+ дн.): <b>${fmtNum(reg20)}</b> (${regPct}%)`;
                }
            } else {
                tenureLine += ` · 1 000+ м: <b>${fmtNum(sum(cohorts, "retained"))}</b> · 10 000+ м: <b>${fmtNum(sum(cohorts, "veterans"))}</b> · 50 000+ м: <b>${fmtNum(sum(cohorts, "hardcore"))}</b>`;
            }

            const detailHeaders = hasActive5d
                ? ["Год", "Аккаунтов", "Входов", "5+ дн.", "20+ дн."]
                : ["Год", "Аккаунтов", "Входов", "1 000+ мин"];
            const detailRows = cohorts.map(c => hasActive5d
                ? [String(c.joined), c.active, c.logins, c.active_5d || 0, c.regular_20d || 0]
                : [String(c.joined), c.active, c.logins, c.retained]);

            activity.push(col("Поколения", `
                <div class="community-kpi-grid">
                    <div class="community-kpi">
                        <div class="community-kpi-val is-blue">+${fmtNum(newcomersCount)} ${deltaBadge}</div>
                        <div class="community-kpi-label">Новых аккаунтов</div>
                    </div>
                    <div class="community-kpi">
                        <div class="community-kpi-val is-teal">${retVal}</div>
                        <div class="community-kpi-label">${esc(retLabel)}</div>
                        <div class="community-kpi-sub">${esc(retSub)}</div>
                    </div>
                    <div class="community-kpi">
                        <div class="community-kpi-val is-gold">${avgTenure}</div>
                        <div class="community-kpi-label">Средний стаж</div>
                    </div>
                </div>
                <div class="sheet-sublabel">${hasRegular20d ? "Пирамида поколений (20+ дн.)" : "Пирамида поколений"}</div>
                <div class="community-pyramid">${pyramidHtml}</div>
                <div class="sheet-note mt-2">${tenureLine}</div>
                <details class="archive-details"><summary>Таблица по годам (все ${fmtNum(totalActive)})</summary>
                    ${table(detailHeaders, detailRows)}
                </details>`));
        }

        // 2. Monthly Online & Newcomers
        if (monthly.length) {
            const totalLogins = sum(monthly, "logins");
            const totalNight = sum(monthly, "night");
            const nightPct = totalLogins > 0 ? ((100 * totalNight) / totalLogins).toFixed(1).replace(".", ",") : "0";
            const peakMonthRow = monthly.reduce((best, cur) => (cur.unique > best.unique ? cur : best), monthly[0]);
            const peakMonthName = MONTHS_RU[(peakMonthRow.month || 1) - 1] || "";
            const totalCohortActive = sum(cohorts, "active");
            const hasCore20d = cohorts.some(c => (c.regular_20d || 0) > 0);
            const core20d = sum(cohorts, "regular_20d");
            const core20dPct = totalCohortActive > 0 ? ((100 * core20d) / totalCohortActive).toFixed(1).replace(".", ",") : "0";
            const midKpiHtml = hasCore20d
                ? `<div class="community-kpi">
                        <div class="community-kpi-val is-blue">${fmtNum(core20d)}</div>
                        <div class="community-kpi-label">Ядро (20+ дн.)</div>
                        <div class="community-kpi-sub">${core20dPct}% от ${fmtNum(totalCohortActive)}</div>
                    </div>`
                : `<div class="community-kpi">
                        <div class="community-kpi-val is-blue">${fmtNum(totalLogins)}</div>
                        <div class="community-kpi-label">Всего входов</div>
                    </div>`;

            activity.push(col("По месяцам", `
                <div class="community-kpi-grid">
                    <div class="community-kpi">
                        <div class="community-kpi-val is-teal">${fmtNum(peakMonthRow.unique)}</div>
                        <div class="community-kpi-label">Пик за месяц</div>
                        <div class="community-kpi-sub">${esc(peakMonthName)}</div>
                    </div>
                    ${midKpiHtml}
                    <div class="community-kpi">
                        <div class="community-kpi-val is-gold">${nightPct}%</div>
                        <div class="community-kpi-label">Ночных (00–06)</div>
                        <div class="community-kpi-sub">${fmtNum(totalNight)} входов</div>
                    </div>
                </div>
                <div class="chart-box"><canvas id="chart-srv-newcomers" role="img"></canvas></div>`));
        }

        if (activity.length) {
            const gridCls = activity.length > 1 ? "sheet-grid-2" : "";
            $("#srv-community-activity").removeClass("d-none").html(`
                <div class="sheet-header">
                    <div class="sheet-header-left">
                        <span class="sheet-form-code">ФОРМА ЕР-03</span>
                        <h3 class="sheet-title">Аудитория и поколения</h3>
                    </div>
                    <span class="sheet-meta">по логу подключений</span>
                </div>
                <div class="sheet-grid ${gridCls}">${activity.join("")}</div>
            `);
        } else {
            $("#srv-community-activity").addClass("d-none").empty();
        }

        if (monthly.length) {
            const labels = monthly.map(m => MONTHS_RU[m.month - 1]);
            const newValues = monthly.map(m => m.new);
            const uniqueValues = monthly.map(m => m.unique);
            $("#chart-srv-newcomers").attr("aria-label", labels.map((l, i) => `${l}: новых аккаунтов ${newValues[i]}, активных ${uniqueValues[i]}`).join(", "));
            const options = paperDualAxisChartOptions("Новые аккаунты", "Активных за месяц", {
                yColor: ARCHIVAL_INK.green,
                y1Color: ARCHIVAL_INK.blue,
                yInteger: true,
                y1Integer: true,
                yGrace: "16%",
                y1Grace: "10%",
                afterBody(items) {
                    const idx = items?.[0]?.dataIndex;
                    if (idx === undefined || !monthly[idx]) return [];
                    const m = monthly[idx];
                    const nPct = m.logins > 0 ? ((100 * m.night) / m.logins).toFixed(1).replace(".", ",") : "0";
                    return [`Входов: ${fmtNum(m.logins)} (ночных ${nPct}%)`];
                }
            });
            makeChart("chart-srv-newcomers", {
                data: {
                    labels,
                    datasets: [
                        {
                            type: "bar",
                            label: "Новые аккаунты",
                            data: newValues,
                            backgroundColor: ARCHIVAL_INK.green,
                            yAxisID: "y",
                        },
                        {
                            type: "line",
                            label: "Активных за месяц",
                            data: uniqueValues,
                            yAxisID: "y1",
                            borderColor: ARCHIVAL_INK.blue,
                        }
                    ]
                },
                options,
            });
        }

        // 3. Bans ("Космо-ГУЛАГ") & Job Bans
        if (bans) {
            const types = {
                PERMABAN: "Бессрочные баны",
                TEMPBAN: "Временные баны",
                JOB_PERMABAN: "Бессрочные запреты ролей",
                JOB_TEMPBAN: "Временные запреты ролей",
                CHAT_TEMPBAN: "Муты чата",
                CHAT_PERMABAN: "Бессрочные муты",
            };
            const counts = Object.entries(bans.by_type || {}).sort((a, b) => b[1] - a[1]);
            const total = counts.reduce((n, [, count]) => n + count, 0);
            const amnestyPct = total > 0 ? ((100 * (bans.unbanned || 0)) / total).toFixed(1).replace(".", ",") : "0";
            const tenureTotal = (bans.rookies || 0) + (bans.veterans || 0);
            const rookiePct = total > 0 ? ((100 * (bans.rookies || 0)) / total).toFixed(1).replace(".", ",") : "0";
            const veteranPct = total > 0 ? ((100 * (bans.veterans || 0)) / total).toFixed(1).replace(".", ",") : "0";
            const rawSub = bans.raw_rows > total ? `<div class="brig-kpi-sub">из ${fmtNum(bans.raw_rows)} строк</div>` : "";
            const hoursTotal = Math.round((bans.minutes || 0) / 60);

            records.push(`<div class="col"><section class="brig-record archive-sheet">
                <div class="brig-heading"><h3><i class="fa-solid fa-gavel"></i> Космо-ГУЛАГ</h3><span>СБ // ${state.year}</span></div>
                <div class="brig-kpi-grid">
                    <div class="brig-kpi">
                        <strong>${fmtNum(total)}</strong>
                        <span>Инцидентов</span>
                        ${rawSub}
                    </div>
                    <div class="brig-kpi" title="${esc(fmtNum(hoursTotal))} часов">
                        <strong>${esc(formatBanDuration(bans.minutes))}</strong>
                        <span>Общий срок</span>
                    </div>
                    <div class="brig-kpi">
                        <strong>${amnestyPct}%</strong>
                        <span>Амнистий</span>
                        <div class="brig-kpi-sub">${fmtNum(bans.unbanned)} снято</div>
                    </div>
                </div>
                <div class="brig-types">${counts.map(([type, count]) => {
                    const p = total > 0 ? ((100 * count) / total).toFixed(1).replace(".", ",") : "0";
                    return `<div><span>${esc(types[type] || type)}</span> <b>${fmtNum(count)} <small>${p}%</small></b></div>`;
                }).join("")}</div>
                <div class="brig-tenure mt-2">Новички до 16,7 ч — <b>${fmtNum(bans.rookies)} (${rookiePct}%)</b><br>
                Ветераны свыше 167 ч — <b>${fmtNum(bans.veterans)} (${veteranPct}%)</b>${tenureTotal < total ? `<br>Остальные — ${fmtNum(total - tenureTotal)}` : ""}</div>
            </section></div>`);

            const detailEntries = Object.entries(bans.by_job_detail || {});
            const hasSingle = detailEntries.some(([, st]) => (st.single || 0) > 0);
            const effectiveMode = (state.banJobsMode === "single" && hasSingle) ? "single" : "all";
            const { html: jobsHtml, countLabel } = buildBanJobsListHtml(bans);
            if (detailEntries.length || Object.keys(bans.by_job || {}).length) {
                const switchHtml = hasSingle ? `<div class="btn-group btn-group-sm brig-mode-switch" role="group" aria-label="Фильтр джоббанов">
                    <button type="button" class="btn brig-jobs-mode-btn ${effectiveMode === "single" ? "active" : ""}" data-mode="single" title="Только точечные баны конкретной роли">Точечные</button>
                    <button type="button" class="btn brig-jobs-mode-btn ${effectiveMode === "all" ? "active" : ""}" data-mode="all" title="Включая пакетные баны отделов и антагов">Все</button>
                </div>` : "";
                records.push(`<div class="col"><section class="brig-jobs archive-sheet">
                    <div class="brig-heading">
                        <h3><i class="fa-solid fa-user-lock"></i> Баны ролей</h3>
                        <div class="d-flex align-items-center gap-2 flex-wrap">
                            ${switchHtml}
                            <span id="brig-jobs-count">${esc(countLabel)}</span>
                        </div>
                    </div>
                    <div id="brig-jobs-body" class="brig-job-list" role="region" aria-label="Блокировки по ролям" tabindex="0">${jobsHtml}</div>
                </section></div>`);
            }
        }

        // 4. Library
        if (library) {
            const names = { Fiction: "Проза", "Non-Fiction": "Нон-фикшн", Reference: "Справочники", Religion: "Религия", Other: "Другое" };
            const categories = Object.entries(library).sort((a, b) => b[1].books - a[1].books);
            const books = sum(Object.values(library), "books");
            const chars = sum(Object.values(library), "chars");
            const avgChars = books ? Math.round(chars / books) : 0;

            const tagsHtml = categories.map(([k, v]) => {
                const pct = books > 0 ? Math.round((100 * v.books) / books) : 0;
                return `<span class="community-tag" title="${esc(fmtNum(v.chars))} знаков">${esc(names[k] || k)}: <b>${fmtNum(v.books)}</b> (${pct}%)</span>`;
            }).join("");

            const hasShowcase = featured_books.length > 0 || recent_books.length > 0;
            let showcaseHtml = "";
            if (hasShowcase) {
                const useRecent = state.libBooksTab === "recent" && recent_books.length > 0;
                const tabsHtml = (featured_books.length > 0 && recent_books.length > 0)
                    ? `<div class="btn-group btn-group-sm lib-books-tabs" role="group" aria-label="Выборка книг">
                        <button type="button" class="btn lib-books-tab-btn ${!useRecent ? "active" : ""}" data-tab="featured">Крупнейшие</button>
                        <button type="button" class="btn lib-books-tab-btn ${useRecent ? "active" : ""}" data-tab="recent">По убыванию ID</button>
                    </div>`
                    : "";
                showcaseHtml = `<div class="lib-books-head mt-2">
                        <span class="small fw-semibold">Каталог</span>
                        ${tabsHtml}
                    </div>
                    <div id="lib-books-body" class="lib-books-list mt-1" tabindex="0" role="region" aria-label="Издания библиотеки NT">${buildLibraryBooksHtml({ featured_books, recent_books })}</div>`;
            }

            lifeCols.push(col("Библиотека НТ", `
                <div class="community-total">${pluralRu(books, "книга", "книги", "книг")} <small>· ${fmtNum(chars)} знаков</small></div>
                <p class="sheet-note mb-2">За всё время${avgChars ? ` · в среднем ${fmtNum(avgChars)} зн. на издание.` : "."}</p>
                <div class="community-tags">${tagsHtml}</div>
                ${showcaseHtml}`));
        }

        // 5. Xeno Whitelist
        if (whitelist) {
            const roles = Object.entries(whitelist).sort((a, b) =>
                (b[1].granted - a[1].granted) || (b[1].revoked - a[1].revoked) || translateWhitelistRole(a[0]).localeCompare(translateWhitelistRole(b[0]), "ru")
            );
            const totalGranted = roles.reduce((acc, [, v]) => acc + (v.granted || 0), 0);
            const totalRevoked = roles.reduce((acc, [, v]) => acc + (v.revoked || 0), 0);
            const grantedRoles = roles.filter(([, v]) => (v.granted || 0) > 0);
            const revokedOnlyRoles = roles.filter(([, v]) => (v.granted || 0) === 0 && (v.revoked || 0) > 0);
            const maxGranted = Math.max(1, ...grantedRoles.map(([, v]) => v.granted || 0));

            const barsHtml = grantedRoles.map(([k, v]) => {
                const ru = translateWhitelistRole(k);
                const pct = totalGranted > 0 ? ((100 * v.granted) / totalGranted).toFixed(1).replace(".", ",") : "0";
                const w = barWidthPct(v.granted, maxGranted).toFixed(1);
                const revBadge = v.revoked > 0 ? ` <span class="wl-revoked-pill" title="Отозвано за год">−${fmtNum(v.revoked)}</span>` : "";
                return `<div class="wl-bar-row">
                    <div class="wl-bar-head">
                        <span>${esc(ru)}${revBadge}</span>
                        <b>${fmtNum(v.granted)} <small>(${pct}%)</small></b>
                    </div>
                    <div class="wl-bar-track"><div style="width:${w}%"></div></div>
                </div>`;
            }).join("");

            const revokedOnlyHtml = revokedOnlyRoles.length
                ? `<div class="wl-revoked-box mt-2">
                    <span class="sheet-note">Только отзыв допуска:</span>
                    ${revokedOnlyRoles.map(([k, v]) => `<span class="wl-revoked-pill">${esc(translateWhitelistRole(k))}: −${fmtNum(v.revoked)}</span>`).join(" ")}
                </div>`
                : "";

            lifeCols.push(col("Ксено-вайтлисты", `
                <div class="community-total">${fmtNum(totalGranted)} <small>выдано за год${totalRevoked > 0 ? ` · ${fmtNum(totalRevoked)} отозвано` : ""}</small></div>
                <div class="mt-2">${barsHtml || `<div class="sheet-note">Новых выдач за ${state.year} год не зафиксировано.</div>`}</div>
                ${revokedOnlyHtml}
                <p class="sheet-note mt-2 mb-0">За год игрок мог получить несколько допусков.</p>`));
        }

        if (lifeCols.length) {
            const gridCls = lifeCols.length > 1 ? "sheet-grid-2" : "";
            $("#srv-community-life").removeClass("d-none").html(`
                <div class="sheet-header">
                    <div class="sheet-header-left">
                        <span class="sheet-form-code">ФОРМА ЕР-11</span>
                        <h3 class="sheet-title">Библиотека и вайтлисты</h3>
                    </div>
                    <span class="sheet-meta">фонды НТ и допуски</span>
                </div>
                <div class="sheet-grid ${gridCls}">${lifeCols.join("")}</div>
            `);
        } else {
            $("#srv-community-life").addClass("d-none").empty();
        }

        $("#srv-brig-dossier").toggleClass("d-none", !records.length);
        $("#srv-community-records")
            .removeClass("row-cols-lg-1 row-cols-lg-2")
            .addClass(`row-cols-1 row-cols-lg-${Math.max(1, Math.min(2, records.length))}`)
            .html(records.join(""));
    }

    function renderNominationLeaders(boards) {
        const panel = document.getElementById("srv-nomination-leaders");
        if (!panel) return;
        panel.querySelectorAll("[data-podium]").forEach(el => bootstrap.Tooltip.getInstance(el)?.dispose());
        panel.classList.toggle("d-none", !boards.length);
        if (!boards.length) {
            panel.querySelector(".nomination-groups").innerHTML = "";
            return;
        }
        const groups = new Map();
        for (const board of boards) {
            if (!groups.has(board.group)) groups.set(board.group, []);
            groups.get(board.group).push(board);
        }
        const row = board => {
            const leadersAll = board.leaders || [];
            if (!leadersAll.length) return "";
            const first = leadersAll.filter(l => l.rank === 1);
            const totalFirst = board.first_tied > first.length ? board.first_tied : first.length;
            const visibleFirst = totalFirst > 3 ? first.slice(0, 2) : first;
            const hiddenFirst = totalFirst - visibleFirst.length;
            const podiumLines = leadersAll.map(l => {
                const who = (l.ckey && l.character) ? `${l.ckey} · ${l.character}` : (l.ckey || l.character || "—");
                const detail = l.detail ? ` (${l.detail})` : "";
                return `#${l.rank}  ${who} — ${fmtRuDecimals(l.value)}${detail}`;
            });
            if (board.first_tied > first.length) {
                podiumLines.push(`… и ещё ${fmtNum(board.first_tied - first.length)} на 1-м месте`);
            }
            const podium = podiumLines.join("\n");

            const winnersHtml = visibleFirst.map(l => {
                if (l.ckey) {
                    const charBtn = l.character
                        ? `<button type="button" class="wrapped-clickable wrapped-char-trigger" data-char="${esc(l.character)}">${esc(l.character)}</button>`
                        : "";
                    return `<div class="job-winner">
                        <button type="button" class="wrapped-clickable wrapped-ckey-trigger" data-ckey="${esc(l.ckey)}" data-podium title="${esc(podium)}">${esc(l.ckey)}</button>
                        ${charBtn}
                    </div>`;
                }
                return `<div class="job-winner">
                    <button type="button" class="wrapped-clickable wrapped-char-trigger" data-char="${esc(l.character)}" data-podium title="${esc(podium)}">${esc(l.character)}</button>
                </div>`;
            }).join("") + (hiddenFirst > 0 ? `<span class="nomination-more">и ещё ${fmtNum(hiddenFirst)}</span>` : "");

            const themeCls = board.theme ? ` nom-theme-${esc(board.theme)}` : "";
            const topVal = first[0]?.value || leadersAll[0].value;
            return `<div class="job-entry${themeCls}">
                <div class="job-title"><i class="fa-solid ${esc(board.icon || "fa-award")} fa-fw" aria-hidden="true"></i> ${esc(board.title)}</div>
                <div class="job-winners">${winnersHtml}</div>
                <details class="job-podium">
                    <summary aria-label="Топ-3 · ${esc(board.title)}"><b>${esc(fmtRuDecimals(topVal))}</b> <i class="fa-solid fa-ranking-star" aria-hidden="true"></i></summary>
                    <div>${esc(podium)}</div>
                </details>
            </div>`;
        };
        panel.querySelector(".nomination-groups").innerHTML = [...groups].map(([group, items]) =>
            `<section><h4>${esc(group)}</h4>${items.map(row).join("")}</section>`
        ).join("");
        panel.querySelectorAll("[data-podium]").forEach(el => {
            const tip = new bootstrap.Tooltip(el, {
                customClass: "job-tooltip", placement: "top", animation: false, html: false,
            });
            el.addEventListener("click", () => tip.hide());
            el.addEventListener("keydown", event => { if (event.key === "Escape") tip.hide(); });
        });
    }

    function renderJobLeaders(boards) {
        const panel = document.getElementById("srv-job-leaders");
        panel.querySelectorAll("[data-podium]").forEach(el => bootstrap.Tooltip.getInstance(el)?.dispose());
        panel.classList.toggle("d-none", !boards.length);
        const departments = new Map();
        for (const board of boards) {
            if (!departments.has(board.department)) departments.set(board.department, []);
            departments.get(board.department).push(board);
        }
        const row = board => {
            const first = board.leaders.filter(l => l.rank === 1);
            const podium = board.leaders.map(l =>
                `#${l.rank}  ${l.ckey} · ${l.character} — ${pluralRu(l.shifts, "смена", "смены", "смен")}`
            ).join("\n");
            const leaders = first.map(l => `<div class="job-winner">
                <button type="button" class="wrapped-clickable wrapped-ckey-trigger" data-ckey="${esc(l.ckey)}"
                    data-podium title="${esc(podium)}">${esc(l.ckey)}</button>
                <button type="button" class="wrapped-clickable wrapped-char-trigger" data-char="${esc(l.character)}">${esc(l.character)}</button>
            </div>`).join("");
            return `<div class="job-entry">
                <div class="job-title"><i class="fa-solid ${esc(board.icon)} fa-fw"></i> ${esc(board.title)}</div>
                <div class="job-winners">${leaders}</div>
                <details class="job-podium">
                    <summary aria-label="Топ-3 · ${esc(board.title)}"><b>${fmtNum(first[0].shifts)}</b> <i class="fa-solid fa-ranking-star"></i></summary>
                    <div>${esc(podium)}</div>
                </details>
            </div>`;
        };
        panel.querySelector(".job-groups").innerHTML = [...departments].map(([dept, jobs]) =>
            `<section data-department="${esc(dept)}"><h4>${esc(dept)}</h4>${jobs.map(row).join("")}</section>`
        ).join("");
        panel.querySelectorAll("[data-podium]").forEach(el => {
            const tip = new bootstrap.Tooltip(el, {
                customClass: "job-tooltip", placement: "top", animation: false, html: false,
            });
            el.addEventListener("click", () => tip.hide());
            el.addEventListener("keydown", event => { if (event.key === "Escape") tip.hide(); });
        });
    }

    function renderServerTelemetry(tel) {
        const medRiskGrid = document.getElementById("srv-deadliest-rooms-group")?.parentElement;
        tel = tel || {};
        const hasLists = !!(tel.available || tel.archived_at);
        const demand = hasLists && !!tel.lobby?.top_demand?.length;
        const chemistry = hasLists && !!tel.chemicals?.top_chemicals?.length;
        $("#srv-lobby-group").toggleClass("d-none", !demand);
        $("#srv-chem-group").toggleClass("d-none", !chemistry);
        $("#srv-staff-grid").toggleClass("sheet-grid-2", !demand).toggleClass("sheet-grid-3", demand);
        $("#srv-economy-grid").toggleClass("sheet-grid-2", chemistry);
        const inventory = !!$("#srv-economy-ledger .inventory-row:not(.inventory-head)").length;
        $("#srv-inventory").toggleClass("inventory-compact", !chemistry || !inventory)
            .toggleClass("d-none", !inventory && !chemistry);

        const chem = tel.chemicals || {};
        const teaRamen = (chem.tea_units || 0) + (chem.ramen_units || 0);
        if (teaRamen > 0) {
            $("#srv-tel-chem-callout").html(
                `<div class="wrapped-inset sheet-note">
                    Чая (<b>${fmtNum(chem.tea_units)}u</b>) и рамена (<b>${fmtNum(chem.ramen_units)}u</b>) заварено <b>${fmtNum(teaRamen)}u</b> — против <b>${fmtNum(chem.bicaridine_units)}u</b> бикаридина.
                </div>`
            );
        } else {
            $("#srv-tel-chem-callout").empty();
        }
        renderProgressList("#srv-tel-chem-bars", chem.top_chemicals, "pencil-green", "u", chem.total_units, Infinity);
        $("#srv-tel-chem-bars, #srv-tel-lobby-demand").scrollTop(0);

        const lobby = tel.lobby || {};
        renderProgressList("#srv-tel-lobby-demand", lobby.top_demand, "pencil-amber", "", lobby.total_demand, 8);

        // Keep source and denominator accessible without repeating them above the lists.
        const source = tel.archived_at ? ` · Снимок от ${tel.archived_at}` : "";
        const basis = lobby.total_demand ? "всех заявок" : "заявок по сохранённым профессиям";
        $("#srv-lobby-group .sheet-col-title").attr("title", `Высокий приоритет · доля от ${basis}${source}`);
        $("#srv-chem-group .sheet-col-title").attr("title", `Доля от всего объёма реакций${source}`);
        if (!tel.available) {
            $("#srv-life-telemetry, #srv-hazards-telemetry, #srv-deadliest-rooms-group, #srv-arena-dossier").addClass("d-none");
            if (medRiskGrid) medRiskGrid.className = "sheet-grid sheet-grid-2";
            return;
        }
        $("#srv-life-telemetry, #srv-hazards-telemetry").removeClass("d-none");

        // 1. Reliability & Alerts
        const rel = tel.reliability || {};
        const cult = tel.culture || {};
        const ovTotalRounds = state.serverData?.overview?.total_rounds || 0;
        const startsSubNote = rel.total_started > ovTotalRounds
            ? `<div class="inset-kpi-label">вкл. краши и рестарты</div>`
            : "";

        const relRows = [
            dottedRow("Штатных завершений", fmtNum(rel.proper_completions)),
            dottedRow("Ядерных подрывов", fmtNum(rel.nuke_completions), rel.nuke_completions > 0 ? "is-stamp" : ""),
            dottedRow("Голосований за рестарт", fmtNum(rel.restart_votes)),
            dottedRow("Админ-ребутов", fmtNum(rel.admin_reboots)),
        ];
        if (rel.graceful_shutdowns > 0) {
            relRows.push(dottedRow("Штатных выключений", fmtNum(rel.graceful_shutdowns)));
        }
        relRows.push(dottedRow("Среднее лобби", `${fmtDec(rel.avg_lobby_min)} мин.`));
        relRows.push(dottedRow(
            `Финишный онлайн${rel.ghost_share_pct > 0 ? ` (призраков ${fmtPct(rel.ghost_share_pct)})` : ""}`,
            fmtDec(rel.avg_end_clients)
        ));

        $("#srv-tel-reliability").html(`
            <div class="row g-2 mb-3 text-center">
                <div class="col-4"><div class="wrapped-inset h-100 d-flex flex-column justify-content-center"><div class="inset-kpi-val is-green">${fmtPct(rel.uptime_pct)}</div><div class="inset-kpi-label">Аптайм</div></div></div>
                <div class="col-4"><div class="wrapped-inset h-100 d-flex flex-column justify-content-center"><div class="inset-kpi-val is-link">${fmtNum(rel.total_started)}</div><div class="inset-kpi-label">Стартов</div>${startsSubNote}</div></div>
                <div class="col-4"><div class="wrapped-inset h-100 d-flex flex-column justify-content-center"><div class="inset-kpi-val is-stamp">${fmtNum(rel.server_crashes)}</div><div class="inset-kpi-label">Крашей</div></div></div>
            </div>
            <div class="dotted-ledger">${relRows.join("")}</div>
        `);

        const alertRows = [
            dottedRow("Синий код", fmtNum(cult.blue_alerts), "is-link"),
            dottedRow("Красный код", fmtNum(cult.red_alerts), cult.red_alerts > 0 ? "is-stamp" : ""),
            dottedRow("Вызовов ОБР", fmtNum(cult.ert_dispatches)),
        ];
        if (cult.legcuff_events > 0) {
            alertRows.push(dottedRow("Бол и капканов", fmtNum(cult.legcuff_events)));
        }
        $("#srv-tel-alerts").html(`<div class="dotted-ledger">${alertRows.join("")}</div>`);

        const nw = cult.nuclear_wars || [];
        if (nw.length > 0) {
            $("#srv-tel-nukewars").html(
                `<div class="wrapped-inset mt-2">
                    <div class="sheet-sublabel mt-0">Объявлений Ядерной войны: ${nw.length}</div>` +
                    nw.slice(0, 5).map(e => {
                        const who = e.ckey
                            ? `<span class="wrapped-clickable wrapped-ckey-trigger" data-ckey="${esc(e.ckey)}">${esc(e.label)}</span>`
                            : esc(e.label);
                        const rnd = e.round_id ? ` · ${roundDateLink(e.round_id, e.date, "смена")}` : "";
                        return `<div class="sheet-note">• ${who}${rnd}</div>`;
                    }).join("") +
                `</div>`
            );
        } else {
            $("#srv-tel-nukewars").empty();
        }

        // 2. Deadliest Station Rooms
        const deadRooms = (tel.deadliest_rooms || []).slice(0, 6);
        if (deadRooms.length > 0) {
            $("#srv-deadliest-rooms-group").removeClass("d-none");
            if (medRiskGrid) medRiskGrid.className = "sheet-grid sheet-grid-3";
            renderProgressList("#srv-tel-deadliest-rooms", deadRooms, "pencil-stamp");
        } else {
            $("#srv-deadliest-rooms-group").addClass("d-none");
            if (medRiskGrid) medRiskGrid.className = "sheet-grid sheet-grid-2";
            $("#srv-tel-deadliest-rooms").empty();
        }

        // 3. Radio Pulse & PDA
        const radio = tel.radio || {};
        const radioRows = [
            dottedRow("Сообщений в радиоэфире", fmtNum(radio.total_radio_msgs)),
            dottedRow("Сообщений по ПДА", fmtNum(radio.pda_messages)),
        ];
        if (radio.request_console_msgs > 0) {
            radioRows.push(dottedRow("Консолей запросов", fmtNum(radio.request_console_msgs)));
        }
        $("#srv-tel-radio-summary").html(`<div class="dotted-ledger">${radioRows.join("")}</div>`);
        renderProgressList("#srv-tel-radio-bars", (radio.channels || []).slice(0, 9), "");

        // 6. Robotics, Religions & Station Life
        const rob = tel.robotics || {};
        let robHtml = `<div class="dotted-ledger mb-2">
            ${dottedRow("Каркасов боргов", fmtNum(rob.frames_built))}
            ${dottedRow("Создано ИИ", fmtNum(rob.ais_created))}
            ${dottedRow("Собрано мехов", fmtNum(rob.total_mechs))}
        </div>`;
        if (rob.cyborg_modules && rob.cyborg_modules.length > 0) {
            robHtml += `<div class="sheet-sublabel">Модули киборгов</div><div class="dotted-ledger mb-2">` +
                rob.cyborg_modules.slice(0, 6).map(m => dottedRow(esc(m.name), fmtNum(m.count))).join("") + `</div>`;
        }
        if (rob.mechs_built && rob.mechs_built.length > 0) {
            robHtml += `<div class="sheet-sublabel">Построенные мехи</div><div class="dotted-ledger">` +
                rob.mechs_built.slice(0, 6).map(m => dottedRow(esc(m.name), fmtNum(m.count))).join("") + `</div>`;
        }
        $("#srv-tel-robotics").html(robHtml);

        const cultLifeRows = [];
        if (cult.top_religions && cult.top_religions.length > 0) {
            cultLifeRows.push(`<div class="sheet-note mb-1"><b>Религии:</b> ${cult.top_religions.slice(0, 4).map(r => `${esc(r.name)} (${r.count})`).join(", ")}</div>`);
        }
        if (cult.top_deities && cult.top_deities.length > 0) {
            cultLifeRows.push(`<div class="sheet-note mb-2"><b>Божества:</b> ${cult.top_deities.slice(0, 4).map(r => `${esc(r.name)} (${r.count})`).join(", ")}</div>`);
        }
        const cultureRows = [
            dottedRow("Аркада (побед / EMAG / сливов)", `${fmtNum(cult.arcade_wins_normal)} / +${fmtNum(cult.arcade_wins_emagged)} / ${fmtNum(cult.arcade_losses_total)}`),
            dottedRow("Ньюскастер (статей / газет)", `${fmtNum(cult.newscaster_stories)} / ${fmtNum(cult.newspapers_printed)}`),
        ];
        if (cult.cargo_export_credits > 0) {
            cultureRows.push(dottedRow(`Экспорт Карго (${fmtNum(cult.cargo_export_items)} поз.)`, `${fmtNum(cult.cargo_export_credits)} кр.`));
        }
        $("#srv-tel-culture").html(cultLifeRows.join("") + `<div class="dotted-ledger">${cultureRows.join("")}</div>`);

        // 7. EORG Deathmatch Arena (Thunderdome)
        const arena = tel.arena || {};
        if (arena.total_deaths > 0) {
            $("#srv-arena-dossier").removeClass("d-none");
            $("#srv-tel-arena-kpis").html(`
                <div class="arena-score-cell"><div class="arena-score-val">${fmtNum(arena.total_deaths)}</div><div class="arena-score-lbl">Смертей на арене</div></div>
                <div class="arena-score-cell"><div class="arena-score-val">${fmtNum(arena.total_kills)}</div><div class="arena-score-lbl">Подтверждённых фрагов</div></div>
                <div class="arena-score-cell"><div class="arena-score-val">${fmtNum(arena.unique_gladiators)}</div><div class="arena-score-lbl">Гладиаторов (ckey)</div></div>
            `);
            renderSimpleRankTable("#srv-tel-arena-killers", ["Гладиатор", "Фрагов"], arena.top_killers || [], "ckey");
            renderSimpleRankTable("#srv-tel-arena-victims", ["Боец", "Смертей"], arena.top_victims || [], "ckey");

            const kdRows = arena.top_kd || [];
            if (kdRows.length > 0) {
                let kdHtml = `<thead><tr><th>#</th><th>Гладиатор</th><th class="text-end">K/D</th><th class="text-end">Фраги / Смерти</th></tr></thead><tbody>`;
                kdRows.forEach((row, i) => {
                    kdHtml += `<tr>
                        <td class="text-muted">${i + 1}</td>
                        <td><span class="wrapped-clickable wrapped-ckey-trigger" data-ckey="${esc(row.ckey)}">${esc(row.ckey)}</span></td>
                        <td class="text-end fw-bold text-warning">${fmtDec(row.kd, 2)}</td>
                        <td class="text-end small text-muted">${row.kills} / ${row.deaths}</td>
                    </tr>`;
                });
                kdHtml += `</tbody>`;
                $("#srv-tel-arena-kd").html(kdHtml);
            } else {
                $("#srv-tel-arena-kd").html('<tbody><tr><td class="text-muted">Нет данных</td></tr></tbody>');
            }
        } else {
            $("#srv-arena-dossier").addClass("d-none");
        }
    }

    function renderServerDemocracy(dem, hof) {
        // Ratings
        if (dem.ratings && dem.ratings.length > 0) {
            let rHtml = "";
            for (const r of dem.ratings) {
                const pct = Math.min(100, Math.round((r.avg / 5) * 100));
                rHtml += `<div class="bar-item">
                    <div class="bar-item-head"><span class="bar-item-name">${esc(r.name)}</span><span class="bar-item-val"><b>${fmtDec(r.avg, 2)}</b> <span class="bar-item-sub">/ 5</span></span></div>
                    <div class="rating-bar-track"><div class="rating-bar-fill" style="width:${pct}%"></div></div>
                </div>`;
            }
            $("#srv-ratings-bars").html(rHtml);
        } else {
            $("#srv-ratings-bars").html('<div class="sheet-note">Оценок за год нет</div>');
        }

        let mrHtml = "";
        if (dem.best_rated_modes && dem.best_rated_modes.length > 0) {
            mrHtml += `<div class="sheet-sublabel">Любимые режимы</div><div class="paper-labels mb-2">`;
            mrHtml += dem.best_rated_modes.map(m => `<span class="paper-label paper-label-favorite">${esc(m.mode)} <b>${fmtDec(m.avg, 2)}</b></span>`).join("");
            mrHtml += `</div>`;
        }
        if (dem.worst_rated_modes && dem.worst_rated_modes.length > 0) {
            mrHtml += `<div class="sheet-sublabel">Худшие по оценке</div><div class="paper-labels">`;
            mrHtml += dem.worst_rated_modes.map(m => `<span class="paper-label paper-label-low-score">${esc(m.mode)} <b>${fmtDec(m.avg, 2)}</b></span>`).join("");
            mrHtml += `</div>`;
        }
        $("#srv-mode-ratings").html(mrHtml);

        const ratedRounds = dem.top_rated_rounds || [];
        $("#srv-top-rated-rounds").html(ratedRounds.length
            ? `<div class="dotted-ledger">${ratedRounds.map(tr =>
                dottedRow([roundDateLink(tr.round_id, tr.date), tr.sub_text ? esc(tr.sub_text) : ""].filter(Boolean).join(" · "), esc(fmtRuDecimals(tr.label)))
            ).join("")}</div>`
            : '<span class="sheet-note">Нет данных</span>');

        // Transfer vote & mode votes & custom polls
        const knownTransferTotal = (dem.transfer_end || 0) + (dem.transfer_continue || 0);
        if (knownTransferTotal > 0) {
            const endPct = Math.round((dem.transfer_end || 0) * 100 / knownTransferTotal);
            const contPct = 100 - endPct;
            $("#srv-transfer-bar").html(`
                <div class="transfer-bar-head">
                    <span><span class="stacked-swatch seg-link" aria-hidden="true"></span>Конец смены: <b>${fmtNum(dem.transfer_end)}</b> (${endPct}%)</span>
                    <span><span class="stacked-swatch seg-amber" aria-hidden="true"></span>Играем дальше: <b>${fmtNum(dem.transfer_continue)}</b> (${contPct}%)</span>
                </div>
                <div class="stacked-pencil-bar" role="img" aria-label="Конец смены ${endPct}%, играем дальше ${contPct}%">
                    ${endPct > 0 ? `<div class="stacked-pencil-seg seg-link" style="width:${endPct}%"></div>` : ""}
                    ${contPct > 0 ? `<div class="stacked-pencil-seg seg-amber" style="width:${contPct}%"></div>` : ""}
                </div>
            `);
        } else {
            $("#srv-transfer-bar").html('<div class="sheet-note">Нет голосований за трансфер</div>');
        }

        $("#srv-mode-votes").html((dem.mode_votes || []).map(v =>
            `<span class="paper-label">${esc(v.name)} <b>${fmtNum(v.count)}</b></span>`
        ).join("") || '<span class="sheet-note">Нет данных</span>');

        $("#srv-custom-polls").html((dem.custom_polls || []).slice(0, 5).map(p =>
            `<div class="poll-slip">
                <div class="fw-semibold small">${esc(p.question)}</div>
                <div class="sheet-note">Победило: <b>«${esc(p.winner)}»</b> (${p.total_voters} гол.) · ${roundDateLink(p.round_id, p.date)}</div>
            </div>`
        ).join("") || '<span class="sheet-note">Кастомных опросов не было</span>');

        // CentComm verdicts & Top Captains
        renderProgressList("#srv-centcomm-verdicts", hof.centcomm_verdicts || [], "pencil-amber");
        renderSimpleRankTable("#srv-top-captains", ["Капитан", "Смен"], hof.top_captains || [], "char");
    }

    // Consume a complete shuffle before refilling. Put any overlap with the
    // unfinished page at the far end of the next cycle.
    function nextQuotes(list, deck, size) {
        const batch = [];
        const take = Math.min(size, list.length);
        while (batch.length < take) {
            if (!deck.length) {
                const shuffled = shufflePhrases(list);
                const overlap = new Set(batch);
                for (const q of shuffled) if (overlap.has(q)) deck.push(q);
                for (const q of shuffled) if (!overlap.has(q)) deck.push(q);
            }
            batch.push(deck.pop());
        }
        return batch;
    }

    const damageNames = new Map([
        ["Травмы", "Brute"], ["Ожоги", "Fire"], ["Токсины", "Toxin"],
        ["Удушье", "Oxy"], ["Повреждение мозга", "Brain"], ["Клон-урон", "Clone"],
    ]);

    function voteFor(kind, item, score) {
        const id = Number(item?.source_id ?? item?.id);
        if (id <= 0) return "";
        const scoreAttr = Number.isFinite(score) ? ` data-score="${score}"` : "";
        return `<card-vote kind="${kind}" source-id="${id}"${scoreAttr}></card-vote>`;
    }

    function preloadCardVotes(cards, opts) {
        if (!window.CardVotes || typeof window.CardVotes.preload !== "function") {
            return Promise.resolve();
        }
        const list = [];
        for (const item of cards || []) {
            if (!item) continue;
            const kind = item.kind;
            const id = Number(item.id ?? item.source_id);
            if (kind && Number.isInteger(id) && id > 0) {
                list.push({ kind, id });
            }
        }
        return list.length ? window.CardVotes.preload(list, opts) : Promise.resolve();
    }

    function quoteHasValidMap(q) {
        return !!(
            q &&
            q.map_key &&
            STATION_FALLBACK_MAP_URLS[q.map_key] &&
            q.death_x >= 1 && q.death_x <= 255 &&
            q.death_y >= 1 && q.death_y <= 255
        );
    }

    function quoteAreaLabel(q) {
        if (q.area_name) return q.area_name;
        if (q.map_name) return q.map_name.replace(/ Station$/, "");
        return q.map_key || "";
    }

    function drawRectBaseMapLayer(ctx, cw, ch, viewX, viewY, viewW, viewH, img, tileMap, maxZCap, onTileLoaded) {
        ctx.fillStyle = "#050a10";
        ctx.fillRect(0, 0, cw, ch);

        ctx.save();
        ctx.imageSmoothingEnabled = !!tileMap && Math.min(viewW, viewH) > 512;
        ctx.drawImage(img, viewX, viewY, viewW, viewH, 0, 0, cw, ch);
        ctx.restore();

        if (!tileMap || !mapTileCache || typeof chooseTileZoomLevel !== "function" || typeof visibleTileRangeRect !== "function") {
            return;
        }
        const cap = Number.isFinite(maxZCap) ? Math.min(tileMap.maxZoom, maxZCap) : tileMap.maxZoom;
        const targetZ = chooseTileZoomLevel(Math.min(viewW, viewH), cap);
        if (targetZ < 1) return;

        const scaleX = cw / viewW;
        const scaleY = ch / viewH;
        const drawZoomLevel = (z, requestMissing) => {
            const range = visibleTileRangeRect(viewX, viewY, viewW, viewH, z);
            for (let ty = range.ty0; ty <= range.ty1; ty++) {
                for (let tx = range.tx0; tx <= range.tx1; tx++) {
                    if (!tileMap.hasTile(z, tx, ty)) continue;
                    const url = tileMap.tileUrl(z, tx, ty);
                    const ready = mapTileCache.getReady(url);
                    if (ready) {
                        const x0 = Math.round((tx * range.span - viewX) * scaleX);
                        const y0 = Math.round((ty * range.span - viewY) * scaleY);
                        const x1 = Math.round(((tx + 1) * range.span - viewX) * scaleX);
                        const y1 = Math.round(((ty + 1) * range.span - viewY) * scaleY);
                        const dw = x1 - x0;
                        const dh = y1 - y0;
                        if (dw <= 0 || dh <= 0) continue;
                        ctx.save();
                        ctx.imageSmoothingEnabled = Math.min(dw, dh) < tileMap.tileSize;
                        ctx.drawImage(ready, x0, y0, dw, dh);
                        ctx.restore();
                    } else if (requestMissing) {
                        mapTileCache.request(url, onTileLoaded);
                    }
                }
            }
        };

        if (targetZ > 1) {
            drawZoomLevel(targetZ - 1, false);
        }
        drawZoomLevel(targetZ, true);
    }

    function drawDeathReticle(ctx, sx, sy, scaleFactor = 1) {
        const s = scaleFactor || 1;
        ctx.save();
        const halo = ctx.createRadialGradient(sx, sy, 2 * s, sx, sy, 26 * s);
        halo.addColorStop(0, "rgba(248, 113, 113, 0.34)");
        halo.addColorStop(0.6, "rgba(239, 68, 68, 0.14)");
        halo.addColorStop(1, "rgba(239, 68, 68, 0)");
        ctx.fillStyle = halo;
        ctx.beginPath();
        ctx.arc(sx, sy, 26 * s, 0, Math.PI * 2);
        ctx.fill();

        const r = 11 * s;
        const inner = 5.5 * s;
        const outer = 16.5 * s;

        const drawStroke = (color, width) => {
            ctx.strokeStyle = color;
            ctx.lineWidth = width;
            ctx.beginPath();
            ctx.arc(sx, sy, r, 0, Math.PI * 2);
            ctx.moveTo(sx - outer, sy); ctx.lineTo(sx - inner, sy);
            ctx.moveTo(sx + inner, sy); ctx.lineTo(sx + outer, sy);
            ctx.moveTo(sx, sy - outer); ctx.lineTo(sx, sy - inner);
            ctx.moveTo(sx, sy + inner); ctx.lineTo(sx, sy + outer);
            ctx.stroke();
        };

        drawStroke("rgba(6, 12, 20, 0.9)", 4.6 * s);
        drawStroke("#f87171", 2.2 * s);

        ctx.fillStyle = "rgba(6, 12, 20, 0.9)";
        ctx.beginPath();
        ctx.arc(sx, sy, 3.6 * s, 0, Math.PI * 2);
        ctx.fill();

        ctx.fillStyle = "#fff5f5";
        ctx.beginPath();
        ctx.arc(sx, sy, 2.0 * s, 0, Math.PI * 2);
        ctx.fill();
        ctx.restore();
    }

    function scheduleQuoteMapsRedraw() {
        if (quoteMapRedrawRaf) return;
        quoteMapRedrawRaf = requestAnimationFrame(() => {
            quoteMapRedrawRaf = 0;
            redrawVisibleQuoteMaps();
        });
    }

    function renderQuoteMapCanvas(canvas, q, year, scope) {
        if (!canvas || !quoteHasValidMap(q)) return;
        const rect = canvas.getBoundingClientRect();
        const fallbackW = scope === "plr" ? 320 : 126;
        const fallbackH = scope === "plr" ? 108 : 126;
        const cssW = canvas.clientWidth > 10 ? canvas.clientWidth : (rect.width > 10 ? rect.width : fallbackW);
        const cssH = canvas.clientHeight > 10 ? canvas.clientHeight : (rect.height > 10 ? rect.height : fallbackH);
        const dpr = Math.min(window.devicePixelRatio || 1, 2);
        const targetW = Math.max(64, Math.round(cssW * dpr));
        const targetH = Math.max(64, Math.round(cssH * dpr));
        if (canvas.width !== targetW || canvas.height !== targetH) {
            canvas.width = targetW;
            canvas.height = targetH;
        }

        const ctx = canvas.getContext("2d");
        if (!ctx) return;
        const tileMap = activeTileMap(q.map_key, year);
        const fallbackUrl = STATION_FALLBACK_MAP_URLS[q.map_key];
        const targetUrl = tileMap ? tileMap.overviewUrl : fallbackUrl;

        loadNanomap(targetUrl, img => {
            if (!canvas.isConnected) return;
            const usedTileMap = tileMap && img.src.includes(tileMap.overviewUrl) ? tileMap : null;
            const proj = activeProjection(usedTileMap);
            const cw = canvas.width;
            const ch = canvas.height;
            const aspect = cw / Math.max(1, ch);

            let viewW, viewH;
            if (aspect <= 1.25) {
                viewW = 60;
                viewH = 60 / Math.max(0.5, aspect);
            } else {
                viewH = 52;
                viewW = Math.min(132, 52 * aspect);
            }

            const cx = proj.tileCenterX(q.death_x);
            const cy = proj.tileCenterY(q.death_y);
            const vp = typeof computeCenteredViewport === "function"
                ? computeCenteredViewport(cx, cy, viewW, viewH)
                : {
                    viewX: Math.max(0, Math.min(1024 - viewW, cx - viewW / 2)),
                    viewY: Math.max(0, Math.min(1024 - viewH, cy - viewH / 2)),
                    viewW,
                    viewH,
                };

            drawRectBaseMapLayer(ctx, cw, ch, vp.viewX, vp.viewY, vp.viewW, vp.viewH, img, usedTileMap, 2, scheduleQuoteMapsRedraw);

            // Subtle CRT atmosphere wash + edge vignette
            ctx.fillStyle = "rgba(4, 9, 16, 0.14)";
            ctx.fillRect(0, 0, cw, ch);

            const vig = ctx.createRadialGradient(cw / 2, ch / 2, Math.min(cw, ch) * 0.28, cw / 2, ch / 2, Math.max(cw, ch) * 0.72);
            vig.addColorStop(0, "rgba(0, 0, 0, 0)");
            vig.addColorStop(1, "rgba(4, 9, 16, 0.42)");
            ctx.fillStyle = vig;
            ctx.fillRect(0, 0, cw, ch);

            // Minimal corner brackets matching NANOMAP radar console
            const pad = Math.round(7 * dpr);
            const len = Math.round(10 * dpr);
            ctx.strokeStyle = "rgba(119, 205, 255, 0.45)";
            ctx.lineWidth = Math.max(1, 1.3 * dpr);
            ctx.beginPath();
            ctx.moveTo(pad, pad + len); ctx.lineTo(pad, pad); ctx.lineTo(pad + len, pad);
            ctx.moveTo(cw - pad - len, pad); ctx.lineTo(cw - pad, pad); ctx.lineTo(cw - pad, pad + len);
            ctx.moveTo(pad, ch - pad - len); ctx.lineTo(pad, ch - pad); ctx.lineTo(pad + len, ch - pad);
            ctx.moveTo(cw - pad - len, ch - pad); ctx.lineTo(cw - pad, ch - pad); ctx.lineTo(cw - pad, ch - pad - len);
            ctx.stroke();

            const sx = (cx - vp.viewX) * (cw / vp.viewW);
            const sy = (cy - vp.viewY) * (ch / vp.viewH);
            const reticleScale = dpr * (aspect <= 1.25 ? 0.92 : 0.88);
            drawDeathReticle(ctx, sx, sy, reticleScale);
        }, fallbackUrl);
    }

    function renderQuoteMapCanvases(scope) {
        const container = document.getElementById(`${scope}-last-phrases`);
        if (!container) return;
        const batch = state.renderedQuoteBatches[scope] || [];
        const year = scope === "srv"
            ? (state.serverData?.year || state.year)
            : (scope === "rtg" ? state.year : (state.playerData?.year || state.year));
        container.querySelectorAll(".quote-map-shot").forEach(btn => {
            const idx = parseInt(btn.dataset.quoteIdx, 10);
            const canvas = btn.querySelector(".quote-map-canvas");
            const q = batch[idx];
            if (canvas && q && quoteHasValidMap(q)) {
                renderQuoteMapCanvas(canvas, q, year, scope);
            }
        });
    }

    function redrawVisibleQuoteMaps() {
        const srvDash = document.getElementById("server-dashboard");
        if (srvDash && !srvDash.classList.contains("d-none")) {
            renderQuoteMapCanvases("srv");
        }
        const plrDash = document.getElementById("player-dashboard");
        if (plrDash && !plrDash.classList.contains("d-none")) {
            renderQuoteMapCanvases("plr");
        }
        const rtgDash = document.getElementById("ratings-dashboard");
        if (rtgDash && !rtgDash.classList.contains("d-none")) {
            renderQuoteMapCanvases("rtg");
        }
    }

    function scheduleQmdRedraw() {
        if (qmdRedrawRaf) return;
        qmdRedrawRaf = requestAnimationFrame(() => {
            qmdRedrawRaf = 0;
            drawQuoteMapDialogFrame();
        });
    }

    function drawQuoteMapDialogFrame() {
        const q = qmdState.quote;
        const canvas = document.getElementById("qmd-canvas");
        if (!canvas || !q || !quoteHasValidMap(q)) return;
        const ctx = canvas.getContext("2d");
        const tileMap = activeTileMap(q.map_key, qmdState.year);
        const fallbackUrl = STATION_FALLBACK_MAP_URLS[q.map_key];
        const targetUrl = tileMap ? tileMap.overviewUrl : fallbackUrl;

        loadNanomap(targetUrl, img => {
            if (!qmdState.quote || qmdState.quote !== q) return;
            const usedTileMap = tileMap && img.src.includes(tileMap.overviewUrl) ? tileMap : null;
            const usedProj = activeProjection(usedTileMap);
            drawBaseMapLayer(ctx, qmdCam, img, usedTileMap, scheduleQmdRedraw);

            ctx.fillStyle = usedTileMap && qmdCam.viewSize <= 384 ? "rgba(4, 9, 16, 0.12)" : "rgba(4, 9, 16, 0.22)";
            ctx.fillRect(0, 0, 1024, 1024);

            drawTacticalGrid(ctx, qmdCam, usedProj);

            const scale = 1024 / qmdCam.viewSize;
            const sx = (usedProj.tileCenterX(q.death_x) - qmdCam.viewX) * scale;
            const sy = (usedProj.tileCenterY(q.death_y) - qmdCam.viewY) * scale;
            drawDeathReticle(ctx, sx, sy, 1.85);
            const zoom = qmdCam.baseSize / Math.max(1, qmdCam.viewSize);
            $("#qmd-zoom-label").text(`${fmtDec(zoom, 1)}×`);
            $("#btn-qmd-full").toggleClass("active", qmdCam.viewSize >= qmdCam.baseSize - 1);
            $("#btn-qmd-center").toggleClass("active", qmdCam.viewSize < qmdCam.baseSize - 1);
        }, fallbackUrl);
    }

    function closeQuoteMapDialog() {
        const dlg = document.getElementById("quote-map-dialog");
        if (dlg && dlg.open) {
            dlg.close();
        }
        qmdState.quote = null;
        qmdState.scope = "";
    }

    function openQuoteMapDialog(scope, q) {
        const dlg = document.getElementById("quote-map-dialog");
        if (!dlg || !quoteHasValidMap(q)) return;

        const year = scope === "srv"
            ? (state.serverData?.year || state.year)
            : (scope === "rtg" ? state.year : (state.playerData?.year || state.year));
        qmdState.scope = scope;
        qmdState.quote = q;
        qmdState.year = year;

        const area = quoteAreaLabel(q);
        const mapTitle = q.map_name || q.map_key;
        $("#qmd-title").text(area ? `${mapTitle} · ${area}` : `${mapTitle} (Z=2)`);
        $("#qmd-coords").text(`X ${q.death_x} · Y ${q.death_y} · Z 2`);
        $("#qmd-quote").text(`«${q.text}»`);

        const metaParts = [];
        if (q.author) metaParts.push(`<b>${esc(q.author)}</b>`);
        if (q.role) metaParts.push(esc(translateBanJob(q.role)));
        if (q.damage_type) {
            metaParts.push(`<span class="quote-damage">${esc(damageNames.get(q.damage_type) || q.damage_type)} · ${fmtNum(q.damage_value)}</span>`);
        }
        if (q.attacker) {
            metaParts.push(`атака: <b>${esc(q.attacker)}</b>${q.attacker_role ? ` (${esc(translateBanJob(q.attacker_role))})` : ""}`);
        }
        const qmdDate = roundDateLink(q.round_id, q.date);
        if (qmdDate) metaParts.push(qmdDate);
        $("#qmd-meta").html(metaParts.join(" · "));

        const canLocate = scope === "srv"
            ? !!(state.serverData?.heatmap?.maps || []).some(m => m.map_key === q.map_key)
            : (scope === "plr"
                ? !!(state.playerData?.deaths?.death_maps || []).some(m => m.map_key === q.map_key && m.points?.length)
                : false);
        $("#btn-qmd-locate").toggleClass("d-none", !canLocate);

        const tileMap = activeTileMap(q.map_key, year);
        qmdCam.frameMode = "station";
        qmdCam.setMap(q.map_key, false, tileMap);
        qmdCam.zoomToTile(q.death_x, q.death_y, tileMap ? 72 : 128, tileMap);

        if (typeof dlg.showModal === "function") {
            if (!dlg.open) dlg.showModal();
        } else {
            dlg.setAttribute("open", "");
        }
        drawQuoteMapDialogFrame();
    }

    function bindQuoteMapDialog() {
        const dlg = document.getElementById("quote-map-dialog");
        const canvas = document.getElementById("qmd-canvas");
        if (!dlg || !canvas) return;

        $(document).on("click", ".quote-map-shot", function () {
            const scope = $(this).data("quote-scope");
            const idx = parseInt($(this).data("quote-idx"), 10);
            const q = (state.renderedQuoteBatches[scope] || [])[idx];
            if (q && quoteHasValidMap(q)) {
                openQuoteMapDialog(scope, q);
            }
        });

        $("#btn-qmd-close").on("click", closeQuoteMapDialog);
        dlg.addEventListener("close", () => {
            qmdState.quote = null;
            qmdState.scope = "";
        });
        dlg.addEventListener("click", e => {
            if (e.target === dlg) closeQuoteMapDialog();
        });

        $("#btn-qmd-zoom-in").on("click", () => {
            qmdCam.zoomAt(0.5, 0.5, 0.72);
            drawQuoteMapDialogFrame();
        });
        $("#btn-qmd-zoom-out").on("click", () => {
            qmdCam.zoomAt(0.5, 0.5, 1.38);
            drawQuoteMapDialogFrame();
        });
        $("#btn-qmd-center").on("click", () => {
            const q = qmdState.quote;
            if (!q) return;
            const tileMap = activeTileMap(q.map_key, qmdState.year);
            qmdCam.frameMode = "station";
            qmdCam.zoomToTile(q.death_x, q.death_y, tileMap ? 72 : 128, tileMap);
            drawQuoteMapDialogFrame();
        });
        $("#btn-qmd-full").on("click", () => {
            const q = qmdState.quote;
            if (!q) return;
            const tileMap = activeTileMap(q.map_key, qmdState.year);
            qmdCam.frameMode = "station";
            qmdCam.setMap(q.map_key, true, tileMap);
            drawQuoteMapDialogFrame();
        });

        $("#btn-qmd-locate").on("click", () => {
            const q = qmdState.quote;
            const scope = qmdState.scope;
            if (!q) return;
            closeQuoteMapDialog();
            if (scope === "srv" && state.serverData?.heatmap) {
                const tileMap = activeTileMap(q.map_key, state.serverData.year || state.year);
                state.heatmapMapKey = q.map_key;
                state.heatmapMode = "deaths";
                state.heatmapSubFilter = "all";
                state.heatmapActiveHotspot = -1;
                syncHeatmapLayerButtons("deaths");
                srvCam.frameMode = "station";
                srvCam.setMap(q.map_key, false, tileMap);
                srvCam.zoomToTile(q.death_x, q.death_y, tileMap ? 128 : 200, tileMap);
                srvCam.hoverTile = { x: q.death_x, y: q.death_y };
                renderServerHeatmap(state.serverData.heatmap);
                const el = document.querySelector(".heatmap-console");
                if (el) el.scrollIntoView({ behavior: "smooth", block: "center" });
            } else if (scope === "plr" && state.playerData?.deaths) {
                const tileMap = activeTileMap(q.map_key, state.playerData.year || state.year);
                state.playerHeatmapMapKey = q.map_key;
                state.playerHeatmapActiveHotspot = -1;
                const pm = getActivePlayerDeathMap(state.playerData.deaths);
                const hotspots = getPlayerDeathMapHotspots(pm);
                plrCam.frameMode = "station";
                plrCam.setMap(q.map_key, false, tileMap);
                plrCam.zoomToTile(q.death_x, q.death_y, tileMap ? 128 : 200, tileMap);
                plrCam.hoverTile = { x: q.death_x, y: q.death_y };
                renderPlayerDeathMapControls(state.playerData.deaths, pm);
                drawPlayerDeathMapFrame(pm.points || [], pm.image_url, pm.title, pm.map_key, hotspots);
                const el = document.getElementById("plr-hm-wrap");
                if (el) el.scrollIntoView({ behavior: "smooth", block: "center" });
            }
        });

        // Pointer drag pan & wheel zoom on dialog canvas
        let activePtrId = null;
        let lastX = 0;
        let lastY = 0;
        canvas.addEventListener("pointerdown", e => {
            if (e.button !== 0 && e.pointerType === "mouse") return;
            activePtrId = e.pointerId;
            lastX = e.clientX;
            lastY = e.clientY;
            canvas.setPointerCapture(e.pointerId);
            canvas.classList.add("is-dragging");
        });
        canvas.addEventListener("pointermove", e => {
            if (activePtrId !== e.pointerId) return;
            const rect = canvas.getBoundingClientRect();
            if (rect.width <= 0 || rect.height <= 0) return;
            const dxNorm = (e.clientX - lastX) / rect.width;
            const dyNorm = (e.clientY - lastY) / rect.height;
            lastX = e.clientX;
            lastY = e.clientY;
            qmdCam.panBy(dxNorm, dyNorm);
            drawQuoteMapDialogFrame();
        });
        const endDrag = e => {
            if (activePtrId !== e.pointerId) return;
            activePtrId = null;
            canvas.classList.remove("is-dragging");
        };
        canvas.addEventListener("pointerup", endDrag);
        canvas.addEventListener("pointercancel", endDrag);
        canvas.addEventListener("wheel", e => {
            e.preventDefault();
            const rect = canvas.getBoundingClientRect();
            if (rect.width <= 0 || rect.height <= 0) return;
            const normX = Math.max(0, Math.min(1, (e.clientX - rect.left) / rect.width));
            const normY = Math.max(0, Math.min(1, (e.clientY - rect.top) / rect.height));
            qmdCam.zoomAt(normX, normY, e.deltaY < 0 ? 0.82 : 1.22);
            drawQuoteMapDialogFrame();
        }, { passive: false });

        window.addEventListener("resize", () => {
            clearTimeout(quoteMapResizeTimer);
            quoteMapResizeTimer = setTimeout(redrawVisibleQuoteMaps, 140);
        }, { passive: true });
    }

    function renderRankBadgeHtml(rank, isAntitop) {
        const tier = isAntitop
            ? "is-antitop"
            : (rank === 1 ? "is-rank-1" : (rank === 2 ? "is-rank-2" : (rank === 3 ? "is-rank-3" : "")));
        return `<span class="rating-rank-badge${tier ? ` ${tier}` : ""}">#${rank}</span>`;
    }

    function renderVotesCountHtml(count) {
        if (!Number.isFinite(count) || count <= 0) return "";
        return `<span class="rating-votes-meta">${pluralRu(count, "голос", "голоса", "голосов")}</span>`;
    }

    function renderQuoteSlipHtml(q, idx, scope, opts = {}) {
        const { animate = false, rank = 0, isAntitop = false, showVotes = false, tape = "" } = opts;
        const allowCharTrigger = scope === "srv" || scope === "rtg";
        const author = q.author
            ? (allowCharTrigger
                ? `<button type="button" class="wrapped-clickable wrapped-char-trigger" data-char="${esc(q.author)}">${esc(q.author)}</button>`
                : `<b>${esc(q.author)}</b>`)
            : "";
        const damage = q.damage_type ? `<span class="quote-damage" title="Преобладающий урон к моменту смерти">${esc(damageNames.get(q.damage_type) || q.damage_type)} · ${fmtNum(q.damage_value)}</span>` : "";
        const attacker = q.attacker
            ? `<span>Последняя атака · <b>${esc(q.attacker)}</b>${q.attacker_role ? ` (${esc(translateBanJob(q.attacker_role))})` : ""}</span>`
            : "";
        const hasMap = quoteHasValidMap(q);
        const mapShot = hasMap ? (() => {
            const areaLabel = quoteAreaLabel(q);
            const mapName = q.map_name || q.map_key;
            const tooltip = `${mapName} · ${areaLabel} (${q.death_x}, ${q.death_y}) — открыть фрагмент карты`;
            return `<button type="button" class="quote-map-shot" data-quote-scope="${scope}" data-quote-idx="${idx}" aria-label="${esc(tooltip)}" title="${esc(tooltip)}">
                <span class="quote-map-screen">
                    <canvas class="quote-map-canvas" width="256" height="256" aria-hidden="true"></canvas>
                    <span class="quote-map-expand" aria-hidden="true"><i class="fa-solid fa-up-right-and-down-left-from-center"></i></span>
                    <span class="quote-map-tag">
                        <span class="quote-map-area">${esc(areaLabel)}</span>
                        <span class="quote-map-xy">${q.death_x},${q.death_y}</span>
                    </span>
                </span>
            </button>`;
        })() : "";
        const rankHead = rank > 0
            ? `<div class="rating-card-head">${renderRankBadgeHtml(rank, isAntitop)}${showVotes ? renderVotesCountHtml(q.count) : ""}${voteFor("phrase", q, q.score)}</div>`
            : "";
        const inlineVote = rank > 0 ? "" : voteFor("phrase", q);
        const dateHtml = roundDateLink(q.round_id, q.date);
        const datePart = dateHtml ? `<time>${dateHtml}</time>` : "";
        const extraCls = [
            animate ? "quote-slip-new" : "",
            hasMap ? "has-map-shot" : "",
            rank > 0 ? "is-ranked-slip" : "",
            rank > 0 && isAntitop ? "is-antitop" : "",
        ].filter(Boolean).join(" ");
        const tapeAttr = tape ? ` data-tape="${esc(tape)}"` : "";
        return `<figure class="quote-slip${extraCls ? ` ${extraCls}` : ""}"${tapeAttr}>
            ${rankHead}
            <blockquote>${inlineVote}«${esc(q.text)}»</blockquote>
            ${mapShot}
            <figcaption>
                <div class="quote-byline">${author}${q.role ? `<span>${esc(translateBanJob(q.role))}</span>` : ""}
                    ${datePart}
                </div>
                ${damage || attacker ? `<div class="quote-report">${damage}${attacker}</div>` : ""}
            </figcaption>
        </figure>`;
    }

    function renderQuoteBatch(scope, list, deck, animate, total = list.length) {
        const size = 4;
        const notes = $(`#${scope}-last-phrases`);
        const $btn = $(`#btn-shuffle-${scope}-phrases`);
        $btn.toggleClass("d-none", list.length <= size);
        $(`#${scope}-phrases-counter`).text(list.length ? `В журнале · ${fmtNum(total)}` : "");
        const isPlayer = scope === "plr";
        const seq = isPlayer ? ++state.playerPhraseReqSeq : 0;
        const expectedPlayer = isPlayer ? state.playerData : null;
        if (!list.length) {
            state.renderedQuoteBatches[scope] = [];
            notes.text("Предсмертных фраз не найдено.");
            return Promise.resolve();
        }
        const batch = nextQuotes(list, deck, size);
        const upcoming = [];
        for (let i = deck.length - 1; i >= 0 && upcoming.length < 20; i--) {
            upcoming.push(deck[i]);
        }
        if (isPlayer) $btn.prop("disabled", true);
        return (async () => {
            try {
                await preloadCardVotes([...batch, ...upcoming].map(q => ({ kind: "phrase", id: q?.source_id })));
                if (isPlayer && (seq !== state.playerPhraseReqSeq || state.playerData !== expectedPlayer)) return;
                const tapes = pickQuoteTapes(scope, batch.length);
                state.renderedQuoteBatches[scope] = batch;
                notes.html(batch.map((q, idx) => renderQuoteSlipHtml(q, idx, scope, { animate, tape: tapes[idx] })).join(""));
                renderQuoteMapCanvases(scope);
            } finally {
                if (isPlayer && seq === state.playerPhraseReqSeq) $btn.prop("disabled", false);
            }
        })();
    }

    function pickQuoteTapes(scope, count, preserve = false) {
        const prev = state.lastQuoteTapes[scope] || [];
        if (preserve && prev.length === count) return prev;
        const picked = window.TauTape
            ? window.TauTape.pickBatch(count, prev)
            : Array.from({ length: count }, (_, i) => String((i % 10) + 1));
        state.lastQuoteTapes[scope] = picked;
        return picked;
    }

    function getFeedStorage() {
        try {
            return window.localStorage || null;
        } catch {
            return null;
        }
    }

    function saveServerPhrasesCache(pf) {
        const cache = window.WrappedFeedCache;
        if (!cache || !pf || !(pf.year > 0)) return false;
        const ok = cache.save(getFeedStorage(), cache.phrasesKey(pf.year), {
            seed: pf.seed,
            offset: pf.cursorOffset,
            seenIds: pf.seenIds,
        });
        if (ok) pf.hasPersistedState = true;
        return ok;
    }

    function saveServerAnnouncesCache(sa) {
        const cache = window.WrappedFeedCache;
        if (!cache || !sa || !(sa.year > 0)) return false;
        const ok = cache.save(getFeedStorage(), cache.announcesKey(sa.year, sa.kind), {
            seed: sa.seed,
            offset: sa.cursorOffset,
            seenIds: sa.seenIds,
        });
        if (ok) sa.hasPersistedState = true;
        return ok;
    }

    function enqueueFeedPageCompat(buffer, seenIds, items, prevOffset, nextOffset) {
        const cache = window.WrappedFeedCache;
        if (cache && typeof cache.enqueueFeedPage === "function") {
            return cache.enqueueFeedPage(buffer, seenIds, items, prevOffset, nextOffset);
        }
        const list = Array.isArray(items) ? items : [];
        let added = 0;
        let skippedToOffset = null;
        if (list.length === 0 && nextOffset > prevOffset && buffer.length === 0) {
            skippedToOffset = nextOffset;
        }
        for (let i = 0; i < list.length; i++) {
            const item = list[i];
            const id = Number(item?.source_id || 0);
            const afterOffset = i === list.length - 1 ? nextOffset : Math.min(nextOffset, prevOffset + i + 1);
            if (id > 0 && seenIds.has(id)) {
                if (buffer.length === 0) {
                    skippedToOffset = skippedToOffset === null ? afterOffset : Math.max(skippedToOffset, afterOffset);
                }
                continue;
            }
            buffer.push({ item, afterOffset });
            added++;
        }
        return { added, skippedToOffset };
    }

    function takeBatchFromBufferCompat(buffer, size) {
        const cache = window.WrappedFeedCache;
        if (cache && typeof cache.takeBatchFromBuffer === "function") {
            return cache.takeBatchFromBuffer(buffer, size);
        }
        const entries = buffer.splice(0, Math.max(0, Number(size) || 0));
        const last = entries[entries.length - 1];
        return {
            items: entries.map(e => e.item),
            lastAfterOffset: Number.isInteger(last?.afterOffset) ? last.afterOffset : null,
        };
    }

    function handleServerPhraseVoted(year, cardId) {
        const pf = state.srvPhrasesFeed;
        const currentBatch = state.renderedQuoteBatches.srv || [];
        if (pf.year === year && currentBatch.some(q => Number(q?.source_id) === cardId)) {
            for (const q of currentBatch) {
                const id = Number(q?.source_id || 0);
                if (id > 0) pf.seenIds.add(id);
            }
            pf.shownCount = Math.max(pf.shownCount, pf.seenIds.size);
            saveServerPhrasesCache(pf);
            return;
        }
        const cache = window.WrappedFeedCache;
        if (cache && year > 0) {
            cache.recordExternalSeenId(getFeedStorage(), cache.phrasesKey(year), cardId, makeFeedSeed);
        }
        if (pf.year === year) {
            pf.seenIds.add(cardId);
            pf.buffer = pf.buffer.filter(e => Number(e?.item?.source_id || 0) !== cardId);
            pf.shownCount = Math.max(pf.shownCount, pf.seenIds.size);
            updateSrvPhrasesCounter(pf.shownCount, pf.total);
        }
    }

    function handleServerAnnounceVoted(year, cardId) {
        const sa = state.srvAnnounces;
        const currentBatch = sa.currentBatch || [];
        if (sa.year === year && currentBatch.some(s => Number(s?.source_id) === cardId)) {
            for (const s of currentBatch) {
                const id = Number(s?.source_id || 0);
                if (id > 0) sa.seenIds.add(id);
            }
            sa.shownCount = Math.max(sa.shownCount, sa.seenIds.size);
            saveServerAnnouncesCache(sa);
            return;
        }
        const cache = window.WrappedFeedCache;
        if (cache && year > 0) {
            const storage = getFeedStorage();
            cache.recordExternalSeenId(storage, cache.announcesKey(year, "all"), cardId, makeFeedSeed);
            for (const k of ["fax", "centcomm", "station"]) {
                cache.recordExternalSeenId(storage, cache.announcesKey(year, k), cardId, null);
            }
        }
        if (sa.year === year) {
            sa.seenIds.add(cardId);
            sa.buffer = sa.buffer.filter(e => Number(e?.item?.source_id || 0) !== cardId);
            sa.shownCount = Math.max(sa.shownCount, sa.seenIds.size);
            updateSrvAnnouncesCounter();
        }
    }

    function resetServerPhrasesFeed(year) {
        const pf = state.srvPhrasesFeed;
        pf.reqSeq++;
        pf.year = year;
        pf.total = 0;
        pf.hasMore = true;
        pf.buffer = [];
        pf.loading = false;
        const cache = window.WrappedFeedCache;
        const saved = (year > 0 && cache) ? cache.load(getFeedStorage(), cache.phrasesKey(year)) : null;
        if (saved) {
            pf.seed = saved.seed;
            pf.fetchOffset = saved.offset;
            pf.cursorOffset = saved.offset;
            pf.seenIds = saved.seenIds;
            pf.shownCount = saved.seenIds.size;
            pf.hasPersistedState = true;
        } else {
            pf.seed = makeFeedSeed();
            pf.fetchOffset = 0;
            pf.cursorOffset = 0;
            pf.seenIds = new Set();
            pf.shownCount = 0;
            pf.hasPersistedState = false;
        }
    }

    function updateSrvPhrasesCounter(shown, total) {
        const label = total > 4
            ? `Просмотрено ${fmtNum(Math.min(shown, total))} из ${fmtNum(total)}`
            : (total > 0 ? `В журнале · ${fmtNum(total)}` : "");
        $("#srv-phrases-counter").text(label);
    }

    function showServerQuoteBatch(batch, animate) {
        const tapes = pickQuoteTapes("srv", batch.length);
        state.renderedQuoteBatches.srv = batch;
        $("#srv-last-phrases").html(batch.map((q, idx) => renderQuoteSlipHtml(q, idx, "srv", { animate, tape: tapes[idx] })).join(""));
        renderQuoteMapCanvases("srv");
    }

    async function renderServerQuotes(animate = false) {
        const hall = state.serverData?.hall_of_fame;
        const localList = hall?.last_phrases || [];
        const total = Math.max(Number(hall?.total_last_phrases || 0), localList.length);
        const year = state.serverData?.year || state.year;

        if (!localList.length) {
            state.renderedQuoteBatches.srv = [];
            $("#btn-shuffle-srv-phrases").addClass("d-none");
            $("#srv-phrases-counter").text("");
            $("#srv-last-phrases").text("Предсмертных фраз не найдено.");
            return;
        }

        if (state.srvPhrasesFeed.year !== year) {
            resetServerPhrasesFeed(year);
            state.srvPhrasesFeed.total = total;
            state.phraseDeck = [];
        } else {
            state.srvPhrasesFeed.total = Math.max(state.srvPhrasesFeed.total, total);
        }

        const pf = state.srvPhrasesFeed;
        $("#btn-shuffle-srv-phrases").toggleClass("d-none", total <= 4).prop("disabled", false);

        if (total > localList.length && pf.hasPersistedState && pf.cursorOffset > 0) {
            updateSrvPhrasesCounter(pf.shownCount, pf.total);
            $("#srv-last-phrases").html('<div class="ratings-empty-state">Загружаем последние слова…</div>');
            nextServerRandomQuotes({ animate, persist: false });
            return;
        }

        let unseenLocal = localList.filter(q => !(q.source_id > 0 && pf.seenIds.has(q.source_id)));
        if (total > localList.length && unseenLocal.length < 4) {
            updateSrvPhrasesCounter(pf.shownCount, pf.total);
            $("#srv-last-phrases").html('<div class="ratings-empty-state">Загружаем последние слова…</div>');
            nextServerRandomQuotes({ animate, persist: false });
            return;
        }
        const resetSeen = total <= localList.length && unseenLocal.length === 0;
        if (resetSeen) {
            unseenLocal = localList;
        }

        const batch = shufflePhrases(unseenLocal).slice(0, Math.min(4, unseenLocal.length));
        const seq = ++pf.reqSeq;
        await preloadCardVotes([...batch, ...unseenLocal.slice(0, 20)].map(q => ({ kind: "phrase", id: q?.source_id })));
        if (seq !== pf.reqSeq || state.mode !== "server" || state.year !== year) return;
        if (resetSeen) {
            pf.seenIds.clear();
            pf.shownCount = 0;
            state.phraseDeck = [];
            if (pf.hasPersistedState) {
                saveServerPhrasesCache(pf);
            }
        }
        for (const q of batch) {
            if (q.source_id > 0) pf.seenIds.add(q.source_id);
        }
        pf.shownCount = pf.seenIds.size || batch.length;
        updateSrvPhrasesCounter(pf.shownCount, pf.total);
        showServerQuoteBatch(batch, animate);
    }

    async function nextServerRandomQuotes({ animate = true, persist = true } = {}) {
        const hall = state.serverData?.hall_of_fame;
        const localList = hall?.last_phrases || [];
        const year = state.serverData?.year || state.year;
        const pf = state.srvPhrasesFeed;
        if (!localList.length && pf.total === 0) return;

        if (pf.year !== year) {
            resetServerPhrasesFeed(year);
            pf.total = Math.max(Number(hall?.total_last_phrases || 0), localList.length);
        }

        // Small year fully fits inside the cached snapshot pool — shuffle locally without a request.
        if (pf.total <= localList.length) {
            if (pf.loading) return;
            const seq = ++pf.reqSeq;
            const $btn = $("#btn-shuffle-srv-phrases");
            let unseenLocal = localList.filter(q => !(q.source_id > 0 && pf.seenIds.has(q.source_id)));
            const resetSeen = unseenLocal.length === 0;
            if (resetSeen) {
                unseenLocal = localList;
            }
            const batch = shufflePhrases(unseenLocal).slice(0, Math.min(4, unseenLocal.length));
            pf.loading = true;
            $btn.prop("disabled", true);
            try {
                await preloadCardVotes([...batch, ...unseenLocal.slice(0, 20)].map(q => ({ kind: "phrase", id: q?.source_id })));
                if (seq !== pf.reqSeq || state.mode !== "server" || state.year !== year) return;
                if (resetSeen) {
                    pf.seenIds.clear();
                    pf.shownCount = 0;
                }
                for (const q of batch) {
                    if (q.source_id > 0) pf.seenIds.add(q.source_id);
                }
                pf.shownCount = pf.seenIds.size || batch.length;
                if (persist) {
                    saveServerPhrasesCache(pf);
                }
                updateSrvPhrasesCounter(pf.shownCount, pf.total);
                showServerQuoteBatch(batch, animate);
            } finally {
                if (seq === pf.reqSeq) {
                    pf.loading = false;
                    $btn.prop("disabled", false);
                }
            }
            return;
        }

        if (pf.loading) return;
        const seq = ++pf.reqSeq;
        const $btn = $("#btn-shuffle-srv-phrases");
        const size = 4;
        const maxPages = 6;

        const fillFromServer = async () => {
            let pages = 0;
            while (pf.buffer.length < size && pf.hasMore && pages < maxPages) {
                const limit = pages === 0 ? 24 : 40;
                pages++;
                const res = await postJSON("/api/wrapped/server/phrases", {
                    year,
                    seed: pf.seed,
                    offset: pf.fetchOffset,
                    limit,
                });
                if (seq !== pf.reqSeq || state.mode !== "server" || state.year !== year) {
                    return false;
                }
                const items = Array.isArray(res?.items) ? res.items : [];
                const prevOffset = pf.fetchOffset;
                const nextOffset = Number(res?.next_offset ?? (Number(res?.offset ?? pf.fetchOffset) + items.length));
                pf.fetchOffset = nextOffset;
                pf.total = Number(res?.total ?? pf.total);
                pf.hasMore = Boolean(res?.has_more) && nextOffset > prevOffset;
                const { skippedToOffset } = enqueueFeedPageCompat(pf.buffer, pf.seenIds, items, prevOffset, nextOffset);
                if (skippedToOffset !== null) {
                    pf.cursorOffset = Math.max(pf.cursorOffset, skippedToOffset);
                }
                if (nextOffset <= prevOffset) break;
            }
            return true;
        };

        pf.loading = true;
        $btn.prop("disabled", true);
        try {
            if (pf.buffer.length < size && pf.hasMore) {
                const ok = await fillFromServer();
                if (!ok) return;
            }
            // Exhausted full year cycle — restart with a fresh seed.
            if (pf.buffer.length === 0 && !pf.hasMore) {
                pf.seed = makeFeedSeed();
                pf.fetchOffset = 0;
                pf.cursorOffset = 0;
                pf.hasMore = true;
                pf.seenIds.clear();
                pf.shownCount = 0;
                if (pf.hasPersistedState) {
                    saveServerPhrasesCache(pf);
                }
                const ok = await fillFromServer();
                if (!ok) return;
            }
            if (pf.buffer.length > 0) {
                const { items, lastAfterOffset } = takeBatchFromBufferCompat(pf.buffer, size);
                await preloadCardVotes([...items, ...pf.buffer.slice(0, 20).map(e => e.item)].map(q => ({ kind: "phrase", id: q?.source_id })));
                if (seq !== pf.reqSeq || state.mode !== "server" || state.year !== year) return;
                if (lastAfterOffset !== null) {
                    pf.cursorOffset = Math.max(pf.cursorOffset, lastAfterOffset);
                }
                for (const q of items) {
                    if (q.source_id > 0) pf.seenIds.add(q.source_id);
                }
                pf.shownCount = pf.seenIds.size;
                if (persist) {
                    saveServerPhrasesCache(pf);
                }
                updateSrvPhrasesCounter(pf.shownCount, pf.total);
                showServerQuoteBatch(items, animate);
            } else {
                if (pf.hasPersistedState && pf.cursorOffset > 0) {
                    saveServerPhrasesCache(pf);
                }
                const unseenLocal = localList.filter(q => !(q.source_id > 0 && pf.seenIds.has(q.source_id)));
                const fallbackPool = unseenLocal.length ? unseenLocal : localList;
                const batch = nextQuotes(fallbackPool, state.phraseDeck, size);
                showServerQuoteBatch(batch, animate);
            }
        } catch {
            if (seq !== pf.reqSeq || state.mode !== "server" || state.year !== year) return;
            const unseenLocal = localList.filter(q => !(q.source_id > 0 && pf.seenIds.has(q.source_id)));
            const fallbackPool = unseenLocal.length ? unseenLocal : localList;
            const batch = nextQuotes(fallbackPool, state.phraseDeck, size);
            showServerQuoteBatch(batch, animate);
        } finally {
            if (seq === pf.reqSeq) {
                pf.loading = false;
                $btn.prop("disabled", false);
            }
        }
    }

    function renderServerMedalsAchievements() {
        const medals = state.serverData?.hall_of_fame?.medals || [];
        const achs = state.serverData?.hall_of_fame?.achievements || [];
        const totalAll = medals.length + achs.length;

        $(`.srv-awards-tab[data-filter="all"]`).text(`Все (${totalAll})`);
        $(`.srv-awards-tab[data-filter="medals"]`).text(`Медали (${medals.length})`);
        $(`.srv-awards-tab[data-filter="achievements"]`).text(`Ачивки (${achs.length})`);
        $(".srv-awards-tab").each(function () {
            $(this).toggleClass("active", $(this).data("filter") === state.srvAwardsFilter);
        });
        $("#srv-awards-toolbar").toggleClass("d-none", totalAll === 0);

        if (totalAll === 0) {
            $("#srv-awards-count").text("");
            $("#srv-medals-achievements").html('<div class="text-muted small">Нет данных</div>');
            return;
        }

        let items = [];
        if (state.srvAwardsFilter === "all" || state.srvAwardsFilter === "medals") {
            for (const m of medals) {
                items.push({ kind: "medal", data: m });
            }
        }
        if (state.srvAwardsFilter === "all" || state.srvAwardsFilter === "achievements") {
            for (const a of achs) {
                items.push({ kind: "achievement", data: a });
            }
        }
        if (state.srvAwardsFilter === "all") {
            items.sort((a, b) => (b.data.round_id || 0) - (a.data.round_id || 0));
        }

        const totalInTab = items.length;
        const q = (state.srvAwardsQuery || "").toLowerCase();
        if (q) {
            const qNoHash = q.replace(/^#/, "");
            items = items.filter(({ data: it }) => {
                const hay = [
                    it.title,
                    it.target_name,
                    it.recipient,
                    it.parent_name,
                    it.reason,
                    it.date,
                    fmtDayMonthRu(it.date),
                ].join(" ").toLowerCase();
                return hay.includes(q) || (qNoHash && hay.includes(qNoHash));
            });
        }

        $("#srv-awards-count").text(
            q ? `Найдено: ${items.length} из ${totalInTab}` : `Всего: ${totalInTab}`
        );

        if (items.length === 0) {
            $("#srv-medals-achievements").html('<div class="text-muted small">По запросу ничего не найдено.</div>');
            return;
        }

        let maHtml = "";
        for (const { kind, data: it } of items) {
            if (kind === "medal") {
                const targetHtml = it.target_name
                    ? `<span class="wrapped-clickable wrapped-char-trigger" data-char="${esc(it.target_name)}">${esc(it.target_name)}</span>`
                    : (it.recipient
                        ? `<span class="wrapped-clickable wrapped-ckey-trigger" data-ckey="${esc(it.recipient)}">${esc(it.recipient)}</span>`
                        : "—");
                const reasonHtml = it.reason
                    ? `<div class="quote-card-reason">${esc(it.reason)}</div>`
                    : "";
                const rndMeta = roundDateLink(it.round_id, it.date);
                maHtml += `<div class="quote-card is-medal">
                    <div class="quote-card-title">${voteFor("medal", it)}<span class="rubber-tag is-gold me-1">Медаль</span> <b>${esc(it.title || "Медаль")}</b> → ${targetHtml}</div>
                    ${reasonHtml}
                    <div class="quote-card-meta">От: ${esc(it.parent_name || "ЦК")}${rndMeta ? ` · ${rndMeta}` : ""}</div>
                </div>`;
            } else {
                const recHtml = it.recipient
                    ? `(<span class="wrapped-clickable wrapped-ckey-trigger" data-ckey="${esc(it.recipient)}">${esc(it.recipient)}</span>)`
                    : (it.target_name ? `(<span class="wrapped-clickable wrapped-char-trigger" data-char="${esc(it.target_name)}">${esc(it.target_name)}</span>)` : "");
                const reasonHtml = it.reason
                    ? `<div class="quote-card-reason">${esc(it.reason)}</div>`
                    : "";
                const rndLink = roundDateLink(it.round_id, it.date);
                const rndHtml = rndLink ? `<div class="quote-card-meta">${rndLink}</div>` : "";
                maHtml += `<div class="quote-card is-achievement">
                    <div class="quote-card-title">${voteFor("achievement", it)}<span class="rubber-tag is-ink me-1">Ачивка</span> <b>${esc(it.title || "Ачивка")}</b> ${recHtml}</div>
                    ${reasonHtml}
                    ${rndHtml}
                </div>`;
            }
        }
        $("#srv-medals-achievements").html(maHtml);
    }

    // ==================== SERVER TELETYPE FEED (FAXES & ANNOUNCEMENTS) ====================
    function restoreAnnouncesStream(sa, year, kind) {
        sa.reqSeq++;
        sa.year = year;
        sa.kind = kind;
        sa.hasMore = true;
        sa.buffer = [];
        sa.currentBatch = [];
        sa.loading = false;
        const cache = window.WrappedFeedCache;
        const saved = (year > 0 && cache) ? cache.load(getFeedStorage(), cache.announcesKey(year, kind)) : null;
        if (saved) {
            sa.seed = saved.seed;
            sa.fetchOffset = saved.offset;
            sa.cursorOffset = saved.offset;
            sa.seenIds = saved.seenIds;
            sa.shownCount = saved.seenIds.size;
            sa.hasPersistedState = true;
        } else {
            sa.seed = makeFeedSeed();
            sa.fetchOffset = 0;
            sa.cursorOffset = 0;
            sa.seenIds = new Set();
            sa.shownCount = 0;
            sa.hasPersistedState = false;
        }
    }

    function resetServerAnnouncesState(year) {
        const sa = state.srvAnnounces;
        restoreAnnouncesStream(sa, year, "all");
        sa.total = 0;
        sa.allCount = 0;
        sa.announcesCount = 0;
        sa.faxesCount = 0;
        sa.centcommCount = 0;
    }

    function resetServerAnnouncesFeedKeepCounts(year, kind) {
        const sa = state.srvAnnounces;
        restoreAnnouncesStream(sa, year, kind);
        if (kind === "fax") sa.total = sa.faxesCount;
        else if (kind === "centcomm") sa.total = sa.centcommCount;
        else if (kind === "station") sa.total = sa.announcesCount;
        else sa.total = sa.allCount || (sa.announcesCount + sa.faxesCount + sa.centcommCount);
    }

    function renderSrvAnnouncesFilters() {
        const sa = state.srvAnnounces;
        const $filters = $("#srv-announces-filters");
        const totalAll = sa.allCount || (sa.announcesCount + sa.faxesCount + sa.centcommCount);
        const availableTypes = [sa.faxesCount, sa.centcommCount, sa.announcesCount].filter(n => n > 0).length;
        if (availableTypes < 2 && sa.kind === "all") {
            $filters.addClass("d-none").empty();
            return;
        }
        const tabs = [
            { kind: "all", label: `Все (${fmtNum(totalAll)})`, show: true },
            { kind: "fax", label: `Факсы (${fmtNum(sa.faxesCount)})`, show: sa.faxesCount > 0 || sa.kind === "fax" },
            { kind: "centcomm", label: `Ответы ЦК (${fmtNum(sa.centcommCount)})`, show: sa.centcommCount > 0 || sa.kind === "centcomm" },
            { kind: "station", label: `Анонсы (${fmtNum(sa.announcesCount)})`, show: sa.announcesCount > 0 || sa.kind === "station" },
        ].filter(t => t.show);
        $filters.html(tabs.map(t =>
            `<button type="button" class="announces-filter-btn srv-announces-filter-btn${sa.kind === t.kind ? " active" : ""}" data-kind="${t.kind}" aria-pressed="${sa.kind === t.kind}">${t.label}</button>`
        ).join("")).removeClass("d-none");
    }

    function updateSrvAnnouncesCounter() {
        const sa = state.srvAnnounces;
        const label = sa.total > 4
            ? `Просмотрено ${fmtNum(Math.min(sa.shownCount, sa.total))} из ${fmtNum(sa.total)}`
            : (sa.total > 0 ? `В журнале · ${fmtNum(sa.total)}` : "");
        $("#srv-announces-counter").text(label);
    }

    function initServerAnnounces(year) {
        if (state.srvAnnounces.year !== year) {
            resetServerAnnouncesState(year);
        }
        renderSrvAnnouncesFilters();
        loadMoreServerAnnounces({ animate: false, persist: false });
    }

    async function loadMoreServerAnnounces({ animate = false, persist = false } = {}) {
        const sa = state.srvAnnounces;
        const year = state.year;
        if (sa.year !== year) {
            resetServerAnnouncesState(year);
        }
        if (sa.loading) return;

        const seq = ++sa.reqSeq;
        const size = 4;
        const maxPages = 6;
        const $btn = $("#btn-shuffle-srv-announces");
        const $grid = $("#srv-announces-grid");

        const fillFromServer = async () => {
            let pages = 0;
            while (sa.buffer.length < size && sa.hasMore && pages < maxPages) {
                const limit = pages === 0 ? 24 : 40;
                pages++;
                const res = await postJSON("/api/wrapped/server/announces", {
                    year,
                    kind: sa.kind,
                    seed: sa.seed,
                    offset: sa.fetchOffset,
                    limit,
                });
                if (seq !== sa.reqSeq || state.mode !== "server" || state.year !== year) {
                    return false;
                }
                const items = Array.isArray(res?.items) ? res.items : [];
                const prevOffset = sa.fetchOffset;
                const nextOffset = Number(res?.next_offset ?? (Number(res?.offset ?? sa.fetchOffset) + items.length));
                sa.fetchOffset = nextOffset;
                sa.total = Number(res?.total ?? sa.total);
                sa.allCount = Number(res?.all_count ?? sa.allCount);
                sa.announcesCount = Number(res?.announces_count ?? sa.announcesCount);
                sa.faxesCount = Number(res?.faxes_count ?? sa.faxesCount);
                sa.centcommCount = Number(res?.centcomm_count ?? sa.centcommCount);
                sa.hasMore = Boolean(res?.has_more) && nextOffset > prevOffset;
                const { skippedToOffset } = enqueueFeedPageCompat(sa.buffer, sa.seenIds, items, prevOffset, nextOffset);
                if (skippedToOffset !== null) {
                    sa.cursorOffset = Math.max(sa.cursorOffset, skippedToOffset);
                }
                if (nextOffset <= prevOffset) break;
            }
            return true;
        };

        sa.loading = true;
        $btn.prop("disabled", true);
        if (sa.currentBatch.length === 0 && sa.buffer.length === 0) {
            $grid.html('<div class="col-12"><div class="ratings-empty-state">Загружаем депеши…</div></div>');
            if (sa.shownCount === 0) {
                $("#srv-announces-counter").text("");
            }
        }
        try {
            if (sa.buffer.length < size && sa.hasMore) {
                const ok = await fillFromServer();
                if (!ok) return;
            }
            if (sa.buffer.length === 0 && !sa.hasMore && sa.total > 0) {
                sa.seed = makeFeedSeed();
                sa.fetchOffset = 0;
                sa.cursorOffset = 0;
                sa.hasMore = true;
                sa.seenIds.clear();
                sa.shownCount = 0;
                if (sa.hasPersistedState) {
                    saveServerAnnouncesCache(sa);
                }
                const ok = await fillFromServer();
                if (!ok) return;
            }
            renderSrvAnnouncesFilters();
            if (sa.buffer.length === 0) {
                $btn.addClass("d-none");
                $("#srv-announces-counter").text("");
                $grid.html('<div class="col-12"><div class="ratings-empty-state">Факсов и анонсов не найдено.</div></div>');
                return;
            }
            const { items, lastAfterOffset } = takeBatchFromBufferCompat(sa.buffer, size);
            await preloadCardVotes([...items, ...sa.buffer.slice(0, 20).map(e => e.item)].map(s => ({ kind: "announcement", id: s?.source_id })));
            if (seq !== sa.reqSeq || state.mode !== "server" || state.year !== year) return;
            sa.currentBatch = items;
            if (lastAfterOffset !== null) {
                sa.cursorOffset = Math.max(sa.cursorOffset, lastAfterOffset);
            }
            for (const s of items) {
                if (s.source_id > 0) sa.seenIds.add(s.source_id);
            }
            sa.shownCount = sa.seenIds.size || (sa.shownCount + items.length);
            if (persist) {
                saveServerAnnouncesCache(sa);
            }
            $btn.toggleClass("d-none", sa.total <= size);
            updateSrvAnnouncesCounter();
            $grid.html(items.map(s => renderAnnounceCard(s, { showAuthor: true, showDate: true, stationLabel: "Анонс" })).join(""));
        } catch {
            if (seq !== sa.reqSeq || state.mode !== "server" || state.year !== year) return;
            $btn.removeClass("d-none");
            $("#srv-announces-counter").text("ошибка загрузки");
            $grid.html('<div class="col-12"><div class="ratings-empty-state is-error">Не удалось загрузить факсы и анонсы. Нажмите «Перемешать» для повтора.</div></div>');
        } finally {
            if (seq === sa.reqSeq) {
                sa.loading = false;
                $btn.prop("disabled", false);
            }
        }
    }

    // ==================== CREW CHOICE RATINGS MODE ====================
    const RATINGS_KINDS = ["phrase", "medal", "achievement", "announcement"];
    const RATINGS_PAGE_SIZE = 10;

    function ratingsPageCacheKey(year, apiKind, order, offset, limit) {
        return `${year}:${apiKind}:${order}:${offset}:${limit}`;
    }

    function getRatingsSectionPage(section) {
        if (section === "phrases") return state.ratings.phrasesPage || 1;
        if (section === "awards") return state.ratings.awardsPage || 1;
        return state.ratings.announcesPage || 1;
    }

    function setRatingsSectionPage(section, page) {
        const safe = Math.max(1, Number(page) || 1);
        if (section === "phrases") state.ratings.phrasesPage = safe;
        else if (section === "awards") state.ratings.awardsPage = safe;
        else state.ratings.announcesPage = safe;
    }

    function awardsApiKind() {
        const flt = state.ratings.awardsFilter;
        if (flt === "medals") return "medal";
        if (flt === "achievements") return "achievement";
        return "awards";
    }

    function getRatingsSectionConfig(section, year = state.year) {
        if (section === "phrases") {
            return {
                apiKind: "phrase",
                order: state.ratings.phrasesPolarity === "bottom" ? "bottom" : "top",
                page: state.ratings.phrasesPage || 1,
                year,
            };
        }
        if (section === "awards") {
            return {
                apiKind: awardsApiKind(),
                order: state.ratings.awardsPolarity === "bottom" ? "bottom" : "top",
                page: state.ratings.awardsPage || 1,
                year,
            };
        }
        return {
            apiKind: "announcement",
            order: state.ratings.announcesPolarity === "bottom" ? "bottom" : "top",
            page: state.ratings.announcesPage || 1,
            year,
        };
    }

    function invalidateRatingsPageCache(year, kind) {
        const matchKinds = new Set();
        if (!kind || !RATINGS_KINDS.includes(kind)) {
            ["phrase", "medal", "achievement", "announcement", "awards"].forEach(k => matchKinds.add(k));
        } else {
            matchKinds.add(kind);
            if (kind === "medal" || kind === "achievement") {
                matchKinds.add("awards");
            }
        }
        const prefix = `${year}:`;
        for (const key of Array.from(state.ratings.pageCache.keys())) {
            if (!key.startsWith(prefix)) continue;
            const apiKind = key.slice(prefix.length).split(":", 1)[0];
            if (matchKinds.has(apiKind)) {
                state.ratings.pageCache.delete(key);
            }
        }
        for (const key of Object.keys(state.ratings.pageErrors)) {
            if (!key.startsWith(prefix)) continue;
            const apiKind = key.slice(prefix.length).split(":", 1)[0];
            if (matchKinds.has(apiKind)) {
                delete state.ratings.pageErrors[key];
            }
        }
    }

    async function fetchCardRatingsPage(apiKind, year, order, page, force = false) {
        const offset = Math.max(0, (Math.max(1, Number(page) || 1) - 1) * RATINGS_PAGE_SIZE);
        const limit = RATINGS_PAGE_SIZE;
        const key = ratingsPageCacheKey(year, apiKind, order, offset, limit);
        if (!force && state.ratings.pageCache.has(key)) {
            return state.ratings.pageCache.get(key);
        }
        if (!force && state.ratings.pageInflight.has(key)) {
            return state.ratings.pageInflight.get(key);
        }
        const promise = (async () => {
            const params = new URLSearchParams({
                year: String(year),
                order,
                offset: String(offset),
                limit: String(limit),
            });
            const url = `/api/cards/ratings/${encodeURIComponent(apiKind)}?${params.toString()}`;
            const res = await fetch(url);
            if (!res.ok) throw new Error(`HTTP ${res.status}`);
            const data = await res.json();
            state.ratings.pageCache.set(key, data);
            delete state.ratings.pageErrors[key];
            return data;
        })();
        state.ratings.pageInflight.set(key, promise);
        try {
            return await promise;
        } catch (err) {
            state.ratings.pageErrors[key] = "Не удалось загрузить рейтинг";
            throw err;
        } finally {
            if (state.ratings.pageInflight.get(key) === promise) {
                state.ratings.pageInflight.delete(key);
            }
        }
    }

    function rankedPhraseToQuote(row, phrasesMap) {
        const ctx = phrasesMap?.[row.id] || {};
        return {
            source_id: row.id,
            round_id: row.round,
            text: row.body || "",
            author: ctx.author || row.title || "",
            role: ctx.role || "",
            date: ctx.date || row.date || "",
            damage_type: ctx.damage_type || "",
            damage_value: ctx.damage_value || 0,
            attacker: ctx.attacker || "",
            attacker_role: ctx.attacker_role || "",
            map_key: ctx.map_key || "",
            map_name: ctx.map_name || "",
            death_x: ctx.death_x || 0,
            death_y: ctx.death_y || 0,
            area_name: ctx.area_name || "",
            score: Number(row.score || 0),
            count: Number(row.count || 0),
        };
    }

    function splitTitlePair(raw) {
        const str = String(raw || "").trim();
        const idx = str.indexOf(" · ");
        if (idx === -1) return { primary: str, secondary: "" };
        return { primary: str.slice(0, idx).trim(), secondary: str.slice(idx + 3).trim() };
    }

    function renderRatingsErrorHtml(section, label) {
        return `<div class="ratings-empty-state is-error">
            <p class="mb-2">${esc(label || "Не удалось загрузить данные рейтинга.")}</p>
            <button type="button" class="btn btn-sm btn-dossier-outline rtg-retry-kind-btn" data-section="${esc(section)}">
                <i class="fa-solid fa-rotate me-1" aria-hidden="true"></i>Повторить
            </button>
        </div>`;
    }

    function formatRatingsMetaLabel(isAntitop, offset, shown, total) {
        const prefix = isAntitop ? "антитоп" : "топ";
        if (!total) return "нет оценок";
        if (total <= RATINGS_PAGE_SIZE && offset === 0) {
            return `${prefix} · ${fmtNum(total)}`;
        }
        const start = offset + 1;
        const end = offset + shown;
        return `${prefix} · ${fmtNum(start)}–${fmtNum(end)} из ${fmtNum(total)}`;
    }

    function buildRatingsPageNumbers(page, totalPages) {
        if (totalPages <= 7) {
            return Array.from({ length: totalPages }, (_, i) => i + 1);
        }
        const set = new Set([1, totalPages, page - 1, page, page + 1]);
        const sorted = Array.from(set).filter(p => p >= 1 && p <= totalPages).sort((a, b) => a - b);
        const result = [];
        for (let i = 0; i < sorted.length; i++) {
            if (i > 0 && sorted[i] - sorted[i - 1] > 1) {
                result.push("…");
            }
            result.push(sorted[i]);
        }
        return result;
    }

    function renderRatingsPager($pager, { section, page, pageSize, total }) {
        if (!$pager.length || !total || total <= pageSize) {
            $pager.addClass("d-none").empty();
            return;
        }
        const totalPages = Math.max(1, Math.ceil(total / pageSize));
        const safePage = Math.max(1, Math.min(totalPages, page));
        const start = (safePage - 1) * pageSize + 1;
        const end = Math.min(total, safePage * pageSize);
        const tokens = buildRatingsPageNumbers(safePage, totalPages);

        const prevBtn = `<button type="button" class="btn ratings-pager-btn rtg-page-btn" data-section="${esc(section)}" data-page="${safePage - 1}"${safePage <= 1 ? " disabled" : ""} aria-label="Предыдущая страница">← Назад</button>`;
        const nextBtn = `<button type="button" class="btn ratings-pager-btn rtg-page-btn" data-section="${esc(section)}" data-page="${safePage + 1}"${safePage >= totalPages ? " disabled" : ""} aria-label="Следующая страница">Вперёд →</button>`;
        const numBtns = tokens.map(t => {
            if (t === "…") return `<span class="ratings-pager-ellipsis" aria-hidden="true">…</span>`;
            const active = t === safePage;
            return `<button type="button" class="btn ratings-pager-btn rtg-page-btn${active ? " active" : ""}" data-section="${esc(section)}" data-page="${t}"${active ? ' aria-current="page"' : ""}>${t}</button>`;
        }).join("");

        $pager.html(
            `<span class="ratings-pager-info">Позиции ${fmtNum(start)}–${fmtNum(end)} из ${fmtNum(total)}</span>` +
            `<div class="ratings-pager-controls">${prevBtn}${numBtns}${nextBtn}</div>`
        ).removeClass("d-none");
    }

    function syncRatingsRetryButton() {
        const year = state.year;
        const hasAnyError = ["phrases", "awards", "announces"].some(section => {
            const cfg = getRatingsSectionConfig(section, year);
            const key = ratingsPageCacheKey(year, cfg.apiKind, cfg.order, (cfg.page - 1) * RATINGS_PAGE_SIZE, RATINGS_PAGE_SIZE);
            return Boolean(state.ratings.pageErrors[key]);
        });
        $("#btn-rtg-retry-all").toggleClass("d-none", !hasAnyError);
    }

    function getRatingsSectionData(section, year = state.year) {
        const cfg = getRatingsSectionConfig(section, year);
        const offset = (cfg.page - 1) * RATINGS_PAGE_SIZE;
        const key = ratingsPageCacheKey(year, cfg.apiKind, cfg.order, offset, RATINGS_PAGE_SIZE);
        return {
            cfg,
            key,
            offset,
            data: state.ratings.pageCache.get(key) || null,
            error: state.ratings.pageErrors[key] || "",
        };
    }

    function renderRatingsPhrases({ silent = false } = {}) {
        const { cfg, offset, data, error } = getRatingsSectionData("phrases");
        const $box = $("#rtg-last-phrases");
        const $meta = $("#rtg-phrases-meta");
        const $pager = $("#rtg-phrases-pager");
        const isAntitop = cfg.order === "bottom";

        if (error && !data) {
            state.renderedQuoteBatches.rtg = [];
            $meta.text("ошибка загрузки");
            $pager.addClass("d-none").empty();
            $box.removeClass("ratings-words-grid").html(renderRatingsErrorHtml("phrases", "Не удалось загрузить рейтинг последних слов."));
            return;
        }
        if (!data) {
            state.renderedQuoteBatches.rtg = [];
            $meta.text("");
            $pager.addClass("d-none").empty();
            $box.empty();
            return;
        }
        const list = Array.isArray(data.items) ? data.items : [];
        const total = Number(data.total || 0);
        const actualOffset = Number(data.offset ?? offset);
        if (!list.length) {
            state.renderedQuoteBatches.rtg = [];
            $meta.text("нет оценок");
            $pager.addClass("d-none").empty();
            $box.removeClass("ratings-words-grid").html(`<div class="ratings-empty-state">
                <p class="mb-2">За ${cfg.year} год пока нет оценённых последних слов.</p>
                <button type="button" class="btn btn-sm btn-dossier-outline rtg-jump-srv-btn" data-target="#srv-last-phrases">Перейти к цитатам в итогах →</button>
            </div>`);
            return;
        }
        const quotes = list.map(row => rankedPhraseToQuote(row, data.phrases || {}));
        const rtgKey = `${cfg.year}:${cfg.order}:${cfg.page}`;
        const preserve = Boolean(silent && state.lastRatingsPhrasesKey === rtgKey);
        state.lastRatingsPhrasesKey = rtgKey;
        const tapes = pickQuoteTapes("rtg", quotes.length, preserve);
        state.renderedQuoteBatches.rtg = quotes;
        $meta.text(formatRatingsMetaLabel(isAntitop, actualOffset, quotes.length, total));
        $box.addClass("ratings-words-grid").html(quotes.map((q, idx) => renderQuoteSlipHtml(q, idx, "rtg", {
            rank: actualOffset + idx + 1,
            isAntitop,
            showVotes: true,
            tape: tapes[idx],
        })).join(""));
        renderRatingsPager($pager, { section: "phrases", page: cfg.page, pageSize: RATINGS_PAGE_SIZE, total });
        renderQuoteMapCanvases("rtg");
    }

    function renderRatingsAwards() {
        const { cfg, offset, data, error } = getRatingsSectionData("awards");
        const $box = $("#rtg-awards-grid");
        const $meta = $("#rtg-awards-meta");
        const $pager = $("#rtg-awards-pager");
        const isAntitop = cfg.order === "bottom";
        const flt = state.ratings.awardsFilter;

        if (error && !data) {
            $meta.text("ошибка загрузки");
            $pager.addClass("d-none").empty();
            $box.html(`<div class="col-12">${renderRatingsErrorHtml("awards", "Не удалось загрузить рейтинг наград.")}</div>`);
            return;
        }
        if (!data) {
            $meta.text("");
            $pager.addClass("d-none").empty();
            $box.empty();
            return;
        }
        const list = Array.isArray(data.items) ? data.items : [];
        const total = Number(data.total || 0);
        const actualOffset = Number(data.offset ?? offset);
        if (!list.length) {
            $meta.text("нет оценок");
            $pager.addClass("d-none").empty();
            $box.html(`<div class="col-12"><div class="ratings-empty-state">
                <p class="mb-2">За ${cfg.year} год пока нет оценённых ${flt === "medals" ? "медалей" : (flt === "achievements" ? "ачивок" : "медалей и ачивок")}.</p>
                <button type="button" class="btn btn-sm btn-dossier-outline rtg-jump-srv-btn" data-target="#srv-medals-achievements">Перейти к наградам в итогах →</button>
            </div></div>`);
            return;
        }

        $meta.text(formatRatingsMetaLabel(isAntitop, actualOffset, list.length, total));
        $box.html(list.map((it, idx) => {
            const rank = actualOffset + idx + 1;
            const { primary, secondary } = splitTitlePair(it.title);
            const roundMeta = roundDateLink(it.round, it.date);
            if (it.kind === "medal") {
                const targetHtml = secondary
                    ? ` → <span class="wrapped-clickable wrapped-char-trigger" data-char="${esc(secondary)}">${esc(secondary)}</span>`
                    : "";
                const issuer = it.subtype ? `От: ${esc(it.subtype)}` : "От: ЦК";
                return `<div class="col-md-6"><div class="quote-card is-medal is-ranked-card${isAntitop ? " is-antitop" : ""} h-100 mb-0">
                    <div class="rating-card-head">${renderRankBadgeHtml(rank, isAntitop)}<span class="rubber-tag is-gold">Медаль</span>${renderVotesCountHtml(it.count)}${voteFor("medal", it, it.score)}</div>
                    <div class="quote-card-title"><b>${esc(primary || "Медаль")}</b>${targetHtml}</div>
                    ${it.body ? `<div class="quote-card-reason">${esc(it.body)}</div>` : ""}
                    <div class="quote-card-meta">${issuer}${roundMeta ? ` · ${roundMeta}` : ""}</div>
                </div></div>`;
            }
            const recHtml = secondary
                ? ` (<span class="wrapped-clickable wrapped-char-trigger" data-char="${esc(secondary)}">${esc(secondary)}</span>)`
                : "";
            return `<div class="col-md-6"><div class="quote-card is-achievement is-ranked-card${isAntitop ? " is-antitop" : ""} h-100 mb-0">
                <div class="rating-card-head">${renderRankBadgeHtml(rank, isAntitop)}<span class="rubber-tag is-ink">Ачивка</span>${renderVotesCountHtml(it.count)}${voteFor("achievement", it, it.score)}</div>
                <div class="quote-card-title"><b>${esc(primary || "Ачивка")}</b>${recHtml}</div>
                ${it.body ? `<div class="quote-card-reason">${esc(it.body)}</div>` : ""}
                ${roundMeta ? `<div class="quote-card-meta">${roundMeta}</div>` : ""}
            </div></div>`;
        }).join(""));
        renderRatingsPager($pager, { section: "awards", page: cfg.page, pageSize: RATINGS_PAGE_SIZE, total });
    }

    function renderRankedAnnounceCard(it, rank, isAntitop) {
        let typeTag = `<span class="announces-type-tag">Анонс</span>`;
        if (it.subtype === "fax-station") {
            typeTag = `<span class="announces-type-tag is-fax">Факс</span>`;
        } else if (it.subtype === "fax-centcomm") {
            typeTag = `<span class="announces-type-tag is-centcomm">Ответ ЦК</span>`;
        }
        const body = String(it.body || "").trim();
        const lines = body.split("\n");
        const needsCollapse = body.length > 280 || lines.length > 5;
        const preview = needsCollapse
            ? (lines.slice(0, 5).join("\n").slice(0, 280).trimEnd() + "…")
            : body;
        const metaHtml = roundDateLink(it.round, it.date);
        return `<div class="col-md-6"><div class="quote-card is-announce-ranked is-ranked-card${isAntitop ? " is-antitop" : ""} h-100 mb-0">
            <div class="rating-card-head">${renderRankBadgeHtml(rank, isAntitop)}${typeTag}${renderVotesCountHtml(it.count)}${voteFor("announcement", it, it.score)}</div>
            ${it.title ? `<div class="quote-card-title"><b>${esc(it.title)}</b></div>` : ""}
            <div class="quote-card-reason announce-preview" style="white-space: pre-wrap; word-break: break-word;">«${esc(preview)}»</div>
            ${needsCollapse ? `<div class="quote-card-reason announce-full d-none" style="white-space: pre-wrap; word-break: break-word;">«${esc(body)}»</div>
            <button type="button" class="btn btn-link btn-sm p-0 mt-1 wrapped-link announce-toggle-btn">Показать полностью</button>` : ""}
            ${metaHtml ? `<div class="quote-card-meta">${metaHtml}</div>` : ""}
        </div></div>`;
    }

    function renderRatingsAnnounces() {
        const { cfg, offset, data, error } = getRatingsSectionData("announces");
        const $box = $("#rtg-announces-grid");
        const $meta = $("#rtg-announces-meta");
        const $pager = $("#rtg-announces-pager");
        const isAntitop = cfg.order === "bottom";

        if (error && !data) {
            $meta.text("ошибка загрузки");
            $pager.addClass("d-none").empty();
            $box.html(`<div class="col-12">${renderRatingsErrorHtml("announces", "Не удалось загрузить рейтинг факсов и анонсов.")}</div>`);
            return;
        }
        if (!data) {
            $meta.text("");
            $pager.addClass("d-none").empty();
            $box.empty();
            return;
        }
        const list = Array.isArray(data.items) ? data.items : [];
        const total = Number(data.total || 0);
        const actualOffset = Number(data.offset ?? offset);
        if (!list.length) {
            $meta.text("нет оценок");
            $pager.addClass("d-none").empty();
            $box.html(`<div class="col-12"><div class="ratings-empty-state">
                <p class="mb-2">За ${cfg.year} год пока нет оценённых факсов и анонсов.</p>
                <button type="button" class="btn btn-sm btn-dossier-outline rtg-jump-srv-btn" data-target="#srv-announces-sheet">Перейти к депешам в итогах →</button>
            </div></div>`);
            return;
        }

        $meta.text(formatRatingsMetaLabel(isAntitop, actualOffset, list.length, total));
        $box.html(list.map((it, idx) => renderRankedAnnounceCard(it, actualOffset + idx + 1, isAntitop)).join(""));
        renderRatingsPager($pager, { section: "announces", page: cfg.page, pageSize: RATINGS_PAGE_SIZE, total });
    }

    function renderRatingsSection(section, opts = {}) {
        if (section === "phrases") renderRatingsPhrases(opts);
        else if (section === "awards") renderRatingsAwards();
        else renderRatingsAnnounces();
    }

    async function loadRatingsSection(section, { force = false, silent = false, scrollToTop = false } = {}) {
        const year = state.year;
        const seq = ++state.ratings.sectionReqSeq[section];
        const cfg = getRatingsSectionConfig(section, year);
        const offset = (cfg.page - 1) * RATINGS_PAGE_SIZE;
        const key = ratingsPageCacheKey(year, cfg.apiKind, cfg.order, offset, RATINGS_PAGE_SIZE);
        const hasCached = !force && state.ratings.pageCache.has(key);

        if (!silent && !hasCached) {
            $(`#rtg-${section}-meta`).text("загрузка…");
            $(`#rtg-${section}-pager button`).prop("disabled", true);
        }

        let data;
        try {
            data = await fetchCardRatingsPage(cfg.apiKind, year, cfg.order, cfg.page, force);
            if (seq !== state.ratings.sectionReqSeq[section] || state.mode !== "ratings" || state.year !== year) return;
            const total = Number(data?.total || 0);
            const maxPage = Math.max(1, Math.ceil(total / RATINGS_PAGE_SIZE));
            if (cfg.page > maxPage) {
                setRatingsSectionPage(section, maxPage);
                return await loadRatingsSection(section, { force, silent, scrollToTop });
            }
        } catch {
            if (silent) return;
        }
        if (seq !== state.ratings.sectionReqSeq[section] || state.mode !== "ratings" || state.year !== year) return;
        const items = Array.isArray(data?.items) ? data.items : [];
        if (items.length) {
            await preloadCardVotes(items.map(it => ({
                kind: it.kind || (section === "phrases" ? "phrase" : (section === "announces" ? "announcement" : cfg.apiKind)),
                id: it.id,
            })), { force });
            if (seq !== state.ratings.sectionReqSeq[section] || state.mode !== "ratings" || state.year !== year) return;
        }
        syncRatingsRetryButton();
        renderRatingsSection(section, { silent });
        if (scrollToTop) {
            const el = document.getElementById(`rtg-case-${section}`);
            if (el && el.getBoundingClientRect().top < 0) {
                el.scrollIntoView({ behavior: "smooth", block: "start" });
            }
        }
    }

    async function loadRatingsMode(year, force = false) {
        if (state.ratings.yearLoaded !== year) {
            state.ratings.yearLoaded = year;
            state.ratings.phrasesPage = 1;
            state.ratings.awardsPage = 1;
            state.ratings.announcesPage = 1;
        }
        const seq = ++state.ratings.reqSeq;
        $("#ratings-dashboard").removeClass("d-none");
        $("#rtg-banner-year").text(year);
        const sections = ["phrases", "awards", "announces"];
        const allCached = !force && sections.every(section => {
            const cfg = getRatingsSectionConfig(section, year);
            return state.ratings.pageCache.has(ratingsPageCacheKey(year, cfg.apiKind, cfg.order, (cfg.page - 1) * RATINGS_PAGE_SIZE, RATINGS_PAGE_SIZE));
        });
        $("#rtg-status").toggleClass("d-none", allCached);
        syncDossierToc();

        await Promise.allSettled(sections.map(section => loadRatingsSection(section, { force, silent: false })));
        if (seq !== state.ratings.reqSeq || state.mode !== "ratings" || state.year !== year) return;

        $("#rtg-status").addClass("d-none");
        syncRatingsRetryButton();
        syncDossierToc();
    }

    async function openRatingsMode(scrollTargetId = "") {
        closeQuoteMapDialog();
        state.mode = "ratings";
        syncModeButtons();
        await loadRatingsMode(state.year);
        if (scrollTargetId && state.mode === "ratings") {
            const el = document.querySelector(scrollTargetId);
            if (el) el.scrollIntoView({ behavior: "smooth", block: "start" });
        }
    }

    // ==================== TACTICAL HEATMAP ENGINE & CAMERA ====================
    function buildPaletteLUT(stops) {
        const lut = new Uint8ClampedArray(256 * 4);
        for (let i = 0; i < 256; i++) {
            const t = i / 255;
            let s0 = stops[0];
            let s1 = stops[stops.length - 1];
            for (let k = 0; k < stops.length - 1; k++) {
                if (t >= stops[k][0] && t <= stops[k + 1][0]) {
                    s0 = stops[k];
                    s1 = stops[k + 1];
                    break;
                }
            }
            const span = Math.max(1e-6, s1[0] - s0[0]);
            const u = (t - s0[0]) / span;
            const o = i * 4;
            lut[o] = Math.round(s0[1] + (s1[1] - s0[1]) * u);
            lut[o + 1] = Math.round(s0[2] + (s1[2] - s0[2]) * u);
            lut[o + 2] = Math.round(s0[3] + (s1[3] - s0[3]) * u);
            lut[o + 3] = Math.round(s0[4] + (s1[4] - s0[4]) * u);
        }
        return lut;
    }

    const HEATMAP_LUTS = {
        deaths: buildPaletteLUT([
            [0.00, 0, 0, 0, 0],
            [0.08, 42, 11, 56, 78],
            [0.24, 122, 18, 50, 148],
            [0.48, 204, 34, 36, 200],
            [0.72, 246, 102, 24, 224],
            [0.89, 253, 194, 48, 240],
            [1.00, 255, 252, 218, 250],
        ]),
        explosions: buildPaletteLUT([
            [0.00, 0, 0, 0, 0],
            [0.10, 64, 18, 10, 82],
            [0.30, 156, 34, 14, 162],
            [0.56, 232, 84, 16, 206],
            [0.82, 252, 174, 28, 236],
            [1.00, 255, 254, 230, 250],
        ]),
        emps: buildPaletteLUT([
            [0.00, 0, 0, 0, 0],
            [0.10, 10, 34, 86, 82],
            [0.30, 18, 86, 184, 162],
            [0.58, 28, 154, 242, 208],
            [0.84, 64, 228, 255, 236],
            [1.00, 242, 255, 255, 250],
        ]),
    };

    function buildGaussianKernel(radius, sigma) {
        const size = radius * 2 + 1;
        const weights = new Float32Array(size * size);
        const denom = 2 * sigma * sigma;
        for (let dy = -radius; dy <= radius; dy++) {
            for (let dx = -radius; dx <= radius; dx++) {
                const d2 = dx * dx + dy * dy;
                if (d2 <= radius * radius) {
                    weights[(dy + radius) * size + (dx + radius)] = Math.exp(-d2 / denom);
                }
            }
        }
        return { radius, size, weights };
    }

    const GAUSS_DENSE = buildGaussianKernel(9, 3.8);
    const GAUSS_SPARSE = buildGaussianKernel(11, 4.4);
    const heatmapOverlayCache = new WeakMap();
    const stationHullMaskCache = {};
    const safetyOverlayCache = new WeakMap();

    function getStationHullMask(img, cacheKey, isTiled) {
        if (!img || !cacheKey) return null;
        if (stationHullMaskCache[cacheKey]) return stationHullMaskCache[cacheKey];
        try {
            const proj = activeProjection(isTiled);
            const off = document.createElement("canvas");
            off.width = 1024;
            off.height = 1024;
            const octx = off.getContext("2d");
            octx.drawImage(img, 0, 0, 1024, 1024);
            const data = octx.getImageData(0, 0, 1024, 1024).data;
            const bgR = data[0], bgG = data[1], bgB = data[2], bgA = data[3];
            const useAlpha = bgA < 20;

            const raw = new Uint8Array(256 * 256);
            for (let tx = 1; tx <= 255; tx++) {
                const pxBase = proj.tileLeft(tx);
                for (let ty = 1; ty <= 255; ty++) {
                    const pyBase = proj.tileTop(ty);
                    let nonBg = 0;
                    for (let dx = 0; dx < 4; dx++) {
                        const px = Math.max(0, Math.min(1023, pxBase + dx));
                        for (let dy = 0; dy < 4; dy++) {
                            const py = Math.max(0, Math.min(1023, pyBase + dy));
                            const idx = (py * 1024 + px) * 4;
                            if (useAlpha) {
                                if (data[idx + 3] > 20) nonBg++;
                            } else {
                                const diff = Math.abs(data[idx] - bgR) + Math.abs(data[idx + 1] - bgG) + Math.abs(data[idx + 2] - bgB);
                                if (diff > 12) nonBg++;
                            }
                        }
                    }
                    if (nonBg >= (useAlpha ? 6 : 8)) raw[(tx << 8) | ty] = 1;
                }
            }

            // 4-connected BFS to retain only the largest connected component (main station hull)
            const visited = new Uint8Array(256 * 256);
            const queue = new Int32Array(256 * 256);
            let bestComp = [];
            for (let tx = 1; tx <= 255; tx++) {
                for (let ty = 1; ty <= 255; ty++) {
                    const start = (tx << 8) | ty;
                    if (!raw[start] || visited[start]) continue;
                    visited[start] = 1;
                    let head = 0, tail = 0;
                    queue[tail++] = start;
                    const comp = [];
                    while (head < tail) {
                        const cur = queue[head++];
                        comp.push(cur);
                        const cx = cur >> 8, cy = cur & 0xff;
                        if (cx > 1) { const n = ((cx - 1) << 8) | cy; if (raw[n] && !visited[n]) { visited[n] = 1; queue[tail++] = n; } }
                        if (cx < 255) { const n = ((cx + 1) << 8) | cy; if (raw[n] && !visited[n]) { visited[n] = 1; queue[tail++] = n; } }
                        if (cy > 1) { const n = (cx << 8) | (cy - 1); if (raw[n] && !visited[n]) { visited[n] = 1; queue[tail++] = n; } }
                        if (cy < 255) { const n = (cx << 8) | (cy + 1); if (raw[n] && !visited[n]) { visited[n] = 1; queue[tail++] = n; } }
                    }
                    if (comp.length > bestComp.length) bestComp = comp;
                }
            }

            const mainHull = new Uint8Array(256 * 256);
            for (let i = 0; i < bestComp.length; i++) mainHull[bestComp[i]] = 1;
            stationHullMaskCache[cacheKey] = mainHull;
            return mainHull;
        } catch (e) {
            return null;
        }
    }

    function getOrBuildSafetyOverlay(img, layer, subFilter, style, tileMap) {
        if (!img || !layer) return null;
        const hullKey = tileMap ? `${layer.map_key}:${tileMap.revId}` : layer.map_key;
        const proj = activeProjection(tileMap);
        const hull = getStationHullMask(img, hullKey, !!tileMap);
        if (!hull) return null;

        let byKey = safetyOverlayCache.get(layer);
        const cacheKey = `${subFilter}:${style}:${tileMap ? tileMap.revId : "nano"}`;
        if (byKey && byKey[cacheKey]) return byKey[cacheKey];
        if (!byKey) {
            byKey = {};
            safetyOverlayCache.set(layer, byKey);
        }

        const tileHazard = new Float32Array(256 * 256);
        const addPoints = (pts, weight, rad) => {
            if (!pts || pts.length === 0) return;
            const rSq = rad * rad;
            const sigma2 = 2 * (rad * 0.48) * (rad * 0.48);
            for (let i = 0; i < pts.length; i++) {
                const p = pts[i];
                if (p.x < 1 || p.x > 255 || p.y < 1 || p.y > 255 || p.count <= 0) continue;
                const val = Math.log2(1 + p.count) * weight;
                const x0 = Math.max(1, p.x - rad), x1 = Math.min(255, p.x + rad);
                const y0 = Math.max(1, p.y - rad), y1 = Math.min(255, p.y + rad);
                for (let tx = x0; tx <= x1; tx++) {
                    const dx = tx - p.x;
                    for (let ty = y0; ty <= y1; ty++) {
                        const dy = ty - p.y;
                        const d2 = dx * dx + dy * dy;
                        if (d2 <= rSq) {
                            tileHazard[(tx << 8) | ty] += val * Math.exp(-d2 / sigma2);
                        }
                    }
                }
            }
        };

        if (subFilter === "deaths") {
            addPoints(layer.death_points, 1.0, 6);
        } else if (subFilter === "hazards") {
            addPoints(layer.explosion_points, 1.35, 7);
            addPoints(layer.emp_points, 0.9, 6);
        } else {
            addPoints(layer.death_points, 1.0, 6);
            addPoints(layer.explosion_points, 1.3, 7);
            addPoints(layer.emp_points, 0.75, 6);
        }

        // Compute adaptive reference scale across non-zero hull tiles
        const nonZero = [];
        for (let k = 0; k < 65536; k++) {
            if (hull[k] && tileHazard[k] > 0.05) nonZero.push(tileHazard[k]);
        }
        nonZero.sort((a, b) => a - b);
        const refHazard = nonZero.length > 0
            ? Math.max(2.2, nonZero[Math.min(nonZero.length - 1, Math.floor(nonZero.length * 0.78))])
            : 3.0;

        const off = document.createElement("canvas");
        off.width = 1024;
        off.height = 1024;
        const octx = off.getContext("2d");

        for (let tx = 1; tx <= 255; tx++) {
            const rx = proj.tileLeft(tx);
            for (let ty = 1; ty <= 255; ty++) {
                const k = (tx << 8) | ty;
                if (!hull[k]) continue;
                const h = tileHazard[k];
                const safety = Math.exp(-h / refHazard);
                let fill = null;
                if (safety >= 0.88) {
                    const alpha = style === "tiles" ? 0.44 : 0.40;
                    fill = `rgba(52, 211, 153, ${alpha})`;
                } else if (safety >= 0.65) {
                    const u = (safety - 0.65) / 0.23;
                    const alpha = (0.14 + u * 0.22).toFixed(3);
                    fill = `rgba(16, 185, 129, ${alpha})`;
                } else if (safety <= 0.30) {
                    const u = (0.30 - safety) / 0.30;
                    const alpha = (0.16 + u * 0.34).toFixed(3);
                    fill = `rgba(220, 38, 38, ${alpha})`;
                }
                if (fill) {
                    octx.fillStyle = fill;
                    octx.fillRect(rx, proj.tileTop(ty), 4, 4);
                }
            }
        }

        const res = { canvas: off };
        byKey[cacheKey] = res;
        return res;
    }

    function createHeatmapCam(prefix) {
        return {
            prefix,
            frameMode: "station",
            mapKey: "box",
            revId: "",
            crop: null,
            minViewSize: 128,
            viewX: 44,
            viewY: 176,
            viewSize: 780,
            baseSize: 780,
            hoverTile: null,
            dragging: false,
            dragMoved: false,
            getBaseCrop(mapKey, tileMap) {
                if (tileMap && tileMap.crop) return tileMap.crop;
                if (this.crop && this.mapKey === mapKey) return this.crop;
                return STATION_CROP_BOUNDS[mapKey] || { x: 0, y: 0, size: 1024 };
            },
            clamp() {
                const minSz = this.minViewSize || 128;
                this.viewSize = Math.max(minSz, Math.min(1024, this.viewSize));
                this.viewX = Math.max(0, Math.min(1024 - this.viewSize, this.viewX));
                this.viewY = Math.max(0, Math.min(1024 - this.viewSize, this.viewY));
            },
            setMap(mapKey, resetView, tileMap) {
                this.mapKey = mapKey || "box";
                this.revId = tileMap ? tileMap.revId : "";
                this.crop = tileMap && tileMap.crop ? tileMap.crop : null;
                this.minViewSize = tileMap ? 48 : 128;
                const crop = this.getBaseCrop(this.mapKey, tileMap);
                this.baseSize = this.frameMode === "full" ? 1024 : crop.size;
                if (resetView) {
                    if (this.frameMode === "full") {
                        this.viewX = 0;
                        this.viewY = 0;
                        this.viewSize = 1024;
                    } else {
                        this.viewX = crop.x;
                        this.viewY = crop.y;
                        this.viewSize = crop.size;
                    }
                    this.hoverTile = null;
                    this.syncUI();
                } else {
                    this.clamp();
                }
            },
            setFrameMode(mode) {
                this.frameMode = mode;
                this.setMap(this.mapKey, true, this.revId ? { revId: this.revId, crop: this.crop } : null);
            },
            zoomToTile(tileX, tileY, targetSize, tileMap) {
                const proj = activeProjection(tileMap !== undefined ? tileMap : !!this.revId);
                const cx = proj.tileCenterX(tileX);
                const cy = proj.tileCenterY(tileY);
                const minSz = this.minViewSize || 128;
                this.viewSize = Math.max(minSz, Math.min(1024, targetSize || (this.revId ? 160 : 240)));
                this.viewX = cx - this.viewSize / 2;
                this.viewY = cy - this.viewSize / 2;
                this.clamp();
                this.syncUI();
            },
            zoomAt(normX, normY, factor) {
                const minSz = this.minViewSize || 128;
                const nextSize = Math.max(minSz, Math.min(1024, this.viewSize * factor));
                const anchorX = this.viewX + normX * this.viewSize;
                const anchorY = this.viewY + normY * this.viewSize;
                this.viewSize = nextSize;
                this.viewX = anchorX - normX * nextSize;
                this.viewY = anchorY - normY * nextSize;
                this.clamp();
                this.syncUI();
            },
            panBy(dxNorm, dyNorm) {
                this.viewX -= dxNorm * this.viewSize;
                this.viewY -= dyNorm * this.viewSize;
                this.clamp();
                this.syncUI();
            },
            syncUI() {
                const zoom = this.baseSize / Math.max(1, this.viewSize);
                $(`#${this.prefix}-hm-zoom-label`).text(`${fmtDec(zoom, 1)}×`);
                $(`#btn-${this.prefix}-hm-focus`).toggleClass("active", this.frameMode === "station");
                $(`#btn-${this.prefix}-hm-full`).toggleClass("active", this.frameMode === "full");
            },
        };
    }

    function bindHeatmapCameraControls(prefix, cam, onRedraw) {
        $(`#btn-${prefix}-hm-zoom-in`).on("click", () => {
            cam.zoomAt(0.5, 0.5, 0.72);
            onRedraw();
        });
        $(`#btn-${prefix}-hm-zoom-out`).on("click", () => {
            cam.zoomAt(0.5, 0.5, 1.38);
            onRedraw();
        });
        $(`#btn-${prefix}-hm-focus`).on("click", () => {
            if (prefix === "srv") state.heatmapActiveHotspot = -1;
            if (prefix === "plr") state.playerHeatmapActiveHotspot = -1;
            cam.setFrameMode("station");
            onRedraw();
        });
        $(`#btn-${prefix}-hm-full`).on("click", () => {
            if (prefix === "srv") state.heatmapActiveHotspot = -1;
            if (prefix === "plr") state.playerHeatmapActiveHotspot = -1;
            cam.setFrameMode("full");
            onRedraw();
        });
    }

    function getOrBuildHeatmapOverlay(pts, mode, style, isTiled) {
        if (!pts || pts.length === 0) return null;
        const proj = activeProjection(isTiled);
        let byStyle = heatmapOverlayCache.get(pts);
        const cacheKey = `${mode}:${style}:${isTiled ? "dmm" : "nano"}`;
        if (byStyle && byStyle[cacheKey]) {
            return byStyle[cacheKey];
        }
        if (!byStyle) {
            byStyle = {};
            heatmapOverlayCache.set(pts, byStyle);
        }

        const off = document.createElement("canvas");
        off.width = 1024;
        off.height = 1024;
        const octx = off.getContext("2d");
        const lut = HEATMAP_LUTS[mode] || HEATMAP_LUTS.deaths;

        if (style === "tiles") {
            const sorted = pts.slice().sort((a, b) => a.count - b.count);
            const p985 = sorted[Math.min(sorted.length - 1, Math.floor(sorted.length * 0.985))].count;
            const refCnt = Math.max(p985, 4);
            const logRef = Math.log2(1 + refCnt);
            const logMax = Math.log2(1 + sorted[sorted.length - 1].count);

            for (const p of sorted) {
                const v = Math.log2(1 + p.count);
                let t;
                if (v <= logRef) {
                    t = Math.pow(v / logRef, 0.82) * 0.86;
                } else {
                    const span = Math.max(logRef * 0.7, logMax - logRef);
                    t = 0.86 + 0.14 * (1 - Math.exp(-((v - logRef) / span) * 2.4));
                }
                const idx = Math.max(1, Math.min(255, Math.round(t * 255))) * 4;
                octx.fillStyle = `rgba(${lut[idx]}, ${lut[idx + 1]}, ${lut[idx + 2]}, ${(lut[idx + 3] / 255).toFixed(3)})`;
                octx.fillRect(proj.tileLeft(p.x), proj.tileTop(p.y), 4, 4);
            }
            const res = { canvas: off };
            byStyle[cacheKey] = res;
            return res;
        }

        const density = new Float32Array(1024 * 1024);
        const kernel = pts.length <= 50 ? GAUSS_SPARSE : GAUSS_DENSE;
        const R = kernel.radius;
        const kSize = kernel.size;
        const kWeights = kernel.weights;

        for (let i = 0; i < pts.length; i++) {
            const p = pts[i];
            if (p.x < 1 || p.x > 255 || p.y < 1 || p.y > 255 || p.count <= 0) continue;
            const cx = proj.tileCenterX(p.x);
            const cy = proj.tileCenterY(p.y);
            const w = Math.log2(1 + p.count);

            const x0 = Math.max(0, cx - R);
            const x1 = Math.min(1023, cx + R);
            const y0 = Math.max(0, cy - R);
            const y1 = Math.min(1023, cy + R);
            for (let py = y0; py <= y1; py++) {
                const kRow = (py - cy + R) * kSize;
                const dRow = py * 1024;
                for (let px = x0; px <= x1; px++) {
                    const kw = kWeights[kRow + (px - cx + R)];
                    if (kw > 0) {
                        density[dRow + px] += w * kw;
                    }
                }
            }

            // Crisp tile core boost so exact corridors and doorways stay legible
            const tx0 = Math.max(0, proj.tileLeft(p.x));
            const ty0 = Math.max(0, proj.tileTop(p.y));
            const tx1 = Math.min(1023, tx0 + 3);
            const ty1 = Math.min(1023, ty0 + 3);
            const coreBoost = 0.38 * w;
            for (let py = ty0; py <= ty1; py++) {
                const dRow = py * 1024;
                for (let px = tx0; px <= tx1; px++) {
                    density[dRow + px] += coreBoost;
                }
            }
        }

        const samples = [];
        let maxVal = 0;
        for (let py = 0; py < 1024; py += 2) {
            const row = py * 1024;
            for (let px = 0; px < 1024; px += 2) {
                const v = density[row + px];
                if (v > 0.02) {
                    samples.push(v);
                    if (v > maxVal) maxVal = v;
                }
            }
        }
        // Ensure true maxVal is accurate across odd pixels too
        for (let i = 0; i < density.length; i++) {
            if (density[i] > maxVal) maxVal = density[i];
        }

        if (samples.length > 0 && maxVal > 0) {
            samples.sort((a, b) => a - b);
            const pHigh = samples[Math.min(samples.length - 1, Math.floor(samples.length * 0.988))];
            const minClusterRef = pts.length > 80 ? 3.2 : 2.5;
            const ref = Math.max(pHigh, minClusterRef);
            const shoulderSpan = Math.max(ref * 0.8, maxVal - ref);

            const imgData = octx.createImageData(1024, 1024);
            const pix = imgData.data;
            for (let i = 0; i < density.length; i++) {
                const v = density[i];
                if (v <= 0.025) continue;
                let t;
                if (v <= ref) {
                    t = Math.pow(v / ref, 0.82) * 0.86;
                } else {
                    t = 0.86 + 0.14 * (1 - Math.exp(-((v - ref) / shoulderSpan) * 2.4));
                }
                const lutIdx = Math.max(1, Math.min(255, Math.round(t * 255))) * 4;
                const pIdx = i * 4;
                pix[pIdx] = lut[lutIdx];
                pix[pIdx + 1] = lut[lutIdx + 1];
                pix[pIdx + 2] = lut[lutIdx + 2];
                pix[pIdx + 3] = lut[lutIdx + 3];
            }
            octx.putImageData(imgData, 0, 0);
        }

        const res = { canvas: off };
        byStyle[cacheKey] = res;
        return res;
    }

    const EMP_ANOMALY_MAX_SHARE_PCT = 70;
    const EMP_ANOMALY_MIN_ZONE_COUNT = 5;

    function computeClientHotspots(pts, total, opts = {}) {
        if (!pts || pts.length === 0 || total <= 0) return [];
        const maxSharePct = opts.maxSharePct || 0;
        const minAnomalyCount = opts.minAnomalyCount || 0;
        const grid = new Map();
        const ptMap = new Map();
        for (const p of pts) {
            const k = (p.x << 8) | p.y;
            grid.set(k, (grid.get(k) || 0) + p.count);
            ptMap.set(k, p);
        }
        const cands = [];
        for (const [k, p] of ptMap.entries()) {
            const cx = k >> 8;
            const cy = k & 0xff;
            let sum = 0;
            for (let dx = -6; dx <= 6; dx++) {
                for (let dy = -6; dy <= 6; dy++) {
                    if (dx * dx + dy * dy > 36) continue;
                    const nx = cx + dx;
                    const ny = cy + dy;
                    if (nx >= 1 && nx <= 255 && ny >= 1 && ny <= 255) {
                        sum += grid.get((nx << 8) | ny) || 0;
                    }
                }
            }
            cands.push({ x: cx, y: cy, zoneSum: sum, peak: p.count });
        }
        cands.sort((a, b) => (b.zoneSum - a.zoneSum) || (b.peak - a.peak));

        const chosen = [];
        const excluded = [];
        for (const c of cands) {
            if (chosen.length >= 5) break;
            let px = c.x, py = c.y, bestPeak = grid.get((px << 8) | py) || 0;
            for (let dx = -4; dx <= 4; dx++) {
                for (let dy = -4; dy <= 4; dy++) {
                    if (dx * dx + dy * dy > 16) continue;
                    const nx = c.x + dx, ny = c.y + dy;
                    if (nx < 1 || nx > 255 || ny < 1 || ny > 255) continue;
                    const v = grid.get((nx << 8) | ny) || 0;
                    if (v > bestPeak) {
                        bestPeak = v;
                        px = nx;
                        py = ny;
                    }
                }
            }
            if (chosen.some(prev => (px - prev.x) ** 2 + (py - prev.y) ** 2 < 256)) continue;
            if (excluded.some(ex => (px - ex.x) ** 2 + (py - ex.y) ** 2 < 256)) continue;
            let zoneCount = 0;
            for (let dx = -6; dx <= 6; dx++) {
                for (let dy = -6; dy <= 6; dy++) {
                    if (dx * dx + dy * dy > 36) continue;
                    const nx = px + dx, ny = py + dy;
                    if (nx < 1 || nx > 255 || ny < 1 || ny > 255) continue;
                    zoneCount += grid.get((nx << 8) | ny) || 0;
                }
            }
            if (zoneCount <= 0) continue;
            const sharePct = Math.round((zoneCount * 1000) / total) / 10;
            if (maxSharePct > 0 && zoneCount >= minAnomalyCount && sharePct > maxSharePct) {
                excluded.push({ x: px, y: py });
                continue;
            }
            chosen.push({
                rank: chosen.length + 1,
                x: px,
                y: py,
                zone_count: zoneCount,
                peak_count: bestPeak,
                share_pct: sharePct,
                top_role: (ptMap.get((px << 8) | py) || {}).top_role || "",
            });
        }

        chosen.sort((a, b) =>
            (b.zone_count - a.zone_count) ||
            (b.peak_count - a.peak_count) ||
            (a.x - b.x) ||
            (a.y - b.y)
        );

        let effectiveTotal = total;
        if (excluded.length > 0) {
            const excludedTiles = new Set();
            let excludedCount = 0;
            for (const ex of excluded) {
                for (let dx = -9; dx <= 9; dx++) {
                    for (let dy = -9; dy <= 9; dy++) {
                        if (dx * dx + dy * dy > 81) continue;
                        const nx = ex.x + dx;
                        const ny = ex.y + dy;
                        if (nx < 1 || nx > 255 || ny < 1 || ny > 255) continue;
                        const key = (nx << 8) | ny;
                        if (excludedTiles.has(key)) continue;
                        excludedTiles.add(key);
                        excludedCount += grid.get(key) || 0;
                    }
                }
            }
            effectiveTotal = total - excludedCount;
        }

        chosen.forEach((z, idx) => {
            z.rank = idx + 1;
            if (excluded.length > 0 && effectiveTotal > 0) {
                z.share_pct = Math.min(100, Math.round((z.zone_count * 1000) / effectiveTotal) / 10);
            }
        });

        return chosen;
    }

    function drawTacticalGrid(ctx, cam, proj) {
        const p = proj || activeProjection(false);
        const scale = 1024 / cam.viewSize;
        ctx.save();
        ctx.strokeStyle = "rgba(119, 205, 255, 0.10)";
        ctx.lineWidth = 1;
        ctx.fillStyle = "rgba(147, 197, 253, 0.45)";
        ctx.font = "600 13px Consolas, monospace";
        const step = cam.viewSize <= 140 ? 5 : (cam.viewSize <= 360 ? 10 : 25);
        for (let t = step; t <= 250; t += step) {
            const mx = p.tileCenterX(t);
            const sx = (mx - cam.viewX) * scale;
            if (sx >= 0 && sx <= 1024) {
                ctx.beginPath();
                ctx.moveTo(sx, 0);
                ctx.lineTo(sx, 1024);
                ctx.stroke();
                ctx.textAlign = "center";
                ctx.fillText(String(t), sx, 16);
            }
            const my = p.tileCenterY(t);
            const sy = (my - cam.viewY) * scale;
            if (sy >= 0 && sy <= 1024) {
                ctx.beginPath();
                ctx.moveTo(0, sy);
                ctx.lineTo(1024, sy);
                ctx.stroke();
                ctx.textAlign = "left";
                ctx.fillText(String(t), 6, sy - 4);
            }
        }
        ctx.restore();
    }

    function drawHotspotPins(ctx, cam, hotspots, mode, activeIdx, pinScale = 1, proj = null) {
        if (!hotspots || hotspots.length === 0) return;
        const p = proj || activeProjection(false);
        const scale = 1024 / cam.viewSize;
        const s = pinScale || 1;
        const accent = mode === "safety" ? "#34d399" : (mode === "explosions" ? "#fbbf24" : (mode === "emps" ? "#38bdf8" : "#f87171"));
        ctx.save();
        hotspots.forEach((h, idx) => {
            const mx = p.tileCenterX(h.x);
            const my = p.tileCenterY(h.y);
            const sx = (mx - cam.viewX) * scale;
            const sy = (my - cam.viewY) * scale;
            const margin = Math.round(30 * s);
            if (sx < -margin || sx > 1024 + margin || sy < -margin || sy > 1024 + margin) return;

            const isActive = idx === activeIdx;
            const ringR = (isActive ? 22 : 16) * s;

            if (mode === "safety") {
                ctx.fillStyle = isActive ? "rgba(52, 211, 153, 0.24)" : "rgba(16, 185, 129, 0.14)";
                ctx.beginPath();
                ctx.arc(sx, sy, ringR + 4 * s, 0, Math.PI * 2);
                ctx.fill();
            }

            ctx.strokeStyle = isActive ? "#ffffff" : accent;
            ctx.lineWidth = (isActive ? 3 : 2) * s;
            ctx.beginPath();
            ctx.arc(sx, sy, ringR, 0, Math.PI * 2);
            ctx.stroke();

            // Crosshair ticks
            ctx.beginPath();
            ctx.moveTo(sx - ringR - 5 * s, sy); ctx.lineTo(sx - ringR + 4 * s, sy);
            ctx.moveTo(sx + ringR - 4 * s, sy); ctx.lineTo(sx + ringR + 5 * s, sy);
            ctx.moveTo(sx, sy - ringR - 5 * s); ctx.lineTo(sx, sy - ringR + 4 * s);
            ctx.moveTo(sx, sy + ringR - 4 * s); ctx.lineTo(sx, sy + ringR + 5 * s);
            ctx.stroke();

            // Badge pill with rank number
            const bx = sx + ringR - 2 * s;
            const by = sy - ringR - 14 * s;
            const bw = 24 * s;
            const bh = 20 * s;
            ctx.fillStyle = isActive ? accent : "rgba(6, 14, 24, 0.92)";
            ctx.fillRect(bx, by, bw, bh);
            ctx.strokeStyle = isActive ? "#ffffff" : accent;
            ctx.lineWidth = 1.5 * s;
            ctx.strokeRect(bx, by, bw, bh);

            ctx.fillStyle = isActive ? "#050a10" : "#ffffff";
            ctx.font = `bold ${Math.round(13 * s)}px Consolas, monospace`;
            ctx.textAlign = "center";
            ctx.textBaseline = "middle";
            ctx.fillText(String(h.rank || idx + 1), bx + bw / 2, by + bh / 2 + 0.5);
        });
        ctx.restore();
    }

    function drawHoverTileHighlight(ctx, cam, proj) {
        if (!cam.hoverTile) return;
        const p = proj || activeProjection(false);
        const scale = 1024 / cam.viewSize;
        const tx = (p.tileLeft(cam.hoverTile.x) - cam.viewX) * scale;
        const ty = (p.tileTop(cam.hoverTile.y) - cam.viewY) * scale;
        const size = Math.max(4, 4 * scale);
        ctx.save();
        ctx.strokeStyle = "#38bdf8";
        ctx.lineWidth = 2;
        ctx.strokeRect(tx, ty, size, size);
        ctx.restore();
    }

    function getActiveHeatmapLayer(hm) {
        const maps = hm.maps || [];
        if (maps.length > 0) {
            return maps.find(m => m.map_key === state.heatmapMapKey) || maps[0];
        }
        return {
            map_key: "box",
            title: "Box Station",
            image_url: "/web/static/images/nanomap_exodus_1.png",
            total_deaths: hm.total_box_deaths || 0,
            total_explodes: hm.total_box_explodes || 0,
            total_emps: hm.total_box_emps || 0,
            deadliest_tile: hm.deadliest_tile,
            death_points: hm.death_points || [],
            explosion_points: hm.explosion_points || [],
            emp_points: hm.emp_points || [],
        };
    }

    function resolveNearestAreaName(layer, x, y, preferredHotspots) {
        if (!layer) return "";
        const lists = [
            preferredHotspots,
            layer.hotspots,
            layer.death_hotspots,
            layer.explosion_hotspots,
            layer.emp_hotspots,
            layer.safety?.safest_rooms,
            layer.safety?.safe_zones,
        ];
        let bestName = "";
        let bestD2 = 82; // radius <= 9 tiles
        for (const list of lists) {
            if (!list || list.length === 0) continue;
            for (const item of list) {
                const nm = item?.area_name || item?.name;
                if (!nm) continue;
                const dx = item.x - x;
                const dy = item.y - y;
                const d2 = dx * dx + dy * dy;
                if (d2 < bestD2) {
                    bestD2 = d2;
                    bestName = nm;
                }
            }
        }
        return bestName;
    }

    function getServerHeatmapViewData(hm) {
        const layer = getActiveHeatmapLayer(hm);
        const mode = state.heatmapMode;
        let subFilter = state.heatmapSubFilter;
        let pts = layer.death_points || [];
        let hotspots = layer.death_hotspots || [];
        let total = layer.total_deaths || 0;
        let unit = "смертей";
        let empAnomalyExcluded = false;

        if (mode === "deaths") {
            if (subFilter === "antags" && (layer.antag_death_points || []).length > 0) {
                pts = layer.antag_death_points;
                hotspots = layer.antag_hotspots || [];
                total = layer.total_antag_deaths || 0;
            } else if (subFilter === "sec" && (layer.sec_death_points || []).length > 0) {
                pts = layer.sec_death_points;
                hotspots = layer.sec_hotspots || [];
                total = layer.total_sec_deaths || 0;
            } else {
                state.heatmapSubFilter = "all";
                subFilter = "all";
            }
        } else if (mode === "explosions") {
            unit = "взрывов";
            if (subFilter === "heavy" && (layer.heavy_explosion_points || []).length > 0) {
                pts = layer.heavy_explosion_points;
                hotspots = layer.heavy_exp_hotspots || [];
                total = layer.total_heavy_explodes || 0;
            } else {
                state.heatmapSubFilter = "all";
                subFilter = "all";
                pts = layer.explosion_points || [];
                hotspots = layer.explosion_hotspots || [];
                total = layer.total_explodes || 0;
            }
        } else if (mode === "emps") {
            unit = "ЭМИ";
            state.heatmapSubFilter = "all";
            subFilter = "all";
            pts = layer.emp_points || [];
            total = layer.total_emps || 0;
            const rawEmp = layer.emp_hotspots || [];
            const hasAnomalousServerEmp = rawEmp.some(h =>
                (h.share_pct || 0) > EMP_ANOMALY_MAX_SHARE_PCT &&
                (h.zone_count || 0) >= EMP_ANOMALY_MIN_ZONE_COUNT
            );
            if (hasAnomalousServerEmp && pts.length > 0) {
                hotspots = computeClientHotspots(pts, total, {
                    maxSharePct: EMP_ANOMALY_MAX_SHARE_PCT,
                    minAnomalyCount: EMP_ANOMALY_MIN_ZONE_COUNT,
                }).map(h => {
                    let bestName = "";
                    let bestD2 = 37;
                    for (const prev of rawEmp) {
                        if (!prev?.area_name) continue;
                        const dx = prev.x - h.x;
                        const dy = prev.y - h.y;
                        const d2 = dx * dx + dy * dy;
                        if (d2 < bestD2) {
                            bestD2 = d2;
                            bestName = prev.area_name;
                        }
                    }
                    return {
                        ...h,
                        area_name: bestName || resolveNearestAreaName(layer, h.x, h.y, null),
                    };
                });
                empAnomalyExcluded = true;
            } else {
                hotspots = rawEmp
                    .filter(h => !((h.share_pct || 0) > EMP_ANOMALY_MAX_SHARE_PCT && (h.zone_count || 0) >= EMP_ANOMALY_MIN_ZONE_COUNT))
                    .map((h, idx) => ({ ...h, rank: idx + 1 }));
                empAnomalyExcluded = hotspots.length > 0 &&
                    total > 0 &&
                    hotspots[0].zone_count > 0 &&
                    hotspots[0].share_pct > (hotspots[0].zone_count * 100 / total) * 1.5;
            }
        } else if (mode === "safety") {
            unit = "смен";
            const safety = layer.safety || {};
            if (subFilter === "deaths") {
                hotspots = safety.death_safe_zones || safety.safe_zones || [];
            } else if (subFilter === "hazards") {
                hotspots = safety.hazard_safe_zones || safety.safe_zones || [];
            } else {
                state.heatmapSubFilter = "all";
                subFilter = "all";
                hotspots = safety.safe_zones || [];
            }
            pts = layer.death_points || [];
            total = safety.total_rounds || 0;
        }

        if (mode !== "safety" && (!hotspots || hotspots.length === 0) && pts.length > 0) {
            hotspots = mode === "emps"
                ? computeClientHotspots(pts, total, {
                    maxSharePct: EMP_ANOMALY_MAX_SHARE_PCT,
                    minAnomalyCount: EMP_ANOMALY_MIN_ZONE_COUNT,
                })
                : computeClientHotspots(pts, total);
        }

        return { layer, mode, subFilter, pts, hotspots, total, unit, empAnomalyExcluded };
    }

    function syncHeatmapPills($container, items, activeKey, pillClass, dataAttr) {
        if (!items || items.length === 0) {
            $container.empty();
            return;
        }
        const $btns = $container.children("button");
        let same = $btns.length === items.length;
        if (same) {
            $btns.each(function (idx) {
                const it = items[idx];
                if ($(this).attr(`data-${dataAttr}`) !== String(it.key) || $(this).text() !== it.label) {
                    same = false;
                    return false;
                }
            });
        }
        if (!same) {
            let html = "";
            for (const it of items) {
                const isAct = it.key === activeKey;
                html += `<button type="button" class="btn ${pillClass}${isAct ? " active" : ""}" data-${dataAttr}="${esc(it.key)}" aria-pressed="${isAct}">${esc(it.label)}</button>`;
            }
            $container.html(html);
        } else {
            $btns.each(function (idx) {
                const isAct = items[idx].key === activeKey;
                $(this).toggleClass("active", isAct).attr("aria-pressed", String(isAct));
            });
        }
    }

    function renderServerHeatmapControls(view) {
        const { layer, mode, subFilter, pts, hotspots, total, unit } = view;
        let opts = [];
        if (mode === "deaths") {
            opts = [
                { key: "all", label: `Все (${fmtNum(layer.total_deaths)})` },
                { key: "antags", label: `Антаги (${fmtNum(layer.total_antag_deaths || 0)})` },
                { key: "sec", label: `СБ и Главы (${fmtNum(layer.total_sec_deaths || 0)})` },
            ];
        } else if (mode === "explosions") {
            opts = [
                { key: "all", label: `Все (${fmtNum(layer.total_explodes)})` },
                { key: "heavy", label: `Мощные (${fmtNum(layer.total_heavy_explodes || 0)})` },
            ];
        } else if (mode === "safety") {
            opts = [
                { key: "all", label: "Общая (все ЧП)" },
                { key: "deaths", label: "Без смертей" },
                { key: "hazards", label: "Без взрывов и ЭМИ" },
            ];
        }
        syncHeatmapPills($("#hm-subfilter-pills"), opts, subFilter, "hm-subfilter-btn", "subfilter");
        $("#hm-subfilter-pills").toggleClass("d-none", opts.length === 0);

        $("#btn-hm-pins").html(
            mode === "safety"
                ? '<i class="fa-solid fa-shield-halved me-1"></i>Бункеры #1–5'
                : '<i class="fa-solid fa-crosshairs me-1"></i>Очаги #1–5'
        );

        $("#srv-heatmap-console").attr("data-mode", mode);

        const gradEl = $("#srv-hm-legend-grad");
        gradEl.removeClass("hm-grad-deaths hm-grad-explosions hm-grad-emps hm-grad-safety").addClass(`hm-grad-${mode}`);

        if (mode === "safety") {
            const safety = layer.safety || {};
            const getZonePct = (z) => {
                if (subFilter === "deaths") return z.death_free_pct;
                if (subFilter === "hazards") {
                    return (z.hazard_free_pct !== undefined && z.hazard_free_pct !== null)
                        ? z.hazard_free_pct
                        : Math.min(z.explosion_free_pct, z.emp_free_pct);
                }
                return z.survival_pct;
            };
            const bestZone = hotspots && hotspots.length > 0 ? hotspots[0] : null;
            const bestPct = bestZone ? getZonePct(bestZone) : 0;

            $("#srv-hm-legend-min").text("Зона риска");
            $("#srv-hm-legend-mid").text("Умеренно");
            $("#srv-hm-legend-max").text("Тихая гавань (99%+)");
            $("#srv-hm-sidebar-title")
                .html('<i class="fa-solid fa-shield-halved hm-title-icon me-1" aria-hidden="true"></i>Тихие гавани')
                .attr("title", "5 разнесённых по корпусу тихих зон радиуса 5 тайлов (включая техи и коридоры)");

            $("#srv-hm-kpis").html(`
                <div class="hm-kpi-cell">
                    <div class="hm-kpi-label">Смен</div>
                    <div class="hm-kpi-val">${fmtNum(safety.total_rounds || 0)}</div>
                </div>
                <div class="hm-kpi-cell hm-kpi-primary">
                    <div class="hm-kpi-label">Лучшая зона</div>
                    <div class="hm-kpi-val">${bestZone ? fmtPct(bestPct) : "—"}</div>
                </div>
                <div class="hm-kpi-cell">
                    <div class="hm-kpi-label">Тихих тайлов</div>
                    <div class="hm-kpi-val">${fmtPct(safety.safe_tile_ratio_pct)}</div>
                </div>
            `);

            if (!hotspots || hotspots.length === 0) {
                $("#srv-hm-hotspots").html('<div class="hm-empty-note">Недостаточно данных для расчёта безопасных зон.</div>');
                return;
            }

            let hsHtml = "";
            hotspots.forEach((z, idx) => {
                const active = idx === state.heatmapActiveHotspot ? "active" : "";
                const mainPct = getZonePct(z);
                const areaLabel = z.area_name || `Сектор (${z.x}, ${z.y})`;
                const barPct = Math.max(8, Math.min(100, Math.round(mainPct)));
                const isZero = subFilter === "deaths"
                    ? z.deaths === 0
                    : (subFilter === "hazards" ? (z.explosions === 0 && z.emps === 0) : z.incident_rounds === 0);

                const tags = [];
                if (isZero) {
                    const zeroLabel = subFilter === "deaths"
                        ? "0 смертей за год"
                        : (subFilter === "hazards" ? "0 взрывов и ЭМИ" : "0 ЧП за год");
                    tags.push(`<span class="hm-chip hm-chip-safe">${zeroLabel}</span>`);
                } else {
                    if (z.deaths > 0) tags.push(`<span class="hm-chip hm-chip-antag">смертей: ${fmtNum(z.deaths)}</span>`);
                    if (z.explosions > 0) tags.push(`<span class="hm-chip hm-chip-blast">взрывов: ${fmtNum(z.explosions)}</span>`);
                    if (z.emps > 0) tags.push(`<span class="hm-chip hm-chip-role">ЭМИ: ${fmtNum(z.emps)}</span>`);
                }
                if (z.calm_streak > 1) {
                    tags.push(`<span class="hm-chip hm-chip-safe-soft">1 ЧП / ~${fmtNum(z.calm_streak)} смен</span>`);
                }
                if (z.safer_factor >= 2) {
                    tags.push(`<span class="hm-chip hm-chip-safe-soft">в ${fmtDec(z.safer_factor)}× тише #1</span>`);
                }
                const tagsHtml = tags.length ? `<div class="hm-hotspot-tags">${tags.join("")}</div>` : "";

                hsHtml += `<button type="button" class="hm-hotspot-card hm-mode-safety ${active}" data-hotspot-idx="${idx}" title="Приблизить к зоне (${z.x}, ${z.y})">
                    <div class="hm-hotspot-head">
                        <span class="hm-hotspot-title"><span class="hm-hotspot-rank">#${z.rank || idx + 1}</span><span class="hm-hotspot-area">${esc(areaLabel)}</span></span>
                        <span class="hm-safety-pct">${fmtPct(mainPct)}</span>
                    </div>
                    <div class="hm-hotspot-bar" aria-hidden="true"><span style="width:${barPct}%"></span></div>
                    ${tagsHtml}
                </button>`;
            });
            $("#srv-hm-hotspots").html(hsHtml);
            return;
        }

        const maxTile = pts.length > 0 ? pts[0].count : 0;
        const totalLabel = mode === "explosions" ? "Взрывов" : (mode === "emps" ? "ЭМИ" : "Смертей");
        $("#srv-hm-legend-min").text("Редко (1)");
        $("#srv-hm-legend-mid").text(mode === "emps" ? "Зона импульсов" : (mode === "explosions" ? "Зона взрывов" : "Горячая зона"));
        $("#srv-hm-legend-max").text(maxTile > 0 ? `Пик тайла: ${fmtNum(maxTile)}` : "Пик");
        const sidebarTitle = $("#srv-hm-sidebar-title")
            .html('<i class="fa-solid fa-bullseye hm-title-icon me-1" aria-hidden="true"></i>Главные очаги');
        if (mode === "emps" && view.empAnomalyExcluded) {
            sidebarTitle.attr("title", "Доли пересчитаны без аномального очага ЭМИ (>70%, вероятная сингулярность)");
        } else {
            sidebarTitle.removeAttr("title");
        }

        const topTile = pts.length > 0 ? pts[0] : null;
        $("#srv-hm-kpis").html(`
            <div class="hm-kpi-cell hm-kpi-primary">
                <div class="hm-kpi-label">${totalLabel}</div>
                <div class="hm-kpi-val">${fmtNum(total)}</div>
            </div>
            <div class="hm-kpi-cell" title="Уникальных тайлов с событиями">
                <div class="hm-kpi-label">Точек</div>
                <div class="hm-kpi-val">${fmtNum(pts.length)}</div>
            </div>
            <div class="hm-kpi-cell">
                <div class="hm-kpi-label">Пик / точка</div>
                <div class="hm-kpi-val">${topTile ? fmtNum(topTile.count) : "0"}</div>
            </div>
        `);

        if (!hotspots || hotspots.length === 0) {
            const emptyMsg = mode === "emps" && total > 0
                ? "Очаги ЭМИ с долей выше 70% (вероятная сингулярность) скрыты."
                : "На выбранном слое событий не зафиксировано.";
            $("#srv-hm-hotspots").html(`<div class="hm-empty-note">${emptyMsg}</div>`);
            return;
        }

        const maxZoneCount = Math.max(...hotspots.map(item => item.zone_count || 0), 1);
        let hsHtml = "";
        hotspots.forEach((h, idx) => {
            const active = idx === state.heatmapActiveHotspot ? "active" : "";
            const areaLabel = h.area_name || `Сектор (${h.x}, ${h.y})`;
            const barPct = Math.max(8, Math.round(((h.zone_count || 0) / maxZoneCount) * 100));

            const tags = [];
            if (h.peak_count > 1 && h.peak_count < h.zone_count) {
                tags.push(`<span class="hm-chip hm-chip-peak" title="Максимум событий на одной клетке очага">пик ${fmtNum(h.peak_count)}</span>`);
            }
            if (h.top_role) {
                tags.push(`<span class="hm-chip hm-chip-role" title="Самая частая профессия погибших в этом очаге">${esc(translateBanJob(h.top_role))}</span>`);
            }
            if (mode === "deaths" && h.antag_pct > 0) {
                tags.push(`<span class="hm-chip hm-chip-antag" title="Доля смертей антагонистов в этом очаге">${fmtPct(h.antag_pct)} антаги</span>`);
            }
            if (mode === "explosions" && h.max_range > 0) {
                tags.push(`<span class="hm-chip hm-chip-blast">радиус до ${fmtNum(h.max_range)}</span>`);
            }
            const tagsHtml = tags.length ? `<div class="hm-hotspot-tags">${tags.join("")}</div>` : "";

            const quoteHtml = h.sample_phrase
                ? `<div class="hm-hotspot-quote">«${esc(h.sample_phrase)}»</div>`
                : "";

            hsHtml += `<div class="vote-hotspot"><button type="button" class="hm-hotspot-card hm-mode-${mode} ${active}" data-hotspot-idx="${idx}" title="Приблизить к точке (${h.x}, ${h.y})">
                <div class="hm-hotspot-head">
                    <span class="hm-hotspot-title"><span class="hm-hotspot-rank">#${h.rank || idx + 1}</span><span class="hm-hotspot-area">${esc(areaLabel)}</span></span>
                    <span class="hm-hotspot-stat"><strong class="hm-hotspot-share">${fmtPct(h.share_pct)}</strong><span class="hm-hotspot-count">${fmtNum(h.zone_count)}</span></span>
                </div>
                <div class="hm-hotspot-bar" aria-hidden="true"><span style="width:${barPct}%"></span></div>
                ${tagsHtml}
                ${quoteHtml}
            </button>${quoteHtml ? voteFor("phrase", h) : ""}</div>`;
        });
        $("#srv-hm-hotspots").html(hsHtml);
    }

    function drawServerHeatmapFrame(view) {
        const canvas = document.getElementById("srv-heatmap-canvas");
        if (!canvas) return;
        const ctx = canvas.getContext("2d");
        const { layer, mode, subFilter, pts, hotspots } = view;
        const activeYear = state.serverData?.year || state.year;
        const tileMap = activeTileMap(layer.map_key, activeYear);
        const proj = activeProjection(tileMap);
        const imgUrl = tileMap ? tileMap.overviewUrl : layer.image_url;
        const nextRevId = tileMap ? tileMap.revId : "";

        if (srvCam.mapKey !== layer.map_key || srvCam.revId !== nextRevId) {
            const atBase = srvCam.mapKey !== layer.map_key || srvCam.viewSize >= srvCam.baseSize - 1;
            srvCam.setMap(layer.map_key, atBase, tileMap);
        }

        const meta = formatTileMapMeta(tileMap);
        if (meta) $("#hm-map-title").attr("title", meta);
        else $("#hm-map-title").removeAttr("title");

        loadNanomap(imgUrl, img => {
            const usedTileMap = tileMap && img.src.includes(tileMap.overviewUrl) ? tileMap : null;
            const usedProj = activeProjection(usedTileMap);
            drawBaseMapLayer(ctx, srvCam, img, usedTileMap, scheduleSrvMapRedraw);

            ctx.fillStyle = usedTileMap && srvCam.viewSize <= 384 ? "rgba(4, 9, 16, 0.14)" : "rgba(4, 9, 16, 0.24)";
            ctx.fillRect(0, 0, 1024, 1024);

            drawTacticalGrid(ctx, srvCam, usedProj);

            if (mode === "safety") {
                const safetyOverlay = getOrBuildSafetyOverlay(img, layer, subFilter, state.heatmapStyle, usedTileMap);
                if (safetyOverlay) {
                    ctx.save();
                    ctx.imageSmoothingEnabled = state.heatmapStyle === "heat";
                    ctx.drawImage(safetyOverlay.canvas, srvCam.viewX, srvCam.viewY, srvCam.viewSize, srvCam.viewSize, 0, 0, 1024, 1024);
                    ctx.restore();
                }
                drawHoverTileHighlight(ctx, srvCam, usedProj);
                if (state.heatmapShowPins) {
                    drawHotspotPins(ctx, srvCam, hotspots, "safety", state.heatmapActiveHotspot, 1, usedProj);
                }
                srvCam.syncUI();
                return;
            }

            if (pts.length === 0) {
                ctx.fillStyle = "rgba(255,255,255,0.82)";
                ctx.font = "bold 28px sans-serif";
                ctx.textAlign = "center";
                ctx.fillText("Нет данных для этого слоя", 512, 512);
                srvCam.syncUI();
                return;
            }

            const overlay = getOrBuildHeatmapOverlay(pts, mode, state.heatmapStyle, !!usedTileMap);
            if (overlay) {
                ctx.save();
                ctx.imageSmoothingEnabled = state.heatmapStyle === "heat";
                ctx.drawImage(overlay.canvas, srvCam.viewX, srvCam.viewY, srvCam.viewSize, srvCam.viewSize, 0, 0, 1024, 1024);
                ctx.restore();
            }

            drawHoverTileHighlight(ctx, srvCam, usedProj);
            if (state.heatmapShowPins) {
                drawHotspotPins(ctx, srvCam, hotspots, mode, state.heatmapActiveHotspot, 1, usedProj);
            }
            srvCam.syncUI();
        }, layer.image_url);
    }

    function renderServerHeatmap(hm) {
        $("#srv-map-year").text(state.serverData?.year || state.year);
        const maps = hm.maps || [];
        syncHeatmapPills(
            $("#hm-map-pills"),
            maps.map(m => ({ key: m.map_key, label: m.title })),
            state.heatmapMapKey,
            "hm-map-pill",
            "map-key"
        );

        const layer = getActiveHeatmapLayer(hm);
        $("#hm-map-title").text(`${layer.title} (Z=2)`);
        $("#hm-deaths-cnt").text(fmtNum(layer.total_deaths));
        $("#hm-exp-cnt").text(fmtNum(layer.total_explodes));
        $("#hm-emp-cnt").text(fmtNum(layer.total_emps));

        const view = getServerHeatmapViewData(hm);
        if (state.heatmapMode === "safety") {
            const topSafe = (view.hotspots || [])[0];
            if (topSafe) {
                const pct = view.subFilter === "deaths"
                    ? topSafe.death_free_pct
                    : (view.subFilter === "hazards"
                        ? (topSafe.hazard_free_pct ?? Math.min(topSafe.explosion_free_pct, topSafe.emp_free_pct))
                        : topSafe.survival_pct);
                $("#hm-deadliest-info")
                    .text(`Гавань #1: ${topSafe.area_name || `(${topSafe.x}, ${topSafe.y})`} · ${fmtPct(pct)}`)
                    .attr("title", `Координаты: (${topSafe.x}, ${topSafe.y})`);
            } else {
                $("#hm-deadliest-info").text("").removeAttr("title");
            }
        } else if (view.pts && view.pts.length > 0 && view.pts[0].count > 0) {
            const dt = view.pts[0];
            const areaName = resolveNearestAreaName(layer, dt.x, dt.y, view.hotspots);
            const roleNote = (view.mode === "deaths" && dt.top_role) ? ` · ${translateBanJob(dt.top_role)}` : "";
            $("#hm-deadliest-info")
                .text(`Пик: ${areaName || `(${dt.x}, ${dt.y})`} · ${fmtNum(dt.count)} ${view.unit}${roleNote}`)
                .attr("title", `Координаты пикового тайла: (${dt.x}, ${dt.y})`);
        } else {
            $("#hm-deadliest-info").text("").removeAttr("title");
        }

        renderServerHeatmapControls(view);
        drawServerHeatmapFrame(view);
    }

    function renderServerSurvivalBriefing(d) {
        const hm = d?.heatmap;
        if (!hm) {
            $("#srv-survival-briefing").addClass("d-none");
            $("#btn-jump-safety-layer").addClass("d-none");
            $("#srv-survival-map-label").text("по отсекам и профессиям");
            return;
        }
        const layer = getActiveHeatmapLayer(hm);
        const safety = layer?.safety || {};
        const timeline = hm.shift_timeline || {};
        const hasSafeRooms = (safety.safest_rooms || []).length > 0;
        const hasSafeZones = (safety.safe_zones || []).length > 0;
        const hasZones = hasSafeRooms || hasSafeZones;
        const hasTimeline = !!timeline.available;

        $("#btn-jump-safety-layer").toggleClass("d-none", !hasSafeZones);
        $("#srv-survival-map-label").text(layer?.title || "по отсекам и профессиям");

        if (!hasZones && !hasTimeline) {
            $("#srv-survival-briefing").addClass("d-none");
            return;
        }
        $("#srv-survival-briefing").removeClass("d-none");
        $("#srv-safety-rooms-col").toggleClass("d-none", !hasZones);
        $("#srv-safety-timeline-col").toggleClass("d-none", !hasTimeline);
        $("#srv-survival-briefing-grid").attr(
            "class",
            hasZones && hasTimeline ? "sheet-grid sheet-grid-2" : "sheet-grid"
        );

        const formatSafeMeta = (deaths, explosions, emps, incidentRounds) => {
            if (incidentRounds === 0 || (deaths === 0 && explosions === 0 && emps === 0)) {
                return "без ЧП за год";
            }
            const parts = [];
            if (deaths > 0) parts.push(`смертей: ${fmtNum(deaths)}`);
            if (explosions > 0) parts.push(`взрывов рядом: ${fmtNum(explosions)}`);
            if (emps > 0) parts.push(`ЭМИ: ${fmtNum(emps)}`);
            return parts.join(" · ");
        };

        // 1. Safest Compartments List (top 5)
        if (hasSafeRooms) {
            $("#srv-safety-rooms-sub").text("Жилые отсеки без техов и коридоров · клик — на радар");
            const rooms = (safety.safest_rooms || []).slice(0, 5);
            $("#srv-safety-rooms").html(rooms.map((rm, idx) => {
                const meta = formatSafeMeta(rm.total_deaths || 0, rm.nearby_explosions || 0, rm.nearby_emps || 0, rm.incident_rounds);
                return `<button type="button" class="safety-room-btn safety-locate-btn" data-x="${rm.x}" data-y="${rm.y}" data-subfilter="all" title="Показать отсек на радаре">
                    <div class="min-w-0">
                        <div class="safety-room-name text-truncate">${idx + 1}. ${esc(rm.name)}</div>
                        <div class="safety-room-meta">${meta}</div>
                    </div>
                    <span class="safety-pct-badge">${fmtPct(rm.survival_pct)}</span>
                </button>`;
            }).join(""));
        } else if (hasSafeZones) {
            $("#srv-safety-rooms-sub").text("Тихие зоны корпуса · клик — на радар");
            $("#srv-safety-rooms").html(safety.safe_zones.slice(0, 5).map((z, idx) => {
                const meta = formatSafeMeta(z.deaths || 0, z.explosions || 0, z.emps || 0, z.incident_rounds);
                return `<button type="button" class="safety-room-btn safety-locate-btn" data-x="${z.x}" data-y="${z.y}" data-subfilter="all" title="Показать зону на радаре">
                    <div class="min-w-0">
                        <div class="safety-room-name text-truncate">${idx + 1}. ${esc(z.area_name)}</div>
                        <div class="safety-room-meta">${meta}</div>
                    </div>
                    <span class="safety-pct-badge">${fmtPct(z.survival_pct)}</span>
                </button>`;
            }).join(""));
        } else {
            $("#srv-safety-rooms").empty();
        }

        // 2. Shift Danger Timeline
        if (hasTimeline) {
            $("#srv-safety-timeline-kpis").html(`
                <div class="col-4">
                    <div class="wrapped-inset">
                        <div class="inset-kpi-val is-stamp">~${timeline.avg_first_blood_min || 0}м</div>
                        <div class="inset-kpi-label">Первая кровь</div>
                    </div>
                </div>
                <div class="col-4">
                    <div class="wrapped-inset">
                        <div class="inset-kpi-val">~${timeline.avg_first_explosion_min || 0}м</div>
                        <div class="inset-kpi-label">Первый взрыв</div>
                    </div>
                </div>
                <div class="col-4">
                    <div class="wrapped-inset">
                        <div class="inset-kpi-val is-green">${fmtPct(timeline.quiet_opening_pct)}</div>
                        <div class="inset-kpi-label">Тихие 0–15м</div>
                    </div>
                </div>
            `);
            const buckets = timeline.buckets || [];
            const maxVal = Math.max(...buckets.map(b => b.deaths || 0), 1);
            const peakLbl = (timeline.peak_window_label || "").replace(" мин.", "");
            $("#srv-safety-timeline-sub").html(
                timeline.peak_window_label
                    ? `Пик смертей: <b>${esc(timeline.peak_window_label)}</b> (${fmtPct(timeline.peak_window_share_pct)} всех смертей)`
                    : "Распределение смертей по минутам смены:"
            );
            $("#srv-safety-timeline-bars").html(buckets.map(b => {
                const pct = (b.deaths || 0) === 0 ? 0 : Math.max(3, Math.round(((b.deaths || 0) * 100) / maxVal));
                const isPeak = peakLbl && b.label === peakLbl ? "is-peak" : "";
                return `<div class="safety-tl-row ${isPeak}" title="${esc(b.label)} мин.: ${fmtNum(b.deaths)} смертей, ${fmtNum(b.explosions)} взрывов, ${fmtNum(b.emps)} ЭМИ">
                    <span class="safety-tl-label">${esc(b.label)}м</span>
                    <div class="safety-tl-track"><div class="safety-tl-fill" style="width:${pct}%"></div></div>
                    <span class="safety-tl-val">${fmtNum(b.deaths)}</span>
                </div>`;
            }).join(""));
        } else {
            $("#srv-safety-timeline-kpis").empty();
            $("#srv-safety-timeline-bars").html('<div class="sheet-note">Временные метки смертей отсутствуют</div>');
        }
    }

    function bindHeatmapCanvasInteraction(canvasSel, wrapSel, tipSel, cam, getContextFn) {
        const canvas = document.querySelector(canvasSel);
        const wrap = $(wrapSel);
        const tip = $(tipSel);
        if (!canvas || !tip.length) return;

        let activePtrId = null;
        let lastX = 0;
        let lastY = 0;
        let totalDragPx = 0;

        function updateTooltip(e) {
            const rect = canvas.getBoundingClientRect();
            if (rect.width <= 0 || rect.height <= 0) return;
            const normX = (e.clientX - rect.left) / rect.width;
            const normY = (e.clientY - rect.top) / rect.height;
            const mx = cam.viewX + normX * cam.viewSize;
            const my = cam.viewY + normY * cam.viewSize;
            const ctxInfo = getContextFn();
            const proj = activeProjection(ctxInfo.tileMap);
            const tileX = proj.toTileX(mx);
            const tileY = proj.toTileY(my);

            const prevTile = cam.hoverTile;
            if (!prevTile || prevTile.x !== tileX || prevTile.y !== tileY) {
                cam.hoverTile = { x: tileX, y: tileY };
                if (ctxInfo.redraw) ctxInfo.redraw();
            }

            const lines = [];
            if (ctxInfo.mode === "safety" && ctxInfo.layer) {
                const layer = ctxInfo.layer;
                const hull = stationHullMaskCache[ctxInfo.hullKey || layer.map_key];
                const inStation = !hull || hull[(tileX << 8) | tileY] === 1;
                if (!inStation) {
                    lines.push(`(${tileX}, ${tileY}) — <span class="hm-muted">открытый космос</span>`);
                    lines.push(`<span class="text-warning">Без скафандра тут не выжить</span>`);
                } else {
                    const countInRadius = (arr, r) => {
                        let sum = 0;
                        const rSq = r * r;
                        for (const p of (arr || [])) {
                            const dx = p.x - tileX, dy = p.y - tileY;
                            if (dx * dx + dy * dy <= rSq) sum += p.count;
                        }
                        return sum;
                    };
                    const dNear = countInRadius(layer.death_points, 5);
                    const eNear = countInRadius(layer.explosion_points, 6);
                    const mNear = countInRadius(layer.emp_points, 5);
                    const totRounds = layer.safety?.total_rounds || 0;
                    const sf = state.heatmapSubFilter;
                    const estInc = sf === "deaths" ? dNear : (sf === "hazards" ? eNear + mNear : dNear + eNear + mNear);
                    let estCalm = totRounds > 0
                        ? (estInc === 0 ? 100.0 : Math.min(99.9, Math.max(0, Math.round(Math.exp(-estInc / totRounds) * 1000) / 10)))
                        : 0;
                    let isExactZone = false;

                    // Prefer exact SafeZone metric if cursor is within R=5 of a computed safe zone
                    const activeZones = sf === "deaths"
                        ? (layer.safety?.death_safe_zones || layer.safety?.safe_zones || [])
                        : (sf === "hazards" ? (layer.safety?.hazard_safe_zones || layer.safety?.safe_zones || []) : (layer.safety?.safe_zones || []));
                    let bestZoneD2 = 26;
                    for (const z of activeZones) {
                        const dx = z.x - tileX, dy = z.y - tileY;
                        const d2 = dx * dx + dy * dy;
                        if (d2 < bestZoneD2) {
                            bestZoneD2 = d2;
                            estCalm = sf === "deaths"
                                ? z.death_free_pct
                                : (sf === "hazards" ? (z.hazard_free_pct ?? Math.min(z.explosion_free_pct, z.emp_free_pct)) : z.survival_pct);
                            isExactZone = true;
                        }
                    }

                    // Nearest known zone/room label within 9 tiles
                    const roomLabel = resolveNearestAreaName(layer, tileX, tileY, activeZones);

                    lines.push(roomLabel
                        ? `<b>${esc(roomLabel)}</b> <span class="hm-muted">(${tileX}, ${tileY})</span>`
                        : `(${tileX}, ${tileY})`);
                    if (totRounds > 0) {
                        const pctCls = estCalm >= 95 ? "text-success" : (estCalm >= 80 ? "text-warning" : "text-danger");
                        const lbl = isExactZone ? "Тихих смен в зоне" : "Оценка тихой смены";
                        lines.push(`${lbl}: <b class="${pctCls}">${fmtPct(estCalm)}</b>`);
                    }
                    lines.push(`В радиусе R=5: смертей <b>${fmtNum(dNear)}</b> · взрывов <b>${fmtNum(eNear)}</b> · ЭМИ <b>${fmtNum(mNear)}</b>`);
                }
            } else {
                const pts = ctxInfo.pts || [];
                let exactPt = null;
                let nearSum = 0;
                let bestPt = null;
                let bestDist = 999;
                for (const p of pts) {
                    if (p.x === tileX && p.y === tileY) {
                        exactPt = p;
                    }
                    const dx = Math.abs(p.x - tileX);
                    const dy = Math.abs(p.y - tileY);
                    if (dx <= 2 && dy <= 2) {
                        nearSum += p.count;
                        const d2 = dx + dy;
                        if (d2 < bestDist || (d2 === bestDist && (!bestPt || p.count > bestPt.count))) {
                            bestDist = d2;
                            bestPt = p;
                        }
                    }
                }

                const targetPt = exactPt || bestPt;
                const roomLabel = ctxInfo.layer
                    ? resolveNearestAreaName(ctxInfo.layer, targetPt ? targetPt.x : tileX, targetPt ? targetPt.y : tileY, null)
                    : "";
                if (targetPt) {
                    const header = exactPt
                        ? (roomLabel
                            ? `<b>${esc(roomLabel)}</b> · <b>${fmtNum(targetPt.count)}</b> ${ctxInfo.unit} <span class="hm-muted">(${targetPt.x}, ${targetPt.y})</span>`
                            : `Тайл (${targetPt.x}, ${targetPt.y}): <b>${fmtNum(targetPt.count)}</b> ${ctxInfo.unit}`)
                        : (roomLabel
                            ? `<b>${esc(roomLabel)}</b> · <b>${fmtNum(targetPt.count)}</b> ${ctxInfo.unit} <span class="hm-muted">рядом (${targetPt.x}, ${targetPt.y})</span>`
                            : `Рядом с (${tileX}, ${tileY}) → (${targetPt.x}, ${targetPt.y}): <b>${fmtNum(targetPt.count)}</b> ${ctxInfo.unit}`);
                    lines.push(header);
                    if (nearSum > targetPt.count) {
                        lines.push(`В зоне 5×5 рядом: <b>${fmtNum(nearSum)}</b>`);
                    }
                    if (targetPt.top_role) {
                        lines.push(`Роль: <span class="text-info">${esc(translateBanJob(targetPt.top_role))}</span>`);
                    }
                    if (targetPt.max_range > 0) {
                        lines.push(`Макс. радиус: <b>${targetPt.max_range}</b> тайл.`);
                    }
                    if (targetPt.last_killer) {
                        lines.push(`Убийца: <span class="text-danger">${esc(targetPt.last_killer)}</span>`);
                    }
                    if (targetPt.last_phrase) {
                        lines.push(`<span class="fst-italic hm-muted">«${esc(targetPt.last_phrase)}»</span>`);
                    }
                } else {
                    lines.push(roomLabel
                        ? `<b>${esc(roomLabel)}</b> <span class="hm-muted">(${tileX}, ${tileY})</span> — пусто`
                        : `Тайл (${tileX}, ${tileY}) — пусто`);
                }
            }

            const relLeft = e.clientX - rect.left;
            const relTop = e.clientY - rect.top;
            const flipX = relLeft > rect.width * 0.62 ? "-105%" : "12px";
            const flipY = relTop < 92 ? "16px" : "-105%";
            tip.html(lines.join("<br>"))
                .css({
                    left: `${relLeft}px`,
                    top: `${relTop}px`,
                    transform: `translate(${flipX}, ${flipY})`,
                })
                .removeClass("d-none");
        }

        canvas.addEventListener("wheel", function (e) {
            e.preventDefault();
            const rect = canvas.getBoundingClientRect();
            if (rect.width <= 0 || rect.height <= 0) return;
            const normX = Math.max(0, Math.min(1, (e.clientX - rect.left) / rect.width));
            const normY = Math.max(0, Math.min(1, (e.clientY - rect.top) / rect.height));
            const factor = e.deltaY < 0 ? 0.8 : 1.25;
            cam.zoomAt(normX, normY, factor);
            const ctxInfo = getContextFn();
            if (ctxInfo.redraw) ctxInfo.redraw();
        }, { passive: false });

        canvas.addEventListener("pointerdown", function (e) {
            if (e.button !== 0) return;
            activePtrId = e.pointerId;
            lastX = e.clientX;
            lastY = e.clientY;
            totalDragPx = 0;
            cam.dragging = true;
            wrap.addClass("is-panning");
            try { canvas.setPointerCapture(e.pointerId); } catch (_) {}
        });

        canvas.addEventListener("pointermove", function (e) {
            if (cam.dragging && e.pointerId === activePtrId) {
                const rect = canvas.getBoundingClientRect();
                const dx = e.clientX - lastX;
                const dy = e.clientY - lastY;
                lastX = e.clientX;
                lastY = e.clientY;
                totalDragPx += Math.abs(dx) + Math.abs(dy);
                if (totalDragPx > 3 && rect.width > 0 && rect.height > 0) {
                    tip.addClass("d-none");
                    cam.panBy(dx / rect.width, dy / rect.height);
                    const ctxInfo = getContextFn();
                    if (ctxInfo.redraw) ctxInfo.redraw();
                }
                return;
            }
            updateTooltip(e);
        });

        function endDrag(e) {
            if (!cam.dragging || e.pointerId !== activePtrId) return;
            cam.dragging = false;
            activePtrId = null;
            wrap.removeClass("is-panning");
            try { canvas.releasePointerCapture(e.pointerId); } catch (_) {}
        }

        canvas.addEventListener("pointerup", endDrag);
        canvas.addEventListener("pointercancel", endDrag);

        canvas.addEventListener("dblclick", function (e) {
            const rect = canvas.getBoundingClientRect();
            if (rect.width <= 0 || rect.height <= 0) return;
            const ctxInfo = getContextFn();
            const resetThresh = ctxInfo.tileMap ? 96 : 220;
            if (cam.viewSize <= resetThresh) {
                cam.setFrameMode("station");
            } else {
                const normX = Math.max(0, Math.min(1, (e.clientX - rect.left) / rect.width));
                const normY = Math.max(0, Math.min(1, (e.clientY - rect.top) / rect.height));
                cam.zoomAt(normX, normY, 0.55);
            }
            if (ctxInfo.redraw) ctxInfo.redraw();
        });

        canvas.addEventListener("mouseleave", function () {
            tip.addClass("d-none");
            if (cam.hoverTile) {
                cam.hoverTile = null;
                const ctxInfo = getContextFn();
                if (ctxInfo.redraw) ctxInfo.redraw();
            }
        });
    }

    // ==================== RENDER PLAYER ====================
    function playerIdentity(d) {
        return d.ckey || d.characters?.[0] || "Сотрудник станции";
    }

    // Re-evaluate every slot on each lookup, including those hidden by the previous player.
    function fitDossierSheets(d, hasHabits, hasTiming, hasMap) {
        const {crew, deaths, targeted, antag, arena} = d;
        const column = (selector, show) => $(selector).closest(".sheet-col").toggleClass("d-none", !show);
        const crtCard = (selector, show) => $(selector).closest(".col-lg-4").toggleClass("d-none", !show);
        column("#plr-rankings-grid", d.rankings?.length);
        column("#plr-benchmarks-list", d.benchmarks?.length);
        column("#chart-plr-monthly", state.charts["chart-plr-monthly"]);
        column("#plr-depts-bars", crew.departments?.length || crew.top_jobs?.length);
        $("#plr-depts-bars").toggleClass("d-none", !crew.departments?.length);
        $("#plr-depts-bars + hr").toggleClass("d-none", !crew.departments?.length || !crew.top_jobs?.length);
        $("#plr-jobs-table").toggleClass("d-none", !crew.top_jobs?.length);
        column("#plr-buddies-table", crew.combat_buddies?.length);
        column("#plr-habits-box", hasHabits);
        column("#plr-targeted-awards-box", targeted.times_targeted || targeted.medals?.length || targeted.achievements?.length);

        const damage = !!state.charts["chart-plr-damage"];
        column("#plr-death-timing", damage || hasTiming || deaths.top_death_rooms?.length);
        $("#plr-damage-title, #plr-damage-title + .chart-box, #plr-main-cause").toggleClass("d-none", !damage);
        $("#plr-death-timing").toggleClass("d-none", !hasTiming).prev("hr").toggleClass("d-none", !damage || !hasTiming);
        const nemesis = !!deaths.top_nemesis?.length;
        const victims = !!(deaths.top_victims?.length || deaths.kills_total);
        column("#plr-nemesis-table", nemesis || victims);
        $("#plr-nemesis-table").toggleClass("d-none", !nemesis).prev().toggleClass("d-none", !nemesis);
        $("#plr-nemesis-table + hr").toggleClass("d-none", !nemesis || !victims);
        $("#plr-victims-table").toggleClass("d-none", !deaths.top_victims?.length).prev().toggleClass("d-none", !victims);
        $("#plr-last-words-panel").toggleClass("d-none", !deaths.last_phrases?.length);
        crtCard("#plr-hm-wrap", hasMap);
        $("#plr-case-syndicate").toggleClass("d-none", !d.has_antag_data && !d.disputed_name);
        crtCard("#plr-antag-roles-table", d.has_antag_data && antag.top_roles?.length);
        crtCard("#plr-antag-gear-box", d.has_antag_data && (antag.top_uplink_items?.length || antag.top_ling_powers?.length || antag.top_wizard_spells?.length));
        crtCard("#plr-arena-nemesis", arena?.top_nemesis?.length);
        crtCard("#plr-arena-victims", arena?.top_victims?.length);

        $("#player-dashboard .sheet-grid").each(function () {
            const visible = $(this).children(".sheet-col:not(.d-none)");
            $(this).toggleClass("d-none", !visible.length)
                .toggleClass("single-column", visible.length === 1)
                .toggleClass("two-columns", visible.length === 2 && this.classList.contains("sheet-grid-3"));
            $(this).children().removeClass("first-column");
            visible.first().addClass("first-column");
        });
        $("#plr-case-service .archive-sheet").has(".sheet-grid").each(function () {
            $(this).toggleClass("d-none", !this.querySelector(".sheet-grid:not(.d-none)"));
        });
        $("#plr-case-service").toggleClass("d-none", !$("#plr-case-service .archive-sheet:not(.d-none)").length);
        const medical = $("#plr-case-medbay .sheet-grid:not(.d-none)").length > 0;
        $("#plr-case-medbay .col-lg-8").toggleClass("d-none", !medical).toggleClass("flex-grow-1", !hasMap);
        $("#plr-case-medbay > .row").toggleClass("d-none", !medical && !hasMap);
        $("#plr-case-medbay").toggleClass("d-none", !medical && !hasMap && !deaths.last_phrases?.length);
    }

    function resetPlayerAnnouncesState() {
        const pa = state.playerAnnounces;
        pa.reqSeq++;
        pa.expanded = false;
        pa.kind = "all";
        pa.items = [];
        pa.offset = 0;
        pa.total = 0;
        pa.announcesCount = 0;
        pa.faxesCount = 0;
        pa.hasMore = false;
        pa.loading = false;
        pa.error = "";
    }

    function renderAnnounceCard(s, { showAuthor = false, stationLabel = "Указ" } = {}) {
        const hasFull = Boolean(s.full_text && s.full_text !== s.text);
        let typeTag = "";
        if (s.extra_info === "fax-station") {
            typeTag = `<span class="announces-type-tag is-fax">Факс</span>`;
        } else if (s.extra_info === "fax-centcomm") {
            typeTag = `<span class="announces-type-tag is-centcomm">Ответ ЦК</span>`;
        } else if (s.extra_info === "station") {
            typeTag = `<span class="announces-type-tag">${esc(stationLabel)}</span>`;
        }
        const metaParts = [esc(s.role || "Сообщение")];
        if (showAuthor && s.author) metaParts.push(esc(s.author));
        const rndLink = roundDateLink(s.round_id, s.date);
        if (rndLink) metaParts.push(rndLink);
        return `<div class="col-md-6"><div class="quote-card h-100 mb-0">
            <div class="quote-card-meta mb-1">${voteFor("announcement", s)}${typeTag}${metaParts.join(" · ")}</div>
            <div class="quote-card-reason announce-preview">«${esc(s.text)}»</div>
            ${hasFull ? `<div class="quote-card-reason announce-full d-none" style="white-space: pre-wrap; word-break: break-word;">«${esc(s.full_text)}»</div>
            <button type="button" class="btn btn-link btn-sm p-0 mt-1 wrapped-link announce-toggle-btn">Показать полностью</button>` : ""}
        </div></div>`;
    }

    function renderPlayerAnnouncesPreview(d) {
        const samples = d?.crew?.announce_samples || [];
        const totalComms = (d?.crew?.announces_count || 0) + (d?.crew?.faxes_count || 0);
        const $wrapper = $("#plr-announces-wrapper");
        const $box = $("#plr-announces-box");
        const $controls = $("#plr-announces-controls");
        const $footer = $("#plr-announces-footer");
        const $meta = $("#plr-announces-meta");
        const $btn = $("#btn-plr-announces-expand");

        $controls.addClass("d-none").empty();
        $footer.addClass("d-none").empty();

        if (!samples.length) {
            $wrapper.addClass("d-none");
            $box.empty();
            $btn.addClass("d-none").attr("aria-expanded", "false");
            return;
        }

        const showAuthor = (d?.characters || []).length > 1;
        $wrapper.removeClass("d-none");
        $meta.text("избранные сообщения");
        $box.html(samples.slice(0, 2).map(s => renderAnnounceCard(s, { showAuthor, showDate: false })).join(""));

        const canExpand = totalComms > Math.min(samples.length, 2) || samples.length > 2;
        if (canExpand) {
            const countLabel = fmtNum(Math.max(totalComms, samples.length));
            $btn.removeClass("d-none")
                .attr("aria-expanded", "false")
                .text(`Раскрыть все (${countLabel})`);
        } else {
            $btn.addClass("d-none").attr("aria-expanded", "false").text("");
        }
    }

    function renderPlayerAnnouncesControls() {
        const pa = state.playerAnnounces;
        const $controls = $("#plr-announces-controls");
        const hasBoth = pa.faxesCount > 0 && pa.announcesCount > 0;
        if (!hasBoth && pa.kind === "all") {
            $controls.addClass("d-none").empty();
            return;
        }
        const allCount = pa.announcesCount + pa.faxesCount;
        const tabs = [
            { kind: "all", label: `Все (${fmtNum(allCount)})` },
            { kind: "fax", label: `Факсы (${fmtNum(pa.faxesCount)})` },
            { kind: "station", label: `Указы (${fmtNum(pa.announcesCount)})` },
        ];
        $controls.html(tabs.map(t =>
            `<button type="button" class="announces-filter-btn${pa.kind === t.kind ? " active" : ""}" data-kind="${t.kind}" aria-pressed="${pa.kind === t.kind}">${t.label}</button>`
        ).join("")).removeClass("d-none");
    }

    function renderPlayerAnnouncesFooter() {
        const pa = state.playerAnnounces;
        const $footer = $("#plr-announces-footer");
        if (pa.loading) {
            $footer.html(`<span class="announces-footer-note">Загрузка сообщений…</span>`).removeClass("d-none");
            return;
        }
        if (pa.error) {
            $footer.html(
                `<span class="announces-footer-note text-danger">${esc(pa.error)}</span>` +
                `<button type="button" class="btn btn-sm btn-dossier-outline" id="btn-plr-announces-more">Повторить</button>`
            ).removeClass("d-none");
            return;
        }
        if (pa.hasMore) {
            const remaining = Math.max(0, pa.total - pa.items.length);
            const label = remaining > 0
                ? `Показать ещё (осталось ${fmtNum(remaining)})`
                : "Показать ещё";
            $footer.html(`<button type="button" class="btn btn-sm btn-dossier-outline" id="btn-plr-announces-more">${label}</button>`).removeClass("d-none");
            return;
        }
        $footer.addClass("d-none").empty();
    }

    async function loadPlayerAnnounces({ kind = "all", append = false } = {}) {
        const d = state.playerData;
        if (!d) return;
        const year = state.year;
        const pa = state.playerAnnounces;
        const seq = ++pa.reqSeq;
        const offset = append ? pa.offset : 0;
        const limit = 50;

        pa.expanded = true;
        pa.kind = kind;
        pa.loading = true;
        pa.error = "";
        if (!append) {
            pa.items = [];
            pa.offset = 0;
            pa.hasMore = false;
            $("#plr-announces-box").empty();
        }

        $("#btn-plr-announces-expand")
            .removeClass("d-none")
            .attr("aria-expanded", "true")
            .text("Свернуть");
        $("#plr-announces-meta").text("загрузка…");
        renderPlayerAnnouncesControls();
        renderPlayerAnnouncesFooter();

        try {
            const res = await postJSON("/api/wrapped/player/announces", {
                year,
                ckey: d.ckey || "",
                chars: (d.ckey && isDefaultCkeySelection()) ? [] : (Array.isArray(d.characters) ? d.characters : []),
                kind,
                offset,
                limit,
            });
            if (seq !== pa.reqSeq || state.playerData !== d || state.year !== year || !pa.expanded) return;

            const newItems = Array.isArray(res.items) ? res.items : [];
            await preloadCardVotes(newItems.map(s => ({ kind: "announcement", id: s?.source_id })));
            if (seq !== pa.reqSeq || state.playerData !== d || state.year !== year || !pa.expanded) return;
            pa.items = append ? pa.items.concat(newItems) : newItems;
            pa.offset = offset + newItems.length;
            pa.total = Number(res.total || 0);
            pa.announcesCount = Number(res.announces_count || 0);
            pa.faxesCount = Number(res.faxes_count || 0);
            pa.hasMore = Boolean(res.has_more);
            pa.loading = false;
            pa.error = "";

            const showAuthor = (d.characters || []).length > 1;
            const html = newItems.map(s => renderAnnounceCard(s, { showAuthor, showDate: true })).join("");
            const $box = $("#plr-announces-box");
            if (append) {
                $box.append(html);
            } else if (newItems.length > 0) {
                $box.html(html);
            } else {
                $box.html(`<div class="col-12"><div class="sheet-note">Сообщений выбранного типа не найдено.</div></div>`);
            }

            $("#plr-announces-meta").text(`показано ${fmtNum(pa.items.length)} из ${fmtNum(pa.total)}`);
            renderPlayerAnnouncesControls();
            renderPlayerAnnouncesFooter();
        } catch (xhr) {
            if (seq !== pa.reqSeq || state.playerData !== d || state.year !== year || !pa.expanded) return;
            pa.loading = false;
            pa.error = xhr?.responseJSON?.error || "Не удалось загрузить сообщения.";
            $("#plr-announces-meta").text("ошибка загрузки");
            renderPlayerAnnouncesFooter();
        }
    }

    let bioOverflowRafId = 0;

    function syncBioFlavorOverflow() {
        const $box = $("#plr-bio-box");
        if (!$box.length || $box.hasClass("d-none")) return;
        const $quote = $box.find(".bio-quote");
        const $btn = $box.find(".bio-toggle-btn");
        if (!$quote.length || !$btn.length) return;
        const el = $quote[0];
        if (!el || el.offsetParent === null) return;

        const wasExpanded = $quote.hasClass("is-collapsible") && !$quote.hasClass("is-collapsed");
        $quote.addClass("is-collapsed");
        const overflows = el.scrollHeight - el.clientHeight > 1;
        if (!overflows) {
            $quote.removeClass("is-collapsible is-collapsed").removeAttr("title");
            $btn.addClass("d-none").attr("aria-expanded", "false").text("Показать полностью");
            return;
        }
        $quote.addClass("is-collapsible")
            .toggleClass("is-collapsed", !wasExpanded)
            .attr("title", wasExpanded ? "Нажмите, чтобы свернуть" : "Нажмите, чтобы развернуть");
        $btn.removeClass("d-none")
            .attr("aria-expanded", String(wasExpanded))
            .text(wasExpanded ? "Свернуть" : "Показать полностью");
    }

    function scheduleBioFlavorOverflowSync() {
        if (bioOverflowRafId) return;
        bioOverflowRafId = window.requestAnimationFrame(() => {
            bioOverflowRafId = 0;
            syncBioFlavorOverflow();
        });
    }

    function renderPlayerDashboard(d) {
        const arch = d.archetype;
        showPersonnelPortrait(portrait, d.ckey || d.characters?.[0], d, document.getElementById("wrapped-poster-canvas"));
        const characters = d.characters || [];
        $("#plr-identity-line").text(playerIdentity(d));
        const names = d.ckey ? characters : characters.slice(1);
        $("#plr-character-names").text(names.slice(0, 4).join(" · ") + (names.length > 4 ? "…" : ""))
            .toggleClass("d-none", names.length === 0);
        $("#plr-archetype-title").text(arch.title);
        $("#plr-archetype-sub").text(fmtRuDecimals(arch.subtitle));
        $("#plr-archetype-desc").text(arch.description);
        $("#plr-edition").text(d.year);

        $("#plr-percentiles-row").html((d.percentiles || []).map(p => {
            const cls = p.rank === 1 ? "percentile-pill pill-rank-1" : "percentile-pill";
            return `<span class="${cls}"><i class="fa-solid ${esc(p.icon)}"></i> ${esc(p.label)}</span>`;
        }).join(""));

        renderPlayerRankingsAndBenchmarks(d);

        const mmrLabel = state.year < state.newestYear ? "Текущий MMR" : "MMR";
        $("#plr-badges-box").text(d.mmr ? `${mmrLabel} ${d.mmr}` : "");

        // Character Bio Card
        const bio = d.crew.favorite_bio;
        const flavor = bio?.flavor_preview || "";
        if (bio && bio.name && (flavor || bio.species || bio.age > 0)) {
            const attrs = [];
            if (bio.species) attrs.push(bio.species);
            if (bio.gender) attrs.push(bio.gender);
            if (bio.age > 0) attrs.push(`${bio.age} лет`);
            $("#plr-bio-box").html(`
                ${flavor ? voteFor("flavor", bio) : ""}
                <div class="d-flex flex-wrap align-items-baseline gap-2 gap-md-3">
                    <span class="bio-hand-name">${esc(bio.name)}</span>
                    <span class="bio-attrs">${esc(attrs.join(" · ") || "сотрудник")}</span>
                </div>
                ${flavor ? `<div class="bio-quote is-collapsed">«${esc(flavor)}»</div>` : ""}
                ${flavor ? `<button type="button" class="btn btn-link btn-sm p-0 mt-1 wrapped-link bio-toggle-btn d-none" aria-expanded="false">Показать полностью</button>` : ""}
            `).removeClass("d-none");
            window.TauTape?.next(document.getElementById("plr-bio-box"));
            syncBioFlavorOverflow();
        } else {
            $("#plr-bio-box").addClass("d-none");
        }

        renderPlayerNumbers(d);
        window.TauTape?.applyBatch(document.querySelectorAll("#player-dashboard .kpi-slip"));

        // Monthly chart
        const plrMonthlyLabels = d.crew.monthly.map(m => MONTHS_RU[m.month - 1]);
        const plrMonthlyDatasets = [
            { label: "Смены за экипаж", data: d.crew.monthly.map(m => m.crew_shifts), backgroundColor: ARCHIVAL_INK.blue },
        ];
        if (!d.disputed_name && d.crew.monthly.some(m => m.antag_rounds > 0)) {
            plrMonthlyDatasets.push({ label: "Роли антагониста", data: d.crew.monthly.map(m => m.antag_rounds), backgroundColor: ARCHIVAL_INK.amber });
        }
        plrMonthlyDatasets.push({ label: "Смерти", data: d.crew.monthly.map(m => m.deaths), type: "line", borderColor: ARCHIVAL_INK.stamp });
        $("#chart-plr-monthly").attr(
            "aria-label",
            d.crew.monthly.map((m, i) => `${plrMonthlyLabels[i]}: смен ${m.crew_shifts}${d.disputed_name ? "" : `, ролей ${m.antag_rounds}`}, смертей ${m.deaths}`).join(", ")
        );
        makeChart("chart-plr-monthly", {
            type: "bar",
            data: {
                labels: plrMonthlyLabels,
                datasets: plrMonthlyDatasets,
            },
            options: paperSingleChartOptions({ showLegend: true, integer: true }),
        });

        // Departments & Jobs
        renderProgressList("#plr-depts-bars", d.crew.departments || [], "");
        renderSimpleRankTable("#plr-jobs-table", ["Должность", "Смен"], d.crew.top_jobs || []);

        // Combat Buddies
        renderSimpleRankTable("#plr-buddies-table", ["Коллега", "Совм. смен"], d.crew.combat_buddies || [], "char");

        // Habits & Leave Profile + Announces
        const lp = d.crew.leave_profile;
        const showSpeciesInHabits = !(bio && bio.name && bio.species);
        const habitRows = [];
        if (d.crew.favorite_daytime) habitRows.push(dottedRow("Прайм-тайм", esc(d.crew.favorite_daytime)));
        if (showSpeciesInHabits && d.crew.favorite_species) habitRows.push(dottedRow("Основная раса", esc(d.crew.favorite_species)));
        if (d.crew.announces_count || d.crew.faxes_count) {
            habitRows.push(dottedRow("Анонсы / факсы", `${fmtNum(d.crew.announces_count)} / ${fmtNum(d.crew.faxes_count)}`));
        }

        const otherLeaves = Math.max(0, (lp.total_leaves || 0) - ((lp.cryopod || 0) + (lp.ghosted_in_cryo || 0) + (lp.ghosted || 0) + (lp.disconnected || 0)));
        const leaveItems = [
            { label: "До конца смены", count: lp.stayed_until_end || 0, tone: "leave-tone-end", order: 0 },
            { label: "Криокапсула", count: lp.cryopod || 0, tone: "leave-tone-cryo", order: 1 },
            { label: "Гост в крио", count: lp.ghosted_in_cryo || 0, tone: "leave-tone-ghost-cryo", order: 2 },
            { label: "Вышел в госта", count: lp.ghosted || 0, tone: "leave-tone-ghost", order: 3 },
            { label: "Дисконнект", count: lp.disconnected || 0, tone: "leave-tone-dc", order: 4 },
        ];
        if (otherLeaves > 0) {
            leaveItems.push({ label: "Прочий выход", count: otherLeaves, tone: "seg-steel", order: 5 });
        }
        leaveItems.sort((a, b) => (b.count - a.count) || (a.order - b.order));
        const leaveTotal = leaveItems.reduce((acc, it) => acc + it.count, 0);
        const formatLeavePct = (count) => {
            if (count <= 0 || leaveTotal <= 0) return "0%";
            const pct = (count * 100) / leaveTotal;
            return pct < 1 ? "<1%" : `${Math.round(pct)}%`;
        };
        const leaveBarHtml = leaveTotal > 0
            ? `<div class="leave-blocks-bar" role="img" aria-label="Структура завершения смен">${
                leaveItems.filter(it => it.count > 0).map(it => {
                    const pctLabel = formatLeavePct(it.count);
                    return `<div class="leave-block-seg stacked-pencil-seg ${it.tone}" style="flex:${it.count} 1 0%" title="${esc(it.label)}: ${fmtNum(it.count)} (${esc(pctLabel)})"></div>`;
                }).join("")
            }</div>`
            : "";
        const leaveRowsHtml = leaveItems.map(it => {
            const pctPart = leaveTotal > 0 ? ` <span class="sheet-meta">(${esc(formatLeavePct(it.count))})</span>` : "";
            return dottedRow(`<span class="stacked-swatch ${it.tone}"></span>${esc(it.label)}`, `${fmtNum(it.count)}${pctPart}`);
        }).join("");
        const earlyRowHtml = dottedRow(
            `Ранних выходов <span class="sheet-meta">(раньше 30 мин.)</span>`,
            fmtNum(lp.early_leaver_count || 0),
            (lp.early_leaver_count || 0) > 0 ? "is-stamp" : ""
        );

        const extRecords = [];
        if (d.crew.richest_count > 0) {
            extRecords.push(dottedRow(`Богатейший смены (рекорд ${Math.round(d.crew.best_cash)}$)`, `${fmtNum(d.crew.richest_count)} раз`, "is-green"));
        }
        if (d.crew.most_damaged_count > 0) {
            extRecords.push(dottedRow(`Губка для урона`, pluralRu(d.crew.most_damaged_count, "раз", "раза", "раз"), "is-stamp"));
        }

        $("#plr-habits-box").html(`
            <div class="dotted-ledger mb-2">${habitRows.join("")}</div>
            ${leaveTotal ? `<hr class="sheet-divider">
            <div class="sheet-sublabel">Финал смен</div>
            ${leaveBarHtml}
            <div class="dotted-ledger">${leaveRowsHtml}</div>
            <div class="dotted-ledger leave-early-ledger">${earlyRowHtml}</div>` : ""}
            ${extRecords.length ? `<hr class="sheet-divider"><div class="dotted-ledger">${extRecords.join("")}</div>` : ""}
        `);

        resetPlayerAnnouncesState();
        renderPlayerAnnouncesPreview(d);

        // Targeted & Awards
        let taHtml = "";
        if (d.targeted.times_targeted > 0) {
            taHtml += `<div class="sheet-note mb-2">На ваших персонажей выдано <b>${fmtNum(d.targeted.times_targeted)}</b> контрактов:</div>`;
            const objTypes = d.targeted.objective_types || [];
            if (objTypes.length > 0) {
                taHtml += `<div class="dotted-ledger mb-2">${objTypes.map(o => dottedRow(esc(o.name), fmtNum(o.count))).join("")}</div>`;
            }
        } else {
            taHtml += `<div class="sheet-note mb-2">Антагонисты не брали ваших персонажей в цели.</div>`;
        }
        taHtml += `<hr class="sheet-divider"><div class="dotted-ledger mb-2">
            ${dottedRow("Получено медалей", fmtNum((d.targeted.medals || []).length))}
            ${dottedRow("Получено ачивок", fmtNum((d.targeted.achievements || []).length))}
        </div>`;
        for (const m of (d.targeted.medals || []).slice(0, 3)) {
            const rnd = roundDateLink(m.round_id, m.date);
            taHtml += `<div class="quote-card is-medal py-1 px-2">
                <div class="quote-card-title">${voteFor("medal", m)}<span class="rubber-tag is-gold me-1">Медаль</span> <b>${esc(m.title)}</b></div>
                <div class="quote-card-reason">${esc(m.reason)}${rnd ? ` (${rnd})` : ""}</div>
            </div>`;
        }
        for (const a of (d.targeted.achievements || []).slice(0, 3)) {
            const rnd = roundDateLink(a.round_id, a.date);
            taHtml += `<div class="quote-card is-achievement py-1 px-2">
                <div class="quote-card-title">${voteFor("achievement", a)}<span class="rubber-tag is-ink me-1">Ачивка</span> <b>${esc(a.title)}</b></div>
                <div class="quote-card-reason">${esc(a.reason)}${rnd ? ` (${rnd})` : ""}</div>
            </div>`;
        }
        $("#plr-targeted-awards-box").html(taHtml);

        // Damage Breakdown & Timing
        const dmg = d.deaths.damage;
        $("#plr-main-cause").text(`главная причина: ${d.deaths.main_cause}`);
        const dmgLabels = ["Brute", "Fire", "Toxin", "Oxy", "Brain", "Clone"];
        const dmgValues = [dmg.brute, dmg.fire, dmg.toxin, dmg.oxy, dmg.brain, dmg.clone];
        $("#chart-plr-damage").attr(
            "aria-label",
            dmgLabels.map((lbl, i) => `${lbl}: ${fmtNum(dmgValues[i])}`).join(", ")
        );
        makeChart("chart-plr-damage", {
            type: "bar",
            data: {
                labels: dmgLabels,
                datasets: [{
                    label: "Суммарный урон",
                    data: dmgValues,
                    backgroundColor: DAMAGE_INK,
                }]
            },
            options: paperSingleChartOptions({ indexAxis: "y", showLegend: false, integer: true }),
        });

        const timingRows = [];
        if (d.deaths.avg_death_min > 0) {
            timingRows.push(dottedRow("Среднее время смерти", `${d.deaths.avg_death_min}-я мин.`));
        }
        if (d.deaths.fastest_death && d.deaths.fastest_death.round_id > 0) {
            const fd = d.deaths.fastest_death;
            timingRows.push(dottedRow(`Самая быстрая гибель (${roundDateLink(fd.round_id, fd.date)})`, esc(fd.label), "is-stamp"));
        }
        if (d.deaths.self_kills > 0) {
            timingRows.push(dottedRow("Сам себе враг (по логам)", fmtNum(d.deaths.self_kills), "is-stamp"));
        }
        $("#plr-death-timing").html(timingRows.length
            ? `<div class="dotted-ledger">${timingRows.join("")}</div>`
            : '<span class="sheet-note">Смертей по времени не зафиксировано</span>');

        // Personal Favorite Death Rooms (from erro_death.pod)
        const dRooms = d.deaths.top_death_rooms || [];
        if (dRooms.length > 0) {
            $("#plr-death-rooms").html(
                `<div class="sheet-sublabel mt-0">Опасные отсеки</div><div class="dotted-ledger">${
                    dRooms.map(rm => dottedRow(esc(rm.name), fmtNum(rm.count))).join("")
                }</div>`
            ).removeClass("d-none");
        } else {
            $("#plr-death-rooms").addClass("d-none").empty();
        }

        // Nemesis, Victims & Last Phrases
        renderSimpleRankTable("#plr-nemesis-table", ["Убийца", "Раз"], d.deaths.top_nemesis || [], "char");
        $("#plr-kills-sub").text(`Всего фрагов: ${fmtNum(d.deaths.kills_total || 0)}`);
        renderSimpleRankTable("#plr-victims-table", ["Жертва", "Раз"], d.deaths.top_victims || [], "char");
        renderPlayerLastPhrases();

        // Personal Death Map (multi-map)
        const activePlrMap = getActivePlayerDeathMap(d.deaths);
        const hasMap = !!activePlrMap.points?.length;
        if (hasMap) {
            const activePlrHotspots = getPlayerDeathMapHotspots(activePlrMap);
            const plrTileMap = activeTileMap(activePlrMap.map_key, d.year || state.year);
            plrCam.setMap(activePlrMap.map_key, true, plrTileMap);
            $("#plr-deathmap-title").text(activePlrMap.title);
            renderPlayerDeathMapControls(d.deaths, activePlrMap);
            renderPlayerDeathMap(activePlrMap.points, activePlrMap.image_url, activePlrMap.title, activePlrMap.map_key, activePlrHotspots);
        }

        // Personal EORG Deathmatch Arena
        if (d.has_arena_data && d.arena) {
            const ar = d.arena;
            const rankBadge = ar.kills_rank > 0 ? formatRankBadge(ar.kills_rank, ar.kills_peers, ar.kills_top_pct, true, ar.kills_shared_with) : "";
            const arRows = [
                crtKvRow("Фрагов на арене", `${fmtNum(ar.kills)} ${rankBadge}`, " text-warning"),
                crtKvRow(`Смертей${ar.self_kills > 0 ? ` (самоподр.: ${ar.self_kills})` : ""}`, fmtNum(ar.deaths)),
                crtKvRow("Коэффициент K/D", fmtDec(ar.kd_ratio, 2), " text-warning"),
            ];
            $("#plr-arena-summary").html(`<div class="crt-kv-list">${arRows.join("")}</div>`);
            renderSimpleRankTable("#plr-arena-nemesis", ["Соперник (ckey)", "Раз"], ar.top_nemesis || [], "ckey");
            renderSimpleRankTable("#plr-arena-victims", ["Жертва (ckey)", "Раз"], ar.top_victims || [], "ckey");
            $("#plr-arena-section").removeClass("d-none");
        } else {
            $("#plr-arena-section").addClass("d-none");
        }

        // Syndicate Dossier
        if (d.has_antag_data) {
            const a = d.antag;
            const sign = a.year_mmr_delta >= 0 ? "+" : "";
            const winsText = a.scored_rounds > 0 && a.scored_rounds !== a.antag_rounds
                ? `${fmtNum(a.wins)} / ${fmtNum(a.scored_rounds)}`
                : fmtNum(a.wins);
            const synRows = [
                crtKvRow("Раундов", fmtNum(a.antag_rounds)),
                crtKvRow(`Побед (WR ${fmtPct(a.winrate)})`, winsText, " text-warning"),
                crtKvRow("Δ MMR за год", `${sign}${a.year_mmr_delta}`, a.year_mmr_delta >= 0 ? " text-success" : " text-danger"),
                crtKvRow(`Целей (${fmtPct(a.objective_rate)})`, `${a.completed_objectives} / ${a.total_objectives}`),
                crtKvRow("Траты в аплинке", `${fmtNum(a.total_tc_spent)} TC`, " text-danger"),
            ];
            if (a.ling_victims > 0) {
                synRows.push(crtKvRow("Поглощено генокрадом", fmtNum(a.ling_victims), " text-warning"));
            }
            $("#plr-antag-summary").html(`<div class="crt-kv-list">${synRows.join("")}</div>`);
            renderAntagTable("#plr-antag-roles-table", "Роль", a.top_roles || []);

            let gearHtml = "";
            if (a.top_uplink_items && a.top_uplink_items.length > 0) {
                gearHtml += `<div class="sheet-sublabel text-muted mt-0">Аплинк</div><div class="crt-kv-list mb-2">`;
                gearHtml += a.top_uplink_items.map(u => crtKvRow(esc(u.name), `${u.count}× (${fmtPct(u.winrate)})`)).join("");
                gearHtml += `</div>`;
            }
            if (a.top_ling_powers && a.top_ling_powers.length > 0) {
                gearHtml += `<div class="sheet-sublabel text-muted">Гены</div><div class="crt-tag-row mb-2">`;
                gearHtml += a.top_ling_powers.map(u => `<span class="crt-tag">[${esc(u.name)}: ${u.count}]</span>`).join("");
                gearHtml += `</div>`;
            }
            if (a.top_wizard_spells && a.top_wizard_spells.length > 0) {
                gearHtml += `<div class="sheet-sublabel text-muted">Магия</div><div class="crt-tag-row">`;
                gearHtml += a.top_wizard_spells.map(u => `<span class="crt-tag">[${esc(u.name)}: ${u.count}]</span>`).join("");
                gearHtml += `</div>`;
            }
            $("#plr-antag-gear-box").html(gearHtml || '<div class="text-muted">Закупов в этом году не зафиксировано.</div>');
        } else {
            $("#plr-antag-summary").text(d.disputed_name
                ? "За год у имени несколько владельцев. Роли и титры за урон скрыты. Откройте досье по ckey."
                : "За год ролей антагониста нет.");
            $("#plr-antag-roles-table, #plr-antag-gear-box").empty();
        }
        fitDossierSheets(d, habitRows.length || leaveTotal || extRecords.length, timingRows.length, hasMap);
    }

    function formatRankBadge(rank, totalPeers, topPct, isInline, sharedWith) {
        if (!rank || rank <= 0) return "";
        if (isInline && rank > 10 && topPct > 25) return "";

        const medalCls = rank <= 3 ? `rank-${rank}` : "rank-top";
        const tied = sharedWith > 0 ? fmtNum(sharedWith + 1) : "";
        const topPctLabel = fmtPct(topPct);
        const title = `№ ${rank} из ${fmtNum(totalPeers)} · Топ-${topPctLabel}` +
            (tied ? ` · место делят ${tied}` : "");
        if (isInline) {
            const text = rank <= 10 ? `#${rank}` : `Топ-${topPctLabel}`;
            return `<span class="inline-rank-badge rank-medal ${medalCls}" title="${esc(title)}">${esc(text)}${tied ? " · ещё " + fmtNum(sharedWith) : ""}</span>`;
        }
        return `<span class="rank-position" title="${esc(title)}">
            <span class="rank-medal ${medalCls}">№${fmtNum(rank)} <span>из ${fmtNum(totalPeers)}</span></span>
            ${tied ? `<span class="rank-tie">Делят ${tied}</span>` : ""}
        </span>`;
    }

    // Personal milestones are not leaderboard positions. Each drawing is a
    // fixed 48 × 48 ink sketch, with no player strings in the SVG.
    function personalDistinctions(d) {
        const {crew = {}, deaths = {}, targeted = {}, antag = {}} = d;
        const result = [];
        function mark(value, threshold, title, unit, sketch) {
            if (value >= threshold) result.push({title, value, unit, sketch});
        }
        mark(targeted.survived_target, 2, "Сорванный заказ", "чужих целей провалено",
            "M24 3 41 10V22Q41 36 24 45Q7 36 7 22V10ZM15 23l6 6 12-13");
        mark(deaths.top_nemesis?.[0]?.count, 3, "Постоянный клиент", "смертей от одного убийцы",
            "M7 42V17a17 14 0 0 1 34 0v25ZM3 42H45M24 12V30M17 19H31");
        mark(deaths.top_victims?.[0]?.count, 3, "Дежавю в медбее", "фрагов на одной жертве",
            "M7 23a17 17 0 1 1 3 11M3 14l4 10 10-4M24 14V34M14 24H34");
        mark(crew.captain_finishes, 2, "Капитан на мостике", "смен завершено капитаном",
            "M24 4a5 5 0 1 0 .1 0M24 14V43M13 20H35M4 26Q10 43 24 43T44 26M4 34V26L12 29M36 29L44 26V34");
        mark(crew.richest_count, 3, "Счёт в Каргонии", "смен с самым большим счётом",
            "M4 14 24 4 44 14ZM5 40H43M2 45H46M9 18V35M19 18V35M29 18V35M39 18V35");
        mark(crew.most_damaged_count, 3, "Манекен ОТК", "смен с наибольшим уроном",
            "M24 4a15 15 0 1 0 .1 0M24 4V34M9 19H39M17 34 7 44H41L31 34");
        mark(deaths.last_phrases?.length, 10, "Завещание в томах", "реплик в архиве",
            "M5 8Q15 4 24 12Q33 4 43 8V38Q34 34 24 42Q14 34 5 38ZM24 12V42M10 16l8 2M10 23l8 2M30 18l8-2M30 25l8-2");
        mark(deaths.death_maps?.filter(m => m.total_deaths > 0).length, 3, "Гастроли без возврата", "карт с гибелью на Z=2",
            "M4 11l13-6 14 6 13-6v32l-13 6-14-6-13 6ZM17 5V37M31 11V43M20 17l8 9M20 26l8-9");
        mark(crew.announces_count, 5, "Громче сирены", "объявлений",
            "M4 19H15L34 7V37L15 27H4ZM10 28l4 13H21L18 29M40 16Q46 22 40 28");
        mark(crew.faxes_count, 5, "Тонер за счёт ЦК", "факсов отправлено",
            "M12 15V4H36V15M12 34H5V15H43V34H36M12 25H36V44H12ZM18 31H30M18 37H27M35 20H38");
        mark(antag.top_roles?.length, 3, "Три паспорта", "разных ролей антагониста",
            "M6 10 33 3 41 31 35 33M4 14H34V44H4ZM18 20a5 5 0 1 0 .1 0M10 39Q18 26 27 39");
        mark(antag.completed_objectives, 5, "Галочки в блокноте", "целей выполнено",
            "M16 8H7V44H41V8H32M16 5H32V12H16ZM13 22l4 4 6-8M13 34l4 4 6-8M27 23H35M27 35H35");
        mark(antag.ling_victims, 3, "Семейный альбом ДНК", "поглощений",
            "M11 3C11 26 37 22 37 45M37 3C37 26 11 22 11 45M12 8H36M16 16H32M16 32H32M12 40H36");
        mark(crew.unique_jobs_count, 8, "Восемь трудовых", "профессий освоено",
            "M5 14H43V40H5ZM16 14V7H32V14M5 24H43M19 21H29V28H19Z");
        mark(crew.leave_profile?.stayed_until_end, 25, "Закрывает станцию", "смен до конца",
            "M8 43V5H34V43M3 43H44M27 23V26M14 5V43");
        mark(crew.active_days, 30, "Месяц на орбите", "дней на станции",
            "M24 8a16 16 0 1 0 .1 0M9 22C-18 51 65 14 38 15M19 14l-5 6");
        return result;
    }

    function markSketch(item) {
        return `<svg aria-hidden="true" viewBox="0 0 48 48"><path d="${item.sketch}"/></svg>`;
    }

    function renderDistinctions(items) {
        const header = $("#plr-archetype-banner .personnel-head");
        header.find(".file-insignia").remove();
        if (items.length) {
            const pins = items.slice(0, 3).map(item =>
                `<a href="#plr-special-mentions" title="${esc(item.title)}" aria-label="${esc(item.title)}">${markSketch(item)}</a>`);
            header.children().last().before(`<span class="file-insignia">${pins.join("")}</span>`);
        }
        const panel = $("#plr-special-mentions").toggleClass("d-none", !items.length);
        if (!items.length) return panel.empty();
        panel.html(`<h4 class="sheet-col-title mt-3">Особые отметки</h4>
            <div class="case-marks">${items.map(item => `<div class="case-mark">
                ${markSketch(item)}
                <div><strong>${esc(item.title)}</strong><span>${esc(item.unit)} · <b>${fmtNum(item.value)}</b></span></div>
            </div>`).join("")}</div>`);
    }

    function renderPlayerRankingsAndBenchmarks(d) {
        const rankings = d.rankings || [];
        const benchmarks = d.benchmarks || [];
        const distinctions = personalDistinctions(d);
        renderDistinctions(distinctions);
        if (!rankings.length && !benchmarks.length && !distinctions.length) {
            $("#plr-rankings-section").addClass("d-none");
            return;
        }
        $("#plr-rankings-section").removeClass("d-none");
        const charCount = (d.characters || []).length;
        const isSingleCharOnly = !d.ckey && charCount === 1;
        const peerWord = isSingleCharOnly ? "персонажей" : "игроков";
        $("#plr-rankings-scope-note").text(
            isSingleCharOnly
                ? "Среди персонажей года"
                : (charCount > 1
                    ? `Среди игроков года · персонажей в сумме ${charCount}`
                    : "Среди игроков года")
        );

        if (rankings.length > 0) {
            let rHtml = "";
            for (const r of rankings) {
                const fillPct = r.rank === 1 ? 100 : Math.max(6, Math.min(100, 101 - (r.top_pct || 100)));
                const barTone = r.rank === 1 ? "pencil-amber" : (r.theme === "syndicate" ? "pencil-stamp" : (r.theme === "medbay" ? "pencil-green" : ""));
                rHtml += `<div class="col-sm-6">
                    <div class="rank-card ${r.rank === 1 ? "rank-leader" : ""} rank-theme-${esc(r.theme || "nt")}">
                        <div class="rank-card-head">
                            <div class="rank-card-title">${esc(r.title)}</div>
                            ${formatRankBadge(r.rank, r.total_peers, r.top_pct, false, r.shared_with)}
                            <div class="rank-card-val"><i class="fa-solid ${esc(r.icon || "fa-award")}" aria-hidden="true"></i>${esc(fmtRuDecimals(r.value_label))}</div>
                        </div>
                        <div class="progress wrapped-progress wrapped-progress-sm my-1">
                            <div class="progress-bar ${barTone}" style="width:${fillPct}%"></div>
                        </div>
                        <div class="rank-card-foot">
                            Обошёл ${fmtPct(r.beat_pct)} ${peerWord} · ${esc(fmtRuDecimals(r.leader_label))}
                        </div>
                        ${r.citation && r.citation !== d.archetype?.description ? `<div class="rank-card-citation">${esc(r.citation)}</div>` : ""}
                    </div>
                </div>`;
            }
            $("#plr-rankings-grid").html(rHtml);
        } else {
            $("#plr-rankings-grid").html('<div class="col-12 sheet-note">Недостаточно данных для сравнения с другими игроками.</div>');
        }

        if (benchmarks.length > 0) {
            let bHtml = "";
            for (const b of benchmarks) {
                const maxScale = Math.max(b.leader_val || 0, b.player_val || 0, b.avg_val || 0, 1);
                const playerPct = b.player_val > 0 ? Math.max(1.5, Math.min(100, (b.player_val / maxScale) * 100)) : 0;
                const avgPct = Math.max(0, Math.min(100, (b.avg_val / maxScale) * 100));
                const diffCls = b.player_val === b.avg_val ? "delta-flat" : (b.is_above_avg ? "delta-up" : "delta-down");
                const fillCls = b.player_val === b.avg_val ? "at-avg" : (b.is_above_avg ? "above-avg" : "below-avg");
                bHtml += `<div class="benchmark-row">
                    <div class="benchmark-head">
                        <span class="benchmark-label">${esc(b.label)}</span>
                        <span><span class="benchmark-player-val">${esc(fmtRuDecimals(b.player_text))}</span><span class="delta-pill ${diffCls}">${esc(fmtRuDecimals(b.diff_from_avg))}</span></span>
                    </div>
                    <div class="benchmark-track">
                        <div class="benchmark-fill ${fillCls}" style="width:${playerPct}%"></div>
                        <div class="benchmark-avg-marker" style="left:${avgPct}%" title="Среднее по станции: ${esc(fmtRuDecimals(b.avg_text))}"></div>
                    </div>
                    <div class="benchmark-foot">
                        <span><span class="benchmark-marker-key" aria-hidden="true"></span>Среднее по станции: <b>${esc(fmtRuDecimals(b.avg_text))}</b></span>
                        <span>Рекорд #1: <b>${esc(fmtRuDecimals(b.leader_text))}</b></span>
                    </div>
                </div>`;
            }
            $("#plr-benchmarks-list").html(bHtml);
        } else {
            $("#plr-benchmarks-list").html('<div class="sheet-note">Нет данных для сравнения.</div>');
        }
    }

    function renderPlayerLastPhrases(animate = false) {
        renderQuoteBatch("plr", state.playerData?.deaths?.last_phrases || [], state.playerPhraseDeck, animate);
    }

    function isInformativeHeatmapRole(role) {
        const clean = String(role || "").trim().toLowerCase();
        return clean !== "" && clean !== "mode" && clean !== "default" && clean !== "unknown";
    }

    function getPlayerDeathMapHotspots(activeMap) {
        if (!activeMap) return [];
        if (activeMap.hotspots?.length > 0) return activeMap.hotspots;
        const pts = activeMap.points || [];
        if (pts.length === 0) return [];
        const total = activeMap.total_deaths || pts.reduce((sum, p) => sum + (p.count || 0), 0);
        const srvLayer = (state.serverData?.heatmap?.maps || []).find(m => m.map_key === activeMap.map_key);
        return computeClientHotspots(pts, total).map(h => ({
            ...h,
            area_name: srvLayer ? resolveNearestAreaName(srvLayer, h.x, h.y, null) : "",
        }));
    }

    function getActivePlayerDeathMap(deaths) {
        const maps = (deaths?.death_maps || []).filter(m => m.points?.length);
        if (maps.length > 0) {
            return maps.find(m => m.map_key === state.playerHeatmapMapKey) || maps[0];
        }
        return {
            map_key: "box",
            title: (deaths && deaths.death_map_title) || "Box Station",
            image_url: (deaths && deaths.death_map_image) || "/web/static/images/nanomap_exodus_1.png",
            total_deaths: (deaths && deaths.total_deaths) || 0,
            points: (deaths && deaths.death_points) || [],
            hotspots: [],
        };
    }

    function renderPlayerDeathMapControls(deaths, activeMap) {
        const maps = (deaths?.death_maps || []).filter(m => m.points?.length);
        if (maps.length > 1) {
            const $pills = $("#plr-hm-map-pills").removeClass("d-none");
            syncHeatmapPills(
                $pills,
                maps.map(m => ({ key: m.map_key, label: `${m.title.replace(/ Station$/, "")} · ${m.total_deaths}` })),
                activeMap.map_key,
                "hm-map-pill plr-hm-map-pill",
                "map-key"
            );
        } else {
            $("#plr-hm-map-pills").addClass("d-none").empty();
        }

        const pts = activeMap.points || [];
        const hotspots = getPlayerDeathMapHotspots(activeMap);
        $("#plr-hm-legend").toggleClass("d-none", pts.length === 0);
        if (pts.length === 0 || hotspots.length === 0) {
            $("#plr-hm-topspots").html('<div class="hm-empty-note">На этой карте нет отметок о гибели на Z=2.</div>');
            return;
        }
        const maxZoneCount = Math.max(...hotspots.map(item => item.zone_count || 0), 1);
        let spotsHtml = `<div class="hm-sidebar-title hm-personal-hotspots-title">
            <span><i class="fa-solid fa-bullseye hm-title-icon me-1" aria-hidden="true"></i>Частые очаги гибели</span>
            <span class="hm-sidebar-hint">клик — приблизить</span>
        </div><div class="hm-hotspots-list">`;
        hotspots.slice(0, 5).forEach((h, idx) => {
            const active = idx === state.playerHeatmapActiveHotspot ? "active" : "";
            const areaLabel = h.area_name || `Сектор (${h.x}, ${h.y})`;
            const barPct = Math.max(8, Math.round(((h.zone_count || 0) / maxZoneCount) * 100));
            const inlineTags = [];
            if (isInformativeHeatmapRole(h.top_role)) {
                inlineTags.push(`<span class="hm-chip hm-chip-role" title="Самая частая профессия погибших в этом очаге">${esc(translateBanJob(h.top_role))}</span>`);
            }
            if (h.peak_count > 1 && h.peak_count < h.zone_count) {
                inlineTags.push(`<span class="hm-chip hm-chip-peak" title="Максимум смертей на одной клетке очага">пик ${fmtNum(h.peak_count)}</span>`);
            }
            spotsHtml += `<button type="button" class="hm-hotspot-card hm-mode-deaths plr-hm-hotspot-card ${active}" data-plr-hotspot-idx="${idx}" title="Приблизить к очагу (${h.x}, ${h.y})">
                <div class="hm-hotspot-head">
                    <span class="hm-hotspot-title"><span class="hm-hotspot-rank">#${h.rank || idx + 1}</span><span class="hm-hotspot-area">${esc(areaLabel)}</span>${inlineTags.join("")}</span>
                    <span class="hm-hotspot-stat"><strong class="hm-hotspot-share">${fmtPct(h.share_pct)}</strong><span class="hm-hotspot-count">${fmtNum(h.zone_count)}×</span></span>
                </div>
                <div class="hm-hotspot-bar" aria-hidden="true"><span style="width:${barPct}%"></span></div>
            </button>`;
        });
        spotsHtml += `</div>`;
        $("#plr-hm-topspots").html(spotsHtml);
    }

    function drawPlayerDeathMapFrame(pts, imgUrl, mapTitle, mapKey, hotspots) {
        const canvas = document.getElementById("plr-deathmap-canvas");
        if (!canvas) return;
        const ctx = canvas.getContext("2d");
        const activeYear = state.playerData?.year || state.year;
        const tileMap = activeTileMap(mapKey, activeYear);
        const targetUrl = tileMap ? tileMap.overviewUrl : imgUrl;

        const meta = formatTileMapMeta(tileMap);
        if (meta) $("#plr-deathmap-title").attr("title", meta);
        else $("#plr-deathmap-title").removeAttr("title");

        loadNanomap(targetUrl, img => {
            if (mapKey && mapKey !== state.playerHeatmapMapKey) return;
            const usedTileMap = tileMap && img.src.includes(tileMap.overviewUrl) ? tileMap : null;
            const usedProj = activeProjection(usedTileMap);
            drawBaseMapLayer(ctx, plrCam, img, usedTileMap, schedulePlrMapRedraw);

            ctx.fillStyle = usedTileMap && plrCam.viewSize <= 384 ? "rgba(4, 9, 16, 0.16)" : "rgba(4, 9, 16, 0.28)";
            ctx.fillRect(0, 0, 1024, 1024);

            drawTacticalGrid(ctx, plrCam, usedProj);

            if (!pts || pts.length === 0) {
                ctx.fillStyle = "rgba(255,255,255,0.85)";
                ctx.font = "bold 28px sans-serif";
                ctx.textAlign = "center";
                ctx.fillText(`Нет зафиксированных смертей на ${mapTitle || "станции"}`, 512, 512);
                plrCam.syncUI();
                return;
            }

            const overlay = getOrBuildHeatmapOverlay(pts, "deaths", "heat", !!usedTileMap);
            if (overlay) {
                ctx.save();
                ctx.imageSmoothingEnabled = true;
                ctx.drawImage(overlay.canvas, plrCam.viewX, plrCam.viewY, plrCam.viewSize, plrCam.viewSize, 0, 0, 1024, 1024);
                ctx.restore();
            }

            // Crisp tactical markers sorted ascending so repeat death spots sit on top
            const scale = 1024 / plrCam.viewSize;
            const sortedAsc = pts.slice().sort((a, b) => a.count - b.count);
            for (const p of sortedAsc) {
                const sx = (usedProj.tileCenterX(p.x) - plrCam.viewX) * scale;
                const sy = (usedProj.tileCenterY(p.y) - plrCam.viewY) * scale;
                if (sx < -20 || sx > 1044 || sy < -20 || sy > 1044) continue;
                const r = Math.max(5.5, Math.min(13, 4.5 + Math.min(p.count, 6) * 0.95 + Math.sqrt(scale) * 1.1));
                ctx.fillStyle = p.count > 1 ? "rgba(251, 191, 36, 0.92)" : "rgba(239, 68, 68, 0.86)";
                ctx.strokeStyle = p.count > 1 ? "#ffffff" : "#38bdf8";
                ctx.lineWidth = p.count > 1 ? 2.4 : 1.6;
                ctx.beginPath();
                ctx.arc(sx, sy, r, 0, Math.PI * 2);
                ctx.fill();
                ctx.stroke();
            }

            drawHoverTileHighlight(ctx, plrCam, usedProj);
            drawHotspotPins(ctx, plrCam, hotspots, "deaths", state.playerHeatmapActiveHotspot, 1.45, usedProj);
            plrCam.syncUI();
        }, imgUrl);
    }

    function renderPlayerDeathMap(pts, imgUrl, mapTitle, mapKey, hotspots) {
        const tileMap = activeTileMap(mapKey, state.playerData?.year || state.year);
        const nextRevId = tileMap ? tileMap.revId : "";
        if (mapKey && (plrCam.mapKey !== mapKey || plrCam.revId !== nextRevId)) {
            const atBase = plrCam.mapKey !== mapKey || plrCam.viewSize >= plrCam.baseSize - 1;
            plrCam.setMap(mapKey, atBase, tileMap);
        }
        drawPlayerDeathMapFrame(pts, imgUrl, mapTitle, mapKey, hotspots);
    }

    // ==================== POSTER CANVAS (1200x630) ====================
    const portrait = document.getElementById("plr-suit");
    const reportReady = Promise.all([
        document.fonts.load("600 34px Caveat", "Центком"),
        document.fonts.load("700 32px Oswald", "Личное дело Tau Ceti"),
    ]).catch(() => {});

    // Keep the same order as the best results in the report.
    const posterAwards = new Map([
        ["Постоянный клиент Морга", ["Абонемент в морг", "Свою каталку узнаёте по скрипу.", "%s за год"]],
        ["Мастер криосна", ["Ипотека на криопод", "В крио уже лежат ваши тапочки.", "В крио %s"]],
        ["Контракты на твою голову", ["Любимчик Синдиката", "Агентам уже лень заново печатать ваше фото.", "Цель Синдиката %s"]],
        ["Губка для урона", ["Краш-тест медбея", "В титрах вас уже узнают по рентгену.", "%s в титрах за урон"]],
        ["Жертв за Генокрада", ["Шведский стол", "Весь манифест для вас — меню доставки.", "Генокрад · %s"]],
        ["Корреспондент Центкома", ["Бумажный террор", "Факс на ЦК первым запросил эвакуацию.", "%s в Центком"]],
        ["Голос интеркома и факсов", ["Радио «Опять я»", "На станции закончились кнопки отключения звука.", "Связь с экипажем · %s"]],
        ["Закупы в Аплинке (TC)", ["Корзина Синдиката", "Вы тоже читаете отзывы перед покупкой емага?", "%s в аплинке"]],
        ["Боевой счёт (фраги)", ["Поставщик морга", "Патологоанатом просит сбавить темп.", "%s за год"]],
        ["Гладиатор Арены (EORG)", ["После титров", "Для всех смена кончилась. Для вас началась.", "%s на арене"]],
        ["Богатейший чек смены", ["Олигарх Каргонии", "Шаттл можно было просто купить.", "Лучший чек · %s"]],
        ["До конца смены (без ливов)", ["Заперт на работе", "Шаттл улетает только после вашей подписи.", "%s смен без лива"]],
        ["Активность на рольках", ["Двойная бухгалтерия", "Зарплата от НТ, премия от Синдиката.", "%s за антага"]],
        ["Универсал профессий", ["Весь штат в одном лице", "ГП уже выдаёт вам чистые карты и маркер.", "Освоено · %s"]],
        ["Работяга года (смены)", ["Прописка на станции", "За койку в дорме уже приходит квартплата.", "%s за год"]],
        ["Посещаемость (дни)", ["Без выходных", "Вы на станции чаще, чем шаттл снабжения.", "%s на станции"]],
        ["Индекс выживаемости", ["Вне очереди на шаттл", "В клонерке вас даже в лицо не помнят.", "Выживаемость · %s"]],
        ["Медали и ачивки года", ["Ёлка Центкома", "Китель уже тяжелее скафандра.", "%s за год"]],
        ["Винрейт антагониста", ["Гроза отчётности СБ", "СБ просит перенести вас на другую смену.", "Победы антага · %s"]],
        ["Глобальный рейтинг MMR", ["Ревизор матчмейкинга", "После вашего входа баланс ушёл в крио.", "Рейтинг · %s"]],
        ["Прирост MMR за год", ["Карьерный шаттл", "Рейтинг летит вверх быстрее шаттла в красном коде.", "%s за год"]],
        ["Выполнено целей Синдиката", ["Ударник Синдиката", "Сплошной гринтекст. Премия начислена в ТК.", "Синдикат · %s"]],
    ]);

    const occupationAwards = [
        [/Клоун/i, "ХОНК по расписанию", "СБ вернула гудок. Зря."],
        [/Мим/i, "Свидетель молчит", "Допрос записали на чистую кассету."],
        [/Бармен/i, "Последний заказ", "После третьего стакана даже ИИ попросил лёд."],
        [/Шеф|Повар/i, "Фарш особого назначения", "Состав котлет засекречен по просьбе медбея."],
        [/Уборщик/i, "Мокрое дело", "Табличка стояла. Свидетели лежали."],
        [/Ботаник/i, "Корни заговора", "В теплице снова выросло алиби."],
        [/Детектив/i, "Дело в шляпе", "Окурки с места преступления оказались вашими."],
        [/Синего Щита/i, "Тень капитана", "Вы знаете тайные ходы лучше самого капитана."],
        [/Кадет|Офицер СБ|Смотритель/i, "Дежурный по бригу", "Клоун уже здоровается через решётку."],
        [/Капитан/i, "Диск при мне", "Последний раз диск видели именно в этом кармане."],
        [/Инженер|Атмосферник/i, "Держится на изоленте", "Пока станция дышит, акт приёмки подписан."],
        [/Врач|Парамедик|Интерн/i, "Есть пульс", "Каталку вернули. Пациент пришёл сам."],
        [/Химик/i, "Осадок остался", "Колбу не нашли. Воронку внесли в опись."],
        [/Шахтёр|Шахтер/i, "Пыль астероида", "Образцы породы нашли даже в ваших ботинках."],
        [/Грузчик|Квартирмейстер/i, "Груз без накладной", "В ящике шевелилось то, чего не заказывали."],
        [/Ксенобиолог/i, "Слизкий тип", "Слайм вас узнал и потребовал добавки."],
        [/Культист|Cultist/i, "Красным по полу", "Уборщик трижды срывал вызов Нар-Си."],
        [/Генокрад|Changeling/i, "Чужое лицо", "На всех фотографиях в деле вы разные."],
        [/Вампир|Vampire/i, "Ночной визит", "В банке крови попросили вернуть хотя бы тару."],
        [/Волшебник|Wizard/i, "Подозрительная жаба", "Ассистент всё ещё требует снять заклятие."],
        [/Вокс|Vox Raider/i, "Пираты на связи", "На станции пропало всё, включая список пропаж."]
    ];

    function posterNominations(rankings) {
        const entries = [];
        for (const rank of rankings || []) {
            if (!rank.rank || !rank.total_peers || !rank.value_label) continue;
            let award = posterAwards.get(rank.title);
            if (rank.category === "job" || rank.title.startsWith("Роль: ")) {
                const role = rank.title.replace(/^(Должность|Роль): /, "");
                const match = occupationAwards.find(([pattern]) => pattern.test(role));
                if (match) award = [match[1], match[2], role + " · %s"];
            }
            if (!award && rank.title.startsWith("Роль: ")) {
                award = ["Двойная жизнь", "СБ спохватилась только на подлёте к Центкому.", rank.title.slice(6) + " · %s"];
            }
            if (!award && rank.category === "job") {
                award = ["Бессменный сотрудник", "В графике отпусков напротив вас стоит «после эвакуации».", rank.title.replace(/^Должность: /, "") + " · %s"];
            }
            if (!award && rank.category === "dept") {
                award = ["Часть интерьера", "В родном отделе вас уже вписали в инвентарную опись.", rank.title.replace(/^Отдел: /, "") + " · %s"];
            }
            if (!award || entries.some(e => e.title === award[0])) continue;
            const [title, line, metric] = award;
            const value = rank.value_label.replace(/^(\d+) раз$/, (_, n) => pluralRu(n, "раз", "раза", "раз"));
            entries.push({rank, title, line, result: metric.replace("%s", value)});
        }
        return entries.slice(0, 3);
    }

    portrait.addEventListener("load", () => {
        if (state.mode === "player" && state.playerData) drawPoster();
    });
    reportReady.then(() => {
        if (state.mode === "player" && state.playerData) drawPoster();
    });

    function drawPoster() {
        if (state.mode !== "player" || !state.playerData) return;
        const canvas = document.getElementById("wrapped-poster-canvas");
        if (canvas) drawPlayerPoster(canvas.getContext("2d"), state.playerData);
    }

    // Each series has its own laminate stripe, chip enamel and department mark.
    const idSeries = {
        id:         ["ПЕРСОНАЛ",       "#227851", "M8 33V27Q20 19 32 27V33ZM20 6a7 7 0 1 0 .1 0"],
        civ:        ["СЕРВИС",         "#245db2", "M5 13H30V23Q30 34 18 34Q5 34 5 23ZM30 16H36V24H30M12 3V7M21 3V7"],
        civGold:    ["ГЛАВА ПЕРСОНАЛА","#245db2", "M5 7H35V33H5ZM12 14H28M12 20H28M12 26H21"],
        science:    ["НАУЧНЫЙ ОТДЕЛ",  "#873fa1", "M12 4H28M16 4V15L5 35H35L24 15V4M12 23H28"],
        scienceGold:["НАУЧНЫЙ ОТДЕЛ",  "#873fa1", "M12 4H28M16 4V15L5 35H35L24 15V4M12 23H28"],
        sec:        ["БЕЗОПАСНОСТЬ",   "#b03953", "M5 8 20 3 35 8V19Q35 30 20 37Q5 30 5 19ZM13 18 19 24 28 13"],
        secGold:    ["БЕЗОПАСНОСТЬ",   "#b03953", "M5 8 20 3 35 8V19Q35 30 20 37Q5 30 5 19ZM11 17 20 23 29 17"],
        eng:        ["ИНЖЕНЕРИЯ",      "#b94d13", "M23 3 7 23H18L15 37 33 16H21Z"],
        engGold:    ["ИНЖЕНЕРИЯ",      "#b94d13", "M23 3 7 23H18L15 37 33 16H21Z"],
        med:        ["МЕДИЦИНА",       "#087aaa", "M14 4H26V14H36V26H26V36H14V26H4V14H14Z"],
        medGold:    ["МЕДИЦИНА",       "#087aaa", "M14 4H26V14H36V26H26V36H14V26H4V14H14Z"],
        cargo:      ["СНАБЖЕНИЕ",      "#86572e", "M4 11 20 3 36 11V29L20 37 4 29ZM4 11 20 19 36 11M20 19V37"],
        cargoGold:  ["СНАБЖЕНИЕ",      "#86572e", "M4 11 20 3 36 11V29L20 37 4 29ZM4 11 20 19 36 11M20 19V37"],
        clown:      ["HONK!  HONK!",   "#993168", "M7 14Q12 8 16 14M24 14Q29 8 33 14M6 23Q20 43 34 23M20 16a4 4 0 1 0 .1 0"],
        mime:       ["ТИХАЯ СЛУЖБА",   "#33313b", "M5 6H35V18Q34 31 20 37Q6 31 5 18ZM11 15H15M25 15H29M15 27H25"],
        gold:       ["КОМАНДОВАНИЕ",   "#775013", "M20 4a4 4 0 1 0 .1 0M20 12V36M10 17H30M4 23Q8 35 20 36Q32 35 36 23"],
        silver:     ["КОМАНДОВАНИЕ",   "#585874", "M4 8 20 18 36 8M4 20 20 30 36 20"],
        blueshield: ["СИНИЙ ЩИТ",      "#304090", "M5 8 20 3 35 8V19Q35 30 20 37Q5 30 5 19ZM20 9V29M11 15H29"],
        int:        ["ВНУТРЕННИЕ ДЕЛА","#343650", "M16 4A12 12 0 1 0 16.1 4M25 25 36 36"],
        centcom:    ["ЦЕНТКОМ",        "#194a82", "M20 3 25 14 37 15 28 23 31 36 20 29 9 36 12 23 3 15 15 14Z"],
        ert:        ["ОБР",            "#20605b", "M4 6H36V33H4ZM9 20H15L19 12 23 27 27 20H32"],
        syndicate:  ["СИНДИКАТ",       "#901527", "M20 3 36 32 26 27 20 37 14 27 4 32ZM20 14V23"],
        guest:      ["ГОСТЕВОЙ ПРОПУСК","#536077", "M6 4H27V36H6ZM18 20H37M31 14 37 20 31 26"]
    };

    function playerIdSeries(job) {
        const groups = [
            [/^Captain$/i,"gold"], [/^Head of Personnel$/i,"civGold"], [/^Head of Security$/i,"secGold"],
            [/^Chief Engineer$/i,"engGold"], [/^Chief Medical Officer$/i,"medGold"],
            [/^Research Director$/i,"scienceGold"], [/^Quartermaster$/i,"cargoGold"],
            [/blueshield/i,"blueshield"], [/internal affairs/i,"int"], [/centcom|central command/i,"centcom"],
            [/response team|^ert\b/i,"ert"], [/syndicate|nuclear operative/i,"syndicate"],
            [/clown/i,"clown"], [/mime/i,"mime"], [/security|warden|detective|forensic/i,"sec"],
            [/engineer|atmospheric|technical assistant/i,"eng"],
            [/medical|geneticist|psychiatrist|chemist|virologist|paramedic/i,"med"],
            [/scientist|roboticist|xenobio|xenoarch|research/i,"science"],
            [/cargo|miner|recycler/i,"cargo"], [/^head of|command/i,"silver"],
            [/assistant|^ai$|cyborg|^pai$/i,"id"], [/tourist|guest|visitor|prisoner/i,"guest"]
        ];
        return groups.find(([pattern]) => pattern.test(job))?.[1] || (job ? "civ" : "guest");
    }

    // Per-response choice keeps the canvas preview, copy and download identical.
    const posterQuotes = new WeakMap();
    function posterQuote(d) {
        if (!posterQuotes.has(d)) {
            const pool = (d.deaths?.last_phrases || []).filter(q => q.text?.trim());
            posterQuotes.set(d, pool.length ? pool[Math.floor(Math.random() * pool.length)] : null);
        }
        return posterQuotes.get(d);
    }

    function wrapPosterQuote(ctx, text, width) {
        const lines = [];
        let rest = Array.from("«" + text.trim().replace(/\s+/g, " ") + "»");
        while (rest.length && lines.length < 4) {
            let n = 1;
            while (n < rest.length && ctx.measureText(rest.slice(0, n + 1).join("")).width <= width) n++;
            if (n < rest.length && lines.length === 3) {
                while (n > 1 && ctx.measureText(rest.slice(0, n).join("") + "…»").width > width) n--;
                lines.push(rest.slice(0, n).join("").trimEnd() + "…»");
                break;
            }
            const space = rest.lastIndexOf(" ", n);
            if (n < rest.length && space > 0) n = space + 1;
            lines.push(rest.splice(0, n).join("").trim());
        }
        return lines;
    }

    function drawPlayerPoster(ctx, d) {
        const job = d.crew?.top_jobs?.[0]?.name || "";
        const series = playerIdSeries(job);
        const [department, accent, emblem] = idSeries[series];
        const chief = series.endsWith("Gold") || series === "gold" || series === "silver";
        const ink = "#191e36", white = "#fffdf2";
        const palettes = {
            gold: ["#fffad0","#f6da76","#c79443"],
            clown: ["#fffacc","#fff3ad","#ffc480"],
            mime: ["#ffffff","#eae8e6","#b3afaf"],
            centcom: ["#d2eeff","#92b4d9","#5882af"],
            syndicate: ["#ffe0be","#ed9892","#ae3343"]
        };
        const [light, stock, edge] = palettes[series] || ["#f5f4ff","#d2d3ed","#999abf"];
        const dark = series === "mime" ? "#282832" : "#1b203a";
        const mono = size => `bold ${size}px Consolas, monospace`;
        const heading = size => `700 ${size}px Oswald, sans-serif`;
        function text(value,x,y,w,font,color=ink) {
            ctx.font = font;
            ctx.fillStyle = color;
            ctx.fillText(value,x,y,w);
        }
        function rect(x,y,w,h,color) {
            ctx.fillStyle = color;
            ctx.fillRect(x,y,w,h);
        }
        function stroke(d,color,width) {
            ctx.strokeStyle = color;
            ctx.lineWidth = width;
            ctx.stroke(new Path2D(d));
        }
        const rainbow = ["#ea5039","#ff942d","#f8d844","#65c963","#19aadd","#654ad2","#be479b"];
        const awards = posterNominations(d.rankings);
        const quote = awards.length ? null : posterQuote(d);
        ctx.save();
        ctx.clearRect(0,0,1200,630);
        ctx.textBaseline = "alphabetic";
        ctx.textAlign = "left";
        // Stepped corners, light upper bevel, dark lower bevel and laminated stock.
        const outline = new Path2D("M24 0H1176V8H1192V24H1200V606H1192V622H1176V630H24V622H8V606H0V24H8V8H24Z");
        ctx.clip(outline);
        rect(0,0,1200,630,dark);
        rect(7,7,1186,616,light);
        rect(15,15,1178,608,edge);
        const laminate = ctx.createLinearGradient(0,0,295,740);
        [light,stock,light,stock,edge].forEach((color,i) => laminate.addColorStop([0,.25,.42,.8,1][i],color));
        rect(16,16,1168,595,laminate);
        for (let y=20; y<610; y+=6) rect(16,y,1168,1,"#2924470b");
        if (series === "clown") {
            rainbow.forEach((color,i) => {
                rect(16+i*167,16,167,595,color+"35");
                rect(16+i*167,16,167,12,color);
                rect(16+i*167,599,167,12,color);
            });
        }
        // The department pigment sits under the print. Keep the edges at
        // full strength and let the pale laminate show through under text.
        const bandX = 584, bandWidth = 224;
        function ribbon(y, height, opacity) {
            ctx.save();
            ctx.globalAlpha = opacity;
            if (series === "clown") {
                rainbow.forEach((color,i) => rect(bandX+i*32,y,32,height,color));
            } else if (series === "mime") {
                for (let i=0;i<8;i++) rect(bandX+i*28,y,28,height,i%2 ? white : dark);
            } else {
                rect(bandX,y,bandWidth,height,accent);
            }
            ctx.restore();
        }
        ribbon(8,610,.30);
        ribbon(8,18,1);
        ribbon(600,18,1);
        for (const x of [bandX+7,bandX+bandWidth-10]) rect(x,8,3,610,chief ? "#ffde84" : "#ffffff75");
        rect(31,42,369,369,dark);
        if (portrait.complete && portrait.naturalWidth) ctx.drawImage(portrait,37,48,357,357);

        // Print the achievement in the credential's status line.
        const stamp = portrait.parentElement.dataset.stamp || "СЕКРЕТНО";
        const stampInk = portrait.parentElement.style.getPropertyValue("--stamp-ink") || accent;
        text("СТАТУС",45,459,99,mono(23));
        ctx.save();
        ctx.textAlign = "right";
        text(stamp,391,462,228,heading(32),stampInk);
        ctx.restore();
        rect(45,475,348,2,dark);

        // Contact plate and optical reader strip.
        rect(45,494,109,82,dark);
        rect(49,498,101,74,chief ? "#ffce55" : "#e3b967");
        stroke("M49 521H80L91 498M49 549H80L91 572M80 521V549H119V521H80M119 521H150M119 549H150M119 521L109 498M119 549L109 572","#794727",3);
        for (let i=0;i<44;i++) rect(175+i*5,495,[1,3,2,4,2,1,3][i%7],51,dark);
        text(`NT  //  ${series.toUpperCase()}  ·  ${d.year}`,175,574,218,mono(18));

        drawPosterNanotrasenEmblem(ctx,441,47,75,36,dark);
        text("ID",531,75,45,mono(30));
        ctx.save();
        ctx.translate(608,43);
        ctx.lineJoin = "round";
        stroke(emblem,ink,3.2);
        ctx.restore();
        text(department,664,73,315,mono(25));
        const marks = personalDistinctions(d).slice(0,3);
        marks.forEach(({sketch},i) => {
            ctx.save();
            ctx.translate(1152-(marks.length-i)*53,42);
            ctx.lineJoin = ctx.lineCap = "round";
            stroke(sketch,accent,3.2);
            ctx.restore();
        });
        rect(440,99,710,4,accent);
        text(playerIdentity(d),438,175,712,heading(76));
        text((job ? translateBanJob(job) : "Гостевой пропуск").toUpperCase(),441,228,709,heading(36),ink);
        text(awards[0]?.line || (quote ? "Диктофон медбея · последние слова" : "Личное дело сжевал корги Ян."),441,273,709,"600 35px Caveat, cursive",ink);
        rect(440,291,710,4,dark);
        if (quote) {
            ctx.font = heading(38);
            const lines = wrapPosterQuote(ctx, quote.text, 690);
            lines.forEach((line, i) => text(line, 446, 430 + (i - (lines.length - 1) / 2) * 49, 690, heading(38)));
            const source = [quote.date ? fmtDayMonthRu(quote.date) : "", d.year ? `${d.year} г.` : ""].filter(Boolean);
            text(source.join("  /  "), 447, 562, 685, mono(23), accent);
        } else if (!awards.length) {
            text("ВНЕ РЕЙТИНГА",441,422,700,heading(52));
            text("Пока недостаточно данных для номинаций.",441,468,700,mono(22));
        }
        const rowHeight = 290 / (awards.length || 1);
        awards.forEach(({rank,title,result},i) => {
            const mid = Math.round(295+rowHeight*(i+.5));
            if (i) rect(440,mid-Math.floor(rowHeight/2),710,2,"#191e3655");
            const single = awards.length === 1;
            rect(440,mid-33,7,67,accent);
            text("#"+rank.rank,461,mid+5,104,heading(single ? 58 : 46),accent);
            text("из "+fmtNum(rank.total_peers),462,mid+31,105,mono(18));
            text(title.toUpperCase(),610,mid-3,540,heading(single ? 41 : 32));
            const tie = rank.shared_with ? "место делят "+pluralRu(rank.shared_with+1,"игрок","игрока","игроков") : "";
            if (single && tie) {
                text(result,610,mid+32,540,mono(23));
                text(tie,610,mid+61,540,mono(20),ink);
            } else {
                text(result+(tie ? "  /  "+tie : ""),610,mid+27,540,mono(20));
            }
        });
        rect(440,587,710,3,dark);
        ctx.restore();
    }

    function drawPosterNanotrasenEmblem(ctx, x, y, w, h, color) {
        ctx.save();
        ctx.translate(x, y);
        ctx.scale(w / 425, h / 200);
        ctx.fillStyle = color;
        const p1 = new Path2D("M178.004.039H106.8a6.761 6.026 0 0 0-6.761 6.025v187.872a6.761 6.026 0 0 0 6.761 6.025h53.107a6.761 6.026 0 0 0 6.762-6.025V92.392l72.216 104.7a6.761 6.026 0 0 0 5.76 2.87H318.2a6.761 6.026 0 0 0 6.761-6.026V6.064A6.761 6.026 0 0 0 318.2.04h-54.717a6.761 6.026 0 0 0-6.76 6.025v102.62L183.763 2.909a6.761 6.026 0 0 0-5.76-2.87z");
        const p2 = new Path2D("M4.845 22.109A13.412 12.502 0 0 1 13.478.039h66.118A5.365 5 0 0 1 84.96 5.04v79.88z");
        const p3 = new Path2D("M420.155 177.891a13.412 12.502 0 0 1-8.633 22.07h-66.118a5.365 5 0 0 1-5.365-5.001v-79.88z");
        ctx.fill(p1);
        ctx.fill(p2);
        ctx.fill(p3);
        ctx.restore();
    }

    async function encodePosterPNG() {
        await Promise.all([reportReady, portrait.decode()]);
        if (state.mode !== "player" || !state.playerData) throw new Error("No player report");
        drawPoster();
        return new Promise((resolve, reject) => {
            const canvas = document.getElementById("wrapped-poster-canvas");
            canvas.toBlob(blob => {
                if (blob) resolve(blob);
                else reject(new Error("PNG encoding failed"));
            }, "image/png");
        });
    }

    async function downloadPosterPNG() {
        const suffix = state.ckey || "player";
        const filename = `tauceti-wrapped-${state.year}-${suffix}.png`;
        try {
            const url = URL.createObjectURL(await encodePosterPNG());
            const link = document.createElement("a");
            link.download = filename;
            link.href = url;
            document.body.append(link);
            link.click();
            link.remove();
            setTimeout(() => URL.revokeObjectURL(url), 30000);
            $("#poster-status").text("");
        } catch {
            $("#poster-status").text("Не удалось сохранить PNG.");
        }
    }

    async function copyPosterToClipboard(btnSel) {
        const btn = $(btnSel);
        const original = btn.html();
        btn.prop("disabled", true);
        try {
            if (!navigator.clipboard?.write || typeof ClipboardItem === "undefined") {
                throw new Error("Clipboard unavailable");
            }
            await navigator.clipboard.write([new ClipboardItem({ "image/png": encodePosterPNG() })]);
            btn.text("Скопировано");
            $("#poster-status").text("PNG скопирован.");
        } catch {
            btn.text("Скачайте PNG");
            $("#poster-status").text("Копирование недоступно. Можно скачать PNG.");
        } finally {
            setTimeout(() => btn.html(original).prop("disabled", false), 2200);
        }
    }

    // ==================== TABLE & CHART HELPERS ====================
    function percentShare(value, total) {
        if (!total) return "—";
        if (value > 0 && value / total < .001) return "&lt;0,1%";
        return fmtNum(Math.round(value * 1000 / total) / 10) + "%";
    }

    function renderShiftShares(sel, rows, total) {
        $(sel).html((rows || []).map(r => `<div class="shift-share">
            <span>${esc(r.name)}</span>
            <b>${percentShare(r.count, total)}</b>
            <small>${fmtNum(r.count)}</small>
        </div>`).join("") || '<span class="sheet-note">Нет смен</span>');
    }

    function barWidthPct(value, max) {
        const v = Number(value) || 0;
        return v > 0 ? Math.max(1.5, (v * 100) / Math.max(Number(max) || 1, 1)) : 0;
    }

    function renderProgressList(sel, rows, barColorClass, unitSuffix, denominator, limit = 6) {
        if (!rows || rows.length === 0) {
            $(sel).html('<div class="sheet-note">Нет данных</div>');
            return;
        }
        const unit = unitSuffix || "";
        const total = denominator || rows.reduce((acc, r) => acc + (r.count || 0), 0) || 1;
        const top = rows.slice(0, limit);
        const maxCnt = Math.max(...top.map(r => r.count || 0), 1);
        let html = "";
        for (const r of top) {
            const sharePct = percentShare(r.count, total);
            const barPct = barWidthPct(r.count, maxCnt);
            const department = sel === "#plr-depts-bars" || sel === "#srv-depts-bars"
                ? ` data-department="${esc(r.name)}"` : "";
            const rankBadge = formatRankBadge(r.rank, r.peers, r.top_pct, true, r.shared_with);
            html += `<div class="bar-item">
                <div class="bar-item-head">
                    <span class="bar-item-name">${esc(r.name)}${rankBadge}</span>
                    <span class="bar-item-val"><b>${sharePct}</b> <span class="bar-item-sub">(${fmtNum(r.count)}${esc(unit)})</span></span>
                </div>
                <div class="progress wrapped-progress"${department}>
                    <div class="progress-bar ${barColorClass || ""}" style="width:${barPct}%"></div>
                </div>
            </div>`;
        }
        $(sel).html(html);
    }

    function renderSimpleRankTable(sel, headers, rows, clickMode) {
        if (!rows || rows.length === 0) {
            $(sel).html('<tbody><tr><td class="text-muted">Нет данных</td></tr></tbody>');
            return;
        }
        let html = `<thead><tr><th>#</th><th>${esc(headers[0])}</th><th class="text-end">${esc(headers[1])}</th></tr></thead><tbody>`;
        let place = 1;
        rows.forEach((r, idx) => {
            if (idx && r.count !== rows[idx - 1].count) place = idx + 1;
            let nameHtml = esc(r.name);
            if (clickMode === "char") {
                nameHtml = `<span class="wrapped-clickable wrapped-char-trigger" data-char="${esc(r.name)}">${esc(r.name)}</span>`;
            } else if (clickMode === "ckey") {
                nameHtml = `<span class="wrapped-clickable wrapped-ckey-trigger" data-ckey="${esc(r.name)}">${esc(r.name)}</span>`;
            }
            const rankBadge = formatRankBadge(r.rank, r.peers, r.top_pct, true, r.shared_with);
            html += `<tr><td class="text-muted">${place}</td><td>${nameHtml}${rankBadge}</td><td class="text-end fw-bold">${fmtNum(r.count)}</td></tr>`;
        });
        html += "</tbody>";
        $(sel).html(html);
    }

    function renderAntagTable(sel, colName, rows, clickMode) {
        if (!rows || rows.length === 0) {
            $(sel).html('<tbody><tr><td class="text-muted">Нет данных</td></tr></tbody>');
            return;
        }
        let html = `<thead><tr><th>${esc(colName)}</th><th class="text-end">Игр</th><th class="text-end">Побед</th><th class="text-end">WR</th></tr></thead><tbody>`;
        for (const r of rows) {
            const cls = r.winrate >= 60 ? "text-success" : (r.winrate < 35 ? "text-danger" : "text-warning");
            const nameHtml = clickMode === "ckey"
                ? `<span class="wrapped-clickable wrapped-ckey-trigger" data-ckey="${esc(r.name)}">${esc(r.name)}</span>`
                : esc(r.name);
            const rankBadge = formatRankBadge(r.rank, r.peers, r.top_pct, true, r.shared_with);
            html += `<tr>
                <td>${nameHtml}${rankBadge}</td>
                <td class="text-end">${fmtNum(r.count)}</td>
                <td class="text-end">${fmtNum(r.wins)}</td>
                <td class="text-end fw-bold ${cls}">${fmtPct(r.winrate)}</td>
            </tr>`;
        }
        html += "</tbody>";
        $(sel).html(html);
    }

    function renderPurchaseTable(sel, colName, rows) {
        if (!rows || rows.length === 0) {
            $(sel).html('<tbody><tr><td class="text-muted">Нет данных</td></tr></tbody>');
            return;
        }
        let html = `<thead><tr><th>${esc(colName)}</th><th class="text-end">Раундов</th><th class="text-end">WR</th></tr></thead><tbody>`;
        for (const r of rows) {
            html += `<tr><td>${esc(r.name)}</td><td class="text-end">${fmtNum(r.count)}</td><td class="text-end text-warning">${fmtPct(r.winrate)}</td></tr>`;
        }
        html += "</tbody>";
        $(sel).html(html);
    }

    function renderStealTable(sel, rows) {
        if (!rows || rows.length === 0) {
            $(sel).html('<tbody><tr><td class="text-muted">Нет данных</td></tr></tbody>');
            return;
        }
        let html = `<thead><tr><th>Цель</th><th class="text-end">Заказов</th><th class="text-end">Успех</th></tr></thead><tbody>`;
        for (const r of rows) {
            const cls = r.success_rate >= 45 ? "text-success" : (r.success_rate < 30 ? "text-danger" : "text-warning");
            html += `<tr><td>${esc(r.name)}</td><td class="text-end">${fmtNum(r.attempts)}</td><td class="text-end fw-bold ${cls}">${fmtPct(r.success_rate)}</td></tr>`;
        }
        html += "</tbody>";
        $(sel).html(html);
    }

    function renderJobRiskTable(sel, rows, isSafe) {
        if (!rows || rows.length === 0) {
            $(sel).html('<tbody><tr><td class="text-muted">Нет данных</td></tr></tbody>');
            return;
        }
        const limit = 6;
        const rateHeader = isSafe ? "Выжив." : "Смертн.";
        const rateCls = isSafe ? "text-success" : "text-danger";
        let html = `<thead><tr><th>Должность</th><th class="text-end">${rateHeader}</th></tr></thead><tbody>`;
        for (const r of rows.slice(0, limit)) {
            const rateVal = isSafe ? r.survival_rate : r.death_rate;
            const tip = `${fmtNum(r.deaths)} смертей из ${fmtNum(r.shifts)} смен`;
            html += `<tr title="${esc(tip)}">
                <td>${esc(r.job)} <span class="text-muted">(${fmtNum(r.shifts)})</span></td>
                <td class="text-end fw-bold ${rateCls}">${fmtPct(rateVal)}</td>
            </tr>`;
        }
        html += "</tbody>";
        $(sel).html(html);
    }

    const chartFloatFmt = new Intl.NumberFormat("ru-RU", { maximumFractionDigits: 1 });
    const legendSpacingPlugin = {
        id: "legendSpacing",
        beforeInit(chart) {
            const fit = chart.legend?.fit;
            if (!fit) return;
            chart.legend.fit = function () {
                fit.call(this);
                if (this.options.display) {
                    this.height += 10;
                }
            };
        },
    };

    function formatChartTick(v) {
        const n = Number(v);
        if (!Number.isFinite(n)) return String(v);
        return Number.isInteger(n) ? fmtNum(n) : chartFloatFmt.format(n);
    }

    function paperChartBase({ indexAxis = "x", showLegend = true, afterBody = null } = {}) {
        const reduced = window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
        const tooltipCallbacks = {
            label(ctx) {
                const raw = indexAxis === "y" ? ctx.parsed.x : ctx.parsed.y;
                if (raw === null || raw === undefined) return "";
                const prefix = ctx.dataset.label ? `${ctx.dataset.label}: ` : "";
                return `${prefix}${formatChartTick(raw)}`;
            },
        };
        if (afterBody) tooltipCallbacks.afterBody = afterBody;
        return {
            responsive: true,
            maintainAspectRatio: false,
            animation: { duration: reduced ? 0 : 250 },
            interaction: { mode: indexAxis === "y" ? "y" : "index", intersect: false },
            plugins: {
                legend: {
                    display: showLegend,
                    align: "start",
                    labels: {
                        color: "#1d2732",
                        boxWidth: 14,
                        boxHeight: 10,
                        padding: 14,
                        font: { family: MONO_FONT, size: 11, weight: "600" },
                        sort: (a, b) => (a.datasetIndex ?? 0) - (b.datasetIndex ?? 0),
                    },
                },
                tooltip: {
                    backgroundColor: "#12243c",
                    borderColor: "rgba(90, 110, 125, 0.75)",
                    borderWidth: 1,
                    titleColor: "#e5f1fc",
                    bodyColor: "#dbeafe",
                    titleFont: { family: MONO_FONT, size: 12, weight: "700" },
                    bodyFont: { family: MONO_FONT, size: 11 },
                    cornerRadius: 2,
                    padding: 10,
                    boxPadding: 5,
                    callbacks: tooltipCallbacks,
                },
            },
        };
    }

    function paperSingleChartOptions({ indexAxis = "x", showLegend = true, integer = false, xTicks = {}, yTicks = {} } = {}) {
        const isHorizontal = indexAxis === "y";
        const base = paperChartBase({ indexAxis, showLegend });
        const catAxis = {
            grid: { display: false },
            border: { color: "rgba(79, 104, 126, 0.45)" },
            ticks: Object.assign(
                {
                    color: isHorizontal ? "#1d2732" : "#4c5d6a",
                    font: { family: MONO_FONT, size: 11, weight: isHorizontal ? "700" : "400" },
                    maxRotation: 0,
                },
                isHorizontal ? yTicks : xTicks
            ),
        };
        const valAxis = {
            beginAtZero: true,
            grace: "10%",
            border: { display: false },
            grid: { color: "rgba(57, 91, 116, 0.16)" },
            ticks: Object.assign(
                {
                    color: "#4c5d6a",
                    font: { family: MONO_FONT, size: 11 },
                    maxTicksLimit: 7,
                    precision: integer ? 0 : undefined,
                    callback: formatChartTick,
                },
                isHorizontal ? xTicks : yTicks
            ),
        };
        return Object.assign(base, {
            indexAxis,
            scales: isHorizontal ? { x: valAxis, y: catAxis } : { x: catAxis, y: valAxis },
        });
    }

    function paperDualAxisChartOptions(yLabel, y1Label, {
        yColor = ARCHIVAL_INK.blue,
        y1Color = ARCHIVAL_INK.stamp,
        yInteger = false,
        y1Integer = false,
        yGrace = "12%",
        y1Grace = "10%",
        afterBody = null,
    } = {}) {
        const base = paperChartBase({ showLegend: true, afterBody });
        const showAxisTitles = !(window.matchMedia && window.matchMedia("(max-width: 575.98px)").matches);
        return Object.assign(base, {
            scales: {
                x: {
                    grid: { display: false },
                    border: { color: "rgba(79, 104, 126, 0.45)" },
                    ticks: {
                        color: "#4c5d6a",
                        font: { family: MONO_FONT, size: 11 },
                        maxRotation: 0,
                        autoSkipPadding: 8,
                    },
                },
                y: {
                    type: "linear",
                    position: "left",
                    beginAtZero: true,
                    grace: yGrace,
                    border: { display: false },
                    title: { display: showAxisTitles, text: yLabel, color: yColor, font: { family: MONO_FONT, size: 11, weight: "700" } },
                    ticks: {
                        color: yColor,
                        font: { family: MONO_FONT, size: 11 },
                        maxTicksLimit: 7,
                        precision: yInteger ? 0 : undefined,
                        callback: formatChartTick,
                    },
                    grid: { color: "rgba(57, 91, 116, 0.16)" },
                },
                y1: {
                    type: "linear",
                    position: "right",
                    beginAtZero: true,
                    grace: y1Grace,
                    border: { display: false },
                    title: { display: showAxisTitles, text: y1Label, color: y1Color, font: { family: MONO_FONT, size: 11, weight: "700" } },
                    ticks: {
                        color: y1Color,
                        font: { family: MONO_FONT, size: 11 },
                        maxTicksLimit: 7,
                        precision: y1Integer ? 0 : undefined,
                        callback: formatChartTick,
                    },
                    grid: { drawOnChartArea: false },
                },
            },
        });
    }

    $(document).ready(init);
})();
