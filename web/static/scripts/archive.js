if (typeof Chart !== 'undefined') {
    Chart.defaults.color = '#4c5d6a';
    Chart.defaults.borderColor = 'rgba(57, 91, 116, 0.22)';
    Chart.defaults.font.family = 'ui-monospace, Consolas, monospace';
    Chart.defaults.plugins.tooltip.backgroundColor = '#12243c';
    Chart.defaults.plugins.tooltip.cornerRadius = 2;
    Chart.defaults.plugins.tooltip.padding = 10;
    Chart.defaults.plugins.legend.labels.boxWidth = 18;
}

const TauTape = (() => {
    const COUNT = 10;
    const VARIANTS = Array.from({ length: COUNT }, (_, i) => String(i + 1));

    function shuffle(arr, rng) {
        const copy = arr.slice();
        for (let i = copy.length - 1; i > 0; i--) {
            const j = Math.floor(rng() * (i + 1));
            const tmp = copy[i];
            copy[i] = copy[j];
            copy[j] = tmp;
        }
        return copy;
    }

    function pickBatch(count, prev = [], rng = Math.random) {
        const total = Math.max(0, Number(count) || 0);
        if (!total) return [];
        const prevList = Array.isArray(prev) ? prev.map(v => (v == null ? '' : String(v))) : [];
        const result = [];

        for (let start = 0; start < total; start += COUNT) {
            const size = Math.min(COUNT, total - start);
            const pool = shuffle(VARIANTS, rng);
            const chunk = pool.slice(0, size);
            const rest = pool.slice(size);

            if (result.length > 0 && chunk[0] === result[result.length - 1]) {
                const swapIdx = chunk.findIndex(v => v !== result[result.length - 1]);
                if (swapIdx > 0) {
                    const tmp = chunk[0];
                    chunk[0] = chunk[swapIdx];
                    chunk[swapIdx] = tmp;
                }
            }

            for (let i = 0; i < size; i++) {
                const globalIdx = start + i;
                const avoidSelf = prevList[globalIdx] || '';
                if (!avoidSelf || chunk[i] !== avoidSelf) continue;

                const avoidPrev = i > 0 ? chunk[i - 1] : (result.length > 0 ? result[result.length - 1] : '');
                const avoidNext = i + 1 < size ? chunk[i + 1] : '';

                let swapped = false;
                for (let r = 0; r < rest.length; r++) {
                    if (rest[r] !== avoidSelf && rest[r] !== avoidPrev && rest[r] !== avoidNext) {
                        const tmp = chunk[i];
                        chunk[i] = rest[r];
                        rest[r] = tmp;
                        swapped = true;
                        break;
                    }
                }
                if (swapped) continue;

                for (let j = 0; j < size; j++) {
                    if (j === i) continue;
                    const jPrevSelf = prevList[start + j] || '';
                    const jAvoidPrev = j > 0 ? chunk[j - 1] : (result.length > 0 ? result[result.length - 1] : '');
                    const jAvoidNext = j + 1 < size ? chunk[j + 1] : '';
                    if (chunk[j] !== avoidSelf && chunk[i] !== jPrevSelf &&
                        chunk[j] !== avoidPrev && chunk[j] !== avoidNext &&
                        chunk[i] !== jAvoidPrev && chunk[i] !== jAvoidNext) {
                        const tmp = chunk[i];
                        chunk[i] = chunk[j];
                        chunk[j] = tmp;
                        swapped = true;
                        break;
                    }
                }
                if (swapped) continue;

                for (let j = 0; j < size; j++) {
                    if (j === i) continue;
                    if (chunk[j] !== avoidSelf && chunk[i] !== (prevList[start + j] || '')) {
                        const tmp = chunk[i];
                        chunk[i] = chunk[j];
                        chunk[j] = tmp;
                        swapped = true;
                        break;
                    }
                }
                if (swapped) continue;

                const fallback = VARIANTS.find(v => v !== avoidSelf && v !== avoidPrev && v !== avoidNext)
                    || VARIANTS.find(v => v !== avoidSelf);
                if (fallback) chunk[i] = fallback;
            }

            result.push(...chunk);
        }

        return result;
    }

    function pickOne(avoid = [], rng = Math.random) {
        let list;
        if (avoid == null) {
            list = [];
        } else if (typeof avoid === 'string' || typeof avoid === 'number') {
            list = [String(avoid)];
        } else {
            list = Array.from(avoid, v => (v == null ? '' : String(v))).filter(Boolean);
        }
        const primary = list[0] || '';
        const blocked = new Set(list);
        let candidates = VARIANTS.filter(v => !blocked.has(v));
        if (!candidates.length && primary) {
            candidates = VARIANTS.filter(v => v !== primary);
        }
        if (!candidates.length) {
            candidates = VARIANTS.slice();
        }
        return candidates[Math.floor(rng() * candidates.length)];
    }

    function next(el, siblings = null) {
        if (!el || !el.dataset) return '';
        const current = el.dataset.tape || '';
        const siblingTapes = [];
        if (siblings) {
            for (const sib of siblings) {
                if (sib && sib !== el && sib.dataset?.tape) {
                    siblingTapes.push(sib.dataset.tape);
                }
            }
        }
        const picked = pickOne([current, ...siblingTapes]);
        el.dataset.tape = picked;
        return picked;
    }

    function applyBatch(elements, prev = null) {
        const list = Array.from(elements || []).filter(Boolean);
        if (!list.length) return [];
        const prevList = Array.isArray(prev)
            ? prev
            : list.map(el => el.dataset?.tape || '');
        const picked = pickBatch(list.length, prevList);
        list.forEach((el, i) => {
            if (el.dataset) el.dataset.tape = picked[i];
        });
        return picked;
    }

    function assignAll(root = document) {
        if (!root || typeof root.querySelectorAll !== 'function') return;
        const groupSelectors = [
            '.ratings-board .evidence-slip',
            '.case-card-grid > .evidence-slip',
            '.mmr-picks .mmr-pick',
            '.mmr-desk > .evidence-slip',
            '.round-materials .evidence-slip',
            '.dispatch-grid .dispatch-note:is(:first-child, [data-paper])',
        ];
        for (const selector of groupSelectors) {
            const nodes = root.querySelectorAll(selector);
            if (nodes.length) applyBatch(nodes);
        }

        const kpiRows = new Set();
        for (const slip of root.querySelectorAll('.kpi-slip')) {
            const row = slip.closest('.row');
            if (row) kpiRows.add(row);
        }
        for (const row of kpiRows) {
            applyBatch(row.querySelectorAll('.kpi-slip'));
        }

        const singleSelectors = [
            '.evidence-photo',
            '.dossier-evidence-photo',
            '.field-note',
            '.archive-summary > :nth-child(2)',
            '.bio-box',
        ];
        for (const selector of singleSelectors) {
            for (const el of root.querySelectorAll(selector)) {
                if (el.dataset && !el.dataset.tape) {
                    el.dataset.tape = pickOne([]);
                }
            }
        }
    }

    return { COUNT, VARIANTS, pickBatch, pickOne, next, applyBatch, assignAll };
})();

globalThis.TauTape = TauTape;

if (typeof document !== 'undefined') {
    document.addEventListener('DOMContentLoaded', () => {
        const path = location.pathname.replace(/\/$/, '') || '/';
        const section = path === '/round' || path.startsWith('/round/') ? '/rounds'
            : path === '/player' || path.startsWith('/player/') ? '/finder'
                : path === '/wrapped' || path.startsWith('/wrapped/') ? '/wrapped'
                    : path;
        for (const link of document.querySelectorAll('#archive-navigation a')) {
            if (link.pathname !== section) continue;
            link.classList.add('active');
            link.setAttribute('aria-current', section === path ? 'page' : 'location');
            link.closest('.dropdown')?.querySelector('.dropdown-toggle').classList.add('active');
            break;
        }

        TauTape.assignAll(document);

        if (typeof jQuery !== 'undefined') {
            jQuery(document).on('page.dt', 'table', function () {
                const slip = this.closest('.evidence-slip');
                if (slip) TauTape.next(slip);
            });
        }
    });
}
