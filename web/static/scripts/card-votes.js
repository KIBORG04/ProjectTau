(() => {
    "use strict";
    const kinds = {
        phrase: "Последние слова", announcement: "Объявления", flavor: "Описания персонажей",
        achievement: "Достижения", medal: "Медали"
    };
    const element = (tag, text) => {
        const node = document.createElement(tag);
        if (text != null) node.textContent = text;
        return node;
    };
    const signed = n => n > 0 ? "+" + n : String(n);
    async function request(path, body) {
        const response = await fetch(path, body ? {
            method: "POST", keepalive: path === "/api/cards/vote", headers: {"Content-Type": "application/json", "X-Card-Vote": "1"},
            body: JSON.stringify(body)
        } : {});
        if (!response.ok) throw new Error(String(response.status));
        return response.status === 204 ? null : response.json();
    }

    // One queue for the page. Establish the cookie before allowing any vote.
    const FRESH_MS = 30000;
    const MAX_CONFIRMED = 1000;
    const pending = new Map();
    const busy = new Map();
    const confirmed = new Map();
    const confirmedAt = new Map();
    const inflight = new Map();
    let loading = false;
    const key = card => card.kind + ":" + card.id;
    function validCard(card) {
        if (!card || !Object.hasOwn(kinds, card.kind)) return null;
        const id = Number(card.id ?? card.source_id);
        if (!Number.isInteger(id) || id < 1) return null;
        return {kind: card.kind, id};
    }
    function isFresh(k) {
        return confirmed.has(k) && (Date.now() - (confirmedAt.get(k) || 0)) < FRESH_MS;
    }
    function parseDatasetScore(el) {
        const raw = el?.dataset?.score;
        if (raw !== undefined && raw !== "" && Number.isFinite(Number(raw))) {
            return Number(raw);
        }
        return null;
    }
    function remember(card, state) {
        const k = key(card);
        confirmed.set(k, state);
        confirmedAt.set(k, Date.now());
        if (confirmed.size > MAX_CONFIRMED) {
            const oldest = confirmed.keys().next().value;
            confirmed.delete(oldest);
            confirmedAt.delete(oldest);
        }
        copies(card).forEach(widget => widget.render(state, false));
    }
    function copies(card) {
        return document.querySelectorAll(`card-vote[kind="${card.kind}"][source-id="${card.id}"]`);
    }
    function fetchScoresBatch(cards) {
        const batchPromise = (async () => {
            try {
                const rows = await request("/api/cards/scores", {cards});
                const scores = new Map(rows.map(row => [key(row), row]));
                for (const card of cards) {
                    const k = key(card);
                    if (busy.has(k) || pending.has(k)) continue;
                    remember(card, scores.get(k) || {score: 0});
                }
            } catch {
                for (const card of cards) {
                    const k = key(card);
                    if (busy.has(k) || pending.has(k)) continue;
                    copies(card).forEach(widget => widget.failed("Нет связи"));
                }
            } finally {
                for (const card of cards) {
                    const k = key(card);
                    if (inflight.get(k) === batchPromise) inflight.delete(k);
                }
            }
        })();
        for (const card of cards) {
            inflight.set(key(card), batchPromise);
        }
        return batchPromise;
    }
    function schedule(card) {
        pending.set(key(card), card);
        if (!loading) {
            loading = true;
            queueMicrotask(flush);
        }
    }
    async function flush() {
        try {
            while (pending.size) {
                const cards = Array.from(pending.values()).slice(0, 100);
                cards.forEach(card => pending.delete(key(card)));
                await fetchScoresBatch(cards);
            }
        } finally {
            loading = false;
            if (pending.size) {
                loading = true;
                queueMicrotask(flush);
            }
        }
    }
    function preload(rawCards, {force = false, timeoutMs = 1500} = {}) {
        const unique = new Map();
        for (const raw of rawCards || []) {
            const card = validCard(raw);
            if (!card) continue;
            unique.set(key(card), card);
        }
        const toFetch = [];
        const waitPromises = [];
        const seenPromises = new Set();
        for (const [k, card] of unique) {
            if (busy.has(k)) continue;
            if (!force && isFresh(k)) continue;
            if (!force && inflight.has(k)) {
                const p = inflight.get(k);
                if (!seenPromises.has(p)) {
                    seenPromises.add(p);
                    waitPromises.push(p);
                }
                continue;
            }
            pending.delete(k);
            toFetch.push(card);
        }
        for (let i = 0; i < toFetch.length; i += 100) {
            waitPromises.push(fetchScoresBatch(toFetch.slice(i, i + 100)));
        }
        if (!waitPromises.length) return Promise.resolve();
        const all = Promise.all(waitPromises).then(() => {});
        if (!(timeoutMs > 0)) return all;
        return new Promise(resolve => {
            const timer = setTimeout(resolve, timeoutMs);
            all.finally(() => {
                clearTimeout(timer);
                resolve();
            });
        });
    }
    globalThis.CardVotes = {
        preload,
        hasFresh: card => {
            const c = validCard(card);
            return Boolean(c && isFresh(key(c)));
        },
    };
    const observer = new IntersectionObserver(entries => {
        for (const {isIntersecting, target} of entries) {
            if (isIntersecting && target.isConnected) {
                observer.unobserve(target);
                const k = key(target.card);
                if (!isFresh(k) && !inflight.has(k)) {
                    schedule(target.card);
                }
            }
        }
    }, {rootMargin: "160px"});

    class CardVote extends HTMLElement {
        connectedCallback() {
            const card = validCard({kind: this.getAttribute("kind"), id: this.getAttribute("source-id")});
            if (!card) return;
            this.card = card;
            this.setAttribute("role", "group");
            this.setAttribute("aria-label", "Оценка карточки");
            const k = key(card);
            const optimistic = busy.get(k);
            const cached = confirmed.get(k);
            const fresh = isFresh(k);
            if (optimistic) {
                this.render(optimistic, true);
            } else if (cached) {
                this.render(cached, false);
                if (!fresh && !inflight.has(k)) observer.observe(this);
            } else {
                const fallback = parseDatasetScore(this);
                this.render({score: fallback !== null ? fallback : "–"}, true);
                if (!inflight.has(k)) observer.observe(this);
            }
        }
        disconnectedCallback() { observer.unobserve(this); }
        render({score = 0, mine = 0, revoked = false} = {}, waiting = false) {
            if (!this._out || this._failed) {
                const button = value => {
                    const up = value === 1;
                    const node = element("button");
                    node.type = "button";
                    node.dataset.value = value;
                    node.title = (up ? "Нравится" : "Не нравится") + " · один голос без замены";
                    node.setAttribute("aria-label", node.title);
                    const icon = element("i");
                    icon.className = "fa-solid fa-thumbs-" + (up ? "up" : "down");
                    icon.setAttribute("aria-hidden", "true");
                    node.append(icon);
                    node.onclick = () => this.cast(value);
                    return node;
                };
                this._up = button(1);
                this._out = element("output");
                this._down = button(-1);
                this._failed = false;
                this.replaceChildren(this._up, this._out, this._down);
            }
            this.score = score;
            this.setAttribute("aria-busy", String(waiting));
            this._out.textContent = typeof score === "number" ? signed(score) : String(score);
            if (revoked) {
                this._out.title = "Голос снят";
                this._out.setAttribute("aria-label", "Голос снят. Счёт " + score);
            } else {
                this._out.title = "Лайки минус дизлайки";
                this._out.removeAttribute("aria-label");
            }
            const disabled = Boolean(waiting || mine || revoked);
            this._up.disabled = disabled;
            this._up.setAttribute("aria-pressed", String(mine === 1));
            this._down.disabled = disabled;
            this._down.setAttribute("aria-pressed", String(mine === -1));
        }
        failed(message) {
            const retry = element("button", "↻");
            retry.title = message + ". Обновить";
            retry.setAttribute("aria-label", retry.title);
            retry.type = "button";
            retry.onclick = () => {
                this.setAttribute("aria-busy", "true");
                schedule(this.card);
            };
            const previous = confirmed.get(key(this.card));
            const fallback = parseDatasetScore(this);
            this._failed = false;
            this.render(previous || {score: fallback !== null ? fallback : "—"}, true);
            this.setAttribute("aria-busy", "false");
            this._failed = true;
            const notice = element("small", message);
            notice.setAttribute("role", "status");
            this.lastElementChild.replaceWith(retry);
            this.append(notice);
        }
        async cast(value) {
            const card = this.card;
            if (busy.has(key(card)) || !Number.isFinite(this.score)) return;
            const optimistic = {score: this.score + value, mine: value};
            busy.set(key(card), optimistic);
            copies(card).forEach(widget => widget.render(optimistic, true));
            try {
                await request("/api/cards/vote", {...card, value});
                remember(card, optimistic);
                document.dispatchEvent(new CustomEvent("card-voted", {detail: {kind: card.kind, id: card.id, value}}));
            } catch (err) {
                if (err.message === "409") {
                    copies(card).forEach(widget => widget.render(confirmed.get(key(card)), true));
                } else {
                    const msg = {"429": "Лимит сети. Попробуйте позже", "403": "Разрешите cookie",
                        "404": "Запись недоступна"}[err.message] || "Не удалось проверить голос";
                    copies(card).forEach(widget => widget.failed(msg));
                    return;
                }
            } finally {
                busy.delete(key(card));
            }
            schedule(card);
        }
    }
    customElements.define("card-vote", CardVote);

    function ratings(page) {
        const nav = page.querySelector("nav");
        const status = page.querySelector('[role="status"]');
        const lists = page.querySelectorAll("ol");
        for (const [kind, label] of Object.entries(kinds)) {
            const link = element("a", label);
            link.href = "#" + kind;
            nav.append(link);
        }
        const STATION_FALLBACK_MAP_URLS = {
            box: "/web/static/images/nanomap_exodus_1.png",
            gamma: "/web/static/images/nanomap_gamma_1.png",
            falcon: "/web/static/images/nanomap_falcon_1.png",
            prometheus: "/web/static/images/nanomap_prometheus_1.png",
        };
        const STATION_CROP_BOUNDS = {
            box: {x: 44, y: 176, size: 780},
            gamma: {x: 56, y: 74, size: 896},
            falcon: {x: 185, y: 215, size: 750},
            prometheus: {x: 145, y: 155, size: 700},
        };
        const mapState = {
            manifest: null,
            rendered: [],
            redrawRaf: 0,
            dialogRedrawRaf: 0,
            resizeTimer: 0,
            active: null,
        };
        const baseMapCache = new Map();
        const mapTileCache = typeof createTileImageCache === "function" ? createTileImageCache(160) : null;
        const hasValidMap = details => Boolean(
            details &&
            Object.hasOwn(STATION_FALLBACK_MAP_URLS, details.map_key) &&
            details.death_x >= 1 && details.death_x <= 255 &&
            details.death_y >= 1 && details.death_y <= 255
        );
        const areaLabel = details => details?.area_name || String(details?.map_name || "").replace(/ Station$/, "") || details?.map_key || "";
        const parseYear = dateStr => {
            const match = /^(\d{4})/.exec(String(dateStr || ""));
            return match ? Number(match[1]) : 0;
        };
        const fmtDec1 = n => Number(n || 0).toFixed(1).replace(".", ",");
        const activeTileMap = (mapKey, year) => (
            typeof resolveTileMapFromManifest === "function" && mapState.manifest
                ? resolveTileMapFromManifest(mapState.manifest, mapKey, year)
                : null
        );
        const activeProjection = tileMap => (
            typeof createMapProjection === "function"
                ? createMapProjection(Boolean(tileMap))
                : {
                    isTiled: false,
                    tileCenterX: tx => tx * 4 - 3,
                    tileCenterY: ty => 1027 - ty * 4,
                }
        );

        function loadBaseMap(url, cb, fallbackUrl) {
            const defaultUrl = STATION_FALLBACK_MAP_URLS.box;
            const target = url || fallbackUrl || defaultUrl;
            const existing = baseMapCache.get(target);
            if (existing) {
                if (existing.state === "ready") {
                    cb(existing.img);
                    return;
                }
                if (existing.state === "loading") {
                    existing.waiters.push(cb);
                    return;
                }
                const next = fallbackUrl && fallbackUrl !== target ? fallbackUrl : defaultUrl;
                if (target !== next) loadBaseMap(next, cb, next === defaultUrl ? "" : defaultUrl);
                return;
            }
            const img = new Image();
            const entry = {state: "loading", img, waiters: [cb]};
            baseMapCache.set(target, entry);
            img.onload = () => {
                entry.state = "ready";
                const ws = entry.waiters;
                entry.waiters = [];
                ws.forEach(fn => fn(img));
            };
            img.onerror = () => {
                entry.state = "error";
                const ws = entry.waiters;
                entry.waiters = [];
                const next = fallbackUrl && fallbackUrl !== target ? fallbackUrl : defaultUrl;
                if (target !== next) {
                    ws.forEach(fn => loadBaseMap(next, fn, next === defaultUrl ? "" : defaultUrl));
                }
            };
            img.src = target;
        }

        function drawRectBaseMapLayer(ctx, cw, ch, viewX, viewY, viewW, viewH, img, tileMap, maxZCap, onTileLoaded) {
            ctx.fillStyle = "#050a10";
            ctx.fillRect(0, 0, cw, ch);
            ctx.save();
            ctx.imageSmoothingEnabled = Boolean(tileMap) && Math.min(viewW, viewH) > 512;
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
            if (targetZ > 1) drawZoomLevel(targetZ - 1, false);
            drawZoomLevel(targetZ, true);
        }

        function drawSquareBaseMapLayer(ctx, cam, img, tileMap, onTileLoaded) {
            ctx.fillStyle = "#050a10";
            ctx.fillRect(0, 0, 1024, 1024);
            ctx.save();
            ctx.imageSmoothingEnabled = Boolean(tileMap) && cam.viewSize > 512;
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
            if (targetZ > 1) drawZoomLevel(targetZ - 1, false);
            drawZoomLevel(targetZ, true);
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
            const stroke = (color, width) => {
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
            stroke("rgba(6, 12, 20, 0.9)", 4.6 * s);
            stroke("#f87171", 2.2 * s);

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

        function scheduleMapsRedraw() {
            if (mapState.redrawRaf) return;
            mapState.redrawRaf = requestAnimationFrame(() => {
                mapState.redrawRaf = 0;
                renderAllCardMaps();
            });
        }

        function renderCardMapCanvas(item) {
            const {canvas, details, year} = item;
            if (!canvas.isConnected || !hasValidMap(details)) return;
            const rect = canvas.getBoundingClientRect();
            const cssW = rect.width > 10 ? rect.width : 126;
            const cssH = rect.height > 10 ? rect.height : 126;
            const dpr = Math.min(window.devicePixelRatio || 1, 2);
            const targetW = Math.max(64, Math.round(cssW * dpr));
            const targetH = Math.max(64, Math.round(cssH * dpr));
            if (canvas.width !== targetW || canvas.height !== targetH) {
                canvas.width = targetW;
                canvas.height = targetH;
            }
            const ctx = canvas.getContext("2d");
            if (!ctx) return;
            const tileMap = activeTileMap(details.map_key, year);
            const fallbackUrl = STATION_FALLBACK_MAP_URLS[details.map_key];
            const targetUrl = tileMap ? tileMap.overviewUrl : fallbackUrl;
            loadBaseMap(targetUrl, img => {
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
                const cx = proj.tileCenterX(details.death_x);
                const cy = proj.tileCenterY(details.death_y);
                const vp = typeof computeCenteredViewport === "function"
                    ? computeCenteredViewport(cx, cy, viewW, viewH)
                    : {
                        viewX: Math.max(0, Math.min(1024 - viewW, cx - viewW / 2)),
                        viewY: Math.max(0, Math.min(1024 - viewH, cy - viewH / 2)),
                        viewW,
                        viewH,
                    };
                drawRectBaseMapLayer(ctx, cw, ch, vp.viewX, vp.viewY, vp.viewW, vp.viewH, img, usedTileMap, 2, scheduleMapsRedraw);

                ctx.fillStyle = "rgba(4, 9, 16, 0.14)";
                ctx.fillRect(0, 0, cw, ch);
                const vig = ctx.createRadialGradient(cw / 2, ch / 2, Math.min(cw, ch) * 0.28, cw / 2, ch / 2, Math.max(cw, ch) * 0.72);
                vig.addColorStop(0, "rgba(0, 0, 0, 0)");
                vig.addColorStop(1, "rgba(4, 9, 16, 0.42)");
                ctx.fillStyle = vig;
                ctx.fillRect(0, 0, cw, ch);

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
                drawDeathReticle(ctx, sx, sy, dpr * (aspect <= 1.25 ? 0.92 : 0.88));
            }, fallbackUrl);
        }

        function renderAllCardMaps() {
            mapState.rendered = mapState.rendered.filter(item => item.canvas.isConnected);
            mapState.rendered.forEach(renderCardMapCanvas);
        }

        const dialog = page.querySelector("#ballot-map-dialog");
        const dlgCanvas = page.querySelector("#bmd-canvas");
        const dlgTitle = page.querySelector("#bmd-title");
        const dlgCoords = page.querySelector("#bmd-coords");
        const dlgQuote = page.querySelector("#bmd-quote");
        const dlgMeta = page.querySelector("#bmd-meta");
        const dlgZoomLabel = page.querySelector("#bmd-zoom-label");
        const dlgCenterBtn = page.querySelector("#btn-bmd-center");
        const dlgFullBtn = page.querySelector("#btn-bmd-full");
        const cam = {
            mapKey: "box",
            revId: "",
            crop: null,
            minViewSize: 128,
            viewX: 44,
            viewY: 176,
            viewSize: 780,
            baseSize: 780,
            getBaseCrop(mapKey, tileMap) {
                if (tileMap && tileMap.crop) return tileMap.crop;
                if (this.crop && this.mapKey === mapKey) return this.crop;
                return STATION_CROP_BOUNDS[mapKey] || {x: 0, y: 0, size: 1024};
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
                this.baseSize = crop.size;
                if (resetView) {
                    this.viewX = crop.x;
                    this.viewY = crop.y;
                    this.viewSize = crop.size;
                } else {
                    this.clamp();
                }
            },
            zoomToTile(tileX, tileY, targetSize, tileMap) {
                const proj = activeProjection(tileMap !== undefined ? tileMap : Boolean(this.revId));
                const cx = proj.tileCenterX(tileX);
                const cy = proj.tileCenterY(tileY);
                const minSz = this.minViewSize || 128;
                this.viewSize = Math.max(minSz, Math.min(1024, targetSize || (this.revId ? 160 : 240)));
                this.viewX = cx - this.viewSize / 2;
                this.viewY = cy - this.viewSize / 2;
                this.clamp();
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
            },
            panBy(dxNorm, dyNorm) {
                this.viewX -= dxNorm * this.viewSize;
                this.viewY -= dyNorm * this.viewSize;
                this.clamp();
            },
        };

        function scheduleDialogRedraw() {
            if (mapState.dialogRedrawRaf) return;
            mapState.dialogRedrawRaf = requestAnimationFrame(() => {
                mapState.dialogRedrawRaf = 0;
                drawDialogFrame();
            });
        }

        function drawDialogFrame() {
            const active = mapState.active;
            if (!dlgCanvas || !active) return;
            const ctx = dlgCanvas.getContext("2d");
            if (!ctx) return;
            const {details, year} = active;
            const tileMap = activeTileMap(details.map_key, year);
            const fallbackUrl = STATION_FALLBACK_MAP_URLS[details.map_key];
            const targetUrl = tileMap ? tileMap.overviewUrl : fallbackUrl;
            loadBaseMap(targetUrl, img => {
                if (!mapState.active || mapState.active !== active) return;
                const usedTileMap = tileMap && img.src.includes(tileMap.overviewUrl) ? tileMap : null;
                const usedProj = activeProjection(usedTileMap);
                drawSquareBaseMapLayer(ctx, cam, img, usedTileMap, scheduleDialogRedraw);
                ctx.fillStyle = usedTileMap && cam.viewSize <= 384 ? "rgba(4, 9, 16, 0.12)" : "rgba(4, 9, 16, 0.22)";
                ctx.fillRect(0, 0, 1024, 1024);
                drawTacticalGrid(ctx, cam, usedProj);
                const scale = 1024 / cam.viewSize;
                const sx = (usedProj.tileCenterX(details.death_x) - cam.viewX) * scale;
                const sy = (usedProj.tileCenterY(details.death_y) - cam.viewY) * scale;
                drawDeathReticle(ctx, sx, sy, 1.85);
                if (dlgZoomLabel) dlgZoomLabel.textContent = fmtDec1(cam.baseSize / Math.max(1, cam.viewSize)) + "×";
                if (dlgFullBtn) dlgFullBtn.classList.toggle("active", cam.viewSize >= cam.baseSize - 1);
                if (dlgCenterBtn) dlgCenterBtn.classList.toggle("active", cam.viewSize < cam.baseSize - 1);
            }, fallbackUrl);
        }

        function closeMapDialog() {
            if (dialog && dialog.open) dialog.close();
            mapState.active = null;
        }

        function appendMetaPart(parts, node) {
            if (parts.length) dlgMeta.append(" · ");
            dlgMeta.append(node);
            parts.push(node);
        }

        function openMapDialog(row, details, year) {
            if (!dialog || !dlgCanvas || !hasValidMap(details)) return;
            mapState.active = {row, details, year};
            const area = areaLabel(details);
            const mapTitle = details.map_name || details.map_key;
            dlgTitle.textContent = area ? `${mapTitle} · ${area}` : `${mapTitle} (Z=2)`;
            dlgCoords.textContent = `X ${details.death_x} · Y ${details.death_y} · Z 2`;
            dlgQuote.textContent = `«${row.body}»`;

            dlgMeta.replaceChildren();
            const parts = [];
            const author = details.author || row.title;
            if (author) appendMetaPart(parts, element("b", author));
            if (details.role) appendMetaPart(parts, details.role);
            if (details.damage_type) {
                const dmg = element("span", details.damage_type + " · " + details.damage_value.toLocaleString("ru-RU"));
                dmg.className = "bmd-damage";
                appendMetaPart(parts, dmg);
            }
            if (details.attacker) {
                const attack = element("span", "атака: ");
                attack.append(element("b", details.attacker));
                if (details.attacker_role) attack.append(" (" + details.attacker_role + ")");
                appendMetaPart(parts, attack);
            }
            const roundNo = Number(row.round);
            if (roundNo > 0) {
                const dateText = [details.date, details.time].filter(Boolean).join(" · ") || ("Раунд #" + roundNo);
                const link = element("a", dateText);
                link.href = "/round/" + roundNo;
                appendMetaPart(parts, link);
            }

            const tileMap = activeTileMap(details.map_key, year);
            cam.setMap(details.map_key, false, tileMap);
            cam.zoomToTile(details.death_x, details.death_y, tileMap ? 72 : 128, tileMap);
            if (typeof dialog.showModal === "function") {
                if (!dialog.open) dialog.showModal();
            } else {
                dialog.setAttribute("open", "");
            }
            drawDialogFrame();
        }

        if (dialog && dlgCanvas) {
            page.querySelector("#btn-bmd-close")?.addEventListener("click", closeMapDialog);
            dialog.addEventListener("close", () => { mapState.active = null; });
            dialog.addEventListener("click", e => {
                if (e.target === dialog) closeMapDialog();
            });
            page.querySelector("#btn-bmd-zoom-in")?.addEventListener("click", () => {
                cam.zoomAt(0.5, 0.5, 0.72);
                drawDialogFrame();
            });
            page.querySelector("#btn-bmd-zoom-out")?.addEventListener("click", () => {
                cam.zoomAt(0.5, 0.5, 1.38);
                drawDialogFrame();
            });
            dlgCenterBtn?.addEventListener("click", () => {
                if (!mapState.active) return;
                const {details, year} = mapState.active;
                const tileMap = activeTileMap(details.map_key, year);
                cam.zoomToTile(details.death_x, details.death_y, tileMap ? 72 : 128, tileMap);
                drawDialogFrame();
            });
            dlgFullBtn?.addEventListener("click", () => {
                if (!mapState.active) return;
                const {details, year} = mapState.active;
                const tileMap = activeTileMap(details.map_key, year);
                cam.setMap(details.map_key, true, tileMap);
                drawDialogFrame();
            });

            let activePtrId = null;
            let lastX = 0;
            let lastY = 0;
            dlgCanvas.addEventListener("pointerdown", e => {
                if (e.button !== 0 && e.pointerType === "mouse") return;
                activePtrId = e.pointerId;
                lastX = e.clientX;
                lastY = e.clientY;
                dlgCanvas.setPointerCapture(e.pointerId);
                dlgCanvas.classList.add("is-dragging");
            });
            dlgCanvas.addEventListener("pointermove", e => {
                if (activePtrId !== e.pointerId) return;
                const rect = dlgCanvas.getBoundingClientRect();
                if (rect.width <= 0 || rect.height <= 0) return;
                const dxNorm = (e.clientX - lastX) / rect.width;
                const dyNorm = (e.clientY - lastY) / rect.height;
                lastX = e.clientX;
                lastY = e.clientY;
                cam.panBy(dxNorm, dyNorm);
                drawDialogFrame();
            });
            const endDrag = e => {
                if (activePtrId !== e.pointerId) return;
                activePtrId = null;
                dlgCanvas.classList.remove("is-dragging");
            };
            dlgCanvas.addEventListener("pointerup", endDrag);
            dlgCanvas.addEventListener("pointercancel", endDrag);
            dlgCanvas.addEventListener("wheel", e => {
                e.preventDefault();
                const rect = dlgCanvas.getBoundingClientRect();
                if (rect.width <= 0 || rect.height <= 0) return;
                const normX = Math.max(0, Math.min(1, (e.clientX - rect.left) / rect.width));
                const normY = Math.max(0, Math.min(1, (e.clientY - rect.top) / rect.height));
                cam.zoomAt(normX, normY, e.deltaY < 0 ? 0.82 : 1.22);
                drawDialogFrame();
            }, {passive: false});
        }

        window.addEventListener("resize", () => {
            clearTimeout(mapState.resizeTimer);
            mapState.resizeTimer = setTimeout(renderAllCardMaps, 140);
        }, {passive: true});

        fetch("/map-tiles/manifest.json")
            .then(res => (res.ok ? res.json() : null))
            .then(manifest => {
                if (!manifest || typeof manifest !== "object" || !manifest.maps || !Object.keys(manifest.maps).length) return;
                mapState.manifest = manifest;
                renderAllCardMaps();
                if (mapState.active && dialog && dialog.open) {
                    const tileMap = activeTileMap(mapState.active.details.map_key, mapState.active.year);
                    if (tileMap) cam.setMap(mapState.active.details.map_key, false, tileMap);
                    drawDialogFrame();
                }
            })
            .catch(() => {});

        function phraseDetails(item, row, details = {}) {
            item.classList.add("ballot-phrase");
            const body = element("figure");
            body.className = "ballot-phrase-body";
            body.append(element("blockquote", "«" + row.body + "»"));
            if (hasValidMap(details)) {
                item.classList.add("has-map-shot");
                const area = areaLabel(details);
                const mapName = details.map_name || details.map_key;
                const tooltip = `${mapName} · ${area} (${details.death_x}, ${details.death_y}) — открыть фрагмент карты`;
                const year = parseYear(details.date || row.date);
                const shot = element("button");
                shot.type = "button";
                shot.className = "ballot-map-shot";
                shot.title = tooltip;
                shot.setAttribute("aria-label", tooltip);
                const screen = element("span");
                screen.className = "ballot-map-screen";
                const canvas = element("canvas");
                canvas.className = "ballot-map-canvas";
                canvas.width = 256;
                canvas.height = 256;
                canvas.setAttribute("aria-hidden", "true");
                const expand = element("span");
                expand.className = "ballot-map-expand";
                expand.setAttribute("aria-hidden", "true");
                const expandIcon = element("i");
                expandIcon.className = "fa-solid fa-up-right-and-down-left-from-center";
                expand.append(expandIcon);
                const tag = element("span");
                tag.className = "ballot-map-tag";
                const areaNode = element("span", area);
                areaNode.className = "ballot-map-area";
                const xyNode = element("span", `${details.death_x},${details.death_y}`);
                xyNode.className = "ballot-map-xy";
                tag.append(areaNode, xyNode);
                screen.append(canvas, expand, tag);
                shot.append(screen);
                shot.onclick = () => openMapDialog(row, details, year);
                body.append(shot);
                mapState.rendered.push({canvas, row, details, year});
            }
            const byline = element("footer");
            const author = element("span");
            author.append(element("b", details.author || row.title));
            if (details.role) author.append(" · " + details.role);
            byline.append(author);
            const date = [details.date, details.time].filter(Boolean).join(" · ");
            if (date) byline.append(element("time", date));
            body.append(byline);
            if (details.damage_type || details.attacker) {
                const report = element("aside");
                if (details.damage_type) {
                    const damage = element("strong", details.damage_type + " · " + details.damage_value.toLocaleString("ru-RU"));
                    damage.title = "Преобладающий урон к моменту смерти";
                    report.append(damage);
                }
                if (details.attacker) {
                    const attack = element("span", "Последняя атака · ");
                    attack.append(element("b", details.attacker));
                    if (details.attacker_role) attack.append(" (" + details.attacker_role + ")");
                    report.append(attack);
                }
                body.append(report);
            }
            item.append(body);
        }
        function entry(row, phrases) {
            const item = element("li");
            const meta = element("div");
            const round = element("a", "Раунд #" + row.round);
            round.href = "/round/" + Number(row.round);
            meta.append(round, element("strong", "Голосов " + row.count));
            const vote = element("card-vote");
            vote.dataset.score = row.score;
            vote.setAttribute("kind", row.kind);
            vote.setAttribute("source-id", row.id);
            meta.append(vote);
            item.append(meta);
            if (row.kind === "phrase") phraseDetails(item, row, phrases?.[row.id]);
            else item.append(element("b", row.title), element("p", row.body));
            return item;
        }
        let version = 0;
        async function load(event) {
            const current = ++version;
            if (event?.type === "hashchange") closeMapDialog();
            const hash = location.hash.slice(1);
            const kind = Object.hasOwn(kinds, hash) ? hash : "phrase";
            nav.querySelectorAll("a").forEach(a => a.setAttribute("aria-current", String(a.hash === "#" + kind)));
            if (event?.type !== "card-voted") {
                mapState.rendered = [];
                lists.forEach(list => list.replaceChildren());
                status.textContent = "Сверяем бюллетени…";
            }
            try {
                const data = await request("/api/cards/ratings/" + kind);
                if (current !== version) return;
                await preload([...data.top, ...data.bottom].map(row => ({kind: row.kind, id: row.id})), {force: event?.type === "card-voted"});
                if (current !== version) return;
                mapState.rendered = [];
                lists[0].replaceChildren(...data.top.map(row => entry(row, data.phrases)));
                lists[1].replaceChildren(...data.bottom.map(row => entry(row, data.phrases)));
                renderAllCardMaps();
                status.textContent = data.top.length ? "" : "Пока нет голосов. Оцените карточку на главной или в итогах года.";
            } catch {
                if (current === version) status.textContent = "Не удалось открыть рейтинг. Обновите страницу.";
            }
        }
        window.addEventListener("hashchange", load);
        document.addEventListener("card-voted", load);
        load();
    }

    function moderation(panel) {
        const find = selector => panel.querySelector(selector);
        const list = find("[data-ballots]");
        const status = find('[role="status"]');
        const more = find("[data-more]");
        const path = "/admin/card-votes";
        let before = 0, filter = {}, loading = false;
        const checked = () => Array.from(list.querySelectorAll("input:checked"), box => Number(box.value));
        function selection() {
            find("[data-revoke]").disabled = find("[data-restore]").disabled = !checked().length || loading;
        }
        function row(v) {
            const article = element("article");
            const label = element("label");
            const box = element("input");
            box.type = "checkbox";
            box.value = v.ballot;
            const date = new Date(v.created).toLocaleString("ru-RU");
            label.append(box, ` ${signed(v.value)} · ${date} · ${kinds[v.kind]} #${v.id} · из сети ${v.cluster}${v.revoked ? " · СНЯТ" : ""}`);
            const button = element("button", "Голоса этой карточки");
            button.type = "button";
            button.onclick = () => load({kind: v.kind, id: v.id});
            article.append(label, element("p", [v.title, v.body].filter(Boolean).join(" · ")), button);
            return article;
        }
        async function load(next, append = false, action) {
            if (loading) return;
            loading = true;
            selection();
            status.textContent = "Сверяем журнал…";
            try {
                const result = action && await request(path, action);
                const params = new URLSearchParams({...next, before: append ? before : 0});
                const rows = await request(path + "?" + params);
                filter = next;
                if (!append) list.replaceChildren();
                list.append(...rows.map(row));
                more.hidden = rows.length < 50;
                before = rows.at(-1)?.ballot || 0;
                status.textContent = (result ? "Изменено " + result.changed + ". " : "") +
                    (filter.kind ? kinds[filter.kind] + " #" + filter.id : "Все карточки") + " · показано " + list.childElementCount;
            } catch {
                status.textContent = "Ошибка запроса. Обновите журнал для проверки.";
            } finally {
                loading = false;
                selection();
            }
        }
        function moderate(revoke) {
            const ids = checked();
            if (ids.length > 50) return void (status.textContent = "Выберите не больше 50 оценок за раз.");
            if (ids.length && confirm((revoke ? "Откатить" : "Восстановить") + " выбранные оценки (" + ids.length + ")?")) {
                load(filter, false, {ids, revoke});
            }
        }
        list.onchange = selection;
        find("[data-history]").onclick = () => load({});
        more.onclick = () => load(filter, true);
        find("[data-revoke]").onclick = () => moderate(true);
        find("[data-restore]").onclick = () => moderate(false);
    }
    const page = document.getElementById("card-ratings");
    if (page) ratings(page);
    const panel = document.getElementById("ballot-admin");
    if (panel) moderation(panel);
})();
