/**
 * Сбрасывает масштаб графика "Онлайн по неделям".
 */
function resetWeeksZoom() {
    const chart = Chart.getChart('online-stat-all-weeks');
    chart?.resetZoom?.();
}

/**
 * Определяет время года по номеру недели.
 * @param {number} week - Номер недели (от 1 до 52/53).
 * @returns {string} Название сезона: 'winter', 'spring', 'summer', 'autumn'.
 */
function getSeason(week) {
    if (week >= 10 && week <= 22) return 'spring';
    if (week >= 23 && week <= 35) return 'summer';
    if (week >= 36 && week <= 48) return 'autumn';
    return 'winter';
}

const onlineChartInk = {
    average: '#136596',
    averageFill: '#1365961c',
    maximum: '#903e4c',
    maximumFill: '#903e4c18',
};

const seasonsPlugin = {
    id: 'seasonsPlugin',
    beforeDraw: (chart) => {
        const { ctx, chartArea: { top, bottom, right }, scales: { x } } = chart;

        if (!chart.data.labels || chart.data.labels.length === 0) {
            return;
        }

        ctx.save();

        const seasonColors = {
            winter: '#307aab1a',
            spring: '#976f5c13',
            summer: '#6d946019',
            autumn: '#a981421b'
        };

        let lastYear = null;

        chart.data.labels.forEach((label, index) => {
            const [year, week] = label.split('-').map(Number);

            const currentSeason = getSeason(week);
            ctx.fillStyle = seasonColors[currentSeason];

            const xStart = x.getPixelForValue(index);
            const xEnd = (index < chart.data.labels.length - 1) ? x.getPixelForValue(index + 1) : right;
            const width = xEnd - xStart;

            ctx.fillRect(xStart, top, width, bottom - top);

            if (lastYear !== null && year > lastYear) {
                const lineColor = '#5a6e7d75';

                ctx.beginPath();
                ctx.moveTo(xStart, top);
                ctx.lineTo(xStart, bottom);
                ctx.lineWidth = 1.2;
                ctx.strokeStyle = lineColor;
                ctx.stroke();
            }
            lastYear = year;
        });

        ctx.restore();
    }
};

function unescape(str) {
    if (!str) return str;
    return str.replace(/&#34;/g, '"')
        .replace(/&amp;/g, '&')
        .replace(/&lt;/g, '<')
        .replace(/&gt;/g, '>')
        .replace(/&quot;/g, '"')
        .replace(/&#039;/g, "'")
}

const dispatchPapers = ['cream', 'blue', 'rose', 'green'];

function createDispatchLoader(id, label, describe) {
    const note = document.getElementById(id);
    const heading = document.createElement('h3');
    heading.textContent = label;
    const refresh = document.createElement('button');
    refresh.type = 'button';
    refresh.className = 'btn btn-outline-secondary btn-sm';
    refresh.setAttribute('aria-label', 'Обновить запись: ' + label);
    refresh.innerHTML = '<i class="fa-solid fa-arrow-rotate-right" aria-hidden="true"></i>';

    const header = document.createElement('div');
    header.className = 'dispatch-header';
    header.append(heading, refresh);
    const details = document.createElement('div');
    details.setAttribute('aria-live', 'polite');
    let paperIndex = Array.from(note.parentElement.children).indexOf(note);
    let placement;

    async function load(replacePaper = false) {
        refresh.disabled = true;
        header.querySelector('card-vote')?.setAttribute('inert', '');
        note.setAttribute('aria-busy', 'true');
        try {
            const response = await fetch('/api/' + id);
            if (!response.ok) throw new Error('HTTP ' + response.status);
            const data = await response.json();
            const kind = {random_last_phrase: 'phrase', random_announce: 'announcement',
                random_flavor: 'flavor', random_achievement: 'achievement'}[id];
            if (kind && data.source_id > 0 && window.CardVotes?.preload) {
                await window.CardVotes.preload([{kind, id: data.source_id}]);
            }
            const { title, body, source } = describe(data);
            const titleLine = document.createElement('p');
            titleLine.className = 'dispatch-title';
            titleLine.textContent = title;
            const bodyLine = document.createElement('p');
            bodyLine.className = 'dispatch-body';
            bodyLine.textContent = body;
            const sourceLine = document.createElement('p');
            sourceLine.className = 'dispatch-source';
            sourceLine.textContent = source;
            details.replaceChildren(titleLine, bodyLine);
            if (id === 'random_last_phrase' && data.context) {
                const {damage_type, damage_value, attacker, attacker_role} = data.context;
                const report = document.createElement('p');
                report.className = 'dispatch-source d-flex flex-wrap justify-content-between gap-1';
                if (damage_type && damage_value > 0) {
                    const damage = document.createElement('strong');
                    damage.className = 'text-danger';
                    damage.title = 'Преобладающий урон к моменту смерти';
                    damage.textContent = damage_type + ' · ' + damage_value.toLocaleString('ru-RU');
                    report.append(damage);
                }
                if (attacker) {
                    const attack = document.createElement('span');
                    attack.textContent = 'Последняя атака · ' + attacker + (attacker_role ? ' (' + attacker_role + ')' : '');
                    report.append(attack);
                }
                if (report.childElementCount) details.append(report);
            }
            if (source) details.append(sourceLine);
            const oldVote = header.querySelector('card-vote');
            if (kind && data.source_id > 0) {
                const vote = document.createElement('card-vote');
                vote.setAttribute('kind', kind);
                vote.setAttribute('source-id', data.source_id);
                if (oldVote) oldVote.replaceWith(vote);
                else header.insertBefore(vote, refresh);
            } else {
                oldVote?.remove();
            }
            if (replacePaper) {
                note.dataset.paper = dispatchPapers[paperIndex];
                paperIndex = (paperIndex + 1) % dispatchPapers.length;
                window.TauTape?.next(note, note.parentElement?.querySelectorAll('.dispatch-note'));
                placement?.cancel();
                if (!window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
                    placement = note.animate([
                        { opacity: .5, transform: 'translateY(-8px) rotate(4deg) skewX(-4deg) scale(.98)' },
                        { opacity: 1, transform: 'rotate(var(--note-angle))' },
                    ], { duration: 330, easing: 'cubic-bezier(.2, .75, .3, 1)' });
                }
            }
        } catch (error) {
            header.querySelector('card-vote')?.remove();
            const message = document.createElement('p');
            message.className = 'dispatch-source';
            message.textContent = 'Не удалось загрузить запись.';
            details.replaceChildren(message);
        } finally {
            if (!header.isConnected) note.replaceChildren(header, details);
            header.querySelector('card-vote')?.removeAttribute('inert');
            refresh.disabled = false;
            note.removeAttribute('aria-busy');
        }
    }

    refresh.addEventListener('click', () => load(true));
    load();
}

// ---- Global state ----
let onlineStatsData = null;
let chronicles = {};
let currentDataSourceWeeks = 'crew';
let currentDataSource90Days = 'crew';
let showArchivedOnline = false;

const apiCache = {};

function fetchJsonWithCache(url, fallbackValue = {}) {
    if (!apiCache[url]) {
        apiCache[url] = fetch(url).then(r => {
            if (!r.ok) throw new Error("HTTP error " + r.status);
            return r.json();
        }).catch(err => {
            console.error("Fetch error for " + url, err);
            delete apiCache[url];
            return fallbackValue;
        });
    }
    return apiCache[url];
}

document.addEventListener('DOMContentLoaded', () => {
    // Date inputs still trigger chronicle reload + chart rebuild for date-dependent views
    document.getElementById("date_start").addEventListener('change', onDatesChanged);
    document.getElementById("date_end").addEventListener('change', onDatesChanged);

    document.getElementById("toggleChronicles").addEventListener('change', function () {
        ['online-stat-all-weeks', 'online-stat-daytime', 'online-stat-month'].forEach(id => {
            const chart = Chart.getChart(id);
            if (chart) {
                chart.update();
            }
        });
    });

    const triggerWeeksChange = async (source) => {
        if (currentDataSourceWeeks !== source) {
            currentDataSourceWeeks = source;
            if (!onlineStatsData) return;
            const chart = Chart.getChart('online-stat-all-weeks');
            if (chart) chart.destroy();
            await buildWeeksChart();
        }
    };

    const trigger90DaysChange = async (source) => {
        if (currentDataSource90Days !== source) {
            currentDataSource90Days = source;
            showArchivedOnline = false;
            if (!onlineStatsData) return;
            await buildLast90DaysChart();
        }
    };

    document.getElementById("weeksConcurrent").addEventListener('change', () => triggerWeeksChange('concurrent'));
    document.getElementById("weeksCrew").addEventListener('change', () => triggerWeeksChange('crew'));
    document.getElementById("monthConcurrent").addEventListener('change', () => trigger90DaysChange('concurrent'));
    document.getElementById("monthCrew").addEventListener('change', () => trigger90DaysChange('crew'));
    document.getElementById('online-stat-month-archive').addEventListener('click', () => {
        showArchivedOnline = !showArchivedOnline;
        buildLast90DaysChart();
    });

    createDispatchLoader('random_announce', 'Объявление', data => ({
        title: data.Title, body: unescape(data.Content), source: data.Author,
    }));
    createDispatchLoader('random_achievement', 'Достижение', data => ({
        title: data.Title, body: unescape(data.Desc), source: data.Key + ' / ' + data.Name,
    }));
    createDispatchLoader('random_flavor', 'Персонаж', data => ({
        title: data.Name, body: unescape(data.Flavor), source: [data.Gender, data.Age, data.Species].join(', '),
    }));
    createDispatchLoader('random_last_phrase', 'Последние слова', data => ({
        title: data.Name, body: '«' + data.Phrase + '»', source: 'Раунд № ' + data.RoundID + ' · ' + data.TimeOfDeath,
    }));

    loadOnlineStats();
});

/**
 * Loads the pre-calculated JSON and builds all charts.
 */
async function loadOnlineStats() {
    try {
        const response = await fetch('/web/static/data/online_stats.json');
        if (!response.ok) throw new Error(`HTTP ${response.status}`);
        onlineStatsData = await response.json();
    } catch (err) {
        console.error('Failed to load online stats JSON:', err);
        for (const plot of document.querySelectorAll('.chart-plot')) {
            plot.insertAdjacentHTML('beforebegin',
                '<p class="chart-status alert alert-warning">Не удалось загрузить данные онлайн-статистики.</p>');
        }
        return;
    }

    await getChronicles();
    await buildAllCharts();
}

function renderStatsDates(container, startDate, endDate) {
    if (!container) return;
    const startSpan = document.createElement('span');
    startSpan.className = 'text-danger';
    startSpan.textContent = startDate || '';
    const endSpan = document.createElement('span');
    endSpan.className = 'text-success';
    endSpan.textContent = endDate || '';
    container.replaceChildren(startSpan, ' - ', endSpan);
}

/**
 * Called when the user changes dates in the menu bar.
 * Only chronicles need reloading since chart data is from the JSON.
 */
async function onDatesChanged() {
    const menuDateStart = document.getElementById('date_start').value;
    const menuDateEnd = document.getElementById('date_end').value;

    renderStatsDates(document.getElementById("online-stat-current-dates"), menuDateStart, menuDateEnd);

    await getChronicles();
    await rebuildChartsAfterChronicleUpdate();
}

/**
 * Build all three chart canvases from the loaded JSON data.
 */
async function buildAllCharts() {
    if (!onlineStatsData) return;

    const menuDateStart = document.getElementById('date_start').value;
    const menuDateEnd = document.getElementById('date_end').value;

    renderStatsDates(document.getElementById("online-stat-current-dates"), menuDateStart, menuDateEnd);

    // ---- Chart 1: Online by Weeks (with zoom/pan) ----
    await buildWeeksChart();

    // ---- Chart 2: Average online by hours ----
    buildDaytimeChart();

    // ---- Chart 3: Last 90 days ----
    await buildLast90DaysChart();
}

/**
 * Rebuild charts that depend on chronicles (i.e. after date change).
 */
async function rebuildChartsAfterChronicleUpdate() {
    ['online-stat-all-weeks', 'online-stat-daytime', 'online-stat-month'].forEach(id => {
        const chart = Chart.getChart(id);
        if (chart) chart.destroy();
    });
    await buildAllCharts();
}

// ======================================================================
//  Chart 1: Online by Weeks (with zoom/pan)
// ======================================================================

/**
 * Calculates Simple Moving Average (SMA).
 * For early elements (index < windowSize), it averages available elements.
 */
function calculateSMA(data, windowSize) {
    if (!data || data.length === 0) return [];
    const result = [];
    let sum = 0;
    for (let i = 0; i < data.length; i++) {
        sum += data[i];
        if (i >= windowSize) {
            sum -= data[i - windowSize];
        }
        const count = Math.min(i + 1, windowSize);
        result.push(sum / count);
    }
    return result;
}

async function buildWeeksChart() {
    const source = currentDataSourceWeeks;
    let accuDataRaw, pccuDataRaw, labels;

    if (source === 'concurrent') {
        const weeksData = onlineStatsData.weeks;
        const accuLabels = Object.keys(weeksData.accu);
        const pccuLabels = Object.keys(weeksData.pccu);

        // Merge labels and sort
        const allLabelsSet = new Set([...accuLabels, ...pccuLabels]);
        labels = Array.from(allLabelsSet).sort((a, b) => {
            const [ay, aw] = a.split('-').map(Number);
            const [by, bw] = b.split('-').map(Number);
            return ay !== by ? ay - by : aw - bw;
        });

        accuDataRaw = labels.map(l => weeksData.accu[l] || 0);
        pccuDataRaw = labels.map(l => weeksData.pccu[l] || 0);
    } else {
        const df = document.getElementById('date_start').value;
        const dt = document.getElementById('date_end').value;
        const avgData = await fetchJsonWithCache(`/api/online_stat_weeks?dateFrom=${df}&dateTo=${dt}`);
        const maxData = await fetchJsonWithCache(`/api/online_stat_weeks_max?dateFrom=${df}&dateTo=${dt}`);

        labels = Array.from(new Set([...Object.keys(avgData), ...Object.keys(maxData)])).sort((a, b) => {
            const [ay, aw] = a.split('-').map(Number);
            const [by, bw] = b.split('-').map(Number);
            return ay !== by ? ay - by : aw - bw;
        });

        accuDataRaw = labels.map(l => avgData[l] || 0);
        pccuDataRaw = labels.map(l => maxData[l] || 0);
    }

    let accuData, pccuData;
    if (source === 'concurrent') {
        accuData = calculateSMA(accuDataRaw, 4);
        pccuData = pccuDataRaw; // No SMA on peak — smoothing would distort the peak meaning
    } else {
        accuData = accuDataRaw;
        pccuData = pccuDataRaw;
    }



    if (source !== currentDataSourceWeeks) return;
    const chroniclesInRange = getChroniclesForWeeks(labels);

    const canvas = document.getElementById('online-stat-all-weeks');

    Chart.getChart(canvas)?.destroy();
    new Chart(canvas, {
        type: 'line',
        data: {
            labels: labels,
            datasets: [
                {
                    label: 'Среднее',
                    data: accuData,
                    borderWidth: 2,
                    borderColor: onlineChartInk.average,
                    backgroundColor: onlineChartInk.averageFill,
                    fill: true,
                    tension: 0.3,
                    pointRadius: 0,
                    hitRadius: 10,
                    hoverRadius: 4,
                },
                {
                    label: 'Максимум',
                    data: pccuData,
                    borderWidth: 2,
                    borderColor: onlineChartInk.maximum,
                    backgroundColor: onlineChartInk.maximumFill,
                    fill: true,
                    tension: 0.3,
                    pointRadius: 0,
                    hitRadius: 10,
                    hoverRadius: 4,
                }
            ]
        },
        options: {
            responsive: true,
            maintainAspectRatio: false,
            interaction: {
                mode: 'index',
                intersect: false,
            },
            plugins: {
                zoom: {
                    pan: {
                        enabled: true,
                        mode: 'x',
                    },
                    zoom: {
                        wheel: { enabled: true },
                        pinch: { enabled: true },
                        drag: {
                            enabled: true,
                            modifierKey: 'shift',
                        },
                        mode: 'x',
                    },
                },
            },
            scales: {
                y: {
                    beginAtZero: true
                },
                x: {
                    grid: { display: false },
                    ticks: { maxRotation: 0, autoSkipPadding: 8 }
                }
            }
        },
        plugins: [
            seasonsPlugin,
            createChroniclesPlugin(chroniclesInRange),
        ]
    });
}

// ======================================================================
//  Chart 2: Daytime
// ======================================================================

function buildDaytimeChart() {
    const daytimeData = onlineStatsData.daytime;

    // Build sorted labels (0, 2, 4, ..., 22) and format as "HH:00"
    const rawKeys = Object.keys(daytimeData.accu).map(Number).sort((a, b) => a - b);
    const labels = rawKeys.map(h => `${String(h).padStart(2, '0')}:00`);
    const data = rawKeys.map(h => daytimeData.accu[h] || 0);


    const canvas = document.getElementById('online-stat-daytime');

    Chart.getChart(canvas)?.destroy();
    new Chart(canvas, {
        type: 'line',
        data: {
            labels: labels,
            datasets: [{
                label: 'Среднее число игроков',
                data: data,
                borderColor: onlineChartInk.average,
                backgroundColor: onlineChartInk.averageFill,
                borderWidth: 2,
                fill: true,
            }]
        },
        options: {
            maintainAspectRatio: false,
            scales: {
                y: {
                    beginAtZero: true
                },
                x: {
                    grid: { display: false },
                    ticks: { maxRotation: 0, autoSkipPadding: 8 }
                }
            }
        }
    });
}

// ======================================================================
//  Chart 3: Last 90 days
// ======================================================================

async function buildLast90DaysChart() {
    const source = currentDataSource90Days;
    const today = new Date();
    const utcDate = daysAgo => new Date(Date.UTC(today.getFullYear(), today.getMonth(), today.getDate() - daysAgo))
        .toISOString().slice(0, 10);
    const firstDay = utcDate(90);
    const lastDay = utcDate(1);
    let average, maximum;
    if (source === 'concurrent') {
        const last90 = onlineStatsData.last_90_days;
        average = last90?.accu ?? {};
        maximum = last90?.pccu ?? {};
    } else {
        const range = `dateFrom=${firstDay}&dateTo=${lastDay}`;
        [average, maximum] = await Promise.all([
            fetchJsonWithCache(`/api/online_stat?${range}`),
            fetchJsonWithCache(`/api/online_stat_max?${range}`),
        ]);
    }

    if (source !== currentDataSource90Days) return;
    const availableDays = [...new Set([...Object.keys(average), ...Object.keys(maximum)])].sort();
    const observedDays = source === 'concurrent'
        ? availableDays.filter(date => average[date] > 0 || maximum[date] > 0)
        : availableDays;
    let labels = observedDays.filter(date => date >= firstDay && date <= lastDay);
    const archiveAvailable = source === 'concurrent' && !labels.length &&
        observedDays.some(date => date < firstDay);
    const archiveVisible = archiveAvailable && showArchivedOnline;
    if (archiveVisible) labels = observedDays.filter(date => date < firstDay);

    const status = document.getElementById('online-stat-month-status');
    status.classList.toggle('d-none', labels.length > 0 && !archiveVisible);
    status.textContent = archiveVisible
        ? `Архив онлайна · ${labels[0]} — ${labels.at(-1)}`
        : 'За последние 90 дней данных нет.';
    const archiveButton = document.getElementById('online-stat-month-archive');
    archiveButton.classList.toggle('d-none', !archiveAvailable);
    archiveButton.textContent = archiveVisible ? 'Скрыть архив' : 'Показать последний доступный период';
    archiveButton.setAttribute('aria-expanded', String(archiveVisible));

    const canvas = document.getElementById('online-stat-month');
    Chart.getChart(canvas)?.destroy();
    canvas.parentElement.classList.toggle('d-none', !labels.length);
    if (!labels.length) return;
    const accuData = labels.map(date => average[date] ?? null);
    const pccuData = labels.map(date => maximum[date] ?? null);
    const chroniclesInRange = getChroniclesInRange(labels);
    new Chart(canvas, {
        type: 'line',
        data: {
            labels: labels,
            datasets: [
                {
                    label: 'Среднее',
                    data: accuData,
                    borderColor: onlineChartInk.average,
                    backgroundColor: onlineChartInk.average,
                    borderWidth: 2,
                    pointRadius: 0,
                },
                {
                    label: 'Максимум',
                    data: pccuData,
                    borderColor: onlineChartInk.maximum,
                    backgroundColor: onlineChartInk.maximum,
                    borderWidth: 2,
                    pointRadius: 0,
                }
            ]
        },
        options: {
            maintainAspectRatio: false,
            spanGaps: source === 'crew',
            scales: {
                y: {
                    beginAtZero: true
                },
                x: {
                    grid: { display: false },
                    ticks: { maxRotation: 0, autoSkipPadding: 8 }
                }
            }
        },
        plugins: [createChroniclesPlugin(chroniclesInRange)]
    });
}

// ======================================================================
//  Chronicles (events/important dates)
// ======================================================================

function getChronicles() {
    // Получаем сразу все хроники (с запасом), чтобы "игроки онлайн" за все годы (с 2013) отрисовывались корректно
    const dateFrom = "2010-01-01";
    const dateTo = "2040-01-01";

    return new Promise((resolve, reject) => {
        const params = new URLSearchParams({ dateFrom: dateFrom, dateTo: dateTo });
        fetchJsonWithCache(`/api/chronicles_daytime?${params}`)
            .then(data => {
                chronicles = {};

                const eventsByDate = {};

                for (const [key, value] of Object.entries(data)) {
                    const dateOnly = key.split('T')[0];

                    if (!eventsByDate[dateOnly]) {
                        eventsByDate[dateOnly] = [];
                    }

                    eventsByDate[dateOnly].push(value);
                }

                for (const [date, events] of Object.entries(eventsByDate)) {
                    if (events.length === 1) {
                        chronicles[date] = events[0];
                    } else {
                        chronicles[date] = events.join(' | ');
                    }
                }

                resolve();
            })
            .catch(error => {
                reject(error);
            });
    });
}

function getChroniclesForWeeks(weekLabels) {
    const result = [];

    weekLabels.forEach(weekLabel => {
        const [year, week] = weekLabel.split('-').map(Number);
        const weekDates = getDatesOfWeek(year, week);
        const weekEvents = [];

        weekDates.forEach(date => {
            const dateStr = formatDateForChronicle(date);
            if (chronicles[dateStr]) {
                weekEvents.push(chronicles[dateStr]);
            }
        });

        if (weekEvents.length > 0) {
            result.push({
                date: weekLabel,
                text: weekEvents.join('|')
            });
        }
    });

    return result;
}

function getDatesOfWeek(year, week) {
    // По стандарту ISO 8601, 4 января всегда принадлежит первой неделе года
    const jan4 = new Date(year, 0, 4);

    // Получаем день недели для 4 января (1 - понедельник, ..., 7 - воскресенье)
    const dayOfJan4 = jan4.getDay() || 7;

    // Находим дату понедельника первой недели (может уйти на конец декабря предыдущего года)
    const firstMonday = new Date(year, 0, 4 - dayOfJan4 + 1);

    // Сдвигаем дату на нужное количество недель вперед
    const startOfWeek = new Date(firstMonday);
    startOfWeek.setDate(firstMonday.getDate() + (week - 1) * 7);

    // Собираем 7 дней этой недели
    const dates = [];
    for (let i = 0; i < 7; i++) {
        const date = new Date(startOfWeek);
        date.setDate(date.getDate() + i);
        dates.push(date);
    }

    return dates;
}

function formatDateForChronicle(date) {
    return date.toISOString().split('T')[0];
}

function getChroniclesInRange(labels) {
    const result = [];
    labels.forEach(date => {
        if (chronicles[date]) {
            result.push({
                date: date,
                text: chronicles[date]
            });
        }
    });
    return result;
}

/**
 * Creates a Chart.js plugin that draws chronicle lines and hover tooltips.
 */
function createChroniclesPlugin(chroniclesInRange) {
    return {
        id: 'chroniclesPlugin',
        afterDraw: function (chart) {
            if (!document.getElementById("toggleChronicles").checked) return;
            const ctx = chart.ctx;
            const xAxis = chart.scales.x;
            const yAxis = chart.scales.y;

            const hoveredX = chart._hoveredChronicleData || [];

            chroniclesInRange.forEach(chronicle => {
                const xPos = xAxis.getPixelForValue(chronicle.date);
                if (xPos === undefined || isNaN(xPos)) return;

                ctx.save();
                ctx.beginPath();
                ctx.moveTo(xPos, yAxis.top);
                ctx.lineTo(xPos, yAxis.bottom);

                if (hoveredX.includes(xPos)) {
                    ctx.lineWidth = 3;
                    ctx.strokeStyle = '#903e4ccc';
                } else {
                    ctx.lineWidth = 2;
                    ctx.strokeStyle = '#903e4c3d';
                }

                ctx.stroke();
                ctx.restore();
            });
        },
        afterEvent: function (chart, args) {
            const tooltipEl = document.getElementById('chronicle-tooltip');
            if (!tooltipEl) return;

            if (!document.getElementById("toggleChronicles").checked) {
                if (!tooltipEl.classList.contains('d-none')) {
                    tooltipEl.classList.add('d-none');
                    if (chart._hoveredChronicles) {
                        chart._hoveredChronicles = null;
                        chart._hoveredChronicleData = [];
                        chart.draw();
                    }
                }
                return;
            }

            if (args.event.type === 'mouseout') {
                tooltipEl.classList.add('d-none');
                if (chart._hoveredChronicles) {
                    chart._hoveredChronicles = null;
                    chart._hoveredChronicleData = [];
                    chart.draw();
                }
                return;
            }

            if (args.event.type !== 'mousemove') return;

            const xAxis = chart.scales.x;
            const mouseX = args.event.x;
            const mouseY = args.event.y;

            const HOVER_RADIUS = 5;
            let closeChronicles = [];

            chroniclesInRange.forEach(chronicle => {
                const xPos = xAxis.getPixelForValue(chronicle.date);
                if (xPos !== undefined && !isNaN(xPos)) {
                    const distance = Math.abs(mouseX - xPos);
                    if (distance <= HOVER_RADIUS) {
                        closeChronicles.push({ chronicle, xPos, distance });
                    }
                }
            });

            if (closeChronicles.length > 0) {
                closeChronicles.sort((a, b) => a.xPos - b.xPos);

                const details = document.createDocumentFragment();
                for (const { chronicle } of closeChronicles) {
                    const date = document.createElement('strong');
                    date.textContent = chronicle.date;
                    const events = document.createElement('ul');
                    for (const event of chronicle.text.split('|')) {
                        const item = document.createElement('li');
                        item.textContent = event.trim();
                        events.append(item);
                    }
                    details.append(date, events);
                }
                tooltipEl.replaceChildren(details);
                tooltipEl.classList.remove('d-none');

                const canvasRect = chart.canvas.getBoundingClientRect();

                let targetLeft = canvasRect.left + mouseX + window.scrollX + 15;
                let targetTop = canvasRect.top + mouseY + window.scrollY - 15;

                // Simple collision detection with right edge (flip to left of cursor)
                if (targetLeft + tooltipEl.offsetWidth > window.innerWidth + window.scrollX - 20) {
                    targetLeft = (canvasRect.left + mouseX + window.scrollX) - tooltipEl.offsetWidth - 15;
                }

                // Collision detection with bottom edge (shift up)
                if (targetTop + tooltipEl.offsetHeight > window.innerHeight + window.scrollY - 20) {
                    targetTop = window.innerHeight + window.scrollY - tooltipEl.offsetHeight - 20;
                }

                // Collision detection with top edge (if it shifted too far up)
                if (targetTop < window.scrollY + 20) {
                    targetTop = window.scrollY + 20;
                }

                tooltipEl.style.left = Math.max(window.scrollX + 8, targetLeft) + 'px';
                tooltipEl.style.top = targetTop + 'px';

                const currentHoverIds = closeChronicles.map(c => c.chronicle.date).join(',');
                if (chart._hoveredChronicles !== currentHoverIds) {
                    chart._hoveredChronicles = currentHoverIds;
                    chart._hoveredChronicleData = closeChronicles.map(c => c.xPos);
                    chart.draw();
                }
            } else {
                if (!tooltipEl.classList.contains('d-none')) {
                    tooltipEl.classList.add('d-none');
                }
                if (chart._hoveredChronicles) {
                    chart._hoveredChronicles = null;
                    chart._hoveredChronicleData = [];
                    chart.draw();
                }
            }
        }
    };
}
