const {test} = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const api = {Buffer};
vm.runInNewContext(fs.readFileSync(path.join(__dirname, "../static/scripts/map-tiles.js"), "utf8"), api);

test("mapKeyFromMapName normalizes base and snowy variants", () => {
    assert.equal(api.mapKeyFromMapName("Box Station"), "box");
    assert.equal(api.mapKeyFromMapName("Box Station (Snowy)"), "box");
    assert.equal(api.mapKeyFromMapName("Gamma Station"), "gamma");
    assert.equal(api.mapKeyFromMapName("Gamma Station (Snowy)"), "gamma");
    assert.equal(api.mapKeyFromMapName("Falcon Station"), "falcon");
    assert.equal(api.mapKeyFromMapName("Prometheus Station"), "prometheus");
    assert.equal(api.mapKeyFromMapName("Delta Station"), "");
    assert.equal(api.mapKeyFromMapName(""), "");
});

test("createMapProjection round-trips corners and interior tiles", () => {
    for (const isTiled of [true, false]) {
        const proj = api.createMapProjection(isTiled);
        for (const [tx, ty] of [[1, 1], [1, 255], [255, 1], [255, 255], [128, 128], [42, 199]]) {
            const cx = proj.tileCenterX(tx);
            const cy = proj.tileCenterY(ty);
            assert.equal(proj.toTileX(cx), tx, `tiled=${isTiled} x=${tx}`);
            assert.equal(proj.toTileY(cy), ty, `tiled=${isTiled} y=${ty}`);
        }
    }

    const tiled = api.createMapProjection(true);
    assert.equal(tiled.tileLeft(1), 0);
    assert.equal(tiled.tileTop(255), 0);
    assert.equal(tiled.tileLeft(255), 1016);
    assert.equal(tiled.tileTop(1), 1016);
    assert.equal(tiled.blastX(1), 0.5);
    assert.equal(tiled.blastY(255), 0.5);
    assert.equal(tiled.blastX(255), 254.5);
    assert.equal(tiled.blastY(1), 254.5);

    const legacy = api.createMapProjection(false);
    assert.equal(legacy.tileLeft(1), -1);
    assert.equal(legacy.tileTop(255), 5);
    assert.equal(legacy.tileCenterX(128), 509);
    assert.equal(legacy.tileCenterY(128), 515);
    assert.equal(legacy.blastX(128), 127.25);
    assert.equal(legacy.blastY(128), 128.75);
});

test("decodeTileBitset and hasTileAt respect LSB-first bits and bounds", () => {
    // 8x8 grid = 64 bits = 8 bytes. Set (0,0)=idx 0, (7,0)=idx 7, (1,1)=idx 9
    const bytes = new Uint8Array(8);
    bytes[0] = (1 << 0) | (1 << 7);
    bytes[1] = 1 << 1;
    const b64 = Buffer.from(bytes).toString("base64");
    const decoded = api.decodeTileBitset(b64);

    assert.equal(api.hasTileAt(decoded, 8, 0, 0), true);
    assert.equal(api.hasTileAt(decoded, 8, 7, 0), true);
    assert.equal(api.hasTileAt(decoded, 8, 1, 1), true);
    assert.equal(api.hasTileAt(decoded, 8, 1, 0), false);
    assert.equal(api.hasTileAt(decoded, 8, 0, 1), false);
    assert.equal(api.hasTileAt(decoded, 8, -1, 0), false);
    assert.equal(api.hasTileAt(decoded, 8, 8, 0), false);
    assert.equal(api.hasTileAt(decoded, 8, 0, 8), false);
});

test("resolveTileMapFromManifest handles years, clamping, fallback, and single-version maps", () => {
    const emptyBytes = Buffer.alloc(8).toString("base64");
    const b2022 = Buffer.from([1, 0, 0, 0, 0, 0, 0, 0]).toString("base64");
    const manifest = {
        version: 1,
        tile_size: 256,
        maps: {
            box: {
                default: "2026-head",
                years: {
                    "2022": "2022-aaa",
                    "2024": "2024-bbb",
                    "2026": "2026-head",
                },
                revisions: {
                    "2022-aaa": { label: "2022", commit: "aaa", date: "2022-12-20", max_zoom: 3, format: "webp", overview: "overview.webp", crop: { x: 10, y: 20, size: 800 }, present: { "1": b2022 } },
                    "2024-bbb": { label: "2024", commit: "bbb", date: "2024-12-26", max_zoom: 3, format: "webp", overview: "overview.webp", present: { "1": emptyBytes } },
                    "2026-head": { label: "2026", commit: "ccc", date: "2026-12-20", max_zoom: 3, format: "webp", overview: "overview.webp", present: { "1": emptyBytes } },
                },
            },
            gamma: {
                default: "current-ggg",
                years: {},
                revisions: {
                    "current-ggg": { label: "2026-12-20", commit: "ggg", date: "2026-12-20", max_zoom: 3, format: "webp", overview: "overview.webp", present: { "1": emptyBytes } },
                },
            },
        },
    };

    assert.equal(api.resolveTileMapFromManifest(null, "box", 2026), null);
    assert.equal(api.resolveTileMapFromManifest({ version: 1, maps: {} }, "box", 2026), null);
    assert.equal(api.resolveTileMapFromManifest(manifest, "unknown", 2026), null);

    const r2022 = api.resolveTileMapFromManifest(manifest, "box", 2022);
    assert.equal(r2022.revId, "2022-aaa");
    assert.equal(r2022.overviewUrl, "/map-tiles/box/2022-aaa/overview.webp");
    assert.equal(r2022.tileUrl(1, 0, 0), "/map-tiles/box/2022-aaa/1/0_0.webp");
    assert.equal(r2022.hasTile(1, 0, 0), true);
    assert.equal(r2022.hasTile(1, 1, 0), false);
    assert.deepEqual(r2022.crop, { x: 10, y: 20, size: 800 });

    assert.equal(api.resolveTileMapFromManifest(manifest, "box", 2020).revId, "2022-aaa");
    assert.equal(api.resolveTileMapFromManifest(manifest, "box", 2023).revId, "2022-aaa");
    assert.equal(api.resolveTileMapFromManifest(manifest, "box", 2025).revId, "2024-bbb");
    assert.equal(api.resolveTileMapFromManifest(manifest, "box", 2030).revId, "2026-head");
    assert.equal(api.resolveTileMapFromManifest(manifest, "gamma", 2022).revId, "current-ggg");
});

test("chooseTileZoomLevel and visibleTileRange handle boundaries", () => {
    assert.equal(api.chooseTileZoomLevel(1024, 3), 0);
    assert.equal(api.chooseTileZoomLevel(769, 3), 0);
    assert.equal(api.chooseTileZoomLevel(768, 3), 1);
    assert.equal(api.chooseTileZoomLevel(385, 3), 1);
    assert.equal(api.chooseTileZoomLevel(384, 3), 2);
    assert.equal(api.chooseTileZoomLevel(193, 3), 2);
    assert.equal(api.chooseTileZoomLevel(192, 3), 3);
    assert.equal(api.chooseTileZoomLevel(48, 3), 3);
    assert.equal(api.chooseTileZoomLevel(48, 2), 2);

    assert.deepStrictEqual({ ...api.visibleTileRange(0, 0, 1024, 1) }, { grid: 8, span: 128, tx0: 0, ty0: 0, tx1: 7, ty1: 7 });
    assert.deepStrictEqual({ ...api.visibleTileRange(128, 256, 256, 1) }, { grid: 8, span: 128, tx0: 1, ty0: 2, tx1: 2, ty1: 3 });
    assert.deepStrictEqual({ ...api.visibleTileRange(-10, -10, 64, 3) }, { grid: 32, span: 32, tx0: 0, ty0: 0, tx1: 1, ty1: 1 });
    assert.deepStrictEqual({ ...api.visibleTileRange(990, 990, 100, 3) }, { grid: 32, span: 32, tx0: 30, ty0: 30, tx1: 31, ty1: 31 });
});

test("visibleTileRangeRect handles rectangular viewports and edge clamping", () => {
    assert.deepStrictEqual({ ...api.visibleTileRangeRect(128, 256, 256, 256, 1) }, { grid: 8, span: 128, tx0: 1, ty0: 2, tx1: 2, ty1: 3 });
    assert.deepStrictEqual({ ...api.visibleTileRangeRect(64, 256, 320, 64, 1) }, { grid: 8, span: 128, tx0: 0, ty0: 2, tx1: 2, ty1: 2 });
    assert.deepStrictEqual({ ...api.visibleTileRangeRect(-20, 1000, 120, 100, 2) }, { grid: 16, span: 64, tx0: 0, ty0: 15, tx1: 1, ty1: 15 });
});

test("computeCenteredViewport centers and clamps inside 1024x1024 bounds", () => {
    assert.deepStrictEqual({ ...api.computeCenteredViewport(512, 512, 160, 80) }, { viewX: 432, viewY: 472, viewW: 160, viewH: 80 });
    assert.deepStrictEqual({ ...api.computeCenteredViewport(10, 15, 120, 80) }, { viewX: 0, viewY: 0, viewW: 120, viewH: 80 });
    assert.deepStrictEqual({ ...api.computeCenteredViewport(1020, 1010, 120, 80) }, { viewX: 904, viewY: 944, viewW: 120, viewH: 80 });
    assert.deepStrictEqual({ ...api.computeCenteredViewport(500, 500, 2000, 1500) }, { viewX: 0, viewY: 0, viewW: 1024, viewH: 1024 });
});
