const { test } = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const vm = require("node:vm");

const cardVotesJs = fs.readFileSync(path.join(__dirname, "../static/scripts/card-votes.js"), "utf8");
const cardVotesCss = fs.readFileSync(path.join(__dirname, "../static/styles/card-votes.css"), "utf8");
const wrappedCss = fs.readFileSync(path.join(__dirname, "../static/styles/wrapped.css"), "utf8");

function createCardVotesHarness(fetchImpl) {
    const elements = [];
    const observed = [];
    const customElementsMap = new Map();
    let observerCb = null;

    class FakeElement {
        constructor(tagName) {
            this.tagName = String(tagName || "div").toUpperCase();
            this.attributes = new Map();
            this.dataset = {};
            this.children = [];
            this.textContent = "";
            this.title = "";
            this.className = "";
            this.type = "";
            this.disabled = false;
            this.onclick = null;
            this.isConnected = false;
        }
        getAttribute(name) {
            return this.attributes.has(name) ? this.attributes.get(name) : null;
        }
        setAttribute(name, value) {
            const str = String(value);
            this.attributes.set(name, str);
            if (name.startsWith("data-")) {
                const key = name.slice(5).replace(/-([a-z])/g, (_, ch) => ch.toUpperCase());
                this.dataset[key] = str;
            }
        }
        removeAttribute(name) {
            this.attributes.delete(name);
            if (name.startsWith("data-")) {
                const key = name.slice(5).replace(/-([a-z])/g, (_, ch) => ch.toUpperCase());
                delete this.dataset[key];
            }
        }
        append(...nodes) {
            this.children.push(...nodes);
        }
        replaceChildren(...nodes) {
            this.children = [...nodes];
        }
        get lastElementChild() {
            return this.children.length ? this.children[this.children.length - 1] : null;
        }
        replaceWith(node) {
            // Helper for retry replacement inside parent
            if (this._parent) {
                const idx = this._parent.children.indexOf(this);
                if (idx !== -1) {
                    node._parent = this._parent;
                    this._parent.children[idx] = node;
                }
            }
        }
    }

    function attachChildrenParent(parent) {
        const origReplace = parent.replaceChildren.bind(parent);
        parent.replaceChildren = (...nodes) => {
            nodes.forEach(n => { if (n && typeof n === "object") n._parent = parent; });
            origReplace(...nodes);
        };
        const origAppend = parent.append.bind(parent);
        parent.append = (...nodes) => {
            nodes.forEach(n => { if (n && typeof n === "object") n._parent = parent; });
            origAppend(...nodes);
        };
    }

    class FakeHTMLElement extends FakeElement {
        constructor() {
            super("card-vote");
            attachChildrenParent(this);
        }
    }

    class FakeIntersectionObserver {
        constructor(cb) {
            observerCb = cb;
        }
        observe(el) {
            observed.push(el);
        }
        unobserve(el) {
            const idx = observed.indexOf(el);
            if (idx !== -1) observed.splice(idx, 1);
        }
    }

    const fakeDocument = {
        createElement: tag => {
            const el = new FakeElement(tag);
            attachChildrenParent(el);
            return el;
        },
        getElementById: () => null,
        querySelectorAll: selector => {
            const match = /^card-vote\[kind="([^"]+)"\]\[source-id="([^"]+)"\]$/.exec(selector);
            if (!match) return [];
            const [, kind, id] = match;
            return elements.filter(el => el.isConnected && el.getAttribute("kind") === kind && el.getAttribute("source-id") === id);
        },
        dispatchEvent: () => {},
    };

    const context = {
        document: fakeDocument,
        HTMLElement: FakeHTMLElement,
        IntersectionObserver: FakeIntersectionObserver,
        customElements: {
            define: (name, ctor) => customElementsMap.set(name, ctor),
        },
        fetch: fetchImpl,
        setTimeout,
        clearTimeout,
        queueMicrotask,
        Date,
        Map,
        Set,
        Array,
        Number,
        String,
        Boolean,
        Object,
        Promise,
        Error,
    };
    context.globalThis = context;
    context.window = context;

    vm.runInNewContext(cardVotesJs, context);

    function mountCardVote(kind, id, dataScore) {
        const Ctor = customElementsMap.get("card-vote");
        const el = new Ctor();
        el.setAttribute("kind", kind);
        el.setAttribute("source-id", String(id));
        if (dataScore !== undefined) el.dataset.score = String(dataScore);
        el.isConnected = true;
        elements.push(el);
        el.connectedCallback();
        return el;
    }

    function triggerIntersection(el) {
        if (observerCb) observerCb([{ isIntersecting: true, target: el }]);
    }

    return {
        CardVotes: context.CardVotes,
        observed,
        mountCardVote,
        triggerIntersection,
    };
}

test("CSS prevents unscoped .quote-slip button resets and removes dotted loading underline", () => {
    assert.ok(!/\.quote-slip\s+button\s*\{/.test(wrappedCss), "wrapped.css must not reset unscoped .quote-slip button");
    assert.ok(/\.quote-slip\s+figcaption\s+button\s*\{/.test(wrappedCss), "wrapped.css should scope button reset to .quote-slip figcaption button");
    assert.ok(cardVotesCss.includes('body card-vote > button[type="button"]'), "card-votes.css should use high-specificity direct child button selector");
    assert.ok(!/card-vote\[aria-busy="true"\]\s+output\s*\{[^}]*underline\s+dotted/.test(cardVotesCss), "card-votes.css must not put dotted underline under loading output");
    assert.ok(/card-vote\[aria-busy="true"\]\s+output\s*\{[^}]*opacity:\s*\.55/.test(cardVotesCss), "card-votes.css should dim loading output with opacity");
});

test("CardVotes.preload populates cache and avoids observer registration and extra fetch on mount", async () => {
    const calls = [];
    const harness = createCardVotesHarness(async (url, opts) => {
        calls.push({ url, body: JSON.parse(opts.body) });
        return {
            ok: true,
            status: 200,
            json: async () => [{ kind: "phrase", id: 42, score: 5, mine: 1 }],
        };
    });

    await harness.CardVotes.preload([{ kind: "phrase", id: 42 }]);
    assert.equal(calls.length, 1);
    assert.equal(calls[0].url, "/api/cards/scores");
    assert.deepEqual(calls[0].body, { cards: [{ kind: "phrase", id: 42 }] });
    assert.equal(harness.CardVotes.hasFresh({ kind: "phrase", id: 42 }), true);

    const widget = harness.mountCardVote("phrase", 42);
    assert.equal(widget.getAttribute("aria-busy"), "false");
    assert.equal(widget.children.length, 3);
    assert.equal(widget.children[1].textContent, "+5");
    assert.equal(widget.children[0].getAttribute("aria-pressed"), "true");
    assert.equal(widget.children[0].disabled, true);
    assert.equal(widget.children[2].getAttribute("aria-pressed"), "false");
    assert.equal(widget.children[2].disabled, true);
    assert.equal(harness.observed.length, 0);
    assert.equal(calls.length, 1);
});

test("CardVotes.preload skips fresh cards and deduplicates concurrent inflight requests", async () => {
    const calls = [];
    let resolveFetch;
    const harness = createCardVotesHarness(async (url, opts) => {
        calls.push(JSON.parse(opts.body));
        await new Promise(resolve => { resolveFetch = resolve; });
        return {
            ok: true,
            status: 200,
            json: async () => [{ kind: "phrase", id: 7, score: -2, mine: 0 }],
        };
    });

    const p1 = harness.CardVotes.preload([{ kind: "phrase", id: 7 }]);
    const p2 = harness.CardVotes.preload([{ kind: "phrase", id: 7 }]);
    assert.equal(calls.length, 1);
    resolveFetch();
    await Promise.all([p1, p2]);

    await harness.CardVotes.preload([{ kind: "phrase", id: 7 }]);
    assert.equal(calls.length, 1);
});

test("CardVotes.preload resolves cleanly on error and uncached widget uses en-dash and retry fallback", async () => {
    let calls = 0;
    const harness = createCardVotesHarness(async () => {
        calls++;
        throw new Error("network down");
    });

    await assert.doesNotReject(() => harness.CardVotes.preload([{ kind: "phrase", id: 99 }]));
    assert.equal(calls, 1);

    const widget = harness.mountCardVote("phrase", 99);
    assert.equal(widget.getAttribute("aria-busy"), "true");
    assert.equal(widget.children[1].textContent, "–");
    assert.equal(widget.children[0].disabled, true);
    assert.equal(widget.children[2].disabled, true);
    assert.equal(harness.observed.length, 1);

    harness.triggerIntersection(widget);
    await new Promise(resolve => setTimeout(resolve, 20));
    assert.equal(calls, 2);
    assert.equal(widget.getAttribute("aria-busy"), "false");
    assert.equal(widget.children[2].textContent, "↻");
    assert.equal(widget.children[3].tagName, "SMALL");
    assert.equal(widget.children[3].textContent, "Нет связи");
});

test("CardVote.render reuses DOM nodes in place and rebuilds cleanly after failed state", () => {
    const harness = createCardVotesHarness(async () => ({
        ok: true,
        status: 200,
        json: async () => [],
    }));

    const widget = harness.mountCardVote("phrase", 12, 3);
    const [up1, out1, down1] = widget.children;
    assert.equal(out1.textContent, "+3");
    assert.equal(widget.getAttribute("aria-busy"), "true");

    widget.render({ score: 4, mine: -1 }, false);
    assert.equal(widget.children[0], up1);
    assert.equal(widget.children[1], out1);
    assert.equal(widget.children[2], down1);
    assert.equal(out1.textContent, "+4");
    assert.equal(down1.getAttribute("aria-pressed"), "true");
    assert.equal(widget.getAttribute("aria-busy"), "false");

    widget.failed("Нет связи");
    assert.equal(widget.children.length, 4);
    assert.equal(widget.children[2].textContent, "↻");

    widget.render({ score: 4, mine: 0 }, false);
    assert.equal(widget.children.length, 3);
    assert.notEqual(widget.children[1], out1);
    assert.equal(widget.children[1].textContent, "+4");
    assert.equal(widget.children[0].disabled, false);
    assert.equal(widget.children[2].disabled, false);
});
