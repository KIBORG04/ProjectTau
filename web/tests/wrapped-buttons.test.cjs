const { test } = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");

const wrappedCss = fs.readFileSync(path.join(__dirname, "../static/styles/wrapped.css"), "utf8");
const wrappedHtml = fs.readFileSync(path.join(__dirname, "../templates/wrapped.html"), "utf8");

function getRuleBody(css, selectorRegex) {
    const match = css.match(new RegExp(selectorRegex.source + "\\s*\\{([^}]*)\\}"));
    assert.ok(match, `Expected CSS rule matching ${selectorRegex}`);
    return match[1];
}

function getZIndex(css, selectorRegex) {
    const body = getRuleBody(css, selectorRegex);
    const zMatch = body.match(/\bz-index\s*:\s*(-?\d+)/);
    assert.ok(zMatch, `Expected z-index in rule matching ${selectorRegex}`);
    return Number(zMatch[1]);
}

test("btn-group stacking keeps active and focused halos above hovered neighbors", () => {
    const groupBody = getRuleBody(wrappedCss, /\.wrapped-shell\s+\.btn-group/);
    assert.match(groupBody, /\bisolation\s*:\s*isolate\b/, ".wrapped-shell .btn-group should isolate stacking context");

    const idleZ = getZIndex(wrappedCss, /\.wrapped-shell\s+\.btn-group\s*>\s*\.btn/);
    const hoverZ = getZIndex(wrappedCss, /\.wrapped-shell\s+\.btn-group\s*>\s*\.btn:hover/);
    const activeZ = getZIndex(
        wrappedCss,
        /\.wrapped-shell\s+\.btn-group\s*>\s*\.btn\.active,\s*\.wrapped-shell\s+\.btn-group\s*>\s*\.btn\.active-syndie,\s*\.wrapped-shell\s+\.btn-group\s*>\s*\.btn\.active-gold,\s*\.wrapped-shell\s+\.btn-group\s*>\s*\.btn\[aria-pressed="true"\],\s*\.wrapped-shell\s+\.btn-group\s*>\s*\.btn:active/
    );
    const focusZ = getZIndex(
        wrappedCss,
        /\.wrapped-shell\s+\.btn-group\s*>\s*\.btn:focus,\s*\.wrapped-shell\s+\.btn-group\s*>\s*\.btn:focus-visible/
    );

    assert.ok(idleZ < hoverZ, `idle z-index (${idleZ}) must be less than hover (${hoverZ})`);
    assert.ok(hoverZ < activeZ, `hover z-index (${hoverZ}) must be less than active (${activeZ})`);
    assert.ok(activeZ < focusZ, `active z-index (${activeZ}) must be less than focus (${focusZ})`);
});

test("wrapped buttons do not use transition: all", () => {
    for (const selector of [
        /\.wrapped-year-pill/,
        /\.wrapped-mode-btn/,
        /\.char-chip/,
    ]) {
        const body = getRuleBody(wrappedCss, selector);
        assert.ok(!/\btransition\s*:\s*all\b/.test(body), `${selector} must not use transition: all`);
    }
});

test("hover states do not shift button hitboxes with transform: translate", () => {
    const hoverRules = [
        /\.dossier-toc-tab:hover,\s*\.dossier-toc-tab:focus-visible/,
        /\.dossier-scroll-top:hover,\s*\.dossier-scroll-top:focus-visible/,
        /\.hm-hotspot-card:hover/,
        /\.safety-room-btn:hover/,
        /\.quote-slip\s+\.quote-map-shot:hover/,
    ];

    for (const selector of hoverRules) {
        const body = getRuleBody(wrappedCss, selector);
        assert.ok(
            !/\btransform\s*:\s*translate/.test(body),
            `${selector} must not shift hitbox with transform: translate`
        );
    }
});

test("wrapped.html references bumped wrapped.css version", () => {
    assert.ok(
        wrappedHtml.includes('/web/static/styles/wrapped.css?v=20261223.11'),
        "wrapped.html should reference wrapped.css?v=20261223.11"
    );
});
