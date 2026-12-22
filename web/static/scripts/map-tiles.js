// Pure helpers for progressive tiled station maps on /wrapped.
// Coordinates live in a 1024x1024 virtual space (4 units per SS13 tile).
(function (root) {
    "use strict";

    function mapKeyFromMapName(name) {
        const s = String(name || "").trim().toLowerCase();
        if (s.startsWith("box station")) return "box";
        if (s.startsWith("gamma station")) return "gamma";
        if (s.startsWith("falcon station")) return "falcon";
        if (s.startsWith("prometheus station")) return "prometheus";
        return "";
    }

    function createMapProjection(isTiled) {
        if (isTiled) {
            return {
                isTiled: true,
                tileLeft: tx => (tx - 1) * 4,
                tileTop: ty => (255 - ty) * 4,
                tileCenterX: tx => tx * 4 - 2,
                tileCenterY: ty => 1022 - ty * 4,
                toTileX: mx => Math.max(1, Math.min(255, Math.floor(mx / 4) + 1)),
                toTileY: my => Math.max(1, Math.min(255, 255 - Math.floor(my / 4))),
                blastX: tx => tx - 0.5,
                blastY: ty => 255.5 - ty,
            };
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

    function decodeTileBitset(b64) {
        if (!b64 || typeof b64 !== "string") return new Uint8Array(0);
        if (typeof atob === "function") {
            const bin = atob(b64);
            const out = new Uint8Array(bin.length);
            for (let i = 0; i < bin.length; i++) {
                out[i] = bin.charCodeAt(i);
            }
            return out;
        }
        if (typeof Buffer !== "undefined") {
            return new Uint8Array(Buffer.from(b64, "base64"));
        }
        return new Uint8Array(0);
    }

    function hasTileAt(bytes, grid, tx, ty) {
        if (!bytes || grid <= 0 || tx < 0 || ty < 0 || tx >= grid || ty >= grid) {
            return false;
        }
        const idx = ty * grid + tx;
        const byteIdx = idx >> 3;
        if (byteIdx >= bytes.length) return false;
        return (bytes[byteIdx] & (1 << (idx & 7))) !== 0;
    }

    const bitsetCache = new WeakMap();

    function getRevisionBitsets(rev) {
        let cached = bitsetCache.get(rev);
        if (cached) return cached;
        cached = {};
        const present = rev.present || {};
        for (const zKey of Object.keys(present)) {
            cached[zKey] = decodeTileBitset(present[zKey]);
        }
        bitsetCache.set(rev, cached);
        return cached;
    }

    function resolveTileMapFromManifest(manifest, mapKey, year) {
        if (!manifest || typeof manifest !== "object" || !manifest.maps || !mapKey) {
            return null;
        }
        const entry = manifest.maps[mapKey];
        if (!entry || !entry.revisions) return null;

        const years = entry.years && typeof entry.years === "object" ? entry.years : {};
        let revId = "";
        const targetYear = Number(year) || 0;
        const yearStr = targetYear > 0 ? String(targetYear) : "";

        if (yearStr && years[yearStr]) {
            revId = years[yearStr];
        } else {
            const numericYears = Object.keys(years)
                .map(k => parseInt(k, 10))
                .filter(n => Number.isFinite(n))
                .sort((a, b) => a - b);

            if (numericYears.length > 0 && targetYear > 0) {
                const minY = numericYears[0];
                const maxY = numericYears[numericYears.length - 1];
                if (targetYear < minY) {
                    revId = years[String(minY)];
                } else if (targetYear > maxY) {
                    revId = entry.default || years[String(maxY)];
                } else {
                    let chosen = years[String(minY)];
                    for (const y of numericYears) {
                        if (y <= targetYear) chosen = years[String(y)];
                        else break;
                    }
                    revId = chosen;
                }
            } else {
                revId = entry.default || "";
            }
        }

        const rev = revId ? entry.revisions[revId] : null;
        if (!rev) return null;

        const tileSize = Number(manifest.tile_size) || 256;
        const maxZoom = Number(rev.max_zoom) || 0;
        const format = rev.format || "webp";
        const overview = rev.overview || `overview.${format}`;
        const baseUrl = `/map-tiles/${encodeURIComponent(mapKey)}/${encodeURIComponent(revId)}`;
        const bitsets = getRevisionBitsets(rev);

        return {
            mapKey,
            revId,
            label: rev.label || "",
            commit: rev.commit || "",
            date: rev.date || "",
            tileSize,
            maxZoom,
            format,
            baseUrl,
            overviewUrl: `${baseUrl}/${overview}`,
            crop: rev.crop || null,
            hasTile(z, tx, ty) {
                const bs = bitsets[String(z)];
                const grid = 1 << (z + 2);
                return hasTileAt(bs, grid, tx, ty);
            },
            tileUrl(z, tx, ty) {
                return `${baseUrl}/${z}/${tx}_${ty}.${format}`;
            },
        };
    }

    function chooseTileZoomLevel(viewSize, maxZoom) {
        const cap = Math.max(0, Number(maxZoom) || 0);
        let z = 0;
        if (viewSize <= 192) z = 3;
        else if (viewSize <= 384) z = 2;
        else if (viewSize <= 768) z = 1;
        return Math.min(z, cap);
    }

    function visibleTileRange(viewX, viewY, viewSize, z) {
        return visibleTileRangeRect(viewX, viewY, viewSize, viewSize, z);
    }

    function visibleTileRangeRect(viewX, viewY, viewW, viewH, z) {
        const grid = 1 << (z + 2);
        const span = 1024 / grid;
        const tx0 = Math.max(0, Math.floor(viewX / span));
        const ty0 = Math.max(0, Math.floor(viewY / span));
        const tx1 = Math.min(grid - 1, Math.ceil((viewX + viewW) / span) - 1);
        const ty1 = Math.min(grid - 1, Math.ceil((viewY + viewH) / span) - 1);
        return { grid, span, tx0, ty0, tx1, ty1 };
    }

    function computeCenteredViewport(cx, cy, viewW, viewH) {
        const w = Math.max(1, Math.min(1024, Number(viewW) || 1));
        const h = Math.max(1, Math.min(1024, Number(viewH) || 1));
        const viewX = Math.max(0, Math.min(1024 - w, cx - w / 2));
        const viewY = Math.max(0, Math.min(1024 - h, cy - h / 2));
        return { viewX, viewY, viewW: w, viewH: h };
    }

    function createTileImageCache(maxEntries = 96) {
        const map = new Map();

        function touch(url, entry) {
            map.delete(url);
            map.set(url, entry);
        }

        function evict() {
            while (map.size > maxEntries) {
                const oldestKey = map.keys().next().value;
                if (oldestKey === undefined) break;
                map.delete(oldestKey);
            }
        }

        return {
            getReady(url) {
                const entry = map.get(url);
                if (!entry || entry.state !== "ready") return null;
                touch(url, entry);
                return entry.img;
            },
            request(url, onLoad) {
                const existing = map.get(url);
                if (existing) {
                    if (existing.state === "ready") {
                        touch(url, existing);
                        return existing.img;
                    }
                    if (existing.state === "loading" && onLoad) {
                        existing.waiters.push(onLoad);
                    }
                    return null;
                }
                const img = new Image();
                const entry = { state: "loading", img, waiters: onLoad ? [onLoad] : [] };
                map.set(url, entry);
                evict();
                img.onload = function () {
                    entry.state = "ready";
                    const ws = entry.waiters;
                    entry.waiters = [];
                    for (let i = 0; i < ws.length; i++) {
                        ws[i](img);
                    }
                };
                img.onerror = function () {
                    entry.state = "error";
                    entry.waiters = [];
                };
                img.src = url;
                return null;
            },
            size() {
                return map.size;
            },
        };
    }

    root.mapKeyFromMapName = mapKeyFromMapName;
    root.createMapProjection = createMapProjection;
    root.decodeTileBitset = decodeTileBitset;
    root.hasTileAt = hasTileAt;
    root.resolveTileMapFromManifest = resolveTileMapFromManifest;
    root.chooseTileZoomLevel = chooseTileZoomLevel;
    root.visibleTileRange = visibleTileRange;
    root.visibleTileRangeRect = visibleTileRangeRect;
    root.computeCenteredViewport = computeCenteredViewport;
    root.createTileImageCache = createTileImageCache;
})(typeof globalThis !== "undefined" ? globalThis : this);
