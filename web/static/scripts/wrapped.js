(function () {
    "use strict";

    const MONTHS_RU = ["Янв", "Фев", "Мар", "Апр", "Май", "Июн", "Июл", "Авг", "Сен", "Окт", "Ноя", "Дек"];
    const PALETTE = ["#38bdf8", "#fb7185", "#fbbf24", "#34d399", "#a78bfa", "#f97316", "#22d3ee", "#e879f9"];

    const state = {
        year: 2026,
        mode: "server", // "server" | "player"
        ckey: "",
        chars: [],
        discoveredChars: [],
        serverData: null,
        playerData: null,
        heatmapMode: "deaths",
        charts: {},
        nanomapImg: null,
    };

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

    function destroyChart(id) {
        if (state.charts[id]) {
            state.charts[id].destroy();
            delete state.charts[id];
        }
        const existing = Chart.getChart(id);
        if (existing) existing.destroy();
    }

    function makeChart(id, config) {
        destroyChart(id);
        const canvas = document.getElementById(id);
        if (!canvas) return null;
        state.charts[id] = new Chart(canvas.getContext("2d"), config);
        return state.charts[id];
    }

    function loadNanomap(cb) {
        if (state.nanomapImg && state.nanomapImg.complete) {
            cb(state.nanomapImg);
            return;
        }
        const img = new Image();
        img.onload = function () {
            state.nanomapImg = img;
            cb(img);
        };
        img.src = "/web/static/images/nanomap_exodus_1.png";
    }

    function updateUrl() {
        const params = new URLSearchParams();
        params.set("year", String(state.year));
        if (state.mode === "player") {
            if (state.ckey) params.set("ckey", state.ckey);
            if (state.chars.length > 0) params.set("chars", state.chars.join("|"));
        }
        const nextUrl = `/wrapped?${params.toString()}`;
        window.history.replaceState({}, "", nextUrl);
    }

    function setLoading(loading, errMsg) {
        $("#wrapped-status").toggleClass("d-none", !loading);
        if (errMsg) {
            $("#wrapped-error").text(errMsg).removeClass("d-none");
        } else {
            $("#wrapped-error").addClass("d-none");
        }
    }

    function syncModeButtons() {
        const isServer = state.mode === "server";
        $("#btn-mode-server").toggleClass("active", isServer);
        $("#btn-mode-player").toggleClass("active-syndie", !isServer);
        $("#player-search-panel").toggleClass("d-none", isServer);
        if (isServer) {
            $("#player-dashboard").addClass("d-none");
        } else {
            $("#server-dashboard").addClass("d-none");
        }
    }

    async function init() {
        const initYear = parseInt(rootEl.dataset.initialYear || "2026", 10);
        const urlParams = new URLSearchParams(window.location.search);
        state.year = parseInt(urlParams.get("year") || String(initYear), 10) || 2026;
        state.ckey = (urlParams.get("ckey") || rootEl.dataset.initialCkey || "").trim();
        const rawChars = (urlParams.get("chars") || rootEl.dataset.initialChars || "").trim();
        state.chars = rawChars ? rawChars.split("|").map(s => s.trim()).filter(Boolean) : [];
        if (state.ckey || state.chars.length > 0) {
            state.mode = "player";
        }

        bindEvents();
        await loadYears();
        syncModeButtons();

        if (state.mode === "player") {
            if (state.ckey) {
                $("#player-search-type").val("ckey");
                $("#player-search-input").val(state.ckey);
                await runPlayerLookup(state.ckey, state.chars);
            } else if (state.chars.length > 0) {
                $("#player-search-type").val("char");
                $("#player-search-input").val(state.chars[0]);
                await loadPlayerWrapped("", state.chars);
            }
        } else {
            await loadServerWrapped(state.year);
        }
    }

    async function loadYears() {
        try {
            const years = await $.getJSON("/api/wrapped/years");
            if (!Array.isArray(years) || years.length === 0) return;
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
        } catch (e) {
            console.error("Failed to load years:", e);
        }
    }

    function bindEvents() {
        $(document).on("click", ".wrapped-year-pill", async function () {
            const yr = parseInt($(this).data("year"), 10);
            if (!yr || yr === state.year) return;
            state.year = yr;
            $(".wrapped-year-pill").removeClass("active");
            $(this).addClass("active");
            $("#header-year-badge").text(yr);
            updateUrl();
            if (state.mode === "server") {
                await loadServerWrapped(yr);
            } else if (state.ckey) {
                await runPlayerLookup(state.ckey, []);
            } else if (state.chars.length > 0) {
                await loadPlayerWrapped("", state.chars);
            }
        });

        $("#btn-mode-server").on("click", async function () {
            state.mode = "server";
            syncModeButtons();
            updateUrl();
            await loadServerWrapped(state.year);
        });

        $("#btn-mode-player").on("click", function () {
            state.mode = "player";
            syncModeButtons();
            updateUrl();
            if (state.playerData) {
                $("#player-dashboard").removeClass("d-none");
                $("#poster-section, #btn-copy-share-link, #btn-jump-poster").removeClass("d-none");
                drawPoster();
            } else {
                $("#poster-section, #btn-copy-share-link, #btn-jump-poster").addClass("d-none");
            }
        });

        $("#player-search-type").on("change", function () {
            const mode = $(this).val();
            $("#char-search-dropdown").addClass("d-none").empty();
            if (mode === "ckey") {
                $("#player-search-label").text("Введите ckey (например: thelone, kristalniiork)");
                $("#player-search-input").attr("placeholder", "Введите ckey...");
            } else {
                $("#player-search-label").text("Введите имя персонажа (начните вводить для подсказки)");
                $("#player-search-input").attr("placeholder", "Имя персонажа...");
            }
        });

        $("#btn-load-player").on("click", triggerSearch);
        $("#player-search-input").on("keypress", function (e) {
            if (e.which === 13) {
                e.preventDefault();
                $("#char-search-dropdown").addClass("d-none");
                triggerSearch();
            }
        });

        // Autocomplete for character-only mode and extra peaceful character input
        setupCharAutocomplete("#player-search-input", "#char-search-dropdown", function (name) {
            if ($("#player-search-type").val() === "char") {
                $("#player-search-input").val(name);
                triggerSearch();
            }
        }, () => $("#player-search-type").val() === "char");

        setupCharAutocomplete("#add-extra-char-input", "#extra-char-dropdown", function (name) {
            $("#add-extra-char-input").val(name);
            addExtraCharacter(name);
        }, () => true);

        $("#btn-add-extra-char").on("click", function () {
            const val = $("#add-extra-char-input").val().trim();
            if (val) addExtraCharacter(val);
        });

        $(document).on("click", ".char-chip", function () {
            const idx = parseInt($(this).data("idx"), 10);
            if (isNaN(idx) || !state.discoveredChars[idx]) return;
            state.discoveredChars[idx].active = !state.discoveredChars[idx].active;
            renderCharChips();
        });

        $("#btn-recalc-chars").on("click", async function () {
            const chosen = state.discoveredChars.filter(c => c.active).map(c => c.name);
            state.chars = chosen;
            updateUrl();
            await loadPlayerWrapped(state.ckey, chosen);
        });

        $("#btn-hm-deaths").on("click", function () {
            state.heatmapMode = "deaths";
            $(this).addClass("btn-danger active").removeClass("btn-outline-danger");
            $("#btn-hm-explosions").removeClass("btn-warning active").addClass("btn-outline-warning");
            if (state.serverData) renderServerHeatmap(state.serverData.heatmap);
        });

        $("#btn-hm-explosions").on("click", function () {
            state.heatmapMode = "explosions";
            $(this).addClass("btn-warning active").removeClass("btn-outline-warning");
            $("#btn-hm-deaths").removeClass("btn-danger active").addClass("btn-outline-danger");
            if (state.serverData) renderServerHeatmap(state.serverData.heatmap);
        });

        $("#btn-download-poster").on("click", function () {
            const canvas = document.getElementById("wrapped-poster-canvas");
            if (!canvas) return;
            const link = document.createElement("a");
            const suffix = state.mode === "player" ? (state.ckey || state.chars[0] || "player") : "station";
            link.download = `tauceti-wrapped-${state.year}-${suffix}.png`;
            link.href = canvas.toDataURL("image/png");
            link.click();
        });

        $("#btn-copy-share-link").on("click", function () {
            const btn = $(this);
            navigator.clipboard.writeText(window.location.href).then(() => {
                const orig = btn.html();
                btn.html('<i class="fa-solid fa-check me-1"></i> Скопировано!');
                setTimeout(() => btn.html(orig), 1800);
            });
        });

        $(document).on("click", function (e) {
            if (!$(e.target).closest(".position-relative").length) {
                $(".autocomplete-list").addClass("d-none");
            }
        });
    }

    function setupCharAutocomplete(inputSel, dropSel, onPick, isEnabledFn) {
        let timer = null;
        $(inputSel).on("input", function () {
            if (!isEnabledFn()) {
                $(dropSel).addClass("d-none");
                return;
            }
            const q = $(this).val().trim();
            clearTimeout(timer);
            if (q.length < 2) {
                $(dropSel).addClass("d-none").empty();
                return;
            }
            timer = setTimeout(async () => {
                try {
                    const items = await $.getJSON(`/api/wrapped/${state.year}/search_character`, { q });
                    if (!Array.isArray(items) || items.length === 0) {
                        $(dropSel).addClass("d-none").empty();
                        return;
                    }
                    let html = "";
                    for (const it of items) {
                        html += `<div class="autocomplete-item" data-name="${esc(it.name)}">
                            <span>${esc(it.name)} <small class="text-muted">(${esc(it.top_role)})</small></span>
                            <span class="badge bg-primary">${it.shifts} смен</span>
                        </div>`;
                    }
                    $(dropSel).html(html).removeClass("d-none");
                } catch (e) {
                    $(dropSel).addClass("d-none");
                }
            }, 250);
        });

        $(dropSel).on("click", ".autocomplete-item", function () {
            const name = $(this).data("name");
            $(dropSel).addClass("d-none").empty();
            onPick(name);
        });
    }

    async function triggerSearch() {
        const searchType = $("#player-search-type").val();
        const val = $("#player-search-input").val().trim();
        if (!val) return;
        if (searchType === "ckey") {
            await runPlayerLookup(val, []);
        } else {
            state.ckey = "";
            state.chars = [val];
            state.discoveredChars = [{ name: val, shifts: null, active: true }];
            renderCharChips();
            $("#player-chars-bar").removeClass("d-none");
            updateUrl();
            await loadPlayerWrapped("", [val]);
        }
    }

    function addExtraCharacter(name) {
        const clean = name.trim();
        if (!clean) return;
        const existing = state.discoveredChars.find(c => c.name.toLowerCase() === clean.toLowerCase());
        if (existing) {
            existing.active = true;
        } else {
            state.discoveredChars.unshift({ name: clean, shifts: null, active: true, custom: true });
        }
        $("#add-extra-char-input").val("");
        $("#extra-char-dropdown").addClass("d-none");
        renderCharChips();
        $("#btn-recalc-chars").click();
    }

    async function runPlayerLookup(rawCkey, presetChars) {
        setLoading(true);
        $("#player-dashboard").addClass("d-none");
        try {
            const disc = await $.getJSON(`/api/wrapped/${state.year}/player/characters`, { ckey: rawCkey });
            state.ckey = disc.resolved_ckey || rawCkey;
            $("#player-search-input").val(state.ckey);

            const presetSet = new Set((presetChars || []).map(s => s.toLowerCase()));
            const hasPreset = presetSet.size > 0;
            state.discoveredChars = (disc.characters || []).map(ch => ({
                name: ch.name,
                shifts: ch.shifts_in_year,
                totalShifts: ch.total_shifts,
                active: hasPreset ? presetSet.has(ch.name.toLowerCase()) : ch.selected_by_default,
            }));

            // Include any preset chars not in discovered list
            for (const p of (presetChars || [])) {
                if (!state.discoveredChars.some(c => c.name.toLowerCase() === p.toLowerCase())) {
                    state.discoveredChars.unshift({ name: p, shifts: null, active: true, custom: true });
                }
            }

            state.chars = state.discoveredChars.filter(c => c.active).map(c => c.name);
            renderCharChips();
            $("#chars-bar-title").html(`Персонажи <b>${esc(state.ckey)}</b>:`);
            $("#player-chars-bar").removeClass("d-none");
            updateUrl();
            await loadPlayerWrapped(state.ckey, state.chars);
        } catch (xhr) {
            setLoading(false, xhr.responseJSON?.error || "Не удалось найти игрока с таким ckey.");
        }
    }

    function renderCharChips() {
        let html = "";
        state.discoveredChars.forEach((ch, idx) => {
            const cls = ch.active ? "active" : "";
            const badge = ch.shifts !== null && ch.shifts !== undefined
                ? `<span class="chip-count">${ch.shifts} смен</span>`
                : `<span class="chip-count">ручн.</span>`;
            html += `<span class="char-chip ${cls}" data-idx="${idx}">${esc(ch.name)} ${badge}</span>`;
        });
        if (!html) {
            html = `<span class="text-muted small">Связанных персонажей не найдено — добавьте мирного персонажа ниже.</span>`;
        }
        $("#player-chars-chips").html(html);
    }

    async function loadServerWrapped(year) {
        setLoading(true);
        $("#server-dashboard").addClass("d-none");
        try {
            const data = await $.getJSON(`/api/wrapped/${year}/server`);
            state.serverData = data;
            renderServerDashboard(data);
            setLoading(false);
            $("#server-dashboard").removeClass("d-none");
            $("#poster-section, #btn-copy-share-link, #btn-jump-poster").removeClass("d-none");
            drawPoster();
        } catch (xhr) {
            setLoading(false, xhr.responseJSON?.error || "Ошибка загрузки серверных итогов.");
        }
    }

    async function loadPlayerWrapped(ckey, chars) {
        setLoading(true);
        $("#player-dashboard").addClass("d-none");
        try {
            const params = {};
            if (ckey) params.ckey = ckey;
            if (chars && chars.length > 0) params.chars = chars.join("|");
            const data = await $.getJSON(`/api/wrapped/${state.year}/player`, params);
            state.playerData = data;
            renderPlayerDashboard(data);
            setLoading(false);
            $("#player-dashboard").removeClass("d-none");
            $("#poster-section, #btn-copy-share-link, #btn-jump-poster").removeClass("d-none");
            drawPoster();
        } catch (xhr) {
            setLoading(false, xhr.responseJSON?.error || "Ошибка загрузки личного досье.");
        }
    }

    // ==================== RENDER SERVER ====================
    function renderServerDashboard(d) {
        const ov = d.overview;
        $("#srv-total-rounds").text(fmtNum(ov.total_rounds));
        $("#srv-total-hours").text(`${fmtNum(ov.total_hours)} ч. в космосе · ср. ${ov.avg_duration_min} мин.`);
        $("#srv-total-crew").text(fmtNum(ov.total_crew_entries));
        const peakLink = ov.peak_crew_round.round_id
            ? `<a class="wrapped-link" href="/round/${ov.peak_crew_round.round_id}">#${ov.peak_crew_round.round_id}</a>`
            : "";
        $("#srv-peak-crew").html(`Ср. ${ov.avg_crew_per_round} · Пик: ${ov.peak_crew} чел. ${peakLink}`);
        $("#srv-survival-rate").text(`${ov.survival_rate}%`);
        $("#srv-escape-rate").text(`На шаттле эвакуировалось: ${ov.escape_rate}%`);

        $("#srv-longest-val").text(ov.longest_round.label || "—");
        const longLink = ov.longest_round.round_id
            ? `<a class="wrapped-link" href="/round/${ov.longest_round.round_id}">#${ov.longest_round.round_id}</a>`
            : "";
        $("#srv-longest-sub").html(`${longLink} ${esc(ov.longest_round.sub_text)}`);

        // Monthly chart
        makeChart("chart-srv-monthly", {
            type: "bar",
            data: {
                labels: d.monthly_activity.map(m => MONTHS_RU[m.month - 1]),
                datasets: [
                    {
                        label: "Раундов",
                        data: d.monthly_activity.map(m => m.rounds),
                        backgroundColor: "rgba(56, 189, 248, 0.55)",
                        borderColor: "#38bdf8",
                        borderWidth: 1,
                        yAxisID: "y",
                    },
                    {
                        label: "Средний экипаж",
                        data: d.monthly_activity.map(m => m.avg_crew),
                        type: "line",
                        borderColor: "#fbbf24",
                        backgroundColor: "rgba(251, 191, 36, 0.2)",
                        tension: 0.3,
                        yAxisID: "y1",
                    }
                ]
            },
            options: darkDualAxisChartOptions("Раунды", "Ср. экипаж"),
        });

        // Hourly chart
        makeChart("chart-srv-hourly", {
            type: "bar",
            data: {
                labels: d.hourly_activity.map(h => `${String(h.hour).padStart(2, "0")}:00`),
                datasets: [{
                    label: "Ср. экипаж за смену",
                    data: d.hourly_activity.map(h => h.avg_crew),
                    backgroundColor: "rgba(52, 211, 153, 0.6)",
                    borderColor: "#34d399",
                    borderWidth: 1,
                }]
            },
            options: darkSingleChartOptions(),
        });

        // Servers
        let srvHtml = "";
        const totalRounds = ov.total_rounds || 1;
        for (const s of (d.servers || [])) {
            const pct = Math.round(s.count * 100 / totalRounds);
            srvHtml += `<div class="mb-2">
                <div class="d-flex justify-content-between small"><span>${esc(s.name)}</span><span><b>${fmtNum(s.count)}</b> (${pct}%)</span></div>
                <div class="progress wrapped-progress"><div class="progress-bar bg-info" style="width:${pct}%"></div></div>
            </div>`;
        }
        $("#srv-servers-list").html(srvHtml || '<div class="text-muted small">Нет данных</div>');

        renderSimpleRankTable("#srv-maps-table", ["Карта", "Смен"], d.top_maps || []);
        renderSimpleRankTable("#srv-modes-table", ["Режим", "Раундов"], d.top_modes || []);

        // Chronicles
        if (d.chronicles && d.chronicles.length > 0) {
            let chHtml = "";
            for (const c of d.chronicles) {
                chHtml += `<div class="small mb-1"><span class="badge bg-info text-dark me-1">${esc(c.date)}</span> ${esc(c.event)}</div>`;
            }
            $("#srv-chronicles-list").html(chHtml);
        } else {
            $("#srv-chronicles-list").html('<div class="text-muted small">В таблице chronicles для этого года записей нет.</div>');
        }

        const topDept = (d.hall_of_fame.departments || [])[0];
        const topSpec = (d.hall_of_fame.species || [])[0];
        $("#srv-depts-summary").html(
            `<div>Лидер отделов: <b class="text-info">${esc(topDept?.name || "—")}</b> (${fmtNum(topDept?.count || 0)})</div>` +
            `<div>Самая частая раса: <b class="text-info">${esc(topSpec?.name || "—")}</b> (${fmtNum(topSpec?.count || 0)})</div>`
        );

        // Chaos & Economy grid
        const ce = d.chaos_and_economy;
        const chaosCards = [
            { icon: "fa-radiation text-danger", val: ce.nuked_count, lbl: "Ядерных взрывов" },
            { icon: "fa-eye text-danger", val: ce.narsie_count, lbl: "Призывов Нар-Си" },
            { icon: "fa-skull text-light", val: ce.total_deaths, lbl: `Смертей (суицидов: ${fmtNum(ce.suicides_count)})` },
            { icon: "fa-bomb text-warning", val: ce.explosions_count, lbl: `Взрывов (ЭМИ: ${fmtNum(ce.emps_count)})` },
            { icon: "fa-gem text-info", val: ce.ore_mined, lbl: "Добыто руды" },
            { icon: "fa-utensils text-success", val: ce.food_eaten, lbl: `Съедено еды (блюд: ${fmtNum(ce.meals_cooked)})` },
            { icon: "fa-masks-theater text-pink", val: ce.clown_abuse, lbl: "Индекс буллинга клоуна" },
            { icon: "fa-award text-warning", val: ce.medals_awarded + ce.achievements_got, lbl: `Медалей (${ce.medals_awarded}) + Ачивок (${ce.achievements_got})` },
        ];
        let chaosHtml = "";
        for (const c of chaosCards) {
            chaosHtml += `<div class="col-6 col-md-3">
                <div class="nt-card py-2 px-3">
                    <div class="small text-muted"><i class="fa-solid ${c.icon} me-1"></i>${esc(c.lbl)}</div>
                    <div class="fs-4 fw-bold text-white mt-1">${fmtNum(c.val)}</div>
                </div>
            </div>`;
        }
        $("#srv-chaos-grid").html(chaosHtml);

        // Heatmap
        $("#hm-deaths-cnt").text(fmtNum(d.heatmap.total_box_deaths));
        $("#hm-exp-cnt").text(fmtNum(d.heatmap.total_box_explodes));
        if (d.heatmap.deadliest_tile && d.heatmap.deadliest_tile.count > 0) {
            const dt = d.heatmap.deadliest_tile;
            $("#hm-deadliest-info").text(`Самая смертоносная точка: (${dt.x}, ${dt.y}) — ${dt.count} смертей`);
        } else {
            $("#hm-deadliest-info").text("");
        }
        renderServerHeatmap(d.heatmap);

        // Syndicate & Cult Meta
        renderAntagTable("#srv-factions-table", "Фракция", d.antag_meta.team_factions || []);
        renderAntagTable("#srv-solo-table", "Роль", d.antag_meta.solo_roles || []);
        renderPurchaseTable("#srv-uplink-table", "Предмет", d.antag_meta.top_uplink_items || []);

        const renderMiniList = (sel, items) => {
            if (!items || items.length === 0) {
                $(sel).html('<span class="text-muted">Нет данных</span>');
                return;
            }
            $(sel).html(items.map(i =>
                `<div class="d-flex justify-content-between border-bottom border-danger border-opacity-25 py-1">
                    <span>${esc(i.name)}</span>
                    <span class="text-warning">${i.count} <small class="text-muted">(${i.winrate}%)</small></span>
                </div>`
            ).join(""));
        };
        renderMiniList("#srv-ling-list", d.antag_meta.top_ling_powers);
        renderMiniList("#srv-wizard-list", d.antag_meta.top_wizard_spells);

        const cult = d.antag_meta.cult;
        let cultHtml = `
            <div class="row g-2 mb-2 text-center">
                <div class="col-4"><div class="p-1 bg-dark bg-opacity-50 rounded"><div class="fw-bold text-danger">${fmtNum(cult.rounds)}</div><div class="text-muted" style="font-size:0.75rem">культов</div></div></div>
                <div class="col-4"><div class="p-1 bg-dark bg-opacity-50 rounded"><div class="fw-bold text-warning">${fmtNum(cult.converted)}</div><div class="text-muted" style="font-size:0.75rem">обращено</div></div></div>
                <div class="col-4"><div class="p-1 bg-dark bg-opacity-50 rounded"><div class="fw-bold text-light">${fmtNum(cult.runes_drawn)}</div><div class="text-muted" style="font-size:0.75rem">рун</div></div></div>
            </div>
            <div class="mb-2">Жертв: <b>${fmtNum(cult.sacrificed)}</b> · Нар-Си: <b>${cult.narsie_summons}</b> · Банан. ритуалов: <b>${cult.banana_rituals}</b></div>
            <div class="text-muted mb-1">Популярные ритуалы:</div>
            ${(cult.top_rites || []).map(r => `<span class="badge bg-danger bg-opacity-50 me-1 mb-1">${esc(r.name)}: ${r.count}</span>`).join("")}
            <div class="text-muted mt-2 mb-1">Топ аспектов:</div>
            ${(cult.top_aspects || []).map(a => `<span class="badge bg-dark border border-danger me-1 mb-1">${esc(a.name)}: ${a.count}</span>`).join("")}
        `;
        $("#srv-cult-summary").html(cultHtml);

        // Hall of Fame
        const hof = d.hall_of_fame;
        renderSimpleRankTable("#srv-hof-workaholics", ["Персонаж", "Смен"], hof.top_workaholics || []);
        renderSimpleRankTable("#srv-hof-victims", ["Персонаж", "Смертей"], hof.top_victims || []);
        renderSimpleRankTable("#srv-hof-killers", ["Убийца", "Жертв"], hof.top_killers || []);
        renderAntagTable("#srv-hof-best-antags", "Ckey", hof.best_winrate_ckeys || []);

        const rShift = hof.richest_shift;
        const dShift = hof.most_damaged;
        $("#srv-rich-dmg-records").html(`
            <h6 class="text-warning mb-2"><i class="fa-solid fa-crown me-1"></i>Рекорды смены</h6>
            <div class="mb-2 p-2 rounded bg-dark bg-opacity-50">
                <div class="small text-muted">Самый богатый сотрудник</div>
                <div class="fs-5 fw-bold text-success">${esc(rShift.label || "—")}
                    ${rShift.round_id ? `<a class="small wrapped-link ms-2" href="/round/${rShift.round_id}">#${rShift.round_id}</a>` : ""}
                </div>
                <div class="small">${esc(rShift.sub_text || "Нет данных")}</div>
            </div>
            <div class="p-2 rounded bg-dark bg-opacity-50">
                <div class="small text-muted">Главная «губка для урона»</div>
                <div class="fs-5 fw-bold text-danger">${esc(dShift.label || "—")}
                    ${dShift.round_id ? `<a class="small wrapped-link ms-2" href="/round/${dShift.round_id}">#${dShift.round_id}</a>` : ""}
                </div>
                <div class="small">${esc(dShift.sub_text || "Нет данных")}</div>
            </div>
        `);

        makeChart("chart-srv-species", {
            type: "doughnut",
            data: {
                labels: (hof.species || []).map(s => s.name),
                datasets: [{ data: (hof.species || []).map(s => s.count), backgroundColor: PALETTE, borderWidth: 0 }]
            },
            options: darkDoughnutOptions("Расы"),
        });

        makeChart("chart-srv-depts", {
            type: "doughnut",
            data: {
                labels: (hof.departments || []).map(s => s.name),
                datasets: [{ data: (hof.departments || []).map(s => s.count), backgroundColor: PALETTE, borderWidth: 0 }]
            },
            options: darkDoughnutOptions("Отделы"),
        });

        // Last Phrases
        $("#srv-last-phrases").html((hof.last_phrases || []).map(q =>
            `<div class="quote-card">
                <div class="fst-italic text-white">«${esc(q.text)}»</div>
                <div class="small text-muted mt-1">— <b>${esc(q.author)}</b> (${esc(q.role)}),
                    <a class="wrapped-link" href="/round/${q.round_id}">#${q.round_id}</a> (${esc(q.date)})
                </div>
            </div>`
        ).join("") || '<div class="text-muted small">Нет данных</div>');

        // Medals & Achievements
        let maHtml = "";
        for (const m of (hof.medals || [])) {
            maHtml += `<div class="quote-card" style="border-left-color:#fbd814;">
                <div><span class="badge bg-warning text-dark me-1">Медаль</span> <b>${esc(m.title)}</b> → ${esc(m.target_name)}</div>
                <div class="small text-light opacity-75 mt-1">${esc(m.reason)}</div>
                <div class="small text-muted">От: ${esc(m.parent_name || "ЦК")} · <a class="wrapped-link" href="/round/${m.round_id}">#${m.round_id}</a></div>
            </div>`;
        }
        for (const a of (hof.achievements || []).slice(0, 4)) {
            maHtml += `<div class="quote-card" style="border-left-color:#38bdf8;">
                <div><span class="badge bg-info text-dark me-1">Ачивка</span> <b>${esc(a.title)}</b> (${esc(a.recipient)})</div>
                <div class="small text-light opacity-75 mt-1">${esc(a.reason)}</div>
            </div>`;
        }
        $("#srv-medals-achievements").html(maHtml || '<div class="text-muted small">Нет данных</div>');
    }

    function renderServerHeatmap(hm) {
        const canvas = document.getElementById("srv-heatmap-canvas");
        if (!canvas) return;
        const ctx = canvas.getContext("2d");
        const pts = state.heatmapMode === "deaths" ? (hm.death_points || []) : (hm.explosion_points || []);
        loadNanomap(img => {
            ctx.clearRect(0, 0, 1024, 1024);
            ctx.drawImage(img, 0, 0, 1024, 1024);
            ctx.fillStyle = "rgba(5, 10, 18, 0.32)";
            ctx.fillRect(0, 0, 1024, 1024);

            if (pts.length === 0) return;
            const maxCnt = Math.max(...pts.map(p => p.count), 1);
            const logMax = Math.log(maxCnt + 1);
            for (const p of pts) {
                const px = p.x * 4 - 5;
                const py = 1025 - p.y * 4;
                const ratio = Math.sqrt(Math.log(p.count + 1) / logMax);
                const hue = state.heatmapMode === "deaths" ? (220 - 220 * ratio) : (55 - 55 * ratio);
                const radius = 5 + ratio * 7;
                ctx.fillStyle = `hsla(${hue}, 100%, 52%, ${0.35 + ratio * 0.5})`;
                ctx.beginPath();
                ctx.arc(px, py, radius, 0, Math.PI * 2);
                ctx.fill();
            }
        });
    }

    // ==================== RENDER PLAYER ====================
    function renderPlayerDashboard(d) {
        const arch = d.archetype;
        const themeClass = `archetype-${arch.theme || "nt"}`;
        $("#plr-archetype-banner").attr("class", `archetype-banner ${themeClass}`);
        const idParts = [];
        if (d.ckey) idParts.push(`ckey: ${d.ckey}`);
        if (d.characters && d.characters.length > 0) idParts.push(`Персонажи: ${d.characters.slice(0, 4).join(", ")}${d.characters.length > 4 ? "…" : ""}`);
        $("#plr-identity-line").text(idParts.join(" · ") || "Личное дело");
        $("#plr-archetype-title").text(arch.title);
        $("#plr-archetype-sub").text(arch.subtitle);
        $("#plr-archetype-desc").text(arch.description);
        $("#plr-archetype-icon").attr("class", `fa-solid ${arch.icon || "fa-rocket"}`);
        $("#plr-mmr-badge").html(d.mmr ? `<span class="badge bg-dark border border-info">MMR: ${d.mmr}</span>` : "");

        // KPI
        $("#plr-total-shifts").text(fmtNum(d.crew.total_shifts));
        $("#plr-active-days").text(`${fmtNum(d.crew.active_days)} активных дней · ${esc(d.crew.favorite_map || "—")}`);
        $("#plr-survival").text(`${d.crew.survival_rate}%`);
        $("#plr-deaths-sub").text(`Смертей: ${fmtNum(d.deaths.total_deaths)} (суицидов: ${d.deaths.suicides})`);
        $("#plr-antag-rounds").text(fmtNum(d.antag.antag_rounds));
        const deltaSign = d.antag.year_mmr_delta >= 0 ? "+" : "";
        $("#plr-antag-winrate").text(`WR: ${d.antag.winrate}% · ΔMMR: ${deltaSign}${d.antag.year_mmr_delta}`);
        $("#plr-targeted-count").text(fmtNum(d.targeted.times_targeted));
        $("#plr-targeted-surv").text(`Пережито: ${d.targeted.survived_target} (${d.targeted.survival_pct}%)`);

        // Monthly chart
        makeChart("chart-plr-monthly", {
            type: "bar",
            data: {
                labels: d.crew.monthly.map(m => MONTHS_RU[m.month - 1]),
                datasets: [
                    { label: "Смены за экипаж", data: d.crew.monthly.map(m => m.crew_shifts), backgroundColor: "rgba(56, 189, 248, 0.65)" },
                    { label: "Роли антагониста", data: d.crew.monthly.map(m => m.antag_rounds), backgroundColor: "rgba(239, 68, 68, 0.75)" },
                    { label: "Смерти", data: d.crew.monthly.map(m => m.deaths), type: "line", borderColor: "#00c5bd", tension: 0.3 },
                ]
            },
            options: darkSingleChartOptions(),
        });

        // Departments & Jobs
        makeChart("chart-plr-depts", {
            type: "doughnut",
            data: {
                labels: (d.crew.departments || []).map(x => x.name),
                datasets: [{ data: (d.crew.departments || []).map(x => x.count), backgroundColor: PALETTE, borderWidth: 0 }]
            },
            options: darkDoughnutOptions("Отделы"),
        });
        renderSimpleRankTable("#plr-jobs-table", ["Должность", "Смен"], d.crew.top_jobs || []);

        // Habits & Leave Profile
        const lp = d.crew.leave_profile;
        $("#plr-habits-box").html(`
            <div class="row g-2 mb-2">
                <div class="col-6">Любимая карта: <b class="text-info">${esc(d.crew.favorite_map || "—")}</b></div>
                <div class="col-6">Прайм-тайм: <b class="text-info">${esc(d.crew.favorite_daytime || "—")}</b></div>
                <div class="col-6">Любимая раса: <b class="text-info">${esc(d.crew.favorite_species || "—")}</b></div>
                <div class="col-6">Анонсов/факсов: <b class="text-info">${fmtNum(d.crew.announces_count)}</b></div>
            </div>
            <div class="border-top border-secondary pt-2 mt-2">
                <div class="text-muted mb-1">Как заканчивались смены:</div>
                <div class="d-flex flex-wrap gap-2">
                    <span class="badge bg-success">До конца / эвак: ${lp.stayed_until_end}</span>
                    <span class="badge bg-info text-dark">Криопод: ${lp.cryopod}</span>
                    <span class="badge bg-secondary">Гост в крио: ${lp.ghosted_in_cryo}</span>
                    <span class="badge bg-warning text-dark">Гост: ${lp.ghosted}</span>
                    <span class="badge bg-danger">Дисконнект: ${lp.disconnected}</span>
                    <span class="badge bg-dark border border-warning text-warning">Ранних ливов: ${lp.early_leaver_count}</span>
                </div>
            </div>
            ${(d.crew.richest_count > 0 || d.crew.most_damaged_count > 0) ? `
            <div class="border-top border-secondary pt-2 mt-2">
                ${d.crew.richest_count > 0 ? `<div>💰 Богатейший смены: <b>${d.crew.richest_count}</b> раз (рекорд ${Math.round(d.crew.best_cash)}$)</div>` : ""}
                ${d.crew.most_damaged_count > 0 ? `<div>🩹 Самый избитый смены: <b>${d.crew.most_damaged_count}</b> раз (макс. ${d.crew.worst_damage} урона)</div>` : ""}
            </div>` : ""}
        `);

        // Targeted & Awards
        let taHtml = "";
        if (d.targeted.times_targeted > 0) {
            taHtml += `<div class="mb-2">На ваших персонажей за год выдано <b>${d.targeted.times_targeted}</b> контрактов:</div>`;
            taHtml += `<div class="mb-2">${(d.targeted.objective_types || []).map(o => `<span class="badge bg-dark border border-warning me-1">${esc(o.name)}: ${o.count}</span>`).join("")}</div>`;
        } else {
            taHtml += `<div class="text-muted mb-2">Антагонисты не брали ваших персонажей в цели (или нет данных по персонажам).</div>`;
        }
        taHtml += `<div class="border-top border-warning border-opacity-25 pt-2">
            <div>Медалей за год: <b>${(d.targeted.medals || []).length}</b> · Ачивок за год: <b>${(d.targeted.achievements || []).length}</b></div>`;
        for (const m of (d.targeted.medals || []).slice(0, 3)) {
            taHtml += `<div class="mt-1">🏅 <b>${esc(m.title)}</b> — ${esc(m.reason)} (<a class="wrapped-link" href="/round/${m.round_id}">#${m.round_id}</a>)</div>`;
        }
        for (const a of (d.targeted.achievements || []).slice(0, 3)) {
            taHtml += `<div class="mt-1">⭐ <b>${esc(a.title)}</b> — ${esc(a.reason)} (<a class="wrapped-link" href="/round/${a.round_id}">#${a.round_id}</a>)</div>`;
        }
        taHtml += `</div>`;
        $("#plr-targeted-awards-box").html(taHtml);

        // Damage Breakdown
        const dmg = d.deaths.damage;
        $("#plr-main-cause").text(`Главная причина: ${d.deaths.main_cause}`);
        makeChart("chart-plr-damage", {
            type: "bar",
            data: {
                labels: ["Brute", "Fire", "Toxin", "Oxy", "Brain", "Clone"],
                datasets: [{
                    label: "Суммарный урон",
                    data: [dmg.brute, dmg.fire, dmg.toxin, dmg.oxy, dmg.brain, dmg.clone],
                    backgroundColor: ["#ef4444", "#f97316", "#22c55e", "#38bdf8", "#a855f7", "#eab308"],
                }]
            },
            options: Object.assign(darkSingleChartOptions(), { indexAxis: "y" }),
        });

        // Nemesis & Last Phrases
        renderSimpleRankTable("#plr-nemesis-table", ["Убийца", "Раз"], d.deaths.top_nemesis || []);
        $("#plr-last-phrases").html((d.deaths.last_phrases || []).slice(0, 4).map(q =>
            `<div class="quote-card medbay-quote">
                <div class="fst-italic text-white">«${esc(q.text)}»</div>
                <div class="small text-muted">${esc(q.author)} (${esc(q.role)}) · <a class="wrapped-link" href="/round/${q.round_id}">#${q.round_id}</a></div>
            </div>`
        ).join("") || '<div class="text-muted small">Предсмертных фраз не найдено.</div>');

        // Personal Death Map
        renderPlayerDeathMap(d.deaths.death_points || []);

        // Syndicate Dossier
        if (d.has_antag_data) {
            const a = d.antag;
            const sign = a.year_mmr_delta >= 0 ? "+" : "";
            $("#plr-antag-summary").html(`
                <div class="mb-2">Уникальных раундов: <b class="fs-5 text-white">${a.antag_rounds}</b></div>
                <div class="mb-2">Побед: <b class="text-success">${a.wins}</b> · Винрейт: <b class="text-warning">${a.winrate}%</b></div>
                <div class="mb-2">Дельта MMR за год: <b class="${a.year_mmr_delta >= 0 ? "text-success" : "text-danger"}">${sign}${a.year_mmr_delta}</b></div>
                <div class="mb-2">Целей выполнено: <b>${a.completed_objectives} / ${a.total_objectives}</b> (${a.objective_rate}%)</div>
                <div class="mb-2">Потрачено ТК в Аплинке: <b class="text-danger">${fmtNum(a.total_tc_spent)} TC</b></div>
                ${a.ling_victims > 0 ? `<div>Поглощено жертв генокрадом: <b class="text-warning">${a.ling_victims}</b></div>` : ""}
            `);
            renderAntagTable("#plr-antag-roles-table", "Роль", a.top_roles || []);

            let gearHtml = "";
            if (a.top_uplink_items && a.top_uplink_items.length > 0) {
                gearHtml += `<div class="text-muted mb-1">Аплинк:</div>`;
                gearHtml += a.top_uplink_items.map(u => `<div class="d-flex justify-content-between py-1 border-bottom border-danger border-opacity-25"><span>${esc(u.name)}</span><span><b>${u.count}x</b> (${u.winrate}%)</span></div>`).join("");
            }
            if (a.top_ling_powers && a.top_ling_powers.length > 0) {
                gearHtml += `<div class="text-muted mt-2 mb-1">Гены:</div>`;
                gearHtml += a.top_ling_powers.map(u => `<span class="badge bg-danger bg-opacity-50 me-1 mb-1">${esc(u.name)} (${u.count})</span>`).join("");
            }
            if (a.top_wizard_spells && a.top_wizard_spells.length > 0) {
                gearHtml += `<div class="text-muted mt-2 mb-1">Магия:</div>`;
                gearHtml += a.top_wizard_spells.map(u => `<span class="badge bg-dark border border-danger me-1 mb-1">${esc(u.name)} (${u.count})</span>`).join("");
            }
            $("#plr-antag-gear-box").html(gearHtml || '<div class="text-muted">Закупов в этом году не зафиксировано.</div>');
        } else {
            $("#plr-antag-summary").html('<div class="text-success fw-bold">Чист перед NanoTrasen!</div><div class="text-muted mt-1">В этом году раундов на ролях антагониста не найдено.</div>');
            $("#plr-antag-roles-table").html("");
            $("#plr-antag-gear-box").html('<div class="text-muted">Аплинк ни разу не открывался.</div>');
        }
    }

    function renderPlayerDeathMap(pts) {
        const canvas = document.getElementById("plr-deathmap-canvas");
        if (!canvas) return;
        const ctx = canvas.getContext("2d");
        loadNanomap(img => {
            ctx.clearRect(0, 0, 1024, 1024);
            ctx.drawImage(img, 0, 0, 1024, 1024);
            ctx.fillStyle = "rgba(5, 10, 18, 0.38)";
            ctx.fillRect(0, 0, 1024, 1024);
            for (const p of pts) {
                const px = p.x * 4 - 5;
                const py = 1025 - p.y * 4;
                const r = 10 + Math.min(p.count, 5) * 3;
                ctx.strokeStyle = "#00f0ff";
                ctx.lineWidth = 3;
                ctx.fillStyle = "rgba(239, 68, 68, 0.78)";
                ctx.beginPath();
                ctx.arc(px, py, r, 0, Math.PI * 2);
                ctx.fill();
                ctx.stroke();
            }
            if (pts.length === 0) {
                ctx.fillStyle = "rgba(255,255,255,0.8)";
                ctx.font = "bold 28px sans-serif";
                ctx.textAlign = "center";
                ctx.fillText("Нет зафиксированных смертей на Box Station", 512, 512);
            }
        });
    }

    // ==================== POSTER CANVAS (1200x630) ====================
    function drawPoster() {
        const canvas = document.getElementById("wrapped-poster-canvas");
        if (!canvas) return;
        const ctx = canvas.getContext("2d");
        const isPlayer = state.mode === "player" && state.playerData;

        // Background
        const bgGrad = ctx.createLinearGradient(0, 0, 1200, 630);
        if (isPlayer && state.playerData.archetype.theme === "syndicate") {
            bgGrad.addColorStop(0, "#3b0505");
            bgGrad.addColorStop(1, "#120306");
        } else {
            bgGrad.addColorStop(0, "#0d1b31");
            bgGrad.addColorStop(1, "#070c17");
        }
        ctx.fillStyle = bgGrad;
        ctx.fillRect(0, 0, 1200, 630);

        // Border accent
        ctx.strokeStyle = isPlayer && state.playerData.archetype.theme === "syndicate" ? "#ef4444" : "#38bdf8";
        ctx.lineWidth = 4;
        ctx.strokeRect(20, 20, 1160, 590);

        // Header
        ctx.fillStyle = "#93c5fd";
        ctx.font = "bold 22px Verdana, sans-serif";
        ctx.textAlign = "left";
        ctx.fillText(`TAU CETI STATION · ИТОГИ ${state.year} ГОДА`, 55, 72);

        if (!isPlayer && state.serverData) {
            const d = state.serverData;
            ctx.fillStyle = "#ffffff";
            ctx.font = "bold 44px Verdana, sans-serif";
            ctx.fillText("ХРОНИКА СТАНЦИИ", 55, 130);

            const cards = [
                { k: "СМЕН ЗА ГОД", v: fmtNum(d.overview.total_rounds), s: `${fmtNum(d.overview.total_hours)} ч. в космосе` },
                { k: "ВЫХОДОВ ЭКИПАЖА", v: fmtNum(d.overview.total_crew_entries), s: `Пик: ${d.overview.peak_crew} чел.` },
                { k: "СМЕРТЕЙ / ЯДЕРОК", v: `${fmtNum(d.chaos_and_economy.total_deaths)} / ${d.chaos_and_economy.nuked_count}`, s: `Нар-Си: ${d.chaos_and_economy.narsie_count}` },
                { k: "БУЛЛИНГ КЛОУНА", v: fmtNum(d.chaos_and_economy.clown_abuse), s: `Руды: ${fmtNum(d.chaos_and_economy.ore_mined)}` },
            ];
            drawPosterCards(ctx, cards, 55, 175);

            const topMode = (d.top_modes || [])[0];
            const topUplink = (d.antag_meta.top_uplink_items || [])[0];
            const topHero = (d.hall_of_fame.top_workaholics || [])[0];
            ctx.fillStyle = "#cbd5e1";
            ctx.font = "22px Verdana, sans-serif";
            ctx.fillText(`Главный режим: ${topMode ? `${topMode.name} (${topMode.count})` : "—"}`, 55, 455);
            ctx.fillText(`Хит Аплинка: ${topUplink ? `${topUplink.name} (${topUplink.count}x)` : "—"}`, 55, 495);
            ctx.fillText(`Главный работяга: ${topHero ? `${topHero.name} (${topHero.count} смен)` : "—"}`, 55, 535);
        } else if (isPlayer) {
            const d = state.playerData;
            const titleId = d.ckey ? d.ckey.toUpperCase() : (d.characters[0] || "СОТРУДНИК");
            ctx.fillStyle = "#ffffff";
            ctx.font = "bold 40px Verdana, sans-serif";
            ctx.fillText(`${titleId} — ${d.archetype.title}`, 55, 128, 1080);

            ctx.fillStyle = "#fbbf24";
            ctx.font = "20px Verdana, sans-serif";
            ctx.fillText(d.archetype.subtitle, 55, 162, 1080);

            const cards = [
                { k: "СМЕН ЗА ЭКИПАЖ", v: fmtNum(d.crew.total_shifts), s: `${d.crew.active_days} активных дней` },
                { k: "ВЫЖИВАЕМОСТЬ", v: `${d.crew.survival_rate}%`, s: `Смертей: ${d.deaths.total_deaths}` },
                { k: "АНТАГ-РАУНДОВ", v: fmtNum(d.antag.antag_rounds), s: `Винрейт: ${d.antag.winrate}%` },
                { k: "ЦЕЛЬЮ СИНДИКАТА", v: fmtNum(d.targeted.times_targeted), s: `Пережито: ${d.targeted.survival_pct}%` },
            ];
            drawPosterCards(ctx, cards, 55, 195);

            const favJob = (d.crew.top_jobs || [])[0];
            const nemesis = (d.deaths.top_nemesis || [])[0];
            const favBuy = (d.antag.top_uplink_items || [])[0];
            ctx.fillStyle = "#e2e8f0";
            ctx.font = "21px Verdana, sans-serif";
            ctx.fillText(`Главная должность: ${favJob ? `${favJob.name} (${favJob.count})` : "—"} · Карта: ${d.crew.favorite_map || "—"}`, 55, 465, 1080);
            ctx.fillText(`Главный Немезис: ${nemesis ? `${nemesis.name} (${nemesis.count}x)` : "Нет"} · Причина: ${d.deaths.main_cause}`, 55, 505, 1080);
            ctx.fillText(`Любимое в Аплинке: ${favBuy ? `${favBuy.name} (${favBuy.count}x)` : "Не покупал"} · ТК потрачено: ${d.antag.total_tc_spent}`, 55, 545, 1080);
        }

        ctx.fillStyle = "#64748b";
        ctx.font = "16px Verdana, sans-serif";
        ctx.textAlign = "right";
        ctx.fillText("ssstatistics · ProjectTau /wrapped", 1145, 585);
    }

    function drawPosterCards(ctx, cards, startX, y) {
        const w = 258, h = 195, gap = 24;
        cards.forEach((c, idx) => {
            const x = startX + idx * (w + gap);
            ctx.fillStyle = "rgba(15, 23, 42, 0.85)";
            ctx.fillRect(x, y, w, h);
            ctx.strokeStyle = "rgba(56, 189, 248, 0.45)";
            ctx.lineWidth = 2;
            ctx.strokeRect(x, y, w, h);

            ctx.fillStyle = "#94a3b8";
            ctx.font = "bold 15px Verdana, sans-serif";
            ctx.textAlign = "left";
            ctx.fillText(c.k, x + 18, y + 36);

            ctx.fillStyle = "#ffffff";
            ctx.font = "bold 42px Verdana, sans-serif";
            ctx.fillText(c.v, x + 18, y + 108, w - 32);

            ctx.fillStyle = "#38bdf8";
            ctx.font = "17px Verdana, sans-serif";
            ctx.fillText(c.s, x + 18, y + 158, w - 32);
        });
    }

    // ==================== TABLE & CHART HELPERS ====================
    function renderSimpleRankTable(sel, headers, rows) {
        if (!rows || rows.length === 0) {
            $(sel).html('<tbody><tr><td class="text-muted">Нет данных</td></tr></tbody>');
            return;
        }
        let html = `<thead><tr><th>#</th><th>${esc(headers[0])}</th><th class="text-end">${esc(headers[1])}</th></tr></thead><tbody>`;
        rows.forEach((r, idx) => {
            html += `<tr><td class="text-muted">${idx + 1}</td><td>${esc(r.name)}</td><td class="text-end fw-bold">${fmtNum(r.count)}</td></tr>`;
        });
        html += "</tbody>";
        $(sel).html(html);
    }

    function renderAntagTable(sel, colName, rows) {
        if (!rows || rows.length === 0) {
            $(sel).html('<tbody><tr><td class="text-muted">Нет данных</td></tr></tbody>');
            return;
        }
        let html = `<thead><tr><th>${esc(colName)}</th><th class="text-end">Игр</th><th class="text-end">Побед</th><th class="text-end">WR</th></tr></thead><tbody>`;
        for (const r of rows) {
            const cls = r.winrate >= 60 ? "text-success" : (r.winrate < 35 ? "text-danger" : "text-warning");
            html += `<tr>
                <td>${esc(r.name)}</td>
                <td class="text-end">${fmtNum(r.count)}</td>
                <td class="text-end">${fmtNum(r.wins)}</td>
                <td class="text-end fw-bold ${cls}">${r.winrate}%</td>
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
        let html = `<thead><tr><th>${esc(colName)}</th><th class="text-end">Раз</th><th class="text-end">WR</th></tr></thead><tbody>`;
        for (const r of rows) {
            html += `<tr><td>${esc(r.name)}</td><td class="text-end">${fmtNum(r.count)}</td><td class="text-end text-warning">${r.winrate}%</td></tr>`;
        }
        html += "</tbody>";
        $(sel).html(html);
    }

    function darkSingleChartOptions() {
        return {
            responsive: true,
            maintainAspectRatio: false,
            plugins: { legend: { labels: { color: "#cbd5e1" } } },
            scales: {
                x: { ticks: { color: "#94a3b8" }, grid: { color: "rgba(148,163,184,0.12)" } },
                y: { beginAtZero: true, ticks: { color: "#94a3b8" }, grid: { color: "rgba(148,163,184,0.12)" } },
            }
        };
    }

    function darkDualAxisChartOptions(yLabel, y1Label) {
        return {
            responsive: true,
            maintainAspectRatio: false,
            plugins: { legend: { labels: { color: "#cbd5e1" } } },
            scales: {
                x: { ticks: { color: "#94a3b8" }, grid: { color: "rgba(148,163,184,0.12)" } },
                y: {
                    type: "linear", position: "left", beginAtZero: true,
                    title: { display: true, text: yLabel, color: "#38bdf8" },
                    ticks: { color: "#94a3b8" }, grid: { color: "rgba(148,163,184,0.12)" },
                },
                y1: {
                    type: "linear", position: "right", beginAtZero: true,
                    title: { display: true, text: y1Label, color: "#fbbf24" },
                    ticks: { color: "#fbbf24" }, grid: { drawOnChartArea: false },
                }
            }
        };
    }

    function darkDoughnutOptions() {
        return {
            responsive: true,
            maintainAspectRatio: false,
            plugins: {
                legend: { position: "bottom", labels: { color: "#cbd5e1", boxWidth: 12, font: { size: 11 } } }
            }
        };
    }

    $(document).ready(init);
})();
