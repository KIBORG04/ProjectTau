(() => {
    const storageKey = 'ssstatistics.round-board.v1';
    const limit = 3;
    const facts = ['map', 'mode', 'duration', 'result'];
    const board = document.querySelector('#case-board');
    const cards = board?.querySelector('.round-board-cards');
    const cardTemplate = document.querySelector('#round-board-card');

    const notice = document.createElement('p');
    notice.className = 'round-board-notice';
    notice.setAttribute('role', 'status');
    document.body.append(notice);
    let dismissNotice;

    function announce(message) {
        clearTimeout(dismissNotice);
        notice.textContent = message;
        dismissNotice = setTimeout(() => { notice.textContent = ''; }, 4500);
    }

    function readBoard() {
        try {
            const saved = JSON.parse(localStorage.getItem(storageKey));
            if (!Array.isArray(saved)) return [];
            return saved.filter(round => typeof round?.id === 'string' && /^\d+$/.test(round.id)).slice(0, limit);
        } catch {
            return [];
        }
    }

    let rounds = readBoard();
    const tapeByRound = new Map();
    let lastRemovedTape = '';

    function saveBoard() {
        try {
            localStorage.setItem(storageKey, JSON.stringify(rounds));
            return true;
        } catch {
            return false;
        }
    }

    function factValue(round, field) {
        return typeof round[field] === 'string' ? round[field].trim() : '';
    }

    function syncPins() {
        for (const pin of document.querySelectorAll('.round-pin')) {
            pin.hidden = false;
            pin.setAttribute('aria-pressed', rounds.some(round => round.id === pin.dataset.roundId));
        }
    }

    function render() {
        syncPins();
        if (!board) return;

        board.querySelector('#round-board-count').textContent = rounds.length ? rounds.length + '/' + limit : '';
        board.querySelector('.round-board-empty').hidden = rounds.length > 0;
        const differences = new Set(facts.filter(field => {
            const values = rounds.map(round => factValue(round, field)).filter(Boolean);
            return new Set(values).size > 1;
        }));
        board.querySelector('#round-board-key').hidden = differences.size === 0;
        cards.replaceChildren();

        const activeIds = new Set(rounds.map(round => round.id));
        for (const [id, tape] of tapeByRound) {
            if (!activeIds.has(id)) {
                lastRemovedTape = tape;
                tapeByRound.delete(id);
            }
        }

        for (const round of rounds) {
            const card = cardTemplate.content.cloneNode(true);
            const article = card.querySelector('.round-board-card');
            if (article?.dataset) {
                let tape = tapeByRound.get(round.id);
                if (!tape) {
                    const avoid = [lastRemovedTape, ...tapeByRound.values()].filter(Boolean);
                    tape = window.TauTape ? window.TauTape.pickOne(avoid) : '1';
                    tapeByRound.set(round.id, tape);
                }
                article.dataset.tape = tape;
            }
            const link = card.querySelector('h3 a');
            link.textContent = 'Раунд № ' + round.id;
            link.href = '/round/' + round.id;
            for (const value of card.querySelectorAll('[data-fact]')) {
                const text = factValue(round, value.dataset.fact);
                value.textContent = text || '—';
                value.classList.toggle('round-board-difference', Boolean(text) && differences.has(value.dataset.fact));
            }

            const remove = card.querySelector('.round-board-remove');
            remove.setAttribute('aria-label', 'Открепить раунд № ' + round.id);
            remove.addEventListener('click', () => {
                const index = rounds.findIndex(item => item.id === round.id);
                toggleRound(round);
                const nextRemove = cards.querySelectorAll('.round-board-remove')[Math.max(0, index - 1)];
                (nextRemove || board.querySelector('h2')).focus();
            });

            const note = card.querySelector('textarea');
            note.value = typeof round.note === 'string' ? round.note : '';
            note.addEventListener('input', () => {
                round.note = note.value;
                if (!saveBoard()) announce('Браузер заблокировал сохранение заметки.');
            });
            cards.append(card);
        }
    }

    function toggleRound(round) {
        const pinned = rounds.some(item => item.id === round.id);
        if (!pinned && rounds.length === limit) {
            announce('На доске уже три раунда. Открепите один, чтобы добавить новый.');
            return;
        }

        rounds = pinned ? rounds.filter(item => item.id !== round.id) : [...rounds, round];
        const saved = saveBoard();
        render();
        announce(saved
            ? 'Раунд № ' + round.id + (pinned ? ' откреплён.' : ' на карандаше.')
            : 'Доска доступна до закрытия страницы. Браузер заблокировал сохранение.');
    }

    document.querySelector('main').addEventListener('click', event => {
        const pin = event.target.closest('.round-pin');
        if (!pin) return;

        const round = {id: pin.dataset.roundId};
        for (const field of facts) round[field] = pin.dataset[field];
        toggleRound(round);
    });
    $('#rounds').on('draw.dt', syncPins);

    const detailTools = document.querySelector('.round-case-tools');
    if (detailTools) detailTools.hidden = false;
    if (board) board.hidden = false;
    render();

    window.addEventListener('storage', event => {
        if (event.key !== storageKey && event.key !== null) return;
        rounds = readBoard();
        render();
    });
})();
