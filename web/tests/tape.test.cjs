const { test } = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const archiveJs = fs.readFileSync(path.join(__dirname, "../static/scripts/archive.js"), "utf8");
const archiveCss = fs.readFileSync(path.join(__dirname, "../static/styles/archive.css"), "utf8");

function loadTauTape() {
    const context = { Math, Array, Set, Number, String };
    context.globalThis = context;
    vm.runInNewContext(archiveJs, context);
    return context.TauTape;
}

function makeRng(seed) {
    let s = seed >>> 0;
    return () => {
        s = (Math.imul(s, 1664525) + 1013904223) >>> 0;
        return s / 0x100000000;
    };
}

test("archive.css defines 10 sticky-tape variants with distinct clip-path shapes", () => {
    const TauTape = loadTauTape();
    assert.equal(TauTape.COUNT, 10);

    const clipPaths = new Set();
    for (let i = 1; i <= 10; i++) {
        const re = new RegExp(`\\[data-tape="${i}"\\]\\s*\\{([^}]+)\\}`);
        const match = archiveCss.match(re);
        assert.ok(match, `Missing [data-tape="${i}"] rule in archive.css`);
        const body = match[1];
        for (const prop of ["--tape-bg", "--tape-clip", "--tape-angle", "--tape-left", "--tape-top", "--tape-w", "--tape-h"]) {
            assert.ok(body.includes(`${prop}:`), `[data-tape="${i}"] missing ${prop}`);
        }
        const clipMatch = body.match(/--tape-clip:\s*([^;]+);/);
        assert.ok(clipMatch, `[data-tape="${i}"] missing --tape-clip value`);
        clipPaths.add(clipMatch[1].trim());
    }
    assert.equal(clipPaths.size, 10, "All 10 tape variants must have distinct clip-path polygons");
});

test("pickBatch produces unique chunks, no adjacent repeats, and changes every slot", () => {
    const TauTape = loadTauTape();
    const rng = makeRng(42);
    const valid = new Set(TauTape.VARIANTS);

    assert.deepEqual(Array.from(TauTape.pickBatch(0, ["1"], rng)), []);

    for (const count of [1, 3, 4, 8, 10, 15, 20]) {
        let prev = [];
        for (let round = 0; round < 20; round++) {
            const batch = TauTape.pickBatch(count, prev, rng);
            assert.equal(batch.length, count, `count=${count} round=${round}`);

            for (const v of batch) {
                assert.ok(valid.has(v), `Invalid tape variant: ${v}`);
            }

            // Chunk-internal uniqueness
            for (let start = 0; start < count; start += TauTape.COUNT) {
                const chunk = batch.slice(start, start + TauTape.COUNT);
                assert.equal(new Set(chunk).size, chunk.length, `Duplicate within chunk for count=${count}`);
            }

            // No adjacent duplicates across chunk boundaries
            for (let i = 1; i < count; i++) {
                assert.notEqual(batch[i], batch[i - 1], `Adjacent duplicate at ${i} for count=${count}`);
            }

            // Every slot changes relative to previous batch
            for (let i = 0; i < prev.length; i++) {
                assert.notEqual(batch[i], prev[i], `Slot ${i} did not change for count=${count} round=${round}`);
            }

            prev = batch;
        }
    }
});

test("pickOne always differs from primary avoid even when all other variants are avoided", () => {
    const TauTape = loadTauTape();
    const rng = makeRng(7);

    // Avoid all 10 variants with "3" as primary
    for (let i = 0; i < 30; i++) {
        const picked = TauTape.pickOne(["3", "1", "2", "4", "5", "6", "7", "8", "9", "10"], rng);
        assert.notEqual(picked, "3");
        assert.ok(TauTape.VARIANTS.includes(picked));
    }

    // Avoid subset
    for (let i = 0; i < 30; i++) {
        const picked = TauTape.pickOne(["1", "2", "3", "4", "5", "6", "7", "8"], rng);
        assert.ok(picked === "9" || picked === "10", `Unexpected pick ${picked}`);
    }

    // Single string argument
    for (let i = 0; i < 30; i++) {
        assert.notEqual(TauTape.pickOne("5", rng), "5");
    }
});
