Chart.defaults.color = '#5c5649';
Chart.defaults.borderColor = 'rgba(77, 65, 47, 0.18)';
Chart.defaults.font.family = 'ui-monospace, Consolas, monospace';
Chart.defaults.plugins.tooltip.backgroundColor = '#2c2d25';
Chart.defaults.plugins.tooltip.cornerRadius = 2;
Chart.defaults.plugins.tooltip.padding = 10;
Chart.defaults.plugins.legend.labels.boxWidth = 18;

document.addEventListener('DOMContentLoaded', () => {
    const path = location.pathname.replace(/\/$/, '') || '/';
    const section = path === '/round' || path.startsWith('/round/') ? '/rounds'
        : path === '/player' || path.startsWith('/player/') ? '/finder'
            : path;
    for (const link of document.querySelectorAll('#archive-navigation a')) {
        if (link.pathname !== section) continue;
        link.classList.add('active');
        link.setAttribute('aria-current', section === path ? 'page' : 'location');
        link.closest('.dropdown')?.querySelector('.dropdown-toggle').classList.add('active');
        break;
    }
});
