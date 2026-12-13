(() => {
  const sidebar = document.querySelector('[data-workspace-sidebar]');
  if (!sidebar) return;
  const desktop = window.matchMedia('(min-width: 1100px)');
  const mobile = window.matchMedia('(max-width: 759px)');
  const toggles = [...document.querySelectorAll('[data-navigation-toggle]')];
  const backdrop = document.querySelector('[data-navigation-backdrop]');
  const account = document.querySelector('#workspace-account');
  const accountToggle = document.querySelector('[data-account-toggle]');
  const navigationTrap = window.AIGatewayDialogFocus.createFocusTrap({ root: sidebar });
  const accountTrap = window.AIGatewayDialogFocus.createFocusTrap({ root: account });
  let navigationOpen = false;
  let inertElements = [];

  const overlayEvent = (name) => document.dispatchEvent(new CustomEvent('workspace-overlay', { detail: name }));
  const refreshScrollLock = () => document.body.classList.toggle('workspace-overlay-open', navigationOpen || !account.hidden);
  const closeAccount = ({ restore = true } = {}) => {
    if (account.hidden) return;
    account.hidden = true;
    accountToggle.setAttribute('aria-expanded', 'false');
    accountTrap.deactivate({ restore });
    refreshScrollLock();
  };
  const closeNavigation = ({ restore = true } = {}) => {
    if (!navigationOpen) return;
    navigationOpen = false;
    sidebar.classList.remove('is-open');
    sidebar.removeAttribute('role');
    sidebar.removeAttribute('aria-modal');
    backdrop.hidden = true;
    toggles.forEach(button => button.setAttribute('aria-expanded', 'false'));
    inertElements.forEach(([element, wasInert]) => { element.inert = wasInert; });
    inertElements = [];
    navigationTrap.deactivate({ restore });
    refreshScrollLock();
  };
  const openNavigation = (trigger) => {
    if (desktop.matches) return;
    overlayEvent('navigation');
    navigationOpen = true;
    sidebar.classList.add('is-open');
    sidebar.setAttribute('role', 'dialog');
    sidebar.setAttribute('aria-modal', 'true');
    backdrop.hidden = false;
    toggles.forEach(button => button.setAttribute('aria-expanded', 'true'));
    inertElements = [...document.querySelectorAll('main, .workspace-topbar, .workspace-mobile-nav')].map(element => [element, element.inert]);
    inertElements.forEach(([element]) => { element.inert = true; });
    refreshScrollLock();
    navigationTrap.activate({ trigger, initialFocus: sidebar.querySelector('[data-navigation-close]'), onEscape: closeNavigation });
  };
  toggles.forEach(button => button.addEventListener('click', () => navigationOpen ? closeNavigation() : openNavigation(button)));
  sidebar.querySelector('[data-navigation-close]').addEventListener('click', closeNavigation);
  backdrop.addEventListener('click', () => closeNavigation());
  sidebar.addEventListener('click', event => {
    if (event.target.closest('a[href]')) closeNavigation({ restore: false });
  });
  accountToggle.addEventListener('click', () => {
    if (!account.hidden) return closeAccount();
    overlayEvent('account');
    account.hidden = false;
    accountToggle.setAttribute('aria-expanded', 'true');
    refreshScrollLock();
    accountTrap.activate({ trigger: accountToggle, initialFocus: account.querySelector('[data-account-close]'), onEscape: closeAccount });
  });
  account.querySelector('[data-account-close]').addEventListener('click', closeAccount);
  document.addEventListener('click', event => {
    if (!account.hidden && !account.contains(event.target) && !accountToggle.contains(event.target)) closeAccount({ restore: false });
  });
  document.addEventListener('workspace-overlay', event => {
    if (event.detail !== 'navigation') closeNavigation({ restore: false });
    if (event.detail !== 'account') closeAccount({ restore: false });
  });
  const resize = () => {
    // The media query can hide the focused close button before this callback runs.
    const focusWasInSidebar = navigationOpen || sidebar.contains(document.activeElement);
    const focusWasInAccount = account.contains(document.activeElement);
    closeNavigation({ restore: false });
    closeAccount({ restore: false });
    if (focusWasInSidebar) {
      const target = mobile.matches ? toggles.find(button => button.getClientRects().length) : sidebar.querySelector('[aria-current="page"], .workspace-link');
      target?.focus({ preventScroll: true });
    } else if (focusWasInAccount) accountToggle.focus({ preventScroll: true });
  };
  desktop.addEventListener('change', resize);
  mobile.addEventListener('change', resize);

  const currentPath = (sidebar.dataset.navigationPath || location.pathname).replace(/\/$/, '') || '/';
  for (const nav of document.querySelectorAll('.workspace-sidebar, .workspace-mobile-nav')) {
    const matching = [...nav.querySelectorAll('a[href]')].filter(link => {
      const path = new URL(link.href, location.origin).pathname.replace(/\/$/, '') || '/';
      return currentPath === path || (path !== '/admin' && currentPath.startsWith(`${path}/`));
    }).sort((a, b) => b.pathname.length - a.pathname.length)[0];
    matching?.setAttribute('aria-current', 'page');
  }
  document.documentElement.classList.add('shell-ready');

  // Build from the current view, never from a global list of privileged routes.
  const finder = document.querySelector('.workspace-finder');
  if (!finder) return;
  const search = finder.querySelector('input');
  const results = finder.querySelector('.workspace-find-results');
  const normalize = value => value.toLowerCase().replaceAll('ё', 'е').trim();
  const entries = [];
  function renderMatches() {
    const terms = normalize(search.value).split(/\s+/);
    results.replaceChildren();
    let lastGroup;
    for (const { group, label, action, keywords } of entries) {
      if (!terms.every(term => keywords.includes(term))) continue;
      if (group !== lastGroup) {
        const heading = document.createElement('strong');
        heading.textContent = group;
        results.append(heading);
        lastGroup = group;
      }
      const item = document.createElement('button');
      item.type = 'button';
      item.textContent = label;
      item.addEventListener('click', () => { finder.close(); action(); });
      results.append(item);
    }
    results.scrollTop = 0;
    finder.querySelector('[role=status]').hidden = !!results.childElementCount;
  }
  function openFinder(event) {
    overlayEvent('finder');
    entries.length = 0;
    const add = (group, title, action, alias = '') => {
      const label = (title || '').trim().replace(/\s+/g, ' ').replace(/\s+\?$/, '');
      if (label) entries.push({ group, label, action, keywords: normalize(label + ' ' + group + ' ' + alias) });
    };
    const local = event.currentTarget.closest('#studio-settings');
    if (!local) {
      const main = document.querySelector('main');
      const shortcuts = new Map();
      if (document.querySelector('.workspace-topbar:not(.user-topbar)')) {
        const targets = main?.querySelectorAll('h2, [data-storage-filters], [data-storage-list], .storage-pagination') || [];
        for (const el of targets) {
          if (el.closest('dialog, [hidden], [inert], [role=dialog]') || !el.getClientRects().length) continue;
          const label = el.matches('[data-storage-filters]') ? 'Поиск и фильтры'
            : el.matches('[data-storage-list]') ? 'Записи хранилища'
            : el.matches('.storage-pagination') ? 'Страницы записей' : el.textContent;
          shortcuts.set(el, label);
        }
        for (const [el, label] of shortcuts) {
          add('На этой странице', label, () => {
            if (!el.hasAttribute('tabindex')) el.tabIndex = -1;
            el.scrollIntoView({ block: 'start', behavior: 'instant' });
            el.focus({ preventScroll: true });
          });
        }
      }
      for (const link of sidebar.querySelectorAll('a.workspace-link[href]:not([aria-current])')) {
        add('Разделы', link.getAttribute('aria-label'), () => link.click());
      }
      const targets = main?.querySelectorAll('h2, h3, summary, label.ui-field') || [];
      for (const el of targets) {
        if (shortcuts.has(el)) continue;
        if (el.closest('[hidden], [inert], dialog, [role=dialog], .studio-help, .media-library-card, .task-list')) continue;
        const field = el.matches('label') && el.control;
        const title = field ? el.querySelector('.ui-field-label') : el;
        if (!title || field?.disabled || !el.getClientRects().length) continue;
        add('На странице', title.textContent, () => {
          if (el.matches('summary')) el.parentElement.open = true;
          if (el.matches('h2, h3')) el.tabIndex = -1;
          el.scrollIntoView({ block: 'center' });
          (field || el).focus({ preventScroll: true });
        });
      }
    }
    document.dispatchEvent(new CustomEvent('workspace-find-settings', { detail: add }));
    search.value = '';
    search.placeholder = local ? 'Найти настройку' : 'Раздел или настройка';
    renderMatches();
    finder.showModal();
  }
  document.querySelectorAll('[data-workspace-find]').forEach(button => button.addEventListener('click', openFinder));
  finder.querySelector('button').addEventListener('click', () => finder.close());
  finder.addEventListener('close', () => {
    results.replaceChildren();
    entries.length = 0;
  });
  search.addEventListener('input', renderMatches);
  finder.addEventListener('keydown', event => {
    if (event.isComposing) return;
    if (event.key === 'Escape') {
      event.preventDefault();
      finder.close();
      return;
    }
    if (event.target === search && event.key === 'Enter') {
      event.preventDefault();
      results.querySelector('button')?.click();
    }
    if (!['ArrowDown', 'ArrowUp'].includes(event.key)) return;
    event.preventDefault();
    const items = [search, ...results.querySelectorAll('button')];
    const delta = event.key === 'ArrowDown' ? 1 : -1;
    items[(items.indexOf(event.target) + delta + items.length) % items.length].focus();
  });
})();
