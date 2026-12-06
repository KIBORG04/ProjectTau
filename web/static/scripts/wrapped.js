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
        heatmapMapKey: "box",
        heatmapMode: "deaths", // "deaths" | "explosions" | "emps"
        charts: {},
        nanomapCache: {},
        srvPhraseOffset: 0,
        srvAchOffset: 0,
        plrPhraseOffset: 0,
        recalcTimer: null,
        story: {
            open: false,
            slides: [],
            idx: 0,
            paused: false,
            timer: null,
            touchStartX: 0,
        },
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

    function loadNanomap(url, cb) {
        const target = url || "/web/static/images/nanomap_exodus_1.png";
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
            if (target !== "/web/static/images/nanomap_exodus_1.png") {
                loadNanomap("/web/static/images/nanomap_exodus_1.png", cb);
            }
        };
        img.src = target;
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

    function syncActionButtons(hasContent) {
        $("#btn-open-story, #btn-copy-share-link, #btn-copy-poster-top, #btn-jump-poster, #poster-section")
            .toggleClass("d-none", !hasContent);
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
        state.year = parseInt(urlParams.get("year") || String(initYear), 10) || initYear;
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
                $("#player-search-input").val(state.ckey);
                await runPlayerLookup(state.ckey, state.chars);
            } else if (state.chars.length > 0) {
                $("#player-search-input").val(state.chars[0]);
                await openCharacterDossier(state.chars);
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
            $("#cta-year-span").text(state.year);
        } catch (e) {
            console.error("Failed to load years:", e);
        }
    }

    function bindEvents() {
        $(document).on("click", ".wrapped-year-pill", async function () {
            const yr = parseInt($(this).data("year"), 10);
            if (!yr || yr === state.year) return;
            state.year = yr;
            state.srvPhraseOffset = 0;
            state.srvAchOffset = 0;
            state.plrPhraseOffset = 0;
            $(".wrapped-year-pill").removeClass("active");
            $(this).addClass("active");
            $("#header-year-badge").text(yr);
            $("#cta-year-span").text(yr);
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
            if (state.serverData && state.serverData.year === state.year) {
                setLoading(false);
                $("#server-dashboard").removeClass("d-none");
                syncActionButtons(true);
                drawPoster();
            } else {
                await loadServerWrapped(state.year);
            }
        });

        $("#btn-mode-player").on("click", function () {
            state.mode = "player";
            syncModeButtons();
            updateUrl();
            if (state.playerData && state.playerData.year === state.year) {
                setLoading(false);
                $("#player-dashboard").removeClass("d-none");
                syncActionButtons(true);
                drawPoster();
            } else {
                syncActionButtons(false);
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

        setupCharAutocomplete("#add-extra-char-input", "#extra-char-dropdown", function (name) {
            $("#add-extra-char-input").val(name);
            addExtraCharacter(name);
        });

        $("#btn-add-extra-char").on("click", function () {
            const val = $("#add-extra-char-input").val().trim();
            if (val) addExtraCharacter(val);
        });

        $("#add-extra-char-input").on("keypress", function (e) {
            if (e.which === 13) {
                e.preventDefault();
                const val = $(this).val().trim();
                if (val) addExtraCharacter(val);
            }
        });

        // Auto-recalc character chips with debounce
        $(document).on("click", ".char-chip", function () {
            const idx = parseInt($(this).data("idx"), 10);
            if (isNaN(idx) || !state.discoveredChars[idx]) return;
            state.discoveredChars[idx].active = !state.discoveredChars[idx].active;
            renderCharChips();
            scheduleCharsRecalc();
        });

        $("#btn-recalc-chars").on("click", async function () {
            clearTimeout(state.recalcTimer);
            await applySelectedChars();
        });

        // Clickable Hall of Fame / Buddies / Nemesis / Victims triggers
        $(document).on("click", ".wrapped-char-trigger", async function () {
            const name = $(this).data("char");
            if (!name) return;
            state.mode = "player";
            syncModeButtons();
            $("#player-search-input").val(name);
            window.scrollTo({ top: 0, behavior: "smooth" });
            await openCharacterDossier([name]);
        });

        $(document).on("click", ".wrapped-ckey-trigger", async function () {
            const ckey = $(this).data("ckey");
            if (!ckey) return;
            state.mode = "player";
            syncModeButtons();
            $("#player-search-input").val(ckey);
            window.scrollTo({ top: 0, behavior: "smooth" });
            await runPlayerLookup(ckey, []);
        });

        // Heatmap map & layer switches
        $(document).on("click", ".hm-map-pill", function () {
            const key = $(this).data("map-key");
            if (!key || key === state.heatmapMapKey) return;
            state.heatmapMapKey = key;
            if (state.serverData) renderServerHeatmap(state.serverData.heatmap);
        });

        $("#btn-hm-deaths").on("click", () => setHeatmapLayer("deaths"));
        $("#btn-hm-explosions").on("click", () => setHeatmapLayer("explosions"));
        $("#btn-hm-emps").on("click", () => setHeatmapLayer("emps"));

        // Heatmap coordinate hover tooltips
        bindHeatmapTooltip("#srv-heatmap-canvas", "#srv-hm-tooltip", () => {
            if (!state.serverData) return [];
            const layer = getActiveHeatmapLayer(state.serverData.heatmap);
            if (!layer) return [];
            if (state.heatmapMode === "explosions") return layer.explosion_points || [];
            if (state.heatmapMode === "emps") return layer.emp_points || [];
            return layer.death_points || [];
        }, () => {
            if (state.heatmapMode === "explosions") return "взрывов";
            if (state.heatmapMode === "emps") return "ЭМИ";
            return "смертей";
        });

        bindHeatmapTooltip("#plr-deathmap-canvas", "#plr-hm-tooltip", () => {
            return state.playerData ? (state.playerData.deaths.death_points || []) : [];
        }, () => "смертей");

        // Shuffle quotes / achievements
        $("#btn-shuffle-srv-phrases").on("click", () => {
            if (!state.serverData) return;
            const list = state.serverData.hall_of_fame.last_phrases || [];
            if (list.length <= 6) return;
            state.srvPhraseOffset = (state.srvPhraseOffset + 6) % list.length;
            renderServerQuotes();
        });

        $("#btn-shuffle-srv-ach").on("click", () => {
            if (!state.serverData) return;
            const list = state.serverData.hall_of_fame.achievements || [];
            if (list.length <= 4) return;
            state.srvAchOffset = (state.srvAchOffset + 4) % list.length;
            renderServerMedalsAchievements();
        });

        $("#btn-shuffle-plr-phrases").on("click", () => {
            if (!state.playerData) return;
            const list = state.playerData.deaths.last_phrases || [];
            if (list.length <= 4) return;
            state.plrPhraseOffset = (state.plrPhraseOffset + 4) % list.length;
            renderPlayerLastPhrases();
        });

        // Poster download & clipboard copy
        $("#btn-download-poster").on("click", downloadPosterPNG);
        $("#btn-copy-poster-img").on("click", () => copyPosterToClipboard("#btn-copy-poster-img"));
        $("#btn-copy-poster-top").on("click", () => copyPosterToClipboard("#btn-copy-poster-top"));

        $("#btn-copy-share-link").on("click", function () {
            copyTextWithFeedback(window.location.href, $(this), '<i class="fa-solid fa-check me-1"></i> Скопировано!');
        });

        // Story mode controls
        $("#btn-open-story").on("click", openStoryMode);
        $("#story-close").on("click", closeStoryMode);
        $("#story-prev, #story-tap-prev").on("click", () => stepStory(-1));
        $("#story-next, #story-tap-next").on("click", () => stepStory(1));
        $("#story-play-pause").on("click", toggleStoryPause);

        $(document).on("keydown", function (e) {
            if (!state.story.open) return;
            if (e.key === "Escape") {
                closeStoryMode();
            } else if (e.key === "ArrowRight") {
                e.preventDefault();
                stepStory(1);
            } else if (e.key === "ArrowLeft") {
                e.preventDefault();
                stepStory(-1);
            } else if (e.key === " ") {
                e.preventDefault();
                toggleStoryPause();
            }
        });

        const overlayEl = document.getElementById("wrapped-story-overlay");
        if (overlayEl) {
            overlayEl.addEventListener("touchstart", (e) => {
                if (e.touches && e.touches[0]) state.story.touchStartX = e.touches[0].clientX;
            }, { passive: true });
            overlayEl.addEventListener("touchend", (e) => {
                if (!state.story.open || !e.changedTouches || !e.changedTouches[0]) return;
                const dx = e.changedTouches[0].clientX - state.story.touchStartX;
                if (Math.abs(dx) > 45) {
                    stepStory(dx < 0 ? 1 : -1);
                }
            }, { passive: true });
        }

        $(document).on("click", function (e) {
            if (!$(e.target).closest(".position-relative").length) {
                $(".autocomplete-list").addClass("d-none");
            }
        });
    }

    function setHeatmapLayer(mode) {
        state.heatmapMode = mode;
        $("#btn-hm-deaths").toggleClass("btn-danger active", mode === "deaths").toggleClass("btn-outline-danger", mode !== "deaths");
        $("#btn-hm-explosions").toggleClass("btn-warning active", mode === "explosions").toggleClass("btn-outline-warning", mode !== "explosions");
        $("#btn-hm-emps").toggleClass("btn-info active", mode === "emps").toggleClass("btn-outline-info", mode !== "emps");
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
                    const res = await $.getJSON(`/api/wrapped/${state.year}/omnibox`, { q });
                    const ckeys = res.ckeys || [];
                    const chars = res.characters || [];
                    if (ckeys.length === 0 && chars.length === 0) {
                        $(dropSel).addClass("d-none").empty();
                        return;
                    }
                    let html = "";
                    if (ckeys.length > 0) {
                        html += `<div class="omnibox-section-title"><i class="fa-solid fa-key me-1"></i>Игроки (ckey)</div>`;
                        for (const c of ckeys) {
                            const meta = [];
                            if (c.antag_rounds > 0) meta.push(`${c.antag_rounds} антаг`);
                            if (c.mmr > 0) meta.push(`MMR ${c.mmr}`);
                            html += `<div class="autocomplete-item" data-pick-type="ckey" data-pick-val="${esc(c.ckey)}">
                                <span><i class="fa-solid fa-user-secret text-danger me-1"></i><b>${esc(c.ckey)}</b></span>
                                <span class="badge bg-danger bg-opacity-75">${esc(meta.join(" · ") || "ckey")}</span>
                            </div>`;
                        }
                    }
                    if (chars.length > 0) {
                        html += `<div class="omnibox-section-title"><i class="fa-solid fa-id-badge me-1"></i>Персонажи экипажа</div>`;
                        for (const it of chars) {
                            html += `<div class="autocomplete-item" data-pick-type="char" data-pick-val="${esc(it.name)}">
                                <span>${esc(it.name)} <small class="text-muted">(${esc(it.top_role)})</small></span>
                                <span class="badge bg-primary">${it.shifts} смен</span>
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

    function setupCharAutocomplete(inputSel, dropSel, onPick) {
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
            }, 220);
        });

        $(dropSel).on("click", ".autocomplete-item", function () {
            const name = $(this).data("name");
            $(dropSel).addClass("d-none").empty();
            onPick(name);
        });
    }

    async function triggerSmartSearch(val) {
        if (!val) return;
        const looksLikeCharOnly = /[\s'"]/.test(val) || /[а-яА-ЯёЁ]/.test(val);
        if (looksLikeCharOnly) {
            try {
                const chars = await $.getJSON(`/api/wrapped/${state.year}/search_character`, { q: val });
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
        try {
            const disc = await $.getJSON(`/api/wrapped/${state.year}/player/characters`, { ckey: val });
            if (disc && disc.resolved_ckey) {
                await applyDiscoveredCharacters(disc, []);
                return;
            }
        } catch (e) { /* try character fallback */ }

        try {
            const chars = await $.getJSON(`/api/wrapped/${state.year}/search_character`, { q: val });
            if (Array.isArray(chars) && chars.length > 0) {
                const exact = chars.find(c => c.name.toLowerCase() === val.toLowerCase());
                await openCharacterDossier([exact ? exact.name : chars[0].name]);
                return;
            }
        } catch (e) { /* ignore */ }

        setLoading(false, `Игрок (ckey) или персонаж «${val}» за ${state.year} год не найден.`);
    }

    async function openCharacterDossier(chars) {
        state.ckey = "";
        state.chars = chars;
        state.discoveredChars = chars.map(name => ({ name, shifts: null, active: true, custom: true }));
        renderCharChips();
        $("#chars-bar-title").html(`Выбранный персонаж:`);
        $("#player-chars-bar").removeClass("d-none");
        updateUrl();
        await loadPlayerWrapped("", chars);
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
        applySelectedChars();
    }

    function scheduleCharsRecalc() {
        clearTimeout(state.recalcTimer);
        $("#chars-sync-status").text("Пересчёт...");
        state.recalcTimer = setTimeout(() => {
            applySelectedChars();
        }, 450);
    }

    async function applySelectedChars() {
        const chosen = state.discoveredChars.filter(c => c.active).map(c => c.name);
        state.chars = chosen;
        updateUrl();
        await loadPlayerWrapped(state.ckey, chosen);
        $("#chars-sync-status").text("✓ Обновлено");
        setTimeout(() => {
            if ($("#chars-sync-status").text() === "✓ Обновлено") {
                $("#chars-sync-status").text("");
            }
        }, 1800);
    }

    async function runPlayerLookup(rawCkey, presetChars) {
        setLoading(true);
        $("#player-dashboard").addClass("d-none");
        try {
            const disc = await $.getJSON(`/api/wrapped/${state.year}/player/characters`, { ckey: rawCkey });
            await applyDiscoveredCharacters(disc, presetChars);
        } catch (xhr) {
            setLoading(false, xhr.responseJSON?.error || "Не удалось найти игрока с таким ckey.");
        }
    }

    async function applyDiscoveredCharacters(disc, presetChars) {
        state.ckey = disc.resolved_ckey || "";
        $("#player-search-input").val(state.ckey);

        const presetSet = new Set((presetChars || []).map(s => s.toLowerCase()));
        const hasPreset = presetSet.size > 0;
        state.discoveredChars = (disc.characters || []).map(ch => ({
            name: ch.name,
            shifts: ch.shifts_in_year,
            totalShifts: ch.total_shifts,
            active: hasPreset ? presetSet.has(ch.name.toLowerCase()) : ch.selected_by_default,
        }));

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
        syncActionButtons(false);
        try {
            const data = await $.getJSON(`/api/wrapped/${year}/server`);
            state.serverData = data;
            state.heatmapMapKey = (data.heatmap.maps && data.heatmap.maps[0]) ? data.heatmap.maps[0].map_key : "box";
            renderServerDashboard(data);
            setLoading(false);
            $("#server-dashboard").removeClass("d-none");
            syncActionButtons(true);
            drawPoster();
        } catch (xhr) {
            setLoading(false, xhr.responseJSON?.error || "Ошибка загрузки серверных итогов.");
        }
    }

    async function loadPlayerWrapped(ckey, chars) {
        setLoading(true);
        $("#player-dashboard").addClass("d-none");
        syncActionButtons(false);
        try {
            const params = {};
            if (ckey) params.ckey = ckey;
            if (chars && chars.length > 0) params.chars = chars.join("|");
            const data = await $.getJSON(`/api/wrapped/${state.year}/player`, params);
            state.playerData = data;
            state.plrPhraseOffset = 0;
            renderPlayerDashboard(data);
            setLoading(false);
            $("#player-dashboard").removeClass("d-none");
            syncActionButtons(true);
            drawPoster();
        } catch (xhr) {
            setLoading(false, xhr.responseJSON?.error || "Ошибка загрузки личного досье.");
        }
    }

    // ==================== RENDER SERVER ====================
    function setDeltaPill(sel, deltaPct, prevYear) {
        const el = $(sel);
        if (!prevYear) {
            el.addClass("d-none");
            return;
        }
        const sign = deltaPct > 0 ? "+" : "";
        const cls = deltaPct > 2 ? "delta-up" : (deltaPct < -2 ? "delta-down" : "delta-flat");
        el.attr("class", `delta-pill ${cls}`)
            .text(`${sign}${deltaPct}% к ${prevYear}`)
            .removeClass("d-none");
    }

    function renderServerDashboard(d) {
        const ov = d.overview;
        $("#srv-total-rounds").text(fmtNum(ov.total_rounds));
        setDeltaPill("#srv-rounds-delta", ov.rounds_delta_pct, ov.has_prev_year ? ov.prev_year : 0);
        $("#srv-total-hours").text(`${fmtNum(ov.total_hours)} ч. в космосе · ср. ${ov.avg_duration_min} мин.`);

        $("#srv-total-crew").text(fmtNum(ov.total_crew_entries));
        setDeltaPill("#srv-crew-delta", ov.avg_crew_delta_pct, ov.has_prev_year ? ov.prev_year : 0);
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

        $("#srv-unique-entities").html(
            `Уникальных персонажей: <b class="text-info">${fmtNum(ov.unique_characters)}</b> · ` +
            `Сикеев на рольках: <b class="text-danger">${fmtNum(ov.unique_antag_ckeys)}</b>`
        );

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

        // YoY & Chronicles
        let yoyHtml = "";
        if (ov.has_prev_year) {
            const rSign = ov.rounds_delta_pct > 0 ? "+" : "";
            const cSign = ov.avg_crew_delta_pct > 0 ? "+" : "";
            yoyHtml = `<div class="p-2 rounded bg-dark bg-opacity-50 small mb-2">
                <div>К ${ov.prev_year} году: <b>${fmtNum(ov.prev_year_rounds)}</b> → <b>${fmtNum(ov.total_rounds)}</b> смен (<span class="${ov.rounds_delta_pct >= 0 ? "text-success" : "text-danger"}">${rSign}${ov.rounds_delta_pct}%</span>)</div>
                <div>Ср. экипаж: <b>${ov.prev_year_avg_crew}</b> → <b>${ov.avg_crew_per_round}</b> чел. (<span class="${ov.avg_crew_delta_pct >= 0 ? "text-success" : "text-danger"}">${cSign}${ov.avg_crew_delta_pct}%</span>)</div>
            </div>`;
        }
        $("#srv-yoy-summary").html(yoyHtml);

        if (d.chronicles && d.chronicles.length > 0) {
            let chHtml = "";
            for (const c of d.chronicles) {
                chHtml += `<div class="small mb-1"><span class="badge bg-info text-dark me-1">${esc(c.date)}</span> ${esc(c.event)}</div>`;
            }
            $("#srv-chronicles-list").html(chHtml);
        } else {
            $("#srv-chronicles-list").html('<div class="text-muted small">В таблице chronicles записей за этот год почти нет.</div>');
        }

        const topDept = (d.hall_of_fame.departments || [])[0];
        const topSpec = (d.hall_of_fame.species || [])[0];
        $("#srv-depts-summary").html(
            `<div>Лидер отделов: <b class="text-info">${esc(topDept?.name || "—")}</b> (${fmtNum(topDept?.count || 0)})</div>` +
            `<div>Самая частая раса: <b class="text-info">${esc(topSpec?.name || "—")}</b> (${fmtNum(topSpec?.count || 0)})</div>`
        );

        // Chaos, Economy & Bureaucracy (12 cards)
        const ce = d.chaos_and_economy;
        const faxRate = ce.faxes_sent > 0 ? Math.round(ce.faxes_answered * 100 / ce.faxes_sent) : 0;
        const bloodLink = ce.bloodiest_round && ce.bloodiest_round.round_id
            ? `<a class="wrapped-link" href="/round/${ce.bloodiest_round.round_id}">#${ce.bloodiest_round.round_id}</a>` : "";
        const bigExpLink = ce.biggest_explosion && ce.biggest_explosion.round_id
            ? `<a class="wrapped-link" href="/round/${ce.biggest_explosion.round_id}">#${ce.biggest_explosion.round_id}</a>` : "";

        const chaosCards = [
            { icon: "fa-radiation text-danger", val: fmtNum(ce.nuked_count), lbl: "Ядерных взрывов", sub: `Убито оперов: ${fmtNum(ce.ops_killed)}` },
            { icon: "fa-eye text-danger", val: fmtNum(ce.narsie_count), lbl: "Призывов Нар-Си", sub: `Потерь КМД: ${fmtNum(ce.dead_command)}` },
            { icon: "fa-skull text-light", val: fmtNum(ce.total_deaths), lbl: "Всего смертей", sub: `Суицидов: ${fmtNum(ce.suicides_count)}` },
            { icon: "fa-bomb text-warning", val: fmtNum(ce.explosions_count), lbl: "Взрывов", sub: `Мощных (≥3): ${fmtNum(ce.big_explosions_count)} · ЭМИ: ${fmtNum(ce.emps_count)}` },
            { icon: "fa-crown text-warning", val: `${ce.captainless_pct}%`, lbl: "Смен без Капитана", sub: `С Капитаном: ${fmtNum(ce.rounds_with_captain)} смен` },
            { icon: "fa-fax text-info", val: fmtNum(ce.faxes_sent), lbl: "Факсов в Центком", sub: `Ответов ЦК: ${fmtNum(ce.faxes_answered)} (${faxRate}%)` },
            { icon: "fa-gem text-info", val: fmtNum(ce.ore_mined), lbl: "Добыто руды", sub: `Аномалий: ${fmtNum(ce.anomalies_destroyed)}` },
            { icon: "fa-utensils text-success", val: fmtNum(ce.food_eaten), lbl: "Съедено еды", sub: `Блюд: ${fmtNum(ce.meals_cooked)}` },
            { icon: "fa-masks-theater text-danger", val: fmtNum(ce.clown_abuse), lbl: "Индекс буллинга клоуна", sub: `Убрано грязи: ${fmtNum(ce.mess_cleaned)}` },
            { icon: "fa-droplet text-danger", val: ce.bloodiest_round?.label || "—", lbl: "Кровавая баня года", subHtml: `${bloodLink} ${esc(ce.bloodiest_round?.sub_text || "")}` },
            { icon: "fa-explosion text-warning", val: ce.biggest_explosion?.label || "—", lbl: "Макс. взрыв года", subHtml: `${bigExpLink} ${esc(ce.biggest_explosion?.date || "")}` },
            { icon: "fa-code-branch text-info", val: fmtNum(ce.unique_commits), lbl: "Обновлений билда", sub: `Тестмерж-сетов: ${fmtNum(ce.unique_test_merges)} · Ачивок: ${fmtNum(ce.achievements_got)}` },
        ];
        let chaosHtml = "";
        for (const c of chaosCards) {
            const subLine = c.subHtml !== undefined ? c.subHtml : esc(c.sub || "");
            chaosHtml += `<div class="col-6 col-md-4 col-lg-3">
                <div class="nt-card py-2 px-3">
                    <div class="small text-muted"><i class="fa-solid ${c.icon} me-1"></i>${esc(c.lbl)}</div>
                    <div class="fs-4 fw-bold text-white mt-1">${esc(c.val)}</div>
                    <div class="text-muted" style="font-size:0.75rem;">${subLine}</div>
                </div>
            </div>`;
        }
        $("#srv-chaos-grid").html(chaosHtml);

        // Democracy, Ratings & Verdicts
        renderServerDemocracy(d.democracy || {}, d.hall_of_fame || {});

        // Heatmap
        renderServerHeatmap(d.heatmap);

        // Syndicate & Cult Meta
        renderAntagTable("#srv-factions-table", "Фракция", d.antag_meta.team_factions || []);
        renderAntagTable("#srv-solo-table", "Роль", d.antag_meta.solo_roles || []);
        renderPurchaseTable("#srv-uplink-table", "Предмет", d.antag_meta.top_uplink_items || []);
        renderStealTable("#srv-steal-table", d.antag_meta.top_steal_targets || []);
        if (d.antag_meta.ian_meat_count > 0) {
            $("#srv-ian-callout").html(
                `<div class="p-2 rounded bg-dark bg-opacity-75 border border-danger border-opacity-50">` +
                `<i class="fa-solid fa-dog text-warning me-1"></i>Корги Яна пустили на шашлык <b class="text-danger">${fmtNum(d.antag_meta.ian_meat_count)}</b> раз за год!</div>`
            );
        } else {
            $("#srv-ian-callout").empty();
        }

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
            <div class="mb-1">${(cult.top_rites || []).map(r => `<span class="badge bg-danger bg-opacity-50 me-1 mb-1">${esc(r.name)}: ${r.count}</span>`).join("")}</div>
            <div>${(cult.top_aspects || []).map(a => `<span class="badge bg-dark border border-danger me-1 mb-1">${esc(a.name)}: ${a.count}</span>`).join("")}</div>
        `;
        $("#srv-cult-summary").html(cultHtml);

        // Hall of Fame (clickable names/ckeys)
        const hof = d.hall_of_fame;
        renderSimpleRankTable("#srv-hof-workaholics", ["Персонаж", "Смен"], hof.top_workaholics || [], "char");
        renderSimpleRankTable("#srv-hof-victims", ["Персонаж", "Смертей"], hof.top_victims || [], "char");
        renderSimpleRankTable("#srv-hof-killers", ["Убийца", "Жертв"], hof.top_killers || [], "char");
        renderAntagTable("#srv-hof-best-antags", "Ckey", hof.best_winrate_ckeys || [], "ckey");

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

        // Deadliest Jobs table
        renderDeadliestJobsTable("#srv-hof-deadliest-jobs", hof.deadliest_jobs || []);

        // Species & Departments progress bars (replaces cramped small doughnuts)
        renderProgressList("#srv-species-bars", hof.species || [], "bg-info");
        renderProgressList("#srv-depts-bars", hof.departments || [], "bg-warning");

        // Quotes & Medals/Achievements
        renderServerQuotes();
        renderServerMedalsAchievements();
    }

    function renderServerDemocracy(dem, hof) {
        // Ratings
        if (dem.ratings && dem.ratings.length > 0) {
            let rHtml = "";
            for (const r of dem.ratings) {
                const pct = Math.min(100, Math.round((r.avg / 5) * 100));
                rHtml += `<div class="mb-2">
                    <div class="d-flex justify-content-between"><span>${esc(r.name)}</span><span class="text-warning fw-bold">${r.avg.toFixed(2)} / 5</span></div>
                    <div class="rating-bar-track"><div class="rating-bar-fill" style="width:${pct}%"></div></div>
                </div>`;
            }
            $("#srv-ratings-bars").html(rHtml);
        } else {
            $("#srv-ratings-bars").html('<div class="text-muted">Оценок за год нет</div>');
        }

        let mrHtml = "";
        if (dem.best_rated_modes && dem.best_rated_modes.length > 0) {
            mrHtml += `<div class="text-muted mb-1">Любимые режимы:</div><div class="mb-2">`;
            mrHtml += dem.best_rated_modes.map(m => `<span class="badge bg-success bg-opacity-75 me-1 mb-1">${esc(m.mode)}: ${m.avg.toFixed(2)}</span>`).join("");
            mrHtml += `</div>`;
        }
        if (dem.worst_rated_modes && dem.worst_rated_modes.length > 0) {
            mrHtml += `<div class="text-muted mb-1">Самые «душные» режимы:</div><div>`;
            mrHtml += dem.worst_rated_modes.map(m => `<span class="badge bg-danger bg-opacity-75 me-1 mb-1">${esc(m.mode)}: ${m.avg.toFixed(2)}</span>`).join("");
            mrHtml += `</div>`;
        }
        $("#srv-mode-ratings").html(mrHtml);

        $("#srv-top-rated-rounds").html((dem.top_rated_rounds || []).map(tr =>
            `<div class="d-flex justify-content-between border-bottom border-secondary border-opacity-25 py-1">
                <span><a class="wrapped-link" href="/round/${tr.round_id}">#${tr.round_id}</a> ${esc(tr.sub_text)}</span>
                <span class="text-warning fw-bold">${esc(tr.label)}</span>
            </div>`
        ).join("") || '<span class="text-muted">Нет данных</span>');

        // Transfer vote & mode votes & custom polls
        if (dem.transfer_total > 0) {
            const endPct = Math.round(dem.transfer_end * 100 / dem.transfer_total);
            const contPct = 100 - endPct;
            $("#srv-transfer-bar").html(`
                <div class="d-flex justify-content-between mb-1">
                    <span>Конец смены: <b class="text-info">${fmtNum(dem.transfer_end)}</b> (${endPct}%)</span>
                    <span>Играем дальше: <b class="text-warning">${fmtNum(dem.transfer_continue)}</b> (${contPct}%)</span>
                </div>
                <div class="progress wrapped-progress" style="height:12px;">
                    <div class="progress-bar bg-info" style="width:${endPct}%"></div>
                    <div class="progress-bar bg-warning" style="width:${contPct}%"></div>
                </div>
            `);
        } else {
            $("#srv-transfer-bar").html('<div class="text-muted">Нет голосований за трансфер</div>');
        }

        $("#srv-mode-votes").html((dem.mode_votes || []).map(v =>
            `<span class="badge bg-dark border border-info me-1 mb-1">${esc(v.name)}: ${fmtNum(v.count)}</span>`
        ).join("") || '<span class="text-muted small">Нет данных</span>');

        $("#srv-custom-polls").html((dem.custom_polls || []).slice(0, 5).map(p =>
            `<div class="quote-card py-1 px-2 mb-1">
                <div class="text-white">${esc(p.question)}</div>
                <div class="text-muted" style="font-size:0.75rem;">Победило: <b class="text-warning">«${esc(p.winner)}»</b> (${p.total_voters} гол.) · <a class="wrapped-link" href="/round/${p.round_id}">#${p.round_id}</a></div>
            </div>`
        ).join("") || '<span class="text-muted">Кастомных опросов не было</span>');

        // CentComm verdicts & Top Captains
        renderProgressList("#srv-centcomm-verdicts", hof.centcomm_verdicts || [], "bg-warning");
        renderSimpleRankTable("#srv-top-captains", ["Капитан", "Смен"], hof.top_captains || [], "char");
    }

    function renderServerQuotes() {
        const list = state.serverData?.hall_of_fame?.last_phrases || [];
        if (list.length === 0) {
            $("#srv-last-phrases").html('<div class="text-muted small">Нет данных</div>');
            return;
        }
        const slice = [];
        const take = Math.min(6, list.length);
        for (let i = 0; i < take; i++) {
            slice.push(list[(state.srvPhraseOffset + i) % list.length]);
        }
        $("#srv-last-phrases").html(slice.map(q =>
            `<div class="quote-card">
                <div class="fst-italic text-white">«${esc(q.text)}»</div>
                <div class="small text-muted mt-1">— <b class="wrapped-clickable wrapped-char-trigger" data-char="${esc(q.author)}">${esc(q.author)}</b> (${esc(q.role)}),
                    <a class="wrapped-link" href="/round/${q.round_id}">#${q.round_id}</a> (${esc(q.date)})
                </div>
            </div>`
        ).join(""));
    }

    function renderServerMedalsAchievements() {
        const medals = state.serverData?.hall_of_fame?.medals || [];
        const achs = state.serverData?.hall_of_fame?.achievements || [];
        let maHtml = "";
        for (const m of medals.slice(0, 4)) {
            const targetHtml = m.target_name
                ? `<span class="wrapped-clickable wrapped-char-trigger" data-char="${esc(m.target_name)}">${esc(m.target_name)}</span>`
                : esc(m.recipient);
            maHtml += `<div class="quote-card" style="border-left-color:#fbd814;">
                <div><span class="badge bg-warning text-dark me-1">Медаль</span> <b>${esc(m.title)}</b> → ${targetHtml}</div>
                <div class="small text-light opacity-75 mt-1">${esc(m.reason)}</div>
                <div class="small text-muted">От: ${esc(m.parent_name || "ЦК")} · <a class="wrapped-link" href="/round/${m.round_id}">#${m.round_id}</a></div>
            </div>`;
        }
        if (achs.length > 0) {
            const take = Math.min(4, achs.length);
            for (let i = 0; i < take; i++) {
                const a = achs[(state.srvAchOffset + i) % achs.length];
                const recHtml = a.recipient
                    ? `(<span class="wrapped-clickable wrapped-ckey-trigger" data-ckey="${esc(a.recipient)}">${esc(a.recipient)}</span>)`
                    : "";
                maHtml += `<div class="quote-card" style="border-left-color:#38bdf8;">
                    <div><span class="badge bg-info text-dark me-1">Ачивка</span> <b>${esc(a.title)}</b> ${recHtml}</div>
                    <div class="small text-light opacity-75 mt-1">${esc(a.reason)}</div>
                </div>`;
            }
        }
        $("#srv-medals-achievements").html(maHtml || '<div class="text-muted small">Нет данных</div>');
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

    function renderServerHeatmap(hm) {
        const maps = hm.maps || [];
        if (maps.length > 0) {
            let pillsHtml = "";
            for (const m of maps) {
                const active = m.map_key === state.heatmapMapKey ? "btn-primary active" : "btn-outline-secondary";
                pillsHtml += `<button type="button" class="btn ${active} hm-map-pill" data-map-key="${esc(m.map_key)}">${esc(m.title)}</button>`;
            }
            $("#hm-map-pills").html(pillsHtml);
        } else {
            $("#hm-map-pills").empty();
        }

        const layer = getActiveHeatmapLayer(hm);
        $("#hm-map-title").text(`${layer.title} (Z=2)`);
        $("#hm-deaths-cnt").text(fmtNum(layer.total_deaths));
        $("#hm-exp-cnt").text(fmtNum(layer.total_explodes));
        $("#hm-emp-cnt").text(fmtNum(layer.total_emps));

        if (layer.deadliest_tile && layer.deadliest_tile.count > 0) {
            const dt = layer.deadliest_tile;
            $("#hm-deadliest-info").text(`Самая смертоносная точка: (${dt.x}, ${dt.y}) — ${dt.count} смертей`);
        } else {
            $("#hm-deadliest-info").text("");
        }

        const canvas = document.getElementById("srv-heatmap-canvas");
        if (!canvas) return;
        const ctx = canvas.getContext("2d");
        let pts = layer.death_points || [];
        if (state.heatmapMode === "explosions") pts = layer.explosion_points || [];
        if (state.heatmapMode === "emps") pts = layer.emp_points || [];

        loadNanomap(layer.image_url, img => {
            ctx.clearRect(0, 0, 1024, 1024);
            ctx.drawImage(img, 0, 0, 1024, 1024);
            ctx.fillStyle = "rgba(5, 10, 18, 0.34)";
            ctx.fillRect(0, 0, 1024, 1024);

            if (pts.length === 0) {
                ctx.fillStyle = "rgba(255,255,255,0.8)";
                ctx.font = "bold 28px sans-serif";
                ctx.textAlign = "center";
                ctx.fillText("Нет данных для этого слоя", 512, 512);
                return;
            }
            const maxCnt = Math.max(...pts.map(p => p.count), 1);
            const logMax = Math.log(maxCnt + 1);
            for (const p of pts) {
                const px = p.x * 4 - 5;
                const py = 1025 - p.y * 4;
                const ratio = Math.sqrt(Math.log(p.count + 1) / logMax);
                let hue = 220 - 220 * ratio;
                if (state.heatmapMode === "explosions") hue = 55 - 55 * ratio;
                if (state.heatmapMode === "emps") hue = 195 - 45 * ratio;
                const radius = 5 + ratio * 7;
                ctx.fillStyle = `hsla(${hue}, 100%, 54%, ${0.38 + ratio * 0.5})`;
                ctx.beginPath();
                ctx.arc(px, py, radius, 0, Math.PI * 2);
                ctx.fill();
            }
        });
    }

    function bindHeatmapTooltip(canvasSel, tipSel, getPointsFn, getUnitLabelFn) {
        const canvas = document.querySelector(canvasSel);
        const tip = $(tipSel);
        if (!canvas || !tip.length) return;

        $(canvas).on("mousemove", function (e) {
            const rect = canvas.getBoundingClientRect();
            if (rect.width <= 0 || rect.height <= 0) return;
            const cx = ((e.clientX - rect.left) / rect.width) * 1024;
            const cy = ((e.clientY - rect.top) / rect.height) * 1024;
            const tileX = Math.max(1, Math.min(255, Math.round((cx + 5) / 4)));
            const tileY = Math.max(1, Math.min(255, Math.round((1025 - cy) / 4)));

            const pts = getPointsFn();
            let nearSum = 0;
            let bestPt = null;
            let bestDist = 999;
            for (const p of pts) {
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
            const relLeft = e.clientX - rect.left;
            const relTop = e.clientY - rect.top;
            let msg = `Тайл (${tileX}, ${tileY})`;
            if (bestPt) {
                msg = `Тайл (${bestPt.x}, ${bestPt.y}): <b>${bestPt.count}</b> ${getUnitLabelFn()}`;
                if (nearSum > bestPt.count) {
                    msg += ` · рядом: ${nearSum}`;
                }
            } else {
                msg += ` — пусто`;
            }
            tip.html(msg)
                .css({ left: `${relLeft}px`, top: `${relTop}px` })
                .removeClass("d-none");
        });

        $(canvas).on("mouseleave", function () {
            tip.addClass("d-none");
        });
    }

    // ==================== RENDER PLAYER ====================
    function renderPlayerDashboard(d) {
        const arch = d.archetype;
        const themeClass = `archetype-${arch.theme || "nt"}`;
        $("#plr-archetype-banner").attr("class", `archetype-banner ${themeClass}`);
        const idParts = [];
        if (d.ckey) idParts.push(`ckey: ${d.ckey}`);
        if (d.characters && d.characters.length > 0) {
            idParts.push(`Персонажи: ${d.characters.slice(0, 4).join(", ")}${d.characters.length > 4 ? "…" : ""}`);
        }
        $("#plr-identity-line").text(idParts.join(" · ") || "Личное дело");
        $("#plr-archetype-title").text(arch.title);
        $("#plr-archetype-sub").text(arch.subtitle);
        $("#plr-archetype-desc").text(arch.description);
        $("#plr-archetype-icon").attr("class", `fa-solid ${arch.icon || "fa-rocket"}`);

        $("#plr-percentiles-row").html((d.percentiles || []).map(p => {
            const cls = p.rank === 1 ? "percentile-pill pill-rank-1" : "percentile-pill";
            return `<span class="${cls}"><i class="fa-solid ${esc(p.icon)}"></i> ${esc(p.label)}</span>`;
        }).join(""));

        renderPlayerRankingsAndBenchmarks(d);

        let badgesHtml = "";
        if (d.mmr) badgesHtml += `<span class="badge bg-dark border border-info">MMR: ${d.mmr}</span>`;
        if (d.crawler_hours > 0) badgesHtml += `<span class="badge bg-dark border border-warning text-warning">Наиграно на Tau Ceti: ${fmtNum(d.crawler_hours)} ч.</span>`;
        $("#plr-badges-box").html(badgesHtml);

        // Character Bio Card
        const bio = d.crew.favorite_bio;
        if (bio && bio.name && (bio.flavor_preview || bio.species || bio.age > 0)) {
            const attrs = [];
            if (bio.species) attrs.push(bio.species);
            if (bio.gender) attrs.push(bio.gender);
            if (bio.age > 0) attrs.push(`${bio.age} лет`);
            $("#plr-bio-box").html(`
                <div class="d-flex flex-wrap justify-content-between align-items-center gap-2 mb-1">
                    <div><i class="fa-solid fa-address-card text-info me-1"></i><b>${esc(bio.name)}</b> <span class="text-muted">(${esc(attrs.join(" · ") || "сотрудник")})</span></div>
                </div>
                ${bio.flavor_preview ? `<div class="fst-italic text-light opacity-75">«${esc(bio.flavor_preview)}»</div>` : ""}
            `).removeClass("d-none");
        } else {
            $("#plr-bio-box").addClass("d-none");
        }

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
        renderProgressList("#plr-depts-bars", d.crew.departments || [], "bg-info");
        renderSimpleRankTable("#plr-jobs-table", ["Должность", "Смен"], d.crew.top_jobs || []);

        // Combat Buddies
        renderSimpleRankTable("#plr-buddies-table", ["Коллега", "Совм. смен"], d.crew.combat_buddies || [], "char");

        // Habits & Leave Profile + Announces
        const lp = d.crew.leave_profile;
        $("#plr-habits-box").html(`
            <div class="row g-2 mb-2">
                <div class="col-6">Карта: <b class="text-info">${esc(d.crew.favorite_map || "—")}</b></div>
                <div class="col-6">Прайм: <b class="text-info">${esc(d.crew.favorite_daytime || "—")}</b></div>
                <div class="col-6">Раса: <b class="text-info">${esc(d.crew.favorite_species || "—")}</b></div>
                <div class="col-6">Анонсы / факсы: <b class="text-info">${fmtNum(d.crew.announces_count)} / ${fmtNum(d.crew.faxes_count)}</b></div>
            </div>
            <div class="border-top border-secondary pt-2 mt-2">
                <div class="text-muted mb-1">Как заканчивались смены:</div>
                <div class="d-flex flex-wrap gap-1">
                    <span class="badge bg-success">До конца: ${lp.stayed_until_end}</span>
                    <span class="badge bg-info text-dark">Крио: ${lp.cryopod}</span>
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

        const samples = d.crew.announce_samples || [];
        if (samples.length > 0) {
            $("#plr-announces-box").html(
                `<div class="small text-muted border-top border-secondary pt-2 mb-1">Яркие указы и факсы:</div>` +
                samples.slice(0, 2).map(s =>
                    `<div class="quote-card py-1 px-2 mb-1">
                        <div class="small text-info fw-semibold">${esc(s.role || "Сообщение")} <a class="wrapped-link fw-normal" href="/round/${s.round_id}">#${s.round_id}</a></div>
                        <div class="small text-light opacity-75">«${esc(s.text)}»</div>
                    </div>`
                ).join("")
            );
        } else {
            $("#plr-announces-box").empty();
        }

        // Targeted & Awards
        let taHtml = "";
        if (d.targeted.times_targeted > 0) {
            taHtml += `<div class="mb-2">На ваших персонажей выдано <b>${d.targeted.times_targeted}</b> контрактов:</div>`;
            taHtml += `<div class="mb-2">${(d.targeted.objective_types || []).map(o => `<span class="badge bg-dark border border-warning me-1 mb-1">${esc(o.name)}: ${o.count}</span>`).join("")}</div>`;
        } else {
            taHtml += `<div class="text-muted mb-2">Антагонисты не брали ваших персонажей в цели.</div>`;
        }
        taHtml += `<div class="border-top border-warning border-opacity-25 pt-2">
            <div>Медалей: <b>${(d.targeted.medals || []).length}</b> · Ачивок: <b>${(d.targeted.achievements || []).length}</b></div>`;
        for (const m of (d.targeted.medals || []).slice(0, 3)) {
            taHtml += `<div class="mt-1">🏅 <b>${esc(m.title)}</b> — ${esc(m.reason)} (<a class="wrapped-link" href="/round/${m.round_id}">#${m.round_id}</a>)</div>`;
        }
        for (const a of (d.targeted.achievements || []).slice(0, 3)) {
            taHtml += `<div class="mt-1">⭐ <b>${esc(a.title)}</b> — ${esc(a.reason)} (<a class="wrapped-link" href="/round/${a.round_id}">#${a.round_id}</a>)</div>`;
        }
        taHtml += `</div>`;
        $("#plr-targeted-awards-box").html(taHtml);

        // Damage Breakdown & Timing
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

        let timingHtml = "";
        if (d.deaths.avg_death_min > 0) {
            timingHtml += `<div>⏱️ Среднее время смерти: <b>${d.deaths.avg_death_min}-я мин.</b> смены</div>`;
        }
        if (d.deaths.fastest_death && d.deaths.fastest_death.round_id > 0) {
            const fd = d.deaths.fastest_death;
            timingHtml += `<div>⚡ Самая быстрая гибель: <b class="text-warning">${esc(fd.label)}</b> (<a class="wrapped-link" href="/round/${fd.round_id}">#${fd.round_id}</a>)</div>`;
        }
        if (d.deaths.self_kills > 0) {
            timingHtml += `<div>💥 Сам себе враг (самоподрывы/суициды по логам): <b class="text-danger">${d.deaths.self_kills}</b></div>`;
        }
        $("#plr-death-timing").html(timingHtml || '<span class="text-muted">Смертей по времени не зафиксировано</span>');

        // Nemesis, Victims & Last Phrases
        renderSimpleRankTable("#plr-nemesis-table", ["Убийца", "Раз"], d.deaths.top_nemesis || [], "char");
        $("#plr-kills-sub").text(`Всего фрагов: ${fmtNum(d.deaths.kills_total || 0)}`);
        renderSimpleRankTable("#plr-victims-table", ["Жертва", "Раз"], d.deaths.top_victims || [], "char");
        renderPlayerLastPhrases();

        // Personal Death Map (multi-map)
        $("#plr-deathmap-title").text(d.deaths.death_map_title || "Box Station");
        renderPlayerDeathMap(d.deaths.death_points || [], d.deaths.death_map_image, d.deaths.death_map_title);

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

    function formatRankBadge(rank, totalPeers, topPct, isInline) {
        if (!rank || rank <= 0) return "";
        if (isInline && rank > 10 && topPct > 25) return "";

        let medalCls = "rank-top";
        let text = "";
        if (rank === 1) {
            medalCls = "rank-1";
            text = isInline ? "🏆 #1" : `🏆 #1 из ${fmtNum(totalPeers)}`;
        } else if (rank === 2) {
            medalCls = "rank-2";
            text = isInline ? "🥈 #2" : `🥈 #2 из ${fmtNum(totalPeers)}`;
        } else if (rank === 3) {
            medalCls = "rank-3";
            text = isInline ? "🥉 #3" : `🥉 #3 из ${fmtNum(totalPeers)}`;
        } else if (rank <= 10) {
            text = isInline ? `#${rank}` : `#${rank} · Топ-${topPct}%`;
        } else {
            text = isInline ? `Топ-${topPct}%` : `Топ-${topPct}% (#${rank} из ${fmtNum(totalPeers)})`;
        }
        const baseCls = isInline ? "inline-rank-badge rank-medal" : "rank-medal";
        return `<span class="${baseCls} ${medalCls}" title="#${rank} из ${fmtNum(totalPeers)} · Топ-${topPct}%">${text}</span>`;
    }

    function renderPlayerRankingsAndBenchmarks(d) {
        const rankings = d.rankings || [];
        const benchmarks = d.benchmarks || [];
        if (rankings.length === 0 && benchmarks.length === 0) {
            $("#plr-rankings-section").addClass("d-none");
            return;
        }
        $("#plr-rankings-section").removeClass("d-none");

        if (rankings.length > 0) {
            let rHtml = "";
            for (const r of rankings) {
                const fillPct = Math.max(6, Math.min(100, 101 - (r.top_pct || 100)));
                const barColor = r.rank === 1 ? "bg-warning" : (r.theme === "syndicate" ? "bg-danger" : (r.theme === "medbay" ? "bg-success" : "bg-info"));
                rHtml += `<div class="col-sm-6">
                    <div class="rank-card rank-theme-${esc(r.theme || "nt")}">
                        <div class="d-flex justify-content-between align-items-start gap-2 mb-1">
                            <div class="small fw-semibold text-light">
                                <i class="fa-solid ${esc(r.icon)} me-1 opacity-75"></i>${esc(r.title)}
                            </div>
                            ${formatRankBadge(r.rank, r.total_peers, r.top_pct, false)}
                        </div>
                        <div class="fs-5 fw-bold text-white">${esc(r.value_label)}</div>
                        <div class="progress wrapped-progress my-1" style="height:5px;">
                            <div class="progress-bar ${barColor}" style="width:${fillPct}%"></div>
                        </div>
                        <div class="d-flex justify-content-between text-muted" style="font-size:0.72rem;">
                            <span>Обошёл ${r.beat_pct}% коллег</span>
                        </div>
                        <div class="text-muted text-truncate" style="font-size:0.72rem;" title="${esc(r.leader_label)}">${esc(r.leader_label)}</div>
                    </div>
                </div>`;
            }
            $("#plr-rankings-grid").html(rHtml);
        } else {
            $("#plr-rankings-grid").html('<div class="col-12 text-muted small">Недостаточно данных для сравнения с другими игроками.</div>');
        }

        if (benchmarks.length > 0) {
            let bHtml = "";
            for (const b of benchmarks) {
                const maxScale = Math.max(b.leader_val || 0, b.player_val || 0, b.avg_val || 0, 1);
                const playerPct = Math.max(3, Math.min(100, Math.round((b.player_val / maxScale) * 100)));
                const avgPct = Math.max(2, Math.min(98, Math.round((b.avg_val / maxScale) * 100)));
                const diffCls = b.is_above_avg ? "text-success" : "text-warning";
                const fillCls = b.is_above_avg ? "" : "below-avg";
                bHtml += `<div class="benchmark-row">
                    <div class="d-flex justify-content-between align-items-baseline gap-2 small">
                        <span class="text-light fw-semibold">${esc(b.label)}</span>
                        <span><b class="text-white">${esc(b.player_text)}</b> <span class="${diffCls} ms-1" style="font-size:0.76rem;">(${esc(b.diff_from_avg)})</span></span>
                    </div>
                    <div class="benchmark-track">
                        <div class="benchmark-fill ${fillCls}" style="width:${playerPct}%"></div>
                        <div class="benchmark-avg-marker" style="left:${avgPct}%" title="Среднее по станции: ${esc(b.avg_text)}"></div>
                    </div>
                    <div class="d-flex justify-content-between text-muted" style="font-size:0.73rem;">
                        <span>Среднее (жёлтая черта): <b class="text-warning">${esc(b.avg_text)}</b></span>
                        <span>Рекорд #1: <b class="text-info">${esc(b.leader_text)}</b></span>
                    </div>
                </div>`;
            }
            $("#plr-benchmarks-list").html(bHtml);
        } else {
            $("#plr-benchmarks-list").html('<div class="text-muted small">Нет данных для сравнения.</div>');
        }
    }

    function renderPlayerLastPhrases() {
        const list = state.playerData?.deaths?.last_phrases || [];
        if (list.length === 0) {
            $("#plr-last-phrases").html('<div class="text-muted small">Предсмертных фраз не найдено.</div>');
            return;
        }
        const slice = [];
        const take = Math.min(4, list.length);
        for (let i = 0; i < take; i++) {
            slice.push(list[(state.plrPhraseOffset + i) % list.length]);
        }
        $("#plr-last-phrases").html(slice.map(q =>
            `<div class="quote-card medbay-quote">
                <div class="fst-italic text-white">«${esc(q.text)}»</div>
                <div class="small text-muted">${esc(q.author)} (${esc(q.role)}) · <a class="wrapped-link" href="/round/${q.round_id}">#${q.round_id}</a></div>
            </div>`
        ).join(""));
    }

    function renderPlayerDeathMap(pts, imgUrl, mapTitle) {
        const canvas = document.getElementById("plr-deathmap-canvas");
        if (!canvas) return;
        const ctx = canvas.getContext("2d");
        loadNanomap(imgUrl, img => {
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
                ctx.fillStyle = "rgba(255,255,255,0.85)";
                ctx.font = "bold 28px sans-serif";
                ctx.textAlign = "center";
                ctx.fillText(`Нет зафиксированных смертей на ${mapTitle || "станции"}`, 512, 512);
            }
        });
    }

    // ==================== STORY MODE ====================
    function buildServerStorySlides(d) {
        const ov = d.overview;
        const ce = d.chaos_and_economy;
        const hof = d.hall_of_fame;
        const dem = d.democracy || {};
        const topMode = (d.top_modes || [])[0];
        const topMap = (d.top_maps || [])[0];
        const topHero = (hof.top_workaholics || [])[0];
        const topKiller = (hof.top_killers || [])[0];
        const topUplink = (d.antag_meta.top_uplink_items || [])[0];
        const topRating = (dem.ratings || []).find(r => r.key === "generic_rating");
        const bestRatedMode = (dem.best_rated_modes || [])[0];
        const worstRatedMode = (dem.worst_rated_modes || [])[0];
        const phrase = (hof.last_phrases || [])[0];

        return [
            {
                badge: "ГЛАВА 1 · МАСШТАБ ГОДА",
                title: `Год ${d.year} на Tau Ceti Station`,
                hero: fmtNum(ov.total_rounds),
                heroLabel: "космических смен сыграно за год",
                stats: [
                    { k: "Часов в космосе", v: fmtNum(ov.total_hours) },
                    { k: "Выходов экипажа", v: fmtNum(ov.total_crew_entries) },
                    { k: "Уникальных героев", v: fmtNum(ov.unique_characters) },
                ],
                foot: ov.has_prev_year
                    ? `Сравнение с ${ov.prev_year}: ${ov.rounds_delta_pct >= 0 ? "+" : ""}${ov.rounds_delta_pct}% по раундам и ${ov.avg_crew_delta_pct >= 0 ? "+" : ""}${ov.avg_crew_delta_pct}% по экипажу`
                    : `Пиковый онлайн смены: ${ov.peak_crew} человек`,
            },
            {
                badge: "ГЛАВА 2 · ВЫЖИВАНИЕ И ХАОС",
                title: "Цена спокойной смены",
                hero: `${ov.survival_rate}%`,
                heroLabel: "средняя выживаемость экипажа",
                syndie: true,
                stats: [
                    { k: "Смертей всего", v: fmtNum(ce.total_deaths) },
                    { k: "Ядерных взрывов", v: fmtNum(ce.nuked_count) },
                    { k: "Призывов Нар-Си", v: fmtNum(ce.narsie_count) },
                    { k: "Буллинг клоуна", v: fmtNum(ce.clown_abuse) },
                ],
                foot: ce.bloodiest_round?.round_id
                    ? `Самая кровавая смена — #${ce.bloodiest_round.round_id} (${ce.bloodiest_round.label})`
                    : `Отправлено ${fmtNum(ce.faxes_sent)} факсов в ЦК`,
            },
            {
                badge: "ГЛАВА 3 · ПРОФЕССИИ И АНАРХИЯ",
                title: "Кто держал станцию на плаву",
                hero: `${ce.captainless_pct}%`,
                heroLabel: "смен прошли без единого Капитана",
                stats: [
                    { k: "Главная карта", v: topMap ? topMap.name : "—" },
                    { k: "Главный режим", v: topMode ? topMode.name : "—" },
                    { k: "Опасная профессия", v: (hof.deadliest_jobs && hof.deadliest_jobs[0]) ? `${hof.deadliest_jobs[0].job} (${hof.deadliest_jobs[0].death_rate}%)` : "—" },
                ],
                foot: `Добыто ${fmtNum(ce.ore_mined)} руды и уничтожено ${fmtNum(ce.anomalies_destroyed)} аномалий`,
            },
            {
                badge: "ГЛАВА 4 · ДЕМОКРАТИЯ И ОЦЕНКИ",
                title: "Глас народа станции",
                hero: topRating ? `${topRating.avg.toFixed(2)} / 5` : `${100 - Math.round(dem.transfer_continue_pct || 0)}%`,
                heroLabel: topRating ? "средняя оценка раунда игроками" : "голосов за скорейший шаттл",
                stats: [
                    { k: "Лучший режим", v: bestRatedMode ? `${bestRatedMode.mode} (${bestRatedMode.avg.toFixed(2)})` : "—" },
                    { k: "Душный режим", v: worstRatedMode ? `${worstRatedMode.mode} (${worstRatedMode.avg.toFixed(2)})` : "—" },
                    { k: "Уйти в крио (трансфер)", v: `${fmtNum(dem.transfer_end)} из ${fmtNum(dem.transfer_total)}` },
                ],
                foot: (dem.custom_polls && dem.custom_polls[0])
                    ? `Админ-опрос года: «${dem.custom_polls[0].question}» → ${dem.custom_polls[0].winner}`
                    : "Демократия работала без сбоев",
            },
            {
                badge: "ГЛАВА 5 · СИНДИКАТ",
                title: "Тайная война в тенях",
                hero: topUplink ? topUplink.name : "Аплинк",
                heroLabel: topUplink ? `главный хит Аплинка (${topUplink.count} покупок · ${topUplink.winrate}% WR)` : "главный выбор агентов",
                syndie: true,
                stats: [
                    { k: "Антагов (ckey)", v: fmtNum(ov.unique_antag_ckeys) },
                    { k: "Раундов с рольками", v: fmtNum(d.antag_meta.total_antag_rounds) },
                    { k: "Корги Ян на мясо", v: `${fmtNum(d.antag_meta.ian_meat_count)} раз` },
                ],
                foot: `Ликвидировано ядерных оперативников: ${fmtNum(ce.ops_killed)}`,
            },
            {
                badge: "ГЛАВА 6 · ЛЕГЕНДЫ ГОДА",
                title: "Лица в истории Tau Ceti",
                hero: topHero ? topHero.name : "Экипаж",
                heroLabel: topHero ? `главный работяга года (${topHero.count} смен)` : "главный герой",
                stats: [
                    { k: "Самый опасный", v: topKiller ? `${topKiller.name} (${topKiller.count})` : "—" },
                    { k: "Миллионер смены", v: hof.richest_shift?.label || "—" },
                    { k: "Топ Капитан", v: (hof.top_captains && hof.top_captains[0]) ? `${hof.top_captains[0].name} (${hof.top_captains[0].count})` : "—" },
                ],
                foot: phrase ? `Цитата года: «${phrase.text}» — ${phrase.author}` : "Станция ждёт новых героев!",
            },
            {
                badge: "ФИНАЛ · ПОСТЕР ГОДА",
                title: `Итоги ${d.year} готовы к шерингу!`,
                isPosterSlide: true,
            },
        ];
    }

    function buildPlayerStorySlides(d) {
        const favJob = (d.crew.top_jobs || [])[0];
        const buddy = (d.crew.combat_buddies || [])[0];
        const nemesis = (d.deaths.top_nemesis || [])[0];
        const topVictim = (d.deaths.top_victims || [])[0];
        const topRole = (d.antag.top_roles || [])[0];
        const topBuy = (d.antag.top_uplink_items || [])[0];
        const phrase = (d.deaths.last_phrases || [])[0];
        const titleId = d.ckey ? d.ckey.toUpperCase() : (d.characters[0] || "Сотрудник");

        return [
            {
                badge: "ЛИЧНОЕ ДЕЛО · СТАРТ",
                title: `Привет, ${titleId}! Вот твой ${d.year} год`,
                hero: fmtNum(d.crew.total_shifts),
                heroLabel: `смен за экипаж за ${fmtNum(d.crew.active_days)} активных дней`,
                stats: [
                    { k: "Любимая должность", v: favJob ? `${favJob.name} (${favJob.count})` : "—" },
                    { k: "Любимая карта", v: d.crew.favorite_map || "—" },
                    { k: "Прайм-тайм", v: d.crew.favorite_daytime || "—" },
                ],
                foot: d.percentiles && d.percentiles[0] ? `Достижение: ${d.percentiles[0].label}` : "Добро пожаловать на борт!",
            },
            {
                badge: "ТВОЙ РАНГ НА СТАНЦИИ",
                title: d.archetype.title,
                hero: (d.rankings && d.rankings[0])
                    ? (d.rankings[0].rank === 1 ? `#1 ${d.rankings[0].title}` : `#${d.rankings[0].rank} из ${fmtNum(d.rankings[0].total_peers)}`)
                    : d.archetype.subtitle,
                heroLabel: (d.rankings && d.rankings[0])
                    ? `${d.rankings[0].title}: ${d.rankings[0].value_label} (обошёл ${d.rankings[0].beat_pct}% коллег)`
                    : d.archetype.description,
                syndie: d.archetype.theme === "syndicate",
                stats: (d.rankings && d.rankings.length > 0)
                    ? d.rankings.slice(0, 4).map(r => ({
                        k: r.title,
                        v: r.rank === 1 ? `🏆 #1 (${r.value_label})` : `#${r.rank} · Топ-${r.top_pct}% (${r.value_label})`
                    }))
                    : (d.percentiles || []).slice(0, 3).map(p => ({ k: "Перцентиль", v: p.label })),
                foot: d.crawler_hours > 0 ? `Всего наиграно на Tau Ceti: ${fmtNum(d.crawler_hours)} часов` : d.archetype.description,
            },
            {
                badge: "БОЕВЫЕ ТОВАРИЩИ",
                title: buddy ? `Главный напарник — ${buddy.name}` : "Одинокий волк космоса",
                hero: buddy ? `${fmtNum(buddy.count)} смен` : `${fmtNum(d.crew.total_shifts)} смен`,
                heroLabel: buddy ? "вы провели в одном экипаже плечом к плечу" : "ты чаще полагался только на себя",
                stats: (d.crew.combat_buddies || []).slice(1, 4).map(b => ({ k: "Также рядом", v: `${b.name} (${b.count})` })),
                foot: `Любимая раса: ${d.crew.favorite_species || "Human"} · Указов/факсов: ${fmtNum(d.crew.announces_count + d.crew.faxes_count)}`,
            },
            {
                badge: "МЕДКАРТА И НЕУДАЧИ",
                title: "Цена работы на NanoTrasen",
                hero: `${d.crew.survival_rate}%`,
                heroLabel: `выживаемости при ${fmtNum(d.deaths.total_deaths)} смертях`,
                stats: [
                    { k: "Главная угроза", v: d.deaths.main_cause },
                    { k: "Главный Немезис", v: nemesis ? `${nemesis.name} (${nemesis.count}x)` : "Нет" },
                    { k: "Средняя минута смерти", v: d.deaths.avg_death_min > 0 ? `${d.deaths.avg_death_min}-я мин.` : "—" },
                ],
                foot: phrase ? `Последние слова: «${phrase.text}»` : "Медбей всегда рядом",
            },
            {
                badge: "НА ПРИЦЕЛЕ И В БОЮ",
                title: "Контракты и твои фраги",
                hero: fmtNum(d.deaths.kills_total || 0),
                heroLabel: "противников повержено тобой за год",
                stats: [
                    { k: "Контрактов на тебя", v: fmtNum(d.targeted.times_targeted) },
                    { k: "Пережито покушений", v: `${d.targeted.survival_pct}%` },
                    { k: "Частая жертва", v: topVictim ? `${topVictim.name} (${topVictim.count}x)` : "—" },
                ],
                foot: d.deaths.self_kills > 0 ? `Самоподрывов и суицидов: ${d.deaths.self_kills}` : `Медалей и ачивок за год: ${(d.targeted.medals || []).length + (d.targeted.achievements || []).length}`,
            },
            {
                badge: "СЕКРЕТНОЕ ДОСЬЕ СИНДИКАТА",
                title: d.has_antag_data ? "Операции в тенях" : "Безупречная репутация",
                hero: d.has_antag_data ? `${d.antag.winrate}% WR` : "0 ролей",
                heroLabel: d.has_antag_data ? `за ${d.antag.antag_rounds} раундов на рольках (ΔMMR ${d.antag.year_mmr_delta >= 0 ? "+" : ""}${d.antag.year_mmr_delta})` : "агент Синдиката внутри тебя ещё спит",
                syndie: d.has_antag_data,
                stats: d.has_antag_data ? [
                    { k: "Главная роль", v: topRole ? `${topRole.name} (${topRole.count})` : "—" },
                    { k: "Хит Аплинка", v: topBuy ? `${topBuy.name} (${topBuy.count}x)` : "—" },
                    { k: "Потрачено TC", v: `${fmtNum(d.antag.total_tc_spent)} TC` },
                ] : [],
                foot: d.has_antag_data ? `Целей выполнено: ${d.antag.completed_objectives} из ${d.antag.total_objectives} (${d.antag.objective_rate}%)` : "Центком гордится твоей лояльностью!",
            },
            {
                badge: "ФИНАЛ · ТВОЯ КАРТОЧКА",
                title: `Поделись итогами ${d.year} в Discord и Telegram!`,
                isPosterSlide: true,
            },
        ];
    }

    function openStoryMode() {
        const slides = (state.mode === "player" && state.playerData)
            ? buildPlayerStorySlides(state.playerData)
            : (state.serverData ? buildServerStorySlides(state.serverData) : []);
        if (slides.length === 0) return;

        state.story.open = true;
        state.story.slides = slides;
        state.story.idx = 0;
        state.story.paused = false;

        $("body").addClass("story-open");
        $("#wrapped-story-overlay").removeClass("d-none paused");
        $("#story-play-pause").html('<i class="fa-solid fa-pause"></i>');
        $("#story-header-label").text(
            state.mode === "player" && state.playerData
                ? `TAU CETI WRAPPED ${state.year} · ${(state.playerData.ckey || state.playerData.characters[0] || "ДОСЬЕ").toUpperCase()}`
                : `TAU CETI WRAPPED ${state.year} · ИТОГИ СТАНЦИИ`
        );

        renderStorySlide();
    }

    function closeStoryMode() {
        state.story.open = false;
        clearTimeout(state.story.timer);
        $("body").removeClass("story-open");
        $("#wrapped-story-overlay").addClass("d-none");
    }

    function toggleStoryPause() {
        state.story.paused = !state.story.paused;
        $("#wrapped-story-overlay").toggleClass("paused", state.story.paused);
        $("#story-play-pause").html(state.story.paused ? '<i class="fa-solid fa-play"></i>' : '<i class="fa-solid fa-pause"></i>');
        clearTimeout(state.story.timer);
        if (!state.story.paused && state.story.idx < state.story.slides.length - 1) {
            state.story.timer = setTimeout(() => stepStory(1), 7000);
        }
    }

    function stepStory(delta) {
        if (!state.story.open) return;
        const nextIdx = state.story.idx + delta;
        if (nextIdx < 0) return;
        if (nextIdx >= state.story.slides.length) {
            closeStoryMode();
            return;
        }
        state.story.idx = nextIdx;
        renderStorySlide();
    }

    function renderStorySlide() {
        clearTimeout(state.story.timer);
        const slides = state.story.slides;
        const idx = state.story.idx;
        const slide = slides[idx];

        let progHtml = "";
        for (let i = 0; i < slides.length; i++) {
            const cls = i < idx ? "done" : (i === idx ? "active" : "");
            progHtml += `<div class="story-progress-seg ${cls}"><div class="story-progress-fill"></div></div>`;
        }
        $("#story-progress-bar").html(progHtml);
        $("#story-counter").text(`${idx + 1} / ${slides.length}`);
        $("#story-next").html(idx === slides.length - 1 ? 'Готово <i class="fa-solid fa-check ms-1"></i>' : 'Далее <i class="fa-solid fa-arrow-right ms-1"></i>');
        $("#story-prev").prop("disabled", idx === 0);

        if (slide.isPosterSlide) {
            $("#story-stage").html(`
                <div class="badge bg-info text-dark mb-2">${esc(slide.badge)}</div>
                <h3 class="fw-bold mb-3">${esc(slide.title)}</h3>
                <div class="mb-3">
                    <canvas id="story-poster-preview" width="1200" height="630" style="max-width:100%;height:auto;border-radius:10px;border:1px solid #38bdf8;box-shadow:0 12px 32px rgba(0,0,0,0.6);"></canvas>
                </div>
                <div class="d-flex flex-wrap justify-content-center gap-2" style="position:relative;z-index:5;">
                    <button type="button" class="btn btn-sm btn-info fw-semibold" id="story-btn-copy-img"><i class="fa-regular fa-copy me-1"></i>Скопировать картинку</button>
                    <button type="button" class="btn btn-sm btn-success fw-semibold" id="story-btn-dl-img"><i class="fa-solid fa-download me-1"></i>Скачать PNG</button>
                    <button type="button" class="btn btn-sm btn-outline-info" id="story-btn-copy-url"><i class="fa-solid fa-link me-1"></i>Ссылка</button>
                    <button type="button" class="btn btn-sm btn-outline-light" id="story-btn-to-full">К полному досье</button>
                </div>
            `);
            const previewCanvas = document.getElementById("story-poster-preview");
            if (previewCanvas) drawPosterToCanvas(previewCanvas);
            $("#story-btn-copy-img").on("click", () => copyPosterToClipboard("#story-btn-copy-img"));
            $("#story-btn-dl-img").on("click", downloadPosterPNG);
            $("#story-btn-copy-url").on("click", function () {
                copyTextWithFeedback(window.location.href, $(this), '<i class="fa-solid fa-check me-1"></i>Скопировано!');
            });
            $("#story-btn-to-full").on("click", closeStoryMode);
            return;
        }

        const statsHtml = (slide.stats || []).map(st =>
            `<div class="story-stat-box">
                <div class="small text-muted mb-1">${esc(st.k)}</div>
                <div class="fw-bold text-white fs-5">${esc(st.v)}</div>
            </div>`
        ).join("");

        $("#story-stage").html(`
            <div class="badge ${slide.syndie ? "bg-danger" : "bg-info text-dark"} mb-2">${esc(slide.badge)}</div>
            <h3 class="fw-bold mb-3">${esc(slide.title)}</h3>
            <div class="story-hero-num ${slide.syndie ? "story-syndie-num" : ""}" id="story-hero-num">${esc(slide.hero)}</div>
            <div class="text-light opacity-75 mt-2 mx-auto" style="max-width:580px;">${esc(slide.heroLabel)}</div>
            ${statsHtml ? `<div class="story-stat-grid">${statsHtml}</div>` : ""}
            ${slide.foot ? `<div class="small text-warning mt-3">${esc(slide.foot)}</div>` : ""}
        `);

        animateCountUp(document.getElementById("story-hero-num"), slide.hero);

        if (!state.story.paused && idx < slides.length - 1) {
            state.story.timer = setTimeout(() => stepStory(1), 7000);
        }
    }

    function animateCountUp(el, rawText) {
        if (!el || !rawText) return;
        const clean = String(rawText).trim();
        // Only animate pure integers/percentages like "1 292" or "64.5%"
        const match = clean.match(/^([\d\s\u00a0]+)(%)?$/);
        if (!match) return;
        const target = parseInt(match[1].replace(/[\s\u00a0]/g, ""), 10);
        if (isNaN(target) || target <= 0) return;
        const suffix = match[2] || "";
        const duration = 550;
        const start = performance.now();
        function frame(now) {
            const t = Math.min(1, (now - start) / duration);
            const eased = 1 - Math.pow(1 - t, 3);
            const cur = Math.round(target * eased);
            el.textContent = fmtNum(cur) + suffix;
            if (t < 1) requestAnimationFrame(frame);
            else el.textContent = clean;
        }
        requestAnimationFrame(frame);
    }

    // ==================== POSTER CANVAS (1200x630) ====================
    function drawPoster() {
        const canvas = document.getElementById("wrapped-poster-canvas");
        if (canvas) drawPosterToCanvas(canvas);
    }

    function getPosterThemeColors(isPlayer) {
        const theme = isPlayer ? (state.playerData.archetype.theme || "nt") : "nt";
        switch (theme) {
            case "syndicate":
                return { c0: "#3f0608", c1: "#140307", accent: "#ef4444", sub: "#fca5a5" };
            case "medbay":
                return { c0: "#08353d", c1: "#07151c", accent: "#00c5bd", sub: "#67e8f9" };
            case "gold":
                return { c0: "#422f09", c1: "#171105", accent: "#fbbf24", sub: "#fde68a" };
            default:
                return { c0: "#0f2240", c1: "#070c17", accent: "#38bdf8", sub: "#93c5fd" };
        }
    }

    function drawPosterToCanvas(canvas) {
        const ctx = canvas.getContext("2d");
        const isPlayer = state.mode === "player" && state.playerData;
        const pal = getPosterThemeColors(isPlayer);

        // Background
        const bgGrad = ctx.createLinearGradient(0, 0, 1200, 630);
        bgGrad.addColorStop(0, pal.c0);
        bgGrad.addColorStop(1, pal.c1);
        ctx.fillStyle = bgGrad;
        ctx.fillRect(0, 0, 1200, 630);

        // Subtle HUD grid & border
        ctx.strokeStyle = "rgba(255, 255, 255, 0.04)";
        ctx.lineWidth = 1;
        for (let gx = 40; gx < 1200; gx += 60) {
            ctx.beginPath(); ctx.moveTo(gx, 20); ctx.lineTo(gx, 610); ctx.stroke();
        }
        ctx.strokeStyle = pal.accent;
        ctx.lineWidth = 4;
        ctx.strokeRect(20, 20, 1160, 590);

        // Header
        ctx.fillStyle = pal.sub;
        ctx.font = "bold 20px Verdana, sans-serif";
        ctx.textAlign = "left";
        ctx.fillText(`TAU CETI STATION · ИТОГИ ${state.year} ГОДА`, 55, 68);

        if (!isPlayer && state.serverData) {
            const d = state.serverData;
            ctx.fillStyle = "#ffffff";
            ctx.font = "bold 42px Verdana, sans-serif";
            ctx.fillText("ХРОНИКА СТАНЦИИ", 55, 122);

            const cards = [
                { k: "СМЕН ЗА ГОД", v: fmtNum(d.overview.total_rounds), s: `${fmtNum(d.overview.total_hours)} ч. в космосе` },
                { k: "ВЫХОДОВ ЭКИПАЖА", v: fmtNum(d.overview.total_crew_entries), s: `Пик: ${d.overview.peak_crew} чел.` },
                { k: "СМЕРТЕЙ / ЯДЕРОК", v: `${fmtNum(d.chaos_and_economy.total_deaths)} / ${d.chaos_and_economy.nuked_count}`, s: `Без Капитана: ${d.chaos_and_economy.captainless_pct}%` },
                { k: "БУЛЛИНГ КЛОУНА", v: fmtNum(d.chaos_and_economy.clown_abuse), s: `Яна на мясо: ${d.antag_meta.ian_meat_count}x` },
            ];
            drawPosterCards(ctx, cards, 55, 165, pal.accent);

            const topMode = (d.top_modes || [])[0];
            const topUplink = (d.antag_meta.top_uplink_items || [])[0];
            const topHero = (d.hall_of_fame.top_workaholics || [])[0];
            ctx.fillStyle = "#e2e8f0";
            ctx.font = "20px Verdana, sans-serif";
            ctx.fillText(`Главный режим: ${topMode ? `${topMode.name} (${topMode.count})` : "—"}`, 55, 445, 760);
            ctx.fillText(`Хит Аплинка: ${topUplink ? `${topUplink.name} (${topUplink.count}x)` : "—"}`, 55, 485, 760);
            ctx.fillText(`Главный работяга: ${topHero ? `${topHero.name} (${topHero.count} смен)` : "—"}`, 55, 525, 760);

            drawPosterSparkline(ctx, (d.monthly_activity || []).map(m => m.rounds), 840, 410, 305, 130, pal.accent, "Смены по месяцам");
        } else if (isPlayer) {
            const d = state.playerData;
            const titleId = d.ckey ? d.ckey.toUpperCase() : (d.characters[0] || "СОТРУДНИК");
            ctx.fillStyle = "#ffffff";
            ctx.font = "bold 36px Verdana, sans-serif";
            ctx.fillText(`${titleId} — ${d.archetype.title}`, 55, 120, 820);

            ctx.fillStyle = "#fbbf24";
            ctx.font = "19px Verdana, sans-serif";
            ctx.fillText(d.archetype.subtitle, 55, 152, 820);

            if (d.percentiles && d.percentiles.length > 0) {
                const topBadges = d.percentiles.slice(0, 2);
                topBadges.forEach((pb, bi) => {
                    const bx = 875;
                    const by = 42 + bi * 50;
                    ctx.fillStyle = pb.rank === 1 ? "rgba(180, 83, 9, 0.45)" : "rgba(15, 23, 42, 0.85)";
                    ctx.fillRect(bx, by, 270, 40);
                    ctx.strokeStyle = "#fbbf24";
                    ctx.lineWidth = pb.rank === 1 ? 2.5 : 1.5;
                    ctx.strokeRect(bx, by, 270, 40);
                    ctx.fillStyle = pb.rank === 1 ? "#fef08a" : "#fde68a";
                    ctx.font = "bold 13px Verdana, sans-serif";
                    ctx.textAlign = "center";
                    ctx.fillText(pb.label, bx + 135, by + 25, 252);
                });
                ctx.textAlign = "left";
            }

            const cards = [
                { k: "СМЕН ЗА ЭКИПАЖ", v: fmtNum(d.crew.total_shifts), s: `${d.crew.active_days} активных дней` },
                { k: "ВЫЖИВАЕМОСТЬ", v: `${d.crew.survival_rate}%`, s: `Смертей: ${d.deaths.total_deaths} · Фрагов: ${d.deaths.kills_total || 0}` },
                { k: "АНТАГ-РАУНДОВ", v: fmtNum(d.antag.antag_rounds), s: `Винрейт: ${d.antag.winrate}%` },
                { k: "ЦЕЛЬЮ СИНДИКАТА", v: fmtNum(d.targeted.times_targeted), s: `Пережито: ${d.targeted.survival_pct}%` },
            ];
            drawPosterCards(ctx, cards, 55, 185, pal.accent);

            const favJob = (d.crew.top_jobs || [])[0];
            const jobRankNote = favJob && favJob.rank > 0 && (favJob.rank <= 10 || favJob.top_pct <= 25)
                ? (favJob.rank <= 3 ? ` · #${favJob.rank} на станции` : ` · Топ-${favJob.top_pct}%`)
                : "";
            const buddy = (d.crew.combat_buddies || [])[0];
            const nemesis = (d.deaths.top_nemesis || [])[0];
            ctx.fillStyle = "#e2e8f0";
            ctx.font = "19px Verdana, sans-serif";
            ctx.fillText(`Должность: ${favJob ? `${favJob.name} (${favJob.count}${jobRankNote})` : "—"} · Карта: ${d.crew.favorite_map || "—"}`, 55, 445, 760);
            ctx.fillText(`Боевой товарищ: ${buddy ? `${buddy.name} (${buddy.count} совм. смен)` : "—"}`, 55, 485, 760);
            ctx.fillText(`Немезис: ${nemesis ? `${nemesis.name} (${nemesis.count}x)` : "Нет"} · Причина: ${d.deaths.main_cause}`, 55, 525, 760);

            drawPosterSparkline(ctx, (d.crew.monthly || []).map(m => m.crew_shifts + m.antag_rounds), 840, 410, 305, 130, pal.accent, "Активность по месяцам");
        }

        ctx.fillStyle = "#94a3b8";
        ctx.font = "15px Verdana, sans-serif";
        ctx.textAlign = "right";
        ctx.fillText("ssstatistics · ProjectTau /wrapped", 1145, 586);
    }

    function drawPosterCards(ctx, cards, startX, y, accentColor) {
        const w = 258, h = 190, gap = 24;
        cards.forEach((c, idx) => {
            const x = startX + idx * (w + gap);
            ctx.fillStyle = "rgba(15, 23, 42, 0.84)";
            ctx.fillRect(x, y, w, h);
            ctx.strokeStyle = accentColor;
            ctx.lineWidth = 2;
            ctx.strokeRect(x, y, w, h);

            ctx.fillStyle = "#94a3b8";
            ctx.font = "bold 14px Verdana, sans-serif";
            ctx.textAlign = "left";
            ctx.fillText(c.k, x + 18, y + 36, w - 32);

            ctx.fillStyle = "#ffffff";
            ctx.font = "bold 38px Verdana, sans-serif";
            ctx.fillText(c.v, x + 18, y + 104, w - 32);

            ctx.fillStyle = accentColor;
            ctx.font = "16px Verdana, sans-serif";
            ctx.fillText(c.s, x + 18, y + 154, w - 32);
        });
    }

    function drawPosterSparkline(ctx, values, x, y, w, h, color, label) {
        ctx.fillStyle = "rgba(15, 23, 42, 0.72)";
        ctx.fillRect(x, y, w, h);
        ctx.strokeStyle = "rgba(148, 163, 184, 0.3)";
        ctx.lineWidth = 1;
        ctx.strokeRect(x, y, w, h);

        ctx.fillStyle = "#94a3b8";
        ctx.font = "bold 12px Verdana, sans-serif";
        ctx.textAlign = "left";
        ctx.fillText(label, x + 12, y + 20);

        const maxVal = Math.max(...values, 1);
        const barGap = 4;
        const innerW = w - 24;
        const barW = Math.floor((innerW - barGap * 11) / 12);
        const baseY = y + h - 22;
        const maxBarH = h - 50;

        values.slice(0, 12).forEach((v, idx) => {
            const bh = Math.max(3, Math.round((v / maxVal) * maxBarH));
            const bx = x + 12 + idx * (barW + barGap);
            ctx.fillStyle = v > 0 ? color : "rgba(148, 163, 184, 0.2)";
            ctx.fillRect(bx, baseY - bh, barW, bh);

            ctx.fillStyle = "#64748b";
            ctx.font = "9px Verdana, sans-serif";
            ctx.textAlign = "center";
            ctx.fillText(MONTHS_RU[idx][0], bx + barW / 2, y + h - 8);
        });
        ctx.textAlign = "left";
    }

    function downloadPosterPNG() {
        const canvas = document.getElementById("wrapped-poster-canvas");
        if (!canvas) return;
        const link = document.createElement("a");
        const suffix = state.mode === "player" ? (state.ckey || state.chars[0] || "player") : "station";
        link.download = `tauceti-wrapped-${state.year}-${suffix}.png`;
        link.href = canvas.toDataURL("image/png");
        link.click();
    }

    function copyPosterToClipboard(btnSel) {
        const canvas = document.getElementById("wrapped-poster-canvas");
        const btn = $(btnSel);
        if (!canvas) return;
        if (!navigator.clipboard || typeof ClipboardItem === "undefined" || !navigator.clipboard.write) {
            const orig = btn.html();
            btn.html('<i class="fa-solid fa-circle-info me-1"></i> Скачайте PNG рядом');
            setTimeout(() => btn.html(orig), 2200);
            return;
        }
        canvas.toBlob(blob => {
            if (!blob) return;
            navigator.clipboard.write([new ClipboardItem({ "image/png": blob })]).then(() => {
                const orig = btn.html();
                btn.html('<i class="fa-solid fa-check me-1"></i> Скопировано PNG!');
                setTimeout(() => btn.html(orig), 2000);
            }).catch(() => {
                const orig = btn.html();
                btn.html('<i class="fa-solid fa-circle-info me-1"></i> Скачайте PNG рядом');
                setTimeout(() => btn.html(orig), 2200);
            });
        }, "image/png");
    }

    function copyTextWithFeedback(text, btn, successHtml) {
        if (!navigator.clipboard) return;
        navigator.clipboard.writeText(text).then(() => {
            const orig = btn.html();
            btn.html(successHtml);
            setTimeout(() => btn.html(orig), 1800);
        });
    }

    // ==================== TABLE & CHART HELPERS ====================
    function renderProgressList(sel, rows, barColorClass) {
        if (!rows || rows.length === 0) {
            $(sel).html('<div class="text-muted small">Нет данных</div>');
            return;
        }
        const total = rows.reduce((acc, r) => acc + (r.count || 0), 0) || 1;
        const top = rows.slice(0, 6);
        const maxCnt = Math.max(...top.map(r => r.count || 0), 1);
        let html = "";
        for (const r of top) {
            const sharePct = Math.round((r.count * 1000) / total) / 10;
            const barPct = Math.max(4, Math.round((r.count * 100) / maxCnt));
            const rankBadge = formatRankBadge(r.rank, r.peers, r.top_pct, true);
            html += `<div class="mb-2">
                <div class="d-flex justify-content-between small">
                    <span class="text-truncate me-2">${esc(r.name)}${rankBadge}</span>
                    <span class="text-nowrap"><b>${fmtNum(r.count)}</b> <span class="text-muted">(${sharePct}%)</span></span>
                </div>
                <div class="progress wrapped-progress" style="height:7px;">
                    <div class="progress-bar ${barColorClass || "bg-info"}" style="width:${barPct}%"></div>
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
        rows.forEach((r, idx) => {
            let nameHtml = esc(r.name);
            if (clickMode === "char") {
                nameHtml = `<span class="wrapped-clickable wrapped-char-trigger" data-char="${esc(r.name)}">${esc(r.name)}</span>`;
            } else if (clickMode === "ckey") {
                nameHtml = `<span class="wrapped-clickable wrapped-ckey-trigger" data-ckey="${esc(r.name)}">${esc(r.name)}</span>`;
            }
            const rankBadge = formatRankBadge(r.rank, r.peers, r.top_pct, true);
            html += `<tr><td class="text-muted">${idx + 1}</td><td>${nameHtml}${rankBadge}</td><td class="text-end fw-bold">${fmtNum(r.count)}</td></tr>`;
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
            const rankBadge = formatRankBadge(r.rank, r.peers, r.top_pct, true);
            html += `<tr>
                <td>${nameHtml}${rankBadge}</td>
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

    function renderStealTable(sel, rows) {
        if (!rows || rows.length === 0) {
            $(sel).html('<tbody><tr><td class="text-muted">Нет данных</td></tr></tbody>');
            return;
        }
        let html = `<thead><tr><th>Цель</th><th class="text-end">Заказов</th><th class="text-end">Успех</th></tr></thead><tbody>`;
        for (const r of rows) {
            const cls = r.success_rate >= 45 ? "text-success" : (r.success_rate < 30 ? "text-danger" : "text-warning");
            html += `<tr><td>${esc(r.name)}</td><td class="text-end">${fmtNum(r.attempts)}</td><td class="text-end fw-bold ${cls}">${r.success_rate}%</td></tr>`;
        }
        html += "</tbody>";
        $(sel).html(html);
    }

    function renderDeadliestJobsTable(sel, rows) {
        if (!rows || rows.length === 0) {
            $(sel).html('<tbody><tr><td class="text-muted">Нет данных</td></tr></tbody>');
            return;
        }
        let html = `<thead><tr><th>Должность</th><th class="text-end">Смертей/Смен</th><th class="text-end">%</th></tr></thead><tbody>`;
        for (const r of rows) {
            html += `<tr>
                <td>${esc(r.job)}</td>
                <td class="text-end text-muted">${fmtNum(r.deaths)} / ${fmtNum(r.shifts)}</td>
                <td class="text-end fw-bold text-danger">${r.death_rate}%</td>
            </tr>`;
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

    $(document).ready(init);
})();
