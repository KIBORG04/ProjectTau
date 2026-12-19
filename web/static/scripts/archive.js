Chart.defaults.color = '#4c5d6a';
Chart.defaults.borderColor = 'rgba(57, 91, 116, 0.22)';
Chart.defaults.font.family = 'ui-monospace, Consolas, monospace';
Chart.defaults.plugins.tooltip.backgroundColor = '#12243c';
Chart.defaults.plugins.tooltip.cornerRadius = 2;
Chart.defaults.plugins.tooltip.padding = 10;
Chart.defaults.plugins.legend.labels.boxWidth = 18;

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
});
