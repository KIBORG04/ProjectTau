(() => {
    function getRankImage(ckey, mmrPosition, totalPositions) {
        let img = "";
        let alt = "";

        if (ckey === "kiborg04") {
            img = "kiborg.png";
            alt = "god";
        } else if (ckey === "zeroinside") {
            img = "zero_inside.gif";
            alt = "zero_inside";
        } else if (ckey === "yastark") {
            img = "yastark.png";
            alt = "yastark";
        } else if (ckey === "hyda") {
            img = "hyda.png";
            alt = "hyda";
        } else if (mmrPosition === 1) {
            img = "evilcrab.png";
            alt = "top1";
        } else if (mmrPosition === 2) {
            img = "crab.png";
            alt = "top2";
        } else if (mmrPosition === 3) {
            img = "rat.png";
            alt = "top3";
        } else if (mmrPosition > 3 && mmrPosition <= totalPositions / 2) {
            img = "mushroom.png";
            alt = "default_chel";
        } else if (mmrPosition === totalPositions || mmrPosition >= totalPositions - 10) {
            img = "chic.png";
            alt = "unrobust";
        } else {
            img = "mouse.png";
            alt = "default_chel";
        }
        return { img, alt };
    }

    const search = document.getElementById('ckey_finder');
    const rows = document.getElementById('mmr-rows');
    const ledgerSlip = rows.closest('.evidence-slip');
    const status = document.getElementById('mmr-status');
    const previous = document.getElementById('previous');
    const next = document.getElementById('next');
    const last = document.getElementById('last');
    const size = 10;
    let players = [];
    let matches = [];
    let offset = 0;
    let hasRendered = false;

    function showPlayers(body, entries) {
        body.replaceChildren();
        for (const player of entries) {
            const row = body.insertRow();
            row.insertCell().textContent = player.place;
            const cell = row.insertCell();
            const icon = document.createElement('img');
            const rank = getRankImage(player.Ckey, player.place, players.length);
            icon.src = '/web/static/images/ranks/' + rank.img;
            icon.alt = rank.alt;
            const link = document.createElement('a');
            link.href = '/player/' + encodeURIComponent(player.Ckey);
            link.textContent = player.Ckey;
            cell.append(icon, link);
            row.insertCell().textContent = player.MMR;
        }
    }

    function render() {
        showPlayers(rows, matches.slice(offset, offset + size));
        if (hasRendered && ledgerSlip) window.TauTape?.next(ledgerSlip);
        hasRendered = true;
        status.textContent = matches.length
            ? (offset + 1) + '–' + Math.min(offset + size, matches.length) + ' из ' + matches.length
            : 'Игроков не найдено.';
        previous.disabled = offset === 0;
        next.disabled = last.disabled = offset + size >= matches.length;
    }

    function filter() {
        const query = search.value.trim().toLowerCase();
        matches = players.filter(player => player.Ckey.toLowerCase().includes(query));
        offset = 0;
        render();
    }

    previous.onclick = () => { offset -= size; render(); };
    next.onclick = () => { offset += size; render(); };
    last.onclick = () => { offset = Math.floor((matches.length - 1) / size) * size; render(); };
    search.disabled = true;
    $.getJSON('/api/mmr').done(data => {
        players = (data || []).sort((a, b) => b.MMR - a.MMR)
            .map((player, index) => ({ ...player, place: index + 1 }));
        showPlayers(document.getElementById('mmr-first'), players.slice(0, 3));
        showPlayers(document.getElementById('mmr-bottom'), players.slice(-3).reverse());
        document.getElementById('mmr-picks').hidden = players.length === 0;
        search.disabled = false;
        search.addEventListener('input', filter);
        filter();
    }).fail(() => { status.textContent = 'Не удалось загрузить рейтинг.'; });
})();
