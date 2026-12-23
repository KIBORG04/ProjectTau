const { test } = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const cacheJs = fs.readFileSync(path.join(__dirname, "../static/scripts/wrapped-feed-cache.js"), "utf8");

function loadCache() {
    const context = { Array, Set, Number, String, JSON, Math, Date, Object };
    context.globalThis = context;
    vm.runInNewContext(cacheJs, context);
    return context.WrappedFeedCache;
}

function makeMemoryStorage(initial = {}) {
    const map = new Map(Object.entries(initial));
    return {
        map,
        getItem(k) {
            return map.has(k) ? map.get(k) : null;
        },
        setItem(k, v) {
            map.set(k, String(v));
        },
        removeItem(k) {
            map.delete(k);
        },
    };
}

test("key builders and kind normalization handle valid and invalid inputs", () => {
    const Cache = loadCache();
    assert.equal(Cache.normalizeKind("fax"), "fax");
    assert.equal(Cache.normalizeKind("  CENTCOMM "), "centcomm");
    assert.equal(Cache.normalizeKind("station"), "station");
    assert.equal(Cache.normalizeKind("all"), "all");
    assert.equal(Cache.normalizeKind("unknown"), "all");
    assert.equal(Cache.normalizeKind(""), "all");

    assert.equal(Cache.phrasesKey(2026), "ssstatistics.wrapped.srv-phrases.v1.2026");
    assert.equal(Cache.phrasesKey(0), "");
    assert.equal(Cache.phrasesKey(-5), "");
    assert.equal(Cache.phrasesKey("2026"), "");
    assert.equal(Cache.phrasesKey(2026.5), "");

    assert.equal(Cache.announcesKey(2026, "fax"), "ssstatistics.wrapped.srv-announces.v1.2026.fax");
    assert.equal(Cache.announcesKey(2026, "invalid"), "ssstatistics.wrapped.srv-announces.v1.2026.all");
    assert.equal(Cache.announcesKey(0, "fax"), "");
});

test("save and load round-trip sanitizes seed, offset, and seenIds", () => {
    const Cache = loadCache();
    const storage = makeMemoryStorage();
    const key = Cache.phrasesKey(2026);
    const longUnicodeSeed = "  " + "я".repeat(80) + "  ";

    const ok = Cache.save(storage, key, {
        seed: longUnicodeSeed,
        offset: 12,
        seenIds: [1, 2, 0, -5, 3.5, 2, "42", NaN, Infinity, 99],
        updatedAt: 1700000000000,
    });
    assert.equal(ok, true);

    const loaded = Cache.load(storage, key);
    assert.ok(loaded);
    assert.equal(Array.from(loaded.seed).length, 64);
    assert.equal(loaded.seed, "я".repeat(64));
    assert.equal(loaded.offset, 12);
    assert.deepEqual(Array.from(loaded.seenIds), [1, 2, 42, 99]);
    assert.equal(loaded.updatedAt, 1700000000000);

    // Offset clamping on save
    Cache.save(storage, key, { seed: "abc", offset: Cache.MAX_OFFSET + 999, seenIds: new Set([5]) });
    assert.equal(Cache.load(storage, key).offset, Cache.MAX_OFFSET);
    Cache.save(storage, key, { seed: "abc", offset: -10, seenIds: new Set([5]) });
    assert.equal(Cache.load(storage, key).offset, 0);

    // MAX_SEEN_IDS keeps the tail
    const many = Array.from({ length: Cache.MAX_SEEN_IDS + 50 }, (_, i) => i + 1);
    const trimmed = Cache.sanitizeSeenIds(many);
    assert.equal(trimmed.length, Cache.MAX_SEEN_IDS);
    assert.equal(trimmed[0], 51);
    assert.equal(trimmed[trimmed.length - 1], Cache.MAX_SEEN_IDS + 50);

    // Reject empty seed on save
    assert.equal(Cache.save(storage, key, { seed: "   ", offset: 4, seenIds: [1] }), false);
});

test("load safely rejects corrupt JSON, wrong version, bad offset, empty seed, or throwing storage", () => {
    const Cache = loadCache();
    const key = Cache.phrasesKey(2026);

    const badPayloads = [
        "",
        "{not json",
        "null",
        "[]",
        JSON.stringify({ v: 2, seed: "ok", offset: 0, seen: [] }),
        JSON.stringify({ v: 1, seed: "   ", offset: 0, seen: [] }),
        JSON.stringify({ v: 1, seed: "ok", offset: -1, seen: [] }),
        JSON.stringify({ v: 1, seed: "ok", offset: Cache.MAX_OFFSET + 1, seen: [] }),
        JSON.stringify({ v: 1, seed: "ok", offset: 1.5, seen: [] }),
        JSON.stringify({ v: 1, seed: "ok", offset: "4", seen: [] }),
    ];

    for (const payload of badPayloads) {
        const storage = makeMemoryStorage({ [key]: payload });
        assert.equal(Cache.load(storage, key), null, `Expected null for ${payload}`);
    }

    const throwing = {
        getItem() { throw new Error("SecurityError"); },
        setItem() { throw new Error("QuotaExceededError"); },
        removeItem() { throw new Error("SecurityError"); },
    };
    assert.equal(Cache.load(throwing, key), null);
    assert.equal(Cache.save(throwing, key, { seed: "s", offset: 1, seenIds: [1] }), false);
    assert.equal(Cache.remove(throwing, key), false);
    assert.equal(Cache.load(null, key), null);
    assert.equal(Cache.save(null, key, { seed: "s", offset: 1, seenIds: [1] }), false);
});

test("save degrades seen list under QuotaExceededError and preserves seed/offset", () => {
    const Cache = loadCache();
    const key = Cache.phrasesKey(2026);
    const ids = Array.from({ length: 1000 }, (_, i) => i + 1);

    // Fail full write (>512), succeed on FALLBACK_SEEN_IDS (512)
    let attempts1 = 0;
    const partialQuota = makeMemoryStorage();
    partialQuota.setItem = (k, v) => {
        attempts1++;
        const parsed = JSON.parse(v);
        if (parsed.seen.length > 512) throw new Error("QuotaExceededError");
        partialQuota.map.set(k, v);
    };
    assert.equal(Cache.save(partialQuota, key, { seed: "seed-1", offset: 40, seenIds: ids }), true);
    assert.equal(attempts1, 2);
    const loaded1 = Cache.load(partialQuota, key);
    assert.equal(loaded1.seed, "seed-1");
    assert.equal(loaded1.offset, 40);
    assert.equal(loaded1.seenIds.size, 512);
    assert.equal(Array.from(loaded1.seenIds)[0], 1000 - 512 + 1);
    assert.equal(Array.from(loaded1.seenIds)[511], 1000);

    // Fail full and 512, succeed on empty seen: []
    let attempts2 = 0;
    const tinyQuota = makeMemoryStorage();
    tinyQuota.setItem = (k, v) => {
        attempts2++;
        const parsed = JSON.parse(v);
        if (parsed.seen.length > 0) throw new Error("QuotaExceededError");
        tinyQuota.map.set(k, v);
    };
    assert.equal(Cache.save(tinyQuota, key, { seed: "seed-2", offset: 88, seenIds: ids }), true);
    assert.equal(attempts2, 3);
    const loaded2 = Cache.load(tinyQuota, key);
    assert.equal(loaded2.seed, "seed-2");
    assert.equal(loaded2.offset, 88);
    assert.equal(loaded2.seenIds.size, 0);

    // All writes fail -> returns false
    const fullQuota = {
        getItem() { return null; },
        setItem() { throw new Error("QuotaExceededError"); },
    };
    assert.equal(Cache.save(fullQuota, key, { seed: "seed-3", offset: 12, seenIds: ids }), false);
});

test("enqueueFeedPage and takeBatchFromBuffer track exact cursorOffset without skipping items", () => {
    const Cache = loadCache();
    const buffer = [];
    const seenIds = new Set();
    const page1 = Array.from({ length: 24 }, (_, i) => ({ source_id: 100 + i }));

    const r1 = Cache.enqueueFeedPage(buffer, seenIds, page1, 0, 24);
    assert.equal(r1.added, 24);
    assert.equal(r1.skippedToOffset, null);

    // Show 1 batch of 4 -> cursorOffset must be 4, NOT 24.
    const b1 = Cache.takeBatchFromBuffer(buffer, 4);
    assert.deepEqual(b1.items.map(x => x.source_id), [100, 101, 102, 103]);
    assert.equal(b1.lastAfterOffset, 4);

    // Non-empty buffer + duplicate on next fetched page must NOT advance skippedToOffset.
    const page2 = [{ source_id: 100 }, { source_id: 200 }, { source_id: 201 }];
    seenIds.add(100);
    const r2 = Cache.enqueueFeedPage(buffer, seenIds, page2, 24, 27);
    assert.equal(r2.added, 2);
    assert.equal(r2.skippedToOffset, null);

    // Empty buffer + all-duplicate page DOES advance skippedToOffset cleanly.
    const emptyBuf = [];
    const seenAll = new Set([10, 11, 12]);
    const r3 = Cache.enqueueFeedPage(emptyBuf, seenAll, [{ source_id: 10 }, { source_id: 11 }, { source_id: 12 }], 40, 43);
    assert.equal(r3.added, 0);
    assert.equal(r3.skippedToOffset, 43);

    // Empty page with advancing nextOffset advances skippedToOffset when buffer is empty.
    const r4 = Cache.enqueueFeedPage([], new Set(), [], 43, 50);
    assert.equal(r4.added, 0);
    assert.equal(r4.skippedToOffset, 50);
});

test("recordExternalSeenId updates existing cache, optionally creates new one, and skips otherwise", () => {
    const Cache = loadCache();
    const storage = makeMemoryStorage();
    const allKey = Cache.announcesKey(2026, "all");
    const faxKey = Cache.announcesKey(2026, "fax");

    // No existing key and no makeSeed -> does not create entry
    assert.equal(Cache.recordExternalSeenId(storage, faxKey, 55, null), false);
    assert.equal(Cache.load(storage, faxKey), null);

    // No existing key with makeSeed -> creates entry with offset 0
    assert.equal(Cache.recordExternalSeenId(storage, allKey, 55, () => "ext-seed"), true);
    const created = Cache.load(storage, allKey);
    assert.equal(created.seed, "ext-seed");
    assert.equal(created.offset, 0);
    assert.deepEqual(Array.from(created.seenIds), [55]);

    // Existing key -> preserves seed/offset and appends ID
    Cache.save(storage, faxKey, { seed: "fax-seed", offset: 16, seenIds: [1, 2] });
    assert.equal(Cache.recordExternalSeenId(storage, faxKey, 77, null), true);
    const updated = Cache.load(storage, faxKey);
    assert.equal(updated.seed, "fax-seed");
    assert.equal(updated.offset, 16);
    assert.deepEqual(Array.from(updated.seenIds), [1, 2, 77]);

    // Rejects invalid IDs
    assert.equal(Cache.recordExternalSeenId(storage, allKey, 0, () => "x"), false);
    assert.equal(Cache.recordExternalSeenId(storage, allKey, -3, () => "x"), false);
});
