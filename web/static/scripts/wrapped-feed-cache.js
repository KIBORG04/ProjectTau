(function (global) {
    "use strict";

    const SCHEMA_VERSION = 1;
    const MAX_SEED_LEN = 64;
    const MAX_OFFSET = 500000;
    const MAX_SEEN_IDS = 25000;
    const FALLBACK_SEEN_IDS = 512;
    const VALID_ANNOUNCE_KINDS = ["all", "fax", "centcomm", "station"];
    const PHRASES_PREFIX = "ssstatistics.wrapped.srv-phrases.v1.";
    const ANNOUNCES_PREFIX = "ssstatistics.wrapped.srv-announces.v1.";

    function normalizeKind(kind) {
        const s = String(kind ?? "").trim().toLowerCase();
        return VALID_ANNOUNCE_KINDS.includes(s) ? s : "all";
    }

    function phrasesKey(year) {
        return Number.isInteger(year) && year > 0 ? PHRASES_PREFIX + year : "";
    }

    function announcesKey(year, kind) {
        return Number.isInteger(year) && year > 0
            ? `${ANNOUNCES_PREFIX}${year}.${normalizeKind(kind)}`
            : "";
    }

    function normalizeSeed(raw) {
        const s = String(raw ?? "").trim();
        if (!s) return "";
        const chars = Array.from(s);
        return chars.length > MAX_SEED_LEN ? chars.slice(0, MAX_SEED_LEN).join("") : s;
    }

    function normalizeOffset(raw) {
        if (!Number.isInteger(raw) || raw < 0) return 0;
        return Math.min(raw, MAX_OFFSET);
    }

    function sanitizeSeenIds(seen, maxCount = MAX_SEEN_IDS) {
        const limit = Number.isInteger(maxCount) && maxCount >= 0 ? maxCount : MAX_SEEN_IDS;
        if (!seen || limit === 0) return [];
        const unique = new Set();
        try {
            for (const raw of seen) {
                const id = Number(raw);
                if (Number.isSafeInteger(id) && id > 0) {
                    if (unique.has(id)) unique.delete(id);
                    unique.add(id);
                }
            }
        } catch {
            return [];
        }
        const arr = Array.from(unique);
        return arr.length > limit ? arr.slice(arr.length - limit) : arr;
    }

    function load(storage, key) {
        if (!storage || !key || typeof storage.getItem !== "function") return null;
        let raw;
        try {
            raw = storage.getItem(key);
        } catch {
            return null;
        }
        if (!raw || typeof raw !== "string") return null;
        let parsed;
        try {
            parsed = JSON.parse(raw);
        } catch {
            return null;
        }
        if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) return null;
        if (parsed.v !== SCHEMA_VERSION) return null;
        const seed = normalizeSeed(parsed.seed);
        if (!seed) return null;
        if (!Number.isInteger(parsed.offset) || parsed.offset < 0 || parsed.offset > MAX_OFFSET) {
            return null;
        }
        const seenArr = Array.isArray(parsed.seen) ? sanitizeSeenIds(parsed.seen, MAX_SEEN_IDS) : [];
        return {
            seed,
            offset: parsed.offset,
            seenIds: new Set(seenArr),
            updatedAt: Number.isFinite(parsed.updatedAt) ? parsed.updatedAt : 0,
        };
    }

    function save(storage, key, { seed, offset, seenIds, updatedAt } = {}) {
        if (!storage || !key || typeof storage.setItem !== "function") return false;
        const normSeed = normalizeSeed(seed);
        if (!normSeed) return false;
        const normOffset = normalizeOffset(offset);
        const fullSeen = sanitizeSeenIds(seenIds, MAX_SEEN_IDS);
        const ts = Number.isFinite(updatedAt) ? updatedAt : Date.now();

        const attempts = [fullSeen];
        if (fullSeen.length > FALLBACK_SEEN_IDS) {
            attempts.push(fullSeen.slice(fullSeen.length - FALLBACK_SEEN_IDS));
        }
        if (fullSeen.length > 0) {
            attempts.push([]);
        }

        for (const seen of attempts) {
            try {
                storage.setItem(key, JSON.stringify({
                    v: SCHEMA_VERSION,
                    seed: normSeed,
                    offset: normOffset,
                    seen,
                    updatedAt: ts,
                }));
                return true;
            } catch {
                // Retry with a smaller seen list on quota errors.
            }
        }
        return false;
    }

    function remove(storage, key) {
        if (!storage || !key || typeof storage.removeItem !== "function") return false;
        try {
            storage.removeItem(key);
            return true;
        } catch {
            return false;
        }
    }

    function recordExternalSeenId(storage, key, id, makeSeed) {
        const numId = Number(id);
        if (!storage || !key || !Number.isSafeInteger(numId) || numId <= 0) return false;
        const existing = load(storage, key);
        if (existing) {
            existing.seenIds.add(numId);
            return save(storage, key, {
                seed: existing.seed,
                offset: existing.offset,
                seenIds: existing.seenIds,
            });
        }
        if (typeof makeSeed !== "function") return false;
        const seed = normalizeSeed(makeSeed());
        if (!seed) return false;
        return save(storage, key, {
            seed,
            offset: 0,
            seenIds: new Set([numId]),
        });
    }

    function enqueueFeedPage(buffer, seenIds, items, prevOffset, nextOffset) {
        const list = Array.isArray(items) ? items : [];
        const start = Number.isInteger(prevOffset) && prevOffset >= 0 ? prevOffset : 0;
        const end = Number.isInteger(nextOffset) && nextOffset >= start ? nextOffset : start + list.length;
        let added = 0;
        let skippedToOffset = null;

        if (list.length === 0 && end > start && buffer.length === 0) {
            skippedToOffset = end;
        }

        for (let i = 0; i < list.length; i++) {
            const item = list[i];
            const id = Number(item?.source_id || 0);
            const afterOffset = i === list.length - 1 ? end : Math.min(end, start + i + 1);
            if (id > 0 && seenIds && seenIds.has(id)) {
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

    function takeBatchFromBuffer(buffer, size) {
        const count = Math.max(0, Number(size) || 0);
        if (!Array.isArray(buffer) || buffer.length === 0 || count === 0) {
            return { items: [], lastAfterOffset: null };
        }
        const entries = buffer.splice(0, count);
        const last = entries[entries.length - 1];
        return {
            items: entries.map(e => e.item),
            lastAfterOffset: Number.isInteger(last?.afterOffset) ? last.afterOffset : null,
        };
    }

    global.WrappedFeedCache = {
        SCHEMA_VERSION,
        MAX_SEED_LEN,
        MAX_OFFSET,
        MAX_SEEN_IDS,
        FALLBACK_SEEN_IDS,
        VALID_ANNOUNCE_KINDS,
        PHRASES_PREFIX,
        ANNOUNCES_PREFIX,
        normalizeKind,
        phrasesKey,
        announcesKey,
        normalizeSeed,
        normalizeOffset,
        sanitizeSeenIds,
        load,
        save,
        remove,
        recordExternalSeenId,
        enqueueFeedPage,
        takeBatchFromBuffer,
    };
})(globalThis);
