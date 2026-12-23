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
    const pending = new Map();
    const busy = new Map();
    const confirmed = new Map();
    function remember(card, state) {
        confirmed.set(key(card), state);
        if (confirmed.size > 500) confirmed.delete(confirmed.keys().next().value);
        copies(card).forEach(widget => widget.render(state));
    }
    let loading = false;
    const key = card => card.kind + ":" + card.id;
    function copies(card) {
        return document.querySelectorAll(`card-vote[kind="${card.kind}"][source-id="${card.id}"]`);
    }
    function schedule(card) {
        pending.set(key(card), card);
        if (!loading) {
            loading = true;
            setTimeout(flush, 30);
        }
    }
    async function flush() {
        while (pending.size) {
            const cards = Array.from(pending.values()).slice(0, 100);
            cards.forEach(card => pending.delete(key(card)));
            try {
                const rows = await request("/api/cards/scores", {cards});
                const scores = new Map(rows.map(row => [key(row), row]));
                for (const card of cards) {
                    if (busy.has(key(card)) || pending.has(key(card))) continue;
                    remember(card, scores.get(key(card)) || {score: 0});
                }
            } catch {
                for (const card of cards) {
                    if (busy.has(key(card)) || pending.has(key(card))) continue;
                    copies(card).forEach(widget => widget.failed("Нет связи"));
                }
            }
        }
        loading = false;
    }
    const observer = new IntersectionObserver(entries => {
        for (const {isIntersecting, target} of entries) {
            if (isIntersecting && target.isConnected) {
                observer.unobserve(target);
                schedule(target.card);
            }
        }
    }, {rootMargin: "160px"});

    class CardVote extends HTMLElement {
        connectedCallback() {
            const kind = this.getAttribute("kind");
            const id = Number(this.getAttribute("source-id"));
            if (!Object.hasOwn(kinds, kind) || !Number.isInteger(id) || id < 1) return;
            this.card = {kind, id};
            this.setAttribute("role", "group");
            this.setAttribute("aria-label", "Оценка карточки");
            const optimistic = busy.get(key(this.card));
            const cached = confirmed.get(key(this.card));
            this.render(optimistic || cached || {score: this.dataset.score ?? "…"}, Boolean(optimistic || !cached));
            observer.observe(this);
        }
        disconnectedCallback() { observer.unobserve(this); }
        render({score = 0, mine = 0, revoked = false} = {}, waiting = false) {
            this.score = score;
            this.setAttribute("aria-busy", String(waiting));
            const count = element("output", signed(score));
            count.title = "Лайки минус дизлайки";
            const button = value => {
                const up = value === 1;
                const node = element("button");
                node.type = "button";
                node.dataset.value = value;
                node.disabled = Boolean(waiting || mine || revoked);
                node.title = (up ? "Нравится" : "Не нравится") + " · один голос без замены";
                node.setAttribute("aria-label", node.title);
                node.setAttribute("aria-pressed", String(mine === value));
                const icon = element("i");
                icon.className = "fa-solid fa-thumbs-" + (up ? "up" : "down");
                icon.setAttribute("aria-hidden", "true");
                node.append(icon);
                node.onclick = () => this.cast(value);
                return node;
            };
            this.replaceChildren(button(1), count, button(-1));
            if (revoked) {
                count.title = "Голос снят";
                count.setAttribute("aria-label", "Голос снят. Счёт " + score);
            }
        }
        failed(message) {
            const retry = element("button", "↻");
            retry.title = message + ". Обновить";
            retry.setAttribute("aria-label", retry.title);
            retry.type = "button";
            retry.onclick = () => schedule(this.card);
            const previous = confirmed.get(key(this.card));
            this.render(previous || {score: this.dataset.score ?? "—"}, true);
            this.setAttribute("aria-busy", "false");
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
        function phraseDetails(item, row, details = {}) {
            item.classList.add("ballot-phrase");
            item.append(element("blockquote", "«" + row.body + "»"));
            const byline = element("footer");
            const author = element("span");
            author.append(element("b", details.author || row.title));
            if (details.role) author.append(" · " + details.role);
            byline.append(author);
            const date = [details.date, details.time].filter(Boolean).join(" · ");
            if (date) byline.append(element("time", date));
            item.append(byline);
            if (!details.damage_type && !details.attacker) return;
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
            item.append(report);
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
            const hash = location.hash.slice(1);
            const kind = Object.hasOwn(kinds, hash) ? hash : "phrase";
            nav.querySelectorAll("a").forEach(a => a.setAttribute("aria-current", String(a.hash === "#" + kind)));
            if (event?.type !== "card-voted") {
                lists.forEach(list => list.replaceChildren());
                status.textContent = "Сверяем бюллетени…";
            }
            try {
                const data = await request("/api/cards/ratings/" + kind);
                if (current !== version) return;
                lists[0].replaceChildren(...data.top.map(row => entry(row, data.phrases)));
                lists[1].replaceChildren(...data.bottom.map(row => entry(row, data.phrases)));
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
