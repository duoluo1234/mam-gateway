(function () {
  if (window.__LDM_WIS_MOUNTED__) return;
  window.__LDM_WIS_MOUNTED__ = true;

  /* ==========================================================================
   * 1. Preferences & Appearance Engine (LDM Liquid Glass)
   * ========================================================================== */
  var PREFS_KEY = 'mam.wis.prefs.v2';
  var PALETTES = [
    { id: 'apple-blue', name: '晴空蓝', desc: 'Apple 默认浅色 · 纯净清爽', dark: false, bg: '#f4f5f7', accent: '#0071e3' },
    { id: 'apple-sprout', name: '萌芽绿', desc: '自然绿芽 · 清新克制', dark: false, bg: '#f3f6f4', accent: '#1f873a' },
    { id: 'cream', name: '米白暖纸', desc: '经典暖白 · 柔和护眼', dark: false, bg: '#f4f3ea', accent: '#d99300' },
    { id: 'apple-dark', name: '深空黑', desc: 'Apple 系统深色 · 夜间专注', dark: true, bg: '#0c0d10', accent: '#2f88ff' },
    { id: 'obsidian-telemetry', name: '深空遥测台', desc: '精密仪器蓝黑 · 微明度阶梯 + 语义光带', dark: true, bg: '#070b14', accent: '#38bdf8' }
  ];
  var WALLPAPERS = [
    { id: 'aurora', name: '极光幻彩', tone: 'dark' },
    { id: 'titanium', name: '深空钛金', tone: 'dark' },
    { id: 'telemetry', name: '深空遥测网格', tone: 'dark' },
    { id: 'glacier', name: '冰川晨曦', tone: 'light' },
    { id: 'solar', name: '流光暖阳', tone: 'light' }
  ];

  function loadPrefs() {
    var def = {
      palette: 'apple-blue',
      material: 'glass',
      wallpaper: 'aurora',
      glassTone: 'dark',
      blur: 18,
      alpha: 34,
      perfLite: false,
      customWp: '',
      layout: 'left',
      width: 'wide',
      collapsed: false,
      collapsedManual: false,
      brandName: 'm@m Gateway'
    };
    try {
      var raw = localStorage.getItem(PREFS_KEY);
      if (raw) return Object.assign(def, JSON.parse(raw));
    } catch (e) {}
    return def;
  }
  var prefs = loadPrefs();
  function savePrefs() {
    try { localStorage.setItem(PREFS_KEY, JSON.stringify(prefs)); } catch (e) {}
  }
  function isMobileDrawerMode() {
    var w = window.innerWidth || document.documentElement.clientWidth || 1280;
    var h = window.innerHeight || document.documentElement.clientHeight || 800;
    return w <= 820 || (w <= 1024 && h > w);
  }
  function isCompactDesktopMode() {
    var w = window.innerWidth || document.documentElement.clientWidth || 1280;
    return !isMobileDrawerMode() && w <= 1180;
  }
  var drawerOpen = false;
  function setDrawerOpen(open) {
    drawerOpen = !!open && isMobileDrawerMode();
    document.documentElement.setAttribute('data-wis-drawer-open', drawerOpen ? '1' : '0');
    var btn = document.getElementById('wis-collapse-btn');
    if (btn) btn.setAttribute('aria-expanded', drawerOpen ? 'true' : 'false');
  }
  function syncResponsiveMode() {
    var html = document.documentElement;
    var mobile = isMobileDrawerMode();
    html.setAttribute('data-wis-mobile', mobile ? '1' : '0');
    if (!mobile && drawerOpen) setDrawerOpen(false);
    var effectiveCollapsed = mobile ? false : (prefs.collapsedManual ? !!prefs.collapsed : (isCompactDesktopMode() || !!prefs.collapsed));
    html.setAttribute('data-wis-collapsed', effectiveCollapsed ? '1' : '0');
    var btn = document.getElementById('wis-collapse-btn');
    if (btn && typeof ICONS !== 'undefined') {
      btn.innerHTML = mobile ? ICONS.menu : ICONS.sidebar;
      btn.title = mobile ? '展开/收起导航菜单' : '折叠/展开侧栏';
      btn.setAttribute('aria-label', btn.title);
      btn.setAttribute('aria-expanded', mobile ? (drawerOpen ? 'true' : 'false') : (effectiveCollapsed ? 'false' : 'true'));
    }
  }
  function applyPrefs() {
    var html = document.documentElement;
    var isTel = prefs.material === 'telemetry';
    var isGlass = prefs.material === 'glass';
    var telLight = isTel && prefs.telTone === 'light';
    var pal = isTel
      ? (PALETTES.find(function (p) { return p.id === 'obsidian-telemetry'; }) || PALETTES[0])
      : (PALETTES.find(function (p) { return p.id === prefs.palette; }) || PALETTES[0]);
    var isDark = isTel ? !telLight : (isGlass ? (prefs.glassTone !== 'light') : pal.dark);
    html.setAttribute('data-wis-palette', pal.id);
    html.setAttribute('data-wis-material', isTel ? 'telemetry' : (isGlass ? 'glass' : 'solid'));
    html.setAttribute('data-wis-wp', isTel ? 'telemetry' : (prefs.wallpaper || 'aurora'));
    html.setAttribute('data-wis-glass', isDark ? 'dark' : 'light');
    html.setAttribute('data-wis-tel-tone', telLight ? 'light' : 'dark');
    html.setAttribute('data-wis-layout', prefs.layout === 'top' ? 'top' : 'left');
    html.setAttribute('data-wis-width', prefs.width || 'wide');
    html.setAttribute('data-wis-perf-lite', prefs.perfLite ? '1' : '0');
    html.setAttribute('data-wis-tel-grid', prefs.telGrid === false ? '0' : '1');
    html.setAttribute('data-wis-tel-compact', prefs.telCompact ? '1' : '0');
    html.setAttribute('data-theme', isDark ? 'dark' : 'light');
    syncResponsiveMode();
    html.style.setProperty('--lg-blur', (Number(prefs.blur) || 18) + 'px');
    html.style.setProperty('--lg-alpha', ((Number(prefs.alpha) || 34) / 100).toFixed(2));
    var wpEl = document.getElementById('wis-wallpaper');
    if (wpEl) {
      if (isGlass && prefs.customWp) {
        wpEl.style.backgroundImage = 'url("' + prefs.customWp + '")';
        wpEl.style.backgroundSize = 'cover';
      } else {
        wpEl.style.backgroundImage = '';
      }
    }
    document.querySelectorAll('.wis-brand-name').forEach(function (el) { el.textContent = prefs.brandName || 'm@m Gateway'; });
    document.title = (prefs.brandName || 'm@m Gateway') + ' · 统一控制台';
  }
  applyPrefs();

  /* ==========================================================================
   * 2. Navigation & Route Map (6 Primary Modules × Secondary Pill Tabs)
   * ========================================================================== */
  var ICONS = {
    overview: '<svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="3" width="7" height="9" rx="2"/><rect x="14" y="3" width="7" height="5" rx="2"/><rect x="14" y="12" width="7" height="9" rx="2"/><rect x="3" y="16" width="7" height="5" rx="2"/></svg>',
    monitor: '<svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><polyline points="22 12 18 12 15 21 9 3 6 12 2 12"/></svg>',
    outbound: '<svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="9"/><path d="M2 12h20"/><path d="M12 3a14 14 0 0 1 0 18"/><path d="M12 3a14 14 0 0 0 0 18"/></svg>',
    inbounds: '<svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M3 10.5 12 3l9 7.5"/><path d="M5 9.5V20a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1V9.5"/><path d="M9 21v-6a1 1 0 0 1 1-1h4a1 1 0 0 1 1 1v6"/></svg>',
    rules: '<svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M16 3h5v5"/><path d="M8 3H3v5"/><path d="M12 22v-8.3a4 4 0 0 0-1.172-2.872L3 3"/><path d="m15 9 6-6"/></svg>',
    dns: '<svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><rect x="2" y="4" width="20" height="6" rx="2"/><rect x="2" y="14" width="20" height="6" rx="2"/><line x1="6" y1="7" x2="6.01" y2="7"/><line x1="6" y1="17" x2="6.01" y2="17"/></svg>',
    settings: '<svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z"/></svg>',
    search: '<svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="11" cy="11" r="8"/><line x1="21" y1="21" x2="16.65" y2="16.65"/></svg>',
    sun: '<svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="4"/><path d="M12 2v2M12 20v2M4.93 4.93l1.41 1.41M17.66 17.66l1.41 1.41M2 12h2M20 12h2M6.34 17.66l-1.41 1.41M19.07 4.93l-1.41 1.41"/></svg>',
    moon: '<svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M21 12.79A9 9 0 1 1 11.21 3 7 7 0 0 0 21 12.79z"/></svg>',
    palette: '<svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="13.5" cy="6.5" r=".5"/><circle cx="17.5" cy="10.5" r=".5"/><circle cx="8.5" cy="7.5" r=".5"/><circle cx="6.5" cy="12.5" r=".5"/><path d="M12 2C6.5 2 2 6.5 2 12s4.5 10 10 10c.926 0 1.648-.746 1.648-1.688 0-.437-.18-.835-.437-1.125-.29-.289-.438-.652-.438-1.125a1.64 1.64 0 0 1 1.668-1.668h1.996c3.051 0 5.555-2.503 5.555-5.554C21.965 6.012 17.461 2 12 2z"/></svg>',
    sidebar: '<svg viewBox="0 0 24 24" width="16" height="16" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="3" width="18" height="18" rx="2"/><line x1="9" y1="3" x2="9" y2="21"/></svg>',
    menu: '<svg viewBox="0 0 24 24" width="17" height="17" fill="none" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round"><line x1="3" y1="6" x2="21" y2="6"/><line x1="3" y1="12" x2="21" y2="12"/><line x1="3" y1="18" x2="21" y2="18"/></svg>',
    more: '<svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="1"/><circle cx="19" cy="12" r="1"/><circle cx="5" cy="12" r="1"/></svg>'
  };

  var NAV_ITEMS = [
    {
      id: 'overview', label: '概览', icon: ICONS.overview, defaultTab: 'main',
      tabs: []
    },
    {
      id: 'monitor', label: '监控', icon: ICONS.monitor, defaultTab: 'connections',
      tabs: [
        { id: 'connections', label: '实时连接', kind: 'custom' },
        { id: 'clients', label: '内网客户端', kind: 'custom' },
        { id: 'device-groups', label: '设备分组管控', kind: 'custom' },
        { id: 'analytics', label: '长期趋势', kind: 'custom' },
        { id: 'service-logs', label: '服务日志', kind: 'custom' }
      ]
    },
    {
      id: 'outbound', label: '出口', icon: ICONS.outbound, defaultTab: 'groups',
      tabs: [
        { id: 'groups', label: '节点组', kind: 'custom' },
        { id: 'rules', label: '分流规则', kind: 'custom' },
        { id: 'nodes', label: '节点与订阅', kind: 'custom' },
        { id: 'radar', label: '分流雷达', kind: 'custom' },
        { id: 'ecmp', label: 'ECMP 快路', kind: 'custom' }
      ]
    },
    {
      id: 'inbounds', label: '入站', icon: ICONS.inbounds, defaultTab: 'proxy',
      tabs: [
        { id: 'proxy', label: '代理入站', kind: 'custom' },
        { id: 'wg', label: 'WireGuard 回家', kind: 'custom' },
        { id: 'external', label: '外网入口与反代', kind: 'custom' }
      ]
    },
    {
      id: 'dns', label: 'DNS', icon: ICONS.dns, defaultTab: 'upstreams',
      tabs: [
        { id: 'upstreams', label: '上游与状态', kind: 'custom' },
        { id: 'upstreams-health', label: '上游健康看板', kind: 'custom' },
        { id: 'rules', label: 'DNS 规则与名单', kind: 'custom' },
        { id: 'cache', label: '缓存与开关', kind: 'custom' },
        { id: 'cfopt', label: 'Hosts 与 CF 优选', kind: 'custom' },
        { id: 'logs', label: 'DNS 日志与拨测', kind: 'custom' }
      ]
    },
    {
      id: 'settings', label: '设置', icon: ICONS.settings, defaultTab: 'proxy',
      tabs: [
        { id: 'proxy', label: '代理与内核', kind: 'custom' },
        { id: 'router-adapter', label: '主路由自动对接', kind: 'custom' },
        { id: 'network', label: '网络优化', kind: 'custom' },
        { id: 'snapshots', label: '配置快照', kind: 'custom' },
        { id: 'panel', label: '面板与外观', kind: 'custom' },
        { id: 'upgrade', label: '面板更新', kind: 'custom' },
        { id: 'mcp', label: 'MCP 接入', kind: 'custom' },
        { id: 'guide', label: '接入指南', kind: 'custom' }
      ]
    }
  ];

  var curSection = 'overview';
  var curTab = 'main';
  var pendingDryRunHost = '';
  var pendingInboundRuleDraft = null;
  var pollTimer = null;
  var connAutoTimer = null;
  var connPrevSample = null;
  var ovPrevSample = null;
  var inlineDrawer = {};
  var groupMemberFilter = {}; // groupName -> 'all' | 'groups' | 'nodes'
  var managedRulesDraft = null;
  var managedRulesRevision = '';
  var managedRulesSaveChain = Promise.resolve();
  var presetRulesCache = [];
  var ruleTargets = ['🚀 默认代理', '🇯🇵 日本节点', '🇭🇰 香港节点', '🇸🇬 新加坡节点', '🇹🇼 台湾节点', '🇺🇸 美国节点', 'DIRECT', 'REJECT'];
  var latestOverview = null;
  var latestConns = null;
  var panoPaused = false;
  var panoFilter = 'all';
  var ovDistDim = 'node';
  var ovRankDim = 'domain';
  var connViewPaused = false;
  var connShowIP = false;
  var connRegexMode = false;
  var connPage = 1;
  var connPageSize = 100;
  var viewLoadSeq = 0;

  // Every page loader starts a new generation. Older async responses must not
  // touch the DOM after navigation or after a newer load of the same page.
  function beginViewLoad() { viewLoadSeq += 1; return viewLoadSeq; }
  function isViewLoadCurrent(token) { return token === viewLoadSeq; }

  /* ==========================================================================
   * 3. Helpers
   * ========================================================================== */
  function fmtCompactIPChips(ips, maxShow) {
    if (!Array.isArray(ips) || !ips.length) return '<span class="wis-muted">-</span>';
    var limit = maxShow || 2;
    var v4 = [], v6 = [];
    ips.forEach(function (ip) {
      var s = String(ip || '').trim();
      if (!s) return;
      if (s.indexOf(':') === -1) v4.push(s); else v6.push(s);
    });
    var ordered = v4.concat(v6);
    var shown = ordered.slice(0, limit);
    var rest = ordered.length - shown.length;
    var fullTip = ordered.join('\n');
    return '<span style="display:inline-flex;align-items:center;flex-wrap:wrap;gap:4px;vertical-align:middle" title="' + esc(fullTip) + '">' +
      shown.map(function (ip) { return '<span class="wis-pill wis-mono" style="font-size:11px;padding:1px 7px">' + esc(ip) + '</span>'; }).join('') +
      (rest > 0 ? '<span class="wis-pill acc wis-mono" style="font-size:10.5px;padding:1px 6px">+' + rest + '</span>' : '') +
    '</span>';
  }
  function esc(s) {
    return String(s == null ? '' : s).replace(/[&<>"']/g, function (c) {
      return ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c];
    });
  }
  function fmtTarget(t) {
    if (t === 'DIRECT') return '国内直连';
    if (t === 'REJECT') return '阻断拦截';
    return t || '-';
  }
  function fmtBytes(b) {
    b = Number(b) || 0;
    if (b < 1024) return b.toFixed(0) + ' B';
    if (b < 1048576) return (b / 1024).toFixed(1) + ' KB';
    if (b < 1073741824) return (b / 1048576).toFixed(2) + ' MB';
    return (b / 1073741824).toFixed(2) + ' GB';
  }
  function fmtUptime(sec) {
    sec = Math.max(0, Math.floor(Number(sec) || 0));
    var d = Math.floor(sec / 86400);
    var h = Math.floor((sec % 86400) / 3600);
    var m = Math.floor((sec % 3600) / 60);
    if (d > 0) return d + ' 天 ' + h + ' 小时';
    if (h > 0) return h + ' 小时 ' + m + ' 分钟';
    return m + ' 分钟';
  }
  function toast(msg, isErr) {
    var stack = document.getElementById('toast-stack');
    if (!stack) {
      stack = document.createElement('div');
      stack.id = 'toast-stack';
      stack.style.cssText = 'position:fixed;right:18px;bottom:18px;z-index:120;display:flex;flex-direction:column;gap:8px';
      document.body.appendChild(stack);
    }
    var d = document.createElement('div');
    d.style.cssText = 'padding:10px 14px;border-radius:12px;font-size:13px;font-weight:600;color:#fff;box-shadow:0 8px 24px rgba(0,0,0,.22);background:' + (isErr ? '#e0484e' : '#1f9d55');
    d.textContent = msg;
    stack.appendChild(d);
    setTimeout(function () { d.remove(); }, 2800);
  }
  async function api(path, opt) {
    var r = await fetch('/api/mam' + path, opt || {});
    var j = await r.json();
    if (!r.ok) {
      var apiErr = new Error((j && j.error) || ('HTTP ' + r.status));
      apiErr.status = r.status;
      apiErr.code = (j && j.code) || '';
      throw apiErr;
    }
    return j;
  }
  async function dnsApi(path) {
    var r = await fetch('/api/v1' + path);
    if (!r.ok) return null;
    return await r.json();
  }
  function copyText(txt) {
    if (navigator.clipboard && navigator.clipboard.writeText) {
      navigator.clipboard.writeText(txt).then(function () { toast('已复制到剪贴板'); }).catch(function () { fallbackCopy(txt); });
    } else fallbackCopy(txt);
  }
  function fallbackCopy(txt) {
    var ta = document.createElement('textarea');
    ta.value = txt;
    ta.style.cssText = 'position:fixed;opacity:0';
    document.body.appendChild(ta);
    ta.select();
    try { document.execCommand('copy'); toast('已复制到剪贴板'); } catch (e) { toast('复制失败', true); }
    ta.remove();
  }
  function stopTimers() {
    if (connAutoTimer) { clearInterval(connAutoTimer); connAutoTimer = null; }
  }

  /* ==========================================================================
   * 4. Shell Mounting & Native MosDNS Bridge
   * ========================================================================== */
  function clickNativeNav(nativeId) {
    var side = document.getElementById('side-nav');
    if (side) {
      var btn = side.querySelector('[data-route="' + nativeId + '"],[data-page="' + nativeId + '"],[data-view="' + nativeId + '"]');
      if (btn) { btn.click(); return; }
      var labelMap = { overview: '运行概览', logs: '查询日志', upstreams: 'DNS 管理', rules: '规则管理', management: '系统管理' };
      var want = labelMap[nativeId];
      if (want) {
        var found = Array.from(side.querySelectorAll('button,a')).find(function (el) {
          return (el.textContent || '').indexOf(want) !== -1;
        });
        if (found) { found.click(); return; }
      }
    }
    if (window.location.hash !== '#' + nativeId) {
      window.location.hash = '#' + nativeId;
    }
  }

  function findSection(id) {
    return NAV_ITEMS.find(function (n) { return n.id === id; }) || NAV_ITEMS[0];
  }

  function navigate(sectionId, tabId, extra) {
    viewLoadSeq += 1;
    stopTimers();
    if (typeof sectionId === 'string' && sectionId.indexOf('/') !== -1 && !tabId) {
      var parts = sectionId.split('/');
      sectionId = parts[0];
      tabId = parts[1];
    }
    // Backward-compatible redirects for reorganized modules
    if (sectionId === 'rules') {
      if (tabId === 'dns') { sectionId = 'dns'; tabId = 'rules'; }
      else if (tabId === 'radar') { sectionId = 'outbound'; tabId = 'radar'; }
      else { sectionId = 'outbound'; tabId = 'rules'; }
    } else if (sectionId === 'monitor' && tabId === 'dns-logs') {
      sectionId = 'dns'; tabId = 'logs';
    }
    var sec = findSection(sectionId);
    curSection = sec.id;
    curTab = tabId || sec.defaultTab;
    if (extra && extra.testHost) pendingDryRunHost = extra.testHost;

    var tabObj = sec.tabs.find(function (t) { return t.id === curTab; });
    if (sec.tabs.length && !tabObj) {
      curTab = sec.defaultTab;
      tabObj = sec.tabs.find(function (t) { return t.id === curTab; });
    }

    // Update URL hash cleanly (for native tabs, keep MosDNS hash synced via click)
    if (!tabObj || tabObj.kind !== 'native') {
      var h = '#/wis/' + curSection + (curTab && curTab !== 'main' ? ('/' + curTab) : '');
      if (window.location.hash !== h) history.replaceState(null, '', h);
    }

    renderChromeState();
    var nativePage = document.getElementById('page-content');
    var customView = document.getElementById('wis-custom-view');
    if (!nativePage || !customView) return;

    if (tabObj && tabObj.kind === 'native') {
      customView.style.display = 'none';
      nativePage.style.display = '';
      clickNativeNav(tabObj.nativeId);
    } else {
      nativePage.style.display = 'none';
      customView.style.display = '';
      renderCustomPage();
    }
  }

  function renderChromeState() {
    var sec = findSection(curSection);
    // Highlight sidebar, topbar nav & mobile tabbar
    document.querySelectorAll('[data-wis-nav]').forEach(function (b) {
      b.classList.toggle('on', b.dataset.wisNav === curSection);
    });
    document.querySelectorAll('[data-wis-mnav]').forEach(function (b) {
      var id = b.dataset.wisMnav;
      var isMore = id === 'more' && (curSection === 'inbounds' || curSection === 'settings');
      b.classList.toggle('on', id === curSection || isMore);
    });

    var titleEl = document.getElementById('wis-page-title');
    if (titleEl) titleEl.textContent = sec.label;

    var subbar = document.getElementById('wis-subbar');
    if (subbar) {
      if (!sec.tabs.length) {
        subbar.style.display = 'none';
        subbar.innerHTML = '';
      } else {
        subbar.style.display = 'flex';
        var rightHtml = '';
        if (curSection === 'outbound' && curTab === 'groups') {
          rightHtml = '<div class="wis-row">' +
            '<button class="wis-btn sm" id="wis-btn-exp">全部展开</button>' +
            '<button class="wis-btn sm" id="wis-btn-col">全部收起</button>' +
            '<button class="wis-btn sm" id="wis-btn-unlock-scan">🛡️ 扫描解锁矩阵</button>' +
            '<button class="wis-btn sm pri" id="wis-btn-eval">全组优先级测速</button>' +
            '<button class="wis-btn sm" id="wis-btn-autoreg">🌍 自动识别地区组</button>' +
            '<button class="wis-btn sm" id="wis-btn-addgrp">＋ 新建分组</button>' +
          '</div>';
        }
        subbar.innerHTML = '<nav class="wis-tabs" aria-label="' + esc(sec.label) + '">' +
          sec.tabs.map(function (t) {
            return '<button type="button" class="wis-tab ' + (t.id === curTab ? 'on' : '') + '" data-wis-tab="' + esc(t.id) + '">' + esc(t.label) + '</button>';
          }).join('') +
        '</nav>' + rightHtml;

        subbar.querySelectorAll('[data-wis-tab]').forEach(function (tb) {
          tb.onclick = function () { navigate(curSection, tb.dataset.wisTab); };
        });
        var bExp = document.getElementById('wis-btn-exp');
        if (bExp) bExp.onclick = function () { (window.__LDM_REGION_LIST__ || []).forEach(function (k) { inlineDrawer[k] = true; }); loadGroups(); };
        var bCol = document.getElementById('wis-btn-col');
        if (bCol) bCol.onclick = function () { inlineDrawer = {}; loadGroups(); };
        var bScan = document.getElementById('wis-btn-unlock-scan');
        if (bScan) bScan.onclick = async function () {
          bScan.disabled = true; bScan.textContent = '🛡️ 启动扫描…';
          try {
            await api('/nodes/unlock/scan', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}' });
            toast('已启动零打扰沙盒并发解锁扫描（不影响现网）');
            loadGroups();
          } catch (e) {
            toast(e.message || '启动扫描失败', true);
            bScan.disabled = false; bScan.textContent = '🛡️ 扫描解锁矩阵';
          }
        };
        var bEval = document.getElementById('wis-btn-eval');
        if (bEval) bEval.onclick = async function () {
          bEval.disabled = true; bEval.textContent = '测速评估中…';
          try {
            await api('/policy/eval', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ test: true }) });
            toast('已完成全组优先级竞速评估');
            loadGroups();
          } catch (e) { toast('评估失败: ' + e.message, true); }
          finally { bEval.disabled = false; bEval.textContent = '全组优先级测速'; }
        };
        var bAutoReg = document.getElementById('wis-btn-autoreg');
        if (bAutoReg) bAutoReg.onclick = async function () {
          bAutoReg.disabled = true; bAutoReg.textContent = '识别中…';
          try {
            var res = await api('/groups/auto-regions', { method: 'POST' });
            var added = (res && res.added) || [];
            toast(added.length ? ('已生成 ' + added.length + ' 个地区组: ' + added.join('、')) : ((res && res.message) || '无新增地区组'));
            loadGroups();
          } catch (e) { toast('生成失败: ' + e.message, true); }
          finally { bAutoReg.disabled = false; bAutoReg.textContent = '🌍 自动识别地区组'; }
        };
        var bAddGrp = document.getElementById('wis-btn-addgrp');
        if (bAddGrp) bAddGrp.onclick = openAddGroupModal;
      }
    }

    var darkBtn = document.getElementById('wis-dark-btn');
    if (darkBtn) {
      var isDark = document.documentElement.getAttribute('data-theme') === 'dark';
      darkBtn.innerHTML = isDark ? ICONS.sun : ICONS.moon;
      darkBtn.title = isDark ? '切至浅色' : '切至深空黑';
    }
    applyUpdateNavBadges(window.__MAM_UPDATES__);
  }

  function applyUpdateNavBadges(upd) {
    upd = upd || {};
    var mosUp = !!(upd.mosdns && upd.mosdns.has_update && upd.mosdns.latest);
    var mihUp = !!(upd.mihomo && upd.mihomo.has_update && upd.mihomo.latest);
    var sbUp = !!(upd.singbox && upd.singbox.has_update && upd.singbox.latest);
    var pnlUp = !!(upd.panel && upd.panel.has_update && upd.panel.latest);
    var coreCount = (mosUp ? 1 : 0) + (mihUp ? 1 : 0) + (sbUp ? 1 : 0);
    var totalCount = coreCount + (pnlUp ? 1 : 0);
    var tips = [];
    if (mosUp) tips.push('MosDNS ' + upd.mosdns.latest);
    if (mihUp) tips.push('Mihomo ' + upd.mihomo.latest);
    if (sbUp) tips.push('sing-box ' + upd.singbox.latest);
    if (pnlUp) tips.push('m@m Panel ' + upd.panel.latest);

    function setBadge(el, text, tip) {
      if (!el) return;
      var old = el.querySelector('.wis-nav-up-dot');
      if (!text) { if (old) old.remove(); return; }
      if (!old) {
        old = document.createElement('span');
        old.className = 'wis-up-badge wis-nav-up-dot';
        old.style.marginLeft = '6px';
        el.appendChild(old);
      }
      old.textContent = text;
      if (tip) old.title = '发现新版本：' + tip;
    }

    document.querySelectorAll('[data-wis-nav="settings"]').forEach(function (b) {
      setBadge(b, totalCount > 0 ? ('↑ ' + totalCount) : '', tips.join(' / '));
    });
    var subbar = document.getElementById('wis-subbar');
    if (subbar && curSection === 'settings') {
      var coreTips = [];
      if (mosUp) coreTips.push('MosDNS ' + upd.mosdns.latest);
      if (mihUp) coreTips.push('Mihomo ' + upd.mihomo.latest);
      if (sbUp) coreTips.push('sing-box ' + upd.singbox.latest);
      setBadge(subbar.querySelector('[data-wis-tab="proxy"]'), coreCount > 0 ? ('↑ ' + coreCount) : '', coreTips.join(' / '));
      setBadge(subbar.querySelector('[data-wis-tab="upgrade"]'), pnlUp ? ('↑ ' + upd.panel.latest) : '', pnlUp ? ('m@m Panel ' + upd.panel.latest) : '');
    }
  }

  function mountShell() {
    var pageContent = document.getElementById('page-content');
    if (!pageContent || document.getElementById('wis-stage')) return;
    document.body.classList.add('wis-mounted');

    // 0. Fullscreen Mesh / Custom Wallpaper Backdrop for Liquid Glass
    var wp = document.createElement('div');
    wp.className = 'wis-wallpaper';
    wp.id = 'wis-wallpaper';
    document.body.insertBefore(wp, document.body.firstChild);
    applyPrefs();

    var navHtml = NAV_ITEMS.map(function (n) {
      return '<button type="button" class="wis-nav-btn" data-wis-nav="' + n.id + '">' +
        '<span class="wis-nav-ico">' + n.icon + '</span>' +
        '<span class="wis-nav-label">' + esc(n.label) + '</span>' +
      '</button>';
    }).join('');

    // 1. Floating Left Sidebar (Collapsible Drawer on Mobile/Portrait)
    var backdrop = document.createElement('div');
    backdrop.className = 'wis-side-backdrop';
    backdrop.id = 'wis-side-backdrop';
    document.body.appendChild(backdrop);

    var aside = document.createElement('aside');
    aside.className = 'wis-side';
    aside.id = 'wis-side';
    aside.innerHTML =
      '<div class="wis-brand">' +
        '<div class="wis-logo" style="font-size:11px;letter-spacing:-0.4px">m@m</div>' +
        '<div class="wis-brand-text"><div class="wis-brand-name">' + esc(prefs.brandName) + '</div><div class="wis-brand-sub">MosDNS · 双核网关 <span class="wis-mono wis-panel-ver" id="wis-side-ver" title="当前面板版本（点击检查更新）" style="cursor:pointer;margin-left:4px;padding:1px 5px;border-radius:5px;background:rgba(99,102,241,.16);color:var(--w-acc);font-size:10px;font-weight:700"></span></div></div>' +
        '<button type="button" class="wis-side-close" id="wis-side-close" title="收起侧栏" aria-label="收起侧栏">✕</button>' +
      '</div>' +
      '<nav class="wis-nav" aria-label="主导航">' + navHtml + '</nav>' +
      '<div class="wis-side-foot-detail" id="wis-side-dnsmode" style="margin:8px 0 0;padding:10px;border-radius:12px;border:1px solid var(--w-line);background:var(--w-fill);box-sizing:border-box;display:flex;flex-direction:column;gap:8px">' +
        '<div>' +
          '<div style="display:flex;align-items:center;justify-content:space-between;margin-bottom:5px;font-size:11px">' +
            '<span class="wis-muted" style="font-weight:600">代理内核</span>' +
            '<span class="wis-mono wis-muted" id="wis-side-core-tag" style="font-size:10.5px">--</span>' +
          '</div>' +
          '<div style="display:grid;grid-template-columns:1fr 1fr 1fr;gap:4px">' +
            '<button type="button" class="wis-btn sm" id="wis-core-mihomo" data-side-core="mihomo" style="height:26px;padding:0 4px;font-size:11px;justify-content:center" title="切换至 Mihomo (Meta) 内核">Mihomo</button>' +
            '<button type="button" class="wis-btn sm" id="wis-core-singbox" data-side-core="singbox" style="height:26px;padding:0 4px;font-size:11px;justify-content:center" title="切换至 sing-box 官方稳定版内核">sing-box</button>' +
            '<button type="button" class="wis-btn sm" id="wis-core-ref1nd" data-side-core="ref1nd" style="height:26px;padding:0 4px;font-size:11px;justify-content:center" title="切换至 sing-box reF1nd 增强分支">reF1nd</button>' +
          '</div>' +
        '</div>' +
        '<div style="height:1px;background:rgba(255,255,255,.08)"></div>' +
        '<div>' +
          '<div style="display:flex;align-items:center;justify-content:space-between;margin-bottom:5px;font-size:11px">' +
            '<span class="wis-muted" style="font-weight:600">分流解析模式</span>' +
            '<span class="wis-mono wis-muted" id="wis-side-dnsmode-tag" style="font-size:10.5px">--</span>' +
          '</div>' +
          '<div style="display:grid;grid-template-columns:1fr 1fr;gap:4px">' +
            '<button type="button" class="wis-btn sm" id="wis-dm-realip" data-side-dm="realip" style="height:26px;padding:0 6px;font-size:11px;justify-content:center" title="Real-IP 智能分流（未知先查境外 0 泄漏，命中 CN IP 切国内 CDN）">Real-IP</button>' +
            '<button type="button" class="wis-btn sm" id="wis-dm-fakeip" data-side-dm="fakeip" style="height:26px;padding:0 6px;font-size:11px;justify-content:center" title="Fake-IP 极速模式（境外域名返 198.18.0.0/15，免二次 DNS 延迟）">Fake-IP</button>' +
          '</div>' +
        '</div>' +
      '</div>' +
      '<div class="wis-side-foot" id="wis-side-foot" title="点击查看网关运行摘要">' +
        '<div style="display:flex;align-items:center;justify-content:space-between;gap:6px;min-width:0">' +
          '<div style="display:flex;align-items:center;gap:7px;min-width:0"><span class="wis-dot" id="wis-side-dot" style="flex:none"></span><span class="wis-side-foot-t wis-side-foot-meta" id="wis-side-st" style="font-weight:700">检测中…</span></div>' +
          '<span class="wis-mono wis-muted wis-side-foot-detail" id="wis-side-up" style="font-size:11px;flex:none">--</span>' +
        '</div>' +
        '<div class="wis-side-foot-detail" style="display:flex;flex-direction:column;gap:6px">' +
          '<div style="height:1px;background:rgba(255,255,255,.08)"></div>' +
          '<div>' +
            '<div style="display:flex;justify-content:space-between;align-items:baseline;font-size:11px;margin-bottom:3px"><span class="wis-muted">CPU</span><b class="wis-mono" id="wis-side-cpu">--%</b></div>' +
            '<div id="wis-side-cpu-bar" style="height:5px;border-radius:999px;background:rgba(255,255,255,.12);overflow:hidden;display:flex;gap:1px"></div>' +
          '</div>' +
          '<div>' +
            '<div style="display:flex;justify-content:space-between;align-items:baseline;font-size:11px;margin-bottom:3px"><span class="wis-muted">内存</span><span><b class="wis-mono" id="wis-side-mem">-- MB</b> <span class="wis-muted wis-mono" id="wis-side-mem-pct" style="font-size:10.5px">--%</span></span></div>' +
            '<div id="wis-side-mem-bar" style="height:5px;border-radius:999px;background:rgba(255,255,255,.12);overflow:hidden;display:flex;gap:1px"></div>' +
          '</div>' +
          '<div id="wis-side-procs" style="display:flex;flex-direction:column;gap:2px;padding-top:4px;border-top:1px solid rgba(255,255,255,.06);font-size:10.5px"></div>' +
        '</div>' +
      '</div>';
    document.body.appendChild(aside);

    // 2. Stage Wrapper
    var stage = document.createElement('div');
    stage.className = 'wis-stage';
    stage.id = 'wis-stage';
    stage.innerHTML =
      '<div class="wis-inner" id="wis-inner">' +
        '<header class="wis-topbar">' +
          '<div class="wis-top-l">' +
            '<div class="wis-top-brand"><div class="wis-logo" style="width:28px;height:28px;font-size:10px;letter-spacing:-0.4px">m@m</div><span class="wis-brand-name" style="font-size:14.5px">' + esc(prefs.brandName) + '</span><span class="wis-mono wis-panel-ver" id="wis-top-ver" title="当前面板版本（点击检查更新）" style="cursor:pointer;margin-left:6px;padding:1px 6px;border-radius:6px;background:rgba(99,102,241,.15);color:var(--w-acc);font-size:10.5px;font-weight:700"></span></div>' +
            '<button type="button" class="wis-ico-btn wis-collapse-btn" id="wis-collapse-btn" title="折叠/展开侧栏">' + ICONS.sidebar + '</button>' +
            '<h1 class="wis-page-h" id="wis-page-title">概览</h1>' +
            '<button type="button" class="wis-search-btn wis-global-search-btn" id="wis-cmd-btn" title="全局搜索：页面 / 规则 / 节点 / 设备 / 查域名 (⌘K 或 /)">' +
              ICONS.search + '<span>全局搜索：规则 / 节点 / 设备 / 查域名…</span><kbd>⌘K</kbd>' +
            '</button>' +
            '<nav class="wis-top-nav" aria-label="顶部导航">' + navHtml + '</nav>' +
          '</div>' +
          '<div class="wis-top-r">' +
            '<button type="button" class="wis-health-pill wis-dns-pill" id="wis-dns-pill" title="DNS 核心状态与版本（点击进入 DNS 管理）">' +
              '<span class="wis-dot" id="wis-dns-dot"></span>' +
              '<span id="wis-dns-st">DNS</span>' +
              '<span class="wis-health-meta" id="wis-dns-meta">mosdns</span>' +
              '<span class="wis-up-badge" id="wis-dns-up" style="display:none"></span>' +
            '</button>' +
            '<button type="button" class="wis-health-pill" id="wis-health-pill" title="查看网关运行摘要与快捷重载">' +
              '<span class="wis-dot" id="wis-top-dot"></span>' +
              '<span id="wis-top-st">运行中</span>' +
              '<span class="wis-health-meta" id="wis-top-meta"></span>' +
              '<span class="wis-up-badge" id="wis-core-up" style="display:none"></span>' +
            '</button>' +
            '<button type="button" class="wis-health-pill" id="wis-panel-up" style="display:none;background:linear-gradient(135deg,rgba(16,185,129,.18),rgba(59,130,246,.18));border-color:rgba(16,185,129,.45)" title="发现 m@m Gateway GitHub 新版本，点击前往一键热升级">' +
              '<span class="wis-dot ok"></span>' +
              '<span id="wis-panel-up-txt" style="font-weight:700;color:var(--w-ok)">m@m 新版</span>' +
            '</button>' +
            '<button type="button" class="wis-priv-btn" id="wis-privacy-btn" title="一键截图强脱敏：以不可逆实心封条遮盖 IP、域名、订阅链接、密钥、MAC 与二维码"><span class="wis-priv-ico">👁</span><span class="wis-priv-txt">脱敏</span></button>' +
            '<button type="button" class="wis-ico-btn" id="wis-auth-btn" style="display:none;font-size:14px" title="面板安全锁设置">🔒</button>' +
            '<button type="button" class="wis-ico-btn" id="wis-dark-btn" title="切换深浅色">' + ICONS.moon + '</button>' +
            '<button type="button" class="wis-ico-btn" id="wis-appear-btn" title="外观与布局设置">' + ICONS.palette + '</button>' +
          '</div>' +
        '</header>' +
        '<div class="wis-subbar" id="wis-subbar" style="display:none"></div>' +
        '<div id="wis-custom-view"></div>' +
      '</div>';
    document.body.appendChild(stage);

    // Move MosDNS native #page-content inside .wis-inner so native views inherit layout seamlessly
    document.getElementById('wis-inner').appendChild(pageContent);

    // 3. Mobile Bottom TabBar (5 items: 概览 / 监控 / 出口 / DNS / 更多)
    var mbar = document.createElement('nav');
    mbar.className = 'wis-mbar';
    mbar.id = 'wis-mbar';
    mbar.setAttribute('aria-label', '移动端主导航');
    mbar.innerHTML =
      '<button type="button" class="wis-mbar-btn" data-wis-mnav="overview">' + ICONS.overview + '<span>概览</span></button>' +
      '<button type="button" class="wis-mbar-btn" data-wis-mnav="monitor">' + ICONS.monitor + '<span>监控</span></button>' +
      '<button type="button" class="wis-mbar-btn" data-wis-mnav="outbound">' + ICONS.outbound + '<span>出口</span></button>' +
      '<button type="button" class="wis-mbar-btn" data-wis-mnav="dns">' + ICONS.dns + '<span>DNS</span></button>' +
      '<button type="button" class="wis-mbar-btn" data-wis-mnav="more">' + ICONS.more + '<span>更多</span></button>';
    document.body.appendChild(mbar);

    // Bind chrome events
    document.querySelectorAll('[data-wis-nav]').forEach(function (b) {
      b.onclick = function () {
        if (drawerOpen) setDrawerOpen(false);
        navigate(b.dataset.wisNav);
      };
    });
    document.querySelectorAll('[data-wis-mnav]').forEach(function (b) {
      b.onclick = function () {
        if (drawerOpen) setDrawerOpen(false);
        if (b.dataset.wisMnav === 'more') openMobileMoreModal();
        else navigate(b.dataset.wisMnav);
      };
    });
    document.getElementById('wis-collapse-btn').onclick = function () {
      if (isMobileDrawerMode()) {
        setDrawerOpen(!drawerOpen);
        return;
      }
      var curCol = document.documentElement.getAttribute('data-wis-collapsed') === '1';
      prefs.collapsed = !curCol;
      prefs.collapsedManual = true;
      savePrefs();
      applyPrefs();
    };
    backdrop.onclick = function () { setDrawerOpen(false); };
    var sideCloseBtn = document.getElementById('wis-side-close');
    if (sideCloseBtn) sideCloseBtn.onclick = function () { setDrawerOpen(false); };

    // Lightweight touch swipe gesture for mobile drawer (left-edge swipe right to open, swipe left to close)
    var touchStartX = 0, touchStartY = 0, touchTrack = false;
    document.addEventListener('touchstart', function (e) {
      if (!isMobileDrawerMode() || !e.touches || e.touches.length !== 1) return;
      var t = e.touches[0];
      touchStartX = t.clientX;
      touchStartY = t.clientY;
      touchTrack = drawerOpen || touchStartX <= 24;
    }, { passive: true });
    document.addEventListener('touchend', function (e) {
      if (!touchTrack || !isMobileDrawerMode() || !e.changedTouches || !e.changedTouches.length) return;
      touchTrack = false;
      var t = e.changedTouches[0];
      var dx = t.clientX - touchStartX;
      var dy = Math.abs(t.clientY - touchStartY);
      if (dy > Math.abs(dx) * 0.75) return;
      if (!drawerOpen && touchStartX <= 24 && dx > 52) setDrawerOpen(true);
      else if (drawerOpen && dx < -48) setDrawerOpen(false);
    }, { passive: true });

    window.addEventListener('resize', syncResponsiveMode);
    window.addEventListener('orientationchange', function () { setTimeout(syncResponsiveMode, 80); });
    syncResponsiveMode();

    // Screenshot Privacy / Anti-AI Irreversible Redaction Mode (一键抗 AI 还原强脱敏)
    var PRIV_RE = /(\bmam_[0-9a-f]{32,}\b|\b(?:\d{1,3}\.){3}\d{1,3}(?:\/\d{1,2}|:\d+)?\b|(?:[0-9a-fA-F]{0,4}:){3,7}[0-9a-fA-F]{0,4}|\b(?:[0-9a-fA-F]{2}:){5}[0-9a-fA-F]{2}\b|(?:https?|vless|vmess|trojan|ss|socks5|hy2|hysteria2|tuic|wg):\/\/\S+|[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}|pbk\s+[A-Za-z0-9_-]{6,}|sid\s+[0-9a-fA-F]{4,}|(?:^|[\s"':=])[A-Za-z0-9+/_-]{42,44}={1,2}(?:$|[\s"',;])|[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}|(?:^|[\s"'(\[/@:,=])(?:\*\.)?(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+(?:com|net|org|xyz|cn|top|cc|me|io|de|jp|hk|tw|sg|uk|us|ru|tv|co|dev|app|site|online|cloud|vip|pro|info|biz|icu|ltd|fun|pub|ink|la|gg|to|ai|sh|im|pw|eu|fr|nl|au|ca|kr|in|br|ch|se|no|fi|pl|it|es|be|at|cz|dk|nz|za|mx|ar|cl|vn|th|id|my|ph|arpa)\b)/i;
    var PRIV_INPUT_HINT_RE = /(host|domain|ep|endpoint|url|addr|ip|mac|pass|pwd|secret|token|key|pbk|sid|sni|uuid|sub|proxy|target|gateway|cert|crt)/i;
    var privOn = false;
    try { privOn = localStorage.getItem('ldm.privacy') === '1'; } catch (e) {}
    var privScanTimer = null;
    function scanPrivacyNodes() {
      if (!privOn) return;
      var roots = [document.getElementById('wis-stage'), document.getElementById('wis-modal-bg')];
      roots.forEach(function (root) {
        if (!root) return;
        // 1. All text-like inputs & textareas (including inputs omitting type="text")
        root.querySelectorAll('input:not([type="checkbox"]):not([type="radio"]):not([type="button"]):not([type="submit"]):not([type="file"]):not([type="range"]):not([type="color"]), textarea').forEach(function (el) {
          if (el.closest('header.wis-topbar') || el.closest('.wis-subbar')) return;
          var v = (el.value || '').trim();
          var idOrPh = (el.id || '') + ' ' + (el.name || '') + ' ' + (el.placeholder || '');
          if ((v && (PRIV_RE.test(v) || el.type === 'password' || PRIV_INPUT_HINT_RE.test(idOrPh)))) {
            el.classList.add('ldm-auto-mask');
          } else {
            el.classList.remove('ldm-auto-mask');
          }
        });
        // 2. All QR code containers / canvases / data-URL images
        root.querySelectorAll('canvas, img[src^="data:image"], [id*="qr"], [class*="qr"]').forEach(function (el) {
          if (el.closest('header.wis-topbar') || el.closest('#ov-nebula-canvas') || el.id === 'ov-nebula-canvas') return;
          if (el.tagName === 'CANVAS' && el.width > 320) return; // keep traffic charts visible
          var box = (el.tagName === 'CANVAS' || el.tagName === 'IMG') ? (el.parentElement || el) : el;
          box.classList.add('ldm-qr-mask');
        });
        // 3. All text/code/table/badge elements containing domains, IPs, MACs, URLs, keys, tokens
        root.querySelectorAll('td, .wis-mono, pre, code, span, b, div, p, a').forEach(function (el) {
          if (el.closest('header.wis-topbar') || el.closest('.wis-subbar') || el.closest('#ik-traffic-bar')) return;
          if (el.classList.contains('ldm-qr-mask') || el.closest('.ldm-qr-mask')) return;
          var isCodeBlock = (el.tagName === 'PRE' || el.tagName === 'CODE');
          if (!isCodeBlock && el.children.length > 2) return;
          if (el.parentElement && el.parentElement.classList.contains('ldm-auto-mask')) return;
          var txt = (el.textContent || '').trim();
          if (!txt) return;
          if (!isCodeBlock && txt.length > 800) return;
          if (PRIV_RE.test(txt)) {
            el.classList.add('ldm-auto-mask');
          }
        });
      });
    }
    function schedulePrivacyScan() {
      if (!privOn) return;
      if (privScanTimer) clearTimeout(privScanTimer);
      privScanTimer = setTimeout(scanPrivacyNodes, 80);
    }
    function applyPrivacyMode(on, silent) {
      privOn = !!on;
      document.body.classList.toggle('ldm-privacy', privOn);
      try { localStorage.setItem('ldm.privacy', privOn ? '1' : '0'); } catch (e) {}
      var btn = document.getElementById('wis-privacy-btn');
      if (btn) {
        btn.classList.toggle('on', privOn);
        btn.innerHTML = privOn
          ? '<span class="wis-priv-ico">🙈</span><span class="wis-priv-txt">脱敏中</span>'
          : '<span class="wis-priv-ico">👁</span><span class="wis-priv-txt">脱敏</span>';
      }
      if (privOn) {
        scanPrivacyNodes();
      } else {
        document.querySelectorAll('.ldm-auto-mask').forEach(function (el) { el.classList.remove('ldm-auto-mask'); });
        document.querySelectorAll('.ldm-qr-mask').forEach(function (el) { el.classList.remove('ldm-qr-mask'); });
      }
      if (!silent) toast(privOn ? '已开启抗 AI 强脱敏（域名 / IP / 密钥 / 订阅 / 二维码已实心遮盖，零像素泄露）' : '已关闭截图脱敏模式');
    }
    var privBtn = document.getElementById('wis-privacy-btn');
    if (privBtn) privBtn.onclick = function () { applyPrivacyMode(!privOn); };
    if (window.MutationObserver) {
      var privObs = new MutationObserver(schedulePrivacyScan);
      privObs.observe(document.body, { childList: true, subtree: true });
    }
    applyPrivacyMode(privOn, true);
    document.getElementById('wis-dark-btn').onclick = function () {
      var isDark = document.documentElement.getAttribute('data-theme') === 'dark';
      if (prefs.material === 'telemetry') {
        prefs.telTone = isDark ? 'light' : 'dark';
      } else if (prefs.material === 'glass') {
        prefs.glassTone = isDark ? 'light' : 'dark';
        if (!prefs.customWp) prefs.wallpaper = isDark ? 'glacier' : 'aurora';
      } else {
        prefs.palette = isDark ? 'apple-blue' : 'apple-dark';
      }
      savePrefs();
      applyPrefs();
      renderChromeState();
    };
    document.getElementById('wis-appear-btn').onclick = openAppearanceModal;
    document.getElementById('wis-cmd-btn').onclick = openCommandPalette;
    document.getElementById('wis-dns-pill').onclick = function () { navigate('dns'); };
    document.getElementById('wis-health-pill').onclick = openHealthSummaryModal;
    var dnsUpEl = document.getElementById('wis-dns-up');
    if (dnsUpEl) dnsUpEl.onclick = function (e) { e.stopPropagation(); navigate('settings', 'proxy'); };
    var coreUpEl = document.getElementById('wis-core-up');
    if (coreUpEl) coreUpEl.onclick = function (e) { e.stopPropagation(); navigate('settings', 'proxy'); };
    document.getElementById('wis-side-foot').onclick = function () {
      if (drawerOpen) setDrawerOpen(false);
      openHealthSummaryModal();
    };
    document.querySelectorAll('[data-side-core]').forEach(function (btn) {
      btn.onclick = async function () {
        var want = btn.getAttribute('data-side-core'); // mihomo | singbox | ref1nd
        var curCore = window._sideActiveCore || 'mihomo';
        var curFlavor = window._sideSingFlavor || 'official';
        var curTriple = (curCore === 'sing-box') ? (curFlavor === 'ref1nd' ? 'ref1nd' : 'singbox') : 'mihomo';
        if (want === curTriple) return;
        var allBtns = document.querySelectorAll('[data-side-core]');
        var setDisabled = function (v) { allBtns.forEach(function (b) { b.disabled = v; }); };
        var apiTarget = want === 'singbox' ? 'sing-box' : want;
        var wantLabel = want === 'mihomo' ? 'Mihomo' : (want === 'ref1nd' ? 'sing-box reF1nd' : 'sing-box 官方版');
        var needFirstDownload = (want === 'ref1nd' && !window._sideRef1ndCached) || (want === 'singbox' && !window._sideOfficialCached);
        setDisabled(true);
        toast(needFirstDownload ? ('首次切换：正在下载缓存 ' + wantLabel + '，后续秒切…') : ('正在切换至 ' + wantLabel + '…'));
        try {
          var res = await api('/backend/switch', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ target: apiTarget }) });
          toast((res && res.msg) || ('已切换至 ' + wantLabel));
          if (typeof refreshHeader === 'function') refreshHeader();
          if (typeof loadCurrentSection === 'function') loadCurrentSection();
        } catch (e) {
          toast('切换 ' + wantLabel + ' 失败：' + e.message, true);
        } finally {
          setDisabled(false);
        }
      };
    });
    document.querySelectorAll('[data-side-dm]').forEach(function (btn) {
      btn.onclick = async function () {
        var targetMode = btn.getAttribute('data-side-dm');
        var curTag = (document.getElementById('wis-side-dnsmode-tag') || {}).textContent || '';
        if ((targetMode === 'realip' && curTag === 'Real-IP') || (targetMode === 'fakeip' && curTag === 'Fake-IP')) return;
        var realBtn = document.getElementById('wis-dm-realip');
        var fakeBtn = document.getElementById('wis-dm-fakeip');
        if (realBtn) realBtn.disabled = true;
        if (fakeBtn) fakeBtn.disabled = true;
        try {
          var cur = await api('/dns/config');
          var cfg = (cur && cur.config) || {};
          cfg.mode = targetMode;
          await api('/dns/config', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(cfg) });
          toast('已切换分流解析模式为 ' + (targetMode === 'fakeip' ? 'Fake-IP' : 'Real-IP') + ' 并同步生效');
          if (typeof refreshHeader === 'function') refreshHeader();
          if (window._activeSection === 'dns' && typeof loadCurrentSection === 'function') loadCurrentSection();
        } catch (e) {
          toast('切换解析模式失败：' + e.message, true);
        } finally {
          if (realBtn) realBtn.disabled = false;
          if (fakeBtn) fakeBtn.disabled = false;
        }
      };
    });

    // Global Ctrl+K / Cmd+K and '/' shortcut
    window.addEventListener('keydown', function (e) {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        openCommandPalette();
        return;
      }
      if (e.key === '/' && !e.metaKey && !e.ctrlKey && !e.altKey) {
        var tag = (document.activeElement && document.activeElement.tagName) || '';
        if (tag !== 'INPUT' && tag !== 'TEXTAREA' && tag !== 'SELECT' && !(document.activeElement && document.activeElement.isContentEditable)) {
          e.preventDefault();
          openCommandPalette();
          return;
        }
      }
      if (e.key === 'Escape') {
        if (drawerOpen) setDrawerOpen(false);
        else closeModal();
      }
    });

    // Restore route from initial hash
    var h = window.location.hash || '';
    if (h.indexOf('#/wis/') === 0) {
      var parts = h.slice(6).split('/');
      navigate(parts[0] || 'overview', parts[1] || '');
    } else if (h.indexOf('#/proxy/') === 0) {
      var mapOld = { groups: ['outbound', 'groups'], subs: ['outbound', 'nodes'], rules: ['rules', 'proxy'], conns: ['monitor', 'connections'], logs: ['monitor', 'service-logs'], guide: ['settings', 'guide'] };
      var oldTab = h.slice(8);
      var mapped = mapOld[oldTab] || ['outbound', 'groups'];
      navigate(mapped[0], mapped[1]);
    } else if (h === '#logs') navigate('monitor', 'dns-logs');
    else if (h === '#upstreams') navigate('dns', 'upstreams');
    else if (h === '#rules') navigate('rules', 'dns');
    else if (h === '#management') navigate('dns', 'cache');
    else navigate('overview', 'main');

    refreshHealthPill();
    if (pollTimer) clearInterval(pollTimer);
    pollTimer = setInterval(function () { if (!document.hidden) refreshHealthPill(); }, 8000);
    document.addEventListener('visibilitychange', function () {
      if (!document.hidden) refreshHealthPill();
    });
  }

  var healthInFlight = false;
  async function refreshHealthPill() {
    if (healthInFlight) return;
    healthInFlight = true;
    try {
      var d = await api('/overview');
      latestOverview = d;
      var bk = d.backend || {};
      var activeCore = bk.active || 'mihomo';
      var okP = (d.services && (d.services.proxy === 'active' || d.services.mihomo === 'active' || d.services.singbox === 'active'));
      var okD = d.services && d.services.mosdns === 'active';
      var ver = activeCore === 'sing-box' ? (bk.singbox_version || 'sing-box') : ((d.mihomo && d.mihomo.version && d.mihomo.version.version) || bk.mihomo_version || 'mihomo');
      var sys = d.system || {};
      var memUsed = sys.mem_used_mb || 0;
      var memTot = sys.mem_total_mb || 1;
      var memPct = Math.max(1, Math.min(100, Math.round((memUsed / memTot) * 100)));
      var cpuPct = typeof sys.cpu_pct === 'number' ? sys.cpu_pct : 0;
      var procs = Array.isArray(sys.procs) ? sys.procs : [];
      var fmtUp = function (sec) {
        sec = Number(sec || 0);
        if (sec >= 86400) return Math.floor(sec / 86400) + 'd ' + Math.floor((sec % 86400) / 3600) + 'h';
        if (sec >= 3600) return Math.floor(sec / 3600) + 'h ' + Math.floor((sec % 3600) / 60) + 'm';
        return Math.max(1, Math.floor(sec / 60)) + 'm';
      };

      var mem = memUsed + ' MB';
      var stText = (okP && okD) ? '运行中' : (!okP ? '代理未运行' : 'DNS 异常');
      var dotCls = (okP && okD) ? 'wis-dot' : 'wis-dot bad';

      var td = document.getElementById('wis-top-dot');
      var sd = document.getElementById('wis-side-dot');
      if (td) td.className = dotCls;
      if (sd) sd.className = dotCls;
      var ts = document.getElementById('wis-top-st');
      var ss = document.getElementById('wis-side-st');
      if (ts) ts.textContent = (okP && okD) ? '运行中 · 已同步' : stText;
      if (ss) ss.textContent = stText;
      var su = document.getElementById('wis-side-up');
      if (su) su.textContent = fmtUp(sys.uptime_sec);
      var sc = document.getElementById('wis-side-cpu');
      if (sc) sc.textContent = cpuPct.toFixed(1) + '%';
      var tm = document.getElementById('wis-top-meta');
      var sm = document.getElementById('wis-side-mem');
      var smp = document.getElementById('wis-side-mem-pct');
      var coreName = activeCore === 'sing-box' ? 'sing-box' : 'mihomo';
      if (tm) {
        tm.textContent = coreName + ' · ' + mem;
        tm.title = coreName + (ver ? (' ' + ver) : '') + ' · ' + mem;
      }
      if (sm) sm.textContent = mem;
      if (smp) smp.textContent = memPct + '%';

      // 顶栏 DNS 核心状态胶囊（精简展示，悬停可见具体版本号）
      var dnsDot = document.getElementById('wis-dns-dot');
      var dnsSt = document.getElementById('wis-dns-st');
      var dnsMeta = document.getElementById('wis-dns-meta');
      var ldnsInfo = d.mosdns || {};
      var ldnsMode = (ldnsInfo.mode === 'fakeip') ? 'fakeip' : 'realip';
      var dmTag = document.getElementById('wis-side-dnsmode-tag');
      var dmReal = document.getElementById('wis-dm-realip');
      var dmFake = document.getElementById('wis-dm-fakeip');
      if (dmTag) dmTag.textContent = ldnsMode === 'fakeip' ? 'Fake-IP' : 'Real-IP';
      if (dmReal) dmReal.classList.toggle('pri', ldnsMode === 'realip');
      if (dmFake) dmFake.classList.toggle('pri', ldnsMode === 'fakeip');

      var bk = d.backend || {};
      var singFlavor = (bk.singbox_flavor === 'ref1nd' || /ref1nd/i.test(String(bk.singbox_version || ''))) ? 'ref1nd' : 'official';
      window._sideActiveCore = activeCore;
      window._sideSingFlavor = singFlavor;
      window._sideSingReady = !!bk.singbox_installed;
      window._sideOfficialCached = !!bk.singbox_official_cached;
      window._sideRef1ndCached = !!bk.singbox_ref1nd_cached;
      var activeTriple = (activeCore === 'sing-box') ? (singFlavor === 'ref1nd' ? 'ref1nd' : 'singbox') : 'mihomo';
      var coreTag = document.getElementById('wis-side-core-tag');
      if (coreTag) coreTag.textContent = activeTriple === 'ref1nd' ? 'reF1nd' : (activeTriple === 'singbox' ? 'sing-box' : 'Mihomo');
      var cMi = document.getElementById('wis-core-mihomo');
      var cSb = document.getElementById('wis-core-singbox');
      var cRf = document.getElementById('wis-core-ref1nd');
      if (cMi) cMi.classList.toggle('pri', activeTriple === 'mihomo');
      if (cSb) cSb.classList.toggle('pri', activeTriple === 'singbox');
      if (cRf) cRf.classList.toggle('pri', activeTriple === 'ref1nd');
      var ldnsVer = ldnsInfo.version || '';
      var ldnsProc = procs.find(function (p) { return p.key === 'mosdns'; });
      var ldnsMemTxt = (ldnsProc && typeof ldnsProc.mem_mb === 'number' && ldnsProc.mem_mb > 0) ? (' · ' + Math.round(ldnsProc.mem_mb) + ' MB') : '';
      if (dnsDot) dnsDot.className = okD ? 'wis-dot' : 'wis-dot bad';
      if (dnsSt) dnsSt.textContent = okD ? 'DNS' : 'DNS 异常';
      if (dnsMeta) {
        dnsMeta.textContent = 'mosdns' + ldnsMemTxt;
        dnsMeta.title = 'mosdns' + (ldnsVer ? (' ' + ldnsVer) : '') + ldnsMemTxt;
      }

      // 顶栏全模块版本更新提示徽标（MosDNS / Mihomo / sing-box / m@m Panel，不漏备用内核）
      var upd = d.updates || {};
      window.__MAM_UPDATES__ = upd;
      var mosUp = upd.mosdns || {};
      var mihUp = upd.mihomo || {};
      var sbUp = upd.singbox || {};
      var dnsUpBadge = document.getElementById('wis-dns-up');
      if (dnsUpBadge) {
        if (mosUp.has_update && mosUp.latest) {
          dnsUpBadge.style.display = 'inline-flex';
          dnsUpBadge.textContent = '↑ ' + mosUp.latest;
          dnsUpBadge.title = '发现 MosDNS 新版本 ' + mosUp.latest + '（当前 ' + (mosUp.current || ldnsVer) + '），点击前往升级';
        } else {
          dnsUpBadge.style.display = 'none';
        }
      }
      var coreUpBadge = document.getElementById('wis-core-up');
      if (coreUpBadge) {
        var hasMih = !!(mihUp.has_update && mihUp.latest);
        var hasSb = !!(sbUp.has_update && sbUp.latest);
        if (hasMih && hasSb) {
          coreUpBadge.style.display = 'inline-flex';
          coreUpBadge.textContent = '↑ 2核可更';
          coreUpBadge.title = '发现双内核新版本：Mihomo ' + mihUp.latest + ' / sing-box ' + sbUp.latest + '，点击前往升级';
        } else if (activeCore === 'sing-box' && hasSb) {
          coreUpBadge.style.display = 'inline-flex';
          coreUpBadge.textContent = '↑ ' + sbUp.latest;
          coreUpBadge.title = '发现 sing-box 新版本 ' + sbUp.latest + '（当前 ' + (sbUp.current || ver) + '），点击前往升级';
        } else if (activeCore !== 'sing-box' && hasMih) {
          coreUpBadge.style.display = 'inline-flex';
          coreUpBadge.textContent = '↑ ' + mihUp.latest;
          coreUpBadge.title = '发现 Mihomo 新版本 ' + mihUp.latest + '（当前 ' + (mihUp.current || ver) + '），点击前往升级';
        } else if (hasSb) {
          coreUpBadge.style.display = 'inline-flex';
          coreUpBadge.textContent = 'sing-box ↑ ' + sbUp.latest;
          coreUpBadge.title = '备用内核 sing-box 发现新版本 ' + sbUp.latest + '（当前 ' + (sbUp.current || '') + '），点击前往升级';
        } else if (hasMih) {
          coreUpBadge.style.display = 'inline-flex';
          coreUpBadge.textContent = 'mihomo ↑ ' + mihUp.latest;
          coreUpBadge.title = '备用内核 Mihomo 发现新版本 ' + mihUp.latest + '（当前 ' + (mihUp.current || '') + '），点击前往升级';
        } else {
          coreUpBadge.style.display = 'none';
        }
      }

      var pVer = d.panel_version || (upd.panel && upd.panel.current) || '';
      if (pVer) {
        document.querySelectorAll('.wis-panel-ver').forEach(function (el) {
          el.textContent = pVer;
          el.style.display = 'inline-block';
          if (!el._bound) {
            el._bound = true;
            el.onclick = function (e) { e.stopPropagation(); navigate('settings', 'upgrade'); };
          }
        });
      }
      var panelUpBtn = document.getElementById('wis-panel-up');
      var panelUpTxt = document.getElementById('wis-panel-up-txt');
      var pUp = upd.panel || {};
      if (panelUpBtn && panelUpTxt) {
        if (pUp.has_update && pUp.latest) {
          panelUpBtn.style.display = 'inline-flex';
          panelUpTxt.textContent = 'm@m ↑ ' + pUp.latest;
          panelUpBtn.title = '发现 m@m Gateway 新版本 ' + pUp.latest + '（当前 ' + (pUp.current || '') + '），点击前往一键在线热升级';
          if (!panelUpBtn._bound) {
            panelUpBtn._bound = true;
            panelUpBtn.onclick = function () { navigate('settings', 'upgrade'); };
          }
        } else {
          panelUpBtn.style.display = 'none';
        }
      }
      applyUpdateNavBadges(upd);

      // 多色分段进度条（CPU & 内存）+ 每核心明细
      var cpuBar = document.getElementById('wis-side-cpu-bar');
      if (cpuBar) {
        var cSum = 0;
        var segs = procs.map(function (p) {
          var w = Math.max(p.cpu_pct > 0 ? 2 : 0, Math.min(100, p.cpu_pct));
          cSum += p.cpu_pct;
          return w > 0 ? ('<i style="display:block;height:100%;width:' + w.toFixed(1) + '%;background:' + p.color + '" title="' + esc(p.label + ' CPU ' + p.cpu_pct + '%') + '"></i>') : '';
        }).join('');
        var cOther = Math.max(0, cpuPct - cSum);
        if (cOther > 0.1 || (!segs && cpuPct > 0)) {
          segs += '<i style="display:block;height:100%;width:' + Math.max(2, Math.min(100, cOther || cpuPct)).toFixed(1) + '%;background:#94a3b8" title="系统其他"></i>';
        }
        cpuBar.innerHTML = segs;
      }
      var memBar = document.getElementById('wis-side-mem-bar');
      if (memBar) {
        var mSum = 0;
        var mSegs = procs.map(function (p) {
          mSum += (p.mem_mb || 0);
          var pct = Math.max(p.mem_mb > 0 ? 2.2 : 0, (p.mem_mb / memTot) * 100);
          return pct > 0 ? ('<i style="display:block;height:100%;width:' + pct.toFixed(1) + '%;background:' + p.color + '" title="' + esc(p.label + ' ' + p.mem_mb + ' MB') + '"></i>') : '';
        }).join('');
        var mOther = Math.max(0, memUsed - mSum);
        if (mOther > 1) {
          var oPct = Math.max(2, (mOther / memTot) * 100);
          mSegs += '<i style="display:block;height:100%;width:' + oPct.toFixed(1) + '%;background:#f59e0b" title="系统/缓存 ' + Math.round(mOther) + ' MB"></i>';
        }
        memBar.innerHTML = mSegs;
      }
      var procsEl = document.getElementById('wis-side-procs');
      if (procsEl && procs.length) {
        procsEl.innerHTML = procs.map(function (p) {
          return '<div style="display:flex;justify-content:space-between;align-items:center;gap:4px">' +
            '<span style="display:inline-flex;align-items:center;gap:5px;color:var(--w-muted,#94a3b8)"><i style="display:inline-block;width:6px;height:6px;border-radius:50%;background:' + p.color + '"></i>' + esc(p.label) + '</span>' +
            '<span class="wis-mono" style="color:var(--w-fg,#e2e8f0)">' + Number(p.cpu_pct || 0).toFixed(1) + '% · ' + Math.round(p.mem_mb || 0) + 'M</span>' +
          '</div>';
        }).join('');
      }
    } catch (e) {}
    finally { healthInFlight = false; }
  }

  /* ==========================================================================
   * 5. Modal System (Summary / Appearance / Command Palette / Mobile More)
   * ========================================================================== */
  function closeModal() {
    var old = document.getElementById('wis-modal-bg');
    if (old) old.remove();
  }
  function openModal(title, bodyHtml, footerHtml) {
    closeModal();
    var bg = document.createElement('div');
    bg.className = 'wis-modal-bg';
    bg.id = 'wis-modal-bg';
    bg.innerHTML =
      '<div class="wis-modal-panel" role="dialog" aria-modal="true">' +
        '<div class="wis-card-hd" style="margin-bottom:14px">' +
          '<div class="wis-card-t" style="font-size:16px">' + esc(title) + '</div>' +
          '<button type="button" class="wis-btn sm ghost" id="wis-modal-x">关闭</button>' +
        '</div>' +
        '<div id="wis-modal-body">' + bodyHtml + '</div>' +
        (footerHtml ? '<div class="wis-row" style="justify-content:flex-end;margin-top:16px;padding-top:12px;border-top:1px solid var(--w-line)">' + footerHtml + '</div>' : '') +
      '</div>';
    bg.addEventListener('click', function (e) { if (e.target === bg) closeModal(); });
    document.body.appendChild(bg);
    document.getElementById('wis-modal-x').onclick = closeModal;
    return bg;
  }

  function openHealthSummaryModal() {
    var d = latestOverview || {};
    var sys = d.system || {};
    var svc = d.services || {};
    var mh = d.mihomo || {};
    var bk = d.backend || {};
    var activeCore = bk.active || 'mihomo';
    var ver = activeCore === 'sing-box' ? (bk.singbox_version || '--') : ((mh.version && mh.version.version) || bk.mihomo_version || '--');
    var proxyActive = (svc.proxy === 'active' || svc.mihomo === 'active' || svc.singbox === 'active');
    var html =
      '<div style="display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:10px">' +
        '<div class="wis-tile"><div class="wis-muted">MosDNS 内核</div><div style="font-weight:700;margin-top:4px">' + (svc.mosdns === 'active' ? '<span class="wis-pill ok">运行中</span>' : '<span class="wis-pill bad">' + esc(svc.mosdns || '未知') + '</span>') + '</div></div>' +
        '<div class="wis-tile"><div class="wis-muted">当前代理内核 (' + esc(activeCore) + ')</div><div style="font-weight:700;margin-top:4px">' + esc(ver) + ' · ' + (proxyActive ? '<span class="wis-pill ok">运行中</span>' : '<span class="wis-pill bad">异常</span>') + '</div></div>' +
        '<div class="wis-tile"><div class="wis-muted">容器运行时长</div><div class="wis-mono" style="font-weight:700;margin-top:4px">' + fmtUptime(sys.uptime_sec) + '</div></div>' +
        '<div class="wis-tile"><div class="wis-muted">CPU 负载 / 核心</div><div class="wis-mono" style="font-weight:700;margin-top:4px">' + (Number(sys.load1 || 0).toFixed(2)) + ' · ' + (sys.cpus || '-') + ' 核</div></div>' +
        '<div class="wis-tile"><div class="wis-muted">系统内存</div><div class="wis-mono" style="font-weight:700;margin-top:4px">' + (sys.mem_used_mb || 0) + ' / ' + (sys.mem_total_mb || 0) + ' MB</div></div>' +
        '<div class="wis-tile"><div class="wis-muted">TUN / 网卡参数</div><div class="wis-mono" style="font-weight:700;margin-top:4px">MTU ' + esc(sys.utun_mtu || '--') + ' · GRO ' + esc(sys.eth0_gro || '--') + '</div></div>' +
        '<div class="wis-tile"><div class="wis-muted">FakeIP 网段</div><div class="wis-mono" style="font-weight:700;margin-top:4px">198.18.0.0/15</div></div>' +
        '<div class="wis-tile"><div class="wis-muted">活跃连接 / 累计流量</div><div class="wis-mono" style="font-weight:700;margin-top:4px">' + (mh.active_conns || 0) + ' 条 · ↓' + fmtBytes(mh.download_total) + '</div></div>' +
      '</div>';
    var foot =
      '<button type="button" class="wis-btn" id="m-act-ldns">重启 MosDNS</button>' +
      '<button type="button" class="wis-btn" id="m-act-mh">重启当前代理内核</button>' +
      '<button type="button" class="wis-btn pri" id="m-act-reload">热重载代理配置</button>';
    openModal('网关运行摘要', html, foot);
    document.getElementById('m-act-reload').onclick = async function () {
      try { var r = await api('/service/reload', { method: 'POST' }); toast(r.msg || '已热重载'); closeModal(); refreshHealthPill(); } catch (e) { toast(e.message, true); }
    };
    document.getElementById('m-act-mh').onclick = async function () {
      if (!confirm('确认重启当前代理内核？存量代理连接将短暂重连。')) return;
      try { var r = await api('/service/restart-mihomo', { method: 'POST' }); toast(r.msg || '已重启'); closeModal(); setTimeout(refreshHealthPill, 1500); } catch (e) { toast(e.message, true); }
    };
    document.getElementById('m-act-ldns').onclick = async function () {
      if (!confirm('确认重启 MosDNS 服务？')) return;
      try { var r = await api('/service/restart-mosdns', { method: 'POST' }); toast(r.msg || '已重启'); closeModal(); setTimeout(refreshHealthPill, 1500); } catch (e) { toast(e.message, true); }
    };
  }

  function renderAppearanceBody() {
    var isGlass = prefs.material === 'glass';
    var isTel = prefs.material === 'telemetry';
    return '<div style="display:flex;flex-direction:column;gap:14px">' +
      '<div><div class="wis-muted" style="margin-bottom:8px;font-weight:700">界面主题与材质</div><div class="wis-row">' +
        '<button type="button" class="wis-btn ' + (isTel ? 'pri' : '') + '" data-set-mat="telemetry">🛰️ 深空遥测台（精密仪器）</button>' +
        '<button type="button" class="wis-btn ' + (isGlass ? 'pri' : '') + '" data-set-mat="glass">Liquid Glass（液态毛玻璃）</button>' +
        '<button type="button" class="wis-btn ' + (!isGlass && !isTel ? 'pri' : '') + '" data-set-mat="solid">纯净实色（5 套主题）</button>' +
      '</div></div>' +
      (isTel ? (
        '<div class="wis-tile" style="display:flex;flex-direction:column;gap:10px">' +
          '<div style="display:flex;align-items:center;justify-content:space-between;gap:8px"><b>🛰️ 深空精密遥测台 · Obsidian Telemetry</b><span class="wis-pill acc wis-mono">' + (prefs.telTone === 'light' ? '白昼仪器模式' : '深空夜航模式') + '</span></div>' +
          '<div class="wis-muted" style="font-size:12px">微明度阶梯面块（用块不用框）· 电光蓝主强调 · 顶部 2px 语义光带 · 等宽对齐数字 · 概览/连接表/规则/雷达全套精密适配</div>' +
          '<div class="wis-row">' +
            '<button type="button" class="wis-btn sm ' + (prefs.telTone !== 'light' ? 'pri' : '') + '" data-set-teltone="dark">🌙 深空夜航 (暗)</button>' +
            '<button type="button" class="wis-btn sm ' + (prefs.telTone === 'light' ? 'pri' : '') + '" data-set-teltone="light">☀️ 白昼仪器 (亮)</button>' +
            '<button type="button" class="wis-btn sm ' + (prefs.telGrid !== false ? 'pri' : '') + '" id="wis-tel-grid">' + (prefs.telGrid !== false ? '精密点阵底纹：已开' : '精密点阵底纹：已关') + '</button>' +
            '<button type="button" class="wis-btn sm ' + (prefs.telCompact ? 'pri' : '') + '" id="wis-tel-compact">' + (prefs.telCompact ? '超高密度行距：已开' : '超高密度行距：标准') + '</button>' +
          '</div>' +
        '</div>'
      ) : isGlass ? (
        '<div><div class="wis-muted" style="margin-bottom:8px;font-weight:700">内置 Mesh 光晕壁纸</div>' +
          '<div class="wis-wp-grid">' + WALLPAPERS.map(function (w) {
            return '<button type="button" class="wis-wp-btn ' + w.id + ' ' + (!prefs.customWp && prefs.wallpaper === w.id ? 'on' : '') + '" data-set-wp="' + w.id + '" data-wp-tone="' + w.tone + '">' + esc(w.name) + '</button>';
          }).join('') + '</div>' +
          '<div class="wis-row" style="margin-top:8px">' +
            '<button type="button" class="wis-btn sm ' + (prefs.glassTone === 'dark' ? 'pri' : '') + '" data-set-gt="dark">深色玻璃</button>' +
            '<button type="button" class="wis-btn sm ' + (prefs.glassTone === 'light' ? 'pri' : '') + '" data-set-gt="light">浅色玻璃</button>' +
            '<button type="button" class="wis-btn sm ' + (prefs.perfLite ? 'pri' : '') + '" id="wis-perf-lite">' + (prefs.perfLite ? '省电降级：已开' : '低配省电降级') + '</button>' +
            '<label class="wis-btn sm" style="cursor:pointer">上传本地壁纸<input type="file" id="wis-wp-file" accept="image/*" hidden /></label>' +
            (prefs.customWp ? '<button type="button" class="wis-btn sm danger" id="wis-wp-clear">清除自选壁纸</button>' : '') +
          '</div>' +
          '<div style="display:grid;grid-template-columns:1fr 1fr;gap:10px;margin-top:10px">' +
            '<div class="wis-tile"><div class="wis-row" style="justify-content:space-between;font-size:12px"><span>模糊度</span><b class="wis-mono" id="wis-blur-v">' + (prefs.blur || 18) + 'px</b></div><input type="range" id="wis-blur-r" min="6" max="30" step="2" value="' + (prefs.blur || 18) + '" style="width:100%;margin-top:4px" /></div>' +
            '<div class="wis-tile"><div class="wis-row" style="justify-content:space-between;font-size:12px"><span>遮盖度</span><b class="wis-mono" id="wis-alpha-v">' + (prefs.alpha || 34) + '%</b></div><input type="range" id="wis-alpha-r" min="16" max="72" step="2" value="' + (prefs.alpha || 34) + '" style="width:100%;margin-top:4px" /></div>' +
          '</div>' +
        '</div>'
      ) : (
        '<div><div class="wis-muted" style="margin-bottom:8px;font-weight:700">精选实色主题（5 套）</div><div class="wis-pal-grid">' +
          PALETTES.map(function (p) {
            return '<button type="button" class="wis-pal-card ' + (prefs.palette === p.id ? 'on' : '') + '" data-set-pal="' + p.id + '">' +
              '<span class="wis-pal-swatch" style="background:' + p.bg + '"><i style="background:' + p.accent + '"></i></span>' +
              '<div><div style="font-weight:700;font-size:13px">' + esc(p.name) + '</div><div class="wis-muted" style="font-size:11px">' + esc(p.desc) + '</div></div>' +
            '</button>';
          }).join('') +
        '</div></div>'
      )) +
      '<div><div class="wis-muted" style="margin-bottom:8px;font-weight:700">导航布局</div><div class="wis-row">' +
        '<button type="button" class="wis-btn ' + (prefs.layout === 'left' ? 'pri' : '') + '" data-set-lay="left">左侧悬浮栏</button>' +
        '<button type="button" class="wis-btn ' + (prefs.layout === 'top' ? 'pri' : '') + '" data-set-lay="top">顶部水平栏</button>' +
      '</div></div>' +
      '<div><div class="wis-muted" style="margin-bottom:8px;font-weight:700">内容区宽度</div><div class="wis-row">' +
        '<button type="button" class="wis-btn ' + (prefs.width === 'standard' ? 'pri' : '') + '" data-set-wid="standard">标准 (1240px)</button>' +
        '<button type="button" class="wis-btn ' + (prefs.width === 'wide' ? 'pri' : '') + '" data-set-wid="wide">宽屏 (1520px)</button>' +
        '<button type="button" class="wis-btn ' + (prefs.width === 'full' ? 'pri' : '') + '" data-set-wid="full">全宽 (100%)</button>' +
      '</div></div>' +
      '<div><div class="wis-muted" style="margin-bottom:8px;font-weight:700">品牌名称（仅本机浏览器）</div><div class="wis-row">' +
        '<input class="wis-inp" id="wis-brand-inp" value="' + esc(prefs.brandName) + '" placeholder="m@m Gateway" />' +
        '<button type="button" class="wis-btn pri" id="wis-brand-save">保存</button>' +
      '</div></div>' +
    '</div>';
  }

  function bindAppearanceEvents(container, rerenderFn) {
    container.querySelectorAll('[data-set-pal]').forEach(function (b) {
      b.onclick = function () { prefs.palette = b.dataset.setPal; savePrefs(); applyPrefs(); renderChromeState(); rerenderFn(); };
    });
    container.querySelectorAll('[data-set-mat]').forEach(function (b) {
      b.onclick = function () { prefs.material = b.dataset.setMat; savePrefs(); applyPrefs(); renderChromeState(); rerenderFn(); };
    });
    container.querySelectorAll('[data-set-wp]').forEach(function (b) {
      b.onclick = function () { prefs.customWp = ''; prefs.wallpaper = b.dataset.setWp; prefs.glassTone = b.dataset.wpTone || 'dark'; savePrefs(); applyPrefs(); renderChromeState(); rerenderFn(); };
    });
    container.querySelectorAll('[data-set-gt]').forEach(function (b) {
      b.onclick = function () { prefs.glassTone = b.dataset.setGt; savePrefs(); applyPrefs(); renderChromeState(); rerenderFn(); };
    });
    var br = container.querySelector('#wis-blur-r');
    if (br) br.oninput = function () { prefs.blur = Number(br.value); document.getElementById('wis-blur-v').textContent = prefs.blur + 'px'; savePrefs(); applyPrefs(); };
    var ar = container.querySelector('#wis-alpha-r');
    if (ar) ar.oninput = function () { prefs.alpha = Number(ar.value); document.getElementById('wis-alpha-v').textContent = prefs.alpha + '%'; savePrefs(); applyPrefs(); };
    var wf = container.querySelector('#wis-wp-file');
    if (wf) wf.onchange = function () {
      var f = wf.files && wf.files[0]; if (!f) return;
      var rd = new FileReader();
      rd.onload = function () { prefs.customWp = String(rd.result || ''); savePrefs(); applyPrefs(); rerenderFn(); toast('已应用本地壁纸'); };
      rd.readAsDataURL(f);
    };
    var wc = container.querySelector('#wis-wp-clear');
    if (wc) wc.onclick = function () { prefs.customWp = ''; savePrefs(); applyPrefs(); rerenderFn(); };
    var pl = container.querySelector('#wis-perf-lite');
    if (pl) pl.onclick = function () { prefs.perfLite = !prefs.perfLite; savePrefs(); applyPrefs(); rerenderFn(); };
    container.querySelectorAll('[data-set-teltone]').forEach(function (b) {
      b.onclick = function () { prefs.telTone = b.dataset.setTeltone; savePrefs(); applyPrefs(); renderChromeState(); rerenderFn(); };
    });
    var tg = container.querySelector('#wis-tel-grid');
    if (tg) tg.onclick = function () { prefs.telGrid = (prefs.telGrid === false); savePrefs(); applyPrefs(); rerenderFn(); };
    var tc = container.querySelector('#wis-tel-compact');
    if (tc) tc.onclick = function () { prefs.telCompact = !prefs.telCompact; savePrefs(); applyPrefs(); rerenderFn(); };
    container.querySelectorAll('[data-set-lay]').forEach(function (b) {
      b.onclick = function () { prefs.layout = b.dataset.setLay; savePrefs(); applyPrefs(); rerenderFn(); };
    });
    container.querySelectorAll('[data-set-wid]').forEach(function (b) {
      b.onclick = function () { prefs.width = b.dataset.setWid; savePrefs(); applyPrefs(); rerenderFn(); };
    });
    var bs = container.querySelector('#wis-brand-save');
    if (bs) bs.onclick = function () {
      var v = (container.querySelector('#wis-brand-inp').value || '').trim() || 'm@m Gateway';
      prefs.brandName = v; savePrefs(); applyPrefs(); toast('品牌名称已更新');
    };
  }

  function openAppearanceModal() {
    openModal('外观与布局', renderAppearanceBody(), '<button type="button" class="wis-btn pri" id="wis-ap-done">完成</button>');
    var body = document.getElementById('wis-modal-body');
    bindAppearanceEvents(body, function () {
      body.innerHTML = renderAppearanceBody();
      bindAppearanceEvents(body, arguments.callee);
    });
    document.getElementById('wis-ap-done').onclick = closeModal;
  }

  function openMobileMoreModal() {
    var isDark = document.documentElement.getAttribute('data-theme') === 'dark';
    var html =
      '<div style="display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:10px;margin-bottom:14px">' +
        '<button type="button" class="wis-tile" style="text-align:left;cursor:pointer" data-mm-go="inbounds/proxy"><div style="font-weight:700">入站与回家</div><div class="wis-muted">代理入站、WireGuard 与外网反代</div></button>' +
        '<button type="button" class="wis-tile" style="text-align:left;cursor:pointer" data-mm-go="outbound/rules"><div style="font-weight:700">分流规则与雷达</div><div class="wis-muted">规则策略表与分流解锁雷达</div></button>' +
        '<button type="button" class="wis-tile" style="text-align:left;cursor:pointer" data-mm-go="settings/proxy"><div style="font-weight:700">系统与内核</div><div class="wis-muted">MosDNS / Mihomo / sing-box 升级</div></button>' +
        '<button type="button" class="wis-tile" style="text-align:left;cursor:pointer" data-mm-go="dns/logs"><div style="font-weight:700">DNS 日志与拨测</div><div class="wis-muted">MosDNS 实时抓包与拨测</div></button>' +
      '</div>' +
      '<div class="wis-row">' +
        '<button type="button" class="wis-btn" id="mm-dark">' + (isDark ? '切至浅色' : '切至深色') + '</button>' +
        '<button type="button" class="wis-btn" id="mm-appear">外观与布局</button>' +
        '<button type="button" class="wis-btn pri" id="mm-cmd">快捷跳转 / 查域名</button>' +
      '</div>';
    openModal('更多功能与工具', html);
    document.querySelectorAll('[data-mm-go]').forEach(function (b) {
      b.onclick = function () { var p = b.dataset.mmGo.split('/'); closeModal(); navigate(p[0], p[1]); };
    });
    document.getElementById('mm-dark').onclick = function () { document.getElementById('wis-dark-btn').click(); closeModal(); };
    document.getElementById('mm-appear').onclick = function () { closeModal(); openAppearanceModal(); };
    document.getElementById('mm-cmd').onclick = function () { closeModal(); openCommandPalette(); };
  }

  var globalSearchCache = { at: 0, rules: [], proxies: [], devices: [] };
  async function loadGlobalSearchData(force) {
    if (!force && globalSearchCache.at && (Date.now() - globalSearchCache.at) < 30000) {
      return globalSearchCache;
    }
    var rules = [];
    var proxies = [];
    var devices = [];
    try {
      var res = await Promise.all([
        api('/rules/managed').catch(function () { return null; }),
        api('/proxies').catch(function () { return null; }),
        ensureROSDevMap(false).catch(function () { return {}; })
      ]);
      if (res[0] && Array.isArray(res[0].items)) {
        rules = res[0].items;
      }
      if (res[1] && res[1].proxies) {
        var pm = res[1].proxies;
        Object.keys(pm).forEach(function (k) {
          if (k === 'GLOBAL' || k === 'DIRECT' || k === 'REJECT' || k === 'COMPATIBLE' || k === 'PASS') return;
          var p = pm[k] || {};
          var hist = Array.isArray(p.history) ? p.history : [];
          var lastDelay = hist.length ? Number(hist[hist.length - 1].delay || 0) : 0;
          var isGroup = Array.isArray(p.all) && p.all.length > 0;
          proxies.push({
            name: p.name || k,
            type: p.type || '',
            now: p.now || '',
            delay: lastDelay,
            isGroup: isGroup
          });
        });
      }
      var dm = res[2] || {};
      Object.keys(dm).forEach(function (ip) {
        var d = dm[ip] || {};
        devices.push({ ip: ip, name: d.name || ip, mac: d.mac || '' });
      });
    } catch (e) {}
    globalSearchCache = { at: Date.now(), rules: rules, proxies: proxies, devices: devices };
    return globalSearchCache;
  }

  function openCommandPalette() {
    var cmds = [
      { group: '页面', label: '概览总控台', sub: 'KPI · 流量全景 · DNS 排行与上游', kw: 'overview 概览 首页 星云', run: function () { navigate('overview', 'main'); } },
      { group: '页面', label: '实时连接', sub: '监控 · 活跃连接、速率与连接详情', kw: 'connections 实时连接 监控 流量', run: function () { navigate('monitor', 'connections'); } },
      { group: '页面', label: '内网客户端', sub: '监控 · 局域网设备名、累计代理流量与 DNS 查询统计', kw: 'clients devices 内网 客户端 设备 dns', run: function () { navigate('monitor', 'clients'); } },
      { group: '页面', label: '设备分组管控', sub: '监控 · 按 MAC 分组策略与儿童定时断网', kw: 'device groups 分组 儿童 mac', run: function () { navigate('monitor', 'device-groups'); } },
      { group: '页面', label: '长期流量趋势', sub: '监控 · 7天/30天/90天/全年流量与 DNS 聚合趋势', kw: 'analytics history 长期 趋势 历史', run: function () { navigate('monitor', 'analytics'); } },
      { group: '页面', label: '服务运行日志', sub: '监控 · Mihomo / sing-box / MosDNS / m@m Panel 日志', kw: 'service logs journalctl 服务日志', run: function () { navigate('monitor', 'service-logs'); } },
      { group: '页面', label: '出口节点组', sub: '出口 · 地区与业务组、P1/P2/P3 竞速测速', kw: 'groups 节点组 策略组 出口 测速', run: function () { navigate('outbound', 'groups'); } },
      { group: '页面', label: '分流规则与 Dry-Run', sub: '出口 · 域名路由探测、MRS 规则集与自定义分流', kw: 'rules dryrun 分流 规则 探测', run: function () { navigate('outbound', 'rules'); } },
      { group: '页面', label: '节点与订阅管理', sub: '出口 · 订阅刷新、挂载与全量节点延迟', kw: 'nodes providers 节点 订阅', run: function () { navigate('outbound', 'nodes'); } },
      { group: '页面', label: '分流雷达（检测台）', sub: '出口 · 多出口识别、IP 纯净度、单节点沙盒与 AI/流媒体解锁', kw: 'radar unlock 雷达 检测 解锁 流媒体 沙盒', run: function () { navigate('outbound', 'radar'); } },
      { group: '页面', label: 'ECMP 多路快路竞速', sub: '出口 · 探测快慢路、一键生成并发 ECMP 加速节点', kw: 'ecmp fast path 选路 探测 快路 9929', run: function () { navigate('outbound', 'ecmp'); } },
      { group: '页面', label: '加密代理入站', sub: '入站 · VLESS+REALITY / Trojan / SS 回家与扫码导出', kw: 'inbounds home proxy 回家 入站 ss trojan vless ws reality', run: function () { navigate('inbounds', 'proxy'); } },
      { group: '页面', label: 'WireGuard 回家通道', sub: '入站 · 内核态 L3 VPN，官方 App 扫码直连家里与分流', kw: 'wireguard wg vpn 回家 入站 扫码', run: function () { navigate('inbounds', 'wg'); } },
      { group: '页面', label: '外网入口与反向代理', sub: '入站 · DDNS 动态域名、TLS 证书、SNI 反代与跟随 MAC 端口映射', kw: 'external ddns acme reverse proxy port forward 外网 反代 证书 映射', run: function () { navigate('inbounds', 'external'); } },
      { group: '页面', label: 'DNS 上游与状态', sub: 'DNS · 国内外上游配置、Fake-IP/Real-IP 模式与 ECS', kw: 'dns upstream 上游 doh dot', run: function () { navigate('dns', 'upstreams'); } },
      { group: '页面', label: 'DNS 上游健康看板', sub: 'DNS · 上游延迟拨测与海外 DoH 独立代理出口', kw: 'dns health 健康 看板', run: function () { navigate('dns', 'upstreams-health'); } },
      { group: '页面', label: 'DNS 规则与名单', sub: 'DNS · MosDNS 直连/代理/拦截名单、自学习库与规则源', kw: 'dns rules adguard 名单 拦截 自学习', run: function () { navigate('dns', 'rules'); } },
      { group: '页面', label: 'DNS 缓存与功能开关', sub: 'DNS · 缓存命中率、清理与 HTTPS/SVCB/IPv6 开关', kw: 'dns cache 缓存 开关', run: function () { navigate('dns', 'cache'); } },
      { group: '页面', label: 'Hosts 与 Cloudflare 优选', sub: 'DNS · CF 官方网段优选与多候选 IP 测速排序', kw: 'dns hosts cfopt cloudflare 优选', run: function () { navigate('dns', 'cfopt'); } },
      { group: '页面', label: 'DNS 日志与拨测', sub: 'DNS · MosDNS 实时抓包日志、白话解读与解析拨测', kw: 'dns logs 日志 查询 抓包 拨测', run: function () { navigate('dns', 'logs'); } },
      { group: '页面', label: '代理与 DNS 内核管理', sub: '设置 · MosDNS / Mihomo / sing-box 内核切换与一键升级', kw: 'kernel mosdns mihomo singbox 内核 升级 回滚', run: function () { navigate('settings', 'proxy'); } },
      { group: '页面', label: '主路由自动对接', sub: '设置 · RouterOS / OpenWrt / 爱快自动配置与租约同步', kw: 'router adapter ros openwrt ikuai 自动 对接', run: function () { navigate('settings', 'router-adapter'); } },
      { group: '页面', label: '网络环境体检与针对性优化', sub: '设置 · 自动识别 LXC/VM/网卡、BBR/缓冲/GRO 一键调优', kw: 'network netopt bbr gro sysctl 网络 优化 quic', run: function () { navigate('settings', 'network'); } },
      { group: '页面', label: '配置快照与回滚', sub: '设置 · 全量配置打包备份与一键秒级还原', kw: 'snapshots backup 快照 备份 回滚', run: function () { navigate('settings', 'snapshots'); } },
      { group: '页面', label: 'm@m Panel 面板安全更新', sub: '设置 · 上传二进制/发布包或直链更新，探活失败自动回退', kw: 'upgrade rollback panel 更新 回滚 升级 面板', run: function () { navigate('settings', 'upgrade'); } },
      { group: '页面', label: '面板外观与布局定制', sub: '设置 · 4 套实色 / 毛玻璃 / 左侧或顶部栏', kw: 'appearance theme 主题 外观 布局 玻璃', run: function () { navigate('settings', 'panel'); } },
      { group: '页面', label: 'MCP AI 协议接入', sub: '设置 · 标准 /mcp 端点与客户端接入指引', kw: 'mcp ai 协议 接入', run: function () { navigate('settings', 'mcp'); } },
      { group: '页面', label: '主路由接入指南', sub: '设置 · RouterOS / OpenWrt / 爱快一键命令', kw: 'guide ros openwrt ikuai 接入 指南', run: function () { navigate('settings', 'guide'); } },
      { group: '动作', label: '打开首次启用接入引导向导', sub: '4 步完成主路由对接、回家端口同步、核心模式与安全密码初始化', kw: 'onboarding wizard guide 引导 向导 首次 接入 初始化', tag: '向导', run: function () { openOnboardingWizard(true); } },
      { group: '动作', label: '打开网关运行摘要与快捷重载', sub: '查看核心状态、一键重载代理与清理缓存', kw: 'health summary reload 重载 摘要 健康', tag: '操作', run: function () { openHealthSummaryModal(); } },
      { group: '动作', label: '切换一键截图脱敏', sub: '模糊公网 IP、域名、订阅链接、密钥与二维码', kw: 'privacy mask 脱敏 隐藏 截图', tag: '操作', run: function () { var b = document.getElementById('wis-privacy-btn'); if (b) b.click(); } },
      { group: '动作', label: '切换深色 / 浅色主题', sub: '即时切换全局明暗护眼模式', kw: 'dark light theme 深色 浅色 夜间', tag: '操作', run: function () { var b = document.getElementById('wis-dark-btn'); if (b) b.click(); } }
    ];
    openModal('全局搜索 (⌘K / /)',
      '<input class="wis-inp" id="wis-cmd-inp" style="width:100%;box-sizing:border-box;padding:10px 12px;font-size:13.5px" placeholder="搜页面、分流规则、代理节点、内网设备，或输入域名实时查出口…" />' +
      '<div id="wis-cmd-stat" class="wis-muted" style="margin-top:6px;font-size:11.5px;display:flex;justify-content:space-between;align-items:center"><span>正在同步规则、节点与设备索引…</span><span>↑↓ 选择 · Enter 直达 · Esc 关闭</span></div>' +
      '<div id="wis-cmd-probe" style="display:none;margin-top:8px"></div>' +
      '<div id="wis-cmd-list" style="margin-top:8px;display:flex;flex-direction:column;gap:4px;max-height:400px;overflow:auto"></div>'
    );
    var inp = document.getElementById('wis-cmd-inp');
    var statEl = document.getElementById('wis-cmd-stat');
    var probeEl = document.getElementById('wis-cmd-probe');
    var listEl = document.getElementById('wis-cmd-list');
    var curItems = [];
    var selIdx = 0;
    var dynData = globalSearchCache;
    var probeTimer = 0;
    var probeSeq = 0;

    function normalizeDomainInput(raw) {
      var s = String(raw || '').trim().toLowerCase();
      s = s.replace(/^https?:\/\//, '').replace(/[/?#].*$/, '').replace(/:\d+$/, '').replace(/\.$/, '');
      return /^[a-z0-9](?:[a-z0-9-]*[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]*[a-z0-9])?)+$/.test(s) ? s : '';
    }

    function triggerInlineDomainProbe(host) {
      if (probeTimer) clearTimeout(probeTimer);
      if (!probeEl) return;
      if (!host) {
        probeEl.style.display = 'none';
        probeEl.innerHTML = '';
        return;
      }
      probeEl.style.display = 'block';
      probeEl.innerHTML = '<div class="wis-tile" style="padding:10px 12px;font-size:12.5px"><span class="wis-muted">🔍 正在实时探测 <b>' + esc(host) + '</b> 的 DNS 与代理出口…</span></div>';
      var seq = ++probeSeq;
      probeTimer = setTimeout(async function () {
        try {
          var r = await api('/rules/dryrun?host=' + encodeURIComponent(host));
          if (seq !== probeSeq || !document.getElementById('wis-cmd-probe')) return;
          var dl = r.dns_layer || {};
          var dnsBadge = dl.is_fakeip
            ? '<span class="wis-pill acc">Fake-IP ' + esc((dl.ips && dl.ips[0]) || '') + '</span>'
            : '<span class="wis-pill ok">直连 DNS ' + esc((dl.ips && dl.ips[0]) || '') + '</span>';
          var chainTxt = '';
          if (Array.isArray(r.chain) && r.chain.length) {
            chainTxt = r.chain.join(' → ');
          } else if (r.proxy) {
            chainTxt = r.proxy + (r.selected_node && r.selected_node !== r.proxy ? (' → ' + r.selected_node) : '');
          } else {
            chainTxt = '未识别到具体出口';
          }
          var isDirect = r.proxy === 'DIRECT';
          var isReject = r.proxy === 'REJECT';
          var outCls = isDirect ? 'ok' : (isReject ? 'bad' : 'acc');
          var ruleTxt = (r.ruleType ? (r.ruleType + (r.rule && r.rule !== r.ruleType ? (': ' + r.rule) : '')) : (r.rule || '-'));
          probeEl.innerHTML =
            '<div class="wis-tile" style="padding:10px 12px;display:flex;flex-direction:column;gap:6px;border-color:var(--w-accent)">' +
              '<div style="display:flex;align-items:center;justify-content:space-between;gap:8px;flex-wrap:wrap">' +
                '<div style="font-weight:700;font-size:13px">🌐 ' + esc(host) + '</div>' +
                '<div style="display:flex;gap:6px;align-items:center;flex-wrap:wrap">' + dnsBadge + '<span class="wis-pill ' + outCls + '">' + esc(chainTxt) + '</span></div>' +
              '</div>' +
              '<div class="wis-muted" style="font-size:11.5px;display:flex;justify-content:space-between;gap:8px;flex-wrap:wrap">' +
                '<span>命中规则：' + esc(ruleTxt) + '</span>' +
                '<button type="button" class="wis-btn sm" id="wis-cmd-probe-detail" style="padding:2px 8px;font-size:11px">详细 Dry-Run →</button>' +
              '</div>' +
            '</div>';
          var dbtn = document.getElementById('wis-cmd-probe-detail');
          if (dbtn) dbtn.onclick = function () { closeModal(); navigate('rules', 'proxy', { testHost: host }); };
        } catch (e) {
          if (seq !== probeSeq || !document.getElementById('wis-cmd-probe')) return;
          probeEl.innerHTML = '<div class="wis-tile" style="padding:10px 12px;font-size:12px;color:#f87171">探测失败：' + esc(e.message || String(e)) + '</div>';
        }
      }, 280);
    }

    function renderList() {
      var rawVal = (inp.value || '').trim();
      var q = rawVal.toLowerCase();
      var dom = normalizeDomainInput(rawVal);
      triggerInlineDomainProbe(dom);
      curItems = [];
      if (dom) {
        curItems.push({
          group: '域名探测',
          label: '在规则页打开详细探测：' + dom,
          sub: '前往「规则 → 分流规则」查看完整 DNS 日志与规则链路',
          tag: 'Dry-Run',
          acc: true,
          run: function () { navigate('rules', 'proxy', { testHost: dom }); }
        });
      }
      if (q) {
        // 1. 匹配托管分流规则
        (dynData.rules || []).forEach(function (r) {
          var hay = ((r.name || '') + ' ' + (r.desc || '') + ' ' + (r.key || '') + ' ' + (r.target || '')).toLowerCase();
          if (hay.indexOf(q) !== -1) {
            curItems.push({
              group: '分流规则',
              label: r.name || r.key || '规则',
              sub: (r.desc ? r.desc + ' · ' : '') + '出口：' + (r.target || '-') + (r.enabled === false ? '（已停用）' : ''),
              tag: r.target || '规则',
              acc: r.enabled !== false,
              run: function () { navigate('rules', 'proxy'); }
            });
          }
        });
        // 2. 匹配策略组与代理节点
        (dynData.proxies || []).forEach(function (p) {
          var hay = (p.name + ' ' + p.type + ' ' + p.now).toLowerCase();
          if (hay.indexOf(q) !== -1) {
            var delayTxt = p.delay > 0 ? (p.delay + 'ms') : (p.isGroup && p.now ? ('→ ' + p.now) : p.type);
            curItems.push({
              group: p.isGroup ? '策略组' : '代理节点',
              label: p.name,
              sub: p.isGroup ? ('策略组 (' + p.type + ')' + (p.now ? ' · 当前：' + p.now : '')) : ('协议：' + p.type + (p.delay > 0 ? ' · 最近延迟 ' + p.delay + 'ms' : '')),
              tag: delayTxt || '节点',
              acc: p.delay > 0 && p.delay < 150,
              run: function () { navigate('outbound', p.isGroup ? 'groups' : 'nodes'); }
            });
          }
        });
        // 3. 匹配内网设备
        (dynData.devices || []).forEach(function (d) {
          var hay = (d.name + ' ' + d.ip + ' ' + d.mac).toLowerCase();
          if (hay.indexOf(q) !== -1) {
            curItems.push({
              group: '内网设备',
              label: d.name !== d.ip ? (d.name + ' (' + d.ip + ')') : d.ip,
              sub: d.mac ? ('MAC: ' + d.mac + ' · 点击查看客户端流量') : '点击查看局域网客户端流量',
              tag: '设备',
              run: function () { navigate('monitor', 'clients'); }
            });
          }
        });
      }
      // 4. 匹配页面与快捷动作
      cmds.forEach(function (c) {
        if (!q || c.label.toLowerCase().indexOf(q) !== -1 || c.sub.toLowerCase().indexOf(q) !== -1 || c.kw.indexOf(q) !== -1) {
          curItems.push(c);
        }
      });

      // 限制展示条目数保持流畅
      if (curItems.length > 40) curItems = curItems.slice(0, 40);
      if (selIdx >= curItems.length) selIdx = 0;

      var html = '';
      var lastGroup = '';
      curItems.forEach(function (it, i) {
        var g = it.group || '页面';
        if (g !== lastGroup) {
          html += '<div class="wis-cmd-grp">' + esc(g) + '</div>';
          lastGroup = g;
        }
        html += '<button type="button" class="wis-cmd-item ' + (i === selIdx ? 'on' : '') + '" data-ci="' + i + '">' +
          '<div style="min-width:0"><div style="font-weight:700;font-size:13px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap">' + esc(it.label) + '</div><div class="wis-muted" style="font-size:11.5px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap">' + esc(it.sub) + '</div></div>' +
          '<span class="wis-pill ' + (it.acc ? 'acc' : '') + '" style="flex:0 0 auto;max-width:140px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap">' + esc(it.tag || '跳转') + '</span>' +
        '</button>';
      });
      listEl.innerHTML = html || '<div class="wis-muted" style="padding:16px;text-align:center">未找到匹配项，可直接输入完整域名探测分流</div>';
      listEl.querySelectorAll('[data-ci]').forEach(function (b) {
        b.onclick = function () { var item = curItems[Number(b.dataset.ci)]; closeModal(); if (item) item.run(); };
      });
      var activeBtn = listEl.querySelector('.wis-cmd-item.on');
      if (activeBtn && activeBtn.scrollIntoView) activeBtn.scrollIntoView({ block: 'nearest' });
    }
    inp.oninput = function () { selIdx = 0; renderList(); };
    inp.onkeydown = function (e) {
      if (e.key === 'ArrowDown') { e.preventDefault(); selIdx = (selIdx + 1) % Math.max(1, curItems.length); renderList(); }
      else if (e.key === 'ArrowUp') { e.preventDefault(); selIdx = (selIdx - 1 + Math.max(1, curItems.length)) % Math.max(1, curItems.length); renderList(); }
      else if (e.key === 'Enter' && curItems[selIdx]) { e.preventDefault(); var it = curItems[selIdx]; closeModal(); it.run(); }
    };
    renderList();
    setTimeout(function () { inp.focus(); }, 20);
    loadGlobalSearchData(false).then(function (data) {
      dynData = data;
      if (statEl) {
        statEl.innerHTML = '<span>已索引：' + (data.rules.length) + ' 条规则 · ' + (data.proxies.length) + ' 个节点/组 · ' + (data.devices.length) + ' 台设备</span><span>↑↓ 选择 · Enter 直达</span>';
      }
      if (document.getElementById('wis-cmd-inp')) renderList();
    });
  }

  /* ==========================================================================
   * 6. Custom Pages Router
   * ========================================================================== */
  function renderCustomPage() {
    if (curSection === 'overview') loadOverviewPage();
    else if (curSection === 'monitor' && curTab === 'connections') loadConnectionsPage();
    else if (curSection === 'monitor' && curTab === 'clients') loadClientsPage();
    else if (curSection === 'monitor' && curTab === 'device-groups') loadDeviceGroupsPage();
    else if (curSection === 'monitor' && curTab === 'analytics') loadLongTermAnalyticsPage();
    else if (curSection === 'monitor' && curTab === 'service-logs') loadServiceLogsPage();
    else if (curSection === 'outbound' && curTab === 'groups') loadGroups();
    else if (curSection === 'outbound' && curTab === 'rules') loadRulesPage();
    else if (curSection === 'outbound' && curTab === 'nodes') loadNodesAndSubsPage();
    else if (curSection === 'outbound' && curTab === 'radar') loadSplitRadarPage();
    else if (curSection === 'outbound' && curTab === 'ecmp') loadECMPPage();
    else if (curSection === 'inbounds' && curTab === 'wg') loadWireGuardPage();
    else if (curSection === 'inbounds' && curTab === 'external') loadExternalAccessPage();
    else if (curSection === 'inbounds') loadInboundsPage();
    else if (curSection === 'dns' && curTab === 'upstreams') loadMosDNSUpstreamsPage();
    else if (curSection === 'dns' && curTab === 'upstreams-health') loadMosDNSHealthPage();
    else if (curSection === 'dns' && curTab === 'rules') loadMosDNSRulesPage();
    else if (curSection === 'dns' && curTab === 'cache') loadMosDNSCachePage();
    else if (curSection === 'dns' && curTab === 'cfopt') loadDNSHostsOptPage();
    else if (curSection === 'dns' && curTab === 'logs') loadMosDNSLogsPage();
    else if (curSection === 'settings' && curTab === 'proxy') loadSettingsProxyPage();
    else if (curSection === 'settings' && curTab === 'router-adapter') loadRouterAdapterPage();
    else if (curSection === 'settings' && curTab === 'network') loadSettingsNetworkPage();
    else if (curSection === 'settings' && curTab === 'snapshots') loadSnapshotsPage();
    else if (curSection === 'settings' && curTab === 'upgrade') loadSettingsUpgradePage();
    else if (curSection === 'settings' && curTab === 'panel') loadSettingsPanelPage();
    else if (curSection === 'settings' && curTab === 'mcp') loadSettingsMCPPage();
    else if (curSection === 'settings' && curTab === 'guide') loadGuidePage();
  }

  // ROS 设备名映射全局缓存（30s TTL）
  var rosDevMap = {};
  var rosDevFetchedAt = 0;
  async function ensureROSDevMap(force) {
    if (!force && rosDevFetchedAt && (Date.now() - rosDevFetchedAt) < 30000) return rosDevMap;
    try {
      var r = await api('/ros/devices' + (force ? '?refresh=1' : ''));
      if (r && r.devices) {
        rosDevMap = r.devices;
        rosDevFetchedAt = Date.now();
      }
    } catch (e) {}
    return rosDevMap;
  }
  function fmtClientIP(ip) {
    if (!ip) return '-';
    var d = rosDevMap[ip];
    if (d && d.name && d.name !== ip) return d.name + ' (' + ip + ')';
    return ip;
  }

  // 星云核心 Canvas 控制器（三线轨道 + 星尘交互 + 点击星爆）
  var nebulaState = {
    rafId: 0,
    theme: (function () { try { return localStorage.getItem('ldm_nebula_theme') || 'cyan'; } catch (e) { return 'cyan'; } })(),
    wans: [
      { label: '移动', down_bps: 0, up_bps: 0, running: true },
      { label: '联通', down_bps: 0, up_bps: 0, running: true },
      { label: '9929', down_bps: 0, up_bps: 0, running: true }
    ]
  };
  var NEBULA_THEMES = {
    cyan:   { accent: '#67e8f9', accent2: '#38bdf8', core: '#38bdf8', glow: 'rgba(56,189,248,0.22)', bg: 'radial-gradient(circle at 30% 30%, #a5f3fc, #0284c7)' },
    violet: { accent: '#d8b4fe', accent2: '#a855f7', core: '#a855f7', glow: 'rgba(168,85,247,0.22)', bg: 'radial-gradient(circle at 30% 30%, #f3e8ff, #7e22ce)' },
    rose:   { accent: '#fda4af', accent2: '#fb7185', core: '#fb7185', glow: 'rgba(251,113,133,0.22)', bg: 'radial-gradient(circle at 30% 30%, #ffe4e6, #e11d48)' },
    amber:  { accent: '#fde68a', accent2: '#fbbf24', core: '#fbbf24', glow: 'rgba(251,191,36,0.22)',  bg: 'radial-gradient(circle at 30% 30%, #fef3c7, #d97706)' }
  };

  function applyNebulaTheme(cardEl, key) {
    var t = NEBULA_THEMES[key] || NEBULA_THEMES.cyan;
    nebulaState.theme = NEBULA_THEMES[key] ? key : 'cyan';
    try { localStorage.setItem('ldm_nebula_theme', nebulaState.theme); } catch (e) {}
    if (!cardEl) return;
    cardEl.style.setProperty('--nb-accent', t.accent);
    cardEl.style.setProperty('--nb-accent2', t.accent2);
    cardEl.style.setProperty('--nb-glow', t.glow);
    cardEl.querySelectorAll('.nebula-swatch').forEach(function (b) {
      b.classList.toggle('on', b.dataset.nbTheme === nebulaState.theme);
    });
  }

  function mountNebulaCanvas(canvas) {
    if (!canvas) return;
    if (nebulaState.rafId) { cancelAnimationFrame(nebulaState.rafId); nebulaState.rafId = 0; }
    var ctx = canvas.getContext('2d');
    if (!ctx) return;
    var dpr = Math.min(window.devicePixelRatio || 1, 2);
    var W = 230, H = 196;
    canvas.width = W * dpr;
    canvas.height = H * dpr;
    ctx.scale(dpr, dpr);
    var cx = W / 2, cy = H / 2;

    var stars = [];
    for (var i = 0; i < 36; i++) {
      stars.push({
        x: Math.random() * W, y: Math.random() * H,
        vx: (Math.random() - 0.5) * 0.22, vy: (Math.random() - 0.5) * 0.22,
        r: 0.7 + Math.random() * 1.4, a: 0.25 + Math.random() * 0.5
      });
    }
    var bursts = [];
    var mouse = { x: -999, y: -999 };
    var orbits = [
      { rx: 64, ry: 22, tilt: -0.42, angle: 0.2, color: '#22d3ee' },
      { rx: 78, ry: 28, tilt: 0.28,  angle: 2.3, color: '#38bdf8' },
      { rx: 52, ry: 20, tilt: 0.96,  angle: 4.5, color: '#a78bfa' }
    ];

    canvas.onmousemove = function (e) {
      var rect = canvas.getBoundingClientRect();
      mouse.x = (e.clientX - rect.left) * (W / rect.width);
      mouse.y = (e.clientY - rect.top) * (H / rect.height);
    };
    canvas.onmouseleave = function () { mouse.x = -999; mouse.y = -999; };
    canvas.onclick = function () {
      var th = NEBULA_THEMES[nebulaState.theme] || NEBULA_THEMES.cyan;
      for (var k = 0; k < 28; k++) {
        var ang = (Math.PI * 2 * k) / 28 + (Math.random() - 0.5) * 0.25;
        var spd = 1.4 + Math.random() * 2.8;
        bursts.push({ x: cx, y: cy, vx: Math.cos(ang) * spd, vy: Math.sin(ang) * spd, life: 1, color: k % 2 ? th.accent : '#ffffff' });
      }
    };

    var tick = 0;
    function frame() {
      if (!document.body.contains(canvas) || curSection !== 'overview') {
        nebulaState.rafId = 0;
        return;
      }
      nebulaState.rafId = requestAnimationFrame(frame);
      if (document.hidden) return;
      tick += 0.025;
      ctx.clearRect(0, 0, W, H);
      var th = NEBULA_THEMES[nebulaState.theme] || NEBULA_THEMES.cyan;

      // Ambient glow
      var pulse = 1 + Math.sin(tick * 1.4) * 0.06;
      var bgGrad = ctx.createRadialGradient(cx, cy, 4, cx, cy, 78 * pulse);
      bgGrad.addColorStop(0, th.glow);
      bgGrad.addColorStop(1, 'rgba(0,0,0,0)');
      ctx.fillStyle = bgGrad;
      ctx.beginPath();
      ctx.arc(cx, cy, 82, 0, Math.PI * 2);
      ctx.fill();

      // Stardust with mouse stir
      for (var s = 0; s < stars.length; s++) {
        var st = stars[s];
        var dx = st.x - mouse.x, dy = st.y - mouse.y;
        var dist = Math.sqrt(dx * dx + dy * dy);
        if (dist > 1 && dist < 56) {
          st.vx += (dx / dist) * 0.14;
          st.vy += (dy / dist) * 0.14;
        }
        st.vx *= 0.96; st.vy *= 0.96;
        st.x += st.vx; st.y += st.vy;
        if (st.x < 4) st.x = W - 4; else if (st.x > W - 4) st.x = 4;
        if (st.y < 4) st.y = H - 4; else if (st.y > H - 4) st.y = 4;
        ctx.fillStyle = 'rgba(226,232,240,' + st.a.toFixed(2) + ')';
        ctx.beginPath();
        ctx.arc(st.x, st.y, st.r, 0, Math.PI * 2);
        ctx.fill();
      }

      // 3 orbits driven by live WAN speeds
      for (var o = 0; o < orbits.length; o++) {
        var ob = orbits[o];
        var wInfo = (nebulaState.wans && nebulaState.wans[o]) || { down_bps: 0, up_bps: 0, running: true };
        var mbps = ((wInfo.down_bps || 0) + (wInfo.up_bps || 0)) / 1e6;
        var boost = Math.min(1, mbps / 80);
        ob.angle += 0.012 + boost * 0.085;

        ctx.save();
        ctx.translate(cx, cy);
        ctx.rotate(ob.tilt);
        ctx.strokeStyle = ob.color;
        ctx.globalAlpha = wInfo.running === false ? 0.12 : (0.22 + boost * 0.45);
        ctx.lineWidth = 1 + boost * 1.1;
        ctx.beginPath();
        ctx.ellipse(0, 0, ob.rx, ob.ry, 0, 0, Math.PI * 2);
        ctx.stroke();

        // Orbiting energy particle + tail
        if (wInfo.running !== false) {
          for (var t = 3; t >= 0; t--) {
            var a = ob.angle - t * 0.12;
            var px = Math.cos(a) * ob.rx;
            var py = Math.sin(a) * ob.ry;
            ctx.globalAlpha = t === 0 ? 0.95 : (0.42 - t * 0.1);
            ctx.fillStyle = t === 0 ? '#ffffff' : ob.color;
            ctx.beginPath();
            ctx.arc(px, py, t === 0 ? (2.2 + boost * 1.6) : (1.5 - t * 0.25), 0, Math.PI * 2);
            ctx.fill();
          }
        }
        ctx.restore();
      }

      // Core sphere
      var coreR = 16 * pulse;
      var cGrad = ctx.createRadialGradient(cx - 5, cy - 5, 2, cx, cy, coreR);
      cGrad.addColorStop(0, '#ffffff');
      cGrad.addColorStop(0.35, th.accent);
      cGrad.addColorStop(1, th.core);
      ctx.save();
      ctx.shadowColor = th.core;
      ctx.shadowBlur = 20;
      ctx.fillStyle = cGrad;
      ctx.beginPath();
      ctx.arc(cx, cy, coreR, 0, Math.PI * 2);
      ctx.fill();
      ctx.restore();

      // Starburst particles
      for (var b = bursts.length - 1; b >= 0; b--) {
        var p = bursts[b];
        p.x += p.vx; p.y += p.vy;
        p.vx *= 0.95; p.vy *= 0.95;
        p.life -= 0.032;
        if (p.life <= 0) { bursts.splice(b, 1); continue; }
        ctx.globalAlpha = p.life;
        ctx.fillStyle = p.color;
        ctx.beginPath();
        ctx.arc(p.x, p.y, 1.8 * p.life + 0.5, 0, Math.PI * 2);
        ctx.fill();
      }
      ctx.globalAlpha = 1;
    }
    nebulaState.rafId = requestAnimationFrame(frame);
  }

  /* ==========================================================================
   * 7. Overview Page (6-KPI Strip + 12-Col Grid + Panorama + DNS Insights)
   * ========================================================================== */
  async function loadOverviewPage() {
    var root = document.getElementById('wis-custom-view');
    if (!root) return;
    var loadToken = beginViewLoad();
    root.innerHTML =
      '<div id="ov-alerts"></div>' +
      '<div class="nebula-card" id="ov-nebula-card" style="display:none">' +
        '<div class="nebula-stage" title="点击核心触发星爆 · 移动鼠标搅动星尘"><canvas id="ov-nebula-cv"></canvas></div>' +
        '<div class="nebula-body">' +
          '<div class="nebula-top">' +
            '<div class="nebula-title"><b>星云核心</b><span>NEBULA CORE · TRI-LINE</span></div>' +
            '<div id="nb-ros-checks" style="display:flex;align-items:center;gap:6px;flex-wrap:wrap"></div>' +
          '</div>' +
          '<div class="nebula-hero-row">' +
            '<div class="nebula-hero-left">' +
              '<div class="nebula-main-num">' +
                '<span class="nebula-big wis-mono" id="nb-dn-mbps">0.0</span>' +
                '<span class="nebula-unit">Mbps 总下行</span>' +
              '</div>' +
              '<div class="nebula-sub">总上行 <b class="wis-mono" id="nb-up-mbps">0.0 Mbps</b> · <span id="nb-state-txt">核心呼吸中 · 待机</span></div>' +
            '</div>' +
            '<div class="nebula-stats-inline">' +
              '<div class="nebula-stat-box">' +
                '<div class="nebula-stat-ico conn">☍</div>' +
                '<div class="nebula-stat-cols">' +
                  '<div class="nebula-stat-col"><span class="nebula-stat-k">连接数</span><span class="nebula-stat-v wis-mono" id="nb-ctot">--</span></div>' +
                  '<div class="nebula-stat-col"><span class="nebula-stat-k">TCP</span><span class="nebula-stat-v wis-mono" id="nb-ctcp">--</span></div>' +
                  '<div class="nebula-stat-col"><span class="nebula-stat-k">UDP</span><span class="nebula-stat-v wis-mono" id="nb-cudp">--</span></div>' +
                  '<div class="nebula-stat-col"><span class="nebula-stat-k">ICMP</span><span class="nebula-stat-v wis-mono" id="nb-cicmp">0</span></div>' +
                '</div>' +
              '</div>' +
              '<div class="nebula-stat-box clickable" data-go="monitor/clients">' +
                '<div class="nebula-stat-ico usr">👤</div>' +
                '<div class="nebula-stat-cols">' +
                  '<div class="nebula-stat-col"><span class="nebula-stat-k">当前设备</span><span class="nebula-stat-v wis-mono" id="nb-ucur">--</span></div>' +
                  '<div class="nebula-stat-col"><span class="nebula-stat-k">峰值</span><span class="nebula-stat-v wis-mono" id="nb-upeak">--</span></div>' +
                '</div>' +
              '</div>' +
              '<div class="nebula-stat-box">' +
                '<div class="nebula-stat-ico pps">PPS</div>' +
                '<div class="nebula-stat-cols">' +
                  '<div class="nebula-stat-col"><span class="nebula-stat-k">PPS</span><span class="nebula-stat-v wis-mono" id="nb-pps">--</span></div>' +
                  '<div class="nebula-stat-col"><span class="nebula-stat-k">SYN</span><span class="nebula-stat-v wis-mono" id="nb-syn">--</span></div>' +
                  '<div class="nebula-stat-col"><span class="nebula-stat-k">SYN ACK</span><span class="nebula-stat-v wis-mono" id="nb-synack">--</span></div>' +
                '</div>' +
              '</div>' +
            '</div>' +
          '</div>' +
          '<div class="nebula-meter"><i id="nb-meter-fill"></i></div>' +
          '<div class="nebula-palette">' +
            '<span class="wis-muted" style="font-size:12px">星云配色</span>' +
            '<button type="button" class="nebula-swatch" data-nb-theme="cyan" style="background:radial-gradient(circle at 30% 30%,#a5f3fc,#0284c7);color:#38bdf8" title="青蓝星云"></button>' +
            '<button type="button" class="nebula-swatch" data-nb-theme="violet" style="background:radial-gradient(circle at 30% 30%,#f3e8ff,#7e22ce);color:#a855f7" title="幻紫星云"></button>' +
            '<button type="button" class="nebula-swatch" data-nb-theme="rose" style="background:radial-gradient(circle at 30% 30%,#ffe4e6,#e11d48);color:#fb7185" title="珊瑚星云"></button>' +
            '<button type="button" class="nebula-swatch" data-nb-theme="amber" style="background:radial-gradient(circle at 30% 30%,#fef3c7,#d97706);color:#fbbf24" title="琥珀星云"></button>' +
          '</div>' +
          '<div class="nebula-hint">移动鼠标搅动星尘 · 点击核心触发星爆 · 三条轨道 = 三条线路，流量越大转得越亮</div>' +
          '<div class="nebula-lines" id="nb-lines"></div>' +
        '</div>' +
      '</div>' +
      '<div class="ik-bar" id="ik-traffic-bar">' +
        '<div class="ik-card"><div class="ik-ico">⇅</div><div class="ik-cols">' +
          '<div class="ik-col"><div class="ik-k">上行</div><div class="ik-v" id="ik-up">--</div></div>' +
          '<div class="ik-col"><div class="ik-k">下行</div><div class="ik-v" id="ik-dn">--</div></div>' +
        '</div></div>' +
        '<div class="ik-card"><div class="ik-ico conn">☍</div><div class="ik-cols">' +
          '<div class="ik-col"><div class="ik-k">连接数</div><div class="ik-v" id="ik-ctot">--</div></div>' +
          '<div class="ik-col"><div class="ik-k">TCP</div><div class="ik-v" id="ik-ctcp">--</div></div>' +
          '<div class="ik-col"><div class="ik-k">UDP</div><div class="ik-v" id="ik-cudp">--</div></div>' +
          '<div class="ik-col"><div class="ik-k">ICMP</div><div class="ik-v" id="ik-cicmp">0</div></div>' +
        '</div></div>' +
        '<div class="ik-card" style="cursor:pointer" data-go="monitor/clients"><div class="ik-ico usr">👤</div><div class="ik-cols">' +
          '<div class="ik-col"><div class="ik-k">当前设备</div><div class="ik-v" id="ik-ucur">--</div></div>' +
          '<div class="ik-col"><div class="ik-k">峰值</div><div class="ik-v" id="ik-upeak">--</div></div>' +
        '</div></div>' +
        '<div class="ik-card"><div class="ik-ico pps">PPS</div><div class="ik-cols">' +
          '<div class="ik-col"><div class="ik-k">PPS</div><div class="ik-v" id="ik-pps">--</div></div>' +
          '<div class="ik-col"><div class="ik-k">SYN</div><div class="ik-v" id="ik-syn">--</div></div>' +
          '<div class="ik-col"><div class="ik-k">SYN ACK</div><div class="ik-v" id="ik-synack">--</div></div>' +
        '</div></div>' +
      '</div>' +
      '<div class="wis-kpis" id="ov-kpis">' +
        '<div class="wis-kpi" data-go="monitor/dns-logs"><div class="wis-kpi-k"><span>DNS 响应</span><span class="wis-pill ok">MosDNS</span></div><div class="wis-kpi-v" id="k-dns-ms">--</div><div class="wis-kpi-s" id="k-dns-tot">-- 次解析</div></div>' +
        '<div class="wis-kpi" data-go="dns/cache"><div class="wis-kpi-k"><span>缓存命中</span><span class="wis-pill ok">热路径</span></div><div class="wis-kpi-v" id="k-cache">--</div><div class="wis-kpi-s" id="k-cache-s">MosDNS 缓存</div></div>' +
        '<div class="wis-kpi" id="k-host-card"><div class="wis-kpi-k"><span>主机负载</span><span class="wis-pill" id="k-cpu-tag">-- 核</span></div><div class="wis-kpi-v" id="k-mem">--</div><div class="wis-kpi-s" id="k-load">负载 --</div></div>' +
        '<div class="wis-kpi" data-go="settings/proxy"><div class="wis-kpi-k"><span>代理累计</span><span class="wis-pill acc">TUN</span></div><div class="wis-kpi-v" id="k-tot">--</div><div class="wis-kpi-s" id="k-tot-s">MTU 9000 · GSO</div></div>' +
      '</div>' +
      '<div class="wis-grid12" style="margin-top:10px">' +
        '<section class="wis-card wis-s8">' +
          '<div class="wis-card-hd">' +
            '<div class="wis-card-t">入站协议状态 <span class="wis-pill ok" id="ov-inb-listen">● 监听中</span></div>' +
            '<div class="wis-row">' +
              '<button type="button" class="wis-btn sm ghost" data-go="inbounds/proxy">管理 →</button>' +
            '</div>' +
          '</div>' +
          '<div id="ov-dist-body"><div class="wis-muted">采集入站协议状态中…</div></div>' +
        '</section>' +
        '<section class="wis-card wis-s4">' +
          '<div class="wis-card-hd"><div class="wis-card-t">出口与节点</div><button type="button" class="wis-btn sm ghost" data-go="outbound/groups">管理 →</button></div>' +
          '<div id="ov-out-body"><div class="wis-muted">读取节点组中…</div></div>' +
        '</section>' +
        '<section class="wis-card wis-s12">' +
          '<div class="wis-card-hd" style="margin-bottom:4px">' +
            '<div class="wis-card-t">近 10 分钟流量 &amp; DNS QPS 趋势 <span class="wis-muted" id="ov-trend-meta" style="font-size:11.5px;font-weight:500"></span></div>' +
            '<div class="wis-row" style="gap:10px;font-size:11px;color:var(--w-muted,#94a3b8)">' +
              '<span><i style="display:inline-block;width:8px;height:3px;border-radius:2px;background:#3b82f6;vertical-align:middle;margin-right:4px"></i>下行</span>' +
              '<span><i style="display:inline-block;width:8px;height:3px;border-radius:2px;background:#34d399;vertical-align:middle;margin-right:4px"></i>上行</span>' +
              '<span><i style="display:inline-block;width:8px;height:2px;border-top:2px dashed #a78bfa;vertical-align:middle;margin-right:4px"></i>DNS QPS</span>' +
            '</div>' +
          '</div>' +
          '<div id="ov-trend-body" style="height:86px;position:relative"><div class="wis-muted" style="line-height:86px;text-align:center;font-size:12px">正在采集实时趋势…</div></div>' +
        '</section>' +
        '<section class="wis-card wis-s12">' +
          '<div class="wis-card-hd">' +
            '<div class="wis-card-t">流量路径全景 <span class="wis-pill acc" id="ov-pano-core-pill">MosDNS → 代理 TUN</span></div>' +
            '<div class="wis-row">' +
              '<div class="wis-tabs">' +
                '<button type="button" class="wis-tab ' + (panoFilter === 'all' ? 'on' : '') + '" data-pf="all">全部</button>' +
                '<button type="button" class="wis-tab ' + (panoFilter === 'proxy' ? 'on' : '') + '" data-pf="proxy">代理</button>' +
                '<button type="button" class="wis-tab ' + (panoFilter === 'direct' ? 'on' : '') + '" data-pf="direct">直连</button>' +
              '</div>' +
              '<button type="button" class="wis-btn sm" id="ov-pano-pause">' + (panoPaused ? '恢复飞线' : '暂停飞线') + '</button>' +
              '<button type="button" class="wis-btn sm ghost" data-go="monitor/connections">实时连接 →</button>' +
            '</div>' +
          '</div>' +
          '<div id="ov-pano-body"><div class="wis-muted">加载分流全景中…</div></div>' +
        '</section>' +
        '<section class="wis-card wis-s6">' +
          '<div class="wis-card-hd">' +
            '<div class="wis-card-t">DNS 审计排行</div>' +
            '<div class="wis-row">' +
              '<div class="wis-tabs">' +
                '<button type="button" class="wis-tab ' + (ovRankDim === 'domain' ? 'on' : '') + '" data-rk="domain">热门域名</button>' +
                '<button type="button" class="wis-tab ' + (ovRankDim === 'client' ? 'on' : '') + '" data-rk="client">设备</button>' +
                '<button type="button" class="wis-tab ' + (ovRankDim === 'slowest' ? 'on' : '') + '" data-rk="slowest">最慢</button>' +
              '</div>' +
              '<button type="button" class="wis-btn sm" id="ov-rank-full">完整排行 ↗</button>' +
              '<button type="button" class="wis-btn sm ghost" data-go="monitor/dns-logs">全部日志 →</button>' +
            '</div>' +
          '</div>' +
          '<div id="ov-rank-body"><div class="wis-muted">加载审计排行中…</div></div>' +
        '</section>' +
        '<section class="wis-card wis-s6">' +
          '<div class="wis-card-hd"><div class="wis-card-t">DNS 上游统计</div><button type="button" class="wis-btn sm ghost" data-go="dns/upstreams">上游设置 →</button></div>' +
          '<div id="ov-up-body"><div class="wis-muted">加载上游状态中…</div></div>' +
        '</section>' +
      '</div>';

    root.querySelectorAll('[data-go]').forEach(function (el) {
      el.onclick = function () { var p = el.dataset.go.split('/'); navigate(p[0], p[1]); };
    });
    document.getElementById('k-host-card').onclick = openHealthSummaryModal;
    root.querySelectorAll('[data-ov-dist]').forEach(function (b) {
      b.onclick = function () { ovDistDim = b.dataset.ovDist; loadOverviewPage(); };
    });
    root.querySelectorAll('[data-pf]').forEach(function (b) {
      b.onclick = function () { panoFilter = b.dataset.pf; loadOverviewPage(); };
    });
    root.querySelectorAll('[data-rk]').forEach(function (b) {
      b.onclick = function () { ovRankDim = b.dataset.rk; loadOverviewPage(); };
    });
    var fullRkBtn = document.getElementById('ov-rank-full');
    if (fullRkBtn) fullRkBtn.onclick = function () { openFullDNSRankModal(ovRankDim); };
    document.getElementById('ov-pano-pause').onclick = function () { panoPaused = !panoPaused; loadOverviewPage(); };

    var ovInFlight = false;
    var lastROSHealth = null;
    var lastROSHealthAt = 0;
    async function refreshOverviewData() {
      if (curSection !== 'overview' || document.hidden || ovInFlight) return;
      ovInFlight = true;
      try {
        var needHealth = !lastROSHealth || (Date.now() - lastROSHealthAt) > 25000;
        var res = await Promise.all([
          api('/overview'),
          api('/connections'),
          api('/proxies'),
          dnsApi('/querylog/stats'),
          dnsApi('/querylog/entries?limit=150'),
          dnsApi('/querylog/rank/' + ovRankDim + '?limit=8'),
          dnsApi('/status'),
          api('/traffic-bar').catch(function () { return null; }),
          api('/inbounds').catch(function () { return null; }),
          api('/inbounds/activity').catch(function () { return null; }),
          api('/traffic-trend').catch(function () { return null; }),
          api('/ros/wans').catch(function () { return null; }),
          needHealth ? api('/ros/health').catch(function () { return null; }) : Promise.resolve(lastROSHealth),
          ensureROSDevMap(false),
          api('/wg').catch(function () { return null; })
        ]);
        if (!isViewLoadCurrent(loadToken)) return;
        var ov = res[0] || {};
        var conns = res[1] || {};
        var proxies = (res[2] && res[2].proxies) || {};
        var dnsStats = res[3] || {};
        var dnsLogs = (res[4] && res[4].logs) || [];
        var rankData = res[5];
        var dnsStatus = res[6] || {};
        var tb = (res[7] && res[7].data) || null;
        var inbData = res[8] || {};
        var inbAct = res[9] || {};
        var trendData = res[10] || {};
        var rosWans = res[11] || null;
        if (needHealth && res[12]) { lastROSHealth = res[12]; lastROSHealthAt = Date.now(); }
        var rosHealth = lastROSHealth;
        var wgData = res[14] || null;
        if (tb) {
          var fmtBitRate = function (bps) {
            if (!bps) return '0 K';
            if (bps >= 1e9) return (bps / 1e9).toFixed(2) + ' G';
            if (bps >= 1e6) return (bps / 1e6).toFixed(2) + ' M';
            return (bps / 1e3).toFixed(0) + ' K';
          };
          var setT = function (id, val) { var el = document.getElementById(id); if (el) el.textContent = String(val); };
          setT('ik-up', fmtBitRate(tb.up_bps));
          setT('ik-dn', fmtBitRate(tb.down_bps));
          setT('ik-ctot', tb.conns_total);
          setT('ik-ctcp', tb.conns_tcp);
          setT('ik-cudp', tb.conns_udp);
          setT('ik-cicmp', tb.conns_icmp);
          setT('ik-ucur', tb.clients_cur);
          setT('ik-upeak', tb.clients_peak);
          setT('ik-pps', tb.pps);
          setT('ik-syn', tb.syn_rate);
          setT('ik-synack', tb.syn_ack_rate);
          setT('nb-ctot', tb.conns_total);
          setT('nb-ctcp', tb.conns_tcp);
          setT('nb-cudp', tb.conns_udp);
          setT('nb-cicmp', tb.conns_icmp);
          setT('nb-ucur', tb.clients_cur);
          setT('nb-upeak', tb.clients_peak);
          setT('nb-pps', tb.pps);
          setT('nb-syn', tb.syn_rate);
          setT('nb-synack', tb.syn_ack_rate);

          // Render Nebula Core Tri-Line Hero Card + ROS health pills (and hide redundant ik-bar)
          var nbCard = document.getElementById('ov-nebula-card');
          var ikBarEl = document.getElementById('ik-traffic-bar');
          var wanArr = (rosWans && rosWans.available && rosWans.wans) ? rosWans.wans : [];
          if (nbCard && (wanArr.length || (rosHealth && rosHealth.available))) {
            if (ikBarEl) ikBarEl.style.display = 'none';
            if (nbCard.style.display === 'none') {
              nbCard.style.display = 'grid';
              applyNebulaTheme(nbCard, nebulaState.theme);
              nbCard.querySelectorAll('.nebula-swatch').forEach(function (sw) {
                sw.onclick = function () { applyNebulaTheme(nbCard, sw.dataset.nbTheme); };
              });
              mountNebulaCanvas(document.getElementById('ov-nebula-cv'));
            }
            if (wanArr.length) nebulaState.wans = wanArr;
            var totDnMbps = (tb.down_bps || 0) / 1e6;
            var totUpMbps = (tb.up_bps || 0) / 1e6;
            var dnEl = document.getElementById('nb-dn-mbps');
            var upEl = document.getElementById('nb-up-mbps');
            var stEl = document.getElementById('nb-state-txt');
            var mtEl = document.getElementById('nb-meter-fill');
            if (dnEl) dnEl.textContent = totDnMbps >= 100 ? totDnMbps.toFixed(0) : totDnMbps.toFixed(1);
            if (upEl) upEl.textContent = (totUpMbps >= 100 ? totUpMbps.toFixed(0) : totUpMbps.toFixed(1)) + ' Mbps';
            if (stEl) {
              var stTxt = totDnMbps >= 300 ? '核心疾速运转 · 高速吞吐'
                : (totDnMbps >= 50 ? '核心活跃巡航 · 畅通'
                : (totDnMbps >= 5 ? '核心平稳运行 · 轻载' : '核心呼吸中 · 待机'));
              stEl.textContent = stTxt;
            }
            if (mtEl) {
              var mPct = Math.max(2, Math.min(100, (totDnMbps / 500) * 100));
              mtEl.style.width = mPct.toFixed(1) + '%';
            }
            var chkBox = document.getElementById('nb-ros-checks');
            if (chkBox && rosHealth && rosHealth.checks) {
              chkBox.innerHTML = rosHealth.checks.map(function (c) {
                var cls = c.ok ? 'ok' : (c.status === 'bad' ? 'bad' : 'warn');
                return '<span class="wis-pill ' + cls + '" title="' + esc(c.detail || '') + '" style="font-size:11px">' + (c.ok ? '✓ ' : '⚠ ') + esc(c.label) + '</span>';
              }).join('');
            }
            var linesBox = document.getElementById('nb-lines');
            if (linesBox && wanArr.length) {
              var lineColors = ['#22d3ee', '#38bdf8', '#a78bfa', '#34d399'];
              var maxLineMbps = Math.max(10, Math.max.apply(null, wanArr.map(function (w) { return (w.down_bps || 0) / 1e6; })));
              linesBox.innerHTML = wanArr.map(function (w, idx) {
                var col = lineColors[idx % lineColors.length];
                var dMbps = (w.down_bps || 0) / 1e6;
                var pct = w.running ? Math.max(dMbps > 0.05 ? 3 : 1, Math.min(100, (dMbps / maxLineMbps) * 100)) : 0;
                return '<div class="nebula-line">' +
                  '<span class="nebula-line-lbl" style="color:' + col + '">' +
                    '<i style="width:6px;height:6px;border-radius:50%;background:' + (w.running ? col : '#ef4444') + ';box-shadow:0 0 6px ' + (w.running ? col : '#ef4444') + '"></i>' +
                    esc(w.label || w.name) +
                  '</span>' +
                  '<div class="nebula-line-track"><div class="nebula-line-fill" style="width:' + pct.toFixed(1) + '%;background:' + col + ';box-shadow:0 0 8px ' + col + '"></div></div>' +
                  '<span class="nebula-line-val wis-mono">' + dMbps.toFixed(1) + ' Mbps</span>' +
                '</div>';
              }).join('');
            }
          }
        }

        // Alerts
        var alerts = [];
        var proxyOK = ov.services && (ov.services.proxy === 'active' || ov.services.mihomo === 'active' || ov.services.singbox === 'active');
        if (!proxyOK) alerts.push('代理内核未运行');
        if (ov.services && ov.services.mosdns !== 'active') alerts.push('MosDNS 核心未运行');
        var alEl = document.getElementById('ov-alerts');
        if (alEl) {
          alEl.innerHTML = alerts.length ? '<div class="wis-alert bad" style="margin-bottom:12px"><span>⚠️ ' + esc(alerts.join(' · ')) + '</span><button class="wis-btn sm pri" id="al-fix">打开运行摘要</button></div>' : '';
          var af = document.getElementById('al-fix'); if (af) af.onclick = openHealthSummaryModal;
        }

        // Speeds
        var nowTs = Date.now();
        var sDown = 0, sUp = 0;
        if (ovPrevSample && nowTs > ovPrevSample.ts) {
          var dt = (nowTs - ovPrevSample.ts) / 1000;
          sDown = Math.max(0, ((conns.downloadTotal || 0) - ovPrevSample.down) / dt);
          sUp = Math.max(0, ((conns.uploadTotal || 0) - ovPrevSample.up) / dt);
        }
        ovPrevSample = { ts: nowTs, down: conns.downloadTotal || 0, up: conns.uploadTotal || 0 };

        var connArr = conns.connections || [];
        var tcpCnt = 0, udpCnt = 0, cliSet = {};
        connArr.forEach(function (c) {
          var m = c.metadata || {};
          if (m.network === 'udp') udpCnt++; else tcpCnt++;
          if (m.sourceIP) cliSet[m.sourceIP] = 1;
        });

        // Cache hit calc from MosDNS stats (fallback to dnsLogs)
        var cacheHits = typeof dnsStats.cache_hits === 'number' ? dnsStats.cache_hits : 0;
        var cachePct = typeof dnsStats.cache_hit_rate === 'number' ? Math.round(dnsStats.cache_hit_rate) : 0;
        if (!cacheHits && dnsLogs.length) {
          dnsLogs.forEach(function (e) { if (e.cache) cacheHits++; });
          cachePct = Math.round((cacheHits / dnsLogs.length) * 100);
        }

        var setText = function (id, v) { var el = document.getElementById(id); if (el) el.textContent = v; };
        setText('k-dl', fmtBytes(sDown) + '/s');
        setText('k-ul', '↑ ' + fmtBytes(sUp) + '/s');
        setText('k-conn', connArr.length + ' 条');
        setText('k-conn-s', Object.keys(cliSet).length + ' 设备 · TCP ' + tcpCnt + ' / UDP ' + udpCnt);
        var dnsMainMs = typeof dnsStats.p50_latency_ms === 'number' && dnsStats.total_queries > 0
          ? (dnsStats.p50_latency_ms < 1 ? '< 1 ms' : dnsStats.p50_latency_ms.toFixed(1) + ' ms')
          : (typeof dnsStats.average_duration_ms === 'number' ? dnsStats.average_duration_ms.toFixed(1) + ' ms' : '--');
        var dnsSubTxt = (dnsStats.total_queries || 0).toLocaleString() + ' 次解析' +
          (typeof dnsStats.average_duration_ms === 'number' && dnsStats.total_queries > 0 ? (' · 均值 ' + dnsStats.average_duration_ms.toFixed(1) + 'ms') : '');
        setText('k-dns-ms', dnsMainMs);
        setText('k-dns-tot', dnsSubTxt);
        setText('k-cache', cachePct + '%');
        setText('k-cache-s', typeof dnsStats.cache_size === 'number' ? ('缓存 ' + dnsStats.cache_size + ' 条 · 命中 ' + cacheHits + ' 次') : ('近 ' + dnsLogs.length + ' 次命中 ' + cacheHits + ' 次'));
        setText('k-cpu-tag', (ov.system ? ov.system.cpus : '-') + ' 核');
        setText('k-mem', (ov.system ? ov.system.mem_used_mb : 0) + ' MB');
        setText('k-load', '负载 ' + Number((ov.system && ov.system.load1) || 0).toFixed(2) + ' · 总 ' + (ov.system ? ov.system.mem_total_mb : 0) + 'M');
        setText('k-tot', fmtBytes((conns.downloadTotal || 0) + (conns.uploadTotal || 0)));
        setText('k-tot-s', '↓' + fmtBytes(conns.downloadTotal) + ' · ↑' + fmtBytes(conns.uploadTotal));

        // Inbound Protocol Status (WispBoo-style card)
        var distEl = document.getElementById('ov-dist-body');
        if (distEl) {
          var customItems = Array.isArray(inbData.items) ? inbData.items : [];
          var enabledCustom = customItems.filter(function (x) { return x && x.enabled; });
          var listenTotal = 2 + customItems.length;
          var listenOn = 2 + enabledCustom.length;
          var listenBadge = document.getElementById('ov-inb-listen');
          if (listenBadge) listenBadge.textContent = '● ' + listenOn + '/' + listenTotal + ' 监听';

          var tunCnt = 0, tunBytes = 0, mixCnt = 0, mixBytes = 0, cusCnt = 0, cusBytes = 0;
          var customPorts = {};
          customItems.forEach(function (it) { if (it && it.port) customPorts[String(it.port)] = it; });

          connArr.forEach(function (c) {
            var m = c.metadata || {};
            var t = String(m.type || '').toLowerCase();
            var bytes = (c.download || 0) + (c.upload || 0);
            if (t.indexOf('http') >= 0 || t.indexOf('socks') >= 0 || t.indexOf('mixed') >= 0 || String(m.inboundPort || '') === '7890') {
              mixCnt++; mixBytes += bytes;
            } else if (customPorts[String(m.inboundPort || '')] || t.indexOf('vless') >= 0 || t.indexOf('trojan') >= 0 || t.indexOf('shadowsocks') >= 0 || t.indexOf('hysteria') >= 0 || t.indexOf('tuic') >= 0) {
              cusCnt++; cusBytes += bytes;
            } else {
              tunCnt++; tunBytes += bytes;
            }
          });
          if (typeof inbAct.active_count === 'number' && inbAct.active_count > cusCnt) {
            cusCnt = inbAct.active_count;
          }

          var allInbCnt = tunCnt + mixCnt + cusCnt;
          var pTun = allInbCnt ? Math.round((tunCnt / allInbCnt) * 100) : 0;
          var pMix = allInbCnt ? Math.round((mixCnt / allInbCnt) * 100) : 0;
          var pCus = allInbCnt ? Math.max(0, 100 - pTun - pMix) : 0;

          var byInb = (inbAct && inbAct.by_inbound) || {};
          var uniqCli = Number(inbAct.unique_clients || 0);
          var recentCnt = Number(inbAct.recent_count || 0);
          var wgCfg = (wgData && wgData.config) || null;
          var wgPeers = (wgData && wgData.peers) || [];
          var wgActive = !!(wgData && wgData.running && wgCfg && wgCfg.enabled);
          var wgOnline = 0, wgBytes = 0;
          wgPeers.forEach(function (p) {
            if (p.online || (p.latest_handshake && p.latest_handshake > 0 && (Date.now() / 1000 - p.latest_handshake) < 180)) wgOnline++;
            wgBytes += Number(p.rx_bytes || 0) + Number(p.tx_bytes || 0);
          });
          var wgRowHtml = wgCfg ? (
            '<div class="wb-pano-item" data-ov-wg-go="1" style="padding:10px 12px;display:flex;align-items:center;justify-content:space-between;gap:12px;cursor:pointer">' +
              '<div style="min-width:0;flex:1">' +
                '<div class="wis-row" style="gap:7px;flex-wrap:nowrap">' +
                  '<i style="display:inline-block;width:7px;height:7px;border-radius:50%;background:' + (wgActive ? '#34d399' : '#64748b') + ';flex:none"></i>' +
                  '<b style="font-size:12.5px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap">WireGuard 回家 (' + esc(wgCfg.interface || 'wg0') + ')</b>' +
                  '<span class="wis-pill ' + (wgActive ? 'acc' : '') + '" style="font-size:10px;padding:1px 6px">WIREGUARD</span>' +
                '</div>' +
                '<div class="wis-mono wis-muted" style="font-size:11px;margin-top:4px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap">' +
                  'UDP :' + esc(wgCfg.port || 51820) + (wgCfg.endpoint ? (' · ' + esc(wgCfg.endpoint)) : '') + ' · ' + wgPeers.length + ' 设备' +
                '</div>' +
              '</div>' +
              '<div style="text-align:right;flex:none">' +
                '<div style="font-size:12px"><span class="wis-pill ' + (wgActive ? 'ok' : '') + '" style="font-size:10.5px">' + (wgActive ? (wgOnline + ' 在线') : '已停用') + '</span></div>' +
                '<div class="wis-mono wis-muted" style="font-size:11px;margin-top:4px">' + fmtBytes(wgBytes) + '</div>' +
              '</div>' +
            '</div>'
          ) : '';
          var totalInbEnabled = enabledCustom.length + (wgActive ? 1 : 0);
          var totalInbCount = customItems.length + (wgCfg ? 1 : 0);
          var rightBody = '';
          if (!customItems.length && !wgCfg) {
            rightBody = '<div style="flex:1;display:flex;flex-direction:column;align-items:center;justify-content:center;gap:10px;padding:18px 0">' +
              '<div class="wis-muted" style="font-size:12.5px">尚未添加自定义协议入站</div>' +
              '<button type="button" class="wis-btn sm" data-ov-inb-go="1">+ 去添加入站</button>' +
            '</div>';
          } else {
            rightBody = '<div style="display:flex;flex-direction:column;gap:8px;flex:1">' +
              wgRowHtml +
              customItems.map(function (it) {
                var st = byInb[it.id] || byInb[it.name] || {};
                var onCnt = Number(st.active || st.count || 0);
                var trBytes = Number(st.bytes || ((st.download || 0) + (st.upload || 0)) || 0);
                var protoLbl = String(it.protocol || 'custom').toUpperCase();
                var dotColor = it.enabled ? '#34d399' : '#64748b';
                return '<div class="wb-pano-item" data-ov-inb-go="1" style="padding:10px 12px;display:flex;align-items:center;justify-content:space-between;gap:12px">' +
                  '<div style="min-width:0;flex:1">' +
                    '<div class="wis-row" style="gap:7px;flex-wrap:nowrap">' +
                      '<i style="display:inline-block;width:7px;height:7px;border-radius:50%;background:' + dotColor + ';flex:none"></i>' +
                      '<b style="font-size:12.5px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap">' + esc(it.name || it.id) + '</b>' +
                      '<span class="wis-pill ' + (it.enabled ? 'acc' : '') + '" style="font-size:10px;padding:1px 6px">' + esc(protoLbl) + '</span>' +
                    '</div>' +
                    '<div class="wis-mono wis-muted" style="font-size:11px;margin-top:4px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap">' +
                      esc((it.listen || '::') + ':' + it.port) + (it.sni ? (' · SNI ' + esc(it.sni)) : '') +
                    '</div>' +
                  '</div>' +
                  '<div style="text-align:right;flex:none">' +
                    '<div style="font-size:12px"><span class="wis-pill ' + (it.enabled ? 'ok' : '') + '" style="font-size:10.5px">' + (it.enabled ? (onCnt + ' 在线') : '已停用') + '</span></div>' +
                    '<div class="wis-mono wis-muted" style="font-size:11px;margin-top:4px">' + fmtBytes(trBytes) + '</div>' +
                  '</div>' +
                '</div>';
              }).join('') +
            '</div>';
          }

          distEl.style.height = 'calc(100% - 36px)';
          distEl.innerHTML =
            '<div class="ov-inb-grid">' +
              '<div class="ov-inb-left">' +
                '<div>' +
                  '<div class="wis-muted" style="font-size:12px;margin-bottom:6px">入站活跃连接构成</div>' +
                  '<div style="display:flex;align-items:baseline;gap:8px">' +
                    '<span class="wis-mono" style="font-size:30px;font-weight:800;line-height:1">' + allInbCnt + '</span>' +
                    '<span class="wis-muted" style="font-size:12.5px">透明网关</span>' +
                  '</div>' +
                  '<div style="margin-top:12px;height:7px;border-radius:999px;background:rgba(255,255,255,.1);overflow:hidden;display:flex;gap:2px">' +
                    (pTun ? '<i style="display:block;height:100%;width:' + pTun + '%;background:#3b82f6"></i>' : '') +
                    (pMix ? '<i style="display:block;height:100%;width:' + pMix + '%;background:#34d399"></i>' : '') +
                    (pCus ? '<i style="display:block;height:100%;width:' + pCus + '%;background:#a78bfa"></i>' : '') +
                  '</div>' +
                  '<div class="wis-row" style="gap:12px;margin-top:9px;font-size:11.5px;color:var(--w-muted,#94a3b8)">' +
                    '<span><i style="display:inline-block;width:7px;height:7px;border-radius:50%;background:#3b82f6;margin-right:4px"></i>透明 ' + tunCnt + '</span>' +
                    '<span><i style="display:inline-block;width:7px;height:7px;border-radius:50%;background:#34d399;margin-right:4px"></i>Mixed ' + mixCnt + '</span>' +
                    '<span><i style="display:inline-block;width:7px;height:7px;border-radius:50%;background:#a78bfa;margin-right:4px"></i>自定义 ' + cusCnt + '</span>' +
                  '</div>' +
                '</div>' +
                '<div style="display:grid;grid-template-columns:1fr 1fr;gap:8px">' +
                  '<div class="wis-tile" style="padding:10px 11px">' +
                    '<div class="wis-row" style="justify-content:space-between;font-size:12px"><b>透明</b><span class="wis-muted">' + tunCnt + ' 连接</span></div>' +
                    '<div class="wis-mono" style="font-size:14px;font-weight:700;margin-top:5px">' + fmtBytes(tunBytes) + '</div>' +
                    '<div class="wis-mono wis-muted" style="font-size:10.5px;margin-top:3px">utun · MTU 9000</div>' +
                  '</div>' +
                  '<div class="wis-tile" style="padding:10px 11px">' +
                    '<div class="wis-row" style="justify-content:space-between;font-size:12px"><b>Mixed</b><span class="wis-muted">' + mixCnt + ' 连接</span></div>' +
                    '<div class="wis-mono" style="font-size:14px;font-weight:700;margin-top:5px">' + fmtBytes(mixBytes) + '</div>' +
                    '<div class="wis-mono wis-muted" style="font-size:10.5px;margin-top:3px">:7890 · :53</div>' +
                  '</div>' +
                '</div>' +
              '</div>' +
              '<div style="border-radius:12px;background:rgba(9,14,28,.45);border:1px solid rgba(255,255,255,.07);padding:12px 14px;display:flex;flex-direction:column;justify-content:space-between;gap:10px">' +
                '<div class="wis-row" style="justify-content:space-between">' +
                  '<span class="wis-muted" style="font-size:12px;font-weight:600">回家与自定义协议入站（' + totalInbEnabled + '/' + totalInbCount + ' 启用）</span>' +
                  '<button type="button" class="wis-btn sm ghost" data-ov-inb-go="1" style="padding:2px 8px;font-size:11px">配置入站 →</button>' +
                '</div>' +
                rightBody +
                '<div class="wis-row" style="justify-content:space-between;padding-top:8px;border-top:1px solid rgba(255,255,255,.06);font-size:11.5px;color:var(--w-muted,#94a3b8)">' +
                  '<span>近期独立来源 <b style="color:var(--w-fg,#f1f5f9)">' + uniqCli + '</b> · 连入记录 <b style="color:var(--w-fg,#f1f5f9)">' + recentCnt + '</b></span>' +
                  '<span style="cursor:pointer;color:var(--w-accent,#60a5fa)" data-ov-inb-go="1">查看连入详情 ↗</span>' +
                '</div>' +
              '</div>' +
            '</div>';
          distEl.querySelectorAll('[data-ov-inb-go]').forEach(function (el) {
            el.onclick = function () { navigate('inbounds', 'proxy'); };
          });
          distEl.querySelectorAll('[data-ov-wg-go]').forEach(function (el) {
            el.onclick = function () { navigate('inbounds', 'wg'); };
          });
        }

        // Outbound Summary (with per-group live speed & traffic share bar)
        var outEl = document.getElementById('ov-out-body');
        if (outEl) {
          var showGrps = ['🚀 默认代理', '🇯🇵 日本节点', '🇭🇰 香港节点', '🇸🇬 新加坡节点', '🇹🇼 台湾节点', '🇺🇸 美国节点']
            .filter(function (g) { return proxies[g]; });
          Object.keys(proxies).forEach(function (k) {
            if (isGroupType(proxies[k] && proxies[k].type) && !isHiddenInternalGroup(k, proxies[k]) && k !== 'GLOBAL' && k !== '🐟 漏网之鱼' && showGrps.indexOf(k) === -1) {
              showGrps.push(k);
            }
          });

          var grpBytes = {}, grpConns = {};
          var totalGrpBytes = 0;
          connArr.forEach(function (c) {
            var ch = c.chains || [];
            var b = (c.download || 0) + (c.upload || 0);
            var matchedRegion = false;
            showGrps.forEach(function (gn) {
              if (ch.indexOf(gn) >= 0) {
                grpBytes[gn] = (grpBytes[gn] || 0) + b;
                grpConns[gn] = (grpConns[gn] || 0) + 1;
                if (gn !== '🚀 默认代理') matchedRegion = true;
              }
            });
            if (matchedRegion) totalGrpBytes += b;
          });
          if (!totalGrpBytes) {
            showGrps.forEach(function (gn) {
              if (gn !== '🚀 默认代理') totalGrpBytes += (grpBytes[gn] || 0);
            });
          }
          var defaultBytes = grpBytes['🚀 默认代理'] || 0;
          var denomBytes = Math.max(totalGrpBytes, defaultBytes, 1);

          if (!window.__ldmPrevGrp) window.__ldmPrevGrp = { ts: 0, bytes: {} };
          var prevG = window.__ldmPrevGrp;
          var dtG = (prevG.ts && nowTs > prevG.ts) ? ((nowTs - prevG.ts) / 1000) : 0;

          outEl.innerHTML = showGrps.map(function (gName) {
            var g = proxies[gName];
            var chain = [];
            var curN = g && g.now ? g.now : '';
            var seenN = {};
            for (var hop = 0; hop < 6 && curN && !seenN[curN]; hop++) {
              seenN[curN] = true;
              chain.push(curN);
              var np = proxies[curN];
              if (!np || !np.now) break;
              curN = np.now;
            }
            var leafNow = chain.length ? chain[chain.length - 1] : '-';
            var chainTip = chain.length > 1 ? ('实际链路：' + chain.map(fmtTarget).join(' → ')) : fmtTarget(leafNow);
            var dly = getEffectiveDelay(proxies, gName, 0);
            var cls = dly <= 0 ? '' : (dly < 120 ? 'ok' : (dly < 250 ? 'warn' : 'bad'));
            var curB = grpBytes[gName] || 0;
            var cnt = grpConns[gName] || 0;
            var prevB = prevG.bytes[gName] || 0;
            var spd = (dtG > 0.2 && curB >= prevB) ? ((curB - prevB) / dtG) : 0;
            var pct = curB > 0 ? Math.min(100, Math.max(1, Math.round((curB / denomBytes) * 100))) : 0;
            var midTop = spd >= 1024
              ? ('<span class="wis-mono" style="color:var(--w-accent,#60a5fa);font-weight:700">↓ ' + fmtBytes(spd) + '/s</span>')
              : (cnt > 0 ? ('<span class="wis-mono wis-muted">' + cnt + ' 连接 · ' + fmtBytes(curB) + '</span>') : '<span class="wis-muted">空闲</span>');

            return '<div class="wis-bar-row ov-out-row" style="cursor:pointer;padding:4px 0;border-bottom:1px dashed rgba(255,255,255,.07)" data-ov-grp="1">' +
              '<div style="min-width:0">' +
                '<div class="wis-bar-name" style="font-weight:700;font-size:12.5px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap">' + esc(gName) + '</div>' +
                '<div class="wis-muted" style="font-size:11px;margin-top:2px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap" title="' + esc(chainTip) + '">→ ' + esc(fmtTarget(leafNow)) + '</div>' +
              '</div>' +
              '<div style="min-width:0">' +
                '<div style="display:flex;justify-content:space-between;align-items:baseline;font-size:11px;margin-bottom:4px">' +
                  midTop +
                  '<span class="wis-mono" style="color:' + (pct > 0 ? 'var(--w-fg,#e2e8f0)' : 'var(--w-muted,#64748b)') + ';font-weight:600">' + pct + '%</span>' +
                '</div>' +
                '<div style="height:5px;border-radius:999px;background:rgba(255,255,255,.08);overflow:hidden">' +
                  '<div style="height:100%;width:' + pct + '%;border-radius:999px;background:linear-gradient(90deg,#3b82f6,#34d399);transition:width .35s ease"></div>' +
                '</div>' +
              '</div>' +
              '<span class="wis-pill ' + cls + '" style="flex:none">' + (dly > 0 ? dly + 'ms' : '未测') + '</span>' +
            '</div>';
          }).join('') || '<div class="wis-muted">暂无节点组</div>';

          window.__ldmPrevGrp = { ts: nowTs, bytes: grpBytes };
          outEl.querySelectorAll('[data-ov-grp]').forEach(function (r) { r.onclick = function () { navigate('outbound', 'groups'); }; });
        }

        // 10-min Traffic & DNS QPS Sparkline
        var trEl = document.getElementById('ov-trend-body');
        if (trEl) {
          var pts = Array.isArray(trendData.points) ? trendData.points : [];
          var fmtBpsShort = function (bps) {
            if (!bps) return '0 K';
            if (bps >= 1e9) return (bps / 1e9).toFixed(2) + ' Gbps';
            if (bps >= 1e6) return (bps / 1e6).toFixed(1) + ' Mbps';
            return (bps / 1e3).toFixed(0) + ' Kbps';
          };
          if (pts.length >= 2) {
            var W = 1000, H = 86, padL = 66, padR = 54, padT = 8, padB = 10;
            var plotW = W - padL - padR, usableH = H - padT - padB;
            var maxBps = 100000, maxQps = 5;
            pts.forEach(function (p) {
              if (p.down_bps > maxBps) maxBps = p.down_bps;
              if (p.up_bps > maxBps) maxBps = p.up_bps;
              if (p.dns_qps > maxQps) maxQps = p.dns_qps;
            });
            var xAt = function (i) { return padL + (i / (pts.length - 1)) * plotW; };
            var yAt = function (val, maxV) { return padT + usableH - Math.min(1, (val || 0) / maxV) * usableH; };
            var toPath = function (getter, maxV) {
              return pts.map(function (p, i) {
                return (i === 0 ? 'M' : 'L') + xAt(i).toFixed(1) + ',' + yAt(getter(p), maxV).toFixed(1);
              }).join(' ');
            };
            var dPath = toPath(function (p) { return p.down_bps; }, maxBps);
            var uPath = toPath(function (p) { return p.up_bps; }, maxBps);
            var qPath = toPath(function (p) { return p.dns_qps; }, maxQps);
            var dArea = dPath + ' L' + (padL + plotW).toFixed(1) + ',' + (H - padB) + ' L' + padL + ',' + (H - padB) + ' Z';
            var lastP = pts[pts.length - 1];
            var metaEl = document.getElementById('ov-trend-meta');
            var defaultMeta = '当前 ↓ ' + fmtBpsShort(lastP.down_bps) + ' · ↑ ' + fmtBpsShort(lastP.up_bps) + ' · DNS ' + Number(lastP.dns_qps || 0).toFixed(1) + ' qps · 峰值 ↓ ' + fmtBpsShort(maxBps);
            if (metaEl && !trEl.dataset.hovering) metaEl.textContent = defaultMeta;

            var yMid = padT + usableH / 2;
            var yBot = H - padB;
            trEl.innerHTML =
              '<svg id="ov-trend-svg" viewBox="0 0 ' + W + ' ' + H + '" style="width:100%;height:86px;display:block;cursor:crosshair">' +
                '<defs><linearGradient id="tr-dl-g" x1="0" y1="0" x2="0" y2="1">' +
                  '<stop offset="0%" stop-color="#3b82f6" stop-opacity="0.32"/>' +
                  '<stop offset="100%" stop-color="#3b82f6" stop-opacity="0.01"/>' +
                '</linearGradient></defs>' +
                // 水平参考线
                '<line x1="' + padL + '" y1="' + padT + '" x2="' + (W - padR) + '" y2="' + padT + '" stroke="rgba(255,255,255,0.06)" stroke-dasharray="3 4"/>' +
                '<line x1="' + padL + '" y1="' + yMid.toFixed(1) + '" x2="' + (W - padR) + '" y2="' + yMid.toFixed(1) + '" stroke="rgba(255,255,255,0.08)" stroke-dasharray="3 4"/>' +
                '<line x1="' + padL + '" y1="' + yBot + '" x2="' + (W - padR) + '" y2="' + yBot + '" stroke="rgba(255,255,255,0.1)"/>' +
                // 左侧带宽 Y 轴刻度
                '<text x="' + (padL - 6) + '" y="' + (padT + 4) + '" text-anchor="end" fill="#60a5fa" font-size="10.5" font-family="ui-monospace,Menlo,monospace">' + esc(fmtBpsShort(maxBps)) + '</text>' +
                '<text x="' + (padL - 6) + '" y="' + (yMid + 3).toFixed(1) + '" text-anchor="end" fill="#94a3b8" font-size="10" font-family="ui-monospace,Menlo,monospace">' + esc(fmtBpsShort(maxBps / 2)) + '</text>' +
                '<text x="' + (padL - 6) + '" y="' + (yBot + 2) + '" text-anchor="end" fill="#64748b" font-size="10" font-family="ui-monospace,Menlo,monospace">0</text>' +
                // 右侧 DNS QPS Y 轴刻度
                '<text x="' + (W - padR + 6) + '" y="' + (padT + 4) + '" text-anchor="start" fill="#a78bfa" font-size="10.5" font-family="ui-monospace,Menlo,monospace">' + maxQps.toFixed(0) + ' qps</text>' +
                '<text x="' + (W - padR + 6) + '" y="' + (yMid + 3).toFixed(1) + '" text-anchor="start" fill="#94a3b8" font-size="10" font-family="ui-monospace,Menlo,monospace">' + (maxQps / 2).toFixed(0) + '</text>' +
                '<text x="' + (W - padR + 6) + '" y="' + (yBot + 2) + '" text-anchor="start" fill="#64748b" font-size="10" font-family="ui-monospace,Menlo,monospace">0</text>' +
                // 曲线与面积
                '<path d="' + dArea + '" fill="url(#tr-dl-g)"/>' +
                '<path d="' + dPath + '" fill="none" stroke="#3b82f6" stroke-width="2" vector-effect="non-scaling-stroke"/>' +
                '<path d="' + uPath + '" fill="none" stroke="#34d399" stroke-width="1.6" vector-effect="non-scaling-stroke"/>' +
                '<path d="' + qPath + '" fill="none" stroke="#a78bfa" stroke-width="1.5" stroke-dasharray="5 4" vector-effect="non-scaling-stroke"/>' +
                // 悬停准星线与圆点
                '<line id="tr-cursor" x1="0" y1="' + padT + '" x2="0" y2="' + yBot + '" stroke="rgba(255,255,255,0.35)" stroke-dasharray="2 2" style="display:none"/>' +
                '<circle id="tr-dot-d" r="3.5" fill="#3b82f6" stroke="#fff" stroke-width="1" style="display:none"/>' +
                '<circle id="tr-dot-q" r="3" fill="#a78bfa" stroke="#fff" stroke-width="1" style="display:none"/>' +
              '</svg>';

            var svgEl = document.getElementById('ov-trend-svg');
            if (svgEl) {
              svgEl.onmousemove = function (ev) {
                var rc = svgEl.getBoundingClientRect();
                var relX = ((ev.clientX - rc.left) / rc.width) * W;
                var ratio = Math.max(0, Math.min(1, (relX - padL) / plotW));
                var idx = Math.round(ratio * (pts.length - 1));
                var p = pts[idx];
                if (!p) return;
                trEl.dataset.hovering = '1';
                var cx = xAt(idx);
                var cur = document.getElementById('tr-cursor');
                var dd = document.getElementById('tr-dot-d');
                var dq = document.getElementById('tr-dot-q');
                if (cur) { cur.setAttribute('x1', cx); cur.setAttribute('x2', cx); cur.style.display = ''; }
                if (dd) { dd.setAttribute('cx', cx); dd.setAttribute('cy', yAt(p.down_bps, maxBps)); dd.style.display = ''; }
                if (dq) { dq.setAttribute('cx', cx); dq.setAttribute('cy', yAt(p.dns_qps, maxQps)); dq.style.display = ''; }
                if (metaEl) {
                  var dt = new Date((p.ts || 0) * 1000);
                  var tsStr = String(dt.getHours()).padStart(2, '0') + ':' + String(dt.getMinutes()).padStart(2, '0') + ':' + String(dt.getSeconds()).padStart(2, '0');
                  metaEl.textContent = '[' + tsStr + '] ↓ ' + fmtBpsShort(p.down_bps) + ' · ↑ ' + fmtBpsShort(p.up_bps) + ' · DNS ' + Number(p.dns_qps || 0).toFixed(1) + ' qps · ' + (p.conns || 0) + ' 连接';
                }
              };
              svgEl.onmouseleave = function () {
                delete trEl.dataset.hovering;
                ['tr-cursor', 'tr-dot-d', 'tr-dot-q'].forEach(function (id) {
                  var el = document.getElementById(id); if (el) el.style.display = 'none';
                });
                if (metaEl) metaEl.textContent = defaultMeta;
              };
            }
          }
        }

        // Panorama
        var panoEl = document.getElementById('ov-pano-body');
        var coreLabel = (ov.backend && ov.backend.active === 'sing-box') ? 'sing-box' : 'Mihomo';
        var corePill = document.getElementById('ov-pano-core-pill');
        if (corePill) corePill.textContent = 'MosDNS → ' + coreLabel + ' TUN';
        if (panoEl) {
          var filteredConns = connArr.filter(function (c) {
            var leaf = (c.chains && c.chains[0]) || 'DIRECT';
            if (panoFilter === 'proxy') return leaf !== 'DIRECT';
            if (panoFilter === 'direct') return leaf === 'DIRECT';
            return true;
          });
          panoEl.innerHTML = renderPanoramaWidget(
            { connections: filteredConns, downloadTotal: conns.downloadTotal, uploadTotal: conns.uploadTotal },
            dnsStats, dnsLogs, sDown, sUp, panoPaused, coreLabel
          );
          hydratePanoramaSVG(panoEl, panoPaused, sDown + sUp);
        }

        // DNS Audit Rank & Upstreams summary (MosDNS native health + live connection fallback)
        var mosHealthItems = [];
        try {
        var mh = await api('/dns/upstreams-health');
        if (!isViewLoadCurrent(loadToken)) return;
          mosHealthItems = (mh && Array.isArray(mh.items)) ? mh.items : [];
        } catch (_) {}

        var rkEl = document.getElementById('ov-rank-body');
        if (rkEl) {
          var list = Array.isArray(rankData) ? rankData
            : (rankData && (Array.isArray(rankData.items) ? rankData.items
              : (Array.isArray(rankData.ranks) ? rankData.ranks
                : (Array.isArray(rankData.entries) ? rankData.entries
                  : (Array.isArray(rankData.data) ? rankData.data : []))))) || [];
          // Fallback: aggregate live connections / upstream latency when MosDNS runs in silent high-QPS mode
          if (!list.length) {
            if (ovRankDim === 'domain') {
              var hMap = {};
              connArr.forEach(function (c) {
                var m = c.metadata || {};
                var host = m.host || m.sniffHost || '';
                if (host) hMap[host] = (hMap[host] || 0) + 1;
              });
              list = Object.keys(hMap).map(function (k) { return { domain: k, count: hMap[k] }; })
                .sort(function (a, b) { return b.count - a.count; });
            } else if (ovRankDim === 'client') {
              var cMap = {};
              connArr.forEach(function (c) {
                var ip = (c.metadata && c.metadata.sourceIP) || '';
                if (ip) cMap[ip] = (cMap[ip] || 0) + 1;
              });
              list = Object.keys(cMap).map(function (k) { return { client: k, count: cMap[k] }; })
                .sort(function (a, b) { return b.count - a.count; });
            } else if (ovRankDim === 'slowest') {
              list = mosHealthItems.filter(function (x) { return x.enabled && x.ok; })
                .map(function (x) { return { name: (x.label || x.tag) + ' (' + (x.group === 'cn' ? '国内' : '境外') + ')', duration_ms: x.rtt_ms }; })
                .sort(function (a, b) { return b.duration_ms - a.duration_ms; });
            }
          }
          if (list.length) {
            var maxC = Number(list[0].count || list[0].duration_ms || list[0].avg_ms || 1) || 1;
            rkEl.innerHTML = list.slice(0, 5).map(function (it) {
              var name = it.domain || it.query_name || it.client || it.ip || it.name || it.key || '-';
              var dispName = ovRankDim === 'client' ? fmtClientIP(name) : name;
              var val = ovRankDim === 'slowest' ? (Number(it.duration_ms || it.avg_ms || 0).toFixed(1) + ' ms') : ((it.count || 0) + ' 连接');
              var num = Number(it.count || it.duration_ms || it.avg_ms || 0);
              var pct = Math.max(5, Math.round((num / maxC) * 100));
              return '<div class="wis-bar-row" style="cursor:pointer" data-rk-jump="' + esc(name) + '" title="点击查看详情">' +
                '<div class="wis-bar-top"><span class="wis-bar-name wis-mono">' + esc(dispName) + '</span><span class="wis-bar-val">' + esc(val) + '</span></div>' +
                '<div class="wis-bar-track"><div class="wis-bar-fill ' + (ovRankDim === 'slowest' ? 'warn' : '') + '" style="width:' + pct + '%"></div></div>' +
              '</div>';
            }).join('');
            rkEl.querySelectorAll('[data-rk-jump]').forEach(function (row) {
              row.onclick = function () { jumpToDNSLogsWithQuery(row.dataset.rkJump); };
            });
          } else {
            rkEl.innerHTML = '<div class="wis-muted" style="padding:18px 0;text-align:center">暂无活跃连接与排行数据</div>';
          }
        }

        // DNS Upstreams summary (MosDNS live probed latencies)
        var upEl = document.getElementById('ov-up-body');
        if (upEl) {
          var enabledUps = mosHealthItems.filter(function (x) { return x.enabled; });
          if (enabledUps.length) {
            upEl.innerHTML = '<div class="wis-tbl-wrap"><table class="wis-tbl"><thead><tr><th>上游名称</th><th>分组</th><th>实测延迟</th></tr></thead><tbody>' +
              enabledUps.slice(0, 6).map(function (u) {
                var grp = u.group === 'cn'
                  ? '<span class="wis-pill ok" style="font-size:10.5px;padding:1px 6px">国内直连</span>'
                  : '<span class="wis-pill acc" style="font-size:10.5px;padding:1px 6px">境外加密</span>';
                var lat = u.ok
                  ? ('<span class="wis-pill ' + (u.rtt_ms > 280 ? 'warn' : 'ok') + ' wis-mono">' + Number(u.rtt_ms).toFixed(1) + ' ms</span>')
                  : '<span class="wis-pill bad">超时</span>';
                return '<tr><td style="font-weight:500">' + esc(u.label || u.tag) + '</td><td>' + grp + '</td><td>' + lat + '</td></tr>';
              }).join('') +
            '</tbody></table></div>';
          } else {
            upEl.innerHTML = '<div class="wis-muted" style="padding:18px 0;text-align:center">暂无已启用的上游服务器，可点击右上角配置</div>';
          }
        }
      } catch (e) {}
      finally { ovInFlight = false; }
    }

    await refreshOverviewData();
    if (!isViewLoadCurrent(loadToken)) return;
    if (document.getElementById('ov-kpi')) {
      if (connAutoTimer) { clearInterval(connAutoTimer); connAutoTimer = null; }
      connAutoTimer = setInterval(function () {
        if (!document.getElementById('ov-kpi')) {
          if (connAutoTimer) { clearInterval(connAutoTimer); connAutoTimer = null; }
          return;
        }
        refreshOverviewData();
      }, 5000);
    }
  }

  function parseDNSUpstream(entry) {
    var raw = (entry && entry.upstream_attempt) || (entry && entry.origin && entry.origin.upstream_attempt) || '';
    if (!raw && entry && entry.domain_set) raw = entry.domain_set;
    if (!raw) return { label: '未知', kind: 'muted', raw: '' };
    var low = raw.toLowerCase();
    if (low.indexOf('blocked_') === 0) return { label: '拦截特殊类型', kind: 'muted', raw: raw };
    if (low.indexOf('fakeip:') === 0 || low.indexOf('proxy:') === 0 || low.indexOf('mihomo') !== -1 || low.indexOf('foreign') === 0) {
      return { label: 'Fake-IP 代理', kind: 'proxy', raw: raw };
    }
    var clean = raw.replace(/^(domestic|proxy|foreign|foreign_ecs|fakeip):/, '').replace(/#\d+$/, '').replace(/_/g, ' ');
    if (clean === 'learned realip') clean = '国内直连';
    if (clean === 'cache main') clean = '本地缓存';
    return { label: clean || raw, kind: 'direct', raw: raw };
  }

  function ensurePanoStyles() {
    if (document.getElementById('wb-pano-style')) return;
    var st = document.createElement('style');
    st.id = 'wb-pano-style';
    st.textContent =
      '.wb-pano-wrap{display:flex;flex-direction:column;gap:8px}' +
      '.wb-pano-ratio{display:flex;align-items:center;gap:10px;flex-wrap:wrap;padding:6px 12px;border-radius:10px;background:rgba(255,255,255,.04);border:1px solid rgba(255,255,255,.08);font-size:11.5px}' +
      '.wb-pano-legend{display:flex;align-items:center;gap:14px;flex-wrap:wrap;font-weight:600}' +
      '.wb-pano-legend span{display:inline-flex;align-items:center;gap:6px}' +
      '.wb-pdot{width:8px;height:8px;border-radius:50%;display:inline-block}' +
      '.wb-pdot.ok{background:#34d399;box-shadow:0 0 8px rgba(52,211,153,.55)}' +
      '.wb-pdot.warn{background:#60a5fa;box-shadow:0 0 8px rgba(96,165,250,.55)}' +
      '.wb-pano-rbar{flex:1;min-width:120px;height:7px;border-radius:999px;background:rgba(255,255,255,.08);overflow:hidden;display:flex;gap:2px}' +
      '.wb-pano-rbar i{display:block;height:100%;transition:width .3s ease}' +
      '.wb-pano-rbar i.ok{background:linear-gradient(90deg,#10b981,#34d399)}' +
      '.wb-pano-rbar i.warn{background:linear-gradient(90deg,#3b82f6,#818cf8)}' +
      '.wb-pano-stage{position:relative;border-radius:12px;background:rgba(9,14,28,.55);border:1px solid rgba(255,255,255,.08);padding:10px 12px;overflow:hidden}' +
      '.wb-pano-svg{position:absolute;inset:0;width:100%;height:100%;pointer-events:none;z-index:1}' +
      '.wb-pano-link{fill:none;stroke-linecap:round;transition:opacity .18s,stroke-width .18s}' +
      '.wb-pano-grid{position:relative;z-index:2;display:grid;grid-template-columns:minmax(185px,1fr) minmax(235px,1.1fr) minmax(205px,1.1fr);column-gap:42px;row-gap:8px;align-items:center}' +
      '.wb-pano-col{display:flex;flex-direction:column;gap:6px;min-width:0}' +
      '.wb-pano-col-hd{font-size:10.5px;font-weight:700;letter-spacing:.4px;color:var(--w-muted,#94a3b8);display:flex;justify-content:space-between;align-items:center;padding:0 2px 1px}' +
      '.wb-pano-chamber{padding:9px;border-radius:11px;background:rgba(15,23,42,.62);border:1px solid rgba(96,165,250,.22);display:flex;flex-direction:column;gap:7px;box-shadow:inset 0 1px 0 rgba(255,255,255,.05)}' +
      '.wb-pano-item{padding:6px 10px;border-radius:9px;background:rgba(255,255,255,.045);border:1px solid rgba(255,255,255,.09);cursor:pointer;transition:all .16s ease;min-width:0}' +
      '.wb-pano-item:hover,.wb-pano-item.is-hi{background:rgba(96,165,250,.13);border-color:rgba(96,165,250,.48);transform:translateY(-1px)}' +
      '.wb-pano-item.is-dim{opacity:.24}' +
      '.wb-pano-itop{display:flex;justify-content:space-between;align-items:center;gap:8px;font-size:12px;font-weight:600}' +
      '.wb-pano-iname{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}' +
      '.wb-pano-isub{display:flex;justify-content:space-between;align-items:center;gap:6px;margin-top:3px;font-size:11px;color:var(--w-muted,#94a3b8)}' +
      '.wb-dev-bar{margin-top:6px;height:4px;border-radius:999px;background:rgba(255,255,255,.08);overflow:hidden;display:flex;gap:1px}' +
      '.wb-dev-bar i{display:block;height:100%}' +
      '.wb-dev-bar i.ok{background:#34d399}' +
      '.wb-dev-bar i.warn{background:#60a5fa}' +
      '@media(max-width:820px),(max-width:1024px) and (orientation:portrait){.wb-pano-grid{grid-template-columns:1fr;gap:14px}.wb-pano-svg{display:none}}' +
      'html[data-wis-mobile="1"] .wb-pano-grid{grid-template-columns:1fr;gap:14px}' +
      'html[data-wis-mobile="1"] .wb-pano-svg{display:none}';
    document.head.appendChild(st);
  }

  function renderPanoramaWidget(connsData, dnsStats, dnsLogs, speedDown, speedUp, paused, coreLabel) {
    ensurePanoStyles();
    var conns = connsData.connections || [];
    var cliInfo = {}, nodeInfo = {}, proxyCnt = 0, directCnt = 0;

    conns.forEach(function (c) {
      var m = c.metadata || {};
      var ip = m.sourceIP || '未知设备';
      var leaf = (c.chains && c.chains[0]) || 'DIRECT';
      var isDirect = (leaf === 'DIRECT');
      var bytes = (c.download || 0) + (c.upload || 0);

      if (isDirect) directCnt++; else proxyCnt++;

      if (!cliInfo[ip]) cliInfo[ip] = { ip: ip, total: 0, direct: 0, proxy: 0, bytes: 0 };
      cliInfo[ip].total++;
      cliInfo[ip].bytes += bytes;
      if (isDirect) cliInfo[ip].direct++; else cliInfo[ip].proxy++;

      if (!nodeInfo[leaf]) nodeInfo[leaf] = { key: leaf, label: fmtTarget(leaf), isDirect: isDirect, count: 0, bytes: 0 };
      nodeInfo[leaf].count++;
      nodeInfo[leaf].bytes += bytes;
    });

    var tot = proxyCnt + directCnt;
    var directPct = tot ? Math.round((directCnt / tot) * 100) : 0;
    var proxyPct = tot ? (100 - directPct) : 0;

    var devices = Object.keys(cliInfo).map(function (k) { return cliInfo[k]; })
      .sort(function (a, b) { return b.total - a.total || b.bytes - a.bytes; }).slice(0, 4);
    var dests = Object.keys(nodeInfo).map(function (k) { return nodeInfo[k]; })
      .sort(function (a, b) { return b.count - a.count || b.bytes - a.bytes; }).slice(0, 4);

    var dnsTot = ((dnsStats && dnsStats.total_queries) || 0).toLocaleString();

    var ratioHtml =
      '<div class="wb-pano-ratio">' +
        '<div class="wb-pano-legend">' +
          '<span><i class="wb-pdot ok"></i>国内直连 ' + directPct + '%</span>' +
          '<span><i class="wb-pdot warn"></i>国外代理 ' + proxyPct + '%</span>' +
        '</div>' +
        '<div class="wb-pano-rbar">' +
          '<i class="ok" style="width:' + directPct + '%"></i>' +
          '<i class="warn" style="width:' + proxyPct + '%"></i>' +
        '</div>' +
        '<span class="wis-mono wis-muted" style="font-size:11.5px">' + tot + ' 连接 · ↓ ' + fmtBytes(speedDown) + '/s · ↑ ' + fmtBytes(speedUp) + '/s · DNS ' + dnsTot + '</span>' +
      '</div>';

    if (!tot) {
      return '<div class="wb-pano-wrap">' + ratioHtml +
        '<div class="wis-muted" style="text-align:center;padding:24px 0">当前筛选条件下暂无活跃连接，等待局域网流量…</div></div>';
    }

    var devHtml = devices.map(function (d, idx) {
      var dp = d.total ? Math.round((d.direct / d.total) * 100) : 0;
      var pp = 100 - dp;
      return '<div class="wb-pano-item" data-pnode="dev-' + idx + '" data-direct="' + d.direct + '" data-proxy="' + d.proxy + '" data-ip="' + esc(d.ip) + '">' +
        '<div class="wb-pano-itop"><span class="wb-pano-iname wis-mono">' + esc(d.ip) + '</span><span class="wis-pill">' + d.total + '</span></div>' +
        '<div class="wb-pano-isub"><span>直连 ' + d.direct + ' · 代理 ' + d.proxy + '</span><span class="wis-mono">' + fmtBytes(d.bytes) + '</span></div>' +
        '<div class="wb-dev-bar"><i class="ok" style="width:' + dp + '%"></i><i class="warn" style="width:' + pp + '%"></i></div>' +
      '</div>';
    }).join('');

    var laneHtml =
      '<div class="wb-pano-chamber">' +
        '<div class="wb-pano-col-hd"><span>⚡ ' + esc(coreLabel || 'Mihomo') + ' 分流核心</span><span class="wis-mono">MTU 9000</span></div>' +
        (directCnt > 0 ? (
          '<div class="wb-pano-item" data-pnode="lane-direct" data-lane="direct">' +
            '<div class="wb-pano-itop"><span><i class="wb-pdot ok" style="margin-right:6px"></i>国内直连通道</span><span class="wis-pill ok">' + directCnt + '</span></div>' +
            '<div class="wb-pano-isub"><span>MosDNS 真实 IP 直出</span><span>' + directPct + '%</span></div>' +
          '</div>'
        ) : '') +
        (proxyCnt > 0 ? (
          '<div class="wb-pano-item" data-pnode="lane-proxy" data-lane="proxy">' +
            '<div class="wb-pano-itop"><span><i class="wb-pdot warn" style="margin-right:6px"></i>国外代理通道</span><span class="wis-pill acc">' + proxyCnt + '</span></div>' +
            '<div class="wb-pano-isub"><span>Fake-IP → ' + esc(coreLabel || 'Mihomo') + ' TUN</span><span class="wis-mono">↓ ' + fmtBytes(speedDown) + '/s</span></div>' +
          '</div>'
        ) : '') +
      '</div>';

    var destHtml = dests.map(function (n, idx) {
      var dotCls = n.isDirect ? 'ok' : 'warn';
      var pillCls = n.isDirect ? 'ok' : 'acc';
      return '<div class="wb-pano-item" data-pnode="dest-' + idx + '" data-lane="' + (n.isDirect ? 'direct' : 'proxy') + '">' +
        '<div class="wb-pano-itop"><span class="wb-pano-iname"><i class="wb-pdot ' + dotCls + '" style="margin-right:6px"></i>' + esc(n.label) + '</span><span class="wis-pill ' + pillCls + '">×' + n.count + '</span></div>' +
        '<div class="wb-pano-isub"><span>' + (n.isDirect ? '本地宽带直出' : '代理节点落地') + '</span><span class="wis-mono">' + fmtBytes(n.bytes) + '</span></div>' +
      '</div>';
    }).join('');

    return '<div class="wb-pano-wrap">' +
      ratioHtml +
      '<div class="wb-pano-stage">' +
        '<svg class="wb-pano-svg" aria-hidden="true"></svg>' +
        '<div class="wb-pano-grid">' +
          '<div class="wb-pano-col"><div class="wb-pano-col-hd"><span>💻 局域网设备</span><span>' + Object.keys(cliInfo).length + ' 活跃</span></div>' + devHtml + '</div>' +
          '<div class="wb-pano-col">' + laneHtml + '</div>' +
          '<div class="wb-pano-col"><div class="wb-pano-col-hd"><span>🌍 分流出口</span><span>' + Object.keys(nodeInfo).length + ' 节点</span></div>' + destHtml + '</div>' +
        '</div>' +
      '</div>' +
    '</div>';
  }

  function hydratePanoramaSVG(container, paused, totalSpeed) {
    if (!container) return;
    requestAnimationFrame(function () {
      var stage = container.querySelector('.wb-pano-stage');
      var svg = container.querySelector('.wb-pano-svg');
      if (!stage || !svg) return;
      var sr = stage.getBoundingClientRect();
      if (!sr.width || !sr.height) return;

      svg.setAttribute('viewBox', '0 0 ' + Math.round(sr.width) + ' ' + Math.round(sr.height));
      var pt = function (el, side) {
        var r = el.getBoundingClientRect();
        return {
          x: (side === 'right' ? r.right : r.left) - sr.left,
          y: r.top + r.height / 2 - sr.top
        };
      };
      var bez = function (a, b) {
        var dx = Math.max(24, (b.x - a.x) * 0.52);
        return 'M' + a.x.toFixed(1) + ',' + a.y.toFixed(1) +
          ' C' + (a.x + dx).toFixed(1) + ',' + a.y.toFixed(1) +
          ' ' + (b.x - dx).toFixed(1) + ',' + b.y.toFixed(1) +
          ' ' + b.x.toFixed(1) + ',' + b.y.toFixed(1);
      };

      var laneDirect = stage.querySelector('[data-pnode="lane-direct"]');
      var laneProxy = stage.querySelector('[data-pnode="lane-proxy"]');
      var devs = Array.from(stage.querySelectorAll('[data-pnode^="dev-"]'));
      var dests = Array.from(stage.querySelectorAll('[data-pnode^="dest-"]'));

      var links = [];
      devs.forEach(function (el) {
        var id = el.dataset.pnode;
        var dc = Number(el.dataset.direct) || 0;
        var pc = Number(el.dataset.proxy) || 0;
        if (dc > 0 && laneDirect) {
          links.push({ from: id, to: 'lane-direct', d: bez(pt(el, 'right'), pt(laneDirect, 'left')), color: '#34d399', w: Math.min(4.2, 1.5 + Math.log2(dc + 1) * 0.7), dur: paused ? '' : ((totalSpeed > 2e5 ? 1.5 : 2.4) + (dc % 3) * 0.25) + 's' });
        }
        if (pc > 0 && laneProxy) {
          links.push({ from: id, to: 'lane-proxy', d: bez(pt(el, 'right'), pt(laneProxy, 'left')), color: '#60a5fa', w: Math.min(4.2, 1.5 + Math.log2(pc + 1) * 0.7), dur: paused ? '' : ((totalSpeed > 2e5 ? 1.2 : 2.1) + (pc % 3) * 0.22) + 's' });
        }
      });

      dests.forEach(function (el) {
        var id = el.dataset.pnode;
        var isD = el.dataset.lane === 'direct';
        var src = isD ? laneDirect : laneProxy;
        if (!src) return;
        links.push({
          from: isD ? 'lane-direct' : 'lane-proxy',
          to: id,
          d: bez(pt(src, 'right'), pt(el, 'left')),
          color: isD ? '#34d399' : '#818cf8',
          w: 2.2,
          dur: paused ? '' : (totalSpeed > 2e5 ? '1.25s' : '2.15s')
        });
      });

      var pathHtml = links.map(function (l, i) {
        return '<path class="wb-pano-link" data-from="' + l.from + '" data-to="' + l.to + '" d="' + l.d + '" stroke="' + l.color + '" stroke-width="' + l.w.toFixed(1) + '" opacity="0.52"/>';
      }).join('');

      var dotHtml = paused ? '' : links.map(function (l) {
        return '<circle r="3.1" fill="' + l.color + '" data-from="' + l.from + '" data-to="' + l.to + '" opacity="0.95"><animateMotion dur="' + l.dur + '" repeatCount="indefinite" path="' + l.d + '"/></circle>';
      }).join('');

      svg.innerHTML = '<g>' + pathHtml + '</g><g>' + dotHtml + '</g>';

      // 悬停联动高亮整条流向路径
      var allItems = Array.from(stage.querySelectorAll('.wb-pano-item'));
      var allLinks = Array.from(svg.querySelectorAll('.wb-pano-link, circle'));
      var setHover = function (activeId) {
        if (!activeId) {
          allItems.forEach(function (it) { it.classList.remove('is-hi', 'is-dim'); });
          allLinks.forEach(function (el) { el.style.opacity = el.tagName === 'circle' ? '0.95' : '0.52'; });
          return;
        }
        var rel = {};
        rel[activeId] = true;
        links.forEach(function (l) {
          if (l.from === activeId) rel[l.to] = true;
          if (l.to === activeId) rel[l.from] = true;
        });
        // 二跳贯通（悬停设备时同时高亮对应的最终出口，悬停出口时高亮对应设备）
        links.forEach(function (l) {
          if (rel[l.from] && l.from.indexOf('lane-') === 0) rel[l.to] = true;
          if (rel[l.to] && l.to.indexOf('lane-') === 0) rel[l.from] = true;
        });
        allItems.forEach(function (it) {
          var hit = !!rel[it.dataset.pnode];
          it.classList.toggle('is-hi', hit);
          it.classList.toggle('is-dim', !hit);
        });
        allLinks.forEach(function (el) {
          var hit = !!(rel[el.getAttribute('data-from')] && rel[el.getAttribute('data-to')]);
          el.style.opacity = hit ? (el.tagName === 'circle' ? '1' : '0.92') : '0.08';
        });
      };

      allItems.forEach(function (it) {
        it.onmouseenter = function () { setHover(it.dataset.pnode); };
        it.onmouseleave = function () { setHover(''); };
      });
    });
  }

  function jumpToDNSLogsWithQuery(kw) {
    closeModal();
    navigate('monitor', 'dns-logs');
    if (!kw || kw === '-') return;
    var tries = 0;
    var fill = function () {
      tries++;
      var native = document.getElementById('page-logs') || document.querySelector('[data-page="logs"]') || document;
      var inp = native.querySelector('input[type="search"], input[placeholder*="搜"], input[placeholder*="过滤"], input[placeholder*="域"], input[placeholder*="IP"], input.search-input');
      if (inp) {
        inp.value = kw;
        inp.dispatchEvent(new Event('input', { bubbles: true }));
        inp.dispatchEvent(new Event('change', { bubbles: true }));
        inp.focus();
        toast('已定位到 DNS 日志并筛选：' + kw, 'ok');
        return;
      }
      if (tries < 12) setTimeout(fill, 150);
    };
    setTimeout(fill, 180);
  }

  function openFullDNSRankModal(initDim) {
    var dim = initDim || 'domain';
    var topN = 15;
    var bodyHtml =
      '<div class="wis-row" style="justify-content:space-between;flex-wrap:wrap;gap:8px;margin-bottom:12px">' +
        '<div class="wis-tabs" id="frk-dims">' +
          '<button type="button" class="wis-tab" data-fdim="domain">热门域名</button>' +
          '<button type="button" class="wis-tab" data-fdim="client">设备</button>' +
          '<button type="button" class="wis-tab" data-fdim="category">分类</button>' +
          '<button type="button" class="wis-tab" data-fdim="slowest">最慢</button>' +
        '</div>' +
        '<div class="wis-tabs" id="frk-tops">' +
          '<button type="button" class="wis-tab" data-ftop="15">Top 15</button>' +
          '<button type="button" class="wis-tab" data-ftop="30">Top 30</button>' +
          '<button type="button" class="wis-tab" data-ftop="50">Top 50</button>' +
        '</div>' +
      '</div>' +
      '<div id="frk-list" style="max-height:56vh;overflow:auto"><div class="wis-muted">加载完整排行中…</div></div>' +
      '<div id="frk-summary" class="wis-row" style="justify-content:space-between;margin-top:10px;padding-top:10px;border-top:1px solid var(--border);font-size:12px;color:var(--muted)"></div>';

    var modal = openModal('📊 DNS 审计完整排行', bodyHtml, '<button type="button" class="wis-btn" id="frk-close">关闭</button>');
    if (!modal) return;
    var cl = document.getElementById('frk-close');
    if (cl) cl.onclick = closeModal;

    var syncTabs = function () {
      modal.querySelectorAll('[data-fdim]').forEach(function (b) { b.classList.toggle('on', b.dataset.fdim === dim); });
      modal.querySelectorAll('[data-ftop]').forEach(function (b) { b.classList.toggle('on', Number(b.dataset.ftop) === topN); });
    };

    var loadRank = async function () {
      syncTabs();
      var box = document.getElementById('frk-list');
      if (!box) return;
      box.innerHTML = '<div class="wis-muted" style="padding:18px 0;text-align:center">正在加载 Top ' + topN + '…</div>';
      try {
        var rows = [];
        if (dim === 'category') {
          var ent = await dnsApi('/querylog/entries?limit=500');
          var logs = (ent && ent.logs) || [];
          var catMap = {};
          logs.forEach(function (e) {
            var u = parseDNSUpstream(e);
            var label = u.label || (e.cache ? '缓存命中' : '其他');
            catMap[label] = (catMap[label] || 0) + 1;
          });
          rows = Object.keys(catMap).map(function (k) { return { name: k, val: catMap[k], label: catMap[k] + ' 次', jump: '' }; })
            .sort(function (a, b) { return b.val - a.val; }).slice(0, topN);
        } else {
          var rd = await dnsApi('/querylog/rank/' + dim + '?limit=' + topN);
          var arr = Array.isArray(rd) ? rd : (rd && (rd.items || rd.ranks || rd.entries || rd.data)) || [];
          rows = arr.slice(0, topN).map(function (it) {
            var name = it.domain || it.query_name || it.client || it.ip || it.name || it.key || '-';
            var sub = (dim === 'slowest' && it.client_ip) ? (' · ' + it.client_ip) : '';
            var num = Number(dim === 'slowest' ? (it.duration_ms || it.avg_ms || 0) : (it.count || 0));
            return {
              name: name,
              sub: sub,
              val: num,
              label: dim === 'slowest' ? (num.toFixed(1) + ' ms') : (num + ' 次'),
              jump: name
            };
          });
        }
        var sumEl = document.getElementById('frk-summary');
        if (!rows.length) {
          box.innerHTML = '<div class="wis-muted" style="padding:20px 0;text-align:center">暂无该维度排行数据</div>';
          if (sumEl) sumEl.innerHTML = '';
          return;
        }
        var maxV = rows[0].val || 1;
        box.innerHTML = rows.map(function (r, i) {
          var pct = Math.max(4, Math.round((r.val / maxV) * 100));
          var clickable = !!r.jump;
          return '<div class="wis-bar-row" style="' + (clickable ? 'cursor:pointer' : '') + '" ' + (clickable ? ('data-frk-jump="' + esc(r.jump) + '" title="点击直达 DNS 日志"') : '') + '>' +
            '<div class="wis-bar-top">' +
              '<span class="wis-bar-name wis-mono"><span class="wis-muted" style="display:inline-block;width:24px">#' + (i + 1) + '</span>' + esc(r.name) + (r.sub ? '<span class="wis-muted" style="font-size:11px">' + esc(r.sub) + '</span>' : '') + '</span>' +
              '<span class="wis-bar-val">' + esc(r.label) + (clickable ? ' ↗' : '') + '</span>' +
            '</div>' +
            '<div class="wis-bar-track"><div class="wis-bar-fill ' + (dim === 'slowest' ? 'warn' : (dim === 'category' ? 'ok' : '')) + '" style="width:' + pct + '%"></div></div>' +
          '</div>';
        }).join('');
        box.querySelectorAll('[data-frk-jump]').forEach(function (el) {
          el.onclick = function () { jumpToDNSLogsWithQuery(el.dataset.frkJump); };
        });
        if (sumEl) {
          if (dim === 'slowest') {
            var over300 = rows.filter(function (r) { return r.val >= 300; }).length;
            var avgMs = rows.reduce(function (s, r) { return s + r.val; }, 0) / rows.length;
            sumEl.innerHTML = '<span>展示 ' + rows.length + ' 条最慢查询（上限 Top ' + topN + '）</span>' +
              '<span class="wis-mono">峰值 ' + rows[0].val.toFixed(1) + ' ms · 均值 ' + avgMs.toFixed(1) + ' ms · ≥300ms ' + over300 + ' 条</span>';
          } else {
            var sumCnt = rows.reduce(function (s, r) { return s + r.val; }, 0);
            var stRes = await dnsApi('/querylog/stats').catch(function () { return null; });
            var totQ = (stRes && stRes.total_queries) || 0;
            var shareTxt = (totQ > 0 && dim !== 'category') ? (' · 占总查询 ' + ((sumCnt / totQ) * 100).toFixed(1) + '%') : '';
            sumEl.innerHTML = '<span>当前展示 Top ' + rows.length + '（请求上限 ' + topN + '）</span>' +
              '<span class="wis-mono">合计 ' + sumCnt.toLocaleString() + ' 次' + shareTxt + '</span>';
          }
        }
      } catch (e) {
        box.innerHTML = '<div class="wis-alert bad">加载排行失败：' + esc(e.message || e) + '</div>';
      }
    };

    modal.querySelectorAll('[data-fdim]').forEach(function (b) {
      b.onclick = function () { dim = b.dataset.fdim; loadRank(); };
    });
    modal.querySelectorAll('[data-ftop]').forEach(function (b) {
      b.onclick = function () { topN = Number(b.dataset.ftop) || 15; loadRank(); };
    });
    loadRank();
  }

  /* ==========================================================================
   * 8. Monitor -> Real-time Connections (Detail Modal & Multi-Filters)
   * ========================================================================== */
  async function loadConnectionsPage() {
    var root = document.getElementById('wis-custom-view');
    if (!root) return;
    var loadToken = beginViewLoad();
    ensureROSDevMap(false);
    stopTimers();
    root.innerHTML =
      '<div class="wis-card">' +
        '<div class="wis-card-hd">' +
          '<div class="wis-card-t" id="c-title">实时连接</div>' +
          '<div class="wis-row">' +
            '<input class="wis-inp" id="c-q" style="min-width:210px" placeholder="搜索主机、设备、规则、出口…" />' +
            '<button type="button" class="wis-btn sm ' + (connRegexMode ? 'pri' : '') + '" id="c-re" title="切换正则匹配">正则</button>' +
            '<select class="wis-sel" id="c-proto"><option value="">全部协议</option><option value="tcp">TCP</option><option value="udp">UDP</option></select>' +
            '<select class="wis-sel" id="c-cli"><option value="">全部客户端</option></select>' +
            '<button type="button" class="wis-btn sm" id="c-hostmode">' + (connShowIP ? '显示 IP' : '显示域名') + '</button>' +
            '<button type="button" class="wis-btn sm ' + (connViewPaused ? 'pri' : '') + '" id="c-pause">' + (connViewPaused ? '继续' : '暂停') + '</button>' +
            '<button type="button" class="wis-btn sm danger" id="c-closeall">全部关闭</button>' +
          '</div>' +
        '</div>' +
        '<div class="wis-tbl-wrap"><table class="wis-tbl">' +
          '<thead><tr><th>目标主机与客户端</th><th>协议</th><th>规则与出口链</th><th>DNS 溯源</th><th>累计 ↓ / ↑</th><th>操作</th></tr></thead>' +
          '<tbody id="c-tbody"><tr><td colspan="6" class="wis-muted" style="text-align:center">加载活跃连接中…</td></tr></tbody>' +
        '</table></div>' +
        '<div class="wis-row" id="c-pager" style="justify-content:space-between;margin-top:10px;flex-wrap:wrap">' +
          '<span class="wis-muted" id="c-page-info"></span>' +
          '<div class="wis-row">' +
            '<select class="wis-sel" id="c-psize">' +
              '<option value="50"' + (connPageSize === 50 ? ' selected' : '') + '>每页 50 条</option>' +
              '<option value="100"' + (connPageSize === 100 ? ' selected' : '') + '>每页 100 条</option>' +
              '<option value="200"' + (connPageSize === 200 ? ' selected' : '') + '>每页 200 条</option>' +
              '<option value="0"' + (connPageSize === 0 ? ' selected' : '') + '>显示全部</option>' +
            '</select>' +
            '<button type="button" class="wis-btn sm" id="c-prev">上一页</button>' +
            '<button type="button" class="wis-btn sm" id="c-next">下一页</button>' +
          '</div>' +
        '</div>' +
      '</div>';

    var connInFlight = false;
    var connRenderQueued = false;
    var renderRows = async function () {
      if (curSection !== 'monitor' || curTab !== 'connections' || connViewPaused || document.hidden) return;
      if (connInFlight) { connRenderQueued = true; return; }
      connInFlight = true;
      try {
        var res = await Promise.all([api('/connections'), dnsApi('/querylog/entries?limit=200')]);
        if (!isViewLoadCurrent(loadToken) || curSection !== 'monitor' || curTab !== 'connections') return;
        var cData = res[0] || {};
        latestConns = cData;
        var dnsLogs = (res[1] && res[1].logs) || [];
        var domainDNS = {};
        dnsLogs.forEach(function (e) {
          var dom = String(e.query_name || '').toLowerCase().replace(/\.$/, '');
          if (!dom || domainDNS[dom]) return;
          var u = parseDNSUpstream(e);
          domainDNS[dom] = { label: u.label, kind: u.kind, cache: !!e.cache, ms: e.duration_ms };
        });

        var conns = cData.connections || [];
        var cliSel = document.getElementById('c-cli');
        if (cliSel) {
          var prevCli = cliSel.value;
          var clis = Array.from(new Set(conns.map(function (c) { return c.metadata && c.metadata.sourceIP; }).filter(Boolean))).sort();
          cliSel.innerHTML = '<option value="">全部客户端 (' + clis.length + ')</option>' + clis.map(function (ip) {
            return '<option value="' + esc(ip) + '" ' + (prevCli === ip ? 'selected' : '') + '>' + esc(ip) + '</option>';
          }).join('');
        }

        var q = (document.getElementById('c-q').value || '').trim();
        var proto = document.getElementById('c-proto').value;
        var cliF = cliSel ? cliSel.value : '';
        var reObj = null;
        if (q && connRegexMode) { try { reObj = new RegExp(q, 'i'); } catch (e) {} }

        var matchQuery = function (text, rawQ) {
          if (!rawQ) return true;
          if (reObj) return reObj.test(text);
          // 完整 IPv4（如 192.168.0.5）采用边界精确匹配，防止误匹配 .50/.52/.53；残缺网段仍支持模糊搜索
          if (/^\d{1,3}(\.\d{1,3}){3}$/.test(rawQ)) {
            var ipRe = new RegExp('(^|[^\\d.])' + rawQ.replace(/\./g, '\\.') + '([^\\d.]|$)');
            return ipRe.test(text);
          }
          return text.toLowerCase().indexOf(rawQ.toLowerCase()) !== -1;
        };

        var list = conns.filter(function (c) {
          var m = c.metadata || {};
          if (proto && String(m.network || '').toLowerCase() !== proto) return false;
          if (cliF && m.sourceIP !== cliF) return false;
          if (!q) return true;
          var text = (m.host || '') + ' ' + (m.destinationIP || '') + ' ' + (m.sourceIP || '') + ' ' + (c.rule || '') + ' ' + (c.rulePayload || '') + ' ' + (c.chains || []).join(' ');
          return matchQuery(text, q);
        });

        var pageSize = Number(connPageSize) || 0;
        var totalPages = pageSize > 0 ? Math.max(1, Math.ceil(list.length / pageSize)) : 1;
        if (connPage < 1) connPage = 1;
        if (connPage > totalPages) connPage = totalPages;
        var startIdx = pageSize > 0 ? (connPage - 1) * pageSize : 0;
        var pageItems = pageSize > 0 ? list.slice(startIdx, startIdx + pageSize) : list;

        var titleEl = document.getElementById('c-title');
        if (titleEl) titleEl.textContent = '实时连接（匹配 ' + list.length + ' / 全部 ' + conns.length + ' 条）';
        var tbody = document.getElementById('c-tbody');
        if (!tbody) return;
        tbody.innerHTML = pageItems.map(function (c) {
          var m = c.metadata || {};
          var hostMain = connShowIP ? (m.destinationIP || m.host || '-') : (m.host || m.destinationIP || '-');
          var domKey = String(m.host || '').toLowerCase().replace(/\.$/, '');
          var di = domainDNS[domKey];
          var dnsHtml = di ? ('<span class="wis-pill ' + (di.kind === 'proxy' ? 'acc' : (di.kind === 'direct' ? 'ok' : '')) + '">' + esc(di.label) + (di.cache ? ' · 缓存' : '') + '</span>') : '<span class="wis-muted">' + (m.host ? '缓存/早期' : '直连 IP') + '</span>';
          var chain = (c.chains || []).slice().reverse().map(fmtTarget).join(' → ');
          return '<tr class="clickable" data-c-detail="' + esc(c.id) + '">' +
            '<td><div class="wis-mono" style="font-weight:700">' + esc(hostMain) + ':' + esc(m.destinationPort || '') + '</div><div class="wis-muted" style="font-size:11.5px">' + esc(fmtClientIP(m.sourceIP)) + '</div></td>' +
            '<td><span class="wis-pill">' + esc(String(m.network || 'tcp').toUpperCase()) + '</span></td>' +
            '<td><div style="font-weight:600">' + esc(chain) + '</div><div class="wis-muted" style="font-size:11.5px">' + esc((c.rule || '') + (c.rulePayload ? ':' + c.rulePayload : '')) + '</div></td>' +
            '<td>' + dnsHtml + '</td>' +
            '<td class="wis-mono wis-tnum">↓' + fmtBytes(c.download) + '<div class="wis-muted" style="font-size:11.5px">↑' + fmtBytes(c.upload) + '</div></td>' +
            '<td><button type="button" class="wis-btn sm danger" data-c-kill="' + esc(c.id) + '">断开</button></td>' +
          '</tr>';
        }).join('') || '<tr><td colspan="6" class="wis-muted" style="text-align:center;padding:24px">没有符合筛选条件的活跃连接</td></tr>';

        tbody.querySelectorAll('[data-c-kill]').forEach(function (b) {
          b.onclick = async function (e) {
            e.stopPropagation();
            await api('/connections/' + encodeURIComponent(b.dataset.cKill), { method: 'DELETE' });
            renderRows();
          };
        });
        tbody.querySelectorAll('[data-c-detail]').forEach(function (tr) {
          tr.onclick = function () {
            var item = list.find(function (x) { return x.id === tr.dataset.cDetail; });
            if (item) openConnDetailModal(item);
          };
        });
        var pageInfo = document.getElementById('c-page-info');
        if (pageInfo) {
          pageInfo.textContent = list.length
            ? ('显示第 ' + (startIdx + 1) + '–' + (startIdx + pageItems.length) + ' 条 / 匹配 ' + list.length + ' 条 / 全部 ' + conns.length + ' 条')
            : '没有匹配的连接';
        }
        var prevBtn = document.getElementById('c-prev');
        var nextBtn = document.getElementById('c-next');
        if (prevBtn) prevBtn.disabled = connPage <= 1;
        if (nextBtn) nextBtn.disabled = connPage >= totalPages;
      } catch (e) {}
      finally {
        connInFlight = false;
        if (connRenderQueued) {
          connRenderQueued = false;
          if (isViewLoadCurrent(loadToken) && curSection === 'monitor' && curTab === 'connections' && !connViewPaused && !document.hidden) {
            setTimeout(renderRows, 0);
          }
        }
      }
    };

    var resetPageRender = function () { connPage = 1; renderRows(); };
    document.getElementById('c-q').oninput = resetPageRender;
    document.getElementById('c-proto').onchange = resetPageRender;
    document.getElementById('c-cli').onchange = resetPageRender;
    document.getElementById('c-psize').onchange = function () { connPageSize = Number(this.value) || 0; connPage = 1; renderRows(); };
    document.getElementById('c-prev').onclick = function () { if (connPage > 1) { connPage -= 1; renderRows(); } };
    document.getElementById('c-next').onclick = function () { connPage += 1; renderRows(); };
    document.getElementById('c-re').onclick = function () { connRegexMode = !connRegexMode; this.classList.toggle('pri', connRegexMode); resetPageRender(); };
    document.getElementById('c-hostmode').onclick = function () { connShowIP = !connShowIP; this.textContent = connShowIP ? '显示 IP' : '显示域名'; renderRows(); };
    document.getElementById('c-pause').onclick = function () { connViewPaused = !connViewPaused; this.textContent = connViewPaused ? '继续' : '暂停'; this.classList.toggle('pri', connViewPaused); if (!connViewPaused) renderRows(); };
    document.getElementById('c-closeall').onclick = async function () {
      if (!confirm('确认断开全部活跃连接？')) return;
      await api('/connections', { method: 'DELETE' });
      toast('已关闭全部连接');
      renderRows();
    };
    await renderRows();
    if (!isViewLoadCurrent(loadToken)) return;
    if (curSection === 'monitor' && curTab === 'connections') connAutoTimer = setInterval(renderRows, 3000);
  }

  function openConnDetailModal(c) {
    var m = c.metadata || {};
    var host = m.host || m.destinationIP || '-';
    var html =
      '<div style="display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:10px;margin-bottom:12px">' +
        '<div class="wis-tile"><div class="wis-muted">客户端</div><div class="wis-mono" style="font-weight:700;margin-top:3px">' + esc((m.sourceIP || '-') + ':' + (m.sourcePort || '')) + '</div></div>' +
        '<div class="wis-tile"><div class="wis-muted">协议与类型</div><div class="wis-mono" style="font-weight:700;margin-top:3px">' + esc(String(m.network || '').toUpperCase() + ' · ' + (m.type || 'TUN')) + '</div></div>' +
        '<div class="wis-tile" style="grid-column:span 2"><div class="wis-muted">规则与出口链</div><div style="font-weight:700;margin-top:3px">' + esc((c.chains || []).slice().reverse().map(fmtTarget).join(' → ')) + '</div><div class="wis-muted wis-mono" style="margin-top:3px">' + esc((c.rule || '-') + (c.rulePayload ? ' (' + c.rulePayload + ')' : '')) + '</div></div>' +
        '<div class="wis-tile"><div class="wis-muted">流量统计</div><div class="wis-mono" style="font-weight:700;margin-top:3px">↓ ' + fmtBytes(c.download) + ' · ↑ ' + fmtBytes(c.upload) + '</div></div>' +
        '<div class="wis-tile"><div class="wis-muted">目标地址</div><div class="wis-mono" style="font-weight:700;margin-top:3px">' + esc((m.destinationIP || '-') + ':' + (m.destinationPort || '')) + '</div></div>' +
      '</div>' +
      '<details><summary class="wis-muted" style="cursor:pointer">查看原始连接 JSON</summary><pre class="wis-mono" style="margin-top:8px;padding:10px;border-radius:12px;background:var(--w-fill);overflow:auto;max-height:200px;font-size:11.5px">' + esc(JSON.stringify(c, null, 2)) + '</pre></details>';
    var foot =
      (m.host ? '<button type="button" class="wis-btn" id="cd-dry">Dry-Run 探测</button>' : '') +
      '<button type="button" class="wis-btn" id="cd-dns">查 DNS 日志</button>' +
      '<button type="button" class="wis-btn danger" id="cd-kill">断开此连接</button>';
    openModal('连接详情 · ' + host, html, foot);
    var bDry = document.getElementById('cd-dry');
    if (bDry) bDry.onclick = function () { closeModal(); navigate('rules', 'proxy', { testHost: m.host }); };
    document.getElementById('cd-dns').onclick = function () { closeModal(); navigate('monitor', 'dns-logs'); };
    document.getElementById('cd-kill').onclick = async function () {
      await api('/connections/' + encodeURIComponent(c.id), { method: 'DELETE' });
      toast('已断开连接');
      closeModal();
      loadConnectionsPage();
    };
  }

  /* ==========================================================================
   * 9. Monitor -> Service Logs (全中文白话解读 + 一键切换原版日志)
   * ========================================================================== */
  function parseGenericServiceLogLine(raw, unit) {
    var line = String(raw || '').trim();
    if (!line) return null;
    if (unit === 'mosdns') return parseMosDNSLogLine(line);

    var timeStr = '--:--:--', level = 'INFO', meaning = '运行日志', detail = '';
    var mTime = line.match(/(\d{2}:\d{2}:\d{2})/);
    if (mTime) timeStr = mTime[1];
    if (/\b(ERROR|FATAL|ERRO)\b|level=error|level=fatal/i.test(line)) level = 'ERROR';
    else if (/\b(WARN|WARNING)\b|level=warning/i.test(line)) level = 'WARN';
    else if (/\bDEBUG\b|level=debug/i.test(line)) level = 'DEBUG';

    // 1. systemd 生命周期事件
    if (/Started .*\.service/i.test(line)) {
      return { time: timeStr, level: 'INFO', meaning: '服务启动完成', detail: '系统已成功启动 ' + unit + ' 服务', raw: line };
    }
    if (/Stopping .*\.service|Stopped .*\.service|Deactivated successfully/i.test(line)) {
      return { time: timeStr, level: 'INFO', meaning: '服务停止 / 准备重启', detail: unit + ' 服务正常停止或重载中', raw: line };
    }
    if (/Consumed .* CPU time/i.test(line)) {
      var cm = line.match(/Consumed\s+([\d.]+s)/i);
      return { time: timeStr, level: 'INFO', meaning: '阶段运行统计', detail: '上一运行周期累计占用处理器时间 ' + (cm ? cm[1] : ''), raw: line };
    }

    // 2. Mihomo 代理连接日志解析：msg="[TCP] dial <代理> (match <规则>) <源> --> <目标> error: <原因>"
    var mDial = line.match(/\[(TCP|UDP)\]\s+dial\s+(.+?)\s+\(match\s+([^)]+)\)\s+([^\s]+)\s+-->\s+([^\s"]+)(?:\s+error:\s*(.+?))?"?$/i);
    if (mDial) {
      var proto = mDial[1].toUpperCase();
      var outName = mDial[2].trim();
      if (outName === 'DIRECT') outName = '国内直连';
      else if (outName === 'REJECT') outName = '规则拦截';
      var ruleName = mDial[3].replace(/^RuleSet\//i, '规则集 ').replace(/^Match/i, '兜底规则');
      var srcIP = mDial[4].replace(/:\d+$/, '');
      var dstHost = mDial[5];
      var errRaw = (mDial[6] || '').replace(/\\n/g, ' ').trim();
      var reason = '正常连通';
      if (errRaw) {
        var isLocalDoH = (srcIP === '127.0.0.1' && /^(8\.8\.8\.8|8\.8\.4\.4|1\.1\.1\.1|1\.0\.0\.1|9\.9\.9\.9):(443|853)$/.test(dstHost));
        if (/connection refused/i.test(errRaw)) {
          reason = '目标端口拒绝连接 【可能原因：对方服务未启动、端口未开放，或防火墙主动拦截】';
        } else if (/context deadline exceeded|i\/o timeout|timeout/i.test(errRaw)) {
          reason = '连接超时 【可能原因：当前代理节点丢包/离线、晚高峰拥堵，或目标服务器无响应】';
        } else if (/connection reset|broken pipe|\bEOF\b/i.test(errRaw)) {
          reason = isLocalDoH
            ? 'DoH 长连接被远端回收/重置 【可能原因：加密 DNS 空闲连接超时被对端正常关闭（偶发属正常，会自动重连），或所选代理节点瞬时抖动】'
            : '连接被对方重置 【可能原因：空闲长连接被服务端回收、代理节点瞬断，或目标站点风控拦截】';
        } else if (/network is unreachable|no route to host/i.test(errRaw)) {
          reason = '网络不可达 【可能原因：目标为 IPv6 但当前线路无 V6 路由，或出口网卡断开】';
        } else if (/tls:|x509:|handshake/i.test(errRaw)) {
          reason = 'TLS 加密握手失败 【可能原因：链路被干扰阻断、证书不匹配，或系统时间偏差】';
        } else {
          reason = humanizeMosDNSError(errRaw);
        }
        meaning = proto + (isLocalDoH ? ' 加密 DNS 上游异常' : ' 连接异常') + '（' + outName + '）';
      } else {
        meaning = proto + ' 代理转发（' + outName + '）';
      }
      var srcLabel = srcIP === '127.0.0.1' ? '本机(网关/MosDNS)' : srcIP;
      detail = '来源 ' + srcLabel + ' → 目标 ' + dstHost + ' · 命中 ' + ruleName + (errRaw ? (' · ' + reason) : '');
      return { time: timeStr, level: level, meaning: meaning, detail: detail, raw: line };
    }

    // 3. sing-box 常见英文日志中文化
    if (/download_detour.*deprecated/i.test(line)) {
      return { time: timeStr, level: 'WARN', meaning: '配置版本兼容提醒', detail: '规则集旧字段将在未来大版本弃用，当前版本正常运行无需处理', raw: line };
    }
    if (/sing-box started/i.test(line)) {
      return { time: timeStr, level: 'INFO', meaning: 'sing-box 核心已就绪', detail: '透明代理内核启动完成，开始接管流量', raw: line };
    }
    if (/Start initial configuration|RESTful API listening/i.test(line)) {
      return { time: timeStr, level: 'INFO', meaning: '代理内核配置与控制口已就绪', detail: line.replace(/^.*msg="/, '').replace(/"$/, ''), raw: line };
    }

    // 4. 通用清理与错误白话化
    var body = line
      .replace(/^[A-Z][a-z]{2}\s+\d+\s+\d{2}:\d{2}:\d{2}\s+\S+\s+\S+\[\d+\]:\s*/, '')
      .replace(/^time="[^"]+"\s+level=\w+\s+msg="?/i, '')
      .replace(/^(INFO|WARN|ERROR|DEBUG)\[\d+\]\s*/i, '')
      .replace(/"$/, '');
    if (/connection refused|timeout|deadline exceeded|EOF|reset|tls:|429/i.test(body)) {
      meaning = level === 'ERROR' ? '连接错误' : '网络提醒';
      detail = humanizeMosDNSError(body);
    } else {
      meaning = level === 'ERROR' ? '运行异常' : (level === 'WARN' ? '运行提醒' : '运行记录');
      detail = body.length > 160 ? body.slice(0, 160) + '…' : body;
    }
    return { time: timeStr, level: level, meaning: meaning, detail: detail, raw: line };
  }

  var svcLogRawMode = false;
  async function loadServiceLogsPage() {
    var root = document.getElementById('wis-custom-view');
    if (!root) return;
    var loadToken = beginViewLoad();
    var unit = window.__LDM_LOG_UNIT__ || 'mihomo';
    var lines = window.__LDM_LOG_LINES__ || 120;
    root.innerHTML =
      '<div class="wis-card">' +
        '<div class="wis-card-hd">' +
          '<div class="wis-card-t">服务运行日志</div>' +
          '<div class="wis-row">' +
            '<select class="wis-sel" id="sl-unit"><option value="mihomo" ' + (unit === 'mihomo' ? 'selected' : '') + '>Mihomo 内核</option><option value="sing-box" ' + (unit === 'sing-box' ? 'selected' : '') + '>sing-box 内核</option><option value="mam-panel" ' + (unit === 'mam-panel' ? 'selected' : '') + '>m@m 面板与竞速</option><option value="mosdns" ' + (unit === 'mosdns' ? 'selected' : '') + '>MosDNS 服务</option></select>' +
            '<select class="wis-sel" id="sl-lines"><option value="80" ' + (lines == 80 ? 'selected' : '') + '>80 行</option><option value="120" ' + (lines == 120 ? 'selected' : '') + '>120 行</option><option value="300" ' + (lines == 300 ? 'selected' : '') + '>300 行</option><option value="500" ' + (lines == 500 ? 'selected' : '') + '>500 行</option></select>' +
            '<input class="wis-inp" id="sl-q" style="flex:0 0 180px;min-width:130px;box-sizing:border-box" placeholder="关键词过滤…" />' +
            '<button type="button" class="wis-btn sm" id="sl-mode">' + (svcLogRawMode ? '切换中文解读' : '查看原版日志') + '</button>' +
            '<button type="button" class="wis-btn pri sm" id="sl-ref">刷新</button>' +
            '<button type="button" class="wis-btn sm" id="sl-copy">复制</button>' +
          '</div>' +
        '</div>' +
        '<div id="sl-body"><div class="wis-muted" style="padding:18px;text-align:center">加载日志中…</div></div>' +
      '</div>';
    var raw = '';
    function lvlPill(lv) {
      if (lv === 'ERROR') return '<span class="wis-pill bad">错误</span>';
      if (lv === 'WARN') return '<span class="wis-pill warn">提醒</span>';
      if (lv === 'DEBUG') return '<span class="wis-pill acc">调试</span>';
      return '<span class="wis-pill ok">信息</span>';
    }
    function renderBody() {
      var box = document.getElementById('sl-body');
      if (!box) return;
      var kw = (document.getElementById('sl-q').value || '').trim().toLowerCase();
      if (svcLogRawMode) {
        var text = kw ? (raw.split('\n').filter(function (l) { return l.toLowerCase().indexOf(kw) !== -1; }).join('\n') || '无匹配行') : (raw || '暂无日志');
        box.innerHTML = '<pre id="sl-pre" class="wis-mono" style="background:#0b1220;color:#cbd5e1;padding:14px;border-radius:14px;max-height:560px;overflow:auto;font-size:11.8px;line-height:1.55;margin:0;white-space:pre-wrap;word-break:break-word">' + esc(text) + '</pre>';
        var pre = document.getElementById('sl-pre');
        if (pre) pre.scrollTop = pre.scrollHeight;
        return;
      }
      var parsed = raw.split('\n').map(function (l) { return parseGenericServiceLogLine(l, unit); }).filter(Boolean).reverse();
      if (kw) {
        parsed = parsed.filter(function (it) {
          return (it.meaning + ' ' + it.detail + ' ' + it.raw).toLowerCase().indexOf(kw) !== -1;
        });
      }
      if (!parsed.length) {
        box.innerHTML = '<div class="wis-muted" style="padding:24px;text-align:center">' + (kw ? '无匹配日志记录' : '暂无运行日志') + '</div>';
        return;
      }
      box.innerHTML = '<div style="overflow-x:auto;max-height:560px;overflow-y:auto"><table class="wis-tbl"><thead><tr><th style="width:76px">时间</th><th style="width:66px">级别</th><th style="width:210px">中文解读</th><th>详情</th></tr></thead><tbody>' +
        parsed.map(function (it) {
          return '<tr>' +
            '<td class="wis-mono" style="font-size:12px;white-space:nowrap">' + esc(it.time) + '</td>' +
            '<td>' + lvlPill(it.level) + '</td>' +
            '<td style="font-weight:500">' + esc(it.meaning) + '</td>' +
            '<td class="wis-muted" style="font-size:12px;word-break:break-word">' + esc(it.detail) + '</td>' +
          '</tr>';
        }).join('') +
      '</tbody></table></div>';
    }
    async function fetchLog() {
      unit = document.getElementById('sl-unit').value;
      lines = Number(document.getElementById('sl-lines').value) || 120;
      window.__LDM_LOG_UNIT__ = unit; window.__LDM_LOG_LINES__ = lines;
      try {
        var d = await api('/logs?unit=' + encodeURIComponent(unit) + '&lines=' + lines);
        if (!isViewLoadCurrent(loadToken)) return;
        raw = d.logs || '';
        renderBody();
      } catch (e) {
        if (!isViewLoadCurrent(loadToken)) return;
        var box = document.getElementById('sl-body');
        if (box) box.innerHTML = '<div class="wis-pill bad">加载失败：' + esc(e.message) + '</div>';
      }
    }
    document.getElementById('sl-unit').onchange = fetchLog;
    document.getElementById('sl-lines').onchange = fetchLog;
    document.getElementById('sl-q').oninput = renderBody;
    document.getElementById('sl-mode').onclick = function () {
      svcLogRawMode = !svcLogRawMode;
      this.textContent = svcLogRawMode ? '切换中文解读' : '查看原版日志';
      renderBody();
    };
    document.getElementById('sl-ref').onclick = function () { fetchLog().then(function () { toast('日志已刷新'); }); };
    document.getElementById('sl-copy').onclick = function () { copyText(raw || ''); toast('已复制原版日志'); };
    fetchLog();
  }

  /* ==========================================================================
   * 10. Outbound -> Groups & Nodes/Subscriptions (Preserving LDM P1/P2/P3)
   * ========================================================================== */
  function isGroupType(t) { return t === 'Selector' || t === 'URLTest' || t === 'Fallback' || t === 'LoadBalance'; }
  function isHiddenInternalGroup(name, p) { return !!(p && p.hidden) || (typeof name === 'string' && name.indexOf('🎯 ') === 0); }
  function getDelay(proxies, name) { var h = (proxies[name] && proxies[name].history) || []; return h.length ? h[h.length - 1].delay : 0; }
  function getEffectiveDelay(proxies, name, depth) {
    if ((depth || 0) > 4) return 0;
    var p = proxies[name]; if (!p) return 0;
    var d = getDelay(proxies, name); if (d > 0) return d;
    if (p.now && p.now !== name) return getEffectiveDelay(proxies, p.now, (depth || 0) + 1);
    return 0;
  }

  function openAddGroupModal() {
    openModal('新建业务节点组',
      '<div style="display:flex;flex-direction:column;gap:10px">' +
        '<div class="wis-muted">新建分组后可在「规则 → 分流规则」中将指定规则指向该组。</div>' +
        '<input class="wis-inp" id="ng-name" placeholder="例如：🎬 流媒体 或 🎮 游戏专用" />' +
      '</div>',
      '<button type="button" class="wis-btn pri" id="ng-ok">创建分组</button>'
    );
    document.getElementById('ng-ok').onclick = async function () {
      var name = (document.getElementById('ng-name').value || '').trim();
      if (!name) return toast('请输入分组名称', true);
      try {
        await api('/groups/add', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ name: name }) });
        toast('已创建节点组「' + name + '」');
        closeModal();
        loadGroups();
      } catch (e) { toast('创建失败: ' + e.message, true); }
    };
  }

  var unlockScanPollTimer = null;

  var UNLOCK_SVC_CATALOG = [
    { id: 'claude', label: 'Claude', ai: true },
    { id: 'chatgpt', label: 'ChatGPT', ai: true },
    { id: 'gemini', label: 'Gemini', ai: true },
    { id: 'netflix', label: 'Netflix', ai: false },
    { id: 'disney', label: 'Disney+', ai: false },
    { id: 'youtube', label: 'YouTube', ai: false },
    { id: 'tiktok', label: 'TikTok', ai: false }
  ];

  function openGroupGuardModal(gName, gp) {
    var reqSet = {};
    (gp.require_unlock || []).forEach(function (k) { reqSet[String(k).toLowerCase()] = true; });
    var regionsStr = (gp.allowed_regions || []).join(', ');
    var minScore = Number(gp.min_ip_score || 0);
    var strictFC = !!gp.strict_fail_close;
    var curMode = gp.mode || 'manual';

    var svcChecks = UNLOCK_SVC_CATALOG.map(function (s) {
      var chk = reqSet[s.id] ? 'checked' : '';
      return '<label class="wis-pill" style="cursor:pointer;padding:5px 10px;display:inline-flex;align-items:center;gap:5px;user-select:none">' +
        '<input type="checkbox" class="gd-svc" value="' + esc(s.id) + '" data-ai="' + (s.ai ? '1' : '0') + '" ' + chk + '> ' +
        '<span>' + esc(s.label) + '</span>' +
      '</label>';
    }).join('');

    openModal('🛡️ 解锁门槛与防封护栏 · ' + gName,
      '<div style="display:flex;flex-direction:column;gap:12px">' +
        '<div class="wis-muted" style="font-size:12px;line-height:1.5">结合沙盒解锁矩阵，自动跳过风控 / 送中 / 地区受限节点；勾选 Claude / ChatGPT 时强烈建议配合「故障转移」+「防封保护」避免 IP 漂移或误切香港。</div>' +
        '<div><div style="font-size:12px;font-weight:700;margin-bottom:6px">1. 必须解锁的服务（不勾则不限）</div>' +
          '<div class="wis-row" style="flex-wrap:wrap;gap:6px">' + svcChecks + '</div></div>' +
        '<div><div style="font-size:12px;font-weight:700;margin-bottom:6px">2. 允许落地国家/地区白名单（ISO 代码，留空不限）</div>' +
          '<div class="wis-row" style="gap:6px">' +
            '<input id="gd-regions" class="wis-inp" style="flex:1" placeholder="例如: US, SG, JP, TW" value="' + esc(regionsStr) + '">' +
            '<button type="button" class="wis-btn sm" id="gd-fill-ai">常用 AI 区</button>' +
          '</div></div>' +
        '<div><div style="font-size:12px;font-weight:700;margin-bottom:6px">3. 最低 IP 纯净度评分（0–100，0 = 不限）</div>' +
          '<input id="gd-score" type="number" min="0" max="100" class="wis-inp" style="width:140px" value="' + minScore + '"> ' +
          '<span class="wis-muted" style="font-size:11.5px;margin-left:6px">推荐 60+ 过滤高风险机房 IP</span></div>' +
        '<div style="padding:10px 12px;border-radius:10px;border:1px solid var(--w-border);background:rgba(255,255,255,.03);display:flex;flex-direction:column;gap:8px">' +
          '<label style="display:flex;align-items:flex-start;gap:8px;cursor:pointer;font-size:12.5px">' +
            '<input type="checkbox" id="gd-strict" ' + (strictFC ? 'checked' : '') + ' style="margin-top:2px">' +
            '<span><b>🛡️ 严格防封保护（Fail-Closed）</b><div class="wis-muted" style="font-size:11.5px">若全部达标节点均不可用，绝不自动回退到未解锁/香港/高风险节点（强烈推荐用于 Claude / ChatGPT）</div></span>' +
          '</label>' +
          (curMode !== 'fallback'
            ? '<label style="display:flex;align-items:flex-start;gap:8px;cursor:pointer;font-size:12.5px">' +
                '<input type="checkbox" id="gd-switch-fb" ' + (reqSet.claude || reqSet.chatgpt ? 'checked' : '') + ' style="margin-top:2px">' +
                '<span><b>同时切换本组为「故障转移」模式</b><div class="wis-muted" style="font-size:11.5px">固定当前干净节点不因延迟波动漂移 IP，挂了 60s 自动切备选</div></span>' +
              '</label>'
            : '') +
        '</div>' +
      '</div>',
      '<button type="button" class="wis-btn sm" id="gd-clear">清空门槛</button>' +
      '<button type="button" class="wis-btn sm pri" id="gd-save">保存护栏</button>'
    );

    var bodyEl = document.getElementById('wis-modal-body');
    if (bodyEl) {
      bodyEl.querySelectorAll('.gd-svc').forEach(function (cb) {
        cb.onchange = function () {
          if (cb.checked && cb.dataset.ai === '1') {
            var st = document.getElementById('gd-strict');
            var fb = document.getElementById('gd-switch-fb');
            if (st) st.checked = true;
            if (fb) fb.checked = true;
          }
        };
      });
    }
    var btnFill = document.getElementById('gd-fill-ai');
    if (btnFill) btnFill.onclick = function () {
      var el = document.getElementById('gd-regions');
      if (el) el.value = 'US, SG, JP, TW';
    };
    var btnClear = document.getElementById('gd-clear');
    if (btnClear) btnClear.onclick = async function () {
      try {
        await api('/policy/group', {
          method: 'POST', headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ group: gName, require_unlock: [], allowed_regions: [], min_ip_score: 0, strict_fail_close: false })
        });
        toast('已清空 ' + gName + ' 的解锁门槛');
        closeModal();
        loadGroups();
      } catch (e) { toast('保存失败: ' + e.message, true); }
    };
    var btnSave = document.getElementById('gd-save');
    if (btnSave) btnSave.onclick = async function () {
      var svcs = [];
      document.querySelectorAll('#wis-modal-body .gd-svc:checked').forEach(function (el) { svcs.push(el.value); });
      var regs = (document.getElementById('gd-regions').value || '').split(/[,，\s]+/).map(function (s) { return s.trim().toUpperCase(); }).filter(Boolean);
      var sc = Math.max(0, Math.min(100, Number(document.getElementById('gd-score').value || 0)));
      var strict = !!(document.getElementById('gd-strict') && document.getElementById('gd-strict').checked);
      var fbEl = document.getElementById('gd-switch-fb');
      var payload = {
        group: gName,
        require_unlock: svcs,
        allowed_regions: regs,
        min_ip_score: sc,
        strict_fail_close: strict
      };
      if (fbEl && fbEl.checked) payload.mode = 'fallback';
      btnSave.disabled = true;
      try {
        await api('/policy/group', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(payload) });
        toast('已保存 ' + gName + ' 解锁护栏');
        closeModal();
        loadGroups();
      } catch (e) { toast('保存失败: ' + e.message, true); btnSave.disabled = false; }
    };
  }

  function renderNodeUnlockBadges(nodeName, unlockMap, breakers) {
    var html = '';
    var brk = breakers && breakers[nodeName];
    if (brk && brk.remaining_sec > 0) {
      var mins = Math.max(1, Math.ceil(brk.remaining_sec / 60));
      html += '<span class="wis-pill bad" style="cursor:pointer" data-brk-reset="' + esc(nodeName) + '" title="' + esc((brk.reason || '软死熔断') + '（点击手动解除熔断）') + '">⚡ 熔断 ' + mins + 'm</span>';
    }
    var u = unlockMap && unlockMap[nodeName];
    if (!u || !u.checked_at) return html;
    if (u.country || u.ip_grade) {
      var sc = Number(u.ip_score || 0);
      var qCls = sc >= 80 ? 'ok' : (sc >= 60 ? 'warn' : (sc > 0 ? 'bad' : ''));
      var txt = [u.country || '', u.ip_grade ? (u.ip_grade + (sc > 0 ? (' ' + sc) : '')) : ''].filter(Boolean).join(' · ');
      html += '<span class="wis-pill ' + qCls + '" title="' + esc('落地 IP: ' + (u.exit_ip || '--') + (u.ip_type ? (' · ' + u.ip_type) : '')) + '">' + esc(txt) + '</span>';
    }
    var svcs = u.services || {};
    var shortMap = [
      ['claude', 'Claude'], ['chatgpt', 'GPT'], ['gemini', 'Gemini'],
      ['netflix', 'NF'], ['disney', 'D+'], ['youtube', 'YT'], ['tiktok', 'TT']
    ];
    shortMap.forEach(function (pair) {
      var st = svcs[pair[0]];
      if (st === 'unlocked') {
        html += '<span class="wis-pill ok" style="font-size:10.5px;padding:1px 6px" title="' + esc(pair[1] + ' 已解锁') + '">' + pair[1] + '</span>';
      } else if (st === 'partial') {
        html += '<span class="wis-pill warn" style="font-size:10.5px;padding:1px 6px" title="' + esc(pair[1] + ' 仅自制剧/部分解锁') + '">' + pair[1] + '*</span>';
      } else if (st === 'blocked' && (pair[0] === 'claude' || pair[0] === 'chatgpt')) {
        html += '<span class="wis-pill bad" style="font-size:10.5px;padding:1px 6px;opacity:.75" title="' + esc(pair[1] + ' 地区受限/拦截') + '">' + pair[1] + '✕</span>';
      }
    });
    return html;
  }

  function renderLeafList(gName, proxies, policy, unlockMap, breakers) {
    var g = proxies[gName]; if (!g) return '';
    var all = g.all || [], now = g.now || '';
    var gp = policy[gName] || { mode: 'manual', tolerance_ms: 50, disabled: {}, priority: {} };
    var disabledMap = gp.disabled || {}, prioMap = gp.priority || {};
    var isSubGroup = function (n) { return !!(proxies[n] && isGroupType(proxies[n].type)); };
    var isDirectAction = function (n) { return n === 'DIRECT' || n === 'REJECT'; };
    var subGrpCnt = 0, leafNodeCnt = 0;
    all.forEach(function (n) {
      if (isSubGroup(n)) subGrpCnt++;
      else if (!isDirectAction(n)) leafNodeCnt++;
    });
    var hasMix = subGrpCnt > 0 && leafNodeCnt > 0;
    var curFilter = hasMix ? (groupMemberFilter[gName] || 'all') : 'all';
    var filtered = all.filter(function (n) {
      if (curFilter === 'groups') return isSubGroup(n) || isDirectAction(n);
      if (curFilter === 'nodes') return !isSubGroup(n) && !isDirectAction(n);
      return true;
    });
    var sorted = filtered.slice().sort(function (a, b) {
      var da = disabledMap[a] ? 1 : 0, db = disabledMap[b] ? 1 : 0;
      if (da !== db) return da - db;
      var pa = prioMap[a] || 2, pb = prioMap[b] || 2;
      if (pa !== pb) return pa - pb;
      return all.indexOf(a) - all.indexOf(b);
    });
    var filterBar = hasMix ? (
      '<div class="wis-row" style="justify-content:space-between;margin-top:10px;padding:6px 10px;border-radius:8px;background:rgba(255,255,255,.03);border:1px solid var(--w-border)">' +
        '<span class="wis-muted" style="font-size:11.5px">成员筛选：</span>' +
        '<div class="wis-tabs" style="padding:2px">' +
          '<button type="button" class="wis-tab ' + (curFilter === 'all' ? 'on' : '') + '" style="padding:3px 10px;font-size:11.5px" data-mf-g="' + esc(gName) + '" data-mf-v="all">全部 (' + all.length + ')</button>' +
          '<button type="button" class="wis-tab ' + (curFilter === 'groups' ? 'on' : '') + '" style="padding:3px 10px;font-size:11.5px" data-mf-g="' + esc(gName) + '" data-mf-v="groups">地区 / 策略组 (' + subGrpCnt + ')</button>' +
          '<button type="button" class="wis-tab ' + (curFilter === 'nodes' ? 'on' : '') + '" style="padding:3px 10px;font-size:11.5px" data-mf-g="' + esc(gName) + '" data-mf-v="nodes">直接代理节点 (' + leafNodeCnt + ')</button>' +
        '</div>' +
      '</div>'
    ) : '';
    return filterBar + '<div style="display:flex;flex-direction:column;gap:7px;margin-top:' + (hasMix ? '8px' : '12px') + '">' + sorted.map(function (n) {
      var p = proxies[n] || {}, d = getEffectiveDelay(proxies, n, 0), off = !!disabledMap[n], pr = prioMap[n] || 2, isSel = (n === now);
      var dCls = d <= 0 ? '' : (d < 120 ? 'ok' : (d < 250 ? 'warn' : 'bad'));
      return '<div class="wis-tile" style="display:flex;align-items:center;justify-content:space-between;gap:10px;flex-wrap:wrap;' + (isSel ? 'border-color:var(--w-accent);background:var(--w-accent-soft);' : '') + (off ? 'opacity:.52;border-style:dashed;' : '') + '">' +
        '<div style="display:flex;align-items:center;gap:6px;flex:1;min-width:170px;flex-wrap:wrap;cursor:pointer" data-group="' + esc(gName) + '" data-node="' + esc(n) + '">' +
          '<span style="font-weight:700;font-size:13px">' + esc(n) + '</span>' +
          (p.type ? '<span class="wis-pill">' + esc(p.type) + '</span>' : '') +
          (isSel ? '<span class="wis-pill ok">使用中</span>' : '') +
          (off ? '<span class="wis-pill warn">已停用</span>' : '') +
          renderNodeUnlockBadges(n, unlockMap, breakers) +
        '</div>' +
        '<div class="wis-row">' +
          '<span class="wis-pill wis-mono ' + dCls + '">' + (d > 0 ? d + 'ms' : '--') + '</span>' +
          '<div class="wis-tabs" style="padding:2px">' +
            '<button type="button" class="wis-tab ' + (pr === 1 ? 'on' : '') + '" style="padding:3px 8px;font-size:11.5px" data-pg="' + esc(gName) + '" data-pn="' + esc(n) + '" data-pv="1">P1</button>' +
            '<button type="button" class="wis-tab ' + (pr === 2 ? 'on' : '') + '" style="padding:3px 8px;font-size:11.5px" data-pg="' + esc(gName) + '" data-pn="' + esc(n) + '" data-pv="2">P2</button>' +
            '<button type="button" class="wis-tab ' + (pr === 3 ? 'on' : '') + '" style="padding:3px 8px;font-size:11.5px" data-pg="' + esc(gName) + '" data-pn="' + esc(n) + '" data-pv="3">P3</button>' +
          '</div>' +
          '<button type="button" class="wis-btn sm ' + (off ? '' : 'pri') + '" data-tg="' + esc(gName) + '" data-tn="' + esc(n) + '" data-to="' + (off ? '0' : '1') + '">' + (off ? '已停用' : '已启用') + '</button>' +
        '</div>' +
      '</div>';
    }).join('') + '</div>';
  }

  async function loadGroups() {
    var root = document.getElementById('wis-custom-view');
    if (!root) return;
    var loadToken = beginViewLoad();
    if (!root.innerHTML) root.innerHTML = '<div class="wis-card">加载节点组中…</div>';
    try {
      var res = await Promise.all([
        api('/proxies'),
        api('/policy'),
        api('/rules/managed'),
        api('/nodes/unlock').catch(function () { return { nodes: {}, scan: {}, breakers: {} }; })
      ]);
      if (!isViewLoadCurrent(loadToken)) return;
      var proxies = res[0].proxies || {};
      var policy = (res[1].policy && res[1].policy.groups) || {};
      var savedOrder = (res[1].policy && Array.isArray(res[1].policy.group_order)) ? res[1].policy.group_order : [];
      var managedRules = (res[2] && res[2].items) || [];
      var unlockMap = (res[3] && res[3].nodes) || {};
      var scanState = (res[3] && res[3].scan) || {};
      var breakers = (res[3] && res[3].breakers) || {};

      var bScanTop = document.getElementById('wis-btn-unlock-scan');
      if (bScanTop) {
        if (scanState.running) {
          bScanTop.disabled = true;
          bScanTop.textContent = '🛡️ 扫描中 ' + (scanState.done || 0) + '/' + (scanState.total || 0);
        } else {
          bScanTop.disabled = false;
          bScanTop.textContent = '🛡️ 扫描解锁矩阵';
        }
      }
      if (unlockScanPollTimer) { clearTimeout(unlockScanPollTimer); unlockScanPollTimer = null; }
      if (scanState.running) {
        unlockScanPollTimer = setTimeout(function () {
          if (curSection === 'outbound' && curTab === 'groups') loadGroups();
        }, 2500);
      }
      var rulesByTarget = {};
      managedRules.forEach(function (r) {
        if (!r.enabled || !r.target) return;
        if (!rulesByTarget[r.target]) rulesByTarget[r.target] = [];
        rulesByTarget[r.target].push(r.name);
      });

      var regionOrder = ['🇯🇵 日本节点', '🇭🇰 香港节点', '🇸🇬 新加坡节点', '🇹🇼 台湾节点', '🇺🇸 美国节点'];
      var defaultGroups = regionOrder.filter(function (k) { return proxies[k]; });
      Object.keys(proxies).forEach(function (k) {
        if (isGroupType(proxies[k].type) && !isHiddenInternalGroup(k, proxies[k]) && k !== 'GLOBAL' && k !== '🚀 默认代理' && k !== '🐟 漏网之鱼' && defaultGroups.indexOf(k) === -1) {
          defaultGroups.push(k);
        }
      });
      ['🚀 默认代理', '🐟 漏网之鱼'].forEach(function (k) {
        if (proxies[k] && isGroupType(proxies[k].type) && defaultGroups.indexOf(k) === -1) {
          defaultGroups.push(k);
        }
      });
      var groups = [];
      if (savedOrder.length) {
        savedOrder.forEach(function (k) {
          if (defaultGroups.indexOf(k) !== -1 && groups.indexOf(k) === -1) groups.push(k);
        });
      }
      defaultGroups.forEach(function (k) {
        if (groups.indexOf(k) === -1) groups.push(k);
      });
      window.__LDM_REGION_LIST__ = groups;

      var defGrp = proxies['🚀 默认代理'], finGrp = proxies['🐟 漏网之鱼'];
      function renderCoreSelOpts(grp) {
        var all = (grp && grp.all) || [];
        var grpOpts = [], actOpts = [], nodeOpts = [];
        all.forEach(function (o) {
          if (o === 'DIRECT' || o === 'REJECT') {
            actOpts.push(o);
          } else if (proxies[o] && isGroupType(proxies[o].type)) {
            grpOpts.push(o);
          } else {
            nodeOpts.push(o);
          }
        });
        var mkOpt = function (o, showMeta) {
          var label = fmtTarget(o);
          if (showMeta && proxies[o]) {
            var p = proxies[o];
            var ms = (Array.isArray(p.history) && p.history.length) ? Number(p.history[p.history.length - 1].delay || 0) : 0;
            var extra = [p.type || '', ms > 0 ? (ms + 'ms') : ''].filter(Boolean).join(' · ');
            if (extra) label = o + ' (' + extra + ')';
          }
          return '<option value="' + esc(o) + '" ' + (grp.now === o ? 'selected' : '') + '>' + esc(label) + '</option>';
        };
        return (grpOpts.length ? '<optgroup label="策略组">' + grpOpts.map(function (o) { return mkOpt(o, false); }).join('') + '</optgroup>' : '') +
          (actOpts.length ? '<optgroup label="基础动作">' + actOpts.map(function (o) { return mkOpt(o, false); }).join('') + '</optgroup>' : '') +
          (nodeOpts.length ? '<optgroup label="自定义指定单节点 (' + nodeOpts.length + ')">' + nodeOpts.map(function (o) { return mkOpt(o, true); }).join('') + '</optgroup>' : '');
      }
      var topBar = '<div class="wis-card" style="margin-bottom:14px"><div class="wis-card-hd" style="margin-bottom:0">' +
        '<div class="wis-row" style="gap:16px">' +
          (defGrp ? '<div class="wis-row"><b>🚀 默认代理</b><select class="wis-sel" data-qsel="🚀 默认代理">' + renderCoreSelOpts(defGrp) + '</select></div>' : '') +
          (finGrp ? '<div class="wis-row"><b>🐟 漏网之鱼</b><select class="wis-sel" data-qsel="🐟 漏网之鱼">' + renderCoreSelOpts(finGrp) + '</select></div>' : '') +
        '</div>' +
        '<span class="wis-muted">支持手选 / 故障转移 (60s 巡检) / 竞速，展开分组可调 P1 首选 / P2 常规 / P3 兜底与单节点启停</span>' +
      '</div></div>';

      var scanBanner = scanState.running
        ? '<div class="wis-card" style="margin-bottom:12px;border-color:var(--w-accent);background:var(--w-accent-soft)"><div class="wis-row" style="justify-content:space-between"><span style="font-size:12.5px"><b>🛡️ 正在零打扰沙盒并发扫描节点解锁矩阵</b>：' + (scanState.done || 0) + ' / ' + (scanState.total || 0) + (scanState.current ? ('（当前：' + esc(scanState.current) + '）') : '') + '</span><span class="wis-muted" style="font-size:11.5px">不影响现网流量，完成后自动刷新</span></div></div>'
        : '';

      var cardsHtml = scanBanner + '<div id="wis-grp-list" style="display:flex;flex-direction:column;gap:12px">' + groups.map(function (gName, idx) {
        var g = proxies[gName], all = g.all || [], now = g.now || '', dly = getEffectiveDelay(proxies, gName, 0);
        var isCoreGrp = (gName === '🚀 默认代理' || gName === '🐟 漏网之鱼');
        var gp = policy[gName] || { mode: 'manual', disabled: {}, priority: {} };
        var gMode = (gp.mode === 'smart' || gp.mode === 'fallback') ? gp.mode : 'manual', dis = gp.disabled || {};
        var hasGuard = (Array.isArray(gp.require_unlock) && gp.require_unlock.length > 0) || (Array.isArray(gp.allowed_regions) && gp.allowed_regions.length > 0) || Number(gp.min_ip_score || 0) > 0;
        var guardLabel = [];
        if (Array.isArray(gp.require_unlock) && gp.require_unlock.length) guardLabel.push(gp.require_unlock.map(function (s) { return s.toUpperCase(); }).join('·'));
        if (Array.isArray(gp.allowed_regions) && gp.allowed_regions.length) guardLabel.push(gp.allowed_regions.join('/'));
        if (Number(gp.min_ip_score || 0) > 0) guardLabel.push('≥' + gp.min_ip_score + '分');
        if (gp.strict_fail_close && hasGuard) guardLabel.push('防封');
        var enCnt = all.filter(function (n) { return !dis[n]; }).length;
        var isOpen = !!inlineDrawer[gName];
        var br = rulesByTarget[gName] || [];
        var dCls = dly <= 0 ? '' : (dly < 120 ? 'ok' : (dly < 250 ? 'warn' : 'bad'));

        return '<div class="wis-card" draggable="true" data-grp-card="' + esc(gName) + '">' +
          '<div class="wis-card-hd" style="margin-bottom:0;cursor:pointer" data-tog-grp="' + esc(gName) + '">' +
            '<div class="wis-card-t">' +
              '<span class="wis-muted" style="cursor:grab;font-size:14px;letter-spacing:-1px;user-select:none" title="拖动调整分组顺序">⋮⋮</span>' +
              '<span class="wis-pill">' + (isOpen ? '▾' : '▸') + '</span>' +
              '<span>' + esc(gName) + '</span>' +
              (isCoreGrp ? '<span class="wis-pill acc">核心组</span>' : '') +
              (hasGuard ? '<span class="wis-pill ok" title="已开启解锁与防封护栏">🛡️ ' + esc(guardLabel.join(' · ')) + '</span>' : '') +
              '<span class="wis-pill ' + dCls + '">当前: ' + esc(fmtTarget(now)) + (dly > 0 ? (' · ' + dly + 'ms') : '') + '</span>' +
              '<span class="wis-pill">启用 ' + enCnt + '/' + all.length + '</span>' +
            '</div>' +
            '<div class="wis-row" onclick="event.stopPropagation()">' +
              '<button type="button" class="wis-btn sm" style="padding:4px 7px" data-mv-g="' + esc(gName) + '" data-mv-dir="-1" title="上移分组" ' + (idx === 0 ? 'disabled' : '') + '>↑</button>' +
              '<button type="button" class="wis-btn sm" style="padding:4px 7px" data-mv-g="' + esc(gName) + '" data-mv-dir="1" title="下移分组" ' + (idx === groups.length - 1 ? 'disabled' : '') + '>↓</button>' +
              '<div class="wis-tabs" style="padding:2px">' +
                '<button type="button" class="wis-tab ' + (gMode === 'manual' ? 'on' : '') + '" style="padding:4px 10px;font-size:12px" data-mg="' + esc(gName) + '" data-mv="manual" title="手动锁定节点，不自动切换">手选</button>' +
                '<button type="button" class="wis-tab ' + (gMode === 'fallback' ? 'on' : '') + '" style="padding:4px 10px;font-size:12px" data-mg="' + esc(gName) + '" data-mv="fallback" title="按 P1→P2→P3 顺位稳定坚守当前在线节点，挂了 60s 自动切备选，高优恢复自动回切">故障转移</button>' +
                '<button type="button" class="wis-tab ' + (gMode === 'smart' ? 'on' : '') + '" style="padding:4px 10px;font-size:12px" data-mg="' + esc(gName) + '" data-mv="smart" title="按 P1→P2→P3 及最低延迟每 3 分钟自动竞速优选">竞速</button>' +
              '</div>' +
              '<button type="button" class="wis-btn sm ' + (hasGuard ? 'pri' : '') + '" data-guard-g="' + esc(gName) + '" title="配置本组 AI/流媒体解锁门槛、允许国家与 Claude 防封保护">🛡️ 门槛</button>' +
              '<button type="button" class="wis-btn sm" data-test-g="' + esc(gName) + '">测速</button>' +
              (isCoreGrp
                ? '<button type="button" class="wis-btn sm" style="visibility:hidden;pointer-events:none" tabindex="-1" aria-hidden="true">删除</button>'
                : '<button type="button" class="wis-btn sm" style="color:var(--bad)" data-del-g="' + esc(gName) + '">删除</button>') +
            '</div>' +
          '</div>' +
          '<div class="wis-row" style="margin-top:8px;min-height:24px;flex-wrap:wrap;gap:6px">' +
            (br.length
              ? '<span class="wis-muted" style="font-size:11.5px">承接规则 (' + br.length + ')：</span>' + br.map(function (rn) { return '<span class="wis-pill acc" style="cursor:pointer" data-go-rules="1">' + esc(rn) + '</span>'; }).join('')
              : (gName === '🐟 漏网之鱼'
                ? '<span class="wis-muted" style="font-size:11.5px">承接规则：</span><span class="wis-pill acc" style="cursor:pointer" data-go-rules="1">🌐 全局兜底 (MATCH)</span>'
                : '<span class="wis-muted" style="font-size:11.5px">承接规则：暂未绑定分流规则</span>')) +
          '</div>' +
          (isOpen ? renderLeafList(gName, proxies, policy, unlockMap, breakers) : '') +
        '</div>';
      }).join('') + '</div>';

      root.innerHTML = topBar + cardsHtml;

      root.querySelectorAll('[data-qsel]').forEach(function (sel) {
        sel.onchange = async function () {
          try { await api('/proxies/select', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ group: sel.dataset.qsel, node: sel.value }) }); toast('已切换 ' + sel.dataset.qsel); loadGroups(); } catch (e) { toast(e.message, true); }
        };
      });
      root.querySelectorAll('[data-del-g]').forEach(function (b) {
        b.onclick = async function () {
          var gn = b.dataset.delG;
          if (!confirm('确认删除分组「' + gn + '」？（指向该组的分流规则将自动回退至 🚀 默认代理）')) return;
          b.disabled = true;
          try {
            await api('/groups/' + encodeURIComponent(gn), { method: 'DELETE' });
            toast('已删除分组「' + gn + '」');
            loadGroups();
          } catch (e) { toast('删除失败: ' + e.message, true); b.disabled = false; }
        };
      });
      root.querySelectorAll('[data-tog-grp]').forEach(function (hd) {
        hd.onclick = function (e) { if (e.target.closest('button')) return; inlineDrawer[hd.dataset.togGrp] = !inlineDrawer[hd.dataset.togGrp]; loadGroups(); };
      });
      root.querySelectorAll('[data-go-rules]').forEach(function (el) { el.onclick = function () { navigate('rules', 'proxy'); }; });
      root.querySelectorAll('[data-group][data-node]').forEach(function (nb) {
        nb.onclick = async function () {
          try { await api('/proxies/select', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ group: nb.dataset.group, node: nb.dataset.node }) }); toast('已切换至 ' + nb.dataset.node); loadGroups(); } catch (e) { toast(e.message, true); }
        };
      });
      root.querySelectorAll('[data-mg]').forEach(function (mb) {
        mb.onclick = async function () {
          var mv = mb.dataset.mv;
          var label = mv === 'smart' ? '已开启智能竞速' : (mv === 'fallback' ? '已开启故障转移（60s 自动巡检）' : '已设为手动锁定');
          try { await api('/policy/group', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ group: mb.dataset.mg, mode: mv }) }); toast(mb.dataset.mg + ' ' + label); loadGroups(); } catch (e) { toast(e.message, true); }
        };
      });
      root.querySelectorAll('[data-pg]').forEach(function (pb) {
        pb.onclick = async function () {
          try { await api('/policy/node', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ group: pb.dataset.pg, node: pb.dataset.pn, priority: Number(pb.dataset.pv) }) }); toast('已更新优先级 P' + pb.dataset.pv); loadGroups(); } catch (e) { toast(e.message, true); }
        };
      });
      root.querySelectorAll('[data-tg]').forEach(function (tb) {
        tb.onclick = async function () {
          try { await api('/policy/node', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ group: tb.dataset.tg, node: tb.dataset.tn, disabled: tb.dataset.to === '1' }) }); toast(tb.dataset.tn + (tb.dataset.to === '1' ? ' 已停用' : ' 已启用')); loadGroups(); } catch (e) { toast(e.message, true); }
        };
      });
      root.querySelectorAll('[data-guard-g]').forEach(function (gb) {
        gb.onclick = function () {
          var gn = gb.dataset.guardG;
          openGroupGuardModal(gn, policy[gn] || { mode: 'manual' });
        };
      });
      root.querySelectorAll('[data-brk-reset]').forEach(function (rb) {
        rb.onclick = async function (e) {
          e.stopPropagation();
          var nn = rb.dataset.brkReset;
          try {
            await api('/nodes/breaker/reset', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ node: nn }) });
            toast('已手动解除 ' + nn + ' 熔断状态');
            loadGroups();
          } catch (err) { toast(err.message, true); }
        };
      });
      root.querySelectorAll('[data-test-g]').forEach(function (tb) {
        tb.onclick = async function () {
          tb.disabled = true; tb.textContent = '测速中…';
          try { await api('/proxies/delay', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ group: tb.dataset.testG }) }); toast(tb.dataset.testG + ' 测速完成'); loadGroups(); }
          catch (e) { toast(e.message, true); tb.disabled = false; tb.textContent = '测速'; }
        };
      });
      root.querySelectorAll('[data-mf-g]').forEach(function (fb) {
        fb.onclick = function () {
          groupMemberFilter[fb.dataset.mfG] = fb.dataset.mfV;
          loadGroups();
        };
      });
      async function persistGroupOrder(newOrder) {
        try {
          await api('/policy/order', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ order: newOrder }) });
          toast('分组顺序已保存');
          loadGroups();
        } catch (e) { toast('保存顺序失败: ' + e.message, true); }
      }
      root.querySelectorAll('[data-mv-g]').forEach(function (mb) {
        mb.onclick = function () {
          var gn = mb.dataset.mvG, dir = Number(mb.dataset.mvDir);
          var idx = groups.indexOf(gn), target = idx + dir;
          if (idx < 0 || target < 0 || target >= groups.length) return;
          var next = groups.slice();
          var tmp = next[idx]; next[idx] = next[target]; next[target] = tmp;
          persistGroupOrder(next);
        };
      });
      var dragSrcGroup = null;
      root.querySelectorAll('[data-grp-card]').forEach(function (card) {
        card.ondragstart = function (e) {
          dragSrcGroup = card.dataset.grpCard;
          card.style.opacity = '0.5';
          if (e.dataTransfer) { e.dataTransfer.effectAllowed = 'move'; e.dataTransfer.setData('text/plain', dragSrcGroup); }
        };
        card.ondragend = function () {
          card.style.opacity = '';
          root.querySelectorAll('[data-grp-card]').forEach(function (c) { c.style.outline = ''; });
          dragSrcGroup = null;
        };
        card.ondragover = function (e) {
          if (!dragSrcGroup || dragSrcGroup === card.dataset.grpCard) return;
          e.preventDefault();
          if (e.dataTransfer) e.dataTransfer.dropEffect = 'move';
          card.style.outline = '2px dashed var(--w-accent)';
        };
        card.ondragleave = function () { card.style.outline = ''; };
        card.ondrop = function (e) {
          e.preventDefault();
          card.style.outline = '';
          var dst = card.dataset.grpCard;
          if (!dragSrcGroup || !dst || dragSrcGroup === dst) return;
          var fromIdx = groups.indexOf(dragSrcGroup), toIdx = groups.indexOf(dst);
          if (fromIdx < 0 || toIdx < 0) return;
          var next = groups.slice();
          next.splice(fromIdx, 1);
          next.splice(toIdx, 0, dragSrcGroup);
          persistGroupOrder(next);
        };
      });
    } catch (e) {
      if (!isViewLoadCurrent(loadToken)) return;
      root.innerHTML = '<div class="wis-card">加载失败：' + esc(e.message) + '</div>';
    }
  }


  async function loadNodesAndSubsPage() {
    var root = document.getElementById('wis-custom-view');
    if (!root) return;
    var loadToken = beginViewLoad();
    root.innerHTML = '<div class="wis-card">加载订阅与节点中…</div>';
    try {
      var res = await Promise.all([api('/providers'), api('/proxies'), api('/nodes/manual').catch(function () { return { items: [] }; })]);
      if (!isViewLoadCurrent(loadToken)) return;
      var provs = res[0].providers || {}, urls = res[0].urls || {}, mounted = res[0].mounted || {};
      var proxies = res[1].proxies || {};
      var manualItems = (res[2] && res[2].items) || [];
      var subNames = Object.keys(provs).filter(function (k) { return provs[k].vehicleType === 'HTTP'; });
      Object.keys(urls).forEach(function (k) { if (subNames.indexOf(k) === -1) subNames.push(k); });

      // Flatten all leaf nodes (both HTTP subscriptions and manual file providers)
      var allNodes = [];
      Object.keys(provs).forEach(function (sn) {
        if (provs[sn].vehicleType !== 'HTTP' && sn !== 'manual-nodes' && sn !== 'manual-yaml') return;
        ((provs[sn] && provs[sn].proxies) || []).forEach(function (n) {
          allNodes.push({ name: n.name, type: n.type || '-', source: (sn === 'manual-nodes' || sn === 'manual-yaml') ? '自建单节点' : sn, delay: getDelay(proxies, n.name) });
        });
      });

      root.innerHTML =
        '<div class="wis-card" style="margin-bottom:14px">' +
          '<div class="wis-card-hd">' +
            '<div class="wis-card-t">订阅管理 <span class="wis-pill acc">' + subNames.length + ' 个订阅 · ' + allNodes.length + ' 节点</span></div>' +
            '<div class="wis-row">' +
              '<button type="button" class="wis-btn sm" id="ns-ref-all">全部刷新</button>' +
              '<button type="button" class="wis-btn sm" id="ns-add-node-btn">＋ 添加单节点</button>' +
              '<button type="button" class="wis-btn sm pri" id="ns-add-btn">＋ 添加订阅</button>' +
            '</div>' +
          '</div>' +
          '<div id="ns-add-node-box" style="display:none;margin-bottom:12px" class="wis-tile">' +
            '<div style="font-weight:700;font-size:12.5px;margin-bottom:6px">手工导入单节点（支持 vless:// · trojan:// · ss:// · vmess:// · hy2:// · tuic:// · socks5:// 或 Clash YAML，支持多行批量）</div>' +
            '<div class="wis-row" style="margin-bottom:8px">' +
              '<input class="wis-inp" id="ns-mn-name" style="flex:0 0 180px;min-width:140px" placeholder="自定义名称（可选，单条时生效）" />' +
              '<button type="button" class="wis-btn sm pri" id="ns-mn-ok">校验并导入节点</button>' +
            '</div>' +
            '<textarea class="wis-inp wis-mono" id="ns-mn-raw" rows="3" style="width:100%;box-sizing:border-box;font-size:12px" placeholder="粘贴单条或多行节点分享链接（如 vless://...、trojan://...、ss://...）或单行 Clash YAML…"></textarea>' +
          '</div>' +
          '<div id="ns-add-box" style="display:none;margin-bottom:12px" class="wis-tile">' +
            '<div class="wis-row">' +
              '<input class="wis-inp" id="ns-new-name" style="flex:0 0 150px;min-width:120px" placeholder="名称 (如 sub-new)" />' +
              '<input class="wis-inp" id="ns-new-url" placeholder="Clash / Mihomo 订阅地址 URL" />' +
              '<label style="font-size:12.5px;display:inline-flex;align-items:center;gap:4px"><input type="checkbox" id="ns-new-mount" checked /> 挂载地区组</label>' +
              '<button type="button" class="wis-btn sm pri" id="ns-new-ok">保存并重载</button>' +
            '</div>' +
          '</div>' +
          '<div style="display:grid;gap:10px">' + subNames.map(function (name) {
            var p = provs[name] || {}, cnt = (p.proxies || []).length, upd = p.updatedAt ? new Date(p.updatedAt).toLocaleString() : '--', isM = !!mounted[name];
            return '<div class="wis-tile">' +
              '<div class="wis-card-hd" style="margin-bottom:8px">' +
                '<div class="wis-card-t"><span>' + esc(name) + '</span><span class="wis-pill ok">' + cnt + ' 节点</span><span class="wis-pill">' + esc(upd) + '</span><span class="wis-pill ' + (isM ? 'acc' : '') + '">' + (isM ? '已挂载地区组' : '仅备用') + '</span></div>' +
                '<div class="wis-row">' +
                  '<button type="button" class="wis-btn sm" data-sm="' + esc(name) + '" data-smv="' + (isM ? '0' : '1') + '">' + (isM ? '取消挂载' : '挂载地区组') + '</button>' +
                  '<button type="button" class="wis-btn sm pri" data-sr="' + esc(name) + '">刷新</button>' +
                  '<button type="button" class="wis-btn sm danger" data-sd="' + esc(name) + '">删除</button>' +
                '</div>' +
              '</div>' +
              '<div class="wis-row"><input class="wis-inp" data-su="' + esc(name) + '" value="' + esc(urls[name] || '') + '" /><button type="button" class="wis-btn sm" data-ss="' + esc(name) + '">保存地址</button></div>' +
            '</div>';
          }).join('') + '</div>' +
          (manualItems.length ? (
            '<div style="margin-top:12px;padding-top:12px;border-top:1px solid var(--w-line)">' +
              '<div style="font-size:12.5px;font-weight:700;margin-bottom:8px">自建单节点库 <span class="wis-pill ok">' + manualItems.length + ' 条</span> <span class="wis-muted" style="font-weight:400;font-size:11.5px">已自动挂载到地区策略组（Mihomo / sing-box 双核通用）</span></div>' +
              '<div style="display:flex;flex-direction:column;gap:6px">' + manualItems.map(function (it) {
                return '<div class="wis-tile" style="padding:8px 12px;display:flex;justify-content:space-between;align-items:center;gap:8px;flex-wrap:wrap">' +
                  '<div style="display:flex;align-items:center;gap:8px;min-width:0">' +
                    '<span class="wis-pill acc wis-mono">' + esc(it.protocol) + '</span>' +
                    '<b style="font-size:12.5px">' + esc(it.name) + '</b>' +
                    '<span class="wis-muted" style="font-size:11px">' + esc(it.created_at || '') + '</span>' +
                  '</div>' +
                  '<button type="button" class="wis-btn sm danger" data-mn-del="' + esc(it.id) + '">删除</button>' +
                '</div>';
              }).join('') + '</div>' +
            '</div>'
          ) : '') +
        '</div>' +
        '<div class="wis-card">' +
          '<div class="wis-card-hd">' +
            '<div class="wis-card-t">全量节点清单</div>' +
            '<div class="wis-row">' +
              '<input class="wis-inp" id="nd-q" style="min-width:180px" placeholder="搜索节点名称或协议…" />' +
              '<select class="wis-sel" id="nd-sort"><option value="name">按名称</option><option value="delay">按延迟</option></select>' +
              '<button type="button" class="wis-btn sm pri" id="nd-test-all">⚡ 全部测速</button>' +
            '</div>' +
          '</div>' +
          '<div class="wis-tbl-wrap"><table class="wis-tbl"><thead><tr><th>节点名称</th><th>协议</th><th>订阅来源</th><th>延迟</th><th>操作</th></tr></thead><tbody id="nd-tbody"></tbody></table></div>' +
        '</div>';

      function renderNodesTbl() {
        var q = (document.getElementById('nd-q').value || '').trim().toLowerCase();
        var sort = document.getElementById('nd-sort').value;
        var list = allNodes.filter(function (n) { return !q || (n.name + ' ' + n.type + ' ' + n.source).toLowerCase().indexOf(q) !== -1; });
        if (sort === 'delay') list.sort(function (a, b) { return (a.delay || 99999) - (b.delay || 99999); });
        else list.sort(function (a, b) { return a.name.localeCompare(b.name); });
        var tb = document.getElementById('nd-tbody');
        tb.innerHTML = list.map(function (n) {
          var cls = n.delay <= 0 ? '' : (n.delay < 120 ? 'ok' : (n.delay < 250 ? 'warn' : 'bad'));
          return '<tr><td style="font-weight:600">' + esc(n.name) + '</td><td><span class="wis-pill">' + esc(n.type) + '</span></td><td><span class="wis-pill acc">' + esc(n.source) + '</span></td><td><span class="wis-pill wis-mono ' + cls + '">' + (n.delay > 0 ? n.delay + 'ms' : '未测') + '</span></td><td><button type="button" class="wis-btn sm" data-nd-test="' + esc(n.name) + '">测速</button></td></tr>';
        }).join('') || '<tr><td colspan="5" class="wis-muted" style="text-align:center">暂无匹配节点</td></tr>';
        tb.querySelectorAll('[data-nd-test]').forEach(function (b) {
          b.onclick = async function () {
            b.disabled = true; b.textContent = '…';
            try { await api('/proxies/delay', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ node: b.dataset.ndTest }) }); loadNodesAndSubsPage(); }
            catch (e) { toast(e.message, true); b.disabled = false; b.textContent = '测速'; }
          };
        });
      }
      renderNodesTbl();
      document.getElementById('nd-q').oninput = renderNodesTbl;
      document.getElementById('nd-sort').onchange = renderNodesTbl;
      document.getElementById('nd-test-all').onclick = async function () {
        var btn = this;
        var q = (document.getElementById('nd-q').value || '').trim().toLowerCase();
        var targets = allNodes.filter(function (n) { return !q || (n.name + ' ' + n.type + ' ' + n.source).toLowerCase().indexOf(q) !== -1; });
        if (!targets.length) return toast('当前没有可测速的节点', true);
        btn.disabled = true;
        var done = 0, okCnt = 0, failCnt = 0, total = targets.length;
        var cursor = 0;
        btn.textContent = '测速中 0/' + total + '…';
        async function worker() {
          while (cursor < total) {
            var item = targets[cursor++];
            try {
              var r = await api('/proxies/delay', {
                method: 'POST',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ node: item.name })
              });
              if (r && r.delay > 0) okCnt++; else failCnt++;
            } catch (e) { failCnt++; }
            done++;
            btn.textContent = '测速中 ' + done + '/' + total + '…';
          }
        }
        var pool = [];
        for (var w = 0; w < Math.min(6, total); w++) pool.push(worker());
        await Promise.all(pool);
        toast('全部测速完成：' + okCnt + ' 个有效' + (failCnt ? ('，' + failCnt + ' 个超时') : ''));
        loadNodesAndSubsPage();
      };

      document.getElementById('ns-add-node-btn').onclick = function () {
        var b = document.getElementById('ns-add-node-box');
        b.style.display = b.style.display === 'none' ? 'block' : 'none';
      };
      document.getElementById('ns-mn-ok').onclick = async function () {
        var btn = this;
        var raw = (document.getElementById('ns-mn-raw').value || '').trim();
        var nm = (document.getElementById('ns-mn-name').value || '').trim();
        if (!raw) return toast('请粘贴节点分享链接或 YAML', true);
        btn.disabled = true; btn.textContent = '校验导入中…';
        try {
          var r = await api('/nodes/manual', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ raw: raw, name: nm }) });
          toast(r.message || '自建节点已导入');
          loadNodesAndSubsPage();
        } catch (e) { toast(e.message, true); btn.disabled = false; btn.textContent = '校验并导入节点'; }
      };
      root.querySelectorAll('[data-mn-del]').forEach(function (b) {
        b.onclick = async function () {
          if (!confirm('确认删除这条自建单节点？')) return;
          try { await api('/nodes/manual/' + encodeURIComponent(b.dataset.mnDel), { method: 'DELETE' }); toast('已删除自建节点'); loadNodesAndSubsPage(); }
          catch (e) { toast(e.message, true); }
        };
      });
      document.getElementById('ns-add-btn').onclick = function () {
        var b = document.getElementById('ns-add-box'); b.style.display = b.style.display === 'none' ? 'block' : 'none';
      };
      document.getElementById('ns-new-ok').onclick = async function () {
        var name = document.getElementById('ns-new-name').value.trim(), url = document.getElementById('ns-new-url').value.trim(), mount = document.getElementById('ns-new-mount').checked;
        if (!name || !url) return toast('请填写名称与地址', true);
        try { await api('/providers/add', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ name: name, url: url, interval: 3600, mount_regions: mount }) }); toast('已添加订阅'); loadNodesAndSubsPage(); } catch (e) { toast(e.message, true); }
      };
      document.getElementById('ns-ref-all').onclick = async function () {
        this.disabled = true; this.textContent = '刷新中…';
        try { for (var i = 0; i < subNames.length; i++) await api('/providers/refresh', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ name: subNames[i] }) }); toast('全部订阅已刷新'); loadNodesAndSubsPage(); }
        catch (e) { toast(e.message, true); this.disabled = false; this.textContent = '全部刷新'; }
      };
      root.querySelectorAll('[data-sm]').forEach(function (b) {
        b.onclick = async function () { try { await api('/providers/mount', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ name: b.dataset.sm, mount: b.dataset.smv === '1' }) }); toast('挂载状态已更新'); loadNodesAndSubsPage(); } catch (e) { toast(e.message, true); } };
      });
      root.querySelectorAll('[data-sr]').forEach(function (b) {
        b.onclick = async function () { b.disabled = true; b.textContent = '…'; try { await api('/providers/refresh', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ name: b.dataset.sr }) }); toast('已刷新 ' + b.dataset.sr); loadNodesAndSubsPage(); } catch (e) { toast(e.message, true); b.disabled = false; b.textContent = '刷新'; } };
      });
      root.querySelectorAll('[data-ss]').forEach(function (b) {
        b.onclick = async function () { var inp = root.querySelector('[data-su="' + b.dataset.ss + '"]'); try { await api('/providers/url', { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ name: b.dataset.ss, url: inp.value.trim() }) }); toast('已保存并重载'); loadNodesAndSubsPage(); } catch (e) { toast(e.message, true); } };
      });
      root.querySelectorAll('[data-sd]').forEach(function (b) {
        b.onclick = async function () { if (!confirm('确认删除订阅「' + b.dataset.sd + '」？')) return; try { await api('/providers/' + encodeURIComponent(b.dataset.sd), { method: 'DELETE' }); toast('已删除'); loadNodesAndSubsPage(); } catch (e) { toast(e.message, true); } };
      });
    } catch (e) {
      if (!isViewLoadCurrent(loadToken)) return;
      root.innerHTML = '<div class="wis-card">加载失败：' + esc(e.message) + '</div>';
    }
  }

  /* ==========================================================================
   * 10.5 Outbound -> ECMP Fast-Path Probe & Multi-Leg Race Manager
   * ========================================================================== */
  async function loadECMPPage() {
    var root = document.getElementById('wis-custom-view');
    if (!root) return;
    var loadToken = beginViewLoad();
    root.innerHTML = '<div class="wis-card">加载 ECMP 快路选路引擎…</div>';
    try {
      var d = await api('/ecmp');
      if (!isViewLoadCurrent(loadToken)) return;
      var items = d.items || [];
      var cands = d.candidates || [];

      function renderSummary(data) {
        return '<div style="display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:10px;margin-bottom:14px">' +
          '<div class="wis-tile"><div class="wis-muted" style="font-size:11.5px">运行中 ECMP 通道</div><div class="wis-mono" style="font-size:20px;font-weight:800;margin-top:4px">' + (data.running_count || 0) + ' / ' + ((data.items || []).length) + '</div></div>' +
          '<div class="wis-tile"><div class="wis-muted" style="font-size:11.5px">累计并发竞速拨号</div><div class="wis-mono" style="font-size:20px;font-weight:800;margin-top:4px">' + (data.total_dials || 0) + '</div></div>' +
          '<div class="wis-tile"><div class="wis-muted" style="font-size:11.5px">综合快路命中率</div><div class="wis-mono" style="font-size:20px;font-weight:800;margin-top:4px;color:var(--w-ok,#22c55e)">' + (data.total_dials ? (data.fast_hit_rate + '%') : '--') + '</div></div>' +
          '<div class="wis-tile"><div class="wis-muted" style="font-size:11.5px">当前活跃连接</div><div class="wis-mono" style="font-size:20px;font-weight:800;margin-top:4px">' + (data.active_conns || 0) + '</div></div>' +
        '</div>';
      }

      function renderItemsTable(list) {
        if (!list.length) {
          return '<div class="wis-tile" style="padding:16px;text-align:center">' +
            '<div style="font-weight:700;margin-bottom:4px">暂未启用 ECMP 快路通道</div>' +
            '<div class="wis-muted" style="font-size:12.5px">先点击上方「🔍 开始 ECMP 探测」找出存在双路快慢分化的节点，再点结果里的「⚡ 生成 ECMP 快路」即可一键接管。</div>' +
          '</div>';
        }
        // 汇总运行统计卡片（自当前进程启动累计）
        var totDials = 0, totFast = 0, totFail = 0, totActive = 0, earliestStart = 0;
        var allRecent = [];
        list.forEach(function (it) {
          var s = it.stats || {};
          totDials += (s.total_dials || 0);
          totFast += (s.fast_hits || 0);
          totFail += (s.failed_dials || 0);
          totActive += (s.active_conns || 0);
          if (s.started_at && (!earliestStart || s.started_at < earliestStart)) earliestStart = s.started_at;
          if (Array.isArray(s.recent_rtt_ms)) allRecent = allRecent.concat(s.recent_rtt_ms);
        });
        var okDials = Math.max(0, totDials - totFail);
        var hitRate = okDials > 0 ? ((totFast * 100) / okDials).toFixed(1) + '%' : '--';
        var failRate = totDials > 0 ? ((totFail * 100) / totDials).toFixed(2) + '%' : '0%';
        var rttRange = '--', rttAvg = '--';
        if (allRecent.length) {
          var rMin = Math.min.apply(null, allRecent);
          var rMax = Math.max.apply(null, allRecent);
          var rSum = allRecent.reduce(function (a, b) { return a + b; }, 0);
          rttRange = rMin.toFixed(2) + ' ~ ' + rMax.toFixed(2) + ' ms';
          rttAvg = '平均 ' + (rSum / allRecent.length).toFixed(2) + ' ms';
        }
        var sinceTxt = '自本次启动';
        if (earliestStart) {
          var sd = new Date(earliestStart * 1000);
          var upSec = Math.max(0, Math.floor(Date.now() / 1000) - earliestStart);
          var upStr = upSec >= 3600 ? (Math.floor(upSec / 3600) + '小时' + Math.floor((upSec % 3600) / 60) + '分') : (Math.max(1, Math.floor(upSec / 60)) + '分钟');
          sinceTxt = String(sd.getMonth() + 1).padStart(2, '0') + '-' + String(sd.getDate()).padStart(2, '0') + ' ' +
            String(sd.getHours()).padStart(2, '0') + ':' + String(sd.getMinutes()).padStart(2, '0') + ' 起 · ' + upStr;
        }
        var statsBar =
          '<div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(145px,1fr));gap:8px;margin-bottom:10px">' +
            '<div class="wis-tile" style="padding:9px 11px"><div class="wis-muted" style="font-size:11px">统计周期</div><div class="wis-mono" style="font-size:13px;font-weight:700;margin-top:3px">' + esc(sinceTxt) + '</div></div>' +
            '<div class="wis-tile" style="padding:9px 11px"><div class="wis-muted" style="font-size:11px">总拨号</div><div class="wis-mono" style="font-size:15px;font-weight:800;margin-top:2px">' + totDials.toLocaleString() + ' <span class="wis-muted" style="font-size:11px;font-weight:500">次</span></div></div>' +
            '<div class="wis-tile" style="padding:9px 11px"><div class="wis-muted" style="font-size:11px">快路命中</div><div class="wis-mono" style="font-size:15px;font-weight:800;margin-top:2px;color:#34d399">' + totFast.toLocaleString() + ' <span class="wis-pill ok" style="font-size:10px;padding:1px 5px">' + hitRate + '</span></div></div>' +
            '<div class="wis-tile" style="padding:9px 11px"><div class="wis-muted" style="font-size:11px">偶发超时失败</div><div class="wis-mono" style="font-size:15px;font-weight:800;margin-top:2px;color:' + (totFail > 0 ? '#fbbf24' : 'inherit') + '">' + totFail.toLocaleString() + ' <span class="wis-muted" style="font-size:11px;font-weight:500">' + failRate + '</span></div></div>' +
            '<div class="wis-tile" style="padding:9px 11px"><div class="wis-muted" style="font-size:11px">当前活跃连接</div><div class="wis-mono" style="font-size:15px;font-weight:800;margin-top:2px;color:#60a5fa">' + totActive + ' <span class="wis-muted" style="font-size:11px;font-weight:500">条</span></div></div>' +
            '<div class="wis-tile" style="padding:9px 11px"><div class="wis-muted" style="font-size:11px">最近 24 次握手 RTT</div><div class="wis-mono" style="font-size:12.5px;font-weight:800;margin-top:2px">' + esc(rttRange) + '</div><div class="wis-muted wis-mono" style="font-size:10.5px">' + esc(rttAvg) + '</div></div>' +
          '</div>';

        return statsBar + '<div class="wis-tbl-wrap"><table class="wis-tbl"><thead><tr>' +
          '<th>ECMP 节点 / 归属组</th><th>本地转发 → 上游</th><th>并发 / 阈值</th><th>快路命中率</th><th>RTT (最小/均/最大)</th><th>活跃 / 状态</th><th style="text-align:right">操作</th>' +
        '</tr></thead><tbody>' +
        list.map(function (it, idx) {
          var st = it.stats || {};
          var rateStr = st.total_dials > 0 ? (st.fast_hit_rate_pct + '% (' + st.fast_hits + '/' + (st.total_dials - st.failed_dials) + ')') : '--';
          var rttStr = st.avg_rtt_ms > 0 ? (st.min_rtt_ms + ' / ' + st.avg_rtt_ms + ' / ' + st.max_rtt_ms + ' ms') : '--';
          var statusPill = !it.enabled ? '<span class="wis-pill">已停用</span>' : (st.running ? '<span class="wis-pill ok">● 运行中</span>' : '<span class="wis-pill bad">异常</span>');
          var errHtml = '';
          if (st.last_error) {
            var eTime = '';
            if (st.last_error_at) {
              var ed = new Date(st.last_error_at * 1000);
              eTime = String(ed.getHours()).padStart(2, '0') + ':' + String(ed.getMinutes()).padStart(2, '0') + ':' + String(ed.getSeconds()).padStart(2, '0');
            }
            var recovered = (st.consec_ok || 0) >= 5;
            errHtml = '<div style="font-size:10.5px;margin-top:3px;color:' + (recovered ? 'var(--w-muted,#94a3b8)' : '#ef4444') + '">' +
              (recovered ? ('历史偶发' + (eTime ? ' (' + eTime + ')' : '') + '：') : ('最近异常' + (eTime ? ' (' + eTime + ')' : '') + '：')) +
              esc(st.last_error) +
            '</div>';
          }
          return '<tr>' +
            '<td><b>' + esc(it.name) + '</b><div class="wis-muted" style="font-size:11px">源: ' + esc(it.source_node) + ' · ' + esc(it.group) + '</div></td>' +
            '<td class="wis-mono" style="font-size:11.5px">127.0.0.1:' + it.local_port + ' → ' + esc(it.target_host) + ':' + it.target_port + '</td>' +
            '<td class="wis-mono" style="font-size:11.5px">' + it.race_count + ' 路 · ≤ ' + it.fast_ms + 'ms</td>' +
            '<td><span class="wis-pill ' + (st.fast_hit_rate_pct >= 90 ? 'ok' : (st.total_dials ? 'warn' : '')) + ' wis-mono">' + esc(rateStr) + '</span></td>' +
            '<td class="wis-mono" style="font-size:11.5px">' + esc(rttStr) + '</td>' +
            '<td>' + statusPill + (st.active_conns > 0 ? (' <span class="wis-pill acc">' + st.active_conns + ' 连接</span>') : '') + errHtml + '</td>' +
            '<td style="text-align:right"><div class="wis-row" style="justify-content:flex-end;gap:5px">' +
              '<button type="button" class="wis-btn sm pri" data-ecmp-cmp="' + idx + '">对比实测</button>' +
              '<button type="button" class="wis-btn sm" data-ecmp-trace-item="' + idx + '">看路由</button>' +
              '<button type="button" class="wis-btn sm" data-ecmp-log="' + idx + '">日志</button>' +
              '<button type="button" class="wis-btn sm" data-ecmp-edit="' + idx + '">调参</button>' +
              '<button type="button" class="wis-btn sm" data-ecmp-tog="' + idx + '">' + (it.enabled ? '停用' : '启用') + '</button>' +
              '<button type="button" class="wis-btn sm danger" data-ecmp-del="' + idx + '">删除</button>' +
            '</div></td>' +
          '</tr>';
        }).join('') + '</tbody></table></div>';
      }

      root.innerHTML =
        '<div id="ecmp-summary">' + renderSummary(d) + '</div>' +
        '<div class="wis-tile" style="padding:10px 14px;margin-bottom:14px;font-size:12.5px;display:flex;align-items:center;gap:8px;flex-wrap:wrap">' +
          '<span class="wis-pill ok">按需拨号 · 空闲零长连接</span>' +
          '<span class="wis-muted">ECMP 通道仅在本地回环待命，<b>空闲时 0 外网连接、0 后台心跳、0 定时探测</b>；仅当实际业务流量命中该节点时临时并发竞速优选快路，连接结束即自动释放，兼顾低延迟与隐蔽性。</span>' +
        '</div>' +
        '<div class="wis-card" style="margin-bottom:14px">' +
          '<div class="wis-card-hd">' +
            '<div class="wis-card-t">第一步：探测节点 ECMP 快慢路 <span class="wis-pill">源 IP: ' + esc(d.bind_ip || '自动') + '</span></div>' +
            '<div class="wis-row" style="gap:6px;flex-wrap:wrap">' +
              '<select class="wis-sel" id="ecmp-probe-node" style="min-width:190px">' +
                '<option value="__all__">探测全部订阅节点 (' + cands.length + ' 个)</option>' +
                cands.map(function (c) { return '<option value="' + esc(c.name) + '">' + esc(c.name) + ' (' + esc(c.group) + ')</option>'; }).join('') +
              '</select>' +
              '<select class="wis-sel" id="ecmp-probe-rounds">' +
                '<option value="8">8 轮握手</option>' +
                '<option value="10" selected>10 轮握手（推荐）</option>' +
                '<option value="12">12 轮握手</option>' +
              '</select>' +
              '<button type="button" class="wis-btn pri" id="ecmp-probe-btn">🔍 开始 ECMP 探测</button>' +
            '</div>' +
          '</div>' +
          '<div class="wis-muted" style="font-size:12px;margin-bottom:10px">通过多轮独立源端口 TCP 握手检测运营商骨干网是否存在快慢路 ECMP 分化，自动识别值得加速的节点并给出推荐快路阈值。</div>' +
          '<div id="ecmp-probe-out"><div class="wis-tile" style="padding:12px;font-size:12.5px">点击右上角 <b>「🔍 开始 ECMP 探测」</b> 开始扫描（全节点并发探测约需 3~5 秒）。</div></div>' +
        '</div>' +
        '<div class="wis-card">' +
          '<div class="wis-card-hd">' +
            '<div class="wis-card-t">第二步：已启用的 ECMP 快路通道 <span class="wis-pill">' + items.length + ' 条</span> <span class="wis-pill ok">按需触发 · 用完即断</span></div>' +
            '<div class="wis-row"><button type="button" class="wis-btn sm" id="ecmp-refresh">刷新</button></div>' +
          '</div>' +
          '<div id="ecmp-items-wrap">' + renderItemsTable(items) + '</div>' +
          '<div id="ecmp-cmp-box" style="margin-top:12px;display:none"></div>' +
        '</div>';

      function openECMPTraceModal(title, payload) {
        openModal('🗺️ ECMP 路由追踪对比 · ' + title,
          '<div id="ecmp-tr-body" class="wis-tile" style="padding:16px">正在对快路与慢路源端口并发执行 TCP 路由追踪（约 5~10 秒）…</div>',
          '<button type="button" class="wis-btn" id="ecmp-tr-close">关闭</button>');
        document.getElementById('ecmp-tr-close').onclick = closeModal;
        api('/ecmp/trace', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(payload)
        }).then(function (r) {
          var el = document.getElementById('ecmp-tr-body');
          if (!el) return;
          var fp = r.fast_path || {}, sp = r.slow_path;
          var fMap = {}, sMap = {}, maxHop = 0;
          (fp.hops || []).forEach(function (h) { fMap[h.hop] = h; if (h.hop > maxHop) maxHop = h.hop; });
          if (sp) (sp.hops || []).forEach(function (h) { sMap[h.hop] = h; if (h.hop > maxHop) maxHop = h.hop; });
          var rows = [];
          for (var hop = 1; hop <= maxHop; hop++) {
            var fh = fMap[hop] || { ip: '-', rtt_ms: '-' };
            var sh = sp ? (sMap[hop] || { ip: '-', rtt_ms: '-' }) : null;
            var diff = !!(sh && fh.ip !== '*' && fh.ip !== '-' && sh.ip !== '*' && sh.ip !== '-' && fh.ip !== sh.ip);
            var rowStyle = diff ? ' style="background:color-mix(in srgb,var(--w-accent) 16%,transparent)"' : '';
            var diffBadge = diff ? ' <span class="wis-pill acc" style="font-size:10px;padding:1px 5px;margin-left:4px">分叉</span>' : '';
            rows.push(
              '<tr' + rowStyle + '>' +
                '<td class="wis-mono" style="width:36px;text-align:center">' + hop + '</td>' +
                '<td class="wis-mono" style="white-space:nowrap">' + esc(fh.ip) + diffBadge + '</td>' +
                '<td class="wis-mono wis-muted" style="white-space:nowrap;text-align:right">' + esc(fh.rtt_ms || '*') + '</td>' +
                (sp ? (
                  '<td class="wis-mono" style="white-space:nowrap;border-left:1px solid var(--w-line);padding-left:12px">' + esc(sh.ip) + diffBadge + '</td>' +
                  '<td class="wis-mono wis-muted" style="white-space:nowrap;text-align:right">' + esc(sh.rtt_ms || '*') + '</td>'
                ) : '') +
              '</tr>'
            );
          }
          el.outerHTML = '<div style="display:flex;flex-direction:column;gap:10px">' +
            '<div class="wis-row" style="justify-content:space-between;flex-wrap:wrap;gap:6px;font-size:12px">' +
              '<span class="wis-muted">目标：<span class="wis-mono">' + esc(r.target) + '</span> · 快慢落差：<b class="wis-mono">' + r.spread_ms + ' ms</b></span>' +
              '<div class="wis-row" style="gap:6px">' +
                '<span class="wis-pill ok wis-mono">⚡ 快路 sport=' + fp.sport + ' · ' + fp.rtt_ms + 'ms</span>' +
                (sp ? ('<span class="wis-pill warn wis-mono">🐢 慢路 sport=' + sp.sport + ' · ' + sp.rtt_ms + 'ms</span>') : '') +
              '</div>' +
            '</div>' +
            '<div style="overflow-x:auto;border:1px solid var(--w-line);border-radius:12px">' +
              '<table class="wis-tbl" style="width:100%;min-width:0;font-size:12px;margin:0">' +
                '<thead><tr>' +
                  '<th style="width:36px;text-align:center">跳</th>' +
                  '<th style="color:#22c55e">⚡ 快路路由 IP</th>' +
                  '<th style="text-align:right">延迟</th>' +
                  (sp ? '<th style="color:#f59e0b;border-left:1px solid var(--w-line);padding-left:12px">🐢 慢路路由 IP</th><th style="text-align:right">延迟</th>' : '') +
                '</tr></thead>' +
                '<tbody>' + rows.join('') + '</tbody>' +
              '</table>' +
            '</div>' +
          '</div>';
        }).catch(function (e) {
          var el = document.getElementById('ecmp-tr-body');
          if (el) el.textContent = '路由追踪失败：' + e.message;
        });
      }

      function bindItemButtons(curItems) {
        var wrap = document.getElementById('ecmp-items-wrap');
        if (!wrap) return;
        wrap.querySelectorAll('[data-ecmp-trace-item]').forEach(function (b) {
          b.onclick = function () {
            var it = curItems[Number(b.dataset.ecmpTraceItem)];
            openECMPTraceModal(it.name, { target_host: it.target_host, target_port: it.target_port });
          };
        });
        wrap.querySelectorAll('[data-ecmp-log]').forEach(function (b) {
          b.onclick = function () {
            var it = curItems[Number(b.dataset.ecmpLog)];
            var evs = (it.stats && Array.isArray(it.stats.events)) ? it.stats.events : [];
            var bodyHtml = evs.length
              ? '<div style="display:flex;flex-direction:column;gap:6px;max-height:55vh;overflow:auto">' + evs.map(function (ev) {
                var d = new Date((ev.ts || 0) * 1000);
                var ts = String(d.getMonth() + 1).padStart(2, '0') + '-' + String(d.getDate()).padStart(2, '0') + ' ' +
                  String(d.getHours()).padStart(2, '0') + ':' + String(d.getMinutes()).padStart(2, '0') + ':' + String(d.getSeconds()).padStart(2, '0');
                var cls = ev.level === 'warn' ? 'warn' : (ev.level === 'ok' ? 'ok' : 'acc');
                var lbl = ev.level === 'warn' ? '异常' : (ev.level === 'ok' ? '恢复' : '信息');
                return '<div class="wis-tile" style="padding:8px 10px;display:flex;align-items:flex-start;gap:8px;font-size:12px">' +
                  '<span class="wis-pill ' + cls + '" style="flex:none;font-size:10.5px">' + lbl + '</span>' +
                  '<span class="wis-mono wis-muted" style="flex:none;font-size:11px">' + ts + '</span>' +
                  '<span style="flex:1;line-height:1.45">' + esc(ev.msg || '') + '</span>' +
                '</div>';
              }).join('') + '</div>'
              : '<div class="wis-muted" style="text-align:center;padding:24px 0">暂无运行事件日志</div>';
            var m = openModal('📜 ECMP 运行日志 · ' + esc(it.name), bodyHtml, '<button type="button" class="wis-btn" id="ecmp-log-close">关闭</button>');
            var cb = document.getElementById('ecmp-log-close');
            if (cb) cb.onclick = closeModal;
            void m;
          };
        });
        wrap.querySelectorAll('[data-ecmp-cmp]').forEach(function (b) {
          b.onclick = async function () {
            var it = curItems[Number(b.dataset.ecmpCmp)];
            b.disabled = true; b.textContent = '对比测速中…';
            var box = document.getElementById('ecmp-cmp-box');
            box.style.display = '';
            box.innerHTML = '<div class="wis-tile">正在对 <b>' + esc(it.name) + '</b> 执行 10 轮直连 vs 10 轮 ' + it.race_count + ' 路 ECMP 并发竞速对比…</div>';
            try {
              var r = await api('/ecmp/' + encodeURIComponent(it.id) + '/compare', { method: 'POST' });
              var dr = r.direct || {}, er = r.ecmp || {};
              box.innerHTML =
                '<div class="wis-tile" style="border-color:color-mix(in srgb,var(--w-accent) 45%,var(--w-line))">' +
                  '<div class="wis-row" style="justify-content:space-between;margin-bottom:8px"><b>📊 实测对比：' + esc(it.name) + ' (' + esc(it.target_host) + ':' + it.target_port + ')</b><span class="wis-pill ok">ECMP 快路命中率 ' + er.fast_hit_rate + '%</span></div>' +
                  '<div style="display:grid;grid-template-columns:1fr 1fr;gap:10px">' +
                    '<div class="wis-tile"><div style="font-weight:700;margin-bottom:4px">直连原节点 (1 路 · 10 次)</div>' +
                      '<div class="wis-mono" style="font-size:12.5px">最小 ' + dr.min_ms + 'ms · 平均 <b>' + dr.avg_ms + 'ms</b> · 最大 ' + dr.max_ms + 'ms（踩慢路 ' + dr.slow_count + '/' + dr.ok_count + '）</div>' +
                      '<div class="wis-muted wis-mono" style="font-size:11px;margin-top:4px">样本: ' + esc((dr.samples || []).join(', ')) + '</div>' +
                    '</div>' +
                    '<div class="wis-tile"><div style="font-weight:700;margin-bottom:4px;color:var(--w-ok,#22c55e)">⚡ ECMP 竞速 (' + it.race_count + ' 路 · 10 次)</div>' +
                      '<div class="wis-mono" style="font-size:12.5px">最小 ' + er.min_ms + 'ms · 平均 <b>' + er.avg_ms + 'ms</b> · 最大 ' + er.max_ms + 'ms（命中 ' + er.fast_hits + '/' + er.ok_count + '）</div>' +
                      '<div class="wis-muted wis-mono" style="font-size:11px;margin-top:4px">样本: ' + esc((er.samples || []).join(', ')) + '</div>' +
                    '</div>' +
                  '</div>' +
                '</div>';
            } catch (e) { box.innerHTML = '<div class="wis-tile">对比失败：' + esc(e.message) + '</div>'; }
            finally { b.disabled = false; b.textContent = '对比实测'; }
          };
        });
        wrap.querySelectorAll('[data-ecmp-edit]').forEach(function (b) {
          b.onclick = function () {
            var it = curItems[Number(b.dataset.ecmpEdit)];
            var body =
              '<div style="display:flex;flex-direction:column;gap:12px">' +
                '<div><div class="wis-muted" style="margin-bottom:4px;font-weight:700">节点显示名称</div><input class="wis-inp" id="ee-name" style="width:100%;box-sizing:border-box" value="' + esc(it.name) + '" /></div>' +
                '<div style="display:grid;grid-template-columns:1fr 1fr;gap:10px">' +
                  '<div><div class="wis-muted" style="margin-bottom:4px;font-weight:700">并发竞速路数 (2-8)</div><input class="wis-inp" id="ee-race" type="number" min="2" max="8" style="width:100%;box-sizing:border-box" value="' + it.race_count + '" /></div>' +
                  '<div><div class="wis-muted" style="margin-bottom:4px;font-weight:700">快路判定阈值 (ms)</div><input class="wis-inp" id="ee-fast" type="number" min="10" max="1000" style="width:100%;box-sizing:border-box" value="' + it.fast_ms + '" /></div>' +
                '</div>' +
              '</div>';
            openModal('调整 ECMP 参数 · ' + it.name, body,
              '<button type="button" class="wis-btn" id="ee-cancel">取消</button>' +
              '<button type="button" class="wis-btn pri" id="ee-save">保存并生效</button>');
            document.getElementById('ee-cancel').onclick = closeModal;
            document.getElementById('ee-save').onclick = async function () {
              this.disabled = true;
              try {
                await api('/ecmp/' + encodeURIComponent(it.id), {
                  method: 'PUT',
                  headers: { 'Content-Type': 'application/json' },
                  body: JSON.stringify({
                    name: document.getElementById('ee-name').value.trim(),
                    race_count: parseInt(document.getElementById('ee-race').value, 10) || 4,
                    fast_ms: parseInt(document.getElementById('ee-fast').value, 10) || 43
                  })
                });
                toast('ECMP 参数已更新并生效');
                closeModal();
                loadECMPPage();
              } catch (e) { toast('保存失败: ' + e.message, true); this.disabled = false; }
            };
          };
        });
        wrap.querySelectorAll('[data-ecmp-tog]').forEach(function (b) {
          b.onclick = async function () {
            var it = curItems[Number(b.dataset.ecmpTog)];
            b.disabled = true;
            try {
              await api('/ecmp/' + encodeURIComponent(it.id), {
                method: 'PUT',
                headers: { 'Content-Type': 'application/json' },
                body: JSON.stringify({ enabled: !it.enabled })
              });
              toast(it.enabled ? '已停用该 ECMP 通道' : '已启用该 ECMP 通道');
              loadECMPPage();
            } catch (e) { toast('操作失败: ' + e.message, true); b.disabled = false; }
          };
        });
        wrap.querySelectorAll('[data-ecmp-del]').forEach(function (b) {
          b.onclick = async function () {
            var it = curItems[Number(b.dataset.ecmpDel)];
            if (!confirm('确认删除 ECMP 通道「' + it.name + '」并从 Mihomo 节点组移除？')) return;
            b.disabled = true;
            try {
              await api('/ecmp/' + encodeURIComponent(it.id), { method: 'DELETE' });
              toast('已删除并热重载 Mihomo');
              loadECMPPage();
            } catch (e) { toast('删除失败: ' + e.message, true); b.disabled = false; }
          };
        });
      }

      bindItemButtons(items);
      document.getElementById('ecmp-refresh').onclick = loadECMPPage;

      document.getElementById('ecmp-probe-btn').onclick = async function () {
        var btn = this;
        var sel = document.getElementById('ecmp-probe-node').value;
        var rounds = parseInt(document.getElementById('ecmp-probe-rounds').value, 10) || 10;
        var out = document.getElementById('ecmp-probe-out');
        btn.disabled = true; btn.textContent = '探测中…';
        out.innerHTML = '<div class="wis-tile">正在并发执行多轮 TCP 握手探测（每个节点 ' + rounds + ' 轮），请稍候 3~5 秒…</div>';
        try {
          var payload = sel === '__all__' ? { all: true, rounds: rounds } : { node: sel, rounds: rounds };
          var res = await api('/ecmp/probe', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(payload) });
          var list = res.results || [];
          if (!list.length) { out.innerHTML = '<div class="wis-tile">未返回探测结果</div>'; return; }
          out.innerHTML = '<div class="wis-tbl-wrap"><table class="wis-tbl"><thead><tr>' +
            '<th>节点 / 地区组</th><th>目标 IP:端口</th><th>最小 / 均 / 最大 RTT</th><th>快慢落差</th><th>ECMP 诊断结论</th><th style="text-align:right">操作</th>' +
          '</tr></thead><tbody>' +
          list.map(function (r, idx) {
            var badgeCls = r.verdict === 'strong' ? 'bad' : (r.verdict === 'medium' ? 'warn' : (r.verdict === 'jitter' ? 'info' : (r.verdict === 'steady' ? 'ok' : '')));
            var badgeTxt = r.verdict === 'strong' ? '🔥 实锤双路 ECMP' : (r.verdict === 'medium' ? '🟡 可选优化' : (r.verdict === 'jitter' ? '🌊 延迟抖动' : (r.verdict === 'steady' ? '✅ 单路已稳' : '❌ 不可达')));
            var actBtn = r.verdict === 'failed'
              ? '<span class="wis-muted" style="font-size:11px">无法加速</span>'
              : ('<div class="wis-row" style="justify-content:flex-end;gap:5px">' +
                '<button type="button" class="wis-btn sm" data-ecmp-trace-probe="' + idx + '">看路由</button>' +
                (r.already_enabled
                  ? '<span class="wis-pill ok">已启用 ECMP</span>'
                  : '<button type="button" class="wis-btn sm ' + (r.verdict === 'strong' ? 'pri' : '') + '" data-ecmp-create="' + idx + '">⚡ 生成 ECMP 快路</button>') +
                '</div>');
            return '<tr>' +
              '<td><b>' + esc(r.node) + '</b><div class="wis-muted" style="font-size:11px">' + esc(r.group) + ' · ' + esc(r.type) + '</div></td>' +
              '<td class="wis-mono" style="font-size:11.5px">' + esc((r.resolved_ip || r.server) + ':' + r.port) + '</td>' +
              '<td class="wis-mono" style="font-size:11.5px">' + (r.ok_count ? (r.min_ms + ' / ' + r.avg_ms + ' / ' + r.max_ms + ' ms') : '--') + '</td>' +
              '<td class="wis-mono" style="font-weight:700">' + (r.ok_count ? (r.spread_ms + ' ms') : '--') + '</td>' +
              '<td><span class="wis-pill ' + badgeCls + '">' + badgeTxt + '</span><div class="wis-muted" style="font-size:11px;margin-top:3px">' + esc(r.verdict_text) + '</div></td>' +
              '<td style="text-align:right">' + actBtn + '</td>' +
            '</tr>';
          }).join('') + '</tbody></table></div>';

          out.querySelectorAll('[data-ecmp-trace-probe]').forEach(function (tb) {
            tb.onclick = function () {
              var r = list[Number(tb.dataset.ecmpTraceProbe)];
              openECMPTraceModal(r.node, { node: r.node, target_host: r.resolved_ip || r.server, target_port: r.port });
            };
          });
          out.querySelectorAll('[data-ecmp-create]').forEach(function (cb) {
            cb.onclick = async function () {
              var r = list[Number(cb.dataset.ecmpCreate)];
              cb.disabled = true; cb.textContent = '创建并接入中…';
              try {
                await api('/ecmp', {
                  method: 'POST',
                  headers: { 'Content-Type': 'application/json' },
                  body: JSON.stringify({
                    source_node: r.node,
                    group: r.group,
                    race_count: 4,
                    fast_ms: r.recommended_fast_ms || 43
                  })
                });
                toast('已为 ' + r.node + ' 生成 ECMP 快路并挂载至 ' + r.group);
                loadECMPPage();
              } catch (e) { toast('创建失败: ' + e.message, true); cb.disabled = false; cb.textContent = '⚡ 生成 ECMP 快路'; }
            };
          });
        } catch (e) {
          out.innerHTML = '<div class="wis-tile">探测失败：' + esc(e.message) + '</div>';
        } finally {
          btn.disabled = false; btn.textContent = '🔍 开始 ECMP 探测';
        }
      };

      if (window._ldmEcmpTimer) clearInterval(window._ldmEcmpTimer);
      window._ldmEcmpTimer = setInterval(async function () {
        if (!isViewLoadCurrent(loadToken) || curSection !== 'outbound' || curTab !== 'ecmp' || !document.getElementById('ecmp-summary')) {
          clearInterval(window._ldmEcmpTimer);
          window._ldmEcmpTimer = null;
          return;
        }
        try {
          var fresh = await api('/ecmp');
          if (!isViewLoadCurrent(loadToken)) return;
          var sEl = document.getElementById('ecmp-summary');
          var wEl = document.getElementById('ecmp-items-wrap');
          if (sEl) sEl.innerHTML = renderSummary(fresh);
          if (wEl) { wEl.innerHTML = renderItemsTable(fresh.items || []); bindItemButtons(fresh.items || []); }
        } catch (e) {}
      }, 5000);
    } catch (e) {
      if (!isViewLoadCurrent(loadToken)) return;
      root.innerHTML = '<div class="wis-card">加载 ECMP 页面失败：' + esc(e.message) + '</div>';
    }
  }

  /* ==========================================================================
   * 11. Rules -> Proxy Rules + Dry-Run Card
   * ========================================================================== */
  function ruleLayerInfo(it) {
    var key = String(it.key || '').toLowerCase();
    var k = String((it.key || '') + ' ' + (it.name || '') + ' ' + (it.url || '')).toLowerCase();
    if (it.kind === 'mrs_ipcidr' || it.kind === 'yaml_ipcidr') {
      if (key === 'mrs-private-ip' || k.indexOf('private') !== -1) return { rank: 50, label: 'L5 私有IP', cls: 'ok' };
      if (key === 'mrs-cn-ip' || k.indexOf('/geoip/cn.') !== -1) return { rank: 60, label: 'L5 国内IP', cls: 'ok' };
      return { rank: 54, label: 'L5 海外IP', cls: '' };
    }
    if (it.target === 'REJECT' || key === 'mrs-ads' || k.indexOf('block-quic') !== -1) return { rank: 5, label: 'L1 拦截', cls: 'warn' };
    if (key === 'mrs-private' || k.indexOf('private') !== -1) return { rank: 8, label: 'L1 私有直连', cls: 'ok' };
    if (it.kind === 'custom') return { rank: 12, label: 'L1 自定义', cls: 'warn' };
    if (key === 'mrs-gfw') return { rank: 42, label: 'L4 GFW兜底', cls: 'acc' };
    if (key === 'mrs-non-cn' || k.indexOf('geolocation-!cn') !== -1) return { rank: 44, label: 'L4 海外兜底', cls: 'acc' };
    if (key === 'mrs-cn' || k.indexOf('/geosite/cn.') !== -1) return { rank: 40, label: 'L4 国内兜底', cls: 'ok' };
    if (/@cn|-cn$|game-dl|tracker|mrs-pt|apple-update|ai-cn|bilibili/.test(key) || (it.target === 'DIRECT' && /国内|直连|下载|pt|tracker/.test(k))) {
      return { rank: 16, label: 'L2 国内直连', cls: 'ok' };
    }
    if (/mrs-ai-noncn|mrs-social-noncn|mrs-dev|mrs-google$|mrs-apple$|mrs-microsoft$|mrs-steam$|mrs-games$|mrs-entertainment|mrs-comm/.test(key)) {
      return { rank: 32, label: 'L3 生态大类', cls: 'acc' };
    }
    return { rank: 22, label: 'L2 细分业务', cls: 'acc' };
  }
  function countPinnedRules(list) {
    var n = 0;
    for (var i = 0; i < list.length; i++) { if (list[i] && list[i].pinned) n++; else break; }
    return n;
  }
  function enforcePinnedRulesDraft(list) {
    var pinned = [], normal = [];
    for (var i = 0; i < list.length; i++) {
      if (list[i] && list[i].pinned) pinned.push(list[i]);
      else normal.push(list[i]);
    }
    list.length = 0;
    pinned.forEach(function (x) { list.push(x); });
    normal.forEach(function (x) { list.push(x); });
  }
  function sortRulesRespectPinned(list) {
    var pinned = [], normal = [];
    for (var i = 0; i < list.length; i++) {
      if (list[i] && list[i].pinned) pinned.push(list[i]);
      else normal.push(list[i]);
    }
    normal.sort(function (a, b) { return ruleLayerInfo(a).rank - ruleLayerInfo(b).rank; });
    list.length = 0;
    pinned.forEach(function (x) { list.push(x); });
    normal.forEach(function (x) { list.push(x); });
  }
  function insertRuleSmart(list, item) {
    enforcePinnedRulesDraft(list);
    var pinCount = countPinnedRules(list);
    if (item && item.pinned) {
      list.splice(pinCount, 0, item);
      return;
    }
    var r = ruleLayerInfo(item).rank, pos = list.length;
    for (var i = pinCount; i < list.length; i++) { if (ruleLayerInfo(list[i]).rank > r) { pos = i; break; } }
    list.splice(pos, 0, item);
  }

  async function loadRulesPage(keepDraft) {
    var root = document.getElementById('wis-custom-view');
    if (!root) return;
    var loadToken = beginViewLoad();
    if (!keepDraft) root.innerHTML = '<div class="wis-card">加载分流规则中…</div>';
    try {
      var res = await Promise.all([api('/rules/managed'), api('/rules'), api('/proxies')]);
      if (!isViewLoadCurrent(loadToken)) return;
      if (!keepDraft) managedRulesRevision = (res[0] && res[0].revision) || '';
      if (!keepDraft || !managedRulesDraft) managedRulesDraft = (res[0].items || []).slice();
      presetRulesCache = res[0].presets || [];
      var d = res[1] || {}, liveProxies = (res[2] && res[2].proxies) || {};
      var dynGroups = [];
      ['🚀 默认代理', '🇯🇵 日本节点', '🇭🇰 香港节点', '🇸🇬 新加坡节点', '🇹🇼 台湾节点', '🇺🇸 美国节点'].forEach(function (k) { if (liveProxies[k]) dynGroups.push(k); });
      Object.keys(liveProxies).forEach(function (k) { if (isGroupType(liveProxies[k].type) && !isHiddenInternalGroup(k, liveProxies[k]) && k !== 'GLOBAL' && k !== '🐟 漏网之鱼' && dynGroups.indexOf(k) === -1) dynGroups.push(k); });
      var builtInSet = { DIRECT: true, REJECT: true, 'REJECT-DROP': true, COMPATIBLE: true, PASS: true, GLOBAL: true };
      var dynNodes = Object.keys(liveProxies).filter(function (k) {
        var p = liveProxies[k];
        return p && !isGroupType(p.type) && !builtInSet[k];
      }).sort();
      ruleTargets = dynGroups.concat(['DIRECT', 'REJECT'], dynNodes);

      function renderTargetOptions(selected) {
        var known = {};
        var grpHtml = '<optgroup label="策略组">' + dynGroups.map(function (t) {
          known[t] = true;
          return '<option value="' + esc(t) + '" ' + (selected === t ? 'selected' : '') + '>' + esc(fmtTarget(t)) + '</option>';
        }).join('') + '</optgroup>';
        var actHtml = '<optgroup label="基础动作">' + ['DIRECT', 'REJECT'].map(function (t) {
          known[t] = true;
          return '<option value="' + esc(t) + '" ' + (selected === t ? 'selected' : '') + '>' + esc(fmtTarget(t)) + '</option>';
        }).join('') + '</optgroup>';
        var nodeHtml = dynNodes.length ? ('<optgroup label="自定义指定单节点 (' + dynNodes.length + ')">' + dynNodes.map(function (n) {
          known[n] = true;
          var p = liveProxies[n] || {};
          var ms = (Array.isArray(p.history) && p.history.length) ? Number(p.history[p.history.length - 1].delay || 0) : 0;
          var extra = [p.type || '', ms > 0 ? (ms + 'ms') : ''].filter(Boolean).join(' · ');
          return '<option value="' + esc(n) + '" ' + (selected === n ? 'selected' : '') + '>' + esc(n + (extra ? (' (' + extra + ')') : '')) + '</option>';
        }).join('') + '</optgroup>') : '';
        var customSelHtml = (selected && !known[selected]) ? ('<optgroup label="当前自定义"><option value="' + esc(selected) + '" selected>' + esc(selected) + '</option></optgroup>') : '';
        return grpHtml + actHtml + nodeHtml + customSelHtml;
      }

      var existingKeys = {}; managedRulesDraft.forEach(function (it) { existingKeys[it.key] = true; });
      var availPresets = presetRulesCache.filter(function (p) { return !existingKeys[p.key]; });

      function renderRuleLiveProxyBadge(target) {
        if (target === 'DIRECT') {
          return '<span class="wis-pill ok" style="font-size:11px;padding:2px 8px;flex:none" title="直接走宽带本地直连">↳ 本地直连</span>';
        }
        if (target === 'REJECT') {
          return '<span class="wis-pill warn" style="font-size:11px;padding:2px 8px;flex:none" title="拦截丢弃该类流量">↳ 拦截丢弃</span>';
        }
        var chain = [target];
        var cur = target;
        var seen = {};
        for (var hop = 0; hop < 6; hop++) {
          if (!cur || seen[cur]) break;
          seen[cur] = true;
          var p = liveProxies[cur];
          if (!p || !p.now) break;
          cur = p.now;
          chain.push(cur);
        }
        var leaf = chain[chain.length - 1];
        if (leaf === 'DIRECT') {
          return '<span class="wis-pill ok" style="font-size:11px;padding:2px 8px;flex:none" title="链路：' + esc(chain.join(' → ')) + '">↳ 本地直连</span>';
        }
        if (leaf === 'REJECT') {
          return '<span class="wis-pill warn" style="font-size:11px;padding:2px 8px;flex:none" title="链路：' + esc(chain.join(' → ')) + '">↳ 拦截丢弃</span>';
        }
        var leafObj = liveProxies[leaf];
        var delayMs = 0;
        if (leafObj && Array.isArray(leafObj.history) && leafObj.history.length) {
          delayMs = Number(leafObj.history[leafObj.history.length - 1].delay || 0);
        }
        var delayHtml = '';
        if (delayMs > 0) {
          var dCol = delayMs <= 80 ? '#34d399' : (delayMs <= 180 ? '#fbbf24' : '#f87171');
          var dBg = delayMs <= 80 ? 'rgba(52,211,153,.14)' : (delayMs <= 180 ? 'rgba(251,191,36,.15)' : 'rgba(248,113,113,.16)');
          delayHtml = '<span class="wis-mono" style="margin-left:6px;padding:1px 6px;border-radius:999px;font-weight:700;font-size:10.5px;color:' + dCol + ';background:' + dBg + '">' + delayMs + 'ms</span>';
        }
        var isDirectNode = leaf === target && leafObj && !isGroupType(leafObj.type);
        var displayText = isDirectNode ? ('↳ 单节点: ' + leaf) : ('↳ ' + leaf);
        return '<span class="wis-pill acc wis-mono" data-r-go-group="1" style="display:inline-flex;align-items:center;font-size:11px;padding:2px 9px;flex:none;cursor:pointer;max-width:340px" title="实际链路：' + esc(chain.join(' → ')) + (delayMs > 0 ? (' (' + delayMs + 'ms)') : '') + ' · 点击前往节点组切换"><span style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap">' + esc(displayText) + '</span>' + delayHtml + '</span>';
      }

      function renderRuleRegionHint(it) {
        if (!it || !it.enabled) return '';
        var cur = it.target || '';
        var seen = {};
        for (var hop = 0; hop < 6; hop++) {
          if (!cur || seen[cur]) break;
          seen[cur] = true;
          var p = liveProxies[cur];
          if (!p || !p.now) break;
          cur = p.now;
        }
        var leaf = String(cur || '');
        var id = String(it.id || '').toLowerCase();
        var key = String(it.key || '').toLowerCase();
        var isHK = /香港|^HK[-_\s]/i.test(leaf) || /香港/.test(it.target || '');
        var isTW = /台湾|^TW[-_\s]/i.test(leaf) || /台湾/.test(it.target || '');
        if ((['openai', 'anthropic', 'gemini', 'xai', 'ai-other', 'tiktok'].indexOf(id) >= 0 || /openai|anthropic|gemini|xai|tiktok/.test(key)) && isHK) {
          return '<span class="wis-pill warn" style="font-size:11px;padding:2px 8px;margin-left:6px" title="该服务屏蔽香港节点，请改选新加坡/日本/台湾/美国">⚠️ 香港不支持 · 建议换区</span>';
        }
        if ((id === 'bahamut' || /bahamut/.test(key)) && !isTW) {
          return '<span class="wis-pill warn" style="font-size:11px;padding:2px 8px;margin-left:6px" title="动画疯仅限台湾原生节点">⚠️ 仅限台湾节点</span>';
        }
        return '';
      }

      // Map real Mihomo rule hitCount from /api/mam/rules
      var hitMap = {};
      var totalHits = 0;
      ((d && d.rules) || []).forEach(function (lr) {
        var hc = (lr && lr.extra && Number(lr.extra.hitCount || 0)) || 0;
        var pl = (lr && lr.payload) || '';
        if (pl) hitMap[pl] = (hitMap[pl] || 0) + hc;
        totalHits += hc;
      });
      function fmtNum(n) { return Number(n || 0).toLocaleString(); }
      function renderHitRing(pct) {
        var r = 6.5, c = 2 * Math.PI * r;
        var p = Math.max(0, Math.min(100, pct));
        var dash = (p / 100) * c;
        return '<svg class="rl-ring" width="16" height="16" viewBox="0 0 18 18"><circle cx="9" cy="9" r="' + r + '" fill="none" stroke="rgba(148,163,184,.22)" stroke-width="2.2"/><circle cx="9" cy="9" r="' + r + '" fill="none" stroke="var(--w-accent)" stroke-width="2.2" stroke-linecap="round" stroke-dasharray="' + dash.toFixed(1) + ' ' + c.toFixed(1) + '" transform="rotate(-90 9 9)"/></svg>';
      }

      var rowsHtml = managedRulesDraft.map(function (it, idx) {
        var layer = ruleLayerInfo(it);
        var opts = renderTargetOptions(it.target);
        var hits = hitMap[it.key] || 0;
        var pct = totalHits > 0 ? (hits * 100 / totalHits) : 0;
        var pctStr = pct > 0 ? (pct >= 10 ? pct.toFixed(1) : (pct >= 0.1 ? pct.toFixed(1) : '<0.1')) + '%' : '0%';
        var tgtCls = it.target === 'DIRECT' ? 'is-dir' : (it.target === 'REJECT' ? 'is-rej' : 'is-prx');
        var pinStyle = it.pinned ? ' style="border-left:3px solid var(--w-accent);background:rgba(56,189,248,.045)"' : '';
        return '<div class="rl-row' + (it.enabled ? '' : ' is-off') + '" draggable="true" data-r-idx="' + idx + '"' + pinStyle + '>' +
          '<div class="rl-col-idx" title="拖拽调整优先级"><span class="rl-drag">⋮⋮</span><span class="wis-mono">' + (idx + 1) + '</span></div>' +
          '<div class="rl-col-main">' +
            '<div class="rl-name-line">' +
              (it.pinned ? '<span class="wis-pill acc" style="font-size:10px;padding:1px 6px" title="已置顶：固定在列表最上方，不会被新规则挤下去">📌 置顶</span>' : '') +
              '<span class="rl-name">' + esc(it.name) + '</span>' +
              '<span class="wis-pill ' + layer.cls + '" style="font-size:10px;padding:1px 6px">' + layer.label + '</span>' +
              '<span class="rl-live-wrap" data-r-live-node="' + idx + '">' + renderRuleLiveProxyBadge(it.target) + renderRuleRegionHint(it) + '</span>' +
            '</div>' +
            '<div class="rl-sub-line">' +
              (it.key ? '<span class="wis-mono">' + esc(it.key) + '</span>' : '') +
              (it.desc ? '<span> · ' + esc(it.desc) + '</span>' : '') +
            '</div>' +
          '</div>' +
          '<div class="rl-col-hit wis-mono">' + (hits > 0 ? (fmtNum(hits) + ' 次') : '<span class="wis-faint">—</span>') + '</div>' +
          '<div class="rl-col-pct wis-mono">' + renderHitRing(pct) + '<span>' + pctStr + '</span></div>' +
          '<div class="rl-col-act"><select class="wis-sel rl-sel ' + tgtCls + '" data-r-t="' + idx + '">' + opts + '</select></div>' +
          '<div class="rl-col-en"><button type="button" class="rl-switch' + (it.enabled ? ' on' : '') + '" data-r-tog="' + idx + '" role="switch" aria-checked="' + (it.enabled ? 'true' : 'false') + '" title="' + (it.enabled ? '已启用，点击停用' : '已停用，点击启用') + '"><i></i></button></div>' +
          '<div class="rl-col-ops">' +
            '<button type="button" class="rl-ico-btn' + (it.pinned ? ' pri' : '') + '" data-r-pin="' + idx + '" title="' + (it.pinned ? '取消置顶' : '置顶此规则（锁定在最上方）') + '" style="' + (it.pinned ? 'color:var(--w-accent);border-color:var(--w-accent)' : '') + '">📌</button>' +
            '<button type="button" class="rl-ico-btn" data-r-up="' + idx + '" ' + (idx === 0 ? 'disabled' : '') + ' title="上移">↑</button>' +
            '<button type="button" class="rl-ico-btn" data-r-dn="' + idx + '" ' + (idx === managedRulesDraft.length - 1 ? 'disabled' : '') + ' title="下移">↓</button>' +
            '<button type="button" class="rl-ico-btn danger" data-r-del="' + idx + '" title="删除">🗑</button>' +
          '</div>' +
        '</div>';
      }).join('');

      root.innerHTML =
        // 1. Domain Dry-Run Card
        '<div class="wis-card" style="margin-bottom:14px">' +
          '<div class="wis-card-hd" style="margin-bottom:8px"><div class="wis-card-t">路由探测 (Dry-Run) <span class="wis-pill acc">实时预测 + DNS 溯源</span></div></div>' +
          '<div class="wis-row">' +
            '<input class="wis-inp" id="dr-host" value="' + esc(pendingDryRunHost) + '" placeholder="输入域名探测命中规则与出口（如 youtube.com、openai.com、baidu.com）…" />' +
            '<button type="button" class="wis-btn pri" id="dr-go">立即探测</button>' +
          '</div>' +
          '<div id="dr-res" style="margin-top:10px"></div>' +
        '</div>' +
        // 2. Managed Ruleset Table
        '<div class="wis-card" style="margin-bottom:14px">' +
          '<div class="wis-card-hd">' +
            '<div class="wis-card-t">托管分流规则（' + managedRulesDraft.filter(function (x) { return x.enabled; }).length + ' / ' + managedRulesDraft.length + ' 启用）</div>' +
            '<div class="wis-row">' +
              '<span class="wis-pill ok" id="r-sync-st" style="font-size:11px">● 自动保存已开启</span>' +
              '<button type="button" class="wis-btn sm ' + (localStorage.getItem('ldm.rules.closeConns') === '0' ? '' : 'pri') + '" id="r-flush-tog" title="修改规则保存时，后台自动断开存量旧连接并按新规则重连">' + (localStorage.getItem('ldm.rules.closeConns') === '0' ? '变更断旧连：关' : '⚡ 变更断旧连：开') + '</button>' +
              '<button type="button" class="wis-btn sm" id="r-sort">按 L1→L5 排序</button>' +
            '</div>' +
          '</div>' +
          '<div class="wis-row" style="margin-bottom:10px">' +
            '<select class="wis-sel" id="r-preset">' + (availPresets.length ? availPresets.map(function (p) { return '<option value="' + esc(p.id) + '">' + esc(p.name) + '（' + esc(fmtTarget(p.target)) + '）</option>'; }).join('') : '<option value="">全部预设已添加</option>') + '</select>' +
            '<button type="button" class="wis-btn sm" id="r-add-p" ' + (availPresets.length ? '' : 'disabled') + '>＋ 添加预设</button>' +
            '<button type="button" class="wis-btn sm pri" id="r-repo-tog">＋ 自定义仓库 (GitHub/Clash)</button>' +
            '<button type="button" class="wis-btn sm" id="r-cat-tog">MetaCubeX 官方库 (2300+)</button>' +
            '<button type="button" class="wis-btn sm" id="r-cus-tog">＋ 新增单条 / URL 规则</button>' +
          '</div>' +
          '<div id="r-repo-box" class="wis-tile" style="display:none;margin-bottom:10px">' +
            '<div class="wis-row" style="margin-bottom:8px">' +
              '<input class="wis-inp" id="repo-url" value="' + esc(localStorage.getItem('ldm.custom.repo') || '') + '" placeholder="输入 GitHub 仓库（如 用户名/clash 或 https://github.com/用户名/clash/tree/main/rules）" />' +
              '<input class="wis-inp" id="repo-branch" style="flex:0 0 110px;min-width:90px" placeholder="分支(可选)" />' +
              '<input class="wis-inp" id="repo-q" style="flex:0 0 140px;min-width:110px" placeholder="筛选文件名…" />' +
              '<select class="wis-sel" id="repo-target">' + renderTargetOptions('🚀 默认代理') + '</select>' +
              '<button type="button" class="wis-btn sm pri" id="repo-scan">扫描仓库</button>' +
            '</div>' +
            '<div class="wis-row" style="justify-content:space-between">' +
              '<span class="wis-muted" id="repo-meta">支持自动识别仓库内所有 .yaml / .yml / .list / .txt / .mrs 规则文件，并按 Clash classical/domain/ipcidr 导入</span>' +
              '<button type="button" class="wis-btn sm" id="repo-add-all" style="display:none">全部加入当前筛选</button>' +
            '</div>' +
            '<div id="repo-res" style="display:grid;grid-template-columns:repeat(auto-fill,minmax(250px,1fr));gap:8px;margin-top:8px;max-height:260px;overflow:auto"></div>' +
          '</div>' +
          '<div id="r-cat-box" class="wis-tile" style="display:none;margin-bottom:10px">' +
            '<div class="wis-row"><input class="wis-inp" id="cat-q" placeholder="搜索官方 MRS（如 apple / steam / reddit / emby）" /><select class="wis-sel" id="cat-kind"><option value="all">全部</option><option value="geosite">Geosite</option><option value="geoip">GeoIP</option></select><select class="wis-sel" id="cat-target">' + renderTargetOptions('🚀 默认代理') + '</select><button type="button" class="wis-btn sm pri" id="cat-go">搜索</button></div>' +
            '<div id="cat-res" style="display:grid;grid-template-columns:repeat(auto-fill,minmax(220px,1fr));gap:8px;margin-top:8px;max-height:220px;overflow:auto"></div>' +
          '</div>' +
          '<div id="r-cus-box" class="wis-tile" style="display:none;margin-bottom:10px">' +
            '<div class="wis-row">' +
              '<input class="wis-inp" id="cr-name" style="flex:0 0 130px;min-width:110px" placeholder="名称 (如 MyClash)" />' +
              '<select class="wis-sel" id="cr-kind">' +
                '<option value="yaml_classical">Clash 混合规则集 (YAML/LIST classical)</option>' +
                '<option value="yaml_domain">Clash 域名规则集 (YAML/LIST domain)</option>' +
                '<option value="yaml_ipcidr">Clash IP 规则集 (YAML/LIST ipcidr)</option>' +
                '<option value="mrs_domain">MRS 域名集 (.mrs)</option>' +
                '<option value="mrs_ipcidr">MRS IP 集 (.mrs)</option>' +
                '<option value="custom">单条自定义规则</option>' +
              '</select>' +
              '<input class="wis-inp" id="cr-key" placeholder="远程规则集 Raw URL，或单条如 DOMAIN-SUFFIX,example.com" />' +
              '<select class="wis-sel" id="cr-target">' + renderTargetOptions('🚀 默认代理') + '</select>' +
              '<button type="button" class="wis-btn sm pri" id="cr-add">加入</button>' +
            '</div>' +
          '</div>' +
          '<div id="r-audit-banner" style="margin-bottom:10px"></div>' +
          '<div class="rl-table">' +
            '<div class="rl-hd">' +
              '<div>#</div>' +
              '<div>规则名称与匹配条件</div>' +
              '<div style="text-align:right">命中数</div>' +
              '<div>命中占比</div>' +
              '<div>动作与出口</div>' +
              '<div style="text-align:center">启用</div>' +
              '<div style="text-align:right">操作</div>' +
            '</div>' +
            rowsHtml +
          '</div>' +
        '</div>' +
        // 3. Custom Direct / Proxy Dual Editors
        '<div class="wis-grid12">' +
          '<div class="wis-card wis-s6"><div class="wis-card-hd"><div class="wis-card-t">自定义直连域名（最高优先级）</div><span class="wis-pill ok">DIRECT</span></div><textarea class="wis-inp" id="ta-dir" style="width:100%;min-height:130px;box-sizing:border-box">' + esc((d.custom_direct || []).join('\n')) + '</textarea></div>' +
          '<div class="wis-card wis-s6"><div class="wis-card-hd"><div class="wis-card-t">自定义代理域名（最高优先级）</div><span class="wis-pill acc">🚀 默认代理</span></div><textarea class="wis-inp" id="ta-prx" style="width:100%;min-height:130px;box-sizing:border-box">' + esc((d.custom_proxy || []).join('\n')) + '</textarea></div>' +
          '<div class="wis-s12" style="display:flex;justify-content:flex-end"><button type="button" class="wis-btn pri" id="r-save-custom">保存自定义直连/代理域名并热重载</button></div>' +
        '</div>';

      async function runDryRun() {
        var host = (document.getElementById('dr-host').value || '').trim();
        if (!host) return;
        pendingDryRunHost = '';
        var box = document.getElementById('dr-res');
        box.innerHTML = '<div class="wis-muted">探测中…</div>';
        try {
          var r = await api('/rules/dryrun?host=' + encodeURIComponent(host));
          var dnsHtml = '';
          if (r.dns_layer) {
            var dl = r.dns_layer;
            var ipsHtml = (dl.ips && dl.ips.length) ? fmtCompactIPChips(dl.ips, 3) : ('<span class="wis-mono">' + esc(dl.error || '-') + '</span>');
            dnsHtml += '<div class="wis-muted" style="margin-top:6px">① MosDNS 实测：<span class="wis-pill ' + (dl.is_fakeip ? 'acc' : 'ok') + '">' + esc(dl.verdict || '') + '</span> · IP ' + ipsHtml + ' · ' + esc(dl.latency_ms) + 'ms</div>';
          }
          if (r.chain && r.chain.length) {
            var dly = r.node_delay_ms ? (' (' + r.node_delay_ms + 'ms)') : '';
            dnsHtml += '<div class="wis-muted" style="margin-top:5px">② 最终出站链：<span class="wis-mono">' + esc(r.chain.join(' → ')) + esc(dly) + '</span></div>';
          }
          if (r.dns_log) {
            var u = parseDNSUpstream(r.dns_log);
            var ans = (r.dns_log.answers && r.dns_log.answers.map(function (a) { return a.data; }).join(', ')) || '-';
            dnsHtml += '<div class="wis-muted" style="margin-top:5px">历史查询日志：<span class="wis-pill ' + (u.kind === 'proxy' ? 'acc' : 'ok') + '">' + esc(u.label) + '</span> · 应答 <span class="wis-mono">' + esc(ans) + '</span></div>';
          }
          box.innerHTML = '<div class="wis-tile">' +
            '<div class="wis-row"><span class="wis-pill acc">' + esc(r.ruleType || 'MATCH') + '</span><b class="wis-mono">' + esc(r.host) + '</b><span>→</span><span class="wis-pill ' + (r.proxy === 'DIRECT' ? 'ok' : 'acc') + '">' + esc(fmtTarget(r.proxy)) + '</span></div>' +
            '<div class="wis-muted" style="margin-top:5px">' + esc(r.rule || '') + (r.note ? ' · ' + r.note : '') + '</div>' +
            dnsHtml +
          '</div>';
        } catch (e) { box.innerHTML = '<div class="wis-muted" style="color:var(--w-bad)">探测失败：' + esc(e.message) + '</div>'; }
      }
      document.getElementById('dr-go').onclick = runDryRun;
      document.getElementById('dr-host').onkeydown = function (e) { if (e.key === 'Enter') runDryRun(); };
      if (pendingDryRunHost) runDryRun();

      // Inject Rule Shadowing Audit button right next to dr-go
      var drGoBtn = document.getElementById('dr-go');
      if (drGoBtn && !document.getElementById('r-audit-btn')) {
        var audBtn = document.createElement('button');
        audBtn.type = 'button';
        audBtn.id = 'r-audit-btn';
        audBtn.className = 'wis-btn sm';
        audBtn.textContent = '🛡️ 规则遮蔽体检';
        drGoBtn.parentNode.appendChild(audBtn);
        audBtn.onclick = async function () {
          var box = document.getElementById('dr-res');
          box.innerHTML = '<div class="wis-muted">正在扫描全部启用规则的遮蔽与跨区冲突…</div>';
          try {
            var ar = await api('/rules/audit');
            if (ar.healthy) {
              box.innerHTML = '<div class="wis-tile"><span class="wis-pill ok">全绿通过</span> 已扫描 ' + ar.total_rules + ' 条规则，未发现大类截胡或跨区不一致问题。</div>';
            } else {
              box.innerHTML = '<div class="wis-tile"><div style="margin-bottom:8px">发现 <span class="wis-pill bad">' + ar.errors + ' 严重</span> <span class="wis-pill warn">' + ar.warnings + ' 警告</span></div>' +
                (ar.findings || []).map(function (f) {
                  return '<div style="padding:6px 0;border-top:1px solid var(--w-line)"><span class="wis-pill ' + (f.severity === 'error' ? 'bad' : 'warn') + '">' + esc(f.severity) + '</span> <b>[#' + f.upper_index + '] ' + esc(f.upper_rule) + '</b> ↔ <b>[#' + f.lower_index + '] ' + esc(f.lower_rule) + '</b><div class="wis-muted" style="margin-top:3px">' + esc(f.reason) + ' · 建议：' + esc(f.suggestion) + '</div></div>';
                }).join('') + '</div>';
            }
          } catch (e) { box.innerHTML = '<div class="wis-muted" style="color:var(--w-bad)">体检失败：' + esc(e.message) + '</div>'; }
        };
      }

      document.getElementById('r-repo-tog').onclick = function () { var b = document.getElementById('r-repo-box'); b.style.display = b.style.display === 'none' ? 'block' : 'none'; };
      document.getElementById('r-cat-tog').onclick = function () { var b = document.getElementById('r-cat-box'); b.style.display = b.style.display === 'none' ? 'block' : 'none'; };
      document.getElementById('r-cus-tog').onclick = function () { var b = document.getElementById('r-cus-box'); b.style.display = b.style.display === 'none' ? 'block' : 'none'; };
      if (pendingInboundRuleDraft) {
        var draftInb = pendingInboundRuleDraft;
        pendingInboundRuleDraft = null;
        var cusBox = document.getElementById('r-cus-box');
        if (cusBox) cusBox.style.display = 'block';
        var crName = document.getElementById('cr-name');
        var crKind = document.getElementById('cr-kind');
        var crKey = document.getElementById('cr-key');
        if (crName) crName.value = draftInb.name || ('入站 ' + draftInb.inboundId);
        if (crKind) crKind.value = 'custom';
        if (crKey) {
          crKey.value = 'IN-NAME,' + draftInb.inboundId;
          setTimeout(function () { try { crKey.focus(); cusBox.scrollIntoView({ behavior: 'smooth', block: 'center' }); } catch (e) {} }, 60);
        }
        toast('已按入站「' + (draftInb.inboundName || draftInb.inboundId) + '」预填规则条件，选好出口点击「加入」即可生效');
      }

      var lastRepoItems = [];
      async function scanCustomRepo() {
        var repo = (document.getElementById('repo-url').value || '').trim();
        var branch = (document.getElementById('repo-branch').value || '').trim();
        var q = (document.getElementById('repo-q').value || '').trim();
        if (!repo) return toast('请输入仓库地址（如 用户名/clash）', true);
        try { localStorage.setItem('ldm.custom.repo', repo); } catch (e) {}
        var el = document.getElementById('repo-res');
        var meta = document.getElementById('repo-meta');
        var addAllBtn = document.getElementById('repo-add-all');
        el.innerHTML = '<div class="wis-muted">正在扫描 GitHub 仓库目录…</div>';
        addAllBtn.style.display = 'none';
        try {
          var rd = await api('/rules/repo?repo=' + encodeURIComponent(repo) + '&branch=' + encodeURIComponent(branch) + '&q=' + encodeURIComponent(q));
          var items = rd.items || [];
          lastRepoItems = items;
          meta.textContent = '仓库 ' + rd.repo + ' (' + rd.branch + ') · 找到 ' + rd.total + ' 个规则文件（展示前 ' + items.length + ' 个）';
          if (items.length) addAllBtn.style.display = 'inline-flex';
          el.innerHTML = items.map(function (it, i) {
            var already = managedRulesDraft.some(function (x) { return x.url === it.url; });
            return '<div class="wis-card" style="padding:8px 10px;border-radius:11px;display:flex;align-items:center;justify-content:space-between;gap:6px">' +
              '<div style="min-width:0;flex:1"><div class="wis-mono" style="font-size:12px;font-weight:700;overflow:hidden;text-overflow:ellipsis;white-space:nowrap" title="' + esc(it.path) + '">' + esc(it.name) + '</div><div class="wis-muted" style="font-size:10.5px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap">' + esc(it.format.toUpperCase() + ' · ' + it.path) + '</div></div>' +
              '<button type="button" class="wis-btn sm ' + (already ? '' : 'pri') + '" data-ra="' + i + '" ' + (already ? 'disabled' : '') + '>' + (already ? '已有' : '＋') + '</button>' +
            '</div>';
          }).join('') || '<div class="wis-muted">未在该仓库找到 .yaml / .list / .mrs 规则文件</div>';
          el.querySelectorAll('[data-ra]').forEach(function (ab) {
            ab.onclick = function () {
              var it = items[Number(ab.dataset.ra)], tgt = document.getElementById('repo-target').value;
              insertRuleSmart(managedRulesDraft, { id: 'repo-' + Date.now() + '-' + Math.random().toString(36).slice(2, 5), name: it.name, kind: it.kind, format: it.format, key: it.key, url: it.url, target: tgt, enabled: true, desc: rd.repo + ': ' + it.path });
              loadRulesPage(true);
              autoSaveManagedRules('已加入 ' + it.name, false);
            };
          });
        } catch (e) { el.innerHTML = '<div class="wis-muted" style="color:var(--w-bad)">' + esc(e.message) + '</div>'; }
      }
      document.getElementById('repo-scan').onclick = scanCustomRepo;
      document.getElementById('repo-url').onkeydown = function (e) { if (e.key === 'Enter') scanCustomRepo(); };
      document.getElementById('repo-q').onkeydown = function (e) { if (e.key === 'Enter') scanCustomRepo(); };
      document.getElementById('repo-add-all').onclick = function () {
        var tgt = document.getElementById('repo-target').value;
        var added = 0;
        lastRepoItems.forEach(function (it) {
          if (managedRulesDraft.some(function (x) { return x.url === it.url; })) return;
          insertRuleSmart(managedRulesDraft, { id: 'repo-' + Date.now() + '-' + Math.random().toString(36).slice(2, 5), name: it.name, kind: it.kind, format: it.format, key: it.key, url: it.url, target: tgt, enabled: true, desc: it.path });
          added++;
        });
        if (added) {
          loadRulesPage(true);
          autoSaveManagedRules('已批量加入 ' + added + ' 条规则集', false);
        } else {
          toast('当前筛选结果均已存在');
        }
      };

      document.getElementById('cat-go').onclick = async function () {
        var q = document.getElementById('cat-q').value.trim(), kind = document.getElementById('cat-kind').value, el = document.getElementById('cat-res');
        el.innerHTML = '<div class="wis-muted">检索中…</div>';
        try {
          var cd = await api('/rules/catalog?q=' + encodeURIComponent(q) + '&kind=' + encodeURIComponent(kind));
          var items = cd.items || [];
          el.innerHTML = items.map(function (it, i) {
            return '<div class="wis-card" style="padding:8px 10px;border-radius:11px;display:flex;align-items:center;justify-content:space-between;gap:6px"><span class="wis-mono" style="font-size:12px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap">' + esc(it.name) + '</span><button type="button" class="wis-btn sm pri" data-ca="' + i + '">＋</button></div>';
          }).join('') || '<div class="wis-muted">无匹配项</div>';
          el.querySelectorAll('[data-ca]').forEach(function (ab) {
            ab.onclick = function () {
              var it = items[Number(ab.dataset.ca)], tgt = document.getElementById('cat-target').value;
              insertRuleSmart(managedRulesDraft, { id: 'cat-' + Date.now(), name: it.name, kind: it.kind, key: it.key, url: it.url, target: tgt, enabled: true, desc: 'MetaCubeX ' + it.name });
              loadRulesPage(true);
              autoSaveManagedRules('已加入 ' + it.name, false);
            };
          });
        } catch (e) { el.innerHTML = '<div class="wis-muted">' + esc(e.message) + '</div>'; }
      };
      async function refreshRuleAuditBanner() {
        var box = document.getElementById('r-audit-banner');
        if (!box) return;
        try {
          var ar = await api('/rules/audit');
          // Clear previous inline badges
          root.querySelectorAll('.rl-audit-tag').forEach(function (el) { el.remove(); });
          if (ar.healthy) {
            box.innerHTML = '';
            return;
          }
          var finds = ar.findings || [];
          // Attach inline warning pills directly onto offending rule rows
          finds.forEach(function (f) {
            if (f.upper_key) {
              var uIdx = managedRulesDraft.findIndex(function (x) { return x.key === f.upper_key; });
              if (uIdx >= 0) {
                var slot = root.querySelector('[data-r-live-node="' + uIdx + '"]');
                if (slot && !slot.querySelector('.rl-audit-tag')) {
                  var sp = document.createElement('span');
                  sp.className = 'wis-pill ' + (f.severity === 'error' ? 'bad' : 'warn') + ' rl-audit-tag';
                  sp.style.cssText = 'font-size:10px;padding:1px 6px';
                  sp.title = f.reason + ' · ' + f.suggestion;
                  sp.textContent = '⚠️ 排序冲突';
                  slot.appendChild(sp);
                }
              }
            }
          });
          box.innerHTML =
            '<div class="wis-tile" style="border-color:rgba(251,191,36,.45);background:rgba(251,191,36,.07);display:flex;flex-direction:column;gap:6px">' +
              '<div style="display:flex;align-items:center;justify-content:space-between;gap:8px;flex-wrap:wrap">' +
                '<div style="display:flex;align-items:center;gap:8px"><span class="wis-pill ' + (ar.errors > 0 ? 'bad' : 'warn') + '">⚠️ 规则排序/一致性提示</span><span style="font-size:12px">检测到 <b>' + (ar.errors || 0) + '</b> 处严重遮蔽、<b>' + (ar.warnings || 0) + '</b> 处排序或跨区提醒</span></div>' +
                '<button type="button" class="wis-btn sm pri" id="r-autofix-sort">✨ 一键智能修复排序</button>' +
              '</div>' +
              finds.slice(0, 6).map(function (f) {
                return '<div style="font-size:11.5px;color:var(--w-muted);padding-top:4px;border-top:1px solid var(--w-line)">' +
                  '<span class="wis-pill ' + (f.severity === 'error' ? 'bad' : 'warn') + '" style="font-size:10px;padding:0 5px;margin-right:5px">' + (f.severity === 'error' ? '严重' : '提醒') + '</span>' +
                  '<b>#' + f.upper_index + ' ' + esc(f.upper_rule) + '</b> ↔ <b>#' + f.lower_index + ' ' + esc(f.lower_rule) + '</b>：' + esc(f.suggestion || f.reason) +
                '</div>';
              }).join('') +
            '</div>';
          var fixBtn = document.getElementById('r-autofix-sort');
          if (fixBtn) {
            fixBtn.onclick = function () {
              sortRulesRespectPinned(managedRulesDraft);
              loadRulesPage(true);
              autoSaveManagedRules('已按 L1→L5 拓扑一键修复排序（置顶规则保持最上方）', false);
            };
          }
        } catch (e) {}
      }
      refreshRuleAuditBanner();

      var rulesSaveBlocked = false;
      function isCloseConnsOn() { return localStorage.getItem('ldm.rules.closeConns') !== '0'; }
      function setSyncState(state, text) {
        var el = document.getElementById('r-sync-st');
        if (!el) return;
        el.className = 'wis-pill ' + (state === 'saving' ? 'acc' : (state === 'err' ? 'bad' : 'ok'));
        el.textContent = text;
      }
      function autoSaveManagedRules(reason, reloadAfter) {
        if (rulesSaveBlocked) {
          toast('规则配置已在其他页面更新，请刷新页面后再保存', true);
          return managedRulesSaveChain;
        }
        var snapshot = managedRulesDraft.slice();
        var closeConns = isCloseConnsOn();
        setSyncState('saving', '↻ 同步生效中…');
        managedRulesSaveChain = managedRulesSaveChain.then(async function () {
          try {
            var saved = await api('/rules/managed', {
              method: 'PUT',
              headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify({ items: snapshot, close_conns: closeConns, base_revision: managedRulesRevision })
            });
            if (saved && saved.revision) managedRulesRevision = saved.revision;
            setSyncState('ok', closeConns ? '● 已自动生效并切新连接' : '● 已自动保存');
            if (reason) toast(reason + (closeConns ? '（已无感切至新连接）' : ''));
            if (reloadAfter) { managedRulesDraft = null; loadRulesPage(false); }
            else { refreshRuleAuditBanner(); }
          } catch (e) {
            if (e.code === 'revision_conflict') {
              rulesSaveBlocked = true;
              setSyncState('err', '✕ 配置已过期，请刷新');
              toast('规则已被其他页面修改，已停止自动保存；请刷新页面后重试', true);
              return;
            }
            setSyncState('err', '✕ 同步失败');
            toast('保存失败：' + e.message, true);
          }
        });
        return managedRulesSaveChain;
      }

      var flushTog = document.getElementById('r-flush-tog');
      if (flushTog) {
        flushTog.onclick = function () {
          var next = !isCloseConnsOn();
          try { localStorage.setItem('ldm.rules.closeConns', next ? '1' : '0'); } catch (e) {}
          flushTog.className = 'wis-btn sm ' + (next ? 'pri' : '');
          flushTog.textContent = next ? '⚡ 变更断旧连：开' : '变更断旧连：关';
          toast(next ? '已开启：修改规则后后台自动断开旧连接按新规则重连' : '已关闭：修改规则后保留存量旧连接');
        };
      }

      document.getElementById('r-sort').onclick = function () {
        sortRulesRespectPinned(managedRulesDraft);
        loadRulesPage(true);
        autoSaveManagedRules('已按 L1→L5 排序并生效（置顶规则保持最上方）', false);
      };
      document.getElementById('r-add-p').onclick = function () {
        var pid = document.getElementById('r-preset').value, found = presetRulesCache.find(function (p) { return p.id === pid; });
        if (found) {
          insertRuleSmart(managedRulesDraft, Object.assign({}, found, { enabled: true }));
          loadRulesPage(true);
          autoSaveManagedRules('已添加 ' + found.name, false);
        }
      };
      document.getElementById('cr-add').onclick = function () {
        var name = document.getElementById('cr-name').value.trim(), kind = document.getElementById('cr-kind').value, val = document.getElementById('cr-key').value.trim(), tgt = document.getElementById('cr-target').value;
        if (!name || !val) return toast('请填写名称和规则/URL', true);
        var keyPrefix = kind.indexOf('mrs_') === 0 ? 'mrs-' : 'rule-';
        insertRuleSmart(managedRulesDraft, { id: 'custom-' + Date.now(), name: name, kind: kind, key: kind === 'custom' ? val : (keyPrefix + Date.now().toString(36)), url: kind === 'custom' ? '' : val, target: tgt, enabled: true, desc: val });
        loadRulesPage(true);
        autoSaveManagedRules('已添加 ' + name, false);
      };
      root.querySelectorAll('[data-r-t]').forEach(function (s) {
        s.onchange = function () {
          var idx = Number(s.dataset.rT);
          managedRulesDraft[idx].target = s.value;
          s.classList.remove('is-prx', 'is-dir', 'is-rej');
          s.classList.add(s.value === 'DIRECT' ? 'is-dir' : (s.value === 'REJECT' ? 'is-rej' : 'is-prx'));
          var slot = root.querySelector('[data-r-live-node="' + idx + '"]');
          if (slot) {
            slot.innerHTML = renderRuleLiveProxyBadge(s.value) + renderRuleRegionHint(managedRulesDraft[idx]);
            slot.querySelectorAll('[data-r-go-group]').forEach(function (el) { el.onclick = function (e) { e.stopPropagation(); navigate('outbound', 'groups'); }; });
          }
          autoSaveManagedRules(managedRulesDraft[idx].name + ' → ' + fmtTarget(s.value), false);
        };
      });
      root.querySelectorAll('[data-r-go-group]').forEach(function (el) {
        el.onclick = function (e) { e.stopPropagation(); navigate('outbound', 'groups'); };
      });
      root.querySelectorAll('[data-r-pin]').forEach(function (b) {
        b.onclick = function () {
          var i = Number(b.dataset.rPin);
          var it = managedRulesDraft[i];
          if (!it) return;
          var nextPinned = !it.pinned;
          it.pinned = nextPinned;
          managedRulesDraft.splice(i, 1);
          enforcePinnedRulesDraft(managedRulesDraft);
          var pinCount = countPinnedRules(managedRulesDraft);
          if (nextPinned) {
            managedRulesDraft.splice(pinCount, 0, it);
          } else {
            managedRulesDraft.splice(pinCount, 0, it);
          }
          loadRulesPage(true);
          autoSaveManagedRules((nextPinned ? '已置顶 ' : '已取消置顶 ') + it.name, false);
        };
      });
      root.querySelectorAll('[data-r-up]').forEach(function (b) {
        b.onclick = function () {
          var i = Number(b.dataset.rUp);
          if (i > 0) {
            if (!!managedRulesDraft[i - 1].pinned !== !!managedRulesDraft[i].pinned) {
              toast('普通规则不能越过置顶规则上方，如需置顶请点击 📌', true);
              return;
            }
            var t = managedRulesDraft[i - 1]; managedRulesDraft[i - 1] = managedRulesDraft[i]; managedRulesDraft[i] = t;
            loadRulesPage(true);
            autoSaveManagedRules('已调整规则优先级', false);
          }
        };
      });
      root.querySelectorAll('[data-r-dn]').forEach(function (b) {
        b.onclick = function () {
          var i = Number(b.dataset.rDn);
          if (i < managedRulesDraft.length - 1) {
            if (!!managedRulesDraft[i + 1].pinned !== !!managedRulesDraft[i].pinned) {
              toast('置顶规则固定在顶部区域，如需下移请先取消置顶', true);
              return;
            }
            var t = managedRulesDraft[i + 1]; managedRulesDraft[i + 1] = managedRulesDraft[i]; managedRulesDraft[i] = t;
            loadRulesPage(true);
            autoSaveManagedRules('已调整规则优先级', false);
          }
        };
      });
      root.querySelectorAll('[data-r-tog]').forEach(function (b) {
        b.onclick = function () {
          var i = Number(b.dataset.rTog);
          var next = !managedRulesDraft[i].enabled;
          managedRulesDraft[i].enabled = next;
          b.classList.toggle('on', next);
          b.setAttribute('aria-checked', next ? 'true' : 'false');
          var rowEl = b.closest('.rl-row');
          if (rowEl) rowEl.classList.toggle('is-off', !next);
          autoSaveManagedRules((next ? '已启用 ' : '已停用 ') + managedRulesDraft[i].name, false);
        };
      });
      root.querySelectorAll('[data-r-del]').forEach(function (b) {
        b.onclick = function () {
          var idx = Number(b.dataset.rDel);
          var removed = managedRulesDraft.splice(idx, 1)[0];
          loadRulesPage(true);
          autoSaveManagedRules('已删除 ' + (removed ? removed.name : '规则'), false);
        };
      });
      var dragFrom = -1;
      root.querySelectorAll('[data-r-idx]').forEach(function (row) {
        row.ondragstart = function (e) { dragFrom = Number(row.dataset.rIdx); row.style.opacity = '.45'; e.dataTransfer.effectAllowed = 'move'; };
        row.ondragend = function () { row.style.opacity = ''; dragFrom = -1; };
        row.ondragover = function (e) { e.preventDefault(); row.style.borderColor = 'var(--w-accent)'; };
        row.ondragleave = function () { row.style.borderColor = ''; };
        row.ondrop = function (e) {
          e.preventDefault(); row.style.borderColor = '';
          var to = Number(row.dataset.rIdx);
          if (dragFrom >= 0 && to >= 0 && dragFrom !== to) {
            var beforeOrder = managedRulesDraft.map(function (x) { return x.id + '|' + x.key; }).join(',');
            var m = managedRulesDraft.splice(dragFrom, 1)[0];
            managedRulesDraft.splice(to, 0, m);
            enforcePinnedRulesDraft(managedRulesDraft);
            var afterOrder = managedRulesDraft.map(function (x) { return x.id + '|' + x.key; }).join(',');
            if (beforeOrder === afterOrder) {
              toast('置顶规则固定在最上方，普通规则无法越过置顶区', true);
              return;
            }
            loadRulesPage(true);
            autoSaveManagedRules('已保存拖拽排序', false);
          }
        };
      });
      document.getElementById('r-save-custom').onclick = async function () {
        var dir = document.getElementById('ta-dir').value.split('\n').map(function (s) { return s.trim(); }).filter(Boolean);
        var prx = document.getElementById('ta-prx').value.split('\n').map(function (s) { return s.trim(); }).filter(Boolean);
        try { await api('/rules/custom', { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ direct: dir, proxy: prx }) }); toast('自定义域名已保存并无感切至新连接'); } catch (e) { toast(e.message, true); }
      };
    } catch (e) {
      if (!isViewLoadCurrent(loadToken)) return;
      root.innerHTML = '<div class="wis-card">加载失败：' + esc(e.message) + '</div>';
    }
  }


  /* ==========================================================================
   * 12. Settings -> Proxy/Kernel, Panel Appearance, Main Router Guide
   * ========================================================================== */
  async function openSwitchBackendModal(target) {
    openModal('切换到 ' + target + ' 内核', '<div class="wis-muted">正在执行配置编译与脱机安全预检…</div>');
    try {
      var rep = await api('/backend/check?target=' + encodeURIComponent(target));
      var body = document.getElementById('wis-modal-body');
      if (!rep.ok) {
        body.innerHTML = '<div class="wis-alert bad">预检未通过：' + esc(rep.error || '未知错误') + '</div>';
        return;
      }
      var skipHtml = (rep.skipped_nodes && rep.skipped_nodes.length)
        ? '<div class="wis-alert" style="margin-top:10px">以下 ' + rep.skipped_nodes.length + ' 个节点暂不支持将自动跳过：' + esc(rep.skipped_nodes.slice(0, 5).join(', ')) + '</div>'
        : '';
      var detailHtml = target === 'sing-box'
        ? '<div style="display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:8px;margin-bottom:10px">' +
            '<div class="wis-tile"><div class="wis-muted">已转换节点</div><div class="wis-mono" style="font-weight:800;font-size:16px">' + (rep.converted_nodes || 0) + ' / ' + (rep.total_nodes || 0) + '</div></div>' +
            '<div class="wis-tile"><div class="wis-muted">策略分组</div><div class="wis-mono" style="font-weight:800;font-size:16px">' + (rep.group_count || 0) + ' 组</div></div>' +
            '<div class="wis-tile"><div class="wis-muted">SRS 规则集</div><div class="wis-mono" style="font-weight:800;font-size:16px">' + (rep.ruleset_count || 0) + ' 套</div></div>' +
          '</div>'
        : '';
      body.innerHTML = detailHtml +
        '<div class="wis-tile"><span class="wis-pill ok">脱机配置校验通过</span> <span class="wis-muted">切换期间代理连接会短暂重连 1–2 秒；若新内核探活失败将自动秒级回滚。</span></div>' +
        skipHtml +
        '<div class="wis-row" style="justify-content:flex-end;margin-top:14px">' +
          '<button type="button" class="wis-btn" id="sw-cancel">取消</button>' +
          '<button type="button" class="wis-btn pri" id="sw-confirm">确认切换至 ' + esc(target) + '</button>' +
        '</div>';
      document.getElementById('sw-cancel').onclick = closeModal;
      document.getElementById('sw-confirm').onclick = async function () {
        this.disabled = true; this.textContent = '切换中…';
        try {
          var r = await api('/backend/switch', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ target: target }) });
          toast(r.msg || ('已切换至 ' + target));
          closeModal();
          refreshHealthPill();
          loadSettingsProxyPage(false);
        } catch (e) {
          toast('切换失败: ' + e.message, true);
          this.disabled = false; this.textContent = '确认切换至 ' + target;
        }
      };
    } catch (e) {
      document.getElementById('wis-modal-body').innerHTML = '<div class="wis-alert bad">预检请求失败：' + esc(e.message) + '</div>';
    }
  }

  async function loadSettingsProxyPage(forceRefresh) {
    var root = document.getElementById('wis-custom-view');
    if (!root) return;
    var loadToken = beginViewLoad();
    root.innerHTML = '<div class="wis-card">正在读取双内核与服务状态…</div>';
    try {
      var qStr = '?check=1' + (forceRefresh ? '&refresh=1' : '');
      var res = await Promise.all([
        api('/overview'),
        api('/kernel/status' + qStr),
        api('/singbox/status' + qStr),
        api('/updates/check', forceRefresh ? { method: 'POST' } : undefined).catch(function () { return {}; })
      ]);
      if (!isViewLoadCurrent(loadToken)) return;
      var ov = res[0] || {}, mk = (res[1] && res[1].kernel) || {}, sk = (res[2] && res[2].kernel) || {};
      var updSum = (res[3] && res[3].updates) || window.__MAM_UPDATES__ || {};
      var mosUpInfo = updSum.mosdns || {}, mihUpInfo = updSum.mihomo || {}, sbUpInfo = updSum.singbox || {};
      var bk = ov.backend || {};
      var activeCore = bk.active || 'mihomo';

      function upBadgeHtml(u) {
        if (!u || !u.latest) return '';
        if (u.has_update) return '<span class="wis-up-badge" style="margin-left:6px">↑ 有新版 ' + esc(u.latest) + '</span>';
        return '<span class="wis-pill" style="margin-left:6px">已是最新 (' + esc(u.latest) + ')</span>';
      }

      function renderKernelMgrCard(cfg) {
        var k = cfg.k || {}, st = k.stable, al = k.alpha, rs = k.ref1nd_stable, ra = k.ref1nd_alpha;
        var isCur = activeCore === cfg.id;
        var ref1ndHtml = (rs || ra) ? (
          '<div class="wis-grid12" style="margin-top:10px">' +
            '<div class="wis-tile wis-s6"><div style="font-weight:700">reF1nd 增强稳定版 <span class="wis-pill acc">增强分支</span></div><div class="wis-muted wis-mono" style="margin:4px 0 10px">' + esc(rs ? (rs.tag + ' · ' + rs.asset_name) : '暂未获取') + '</div><button type="button" class="wis-btn sm pri" data-kup-ch="' + cfg.apiBase + '" data-ch="ref1nd_stable" ' + (rs ? '' : 'disabled') + '>一键切换 reF1nd 稳定版</button></div>' +
            '<div class="wis-tile wis-s6"><div style="font-weight:700">reF1nd 增强测试版 <span class="wis-pill">Testing</span></div><div class="wis-muted wis-mono" style="margin:4px 0 10px">' + esc(ra ? (ra.tag + ' · ' + ra.asset_name) : '暂未获取') + '</div><button type="button" class="wis-btn sm" data-kup-ch="' + cfg.apiBase + '" data-ch="ref1nd_alpha" ' + (ra ? '' : 'disabled') + '>一键切换 reF1nd 测试版</button></div>' +
          '</div>'
        ) : '';
        return '<div class="wis-card" style="margin-top:14px">' +
          '<div class="wis-card-hd">' +
            '<div class="wis-card-t">' + esc(cfg.title) +
              '<span class="wis-pill ' + (isCur ? 'ok' : '') + '">' + (isCur ? '当前运行内核' : '备用内核（零断流）') + '</span>' +
              '<span class="wis-pill acc wis-mono">' + esc(k.current_version || '未安装') + '</span>' +
              upBadgeHtml(cfg.upInfo) +
              (k.cpu_isa ? '<span class="wis-pill" title="根据宿主机 /proc/cpuinfo 自动匹配指令集">' + esc(k.cpu_isa) + '</span>' : '') +
            '</div>' +
            '<div class="wis-row">' +
              '<button type="button" class="wis-btn sm" data-kcheck="1">检查更新</button>' +
              (k.has_backup ? '<button type="button" class="wis-btn sm danger" data-kback="' + cfg.apiBase + '" title="回滚到 ' + esc(k.backup_version || '上一版') + '">回滚旧内核</button>' : '') +
            '</div>' +
          '</div>' +
          '<div class="wis-muted" style="margin-bottom:10px">' + esc(cfg.desc) + (k.check_error ? ' · <span style="color:var(--w-bad)">检查失败：' + esc(k.check_error) + '</span>' : '') + '</div>' +
          '<div class="wis-grid12">' +
            '<div class="wis-tile wis-s6"><div style="font-weight:700">官方稳定版 (Stable)</div><div class="wis-muted wis-mono" style="margin:4px 0 10px">' + esc(st ? (st.tag + ' · ' + st.asset_name) : '暂未获取') + '</div><button type="button" class="wis-btn sm pri" data-kup-ch="' + cfg.apiBase + '" data-ch="stable" ' + (st ? '' : 'disabled') + '>一键升级稳定版</button></div>' +
            '<div class="wis-tile wis-s6"><div style="font-weight:700">' + esc(cfg.alphaTitle) + '</div><div class="wis-muted wis-mono" style="margin:4px 0 10px">' + esc(al ? (al.tag + ' · ' + al.asset_name) : '暂未获取') + '</div><button type="button" class="wis-btn sm" data-kup-ch="' + cfg.apiBase + '" data-ch="alpha" ' + (al ? '' : 'disabled') + '>' + esc(cfg.alphaBtn) + '</button></div>' +
          '</div>' + ref1ndHtml +
          '<div class="wis-row" style="margin-top:10px"><input class="wis-inp" id="' + cfg.prefix + '-url" placeholder="' + esc(cfg.urlPh) + '" /><button type="button" class="wis-btn sm" data-kup-url="' + cfg.apiBase + '" data-inp="' + cfg.prefix + '-url">下载更换</button></div>' +
          '<div class="wis-row" style="margin-top:8px"><input class="wis-inp" id="' + cfg.prefix + '-sha" placeholder="自定义 URL 必填：64 位 SHA-256（官方渠道自动使用 GitHub Release 资产摘要）" /></div>' +
          '<div class="wis-row" style="margin-top:8px"><input type="file" id="' + cfg.prefix + '-file" style="font-size:12.5px" /><button type="button" class="wis-btn sm pri" data-kup-file="' + cfg.apiBase + '" data-inp="' + cfg.prefix + '-file">上传本地内核更换</button></div>' +
        '</div>';
      }

      root.innerHTML =
        '<div class="wis-card" style="margin-bottom:14px">' +
          '<div class="wis-card-hd"><div class="wis-card-t">MosDNS v5 官方内核管理 <span class="wis-pill ok wis-mono" id="mosk-ver">检测中…</span>' + upBadgeHtml(mosUpInfo) + '</div>' +
            '<div class="wis-row">' +
              '<button type="button" class="wis-btn sm" data-kcheck="1">检查更新</button>' +
              '<button type="button" class="wis-btn sm pri" id="mosk-upg">' + (mosUpInfo.has_update && mosUpInfo.latest ? ('⚡ 一键升级至 ' + esc(mosUpInfo.latest)) : '一键随官方升级 (GitHub Latest)') + '</button>' +
              '<button type="button" class="wis-btn sm danger" id="mosk-rb" style="display:none">回滚旧版</button>' +
            '</div>' +
          '</div>' +
          '<div class="wis-muted" id="mosk-desc" style="margin-bottom:10px">直连官方 IrineSistiana/mosdns Release，按本机架构自动拉取、校验版本、备份旧版并原子替换重启。</div>' +
          '<div class="wis-row"><input type="file" id="mosk-file" style="font-size:12.5px" /><button type="button" class="wis-btn sm" id="mosk-upbtn">上传本地 MosDNS (.zip 或二进制)</button></div>' +
        '</div>' +
        '<div class="wis-card">' +
          '<div class="wis-card-hd"><div class="wis-card-t">双代理内核热切换 <span class="wis-pill ok">当前：' + esc(activeCore) + '</span></div>' +
            '<div class="wis-row">' +
              '<button type="button" class="wis-btn sm pri" id="sp-reload">热重载当前内核</button>' +
              '<button type="button" class="wis-btn sm" id="sp-rmh">重启代理内核</button>' +
              '<button type="button" class="wis-btn sm" id="sp-rld">重启 MosDNS</button>' +
            '</div>' +
          '</div>' +
          '<div class="wis-grid12">' +
            '<div class="wis-tile wis-s6" style="' + (activeCore === 'mihomo' ? 'border-color:var(--w-accent);background:var(--w-accent-soft)' : '') + '">' +
              '<div class="wis-row" style="justify-content:space-between"><b>Mihomo (Meta)</b>' + (activeCore === 'mihomo' ? '<span class="wis-pill ok">运行中</span>' : '<span class="wis-pill">待命</span>') + '</div>' +
              '<div class="wis-muted wis-mono" style="margin:6px 0 10px">' + esc(bk.mihomo_version || mk.current_version || '未知') + ' · TUN MTU 9000 + GSO · MRS 原生</div>' +
              '<button type="button" class="wis-btn sm ' + (activeCore === 'mihomo' ? '' : 'pri') + '" id="sp-use-mihomo" ' + (activeCore === 'mihomo' ? 'disabled' : '') + '>' + (activeCore === 'mihomo' ? '当前正在使用' : '切换为 Mihomo') + '</button>' +
            '</div>' +
            '<div class="wis-tile wis-s6" style="' + (activeCore === 'sing-box' ? 'border-color:var(--w-accent);background:var(--w-accent-soft)' : '') + '">' +
              '<div class="wis-row" style="justify-content:space-between"><b>sing-box</b>' + (activeCore === 'sing-box' ? '<span class="wis-pill ok">运行中</span>' : (bk.singbox_installed ? '<span class="wis-pill">已安装 · 待命</span>' : '<span class="wis-pill warn">未安装</span>')) + '</div>' +
              '<div class="wis-muted wis-mono" style="margin:6px 0 10px">' + esc(bk.singbox_version || sk.current_version || '未检测') + ' · Clash API 兼容 · 自动编译 SRS + 禁代理 QUIC</div>' +
              '<button type="button" class="wis-btn sm ' + (activeCore === 'sing-box' ? '' : 'pri') + '" id="sp-use-singbox" ' + (activeCore === 'sing-box' || !bk.singbox_installed ? 'disabled' : '') + '>' + (activeCore === 'sing-box' ? '当前正在使用' : '预检并切换为 sing-box') + '</button>' +
            '</div>' +
          '</div>' +
          '<div class="wis-tile" style="margin-top:12px;display:flex;justify-content:space-between;align-items:center;gap:14px;padding:12px 16px">' +
            '<div>' +
              '<div style="font-size:13.5px;font-weight:600;color:var(--w-fg)">屏蔽代理域名的 QUIC (UDP/443) <span class="wis-pill ok" id="sp-quic-pill" style="margin-left:6px">检测中</span></div>' +
              '<div class="wis-muted" style="font-size:12px;margin-top:3px">开启后拒绝局域网发往代理域名 UDP/443 的新连接，浏览器毫秒级改用 TCP（切换时不重载内核 · 零断流）</div>' +
            '</div>' +
            '<input type="checkbox" id="sp-quic-chk" checked style="flex:0 0 auto">' +
          '</div>' +
          '<div class="wis-tile" style="margin-top:10px;padding:12px 16px">' +
            '<div class="wis-row" style="justify-content:space-between;align-items:center;gap:12px;flex-wrap:wrap">' +
              '<div>' +
                '<div style="font-size:13.5px;font-weight:600;color:var(--w-fg)">数据面转发引擎 <span class="wis-pill" id="sp-dp-pill" style="margin-left:6px">检测中</span></div>' +
                '<div class="wis-muted" id="sp-dp-desc" style="font-size:12px;margin-top:3px">TUN 通用兼容所有内核与 ICMP；TPROXY 零虚拟网卡直通内核 TCP/UDP 栈（2.5G/10G x86 推荐，不代理 ICMP ping，切换失败自动回滚）</div>' +
              '</div>' +
              '<div class="wis-row" style="gap:8px;flex:0 0 auto">' +
                '<button type="button" class="wis-btn sm" id="sp-dp-tun">TUN 通用模式</button>' +
                '<button type="button" class="wis-btn sm" id="sp-dp-tproxy">TPROXY 极速模式</button>' +
              '</div>' +
            '</div>' +
          '</div>' +
        '</div>' +
        renderKernelMgrCard({
          id: 'mihomo', prefix: 'mk', apiBase: '/kernel', k: mk, upInfo: mihUpInfo,
          title: 'Mihomo 内核更新（自动匹配 CPU 指令集）',
          desc: '5 步安全校验：验证可执行 → 校验现网配置 → 备份旧核 → 替换（备用内核静默零断流）→ 探活失败自动回滚。',
          alphaTitle: '官方预览版 (Alpha)', alphaBtn: '切换 Alpha 版',
          urlPh: '自定义 Mihomo 内核直链 URL（.gz 或裸二进制）'
        }) +
        renderKernelMgrCard({
          id: 'sing-box', prefix: 'sk', apiBase: '/singbox', k: sk, upInfo: sbUpInfo,
          title: 'sing-box 内核更新（官方 + reF1nd 增强版）',
          desc: '5 步安全校验：验证 version → sing-box check 脱机校验 → 备份旧核 → 替换（备用内核静默零断流）→ 探活失败自动回滚。',
          alphaTitle: '官方测试版 (Pre-release)', alphaBtn: '切换测试版',
          urlPh: '自定义 sing-box 内核直链 URL（.tar.gz / .upx / .gz 或裸二进制）'
        });

      api('/mosdns/status').then(function (r) {
        if (!isViewLoadCurrent(loadToken)) return;
        var k = (r && r.kernel) || {};
        var ve = document.getElementById('mosk-ver');
        if (ve) ve.textContent = (k.current_version || 'v5') + ' · ' + (k.cpu_isa || '');
        var rb = document.getElementById('mosk-rb');
        if (rb && k.has_backup) { rb.style.display = ''; rb.title = '回滚至 ' + (k.backup_version || '上一版'); }
      }).catch(function () {});

      // 加载并绑定数据面转发引擎 (TUN / TPROXY)
      api('/dataplane').then(function (r) {
        if (!isViewLoadCurrent(loadToken)) return;
        var cfg = (r && r.config) || { mode: 'tun', tproxy_port: 7893 };
        var cap = (r && r.capability) || {};
        var pill = document.getElementById('sp-dp-pill');
        var desc = document.getElementById('sp-dp-desc');
        var btnTun = document.getElementById('sp-dp-tun');
        var btnTp = document.getElementById('sp-dp-tproxy');
        var isTp = cfg.mode === 'tproxy';
        if (pill) {
          pill.className = 'wis-pill ' + (isTp ? 'ok' : '');
          var tpPort = cfg.tproxy_port || 7893;
          var tpPortLabel = cfg.enable_ipv6 ? (':' + tpPort + ' / :' + (tpPort + 1)) : (':' + tpPort);
          var tpBackendLabel = cap.active_nft_table ? ' · nftables 已挂载' : (cap.backend === 'iptables' ? ' · iptables 已挂载' : ' · 规则待同步');
          pill.textContent = isTp
            ? ('TPROXY ' + tpPortLabel + tpBackendLabel)
            : 'TUN (MTU 9000 + GSO)';
        }
        if (desc && !cap.supported && cap.reason) {
          desc.textContent = '当前环境暂不支持 TPROXY：' + cap.reason;
        }
        if (btnTun) {
          btnTun.className = 'wis-btn sm' + (!isTp ? ' pri' : '');
          btnTun.disabled = !isTp;
          btnTun.onclick = async function () {
            btnTun.disabled = true; if (btnTp) btnTp.disabled = true;
            btnTun.textContent = '切换 TUN 中…';
            try {
              var res = await api('/dataplane', { method: 'POST', body: JSON.stringify({ mode: 'tun' }) });
              toast(res.msg || '已切换至 TUN 模式');
              loadSettingsProxyPage();
            } catch (e) {
              toast('切换 TUN 失败：' + e.message, true);
              loadSettingsProxyPage();
            }
          };
        }
        if (btnTp) {
          btnTp.className = 'wis-btn sm' + (isTp ? ' pri' : '');
          btnTp.disabled = isTp || !cap.supported;
          if (!cap.supported && cap.reason) btnTp.title = cap.reason;
          btnTp.onclick = async function () {
            btnTp.disabled = true; if (btnTun) btnTun.disabled = true;
            btnTp.textContent = '切换 TPROXY 中…';
            try {
              var res = await api('/dataplane', { method: 'POST', body: JSON.stringify({ mode: 'tproxy' }) });
              toast(res.msg || '已切换至 TPROXY 极速模式');
              loadSettingsProxyPage();
            } catch (e) {
              toast('切换 TPROXY 失败：' + e.message, true);
              loadSettingsProxyPage();
            }
          };
        }
      }).catch(function () {});
      var mosUpg = document.getElementById('mosk-upg');
      if (mosUpg) mosUpg.onclick = async function () {
        if (!confirm('确认从 GitHub 官方 Release 拉取最新 MosDNS 并重启？')) return;
        mosUpg.disabled = true; mosUpg.textContent = '拉取校验中…';
        try { var r = await api('/mosdns/upgrade', { method: 'POST' }); toast(r.msg || 'MosDNS 已升级'); loadSettingsProxyPage(); }
        catch (e) { toast(e.message, true); mosUpg.disabled = false; mosUpg.textContent = '一键随官方升级 (GitHub Latest)'; }
      };
      var mosRb = document.getElementById('mosk-rb');
      if (mosRb) mosRb.onclick = async function () {
        if (!confirm('确认回滚 MosDNS 至上一备份版本？')) return;
        try { var r = await api('/mosdns/rollback', { method: 'POST' }); toast(r.msg || '已回滚'); loadSettingsProxyPage(); }
        catch (e) { toast(e.message, true); }
      };
      var mosUpBtn = document.getElementById('mosk-upbtn');
      if (mosUpBtn) mosUpBtn.onclick = async function () {
        var inp = document.getElementById('mosk-file');
        if (!inp || !inp.files || !inp.files[0]) return toast('请先选择 mosdns 文件', true);
        var fd = new FormData(); fd.append('file', inp.files[0]);
        mosUpBtn.disabled = true; mosUpBtn.textContent = '上传校验中…';
        try {
          var resp = await fetch('/api/mam/mosdns/upload', { method: 'POST', body: fd });
          var j = await resp.json();
          if (!resp.ok || !j.ok) throw new Error(j.error || '上传失败');
          toast(j.msg || '已更新'); loadSettingsProxyPage();
        } catch (e) { toast(e.message, true); mosUpBtn.disabled = false; mosUpBtn.textContent = '上传本地 MosDNS (.zip 或二进制)'; }
      };

      api('/proxy/quic-block').then(function (r) {
        if (!isViewLoadCurrent(loadToken)) return;
        var chk = document.getElementById('sp-quic-chk');
        var pill = document.getElementById('sp-quic-pill');
        var on = !!(r && r.enabled);
        if (chk) chk.checked = on;
        if (pill) { pill.className = 'wis-pill ' + (on ? 'ok' : ''); pill.textContent = on ? '已开启' : '已关闭'; }
      }).catch(function () {});
      var qChk = document.getElementById('sp-quic-chk');
      if (qChk) qChk.onchange = async function () {
        var want = qChk.checked;
        var pill = document.getElementById('sp-quic-pill');
        try {
          var r = await api('/proxy/quic-block', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ enabled: want }) });
          if (pill) { pill.className = 'wis-pill ' + (want ? 'ok' : ''); pill.textContent = want ? '已开启' : '已关闭'; }
          toast(r.message || (want ? '已开启 QUIC 屏蔽' : '已关闭 QUIC 屏蔽'));
        } catch (e) {
          qChk.checked = !want;
          toast(e.message, true);
        }
      };

      var bUseM = document.getElementById('sp-use-mihomo');
      if (bUseM) bUseM.onclick = function () { openSwitchBackendModal('mihomo'); };
      var bUseS = document.getElementById('sp-use-singbox');
      if (bUseS) bUseS.onclick = function () { openSwitchBackendModal('sing-box'); };
      document.getElementById('sp-reload').onclick = async function () { try { var r = await api('/service/reload', { method: 'POST' }); toast(r.msg || '已热重载'); } catch (e) { toast(e.message, true); } };
      document.getElementById('sp-rmh').onclick = async function () { if (!confirm('确认重启当前代理内核？')) return; try { var r = await api('/service/restart-mihomo', { method: 'POST' }); toast(r.msg || '已重启'); } catch (e) { toast(e.message, true); } };
      document.getElementById('sp-rld').onclick = async function () { if (!confirm('确认重启 MosDNS？')) return; try { var r = await api('/service/restart-mosdns', { method: 'POST' }); toast(r.msg || '已重启'); } catch (e) { toast(e.message, true); } };

      if (forceRefresh) {
        api('/updates/check', { method: 'POST' }).then(function () { refreshHealthPill(); }).catch(function () {});
      } else {
        refreshHealthPill();
      }
      root.querySelectorAll('[data-kcheck]').forEach(function (b) { b.onclick = function () { loadSettingsProxyPage(true); }; });

      async function doUp(btn, base, payload, label) {
        if (!confirm('确认' + label + '？')) return;
        btn.disabled = true; btn.textContent = '下载校验替换中…';
        try {
          var r = await api(base + '/upgrade', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(payload) });
          toast('内核已更换：' + (r.version || 'OK'));
          refreshHealthPill();
          loadSettingsProxyPage(false);
        } catch (e) { toast('更换失败: ' + e.message, true); loadSettingsProxyPage(false); }
      }
      root.querySelectorAll('[data-kup-ch]').forEach(function (b) {
        b.onclick = function () { doUp(b, b.dataset.kupCh, { channel: b.dataset.ch }, (b.dataset.kupCh === '/singbox' ? '升级 sing-box ' : '升级 Mihomo ') + b.dataset.ch); };
      });
      root.querySelectorAll('[data-kup-url]').forEach(function (b) {
        b.onclick = function () {
          var u = (document.getElementById(b.dataset.inp).value || '').trim();
          if (!u) return toast('请填写内核下载直链', true);
          var shaEl = document.getElementById(b.dataset.inp.replace(/-url$/, '-sha'));
          var sha = shaEl ? (shaEl.value || '').trim() : '';
          if (!/^[0-9a-fA-F]{64}$/.test(sha)) return toast('自定义 URL 必须填写 64 位 SHA-256 摘要', true);
          doUp(b, b.dataset.kupUrl, { url: u, sha256: sha }, '从自定义 URL 更换内核');
        };
      });
      root.querySelectorAll('[data-kup-file]').forEach(function (b) {
        b.onclick = async function () {
          var fi = document.getElementById(b.dataset.inp);
          if (!fi || !fi.files || !fi.files.length) return toast('请先选择本地内核文件', true);
          if (!confirm('确认上传并更换为「' + fi.files[0].name + '」？')) return;
          b.disabled = true; b.textContent = '上传校验中…';
          try {
            var fd = new FormData(); fd.append('file', fi.files[0]);
            var r = await fetch('/api/mam' + b.dataset.kupFile + '/upload', { method: 'POST', body: fd });
            var j = await r.json();
            if (!r.ok || !j.ok) throw new Error(j.error || '失败');
            toast('更换成功：' + (j.version || 'OK'));
            refreshHealthPill();
            loadSettingsProxyPage(false);
          } catch (e) { toast('上传更换失败: ' + e.message, true); loadSettingsProxyPage(false); }
        };
      });
      root.querySelectorAll('[data-kback]').forEach(function (b) {
        b.onclick = async function () {
          if (!confirm('确认回滚至旧版备份内核？')) return;
          try {
            var r = await api(b.dataset.kback + '/rollback', { method: 'POST' });
            toast('已回滚至：' + (r.version || '旧内核'));
            refreshHealthPill();
            loadSettingsProxyPage(false);
          } catch (e) { toast(e.message, true); }
        };
      });
    } catch (e) {
      if (!isViewLoadCurrent(loadToken)) return;
      root.innerHTML = '<div class="wis-card">加载失败：' + esc(e.message) + '</div>';
    }
  }


  async function loadSettingsUpgradePage(forceRefresh) {
    var root = document.getElementById('wis-custom-view');
    if (!root) return;
    var loadToken = beginViewLoad();
    root.innerHTML = '<div class="wis-card">加载面板版本与 GitHub 更新状态…</div>';
    try {
      var pk = await api('/panel/status' + (forceRefresh === true ? '?refresh=1' : ''));
      if (!isViewLoadCurrent(loadToken)) return;
      var hasGhUp = !!(pk.has_update && pk.latest && pk.download_url);
      root.innerHTML =
        '<div class="wis-card" style="margin-bottom:14px">' +
          '<div class="wis-card-hd">' +
            '<div class="wis-card-t">m@m Panel 面板安全更新' +
              '<span class="wis-pill ok">预检 + 探活失败自动回退</span>' +
              '<span class="wis-pill acc wis-mono">当前：' + esc(pk.version || 'dev') + '</span>' +
              (hasGhUp ? '<span class="wis-pill ok wis-mono">GitHub 新版：' + esc(pk.latest) + '</span>' : (pk.latest ? '<span class="wis-pill">已是最新 (' + esc(pk.latest) + ')</span>' : '')) +
            '</div>' +
            '<div class="wis-row">' +
              '<button type="button" class="wis-btn sm" id="pnl-check-gh">检查 GitHub 新版</button>' +
              (hasGhUp ? '<button type="button" class="wis-btn sm pri" id="pnl-up-gh">⚡ 一键升级至 ' + esc(pk.latest) + '</button>' : '') +
              (pk.has_backup ? '<button type="button" class="wis-btn sm danger" id="pnl-rollback" title="备份版本：' + esc(pk.backup_version || '上一版') + '">回滚旧版面板</button>' : '') +
            '</div>' +
          '</div>' +
          '<div style="display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:10px;margin-bottom:14px">' +
            '<div class="wis-tile"><div class="wis-muted">当前运行版本</div><div class="wis-mono" style="font-weight:800;margin-top:4px">' + esc(pk.version || 'dev') + '</div></div>' +
            '<div class="wis-tile"><div class="wis-muted">GitHub 最新正式版</div><div class="wis-mono" style="font-weight:800;margin-top:4px;color:' + (hasGhUp ? 'var(--w-ok)' : 'inherit') + '">' + esc(pk.latest || '检测中…') + (pk.release_url ? ' <a href="' + esc(pk.release_url) + '" target="_blank" style="font-size:11px;font-weight:600;margin-left:6px">查看发布说明 ↗</a>' : '') + '</div></div>' +
            '<div class="wis-tile"><div class="wis-muted">已备份旧版 / 保护机制</div><div class="wis-mono" style="font-weight:700;margin-top:4px;color:var(--w-ok)">' + esc(pk.has_backup ? (pk.backup_version || '可回滚') : 'ELF 预检 + 12 秒看门狗') + '</div></div>' +
          '</div>' +
          (pk.upgrade_hint ? '<div class="wis-muted" style="margin-bottom:10px;color:var(--w-warn,#d97706)">' + esc(pk.upgrade_hint) + '</div>' : '') +
          '<div class="wis-muted" style="margin-bottom:10px">支持一键从 GitHub Releases 自动下载并热升级，或上传本地 <code>mam-panel</code> 二进制 / <code>mam-gateway-*.tar.gz</code> 发布包。更新期间全程不断网（不重启 MosDNS / 代理内核 / ECMP）。</div>' +
          '<div class="wis-row"><input class="wis-inp" id="pnl-url" style="flex:1" placeholder="粘贴 mam-panel 或 mam-gateway-*.tar.gz 下载直链 URL" value="' + esc(pk.download_url || '') + '" /><button type="button" class="wis-btn sm" id="pnl-up-url">下载并安全更新</button></div>' +
          '<div class="wis-row" style="margin-top:10px"><input class="wis-inp" id="pnl-sha" style="flex:1" placeholder="非官方 GitHub Release 下载必填：64 位 SHA-256（官方 Release 自动校验 Ed25519 签名清单）" /></div>' +
          '<div class="wis-row" style="margin-top:10px"><input type="file" id="pnl-file" style="font-size:12.5px" /><button type="button" class="wis-btn sm pri" id="pnl-up-file">上传本地包并安全更新</button></div>' +
        '</div>' +
        '<div class="wis-card">' +
          '<div class="wis-card-hd"><div class="wis-card-t">最近一次更新 / 回退日志</div><span class="wis-muted wis-mono">/var/log/mam-panel-upgrade.log</span></div>' +
          (pk.last_log
            ? '<pre class="wis-mono" style="margin:0;padding:12px;border-radius:12px;background:#0b1220;color:#cbd5e1;font-size:11.5px;overflow:auto">' + esc(pk.last_log) + '</pre>'
            : '<div class="wis-muted">暂无历史更新记录</div>') +
        '</div>';

      function waitPanelReconnect(expectMsg, expectVersion) {
        toast(expectMsg || '正在重启面板并探活，请稍候…');
        var tries = 0;
        var timer = setInterval(async function () {
          tries++;
          try {
            var st = await api('/panel/status');
            if (st && st.ok) {
              if (st.last_log && st.last_log.indexOf('ROLLBACK_DONE') !== -1) {
                clearInterval(timer);
                toast('新版本启动异常，看门狗已自动回退至旧版！', true);
                setTimeout(function () { window.location.reload(); }, 600);
                return;
              }
              // Old process answers until the watchdog restarts it; only
              // the expected new version counts as success.
              var want = (expectVersion || '').replace(/^.*?(v\d+\.\d+\.\d+).*$/, '$1');
              if (!want || (st.version || '').indexOf(want) !== -1) {
                clearInterval(timer);
                toast('面板探活通过，当前版本：' + (st.version || 'ok'));
                setTimeout(function () { window.location.reload(); }, 600);
                return;
              }
            }
          } catch (e) { /* restarting */ }
          if (tries >= 40) {
            clearInterval(timer);
            toast('升级未生效：版本未变化，请查看升级日志（last_log）排查', true);
          }
        }, 700);
      }

      document.getElementById('pnl-check-gh').onclick = function () { loadSettingsUpgradePage(true); };
      var bPnlGh = document.getElementById('pnl-up-gh');
      if (bPnlGh) bPnlGh.onclick = async function () {
        if (!confirm('确认一键从 GitHub 下载并热升级 m@m Panel 至 ' + pk.latest + '？（全程不断网，失败自动回退）')) return;
        bPnlGh.disabled = true; bPnlGh.textContent = '下载预检中…';
        try {
          var r = await api('/panel/upgrade', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ url: pk.download_url }) });
          waitPanelReconnect(r.msg, r.new_version || r.version);
        } catch (e) { toast('升级失败: ' + e.message, true); bPnlGh.disabled = false; bPnlGh.textContent = '⚡ 一键升级至 ' + pk.latest; }
      };
      var bPnlUrl = document.getElementById('pnl-up-url');
      if (bPnlUrl) bPnlUrl.onclick = async function () {
        var u = (document.getElementById('pnl-url').value || '').trim();
        if (!u) return toast('请填写面板下载直链 URL', true);
        var sha = (document.getElementById('pnl-sha').value || '').trim();
        if (!confirm('确认从该地址下载并安全更新 m@m Panel？（失败将自动回退）')) return;
        bPnlUrl.disabled = true; bPnlUrl.textContent = '下载预检中…';
        try {
          var r = await api('/panel/upgrade', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ url: u, sha256: sha }) });
          waitPanelReconnect(r.msg, r.new_version || r.version);
        } catch (e) { toast('更新已中止: ' + e.message, true); bPnlUrl.disabled = false; bPnlUrl.textContent = '下载并安全更新'; }
      };
      var bPnlFile = document.getElementById('pnl-up-file');
      if (bPnlFile) bPnlFile.onclick = async function () {
        var fi = document.getElementById('pnl-file');
        if (!fi || !fi.files || !fi.files.length) return toast('请先选择 mam-panel 或 mam-gateway-*.tar.gz 文件', true);
        if (!confirm('确认上传「' + fi.files[0].name + '」并安全更新面板？（失败将自动回退）')) return;
        bPnlFile.disabled = true; bPnlFile.textContent = '上传预检中…';
        try {
          var fd = new FormData(); fd.append('file', fi.files[0]);
          var resp = await fetch('/api/mam/panel/upgrade', { method: 'POST', body: fd });
          var j = await resp.json();
          if (!resp.ok || !j.ok) throw new Error(j.error || '更新失败');
          waitPanelReconnect(j.msg, j.new_version);
        } catch (e) { toast('更新已中止: ' + e.message, true); bPnlFile.disabled = false; bPnlFile.textContent = '上传本地包并安全更新'; }
      };
      var bPnlRb = document.getElementById('pnl-rollback');
      if (bPnlRb) bPnlRb.onclick = async function () {
        if (!confirm('确认回滚至旧版备份面板？')) return;
        bPnlRb.disabled = true;
        try {
          var r = await api('/panel/rollback', { method: 'POST' });
          waitPanelReconnect(r.msg, r.new_version || r.version);
        } catch (e) { toast('回滚失败: ' + e.message, true); bPnlRb.disabled = false; }
      };
    } catch (e) {
      if (!isViewLoadCurrent(loadToken)) return;
      root.innerHTML = '<div class="wis-card">加载失败：' + esc(e.message) + '</div>';
    }
  }


  async function loadSettingsNetworkPage(tierSel) {
    var root = document.getElementById('wis-custom-view');
    if (!root) return;
    var loadToken = beginViewLoad();
    root.innerHTML = '<div class="wis-card">正在检测宿主环境、网卡特性与内核网络栈…</div>';
    try {
      var q = tierSel ? ('?tier=' + encodeURIComponent(tierSel)) : '';
      var d = await api('/netopt/status' + q);
      if (!isViewLoadCurrent(loadToken)) return;
      var n = d.netopt || {}, env = n.env || {}, items = n.items || [];
      var tierMap = { lite: '轻量 16MB (<1G 内存)', balanced: '均衡 32MB (1~3G 内存)', turbo: '极速 64MB (≥3G 内存)' };
      var curTier = tierSel || env.recommended_tier || 'balanced';
      var scoreCls = n.score >= 85 ? 'ok' : (n.score >= 60 ? 'warn' : 'bad');

      root.innerHTML =
        '<div class="wis-card" style="margin-bottom:14px">' +
          '<div class="wis-card-hd">' +
            '<div class="wis-card-t">当前环境体检与自适应网络优化 <span class="wis-pill ' + scoreCls + '">健康度 ' + (n.score || 0) + '%（' + (n.optimal || 0) + '/' + (n.total || 0) + ' 已最优）</span></div>' +
            '<button type="button" class="wis-btn sm" id="no-recheck">重新体检</button>' +
          '</div>' +
          '<div style="display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:10px;margin-bottom:14px">' +
            '<div class="wis-tile"><div class="wis-muted">运行环境</div><div class="wis-mono" style="font-weight:800;margin-top:4px">' + esc((env.virt_type || 'linux').toUpperCase()) + (env.is_container ? ' 容器' : ' 独立内核') + '</div><div class="wis-muted" style="font-size:11px;margin-top:2px">' + esc(env.kernel_release || '') + '</div></div>' +
            '<div class="wis-tile"><div class="wis-muted">主出口网卡 / 队列</div><div class="wis-mono" style="font-weight:800;margin-top:4px">' + esc(env.primary_iface || 'eth0') + ' · ' + esc(env.qdisc || '-') + '</div><div class="wis-muted" style="font-size:11px;margin-top:2px">GRO:' + esc(env.gro) + ' GSO:' + esc(env.gso) + ' TSO:' + esc(env.tso) + '</div></div>' +
            '<div class="wis-tile"><div class="wis-muted">硬件资源与进程配额</div><div class="wis-mono" style="font-weight:800;margin-top:4px">' + (env.cpus || '-') + 'C (' + esc(env.cgroup_cpus || 'all') + ') / ' + (env.mem_total_mb || 0) + ' MB</div><div class="wis-muted" style="font-size:11px;margin-top:2px">档位:' + esc(env.recommended_tier) + ' · GOMEMLIMIT:' + esc(env.recommended_mem_limit || '1024MiB') + '</div></div>' +
            '<div class="wis-tile"><div class="wis-muted">BBR / TUN / 单臂 NAT</div><div class="wis-mono" style="font-weight:800;margin-top:4px">' + (env.bbr_supported ? 'BBR' : 'NoBBR') + ' · MTU ' + esc(env.utun_mtu || '--') + '</div><div class="wis-muted" style="font-size:11px;margin-top:2px">MASQ v4:' + (env.has_masq_v4 ? '✓' : '✗') + ' v6:' + (env.has_masq_v6 ? '✓' : '✗') + ' · 自愈:' + ((env.auto_heal && env.auto_heal.enabled) ? '开' : '关') + '</div></div>' +
          '</div>' +
          '<div class="wis-tile">' +
            '<div class="wis-row" style="justify-content:space-between">' +
              '<div class="wis-row">' +
                '<span class="wis-muted" style="font-weight:700">优化档位：</span>' +
                '<select class="wis-sel" id="no-tier">' +
                  '<option value="auto" ' + (!tierSel ? 'selected' : '') + '>自动推荐（' + esc(tierMap[env.recommended_tier] || '') + '）</option>' +
                  '<option value="lite" ' + (curTier === 'lite' && tierSel ? 'selected' : '') + '>轻量 16MB 缓冲</option>' +
                  '<option value="balanced" ' + (curTier === 'balanced' && tierSel ? 'selected' : '') + '>均衡 32MB 缓冲</option>' +
                  '<option value="turbo" ' + (curTier === 'turbo' && tierSel ? 'selected' : '') + '>极速 64MB 缓冲</option>' +
                '</select>' +
                '<label style="font-size:12.5px;display:inline-flex;align-items:center;gap:5px;cursor:pointer"><input type="checkbox" id="no-gro" checked /> 关闭主网卡 GRO（防旁路由抖动）</label>' +
                '<label style="font-size:12.5px;display:inline-flex;align-items:center;gap:5px;cursor:pointer"><input type="checkbox" id="no-persist" checked /> 开机持久化</label>' +
                '<label style="font-size:12.5px;display:inline-flex;align-items:center;gap:5px;cursor:pointer"><input type="checkbox" id="no-autoheal" ' + ((env.auto_heal && env.auto_heal.enabled) ? 'checked' : '') + ' /> 5分钟自动自愈</label>' +
              '</div>' +
              '<button type="button" class="wis-btn pri" id="no-apply">一键针对性优化</button>' +
            '</div>' +
            '<div id="no-result" style="margin-top:8px"></div>' +
          '</div>' +
        '</div>' +
        '<div class="wis-card">' +
          '<div class="wis-card-hd"><div class="wis-card-t">逐项网络参数诊断</div><span class="wis-muted">优化前自动备份快照至 /etc/mihomo/netopt-backup.json</span></div>' +
          '<div class="wis-tbl-wrap"><table class="wis-tbl"><thead><tr><th>检查项</th><th>当前值</th><th>推荐值</th><th>状态</th><th>说明</th></tr></thead><tbody>' +
            items.map(function (it) {
              var badge = it.status === 'optimal' ? '<span class="wis-pill ok">已最优</span>' : (it.status === 'readonly' ? '<span class="wis-pill">容器只读(继承宿主机)</span>' : '<span class="wis-pill warn">建议优化</span>');
              return '<tr><td><b>' + esc(it.label) + '</b><div class="wis-muted wis-mono" style="font-size:11px">' + esc(it.key) + '</div></td><td class="wis-mono">' + esc(it.current || '-') + '</td><td class="wis-mono">' + esc(it.recommended || '-') + '</td><td>' + badge + '</td><td class="wis-muted">' + esc(it.note) + '</td></tr>';
            }).join('') +
          '</tbody></table></div>' +
        '</div>';

      document.getElementById('no-recheck').onclick = function () { loadSettingsNetworkPage(tierSel); };
      document.getElementById('no-tier').onchange = function () {
        var v = this.value;
        loadSettingsNetworkPage(v === 'auto' ? '' : v);
      };
      var ahEl = document.getElementById('no-autoheal');
      if (ahEl) ahEl.onchange = async function () {
        try {
          await api('/netopt/auto-heal', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ enabled: ahEl.checked }) });
          toast(ahEl.checked ? '已开启 5 分钟自动数据面自愈守护' : '已暂停自动自愈守护');
        } catch (e) { toast(e.message, true); }
      };
      document.getElementById('no-apply').onclick = async function () {
        var btn = this;
        var tier = document.getElementById('no-tier').value;
        var disableGRO = document.getElementById('no-gro').checked;
        var persist = document.getElementById('no-persist').checked;
        btn.disabled = true; btn.textContent = '优化中…';
        try {
          var r = await api('/netopt/apply', {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ tier: tier, disable_gro: disableGRO, persist: persist })
          });
          toast(r.msg || '网络优化已应用');
          loadSettingsNetworkPage(tier === 'auto' ? '' : tier);
        } catch (e) {
          toast('优化失败: ' + e.message, true);
          btn.disabled = false; btn.textContent = '一键针对性优化';
        }
      };
    } catch (e) {
      if (!isViewLoadCurrent(loadToken)) return;
      root.innerHTML = '<div class="wis-card">环境体检失败：' + esc(e.message) + '</div>';
    }
  }

  function loadSettingsPanelPage() {
    var root = document.getElementById('wis-custom-view');
    if (!root) return;
    root.innerHTML =
      '<div class="wis-card" style="margin-bottom:14px"><div class="wis-card-hd"><div class="wis-card-t">面板外观与布局定制</div><span class="wis-pill acc">Liquid Glass 视觉引擎</span></div><div id="sp-ap-box">' + renderAppearanceBody() + '</div></div>' +
      '<div class="wis-card"><div class="wis-card-hd"><div class="wis-card-t">网关时区与 RFC 9636 Slim TZif 解析诊断</div><span class="wis-pill ok" id="tz-fmt-pill">RFC 9636 TZif</span></div>' +
        '<div class="wis-row" style="gap:8px;margin-bottom:10px;flex-wrap:wrap">' +
          '<select class="wis-inp" id="tz-sel" style="min-width:220px">' +
            '<option value="Asia/Shanghai">Asia/Shanghai (东八区 · 无夏令时)</option>' +
            '<option value="Asia/Tokyo">Asia/Tokyo (日本标准时间)</option>' +
            '<option value="Asia/Singapore">Asia/Singapore (新加坡)</option>' +
            '<option value="America/New_York">America/New_York (美东 · 夏令时/冬季偏移)</option>' +
            '<option value="America/Los_Angeles">America/Los_Angeles (美西 · 夏令时/冬季偏移)</option>' +
            '<option value="Europe/London">Europe/London (伦敦 · 夏令时/冬季偏移)</option>' +
            '<option value="Europe/Berlin">Europe/Berlin (中欧 · 夏令时/冬季偏移)</option>' +
            '<option value="Australia/Sydney">Australia/Sydney (悉尼 · 南半球跨年夏令时)</option>' +
            '<option value="UTC">UTC (协调世界时)</option>' +
          '</select>' +
          '<button class="wis-btn sm" id="tz-inspect">解析预览</button>' +
          '<button class="wis-btn sm pri" id="tz-apply">设为网关系统时区</button>' +
        '</div>' +
        '<div id="tz-info-box" class="wis-sub wis-mono">正在读取系统时区与 TZif 元数据...</div>' +
      '</div>';
    var box = document.getElementById('sp-ap-box');
    bindAppearanceEvents(box, loadSettingsPanelPage);

    async function loadTZ(tz) {
      try {
        var r = await api('/system/timezone' + (tz ? ('?tz=' + encodeURIComponent(tz)) : ''));
        var sel = document.getElementById('tz-sel');
        if (sel && r.timezone && !tz) sel.value = r.timezone;
        var pill = document.getElementById('tz-fmt-pill');
        if (pill) pill.textContent = (r.format || 'TZif') + ' · ' + (r.tzif_version || '');
        var ib = document.getElementById('tz-info-box');
        if (ib) {
          ib.innerHTML =
            '当前时区: <strong>' + esc(r.timezone) + '</strong> · 本地时间: <strong>' + esc(r.local_time) + '</strong><br>' +
            '当前偏移: <strong>' + esc(r.current_offset) + ' (' + esc(r.current_abbr) + ')</strong> · 夏令时状态: <strong>' + (r.is_dst ? '夏令时 (DST)' : '冬季/标准时间 (STD)') + '</strong><br>' +
            '冬季标准偏移: <strong>' + esc(r.winter_offset) + ' (' + esc(r.winter_abbr) + ')</strong>' +
            (r.has_dst ? (' · 夏季偏移: <strong>' + esc(r.summer_offset) + ' (' + esc(r.summer_abbr) + ')</strong>') : ' · 无夏令时切换') +
            (r.next_transition ? (' · 下次切换: ' + esc(r.next_transition)) : '') + '<br>' +
            'POSIX Footer (RFC 9636): <code>' + esc(r.posix_footer || '--') + '</code> · 跃迁记录数: ' + (r.transition_count || 0);
        }
      } catch (e) {
        var ib2 = document.getElementById('tz-info-box');
        if (ib2) ib2.textContent = '时区解析失败: ' + e.message;
      }
    }
    loadTZ('');
    document.getElementById('tz-inspect').onclick = function () { loadTZ(document.getElementById('tz-sel').value); };
    document.getElementById('tz-apply').onclick = async function () {
      var tz = document.getElementById('tz-sel').value;
      try {
        var r = await api('/system/timezone', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ timezone: tz }) });
        toast(r.message || '时区已更新');
        loadTZ(tz);
      } catch (e) { toast(e.message, true); }
    };
  }

  function loadGuidePage() {
    var root = document.getElementById('wis-custom-view');
    if (!root) return;
    var defaultIP = (window.location.hostname && /^\d+\.\d+\.\d+\.\d+$/.test(window.location.hostname)) ? window.location.hostname : '192.168.1.2';
    var prefix = defaultIP.split('.').slice(0, 3).join('.');
    var st = window.__LDM_GUIDE_CFG__ || { gw: defaultIP, bak: prefix + '.252', lan: prefix + '.0/24' };
    window.__LDM_GUIDE_CFG__ = st;
    var ros = ':local mamIP "' + st.gw + '"\n:local bakDNS "' + st.bak + '"\n/ip route remove [find comment="m@m-FakeIP静态路由"]\n/ip route add dst-address=198.18.0.0/15 gateway=$mamIP check-gateway=ping distance=1 comment="m@m-FakeIP静态路由"\n/ip dhcp-server network set [find address="' + st.lan + '"] dns-server="$mamIP,$bakDNS"';
    var ow = 'MAM_IP="' + st.gw + '"\nBAK_DNS="' + st.bak + '"\nuci -q del dhcp.lan.dhcp_option || true\nuci add_list dhcp.lan.dhcp_option="6,$MAM_IP,$BAK_DNS"\nuci commit dhcp && /etc/init.d/dnsmasq reload\nuci set network.mam_fakeip=route\nuci set network.mam_fakeip.interface=lan\nuci set network.mam_fakeip.target=198.18.0.0/15\nuci set network.mam_fakeip.gateway="$MAM_IP"\nuci commit network && /etc/init.d/network reload';
    var ver = 'dig @' + st.gw + ' www.youtube.com A +short\ndig @' + st.gw + ' www.baidu.com A +short';
    root.innerHTML =
      '<div class="wis-card" style="margin-bottom:14px">' +
        '<div class="wis-card-hd"><div class="wis-card-t">主路由无损分流牵引参数</div><span class="wis-pill ok">Fake-IP 198.18.0.0/15</span></div>' +
        '<div class="wis-row">' +
          '<input class="wis-inp" id="g-gw" value="' + esc(st.gw) + '" placeholder="网关 IP" />' +
          '<input class="wis-inp" id="g-bak" value="' + esc(st.bak) + '" placeholder="备 DNS" />' +
          '<input class="wis-inp" id="g-lan" value="' + esc(st.lan) + '" placeholder="LAN 网段" />' +
          '<button type="button" class="wis-btn pri" id="g-apply">刷新命令</button>' +
        '</div>' +
      '</div>' +
      '<div class="wis-grid12">' +
        '<div class="wis-card wis-s6"><div class="wis-card-hd"><div class="wis-card-t">RouterOS v7 一键命令</div><button type="button" class="wis-btn sm pri" data-cp="c-ros">复制</button></div><pre id="c-ros" class="wis-mono" style="background:#0b1220;color:#cbd5e1;padding:12px;border-radius:12px;overflow:auto;font-size:11.5px;margin:0">' + esc(ros) + '</pre></div>' +
        '<div class="wis-card wis-s6"><div class="wis-card-hd"><div class="wis-card-t">OpenWrt / ImmortalWrt</div><button type="button" class="wis-btn sm pri" data-cp="c-ow">复制</button></div><pre id="c-ow" class="wis-mono" style="background:#0b1220;color:#cbd5e1;padding:12px;border-radius:12px;overflow:auto;font-size:11.5px;margin:0">' + esc(ow) + '</pre></div>' +
        '<div class="wis-card wis-s12"><div class="wis-card-hd"><div class="wis-card-t">通用验收命令</div><button type="button" class="wis-btn sm pri" data-cp="c-ver">复制</button></div><pre id="c-ver" class="wis-mono" style="background:#0b1220;color:#cbd5e1;padding:12px;border-radius:12px;overflow:auto;font-size:11.5px;margin:0">' + esc(ver) + '</pre></div>' +
      '</div>';
    document.getElementById('g-apply').onclick = function () {
      st.gw = document.getElementById('g-gw').value.trim() || defaultIP;
      st.bak = document.getElementById('g-bak').value.trim() || (prefix + '.252');
      st.lan = document.getElementById('g-lan').value.trim() || (prefix + '.0/24');
      loadGuidePage(); toast('命令已刷新');
    };
    root.querySelectorAll('[data-cp]').forEach(function (b) { b.onclick = function () { copyText(document.getElementById(b.dataset.cp).textContent); }; });
  }

  /* ==========================================================================
   * 12.4 WireGuard Home-VPN Page (Native Kernel wg0 + Local QR Code)
   * ========================================================================== */
  async function loadWireGuardPage() {
    var root = document.getElementById('wis-custom-view');
    if (!root) return;
    var loadToken = beginViewLoad();
    root.innerHTML = '<div class="wis-card">加载 WireGuard 回家服务状态…</div>';
    try {
      var d = await api('/wg');
      if (!isViewLoadCurrent(loadToken)) return;
      var cfg = d.config || {};
      var peers = d.peers || [];
      var gwIP = (window.location.hostname && /^\d+\.\d+\.\d+\.\d+$/.test(window.location.hostname)) ? window.location.hostname : '192.168.1.2';
      var extPort = cfg.ext_port || cfg.port || 51820;
      var rosCmd = '/ip firewall nat add chain=dstnat in-interface-list=WAN protocol=udp dst-port=' + extPort + ' action=dst-nat to-addresses=' + gwIP + ' to-ports=' + (cfg.port || 51820) + ' comment="m@m回家-WireGuard-UDP"';

      function fmtHS(ts) {
        if (!ts) return '尚未连接';
        var diff = Math.max(0, Math.floor(Date.now() / 1000) - ts);
        if (diff < 60) return diff + ' 秒前';
        if (diff < 3600) return Math.floor(diff / 60) + ' 分钟前';
        return Math.floor(diff / 3600) + ' 小时前';
      }

      root.innerHTML =
        (!d.tools_installed ? '<div class="wis-card" style="margin-bottom:14px;border-color:rgba(245,158,11,.5)"><b>提示：</b>当前系统未安装 <span class="wis-mono">wireguard-tools</span>，请先在终端执行 <span class="wis-mono">apt install -y wireguard-tools qrencode</span>。</div>' : '') +
        '<div class="wis-card" style="margin-bottom:14px">' +
          '<div class="wis-card-hd">' +
            '<div class="wis-card-t">WireGuard 内核态回家服务端 (' + esc(cfg.interface || 'wg0') + ') ' +
              (d.running ? '<span class="wis-pill ok">运行中 · UDP :' + (cfg.port || 51820) + '</span>' : '<span class="wis-pill">已停止</span>') +
            '</div>' +
            '<label style="display:inline-flex;align-items:center;gap:8px;cursor:pointer;font-size:13px;font-weight:700">' +
              '<span>' + (cfg.enabled ? '已启用' : '启用服务') + '</span>' +
              '<input type="checkbox" id="wg-enable" ' + (cfg.enabled ? 'checked' : '') + ' />' +
            '</label>' +
          '</div>' +
          '<div style="display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:10px;margin-bottom:10px">' +
            '<div><div class="wis-muted" style="margin-bottom:4px;font-weight:700">UDP 监听端口</div><input class="wis-inp wis-mono" id="wg-port" type="number" style="width:100%;box-sizing:border-box" value="' + esc(cfg.port || 51820) + '" /></div>' +
            '<div><div class="wis-muted" style="margin-bottom:4px;font-weight:700">隧道内网段 (CIDR)</div><input class="wis-inp wis-mono" id="wg-subnet" style="width:100%;box-sizing:border-box" value="' + esc(cfg.subnet || '10.66.66.1/24') + '" /></div>' +
            '<div><div class="wis-muted" style="margin-bottom:4px;font-weight:700">MTU（默认 1420）</div><input class="wis-inp wis-mono" id="wg-mtu" type="number" style="width:100%;box-sizing:border-box" value="' + esc(cfg.mtu || 1420) + '" /></div>' +
          '</div>' +
          '<div style="display:grid;grid-template-columns:2fr 1fr 1fr;gap:10px;margin-bottom:12px">' +
            '<div><div class="wis-muted" style="margin-bottom:4px;font-weight:700">公网 DDNS 域名或公网 IP</div><div style="display:flex;gap:6px;align-items:center"><input class="wis-inp wis-mono" id="wg-ep" style="flex:1;min-width:0;box-sizing:border-box" value="' + esc(cfg.endpoint || '') + '" placeholder="例如：home.yourdomain.com" /><select class="wis-sel" id="wg-ep-ddns" style="display:none;width:130px;flex:0 0 auto"></select></div></div>' +
            '<div><div class="wis-muted" style="margin-bottom:4px;font-weight:700">外网映射 UDP 端口</div><input class="wis-inp wis-mono" id="wg-extport" type="number" style="width:100%;box-sizing:border-box" value="' + esc(extPort) + '" /></div>' +
            '<div><div class="wis-muted" style="margin-bottom:4px;font-weight:700">家里内网网段</div><input class="wis-inp wis-mono" id="wg-homecidr" style="width:100%;box-sizing:border-box" value="' + esc(cfg.home_cidr || '192.168.0.0/24') + '" /></div>' +
          '</div>' +
          '<div class="wis-row" style="justify-content:space-between">' +
            '<span class="wis-muted wis-mono" style="font-size:11.5px">出口网卡：' + esc(d.primary_iface || 'eth0') + '</span>' +
            '<div class="wis-row">' +
              '<button type="button" class="wis-btn sm" id="wg-refresh">刷新状态</button>' +
              '<button type="button" class="wis-btn sm pri" id="wg-save">保存并应用</button>' +
            '</div>' +
          '</div>' +
        '</div>' +
        '<div class="wis-card" style="margin-bottom:14px">' +
          '<div class="wis-card-hd">' +
            '<div class="wis-card-t">回家设备列表 (Peers) <span class="wis-pill">' + peers.length + ' 台</span></div>' +
            '<div class="wis-row">' +
              '<input class="wis-inp" id="wg-new-name" placeholder="设备名（如 iPhone / MacBook）" style="width:200px" />' +
              '<button type="button" class="wis-btn sm pri" id="wg-add-peer">＋ 添加设备</button>' +
            '</div>' +
          '</div>' +
          (peers.length ? (
            '<div class="wis-tbl-wrap"><table class="wis-tbl"><thead><tr><th>设备名称</th><th>分配 IP</th><th>连接状态</th><th>最近握手</th><th>累计流量 (↓/↑)</th><th>实时速度 (↓/↑)</th><th style="text-align:right">操作</th></tr></thead><tbody>' +
            peers.map(function (p, idx) {
              var stBadge = !p.enabled ? '<span class="wis-pill">已停用</span>' : (p.online ? '<span class="wis-pill ok">在线</span>' : '<span class="wis-pill">离线</span>');
              return '<tr>' +
                '<td><b>' + esc(p.name) + '</b><div class="wis-muted wis-mono" style="font-size:11px">' + esc((p.public_key || '').slice(0, 18)) + '…</div></td>' +
                '<td class="wis-mono">' + esc(p.address) + '</td>' +
                '<td id="wg-st-' + idx + '">' + stBadge + '</td>' +
                '<td class="wis-muted" id="wg-hs-' + idx + '">' + esc(fmtHS(p.latest_handshake)) + (p.remote_endpoint ? '<div class="wis-mono" style="font-size:10.5px">' + esc(p.remote_endpoint) + '</div>' : '') + '</td>' +
                '<td class="wis-mono" style="font-size:12px" id="wg-tr-' + idx + '">↓' + fmtBytes(p.tx_bytes) + ' · ↑' + fmtBytes(p.rx_bytes) + '</td>' +
                '<td class="wis-mono" style="font-size:12px;white-space:nowrap" id="wg-sp-' + idx + '"><span class="wis-muted">↓0 B/s · ↑0 B/s</span></td>' +
                '<td style="text-align:right"><div class="wis-row" style="justify-content:flex-end;gap:6px">' +
                  '<button type="button" class="wis-btn sm pri" data-wg-exp="' + idx + '">扫码 / 导出</button>' +
                  '<button type="button" class="wis-btn sm" data-wg-tog="' + idx + '">' + (p.enabled ? '停用' : '启用') + '</button>' +
                  '<button type="button" class="wis-btn sm danger" data-wg-del="' + idx + '">删除</button>' +
                '</div></td>' +
              '</tr>';
            }).join('') +
            '</tbody></table></div>'
          ) : (
            '<div class="wis-tile" style="padding:16px;text-align:center">' +
              '<div style="font-weight:700;margin-bottom:4px">还没有回家设备</div>' +
              '<div class="wis-muted" style="font-size:12.5px">在右上角输入设备名称（如 <b>iPhone</b>）点「＋ 添加设备」，即可自动分配独立 IP 与密钥，使用手机官方 WireGuard App 扫码即连。</div>' +
            '</div>'
          )) +
        '</div>' +
        '<div class="wis-card">' +
          '<div class="wis-card-hd">' +
            '<div class="wis-card-t">主路由 WireGuard 端口放行提示</div>' +
            '<span class="wis-pill ok">仅需放行 UDP 端口</span>' +
          '</div>' +
          '<div class="wis-row" style="margin-bottom:10px;flex-wrap:wrap;gap:6px">' +
            '<span class="wis-muted" style="font-size:12.5px;font-weight:700">当前需放行：</span>' +
            '<span class="wis-pill acc">UDP :' + extPort + ' → ' + esc(gwIP) + ':' + (cfg.port || 51820) + '</span>' +
            '<span class="wis-muted" style="font-size:12px">（不依赖 Mihomo / sing-box，切代理内核不断连；客户端 DNS 自动指向本机 MosDNS）</span>' +
          '</div>' +
          '<div class="wis-tile">' +
            '<div class="wis-row" style="justify-content:space-between;margin-bottom:6px;flex-wrap:wrap;gap:6px"><b style="font-size:12.5px">RouterOS v7 一键 UDP 端口映射 <span id="wg-ros-nat-st" class="wis-pill" style="margin-left:6px;font-size:11px;display:none"></span></b><div class="wis-row" style="gap:6px"><button type="button" class="wis-btn sm pri" id="wg-sync-ros" style="display:none">一键同步到 ROS</button><button type="button" class="wis-btn sm danger" id="wg-rm-ros" style="display:none">移除 ROS 映射</button><button type="button" class="wis-btn sm" id="wg-cp-ros">复制命令</button></div></div>' +
            '<pre id="wg-ros-cmd" class="wis-mono" style="background:#0b1220;color:#cbd5e1;padding:10px;border-radius:10px;overflow:auto;font-size:11.5px;margin:0">' + esc(rosCmd) + '</pre>' +
          '</div>' +
        '</div>';

      document.getElementById('wg-refresh').onclick = loadWireGuardPage;
      if (peers.length) {
        var wgPrevSample = { ts: Date.now(), map: {} };
        peers.forEach(function (p) { wgPrevSample.map[p.public_key || p.id] = { tx: Number(p.tx_bytes || 0), rx: Number(p.rx_bytes || 0) }; });
        if (connAutoTimer) clearInterval(connAutoTimer);
        connAutoTimer = setInterval(async function () {
          if (!isViewLoadCurrent(loadToken) || curSection !== 'inbounds' || curTab !== 'wg') return;
          try {
            var nd = await api('/wg');
            if (!isViewLoadCurrent(loadToken)) return;
            var np = (nd && nd.peers) || [];
            var now = Date.now();
            var dt = Math.max(0.5, (now - wgPrevSample.ts) / 1000);
            np.forEach(function (p, idx) {
              var key = p.public_key || p.id;
              var prev = wgPrevSample.map[key];
              var tx = Number(p.tx_bytes || 0), rx = Number(p.rx_bytes || 0);
              var spDown = prev ? Math.max(0, (tx - prev.tx) / dt) : 0;
              var spUp = prev ? Math.max(0, (rx - prev.rx) / dt) : 0;
              wgPrevSample.map[key] = { tx: tx, rx: rx };
              var trEl = document.getElementById('wg-tr-' + idx);
              var spEl = document.getElementById('wg-sp-' + idx);
              var hsEl = document.getElementById('wg-hs-' + idx);
              var stEl2 = document.getElementById('wg-st-' + idx);
              if (trEl) trEl.textContent = '↓' + fmtBytes(tx) + ' · ↑' + fmtBytes(rx);
              if (spEl) {
                var activeSp = spDown > 1024 || spUp > 1024;
                spEl.innerHTML = '<span style="color:' + (activeSp ? 'var(--w-ok)' : 'var(--w-muted)') + '">↓' + fmtBytes(spDown) + '/s · ↑' + fmtBytes(spUp) + '/s</span>';
              }
              if (hsEl) hsEl.innerHTML = esc(fmtHS(p.latest_handshake)) + (p.remote_endpoint ? '<div class="wis-mono" style="font-size:10.5px">' + esc(p.remote_endpoint) + '</div>' : '');
              if (stEl2) stEl2.innerHTML = !p.enabled ? '<span class="wis-pill">已停用</span>' : (p.online ? '<span class="wis-pill ok">在线</span>' : '<span class="wis-pill">离线</span>');
            });
            wgPrevSample.ts = now;
          } catch (_) {}
        }, 2500);
      }
      document.getElementById('wg-cp-ros').onclick = function () { copyText(document.getElementById('wg-ros-cmd').textContent); };
      (async function () {
        var stEl = document.getElementById('wg-ros-nat-st');
        var bSync = document.getElementById('wg-sync-ros');
        var bRm = document.getElementById('wg-rm-ros');
        try {
          var rh = await api('/ros/health');
          if (!rh || !rh.available) return;
          if (stEl) stEl.style.display = '';
          if (bSync) bSync.style.display = '';
          if (bRm) bRm.style.display = '';
          var p = (rh.ports || []).find(function (x) { return x.kind === 'wireguard'; });
          if (stEl) {
            if (!cfg.enabled) { stEl.textContent = '服务未启用'; }
            else if (p && p.mapped_nat && p.mapped_fw) { stEl.className = 'wis-pill ok'; stEl.textContent = 'ROS 已映射并放行'; }
            else { stEl.className = 'wis-pill warn'; stEl.textContent = 'ROS 未完成映射'; }
          }
        } catch (e) {}
      })();
      document.getElementById('wg-sync-ros').onclick = async function () {
        try {
          var r = await api('/ros/nat/sync', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ action: 'sync', name: 'WireGuard', protocol: 'udp', ext_port: Number(extPort), int_port: Number(cfg.port || 51820) }) });
          toast((r.changes || ['已同步']).join('；'), 'ok');
          loadWireGuardPage();
        } catch (e) { toast('同步 ROS 失败：' + e.message, true); }
      };
      document.getElementById('wg-rm-ros').onclick = async function () {
        if (!confirm('确认从主路由移除自动创建的 WireGuard 端口映射？')) return;
        try {
          var r = await api('/ros/nat/sync', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ action: 'remove', name: 'WireGuard', protocol: 'udp', ext_port: Number(extPort), int_port: Number(cfg.port || 51820) }) });
          toast((r.changes || ['已移除']).join('；'), 'ok');
          loadWireGuardPage();
        } catch (e) { toast('移除失败：' + e.message, true); }
      };

      attachDDNSPicker('wg-ep', 'wg-ep-ddns');

      async function saveWGConfig(overrideEnabled) {
        var en = overrideEnabled !== undefined ? overrideEnabled : document.getElementById('wg-enable').checked;
        var payload = {
          enabled: en,
          port: parseInt(document.getElementById('wg-port').value, 10) || 51820,
          subnet: (document.getElementById('wg-subnet').value || '').trim() || '10.66.66.1/24',
          mtu: parseInt(document.getElementById('wg-mtu').value, 10) || 1420,
          endpoint: (document.getElementById('wg-ep').value || '').trim(),
          ext_port: parseInt(document.getElementById('wg-extport').value, 10) || 51820,
          home_cidr: (document.getElementById('wg-homecidr').value || '').trim() || '192.168.0.0/24'
        };
        try {
          var r = await api('/wg/config', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(payload) });
          toast(en ? (r.running ? 'WireGuard 已启动并监听 UDP :' + payload.port : '配置已保存') : 'WireGuard 已停止');
          loadWireGuardPage();
        } catch (e) { toast('保存失败: ' + e.message, true); loadWireGuardPage(); }
      }
      document.getElementById('wg-save').onclick = function () { saveWGConfig(); };
      document.getElementById('wg-enable').onchange = function () { saveWGConfig(this.checked); };

      async function addPeer() {
        var inp = document.getElementById('wg-new-name');
        var name = (inp.value || '').trim() || ('设备-' + (peers.length + 1));
        var btn = document.getElementById('wg-add-peer');
        btn.disabled = true; btn.textContent = '创建中…';
        try {
          await api('/wg/peers', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ name: name }) });
          toast('已添加设备「' + name + '」' + (d.running ? '并热同步生效' : ''));
          loadWireGuardPage();
        } catch (e) { toast('添加失败: ' + e.message, true); btn.disabled = false; btn.textContent = '＋ 添加设备'; }
      }
      document.getElementById('wg-add-peer').onclick = addPeer;
      document.getElementById('wg-new-name').onkeydown = function (e) { if (e.key === 'Enter') addPeer(); };

      root.querySelectorAll('[data-wg-exp]').forEach(function (b) {
        b.onclick = function () { openWGExportModal(peers[Number(b.dataset.wgExp)], cfg, gwIP); };
      });
      root.querySelectorAll('[data-wg-tog]').forEach(function (b) {
        b.onclick = async function () {
          var p = peers[Number(b.dataset.wgTog)];
          b.disabled = true;
          try {
            await api('/wg/peers/' + encodeURIComponent(p.id), {
              method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ enabled: !p.enabled })
            });
            toast(p.enabled ? '已停用设备并热同步' : '已启用设备并热同步');
            loadWireGuardPage();
          } catch (e) { toast('操作失败: ' + e.message, true); b.disabled = false; }
        };
      });
      root.querySelectorAll('[data-wg-del]').forEach(function (b) {
        b.onclick = async function () {
          var p = peers[Number(b.dataset.wgDel)];
          if (!confirm('确认删除设备「' + p.name + '」(' + p.address + ')？该设备将立即失去回家访问权限。')) return;
          b.disabled = true;
          try {
            await api('/wg/peers/' + encodeURIComponent(p.id), { method: 'DELETE' });
            toast('已删除设备并热同步');
            loadWireGuardPage();
          } catch (e) { toast('删除失败: ' + e.message, true); b.disabled = false; }
        };
      });
    } catch (e) {
      if (!isViewLoadCurrent(loadToken)) return;
      root.innerHTML = '<div class="wis-card">加载 WireGuard 失败：' + esc(e.message) + '</div>';
    }
  }

  async function attachDDNSPicker(inputId, selectId) {
    var inp = document.getElementById(inputId);
    var sel = document.getElementById(selectId);
    if (!inp || !sel) return;
    try {
      var st = await api('/external/state');
      var list = (st && st.state && Array.isArray(st.state.ddns)) ? st.state.ddns : [];
      var seen = {};
      var items = [];
      list.forEach(function (d) {
        var dom = (d && d.domain || '').trim();
        if (!dom || seen[dom]) return;
        seen[dom] = true;
        items.push({ domain: dom, enabled: !!d.enabled, stack: (d.ip_stack || 'ipv4').toUpperCase() });
      });
      if (!items.length) return;
      items.sort(function (a, b) { return (b.enabled ? 1 : 0) - (a.enabled ? 1 : 0); });
      sel.innerHTML = '<option value="">🔗 联动 DDNS</option>' + items.map(function (it) {
        return '<option value="' + esc(it.domain) + '">' + esc(it.domain) + ' (' + esc(it.stack) + ')</option>';
      }).join('');
      sel.style.display = '';
      if (!inp.value.trim()) {
        inp.value = items[0].domain;
        sel.value = items[0].domain;
      } else if (seen[inp.value.trim()]) {
        sel.value = inp.value.trim();
      }
      sel.onchange = function () {
        if (sel.value) {
          inp.value = sel.value;
          inp.dispatchEvent(new Event('input'));
        }
      };
    } catch (_) {}
  }

  function openWGExportModal(peer, cfg, gwIP) {
    var extPort = cfg.ext_port || cfg.port || 51820;
    var body =
      '<div style="display:flex;flex-direction:column;gap:12px">' +
        '<div class="wis-tile" id="wge-tip" style="border-color:color-mix(in srgb,var(--w-accent) 45%,var(--w-line));font-size:12.5px"></div>' +
        '<div style="display:grid;grid-template-columns:2fr 1fr;gap:10px">' +
          '<div><div class="wis-muted" style="margin-bottom:4px;font-weight:700">公网 DDNS 域名或公网 IP</div><div style="display:flex;gap:6px;align-items:center"><input class="wis-inp wis-mono" id="wge-ep" style="flex:1;min-width:0;box-sizing:border-box" value="' + esc(cfg.endpoint || '') + '" placeholder="home.yourdomain.com" /><select class="wis-sel" id="wge-ep-ddns" style="display:none;width:130px;flex:0 0 auto"></select></div></div>' +
          '<div><div class="wis-muted" style="margin-bottom:4px;font-weight:700">外网映射 UDP 端口</div><input class="wis-inp wis-mono" id="wge-port" type="number" style="width:100%;box-sizing:border-box" value="' + esc(extPort) + '" /></div>' +
        '</div>' +
        '<div style="display:grid;grid-template-columns:1fr 1fr;gap:10px">' +
          '<div><div class="wis-muted" style="margin-bottom:4px;font-weight:700">家里内网网段</div><input class="wis-inp wis-mono" id="wge-cidr" style="width:100%;box-sizing:border-box" value="' + esc(cfg.home_cidr || '192.168.0.0/24') + '" /></div>' +
          '<div><div class="wis-muted" style="margin-bottom:4px;font-weight:700">回家流量模式</div>' +
            '<select class="wis-sel" id="wge-mode" style="width:100%">' +
              '<option value="home_only">仅回家访问内网（内网走隧道，其余本地直连）</option>' +
              '<option value="home_proxy">全局回家 + 家里分流（全屋 MosDNS + 节点分流）</option>' +
            '</select>' +
          '</div>' +
        '</div>' +
        '<div class="wis-row" style="justify-content:space-between">' +
          '<span class="wis-muted" style="font-size:11.5px">二维码与密钥 100% 本地生成，零外传第三方接口</span>' +
          '<button type="button" class="wis-btn pri" id="wge-gen">刷新配置与二维码</button>' +
        '</div>' +
        '<div id="wge-out" style="display:none;grid-template-columns:210px minmax(0,1fr);gap:12px;align-items:start">' +
          '<div class="wis-tile" style="text-align:center;padding:12px">' +
            '<div id="wge-qr" style="background:#fff;padding:10px;border-radius:12px;display:inline-flex;align-items:center;justify-content:center;min-width:170px;min-height:170px"></div>' +
            '<div class="wis-muted" style="font-size:11.5px;margin-top:8px">打开 WireGuard 官方 App<br/>点「＋ → 从二维码创建」</div>' +
          '</div>' +
          '<div class="wis-tile">' +
            '<div class="wis-row" style="justify-content:space-between;margin-bottom:6px"><b>客户端配置文件 (.conf)</b><div class="wis-row"><button type="button" class="wis-btn sm" id="wge-dl">下载 .conf</button><button type="button" class="wis-btn sm pri" id="wge-cp">复制配置</button></div></div>' +
            '<pre id="wge-conf" class="wis-mono" style="background:#0b1220;color:#cbd5e1;padding:10px;border-radius:10px;overflow:auto;max-height:220px;font-size:11px;margin:0"></pre>' +
          '</div>' +
        '</div>' +
      '</div>';
    openModal('WireGuard 回家配置 · ' + peer.name + ' (' + peer.address + ')', body, '<button type="button" class="wis-btn" id="wge-close">关闭</button>');
    document.getElementById('wge-close').onclick = closeModal;

    var lastFilename = 'home-wg.conf';
    function refreshTip() {
      var ep = parseInt(document.getElementById('wge-port').value, 10) || extPort;
      document.getElementById('wge-tip').innerHTML = '<b>主路由放行提示：</b>请在主路由放行/转发 <span class="wis-pill acc">UDP :' + ep + '</span> → <span class="wis-mono"><b>' + esc(gwIP) + ':' + (cfg.port || 51820) + '</b></span>（仅需 UDP）。';
    }
    refreshTip();
    document.getElementById('wge-port').oninput = refreshTip;
    attachDDNSPicker('wge-ep', 'wge-ep-ddns');

    async function doExport() {
      var btn = document.getElementById('wge-gen');
      btn.disabled = true; btn.textContent = '生成中…';
      try {
        var r = await api('/wg/peers/' + encodeURIComponent(peer.id) + '/export', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({
            endpoint: (document.getElementById('wge-ep').value || '').trim(),
            ext_port: parseInt(document.getElementById('wge-port').value, 10) || extPort,
            home_cidr: (document.getElementById('wge-cidr').value || '').trim() || '192.168.0.0/24',
            mode: document.getElementById('wge-mode').value
          })
        });
        lastFilename = r.filename || 'home-wg.conf';
        document.getElementById('wge-conf').textContent = r.config || '';
        var qrBox = document.getElementById('wge-qr');
        if (r.qr_svg) {
          qrBox.innerHTML = r.qr_svg;
          var svgEl = qrBox.querySelector('svg');
          if (svgEl) { svgEl.style.width = '168px'; svgEl.style.height = '168px'; svgEl.style.display = 'block'; }
        } else {
          qrBox.innerHTML = '<span style="color:#334155;font-size:12px">本机未安装 qrencode<br/>请直接下载或复制 .conf</span>';
        }
        document.getElementById('wge-out').style.display = 'grid';
      } catch (e) { toast('生成失败: ' + e.message, true); }
      finally { btn.disabled = false; btn.textContent = '刷新配置与二维码'; }
    }
    document.getElementById('wge-gen').onclick = doExport;
    document.getElementById('wge-mode').onchange = doExport;
    document.getElementById('wge-cp').onclick = function () { copyText(document.getElementById('wge-conf').textContent); };
    document.getElementById('wge-dl').onclick = function () {
      var txt = document.getElementById('wge-conf').textContent || '';
      var blob = new Blob([txt], { type: 'text/plain;charset=utf-8' });
      var a = document.createElement('a');
      a.href = URL.createObjectURL(blob);
      a.download = lastFilename;
      a.click();
      setTimeout(function () { URL.revokeObjectURL(a.href); }, 1000);
    };
    doExport();
  }

  /* ==========================================================================
   * 12.5 Inbounds & Home-VPN Page (Mihomo + sing-box Dual-Core Sync)
   * ========================================================================== */
  async function loadInboundsPage() {
    var root = document.getElementById('wis-custom-view');
    if (!root) return;
    var loadToken = beginViewLoad();
    root.innerHTML = '<div class="wis-card">加载入站监听与回家通道…</div>';
    try {
      var d = await api('/inbounds');
      if (!isViewLoadCurrent(loadToken)) return;
      var nativeList = d.native || [];
      var items = d.items || [];
      var linkedRulesMap = d.linked_rules || {};
      var protoLabel = { 'vless-reality': 'VLESS + REALITY', anytls: 'AnyTLS', shadowsocks: 'Shadowsocks', trojan: 'Trojan TLS', vless: 'VLESS TLS', 'vless-ws': 'VLESS + WS', mixed: 'Mixed 代理' };

      root.innerHTML =
        '<div class="wis-card" style="margin-bottom:14px">' +
          '<div class="wis-card-hd">' +
            '<div class="wis-card-t">网关原生入站监听</div>' +
            '<span class="wis-pill ok">Mihomo / sing-box 双内核自动同步</span>' +
          '</div>' +
          '<div style="display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:10px">' +
            nativeList.map(function (n) {
              var ep = n.port ? (n.listen + ':' + n.port) : n.listen;
              return '<div class="wis-tile">' +
                '<div class="wis-row" style="justify-content:space-between"><b>' + esc(n.name) + '</b><span class="wis-pill ok">运行中</span></div>' +
                '<div class="wis-mono" style="font-size:13px;font-weight:700;margin-top:6px">' + esc(ep) + '</div>' +
                '<div class="wis-muted" style="font-size:11.5px;margin-top:3px">' + esc(n.desc || '') + '</div>' +
              '</div>';
            }).join('') +
          '</div>' +
        '</div>' +
        '<div class="wis-card">' +
          '<div class="wis-card-hd">' +
            '<div class="wis-card-t">自定义加密入站（回家通道） <span class="wis-pill">' + items.length + ' 条</span></div>' +
            '<div class="wis-row">' +
              '<button type="button" class="wis-btn sm" id="inb-refresh">刷新</button>' +
              '<button type="button" class="wis-btn sm pri" id="inb-add">＋ 新建回家入站</button>' +
            '</div>' +
          '</div>' +
          '<div class="wis-row" style="margin-bottom:12px;flex-wrap:wrap;gap:6px">' +
            '<span class="wis-muted" style="font-size:12px;font-weight:700">⚡ 一键生成协议模板：</span>' +
            '<button type="button" class="wis-btn sm pri" data-inb-tpl="vless-reality">VLESS + REALITY</button>' +
            '<button type="button" class="wis-btn sm pri" data-inb-tpl="anytls">AnyTLS</button>' +
            '<button type="button" class="wis-btn sm" data-inb-tpl="shadowsocks">Shadowsocks</button>' +
            '<button type="button" class="wis-btn sm" data-inb-tpl="trojan">Trojan TLS</button>' +
            '<button type="button" class="wis-btn sm" data-inb-tpl="vless">VLESS TLS</button>' +
            '<button type="button" class="wis-btn sm" data-inb-tpl="vless-ws">VLESS + WS</button>' +
            '<button type="button" class="wis-btn sm" data-inb-tpl="mixed">Mixed 代理</button>' +
          '</div>' +
          (items.length ? (
            '<div class="wis-tbl-wrap"><table class="wis-tbl"><thead><tr><th>名称</th><th>协议</th><th>监听端口</th><th>凭证 / 证书</th><th>关联规则</th><th>状态</th><th style="text-align:right">操作</th></tr></thead><tbody>' +
            items.map(function (it, idx) {
              var cred = it.protocol === 'vless-reality'
                ? ('REALITY · SNI ' + (it.sni || 'www.apple.com') + ' · sid ' + (it.short_id || '-') + (it.public_key ? (' · pbk ' + it.public_key.slice(0, 10) + '…') : ''))
                : (it.protocol === 'shadowsocks' ? ((it.cipher || 'aes-256-gcm') + ' · ' + (it.secret || '••••'))
                : (it.protocol === 'vless-ws' ? ('WS ' + (it.ws_path || '/ws') + (it.tls ? ' · TLS' : ' · 明文反代') + ' · ' + (it.secret || '••••'))
                : (it.protocol === 'mixed' ? ((it.username ? (it.username + ' : ') : '') + (it.secret || '无密码'))
                : ((it.secret || '••••') + (it.cert_path ? ' · 自签 TLS' : '')))));
              var muxBadges = it.mux_enabled ? ' <span class="wis-pill" style="font-size:10px;padding:1px 6px">Mux</span>' : '';
              var lRules = linkedRulesMap[it.id] || [];
              var linkedHtml = lRules.length
                ? ('<div style="display:flex;flex-wrap:wrap;gap:4px;align-items:center">' + lRules.map(function (lr) {
                    var cls = lr.target === 'DIRECT' ? 'ok' : (lr.target === 'REJECT' ? 'warn' : 'acc');
                    return '<span class="wis-pill ' + cls + '" data-inb-go-rules="1" style="font-size:10.5px;padding:1px 7px;cursor:pointer' + (lr.enabled ? '' : ';opacity:.45') + '" title="' + esc(lr.key + ' → ' + lr.target + (lr.enabled ? '' : '（已停用）')) + '">' + (lr.pinned ? '📌 ' : '') + esc(lr.name) + ' → ' + esc(fmtTarget(lr.target)) + '</span>';
                  }).join('') + '</div>')
                : '<span class="wis-muted" style="font-size:11.5px">默认分流</span>';
              return '<tr>' +
                '<td><b>' + esc(it.name) + '</b><div class="wis-muted wis-mono" style="font-size:11px">' + esc(it.id) + '</div></td>' +
                '<td><span class="wis-pill acc">' + esc(protoLabel[it.protocol] || it.protocol) + '</span>' + muxBadges + '</td>' +
                '<td class="wis-mono">' + esc((it.listen || '0.0.0.0') + ':' + it.port) + '</td>' +
                '<td class="wis-mono wis-muted" style="font-size:11.5px">' + esc(cred) + '</td>' +
                '<td>' + linkedHtml + '</td>' +
                '<td>' + (it.enabled ? '<span class="wis-pill ok">监听中</span>' : '<span class="wis-pill">已停用</span>') + ' <span class="wis-pill" data-inb-live-badge="' + esc(it.id) + '" style="display:none"></span></td>' +
                '<td style="text-align:right"><div class="wis-row" style="justify-content:flex-end;gap:6px;flex-wrap:wrap">' +
                  '<button type="button" class="wis-btn sm pri" data-inb-exp="' + idx + '">扫码 / 导出</button>' +
                  '<button type="button" class="wis-btn sm" data-inb-mk-rule="' + idx + '" title="按此入站快速创建一条 IN-NAME 分流规则">＋ 规则</button>' +
                  (it.enabled ? '<button type="button" class="wis-btn sm" data-inb-ros-sync="' + idx + '" style="display:none" title="自动在主路由写入带规范中文注释的 NAT 与 WAN 放行规则">同步 ROS</button>' : '') +
                  '<button type="button" class="wis-btn sm" data-inb-tog="' + idx + '">' + (it.enabled ? '停用' : '启用') + '</button>' +
                  '<button type="button" class="wis-btn sm" data-inb-edit="' + idx + '">编辑</button>' +
                  '<button type="button" class="wis-btn sm danger" data-inb-del="' + idx + '">删除</button>' +
                '</div></td>' +
              '</tr>';
            }).join('') +
            '</tbody></table></div>'
          ) : (
            '<div class="wis-tile" style="padding:18px;text-align:center">' +
              '<div style="font-weight:700;font-size:14px;margin-bottom:6px">暂未配置回家加密入站</div>' +
              '<div class="wis-muted" style="font-size:12.5px;line-height:1.7">出门在外想直连家里 NAS / PVE / 局域网服务，或通过家里网关安全上网？<br/>1. 点击右上角「＋ 新建回家入站」（推荐 VLESS+REALITY / Shadowsocks / Trojan）<br/>2. 有公网 IPv4/IPv6 时在主路由联动放行；无公网 IPv4 可直接在本面板「外网入口与反代 → ⚡ STUN 穿透」一键打洞<br/>3. 点击「导出回家配置」（支持自动联动面板 STUN 域名与公网端口），一键复制分享 URI / Clash YAML / sing-box JSON 导入手机或电脑</div>' +
            '</div>'
          )) +
        '</div>' +
        '<div class="wis-card" style="margin-top:14px">' +
          '<div class="wis-card-hd">' +
            '<div class="wis-card-t">入站信息 · 实时与近期连入记录 <span class="wis-pill ok" id="inb-act-online">在线 0</span> <span class="wis-pill" id="inb-act-clients">独立来源 0</span></div>' +
            '<div class="wis-row" style="gap:6px;flex-wrap:wrap">' +
              '<button type="button" class="wis-btn sm pri" data-inb-act-tab="all">全部</button>' +
              '<button type="button" class="wis-btn sm" data-inb-act-tab="active">仅在线</button>' +
              '<button type="button" class="wis-btn sm" data-inb-act-tab="history">已断开</button>' +
              '<button type="button" class="wis-btn sm" id="inb-act-refresh">刷新</button>' +
              '<button type="button" class="wis-btn sm danger" id="inb-act-kick-all">断开全部连接</button>' +
            '</div>' +
          '</div>' +
          '<div id="inb-act-body"><div class="wis-muted" style="padding:10px 0;font-size:12.5px">正在拉取入站连接信息…</div></div>' +
        '</div>' +
        (function () {
          var gwIP = (window.location.hostname && /^\d+\.\d+\.\d+\.\d+$/.test(window.location.hostname)) ? window.location.hostname : '192.168.1.2';
          var activeList = items.filter(function (x) { return x.enabled; });
          var portSummary = activeList.length
            ? activeList.map(function (x) { return '<span class="wis-pill acc">' + esc(x.name) + ' · TCP/UDP :' + x.port + ' → ' + esc(gwIP) + ':' + x.port + '</span>'; }).join(' ')
            : '<span class="wis-pill">尚未启用自定义入站（示例端口：TCP/UDP 10443 → ' + esc(gwIP) + ':10443）</span>';
          var rosLines = (activeList.length ? activeList : [{ name: '回家通道', port: 10443 }]).map(function (x) {
            return '/ip firewall nat add chain=dstnat in-interface-list=WAN protocol=tcp dst-port=' + x.port + ' action=dst-nat to-addresses=' + gwIP + ' to-ports=' + x.port + ' comment="m@m回家-' + x.name + '-TCP"\n' +
                   '/ip firewall nat add chain=dstnat in-interface-list=WAN protocol=udp dst-port=' + x.port + ' action=dst-nat to-addresses=' + gwIP + ' to-ports=' + x.port + ' comment="m@m回家-' + x.name + '-UDP"';
          }).join('\n');
          return '<div class="wis-card" style="margin-top:14px">' +
            '<div class="wis-card-hd">' +
              '<div class="wis-card-t">主路由端口放行与外网回家指引</div>' +
              '<span class="wis-pill warn">必须同时放行 TCP + UDP</span>' +
            '</div>' +
            '<div class="wis-row" style="margin-bottom:10px;flex-wrap:wrap;gap:6px"><span class="wis-muted" style="font-size:12.5px;font-weight:700">当前需映射端口：</span>' + portSummary + '</div>' +
            '<div style="display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:10px;margin-bottom:12px">' +
              '<div class="wis-tile"><div style="font-weight:700;font-size:13px">1. 有公网 IPv4（端口转发）</div><div class="wis-muted" style="font-size:12px;margin-top:4px;line-height:1.6">在主路由（RouterOS / OpenWrt / 爱快）添加端口转发：将公网 <b>TCP + UDP</b> 对应端口指向本机 <span class="wis-mono">' + esc(gwIP) + '</span>，外网端口可与内网一致或自定义高位端口。</div></div>' +
              '<div class="wis-tile"><div style="font-weight:700;font-size:13px">2. 无公网 IPv4（内置 STUN 打洞）</div><div class="wis-muted" style="font-size:12px;margin-top:4px;line-height:1.6">在「外网入口与反代 → ⚡ STUN 穿透」添加规则指向 <span class="wis-mono">127.0.0.1:入站端口</span>（可开启「自动放行」与「同步 A 记录」），再点「导出回家配置」即可自动联动 STUN 域名与公网端口。</div></div>' +
              '<div class="wis-tile"><div style="font-weight:700;font-size:13px">3. 公网 IPv6 直连（免 NAT）</div><div class="wis-muted" style="font-size:12px;margin-top:4px;line-height:1.6">新建入站时将监听地址选为 <span class="wis-mono">::</span>（双栈），在主路由 IPv6 防火墙放行对应目标端口（TCP + UDP）入站即可直连。</div></div>' +
            '</div>' +
            '<div class="wis-tile">' +
              '<div class="wis-row" style="justify-content:space-between;margin-bottom:6px"><b style="font-size:12.5px">RouterOS v7 一键端口映射参考命令（自动带出当前入站端口）</b><button type="button" class="wis-btn sm" id="inb-cp-ros">复制命令</button></div>' +
              '<pre id="inb-ros-cmd" class="wis-mono" style="background:#0b1220;color:#cbd5e1;padding:10px;border-radius:10px;overflow:auto;font-size:11.5px;margin:0">' + esc(rosLines) + '</pre>' +
            '</div>' +
          '</div>';
        })();

      function buildInboundTemplate(proto) {
        var usedPorts = {};
        items.forEach(function (x) { if (x.port) usedPorts[Number(x.port)] = true; });
        var baseMap = { 'vless-reality': 55556, anytls: 10448, shadowsocks: 10443, trojan: 10444, vless: 10445, 'vless-ws': 10446, mixed: 10447 };
        var port = baseMap[proto] || 10443;
        while (usedPorts[port] && port < 65000) port++;

        function randHex(len) {
          var hexChars = '0123456789abcdef';
          var out = '';
          if (window.crypto && window.crypto.getRandomValues) {
            var arr = new Uint8Array(len);
            window.crypto.getRandomValues(arr);
            for (var i = 0; i < len; i++) out += hexChars[arr[i] % 16];
            return out;
          }
          for (var j = 0; j < len; j++) out += hexChars[Math.floor(Math.random() * 16)];
          return out;
        }

        function randStr(len) {
          var chars = 'ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789';
          var out = '';
          if (window.crypto && window.crypto.getRandomValues) {
            var arr = new Uint8Array(len);
            window.crypto.getRandomValues(arr);
            for (var i = 0; i < len; i++) out += chars[arr[i] % chars.length];
            return out;
          }
          for (var j = 0; j < len; j++) out += chars[Math.floor(Math.random() * chars.length)];
          return out;
        }
        function randUUID() {
          if (window.crypto && typeof window.crypto.randomUUID === 'function') return window.crypto.randomUUID();
          return 'xxxxxxxx-xxxx-4xxx-yxxx-xxxxxxxxxxxx'.replace(/[xy]/g, function (c) {
            var r = Math.random() * 16 | 0;
            return (c === 'x' ? r : (r & 0x3 | 0x8)).toString(16);
          });
        }
        if (proto === 'vless-reality') {
          return { name: '回家-REALITY-' + port, protocol: 'vless-reality', listen: '::', port: port, cipher: 'aes-256-gcm', username: '', secret: randUUID(), sni: 'www.apple.com', ws_path: '/ws', tls: true, short_id: randHex(8), flow: 'xtls-rprx-vision', enabled: true };
        }
        if (proto === 'anytls') {
          return { name: '回家-AnyTLS-' + port, protocol: 'anytls', listen: '::', port: port, cipher: 'aes-256-gcm', username: '', secret: randStr(24), sni: '', ws_path: '/ws', tls: true, enabled: true };
        }
        if (proto === 'shadowsocks') {
          return { name: '回家-SS-' + port, protocol: 'shadowsocks', listen: '::', port: port, cipher: 'aes-256-gcm', username: '', secret: randStr(24), sni: '', ws_path: '/ws', tls: false, enabled: true };
        }
        if (proto === 'trojan') {
          return { name: '回家-Trojan-' + port, protocol: 'trojan', listen: '::', port: port, cipher: 'aes-256-gcm', username: '', secret: randStr(24), sni: '', ws_path: '/ws', tls: true, enabled: true };
        }
        if (proto === 'vless') {
          return { name: '回家-VLESS-' + port, protocol: 'vless', listen: '::', port: port, cipher: 'aes-256-gcm', username: '', secret: randUUID(), sni: '', ws_path: '/ws', tls: true, enabled: true };
        }
        if (proto === 'vless-ws') {
          return { name: '回家-VLESS-WS-' + port, protocol: 'vless-ws', listen: '::', port: port, cipher: 'aes-256-gcm', username: '', secret: randUUID(), sni: '', ws_path: '/ws-' + randStr(6).toLowerCase(), tls: false, enabled: true };
        }
        return { name: '回家-Mixed-' + port, protocol: 'mixed', listen: '0.0.0.0', port: port, cipher: 'aes-256-gcm', username: 'home', secret: randStr(18), sni: '', ws_path: '/ws', tls: false, enabled: true };
      }

      var bCpRos = document.getElementById('inb-cp-ros');
      if (bCpRos) bCpRos.onclick = function () { copyText(document.getElementById('inb-ros-cmd').textContent); };
      document.getElementById('inb-refresh').onclick = loadInboundsPage;

      var actFilter = 'all';
      function fmtRelTime(ts) {
        if (!ts) return '-';
        var diff = Math.max(0, Math.floor(Date.now() / 1000) - ts);
        if (diff < 5) return '刚刚';
        if (diff < 60) return diff + '秒前';
        if (diff < 3600) return Math.floor(diff / 60) + '分钟前';
        var d = new Date(ts * 1000);
        return String(d.getHours()).padStart(2, '0') + ':' + String(d.getMinutes()).padStart(2, '0') + ':' + String(d.getSeconds()).padStart(2, '0');
      }
      async function refreshInboundActivity() {
        var bodyEl = document.getElementById('inb-act-body');
        if (!bodyEl || curSection !== 'inbounds' || !isViewLoadCurrent(loadToken)) return;
        try {
          var act = await api('/inbounds/activity');
          if (!isViewLoadCurrent(loadToken)) return;
          var onlineEl = document.getElementById('inb-act-online');
          var cliEl = document.getElementById('inb-act-clients');
          if (onlineEl) onlineEl.textContent = '在线 ' + (act.active_count || 0);
          if (cliEl) cliEl.textContent = '独立来源 ' + (act.unique_clients || 0);
          var byInb = act.by_inbound || {};
          root.querySelectorAll('[data-inb-live-badge]').forEach(function (el) {
            var st = byInb[el.dataset.inbLiveBadge];
            if (st && (st.active_count > 0 || st.recent_count > 0)) {
              el.style.display = '';
              el.className = 'wis-pill ' + (st.active_count > 0 ? 'acc' : '');
              el.textContent = st.active_count > 0 ? ('在线 ' + st.active_count + ' 条') : ('近期 ' + st.recent_count + ' 条');
            } else {
              el.style.display = 'none';
            }
          });
          var channels = act.channels || [];
          if (actFilter === 'active') channels = channels.filter(function (x) { return x.active; });
          else if (actFilter === 'history') channels = channels.filter(function (x) { return !x.active && x.recent_count > 0; });
          if (!channels.length) {
            bodyEl.innerHTML = '<div class="wis-tile" style="padding:14px;text-align:center"><div class="wis-muted" style="font-size:12.5px">' +
              (actFilter === 'active' ? '当前暂无在线回家通道' : '暂未创建回家入站通道（在上方新增 VLESS / SS / Trojan 入站后会自动按通道展示）') +
              '</div></div>';
            return;
          }
          bodyEl.innerHTML = '<div class="wis-tbl-wrap"><table class="wis-tbl"><thead><tr>' +
            '<th>状态</th><th>回家通道</th><th>来源 IP 与运营商</th><th>出站去向</th><th>连接 / 流量 (↑/↓)</th><th>最近活跃</th><th style="text-align:right">操作</th>' +
            '</tr></thead><tbody>' +
            channels.map(function (c) {
              var stBadge = c.active
                ? '<span class="wis-pill ok">● 在线 (' + (c.active_count || 0) + ')</span>'
                : (c.recent_count > 0 ? '<span class="wis-pill">○ 已断开</span>' : '<span class="wis-pill">○ 空闲</span>');
              var inbTag = (c.inbound_name || '-') + (c.port ? (' :' + c.port) : '');
              var protoSub = String(c.protocol || '').toUpperCase() + (c.enabled === false ? ' · 已停用' : '');
              var srcHtml = '<span class="wis-muted">暂无连入</span>';
              if (c.last_source_ip) {
                var ispPill = c.last_source_isp
                  ? (' <span class="wis-pill acc" style="margin-left:4px">' + esc(c.last_source_isp) + '</span>')
                  : '';
                srcHtml = '<span class="wis-mono" style="font-size:12px">' + esc(c.last_source_ip) + '</span>' + ispPill;
              }
              var outHtml = '<span class="wis-muted">-</span>';
              if (c.outbound_mode && c.outbound_mode !== '-') {
                var hintSub = c.outbound_hint ? ('<div class="wis-muted" style="font-size:10.5px;margin-top:2px">' + esc(c.outbound_hint) + '</div>') : '';
                outHtml = '<span class="wis-pill ' + (c.outbound_mode.indexOf('代理') >= 0 ? 'acc' : 'ok') + '">' + esc(c.outbound_mode) + '</span>' + hintSub;
              }
              var trafHtml = (c.upload || c.download)
                ? ('<span class="wis-mono" style="font-size:11.5px">' + fmtBytes(c.upload || 0) + ' / ' + fmtBytes(c.download || 0) + '</span>')
                : '<span class="wis-muted">-</span>';
              return '<tr>' +
                '<td>' + stBadge + '</td>' +
                '<td><b>' + esc(inbTag) + '</b><div class="wis-muted wis-mono" style="font-size:11px">' + esc(protoSub) + '</div></td>' +
                '<td>' + srcHtml + '</td>' +
                '<td>' + outHtml + '</td>' +
                '<td>' + trafHtml + '</td>' +
                '<td class="wis-muted" style="font-size:11.5px">' + esc(fmtRelTime(c.last_seen)) + '</td>' +
                '<td style="text-align:right">' + (c.active ? ('<button type="button" class="wis-btn sm danger" data-inb-kick-ch="' + esc(c.inbound_id) + '">断开</button>') : '<span class="wis-muted" style="font-size:11px">-</span>') + '</td>' +
              '</tr>';
            }).join('') +
            '</tbody></table></div>';
          bodyEl.querySelectorAll('[data-inb-kick-ch]').forEach(function (btn) {
            btn.onclick = async function () {
              btn.disabled = true;
              try {
                await api('/inbounds/activity?inbound_id=' + encodeURIComponent(btn.dataset.inbKickCh), { method: 'DELETE' });
                toast('已断开该回家通道的活跃连接');
                refreshInboundActivity();
              } catch (e) { toast('断开失败: ' + e.message, true); btn.disabled = false; }
            };
          });
        } catch (e) {
          bodyEl.innerHTML = '<div class="wis-muted" style="font-size:12px">获取入站信息失败：' + esc(e.message) + '</div>';
        }
      }
      root.querySelectorAll('[data-inb-act-tab]').forEach(function (b) {
        b.onclick = function () {
          actFilter = b.dataset.inbActTab;
          root.querySelectorAll('[data-inb-act-tab]').forEach(function (x) { x.classList.toggle('pri', x === b); });
          refreshInboundActivity();
        };
      });
      var bActRef = document.getElementById('inb-act-refresh');
      if (bActRef) bActRef.onclick = refreshInboundActivity;
      var bActKickAll = document.getElementById('inb-act-kick-all');
      if (bActKickAll) bActKickAll.onclick = async function () {
        if (!confirm('确认断开当前所有在线的回家/代理入站连接？（不影响家里正常 TUN 透明代理上网）')) return;
        bActKickAll.disabled = true;
        try {
          var res = await api('/inbounds/activity', { method: 'DELETE' });
          toast('已断开 ' + (res.closed || 0) + ' 条入站连接');
          refreshInboundActivity();
        } catch (e) {
          toast('断开失败: ' + e.message, true);
        } finally {
          bActKickAll.disabled = false;
        }
      };
      refreshInboundActivity();
      if (window._ldmInbActTimer) clearInterval(window._ldmInbActTimer);
      window._ldmInbActTimer = setInterval(function () {
        if (!isViewLoadCurrent(loadToken) || curSection !== 'inbounds' || !document.getElementById('inb-act-body')) {
          clearInterval(window._ldmInbActTimer);
          window._ldmInbActTimer = null;
          return;
        }
        refreshInboundActivity();
      }, 5000);
      document.getElementById('inb-add').onclick = function () { openInboundEditModal(null, buildInboundTemplate, false); };
      root.querySelectorAll('[data-inb-tpl]').forEach(function (b) {
        b.onclick = function () {
          var tpl = buildInboundTemplate(b.dataset.inbTpl);
          openInboundEditModal(tpl, buildInboundTemplate, true);
        };
      });
      root.querySelectorAll('[data-inb-exp]').forEach(function (b) {
        b.onclick = function () { openInboundExportModal(items[Number(b.dataset.inbExp)]); };
      });
      root.querySelectorAll('[data-inb-go-rules]').forEach(function (el) {
        el.onclick = function () { navigate('outbound', 'rules'); };
      });
      root.querySelectorAll('[data-inb-mk-rule]').forEach(function (b) {
        b.onclick = function () {
          var it = items[Number(b.dataset.inbMkRule)];
          if (!it) return;
          pendingInboundRuleDraft = { inboundId: it.id, inboundName: it.name, name: '入站 · ' + it.name };
          navigate('outbound', 'rules');
        };
      });
      (async function () {
        try {
          var rh = await api('/ros/health');
          if (rh && rh.available) {
            root.querySelectorAll('[data-inb-ros-sync]').forEach(function (b) { b.style.display = ''; });
          }
        } catch (e) {}
      })();
      root.querySelectorAll('[data-inb-ros-sync]').forEach(function (b) {
        b.onclick = async function () {
          var it = items[Number(b.dataset.inbRosSync)];
          b.disabled = true;
          try {
            var r = await api('/ros/nat/sync', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ action: 'sync', name: it.name, protocol: 'both', ext_port: Number(it.port), int_port: Number(it.port) }) });
            toast((r.changes || ['已同步到 ROS']).join('；'), 'ok');
          } catch (e) { toast('同步 ROS 失败：' + e.message, true); }
          finally { b.disabled = false; }
        };
      });
      root.querySelectorAll('[data-inb-edit]').forEach(function (b) {
        b.onclick = function () { openInboundEditModal(items[Number(b.dataset.inbEdit)], null, false); };
      });
      root.querySelectorAll('[data-inb-tog]').forEach(function (b) {
        b.onclick = async function () {
          var it = items[Number(b.dataset.inbTog)];
          b.disabled = true;
          try {
            await api('/inbounds/' + encodeURIComponent(it.id), {
              method: 'PUT',
              headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify(Object.assign({}, it, { enabled: !it.enabled }))
            });
            toast(it.enabled ? '已停用并重载内核' : '已启用并监听端口 :' + it.port);
            loadInboundsPage();
          } catch (e) { toast('操作失败: ' + e.message, true); b.disabled = false; }
        };
      });
      root.querySelectorAll('[data-inb-del]').forEach(function (b) {
        b.onclick = async function () {
          var it = items[Number(b.dataset.inbDel)];
          if (!confirm('确认删除回家入站「' + it.name + '」(:' + it.port + ') 并释放端口？')) return;
          b.disabled = true;
          try {
            var delRes = await api('/inbounds/' + encodeURIComponent(it.id), { method: 'DELETE' });
            toast('已删除入站并重载内核' + (delRes && delRes.disabled_rules > 0 ? ('（已同步停用 ' + delRes.disabled_rules + ' 条关联规则）') : ''));
            loadInboundsPage();
          } catch (e) { toast('删除失败: ' + e.message, true); b.disabled = false; }
        };
      });
    } catch (e) {
      if (!isViewLoadCurrent(loadToken)) return;
      root.innerHTML = '<div class="wis-card">加载入站配置失败：' + esc(e.message) + '</div>';
    }
  }

  function openInboundEditModal(item, tplBuilder, isTemplate) {
    var isEdit = !!item && !isTemplate;
    var cur = item || { name: '回家通道', protocol: 'shadowsocks', listen: '0.0.0.0', port: 10443, cipher: 'aes-256-gcm', username: '', secret: '', sni: '', ws_path: '/ws', tls: false, mux_enabled: false, enabled: true };
    var body =
      '<div style="display:flex;flex-direction:column;gap:12px">' +
        '<div style="display:grid;grid-template-columns:1fr 1fr;gap:10px">' +
          '<div><div class="wis-muted" style="margin-bottom:4px;font-weight:700">通道名称</div><input class="wis-inp" id="ie-name" style="width:100%;box-sizing:border-box" value="' + esc(cur.name) + '" placeholder="如：家里网关回家" /></div>' +
          '<div><div class="wis-muted" style="margin-bottom:4px;font-weight:700">入站协议</div>' +
            '<select class="wis-sel" id="ie-proto" style="width:100%" ' + (isEdit ? 'disabled' : '') + '>' +
              '<option value="vless-reality" ' + (cur.protocol === 'vless-reality' ? 'selected' : '') + '>VLESS + REALITY（推荐 · 伪装 SNI 抗封锁 · 免证书）</option>' +
              '<option value="anytls" ' + (cur.protocol === 'anytls' ? 'selected' : '') + '>AnyTLS（轻量抗指纹 TLS · 自动自签证书）</option>' +
              '<option value="shadowsocks" ' + (cur.protocol === 'shadowsocks' ? 'selected' : '') + '>Shadowsocks（轻量高速）</option>' +
              '<option value="vless-ws" ' + (cur.protocol === 'vless-ws' ? 'selected' : '') + '>VLESS + WS（WebSocket · 适配 Lucky / Nginx / CDN 反代）</option>' +
              '<option value="trojan" ' + (cur.protocol === 'trojan' ? 'selected' : '') + '>Trojan（TLS 伪装 · 自动自签证书）</option>' +
              '<option value="vless" ' + (cur.protocol === 'vless' ? 'selected' : '') + '>VLESS（TLS · 自动自签证书）</option>' +
              '<option value="mixed" ' + (cur.protocol === 'mixed' ? 'selected' : '') + '>Mixed（HTTP + SOCKS5 账密）</option>' +
            '</select>' +
          '</div>' +
        '</div>' +
        '<div style="display:grid;grid-template-columns:1fr 1fr;gap:10px">' +
          '<div><div class="wis-muted" style="margin-bottom:4px;font-weight:700">监听地址</div>' +
            '<select class="wis-sel" id="ie-listen" style="width:100%">' +
              '<option value="0.0.0.0" ' + ((cur.listen || '0.0.0.0') === '0.0.0.0' ? 'selected' : '') + '>0.0.0.0（IPv4 全网卡）</option>' +
              '<option value="::" ' + (cur.listen === '::' ? 'selected' : '') + '>::（IPv4 + IPv6 双栈）</option>' +
              '<option value="127.0.0.1" ' + (cur.listen === '127.0.0.1' ? 'selected' : '') + '>127.0.0.1（仅本机反代）</option>' +
            '</select>' +
          '</div>' +
          '<div><div class="wis-muted" style="margin-bottom:4px;font-weight:700">监听端口（避开 53/80/7874/7890/9090/9099）</div><input class="wis-inp" id="ie-port" type="number" min="1" max="65535" style="width:100%;box-sizing:border-box" value="' + esc(cur.port) + '" /></div>' +
        '</div>' +
        '<div id="ie-ss-box"><div class="wis-muted" style="margin-bottom:4px;font-weight:700">Shadowsocks 加密算法</div>' +
          '<select class="wis-sel" id="ie-cipher" style="width:100%">' +
            '<option value="aes-256-gcm" ' + (cur.cipher === 'aes-256-gcm' ? 'selected' : '') + '>aes-256-gcm（兼容性最好）</option>' +
            '<option value="chacha20-ietf-poly1305" ' + (cur.cipher === 'chacha20-ietf-poly1305' ? 'selected' : '') + '>chacha20-ietf-poly1305（移动端省电）</option>' +
            '<option value="2022-blake3-aes-128-gcm" ' + (cur.cipher === '2022-blake3-aes-128-gcm' ? 'selected' : '') + '>2022-blake3-aes-128-gcm（SS-2022）</option>' +
            '<option value="2022-blake3-aes-256-gcm" ' + (cur.cipher === '2022-blake3-aes-256-gcm' ? 'selected' : '') + '>2022-blake3-aes-256-gcm（SS-2022）</option>' +
          '</select>' +
        '</div>' +
        '<div id="ie-mixed-box"><div class="wis-muted" style="margin-bottom:4px;font-weight:700">用户名（Mixed 可选）</div><input class="wis-inp" id="ie-user" style="width:100%;box-sizing:border-box" value="' + esc(cur.username || '') + '" placeholder="留空表示免认证（仅建议内网）" /></div>' +
        '<div id="ie-ws-box" style="display:flex;flex-direction:column;gap:10px">' +
          '<div><div class="wis-muted" style="margin-bottom:4px;font-weight:700">WebSocket 路径 (Path)</div><input class="wis-inp wis-mono" id="ie-wspath" style="width:100%;box-sizing:border-box" value="' + esc(cur.ws_path || '/ws') + '" placeholder="/ws" /></div>' +
          '<label class="wis-tile" style="display:flex;align-items:center;justify-content:space-between;gap:12px;cursor:pointer;margin:0"><span style="font-size:12.5px"><b>启用本地自签 TLS</b><div class="wis-muted" style="font-size:11px">挂 Lucky / Nginx / Cloudflare 443 反代时建议关闭；直接映射端口时可开启</div></span><input type="checkbox" id="ie-wstls" ' + (cur.tls ? 'checked' : '') + ' /></label>' +
        '</div>' +
        '<div id="ie-tls-box"><div class="wis-muted" style="margin-bottom:4px;font-weight:700" id="ie-sni-lbl">TLS / WS 伪装域名 (Host / SNI，可选)</div><input class="wis-inp" id="ie-sni" style="width:100%;box-sizing:border-box" value="' + esc(cur.sni || '') + '" placeholder="如：home.example.com（留空默认使用公网域名）" /></div>' +
        '<div id="ie-reality-box" style="display:flex;flex-direction:column;gap:8px">' +
          '<div class="wis-row" style="flex-wrap:wrap;gap:6px"><span class="wis-muted" style="font-size:11.5px">常用伪装 SNI：</span>' +
            '<button type="button" class="wis-btn sm" data-rsni="www.apple.com">www.apple.com</button>' +
            '<button type="button" class="wis-btn sm" data-rsni="swdist.apple.com">swdist.apple.com</button>' +
            '<button type="button" class="wis-btn sm" data-rsni="www.microsoft.com">www.microsoft.com</button>' +
            '<button type="button" class="wis-btn sm" data-rsni="www.icloud.com">www.icloud.com</button>' +
          '</div>' +
          '<div style="display:grid;grid-template-columns:1fr 1fr;gap:10px">' +
            '<div><div class="wis-muted" style="margin-bottom:4px;font-weight:700">ShortID（8 位十六进制，留空自动生成）</div><input class="wis-inp wis-mono" id="ie-sid" style="width:100%;box-sizing:border-box" value="' + esc(cur.short_id || '') + '" placeholder="如：a1b2c3d4" /></div>' +
            '<div><div class="wis-muted" style="margin-bottom:4px;font-weight:700">REALITY PublicKey（服务端自动生成）</div><input class="wis-inp wis-mono" id="ie-pbk" readonly style="width:100%;box-sizing:border-box;opacity:.85" value="' + esc(cur.public_key || '') + '" placeholder="创建后自动生成标准 X25519 公私钥对" /></div>' +
          '</div>' +
        '</div>' +
        '<div id="ie-mux-box" class="wis-tile" style="display:flex;flex-direction:column;gap:6px;margin:0">' +
          '<label style="display:flex;align-items:center;gap:8px;cursor:pointer;font-size:12.5px"><input type="checkbox" id="ie-mux" ' + (cur.mux_enabled ? 'checked' : '') + ' /><b>启用多路复用 (Mux / smux)</b></label>' +
          '<div id="ie-mux-hint" class="wis-muted" style="font-size:11px">多条连接复用单一 TCP 隧道，降低移动端回连握手延迟（导出配置自动附带客户端 Mux 参数）</div>' +
        '</div>' +
        '<div><div class="wis-muted" style="margin-bottom:4px;font-weight:700" id="ie-sec-lbl">密码 / UUID</div><input class="wis-inp wis-mono" id="ie-secret" style="width:100%;box-sizing:border-box" value="' + esc(isTemplate ? (cur.secret || '') : '') + '" placeholder="' + (isEdit ? '留空表示保持原密钥不变' : '留空将自动生成高强度随机密码 / UUID') + '" /></div>' +
        '<label class="wis-tile" style="display:flex;align-items:center;justify-content:space-between;gap:12px;cursor:pointer;margin:0"><span style="font-size:13px;font-weight:600">保存后立即启用并热重载当前代理内核</span><input type="checkbox" id="ie-en" ' + (cur.enabled ? 'checked' : '') + ' /></label>' +
      '</div>';
    openModal(isEdit ? ('编辑回家入站 · ' + cur.name) : (isTemplate ? ('自动生成模板 · ' + cur.name) : '新建回家加密入站'), body,
      (!isEdit && tplBuilder ? '<button type="button" class="wis-btn" id="ie-gen-tpl">⚡ 自动填充当前协议模板</button>' : '') +
      '<button type="button" class="wis-btn" id="ie-cancel">取消</button>' +
      '<button type="button" class="wis-btn pri" id="ie-save">' + (isEdit ? '保存并重载' : '创建并启用') + '</button>');

    function syncFields() {
      var p = document.getElementById('ie-proto').value;
      var supportsMux = (p === 'shadowsocks' || p === 'trojan' || p === 'vless' || p === 'vless-ws' || p === 'vless-reality');
      document.getElementById('ie-ss-box').style.display = p === 'shadowsocks' ? '' : 'none';
      document.getElementById('ie-mixed-box').style.display = p === 'mixed' ? '' : 'none';
      document.getElementById('ie-ws-box').style.display = p === 'vless-ws' ? 'flex' : 'none';
      document.getElementById('ie-tls-box').style.display = (p === 'trojan' || p === 'vless' || p === 'vless-ws' || p === 'vless-reality' || p === 'anytls') ? '' : 'none';
      document.getElementById('ie-reality-box').style.display = p === 'vless-reality' ? 'flex' : 'none';
      document.getElementById('ie-mux-box').style.display = supportsMux ? 'flex' : 'none';
      document.getElementById('ie-sni-lbl').textContent = p === 'vless-reality' ? 'REALITY 伪装目标域名 (SNI，免证书借用真实站点)' : 'TLS / WS 伪装域名 (Host / SNI，可选)';
      document.getElementById('ie-sec-lbl').textContent = (p === 'vless' || p === 'vless-ws' || p === 'vless-reality') ? 'UUID（留空自动生成标准 v4 UUID）' : '连接密码（留空自动生成高强度随机密钥）';
      var muxOn = supportsMux && document.getElementById('ie-mux').checked;
      var muxHint = document.getElementById('ie-mux-hint');
      if (muxHint) {
        muxHint.textContent = (p === 'vless-reality' && muxOn)
          ? '注意：VLESS-REALITY 开启 Mux 时将自动关闭 xtls-rprx-vision 流控（两者互斥）'
          : '多条连接复用单一 TCP 隧道，降低移动端回连握手延迟（导出配置自动附带客户端 Mux 参数）';
      }
    }
    syncFields();
    document.getElementById('ie-proto').onchange = syncFields;
    document.getElementById('ie-mux').onchange = syncFields;
    document.querySelectorAll('[data-rsni]').forEach(function (b) {
      b.onclick = function () { document.getElementById('ie-sni').value = b.dataset.rsni; };
    });
    var genBtn = document.getElementById('ie-gen-tpl');
    if (genBtn && tplBuilder) {
      genBtn.onclick = function () {
        var t = tplBuilder(document.getElementById('ie-proto').value);
        document.getElementById('ie-name').value = t.name;
        document.getElementById('ie-listen').value = t.listen;
        document.getElementById('ie-port').value = t.port;
        document.getElementById('ie-cipher').value = t.cipher;
        document.getElementById('ie-user').value = t.username || '';
        document.getElementById('ie-wspath').value = t.ws_path || '/ws';
        document.getElementById('ie-wstls').checked = !!t.tls;
        document.getElementById('ie-sni').value = t.sni || '';
        document.getElementById('ie-sid').value = t.short_id || '';
        document.getElementById('ie-secret').value = t.secret || '';
        document.getElementById('ie-mux').checked = false;
        document.getElementById('ie-en').checked = true;
        syncFields();
        toast('已按当前协议自动生成模板（端口 :' + t.port + '）');
      };
    }
    document.getElementById('ie-cancel').onclick = closeModal;
    document.getElementById('ie-save').onclick = async function () {
      var btn = this;
      var proto = document.getElementById('ie-proto').value;
      var supportsMux = (proto === 'shadowsocks' || proto === 'trojan' || proto === 'vless' || proto === 'vless-ws' || proto === 'vless-reality');
      var muxEnabled = supportsMux && document.getElementById('ie-mux').checked;
      var payload = {
        name: (document.getElementById('ie-name').value || '').trim() || '回家通道',
        protocol: proto,
        listen: document.getElementById('ie-listen').value,
        port: parseInt(document.getElementById('ie-port').value, 10) || 0,
        cipher: document.getElementById('ie-cipher').value,
        username: (document.getElementById('ie-user').value || '').trim(),
        sni: (document.getElementById('ie-sni').value || '').trim(),
        short_id: (document.getElementById('ie-sid').value || '').trim(),
        flow: (proto === 'vless-reality' && !muxEnabled) ? 'xtls-rprx-vision' : '',
        ws_path: (document.getElementById('ie-wspath').value || '').trim() || '/ws',
        tls: document.getElementById('ie-wstls').checked,
        secret: (document.getElementById('ie-secret').value || '').trim(),
        mux_enabled: muxEnabled,
        enabled: document.getElementById('ie-en').checked
      };
      if (payload.port < 1 || payload.port > 65535) { toast('请输入有效端口 (1-65535)', true); return; }
      btn.disabled = true; btn.textContent = '应用并重载中…';
      try {
        if (isEdit) {
          await api('/inbounds/' + encodeURIComponent(cur.id), {
            method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(payload)
          });
          toast('入站配置已保存并热重载');
        } else {
          await api('/inbounds', {
            method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(payload)
          });
          toast('回家入站已创建并开始监听 :' + payload.port);
        }
        closeModal();
        loadInboundsPage();
      } catch (e) {
        toast('保存失败: ' + e.message, true);
        btn.disabled = false; btn.textContent = isEdit ? '保存并重载' : '创建并启用';
      }
    };
  }

  function openInboundExportModal(item) {
    var gwIP = (window.location.hostname && /^\d+\.\d+\.\d+\.\d+$/.test(window.location.hostname)) ? window.location.hostname : '192.168.1.2';
    var memHost = '';
    var memCidr = '192.168.0.0/24';
    try {
      memHost = localStorage.getItem('ldm.home.host') || '';
      memCidr = localStorage.getItem('ldm.home.cidr') || '192.168.0.0/24';
    } catch (e) {}
    var body =
      '<div style="display:flex;flex-direction:column;gap:12px">' +
        '<div class="wis-tile" id="ex-nat-tip" style="border-color:color-mix(in srgb,var(--w-accent) 45%,var(--w-line));font-size:12.5px;line-height:1.6"></div>' +
        '<div class="wis-tile" id="ex-stun-tile" style="display:flex;flex-direction:column;gap:8px">' +
          '<div style="display:flex;gap:8px;align-items:center;flex-wrap:wrap">' +
            '<b style="font-size:12.5px">⚡ 面板 STUN 联动</b>' +
            '<select class="wis-sel" id="ex-stun" style="flex:1;min-width:220px"><option value="">手动填写（不使用 STUN 联动）</option></select>' +
            '<button type="button" class="wis-btn sm" id="ex-stun-refresh">🔄 刷新 STUN 地址</button>' +
          '</div>' +
          '<div class="wis-muted" id="ex-stun-meta" style="font-size:11.5px;line-height:1.55">可选择面板 STUN 规则，自动使用该规则的对外域名和当前公网端口；映射变化后点「刷新 STUN 地址」重新生成。</div>' +
        '</div>' +
        '<div style="display:grid;grid-template-columns:2fr 1fr;gap:10px">' +
          '<div><div class="wis-muted" style="margin-bottom:4px;font-weight:700">公网 DDNS 域名或公网 IP</div><div style="display:flex;gap:6px;align-items:center"><input class="wis-inp wis-mono" id="ex-host" style="flex:1;min-width:0;box-sizing:border-box" value="' + esc(memHost) + '" placeholder="例如：home.example.com 或公网 IP" /><select class="wis-sel" id="ex-host-ddns" style="display:none;width:130px;flex:0 0 auto"></select></div></div>' +
          '<div><div class="wis-muted" style="margin-bottom:4px;font-weight:700">外网映射端口</div><input class="wis-inp wis-mono" id="ex-port" type="number" style="width:100%;box-sizing:border-box" value="' + esc(item.port) + '" /></div>' +
        '</div>' +
        '<div style="display:grid;grid-template-columns:1fr 1fr;gap:10px">' +
          '<div><div class="wis-muted" style="margin-bottom:4px;font-weight:700">家里内网网段 (CIDR)</div><input class="wis-inp wis-mono" id="ex-cidr" style="width:100%;box-sizing:border-box" value="' + esc(memCidr) + '" placeholder="192.168.0.0/24" /></div>' +
          '<div><div class="wis-muted" style="margin-bottom:4px;font-weight:700">回家路由模式</div>' +
            '<select class="wis-sel" id="ex-mode" style="width:100%">' +
              '<option value="home_only">仅回家访问内网（内网走通道，其余直连）</option>' +
              '<option value="home_proxy">回家 + 中转分流（内网与外网全走家里网关）</option>' +
            '</select>' +
          '</div>' +
        '</div>' +
        '<div class="wis-row" style="justify-content:space-between">' +
          '<span class="wis-muted" style="font-size:11.5px">密钥仅在本机生成与展示，绝不经过第三方外部接口</span>' +
          '<button type="button" class="wis-btn pri" id="ex-gen">生成回家配置</button>' +
        '</div>' +
        '<div id="ex-out" style="display:none;flex-direction:column;gap:10px">' +
          '<div class="wis-tile" style="display:grid;grid-template-columns:200px minmax(0,1fr);gap:14px;align-items:center">' +
            '<div style="text-align:center">' +
              '<div id="ex-qr" style="background:#fff;padding:10px;border-radius:12px;display:inline-flex;align-items:center;justify-content:center;min-width:168px;min-height:168px"></div>' +
              '<div class="wis-muted" style="font-size:11px;margin-top:6px">Shadowrocket / v2rayN / FlClash 扫码直导</div>' +
            '</div>' +
            '<div style="min-width:0">' +
              '<div class="wis-row" style="justify-content:space-between;margin-bottom:6px"><b>标准分享 URI</b><button type="button" class="wis-btn sm pri" id="ex-cp-uri">复制 URI</button></div>' +
              '<textarea id="ex-uri" readonly class="wis-inp wis-mono" rows="4" style="width:100%;box-sizing:border-box;font-size:11.5px;resize:none"></textarea>' +
            '</div>' +
          '</div>' +
          '<div class="wis-tile" style="display:grid;grid-template-columns:200px minmax(0,1fr);gap:14px;align-items:center">' +
            '<div style="text-align:center">' +
              '<div id="ex-v2r-qr" style="background:#fff;padding:10px;border-radius:12px;display:inline-flex;align-items:center;justify-content:center;min-width:168px;min-height:168px"></div>' +
              '<div class="wis-muted" style="font-size:11px;margin-top:6px">v2rayNG 路由设置 → 右上角 ⋮ → 扫码导入规则</div>' +
            '</div>' +
            '<div style="min-width:0">' +
              '<div class="wis-row" style="justify-content:space-between;margin-bottom:6px"><b>v2rayNG 回家路由规则集（随上方路由模式联动）</b><button type="button" class="wis-btn sm" id="ex-cp-v2r">复制规则 JSON</button></div>' +
              '<pre id="ex-v2r" class="wis-mono" style="background:#0b1220;color:#cbd5e1;padding:10px;border-radius:10px;overflow:auto;max-height:164px;font-size:11px;margin:0"></pre>' +
            '</div>' +
          '</div>' +
          '<div class="wis-tile">' +
            '<div class="wis-row" style="justify-content:space-between;margin-bottom:6px"><b>Clash / Mihomo 客户端配置片段</b><button type="button" class="wis-btn sm" id="ex-cp-yaml">复制 YAML</button></div>' +
            '<pre id="ex-yaml" class="wis-mono" style="background:#0b1220;color:#cbd5e1;padding:10px;border-radius:10px;overflow:auto;max-height:170px;font-size:11px;margin:0"></pre>' +
          '</div>' +
          '<div class="wis-tile">' +
            '<div class="wis-row" style="justify-content:space-between;margin-bottom:6px"><b>sing-box 客户端配置片段</b><button type="button" class="wis-btn sm" id="ex-cp-sb">复制 JSON</button></div>' +
            '<pre id="ex-sb" class="wis-mono" style="background:#0b1220;color:#cbd5e1;padding:10px;border-radius:10px;overflow:auto;max-height:170px;font-size:11px;margin:0"></pre>' +
          '</div>' +
        '</div>' +
      '</div>';
    openModal('导出回家客户端配置 · ' + item.name, body, '<button type="button" class="wis-btn" id="ex-done">关闭</button>');
    document.getElementById('ex-done').onclick = closeModal;
    attachDDNSPicker('ex-host', 'ex-host-ddns');

    var exStunEl = document.getElementById('ex-stun');
    var exStunMeta = document.getElementById('ex-stun-meta');
    var exHostEl = document.getElementById('ex-host');
    var exPortEl = document.getElementById('ex-port');
    var manualHost = exHostEl ? exHostEl.value : '';
    var manualPort = exPortEl ? exPortEl.value : '';
    var stunRules = [];
    var stunStats = {};
    var stunDDNS = [];
    var stunFirstLoad = true;

    function stunPortFromAddr(addr) {
      var s = String(addr || '').trim();
      var i = s.lastIndexOf(':');
      if (i < 0) return 0;
      var p = parseInt(s.slice(i + 1), 10);
      return (p > 0 && p <= 65535) ? p : 0;
    }
    function stunMatchingRules() {
      return stunRules.filter(function (r) {
        return String(r.protocol || 'tcp').toLowerCase() === 'tcp' && stunPortFromAddr(r.target_addr) === item.port;
      });
    }
    function findStunRule(id) {
      for (var i = 0; i < stunRules.length; i++) if (stunRules[i].id === id) return stunRules[i];
      return null;
    }
    function stunDdnsForIP(ip) {
      if (!ip) return '';
      for (var i = 0; i < stunDDNS.length; i++) {
        var d = stunDDNS[i] || {};
        if (d.enabled && String(d.last_ip || '').toLowerCase() === String(ip).toLowerCase() && String(d.domain || '').trim()) return String(d.domain).trim();
      }
      return '';
    }
    function stunExportHost(rule, ss) {
      if (!rule) return '';
      var ph = String(rule.public_host || '').trim();
      if (ph) return ph;
      if (ss && ss.public_ip) {
        var dom = stunDdnsForIP(ss.public_ip);
        if (dom) return dom;
        return String(ss.public_ip).trim();
      }
      return '';
    }
    function stunRuleReady(rule, ss) {
      return !!(rule && rule.enabled && ss && ss.running && ss.public_ip && Number(ss.public_port) > 0);
    }
    function currentStunValue() {
      var id = exStunEl ? exStunEl.value : '';
      return id ? { rule: findStunRule(id), ss: stunStats[id] || {} } : null;
    }
    function syncLinkedInputs() {
      var linked = !!(exStunEl && exStunEl.value);
      if (exHostEl) { exHostEl.readOnly = linked; exHostEl.style.opacity = linked ? '.78' : ''; }
      if (exPortEl) { exPortEl.readOnly = linked; exPortEl.style.opacity = linked ? '.78' : ''; }
      var ddnsSel = document.getElementById('ex-host-ddns');
      if (ddnsSel) ddnsSel.disabled = linked;
    }
    function refreshStunMeta() {
      if (!exStunMeta) return;
      var cur = currentStunValue();
      if (!cur) {
        var matches = stunMatchingRules();
        exStunMeta.textContent = matches.length
          ? '检测到 ' + matches.length + ' 条目标端口与本入站一致的 TCP STUN 规则；选择后会自动联动域名与公网端口。'
          : '未找到目标端口为 :' + item.port + ' 的 TCP STUN 规则；可到「外网入口与反代 → STUN 穿透」添加，指向 127.0.0.1:' + item.port + '。';
        return;
      }
      var r = cur.rule, ss = cur.ss;
      if (!r) { exStunMeta.textContent = '所选 STUN 规则已不存在，请点「刷新 STUN 地址」重新选择。'; return; }
      if (!r.enabled) { exStunMeta.textContent = '已选择「' + (r.name || r.id) + '」，但该 STUN 规则未启用；请先在 STUN 穿透页启用。'; return; }
      if (!stunRuleReady(r, ss)) { exStunMeta.textContent = '已选择「' + (r.name || r.id) + '」，等待公网映射地址… 请确认 STUN 已打洞成功并点「刷新 STUN 地址」。'; return; }
      var h = stunExportHost(r, ss);
      var src = String(r.public_host || '').trim() ? '规则对外域名' : (stunDdnsForIP(ss.public_ip) ? '自动匹配的 DDNS 域名' : '公网 IP（未配置对外域名/匹配 DDNS）');
      exStunMeta.textContent = '已联动「' + (r.name || r.id) + '」：' + (h || ss.public_ip) + ':' + ss.public_port + '（' + src + '）。STUN 映射变化后点「刷新 STUN 地址」重新生成。';
    }
    function fillFromStun(regenerate) {
      var cur = currentStunValue();
      if (!cur) {
        if (exHostEl) exHostEl.value = manualHost;
        if (exPortEl) exPortEl.value = manualPort;
        syncLinkedInputs();
        refreshStunMeta();
        refreshNatTip();
        return false;
      }
      var r = cur.rule, ss = cur.ss;
      var ready = stunRuleReady(r, ss);
      if (ready) {
        var h = stunExportHost(r, ss);
        if (exHostEl && h) exHostEl.value = h;
        if (exPortEl && ss.public_port) exPortEl.value = String(ss.public_port);
      } else if (r && r.public_host && exHostEl) {
        exHostEl.value = String(r.public_host).trim();
      }
      syncLinkedInputs();
      refreshStunMeta();
      refreshNatTip();
      if (regenerate && ready) doExport();
      return ready;
    }
    function renderStunOptions() {
      if (!exStunEl) return;
      var prev = exStunEl.value;
      var matches = stunMatchingRules().slice().sort(function (a, b) {
        var ra = stunRuleReady(a, stunStats[a.id] || {}) ? 1 : 0;
        var rb = stunRuleReady(b, stunStats[b.id] || {}) ? 1 : 0;
        return rb - ra;
      });
      var opts = '<option value="">手动填写（不使用 STUN 联动）</option>';
      matches.forEach(function (r) {
        var ss = stunStats[r.id] || {};
        var state = !r.enabled ? '未启用' : (stunRuleReady(r, ss) ? (ss.public_addr || (ss.public_ip + ':' + ss.public_port)) : '打洞中/等待映射');
        opts += '<option value="' + esc(r.id) + '">' + esc((r.name || 'STUN') + ' · ' + String(r.protocol || 'tcp').toUpperCase() + ' :' + r.listen_port + ' → ' + (r.target_addr || '') + ' · ' + state) + '</option>';
      });
      exStunEl.innerHTML = opts;
      var hasPrev = matches.some(function (r) { return r.id === prev; });
      if (hasPrev) {
        exStunEl.value = prev;
      } else if (stunFirstLoad && matches.length === 1 && stunRuleReady(matches[0], stunStats[matches[0].id] || {})) {
        exStunEl.value = matches[0].id;
      } else {
        exStunEl.value = '';
      }
      stunFirstLoad = false;
      if (!prev && exStunEl.value) {
        if (exHostEl) manualHost = exHostEl.value;
        if (exPortEl) manualPort = exPortEl.value;
      }
      syncLinkedInputs();
    }
    async function loadStunState(regenerate) {
      try {
        var resp = await api('/external/state');
        if (!exStunEl || !exStunEl.isConnected) return;
        var state = (resp && resp.state) || {};
        stunRules = Array.isArray(state.stun_tunnels) ? state.stun_tunnels : [];
        stunStats = (resp && resp.stun_stats) || {};
        stunDDNS = Array.isArray(state.ddns) ? state.ddns : [];
        renderStunOptions();
        fillFromStun(regenerate);
      } catch (e) {
        if (exStunMeta) exStunMeta.textContent = '读取面板 STUN 状态失败：' + (e && e.message ? e.message : e);
      }
    }

    async function doExport() {
      if (!exHostEl || !exHostEl.isConnected) return;
      var host = (document.getElementById('ex-host').value || '').trim();
      var extPort = parseInt(document.getElementById('ex-port').value, 10) || item.port;
      var cidr = (document.getElementById('ex-cidr').value || '').trim() || '192.168.0.0/24';
      var mode = document.getElementById('ex-mode').value;
      var stunId = (exStunEl && exStunEl.value) ? exStunEl.value : '';
      if (stunId) {
        var curStun = currentStunValue();
        if (!curStun || !curStun.rule) { toast('STUN 联动规则不存在，请点刷新后重试', true); return; }
        if (!stunRuleReady(curStun.rule, curStun.ss)) { refreshStunMeta(); refreshNatTip(); toast('STUN 尚未获得公网映射地址，请稍后点「刷新 STUN 地址」', true); return; }
      }
      try {
        if (host) localStorage.setItem('ldm.home.host', host);
        localStorage.setItem('ldm.home.cidr', cidr);
      } catch (e) {}
      var btn = document.getElementById('ex-gen');
      btn.disabled = true; btn.textContent = '生成中…';
      try {
        var r = await api('/inbounds/' + encodeURIComponent(item.id) + '/export', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ host: host, ext_port: extPort, home_cidr: cidr, mode: mode, stun_id: stunId })
        });
        document.getElementById('ex-uri').value = r.share_uri || '';
        var qrEl = document.getElementById('ex-qr');
        if (qrEl) {
          if (r.qr_svg) {
            qrEl.innerHTML = r.qr_svg;
            var sv = qrEl.querySelector('svg');
            if (sv) { sv.style.width = '164px'; sv.style.height = '164px'; sv.style.display = 'block'; }
          } else {
            qrEl.innerHTML = '<span style="color:#334155;font-size:12px">本机未安装 qrencode<br/>请直接复制 URI 导入</span>';
          }
        }
        document.getElementById('ex-v2r').textContent = r.v2rayng_rules_json || '';
        var v2QrEl = document.getElementById('ex-v2r-qr');
        if (v2QrEl) {
          if (r.v2rayng_rules_qr_svg) {
            v2QrEl.innerHTML = r.v2rayng_rules_qr_svg;
            var sv2 = v2QrEl.querySelector('svg');
            if (sv2) { sv2.style.width = '164px'; sv2.style.height = '164px'; sv2.style.display = 'block'; }
          } else {
            v2QrEl.innerHTML = '<span style="color:#334155;font-size:12px">本机未安装 qrencode<br/>请复制右侧 JSON 导入</span>';
          }
        }
        document.getElementById('ex-yaml').textContent = r.clash_yaml || '';
        document.getElementById('ex-sb').textContent = r.sing_json || '';
        if (stunId && r.stun) {
          var ssNow = stunStats[stunId] || (stunStats[stunId] = {});
          ssNow.public_ip = r.stun.public_ip || ssNow.public_ip;
          ssNow.public_port = r.stun.public_port || ssNow.public_port;
          ssNow.running = true;
          if (ssNow.public_ip && ssNow.public_port) ssNow.public_addr = ssNow.public_ip + ':' + ssNow.public_port;
          if (r.host && exHostEl) exHostEl.value = r.host;
          if (r.ext_port && exPortEl) exPortEl.value = String(r.ext_port);
          refreshStunMeta();
          refreshNatTip();
        }
        document.getElementById('ex-out').style.display = 'flex';
      } catch (e) { toast('生成失败: ' + e.message, true); }
      finally { btn.disabled = false; btn.textContent = '生成回家配置'; }
    }
    function refreshNatTip() {
      var tipEl = document.getElementById('ex-nat-tip');
      if (!tipEl) return;
      var cur = currentStunValue();
      if (cur && cur.rule) {
        var ss = cur.ss || {};
        if (stunRuleReady(cur.rule, ss)) {
          tipEl.innerHTML = '<b>STUN 联动：</b>使用面板 STUN 规则的公网入口 <span class="wis-pill acc wis-mono">' + esc(stunExportHost(cur.rule, ss) || ss.public_ip) + ':' + esc(ss.public_port) + '</span>。该端口由打洞映射自动获得，无需再为它添加常规端口映射；若主路由拦截，请在 STUN 穿透页「联动主路由放行」。映射变化后点「刷新 STUN 地址」并重新生成配置。';
        } else {
          tipEl.innerHTML = '<b>STUN 联动：</b>已选择「' + esc(cur.rule.name || cur.rule.id) + '」，正在等待公网映射地址；打洞成功后点「刷新 STUN 地址」。';
        }
        return;
      }
      var ep = parseInt(exPortEl.value, 10) || item.port;
      tipEl.innerHTML = '<b>主路由放行提示：</b>请在主路由将外网端口 <span class="wis-pill acc">TCP + UDP :' + ep + '</span> 转发至本机 <span class="wis-mono"><b>' + esc(gwIP) + ':' + item.port + '</b></span>（若走 IPv6 直连则放行目标端口 :' + item.port + ' 入站防火墙；切勿暴露面板 80 或 DNS 53 端口）。';
    }
    refreshNatTip();
    document.getElementById('ex-port').oninput = refreshNatTip;
    document.getElementById('ex-mode').onchange = doExport;
    document.getElementById('ex-gen').onclick = doExport;
    document.querySelectorAll('[data-ex-host]').forEach(function (b) {
      b.onclick = function () {
        document.getElementById('ex-host').value = b.dataset.exHost;
        doExport();
      };
    });
    document.getElementById('ex-cp-uri').onclick = function () { copyText(document.getElementById('ex-uri').value); };
    document.getElementById('ex-cp-v2r').onclick = function () { copyText(document.getElementById('ex-v2r').textContent); };
    document.getElementById('ex-cp-yaml').onclick = function () { copyText(document.getElementById('ex-yaml').textContent); };
    document.getElementById('ex-cp-sb').onclick = function () { copyText(document.getElementById('ex-sb').textContent); };
    if (exHostEl) exHostEl.addEventListener('input', function () { if (!(exStunEl && exStunEl.value)) manualHost = exHostEl.value; });
    if (exPortEl) exPortEl.addEventListener('input', function () { if (!(exStunEl && exStunEl.value)) manualPort = exPortEl.value; });
    if (exStunEl) exStunEl.onchange = function () {
      var linked = !!exStunEl.value;
      if (linked && exHostEl && !exHostEl.readOnly) manualHost = exHostEl.value;
      if (linked && exPortEl && !exPortEl.readOnly) manualPort = exPortEl.value;
      fillFromStun(true);
      if (!linked) doExport();
    };
    var exStunRefresh = document.getElementById('ex-stun-refresh');
    if (exStunRefresh) exStunRefresh.onclick = function () {
      exStunRefresh.disabled = true;
      loadStunState(true).finally(function () { exStunRefresh.disabled = false; });
    };
    loadStunState(false).then(function () { return doExport(); }).catch(function () { return doExport(); });
  }

  /* ==========================================================================
   * 12b. Enhanced Pages: Clients, DNS Upstreams Health, Config Snapshots
   * ========================================================================== */
  async function loadSettingsMCPPage() {
    var root = document.getElementById('wis-custom-view');
    if (!root) return;
    var loadToken = beginViewLoad();
    stopTimers();
    root.innerHTML = '<section class="wis-card"><div class="wis-card-hd"><div class="wis-card-t">🤖 内置 MCP 服务端（AI 接入）</div></div><div id="mcp-body"><div class="wis-muted">读取 MCP 配置中…</div></div></section>';

    async function render() {
      var body = document.getElementById('mcp-body');
      try {
        var d = await api('/mcp/config?reveal=1');
        if (!isViewLoadCurrent(loadToken)) return;
        var endpointUrl = location.origin + (d.endpoint || '/mcp');
        var token = d.token || '';
        var ttlDays = Math.max(1, Math.min(365, Math.round(Number(d.token_ttl_hours || 720) / 24)));
        var tokenExpires = d.token_expires_at ? new Date(Number(d.token_expires_at) * 1000).toLocaleString() : '-';
        var mcpJson = JSON.stringify({
          mcpServers: {
            'mam-gateway': {
              serverUrl: endpointUrl,
              headers: {
                Authorization: 'Bearer ' + token
              }
            }
          }
        }, null, 2);

        var tools = d.tools || [];
        body.innerHTML =
          '<div class="wis-grid12">' +
            '<div class="wis-s6 wis-tile" style="padding:14px">' +
              '<div class="wis-row" style="justify-content:space-between;margin-bottom:10px">' +
                '<b>服务状态与权限</b>' +
                '<span class="wis-pill ' + (d.enabled ? 'ok' : 'bad') + '">' + (d.enabled ? '运行中 · Streamable HTTP' : '已关闭') + '</span>' +
              '</div>' +
              '<div style="display:flex;flex-direction:column;gap:10px;font-size:12.5px">' +
                '<label class="wis-row" style="justify-content:space-between;cursor:pointer"><span>启用 MCP 服务端（<code>POST /mcp</code>）</span><input type="checkbox" id="mcp-en" ' + (d.enabled ? 'checked' : '') + '></label>' +
                '<label class="wis-row" style="justify-content:space-between;cursor:pointer"><span>允许受控写操作（切节点 / ECMP 探测 / 设备策略）</span><input type="checkbox" id="mcp-wr" ' + (d.allow_write ? 'checked' : '') + '></label>' +
                '<div>' +
                  '<div class="wis-muted" style="font-size:11.5px;margin-bottom:4px">MCP 接入地址</div>' +
                  '<div class="wis-row" style="gap:6px"><input class="wis-inp wis-mono" readonly value="' + esc(endpointUrl) + '" style="flex:1"><button type="button" class="wis-btn sm" id="mcp-cp-url">复制地址</button></div>' +
                '</div>' +
                '<div>' +
                  '<div class="wis-muted" style="font-size:11.5px;margin-bottom:4px">Bearer Token（已纳入截图脱敏保护）</div>' +
                  '<div class="wis-row" style="gap:6px"><input class="wis-inp wis-mono" data-ldm-sensitive="1" readonly value="' + esc(token) + '" style="flex:1"><button type="button" class="wis-btn sm" id="mcp-cp-tok">复制</button><button type="button" class="wis-btn sm danger" id="mcp-rot">轮换</button></div>' +
                '</div>' +
                '<div>' +
                  '<div class="wis-muted" style="font-size:11.5px;margin-bottom:4px">Token 有效期（天，1–365；到期自动轮换）</div>' +
                  '<div class="wis-row" style="gap:8px"><input class="wis-inp" id="mcp-ttl" type="number" min="1" max="365" value="' + ttlDays + '" style="width:110px"><span class="wis-muted" style="font-size:11.5px">到期：' + esc(tokenExpires) + '</span></div>' +
                '</div>' +
              '</div>' +
            '</div>' +
            '<div class="wis-s6 wis-tile" style="padding:14px;display:flex;flex-direction:column;gap:8px">' +
              '<div class="wis-row" style="justify-content:space-between"><b>AI 客户端配置片段（Antigravity / Claude / Cursor）</b><button type="button" class="wis-btn sm pri" id="mcp-cp-json">一键复制 JSON</button></div>' +
              '<pre class="wis-mono" data-ldm-sensitive="1" style="margin:0;padding:10px;border-radius:10px;background:rgba(0,0,0,.32);font-size:11.5px;overflow:auto;flex:1">' + esc(mcpJson) + '</pre>' +
            '</div>' +
          '</div>' +
          '<div style="margin-top:14px">' +
            '<div style="font-weight:700;font-size:13px;margin-bottom:8px">已内置工具清单（' + tools.filter(function (t) { return t.active; }).length + ' / ' + tools.length + ' 启用）</div>' +
            '<div class="wis-tbl-wrap"><table class="wis-tbl"><thead><tr><th>工具名称</th><th>分类</th><th>权限</th><th>功能说明</th><th>状态</th></tr></thead><tbody>' +
              tools.map(function (t) {
                return '<tr>' +
                  '<td class="wis-mono" style="font-weight:700">' + esc(t.name) + '</td>' +
                  '<td><span class="wis-pill">' + esc(t.category || '-') + '</span></td>' +
                  '<td><span class="wis-pill ' + (t.write_op ? 'warn' : 'ok') + '">' + (t.write_op ? '读写操作' : '只读诊断') + '</span></td>' +
                  '<td class="wis-muted" style="font-size:12px">' + esc(t.description || '') + '</td>' +
                  '<td><span class="wis-pill ' + (t.active ? 'ok' : '') + '">' + (t.active ? '已开放' : '未开放') + '</span></td>' +
                '</tr>';
              }).join('') +
            '</tbody></table></div>' +
          '</div>';

        var saveToggle = async function () {
          try {
            await api('/mcp/config', {
              method: 'POST',
              headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify({
                enabled: document.getElementById('mcp-en').checked,
                allow_write: document.getElementById('mcp-wr').checked,
                token_ttl_hours: Math.max(1, Math.min(365, parseInt(document.getElementById('mcp-ttl').value, 10) || 30)) * 24
              })
            });
            toast('MCP 配置已保存生效', 'ok');
            render();
          } catch (e) { toast('保存失败：' + e.message, true); }
        };
        document.getElementById('mcp-en').onchange = saveToggle;
        document.getElementById('mcp-wr').onchange = saveToggle;
        document.getElementById('mcp-ttl').onchange = saveToggle;
        document.getElementById('mcp-rot').onclick = async function () {
          if (!confirm('轮换 Token 后旧客户端需同步更新，确认轮换？')) return;
          await api('/mcp/config', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ rotate_token: true }) });
          toast('已生成新的 MCP Token', 'ok');
          render();
        };
        document.getElementById('mcp-cp-url').onclick = function () { copyText(endpointUrl); toast('已复制 MCP 地址'); };
        document.getElementById('mcp-cp-tok').onclick = function () { copyText(token); toast('已复制 Token'); };
        document.getElementById('mcp-cp-json').onclick = function () { copyText(mcpJson); toast('已复制 MCP 客户端配置 JSON'); };
      } catch (e) {
        if (!isViewLoadCurrent(loadToken)) return;
        body.innerHTML = '<div class="wis-alert bad">加载 MCP 配置失败：' + esc(e.message) + '</div>';
      }
    }
    render();
  }

  async function loadClientsPage() {
    var root = document.getElementById('wis-custom-view');
    if (!root) return;
    var loadToken = beginViewLoad();
    root.innerHTML =
      '<section class="wis-card">' +
        '<div class="wis-card-hd">' +
          '<div class="wis-card-t">内网客户端 · 累计代理流量与 DNS 查询统计 <span class="wis-pill acc" id="cli-ros-badge" style="display:none">ROS 设备名已同步</span></div>' +
          '<div class="wis-row" style="gap:8px">' +
            '<span class="wis-muted" id="cli-reset-hint" style="font-size:11.5px"></span>' +
            '<button type="button" class="wis-btn sm" id="cli-reset-all" title="清零全部客户端的累计代理流量与 DNS 查询计数">清零统计</button>' +
            '<button type="button" class="wis-btn sm pri" id="cli-ref">刷新</button>' +
          '</div>' +
        '</div>' +
        '<div class="wis-muted" style="font-size:12px;margin-bottom:10px">仅统计实际经代理节点/策略组出站的字节增量（排除 DIRECT 国内直连，连接断开不丢数据）；DNS 查询次数由内核收包层旁路统计，不影响 MosDNS 性能。</div>' +
        '<div id="cli-body"><div class="wis-muted">正在发现局域网设备…</div></div>' +
      '</section>';
    async function render() {
      var body = document.getElementById('cli-body');
      if (!body) return;
      try {
        var r = await api('/clients');
        if (!isViewLoadCurrent(loadToken)) return;
        var list = r.clients || [];
        var rosAvail = !!r.ros_available;
        var rb = document.getElementById('cli-ros-badge');
        if (rb) rb.style.display = rosAvail ? '' : 'none';
        var rh = document.getElementById('cli-reset-hint');
        if (rh && r.reset_at) {
          var dt = new Date(Number(r.reset_at) * 1000);
          var pad = function (n) { return n < 10 ? '0' + n : '' + n; };
          rh.textContent = '统计起点：' + pad(dt.getMonth() + 1) + '-' + pad(dt.getDate()) + ' ' + pad(dt.getHours()) + ':' + pad(dt.getMinutes());
        }
        var opts = r.policy_options || ['DIRECT', '🚀 默认代理', '🇯🇵 日本节点', '🇭🇰 香港节点', '🇸🇬 新加坡节点', '🇹🇼 台湾节点', '🇺🇸 美国节点'];
        if (!list.length) { body.innerHTML = '<div class="wis-muted">暂未发现内网设备</div>'; return; }
        body.innerHTML = '<div style="overflow-x:auto"><table class="wis-tbl"><thead><tr><th>IP / ROS 设备名</th><th>本地备注</th><th>分流策略</th><th>状态</th><th>活跃连接</th><th>累计代理流量 (↓/↑)</th><th>DNS 查询次数</th><th>操作</th></tr></thead><tbody>' +
          list.map(function (c) {
            var curPol = c.policy || '';
            var selStyle = curPol ? 'border-color:var(--w-accent,#60a5fa);color:var(--w-accent,#60a5fa);font-weight:700' : '';
            var optHtml = '<option value="">默认规则分流</option>' + opts.map(function (o) {
              var lbl = o === 'DIRECT' ? '国内直连 (DIRECT)' : o;
              return '<option value="' + esc(o) + '"' + (curPol === o ? ' selected' : '') + '>' + esc(lbl) + '</option>';
            }).join('');
            var rosTag = c.ros_name ? ('<div style="font-size:11.5px;color:var(--w-fg,#e2e8f0);font-weight:600">' + esc(c.ros_name) + '</div>') : '';
            var stRaw = String(c.state || '').toUpperCase();
            var stLabel = stRaw === 'REACHABLE' ? '在线 (活跃)'
              : stRaw === 'STALE' ? '在线 (静默)'
              : (stRaw === 'DELAY' || stRaw === 'PROBE') ? '探测中'
              : stRaw === 'PERMANENT' ? '静态绑定'
              : stRaw === 'IDLE' ? '静默 (有记录)'
              : (stRaw === 'FAILED' || stRaw === 'INCOMPLETE') ? '离线'
              : (c.online ? '在线' : (c.state || '未知'));
            var stCls = stRaw === 'REACHABLE' ? 'ok'
              : (stRaw === 'STALE' || stRaw === 'IDLE') ? 'acc'
              : (stRaw === 'DELAY' || stRaw === 'PROBE') ? 'warn'
              : (stRaw === 'FAILED' || stRaw === 'INCOMPLETE') ? 'bad'
              : (c.online ? 'ok' : '');
            var stBadge = c.blocked
              ? '<span class="wis-pill bad">已断网</span>'
              : ('<span class="wis-pill ' + stCls + '">' + esc(stLabel) + '</span>');
            var blkBtn = rosAvail
              ? ('<button type="button" class="wis-btn sm ' + (c.blocked ? 'ok' : 'danger') + '" data-ros-block="' + esc(c.ip) + '" data-blocked="' + (c.blocked ? '1' : '0') + '" data-dev-name="' + esc(c.alias || c.ros_name || c.ip) + '">' + (c.blocked ? '恢复上网' : '断网') + '</button>')
              : '';
            var directHint = (c.direct_download || c.direct_upload)
              ? ('另含国内直连流量 ↓' + fmtBytes(c.direct_download || 0) + ' / ↑' + fmtBytes(c.direct_upload || 0) + '（未计入代理流量）')
              : '纯代理出站累计流量（已排除 DIRECT 直连）';
            var proxyConnNote = c.active_proxy_conns > 0 ? (' <span class="wis-muted" style="font-size:11px">(代理 ' + c.active_proxy_conns + ')</span>') : '';
            var dnsCnt = Number(c.dns_queries || 0);
            var dnsHtml = dnsCnt > 0
              ? ('<span class="wis-mono" style="font-weight:700">' + dnsCnt.toLocaleString() + '</span> <span class="wis-muted" style="font-size:11px">次</span>')
              : '<span class="wis-muted wis-mono">0 次</span>';
            return '<tr>' +
              '<td class="wis-mono">' + esc(c.ip) + rosTag + '<div class="wis-muted" style="font-size:10.5px">' + esc(c.mac || '') + '</div></td>' +
              '<td><input class="wis-inp" style="width:130px;padding:4px 8px" data-alias-ip="' + esc(c.ip) + '" value="' + esc(c.alias || '') + '" placeholder="' + esc(c.ros_name || '点击填写设备名') + '"></td>' +
              '<td><select class="wis-sel" style="min-width:138px;padding:4px 8px;' + selStyle + '" data-policy-ip="' + esc(c.ip) + '">' + optHtml + '</select></td>' +
              '<td>' + stBadge + '</td>' +
              '<td class="wis-mono">' + c.active_conns + proxyConnNote + '</td>' +
              '<td class="wis-mono" title="' + esc(directHint) + '">↓' + fmtBytes(c.download) + ' / ↑' + fmtBytes(c.upload) + '</td>' +
              '<td>' + dnsHtml + '</td>' +
              '<td><div class="wis-row" style="gap:6px"><button type="button" class="wis-btn sm pri" data-save-alias="' + esc(c.ip) + '">保存名</button>' + blkBtn + '</div></td>' +
            '</tr>';
          }).join('') + '</tbody></table></div>';
        body.querySelectorAll('[data-policy-ip]').forEach(function (sel) {
          sel.onchange = async function () {
            var ip = sel.dataset.policyIp;
            var target = sel.value;
            sel.disabled = true;
            try {
              await api('/clients/policy', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ip: ip, target: target }) });
              toast(ip + ' 分流策略已热更新为：' + (target || '默认规则分流'), 'ok');
              render();
            } catch (e) {
              toast('策略更新失败：' + e.message, true);
              sel.disabled = false;
            }
          };
        });
        body.querySelectorAll('[data-save-alias]').forEach(function (btn) {
          btn.onclick = async function () {
            var ip = btn.dataset.saveAlias;
            var inp = body.querySelector('[data-alias-ip="' + ip + '"]');
            try {
              await api('/clients/alias', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ip: ip, alias: inp ? inp.value : '' }) });
              ensureROSDevMap(true);
              toast('已保存 ' + ip + ' 备注名');
            } catch (e) { toast('保存失败：' + e.message, true); }
          };
        });
        body.querySelectorAll('[data-ros-block]').forEach(function (btn) {
          btn.onclick = async function () {
            var ip = btn.dataset.rosBlock;
            var isBlk = btn.dataset.blocked === '1';
            var nm = btn.dataset.devName || ip;
            if (!isBlk && !confirm('确认通过 ROS 防火墙临时断开 ' + nm + ' (' + ip + ') 的外网连接？\n（仅拦截出 WAN，随时可一键恢复）')) return;
            btn.disabled = true;
            try {
              await api('/ros/client-block', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ ip: ip, block: !isBlk, name: nm }) });
              toast(isBlk ? ('已恢复 ' + nm + ' 上网') : ('已断开 ' + nm + ' 外网'), 'ok');
              render();
            } catch (e) {
              toast('操作失败：' + e.message, true);
              btn.disabled = false;
            }
          };
        });
      } catch (e) {
        if (!isViewLoadCurrent(loadToken)) return;
        body.innerHTML = '<div class="wis-muted" style="color:var(--w-bad)">加载失败：' + esc(e.message) + '</div>';
      }
    }
    document.getElementById('cli-ref').onclick = render;
    var rstBtn = document.getElementById('cli-reset-all');
    if (rstBtn) rstBtn.onclick = async function () {
      if (!confirm('确认清零全部内网客户端的累计代理流量与 DNS 查询统计？')) return;
      try {
        await api('/clients/reset-stats', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}' });
        toast('已清零客户端统计数据');
        render();
      } catch (e) { toast('清零失败：' + e.message, true); }
    };
    render();
  }

  async function loadSnapshotsPage() {
    var root = document.getElementById('wis-custom-view');
    if (!root) return;
    var loadToken = beginViewLoad();
    root.innerHTML =
      '<section class="wis-card">' +
        '<div class="wis-card-hd" style="flex-wrap:wrap;gap:8px">' +
          '<div class="wis-card-t">📦 全量配置导出、定时快照与迁移恢复</div>' +
          '<div class="wis-row" style="gap:8px;flex-wrap:wrap">' +
            '<button type="button" class="wis-btn sm pri" id="snap-export">⬇️ 一键导出全部配置</button>' +
            '<label class="wis-btn sm" style="cursor:pointer;margin:0">📤 上传备份包恢复<input type="file" id="snap-import-file" accept=".tar.gz,.tgz,.enc" style="display:none"></label>' +
            '<button type="button" class="wis-btn sm" id="snap-new">+ 新建本机快照</button>' +
          '</div>' +
        '</div>' +
        '<div class="wis-muted" style="margin-bottom:12px;font-size:12px">默认导出自动排除含密文件（订阅、节点/入站/WireGuard 密钥、CF/路由/外网凭据、证书私钥、面板认证，清单见包内 mam-backup-manifest.json），恢复后需重新填入凭据；勾选下方「包含私密配置」则全量打包并用你设置的密码加密（.tar.gz.enc），导入时输密码解密。本机快照含明文凭据仅存本机供回滚，下载快照仍为脱敏版。还原或导入前自动留底保护快照。</div>' +
        '<div style="display:flex;align-items:center;flex-wrap:wrap;gap:10px;padding:12px;border-radius:10px;background:rgba(120,53,15,.28);border:1px solid rgba(245,158,11,.45);margin-bottom:14px">' +
          '<label style="display:inline-flex;align-items:center;gap:7px;font-size:13.5px;font-weight:800;cursor:pointer"><input type="checkbox" id="snap-inc-secrets" style="width:17px;height:17px"> 🔐 包含私密配置（CF token、域名、订阅、入站/WG 凭据、证书私钥、面板认证）</label>' +
          '<span id="snap-pw-wrap" style="display:none;align-items:center;gap:8px;flex-wrap:wrap">' +
            '<input type="password" id="snap-pw" class="wis-inp" placeholder="设置备份密码（至少 8 位）" autocomplete="new-password" style="height:34px;min-width:210px">' +
            '<input type="password" id="snap-pw2" class="wis-inp" placeholder="再输一次确认" autocomplete="new-password" style="height:34px;min-width:170px">' +
            '<span style="font-size:12px;color:#fbbf24;font-weight:700">⚠️ 密码忘了备份就打不开，请单独保管</span>' +
          '</span>' +
        '</div>' +
        '<div style="display:flex;align-items:center;justify-content:space-between;flex-wrap:wrap;gap:10px;padding:10px 12px;border-radius:10px;background:rgba(15,23,42,.42);border:1px solid rgba(148,163,184,.18);margin-bottom:14px">' +
          '<div style="display:flex;align-items:center;gap:10px;flex-wrap:wrap">' +
            '<label style="display:inline-flex;align-items:center;gap:6px;font-size:12.5px;font-weight:700;cursor:pointer"><input type="checkbox" id="snap-auto-en" checked> ⏰ 定时自动备份</label>' +
            '<select id="snap-auto-iv" class="wis-sel" style="height:32px;font-size:12px">' +
              '<option value="6">每 6 小时</option>' +
              '<option value="12">每 12 小时</option>' +
              '<option value="24" selected>每天 1 次</option>' +
              '<option value="72">每 3 天</option>' +
              '<option value="168">每周 1 次</option>' +
            '</select>' +
            '<span style="font-size:12px;color:#94a3b8">只保留最近</span>' +
            '<input id="snap-auto-keep" type="number" min="1" max="60" value="7" class="wis-inp wis-mono" style="width:64px;height:32px;font-size:12px;text-align:center">' +
            '<span style="font-size:12px;color:#94a3b8">份（超出自动删除最旧）</span>' +
          '</div>' +
          '<div style="display:flex;align-items:center;gap:8px">' +
            '<span class="wis-muted wis-mono" id="snap-auto-last" style="font-size:11.5px">--</span>' +
            '<button type="button" class="wis-btn sm" id="snap-auto-save">保存策略</button>' +
          '</div>' +
        '</div>' +
        '<div id="snap-body"><div class="wis-muted">加载快照列表…</div></div>' +
      '</section>';

    async function loadAutoCfg() {
      try {
        var r = await api('/snapshots/auto');
        if (!isViewLoadCurrent(loadToken)) return;
        var a = r.auto || {};
        var en = document.getElementById('snap-auto-en');
        var iv = document.getElementById('snap-auto-iv');
        var kp = document.getElementById('snap-auto-keep');
        var ls = document.getElementById('snap-auto-last');
        if (en) en.checked = !!a.enabled;
        if (iv && a.interval_hours) iv.value = String(a.interval_hours);
        if (kp && a.keep_count) kp.value = String(a.keep_count);
        if (ls) ls.textContent = a.last_run_at ? ('上次自动备份: ' + a.last_run_at) : '等待首次定时备份';
      } catch (_) {}
    }

    async function render() {
      var body = document.getElementById('snap-body');
      try {
        var r = await api('/snapshots');
        if (!isViewLoadCurrent(loadToken)) return;
        var list = r.snapshots || [];
        if (!list.length) { body.innerHTML = '<div class="wis-muted">暂无本机快照，点击「一键导出全部配置」或「+ 新建本机快照」即可备份。</div>'; return; }
        body.innerHTML = '<div style="overflow-x:auto"><table class="wis-tbl"><thead><tr><th>快照文件名</th><th>创建时间</th><th>大小</th><th>操作</th></tr></thead><tbody>' +
          list.map(function (s) {
            return '<tr>' +
              '<td class="wis-mono">' + esc(s.name) + '</td>' +
              '<td class="wis-mono">' + esc(s.created_at) + '</td>' +
              '<td class="wis-mono">' + fmtBytes(s.size) + '</td>' +
              '<td class="wis-row">' +
                '<a class="wis-btn sm" href="/api/mam/snapshots/download?name=' + encodeURIComponent(s.name) + '">下载</a>' +
                '<button type="button" class="wis-btn sm bad" data-snap-res="' + esc(s.name) + '">一键还原</button>' +
                '<button type="button" class="wis-btn sm" data-snap-del="' + esc(s.name) + '">删除</button>' +
              '</td>' +
            '</tr>';
          }).join('') + '</tbody></table></div>';
        body.querySelectorAll('[data-snap-res]').forEach(function (b) {
          b.onclick = async function () {
            var name = b.dataset.snapRes;
            if (!confirm('确认还原快照 ' + name + '？（还原前会自动备份当前配置，并重启 MosDNS 和代理内核）')) return;
            try {
              var rr = await api('/snapshots/restore', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ name: name }) });
              toast((rr.message || '还原成功') + skippedSuffix(rr), !!(rr.skipped_total > 0));
              render();
            } catch (e) { toast('还原失败：' + e.message, true); }
          };
        });
        body.querySelectorAll('[data-snap-del]').forEach(function (b) {
          b.onclick = async function () {
            var name = b.dataset.snapDel;
            if (!confirm('确认删除快照 ' + name + '？')) return;
            try {
              await api('/snapshots/delete?name=' + encodeURIComponent(name), { method: 'DELETE' });
              toast('已删除快照：' + name);
              render();
            } catch (e) { toast('删除失败：' + e.message, true); }
          };
        });
      } catch (e) {
        if (!isViewLoadCurrent(loadToken)) return;
        body.innerHTML = '<div class="wis-muted" style="color:var(--w-bad)">加载失败：' + esc(e.message) + '</div>';
      }
    }

    document.getElementById('snap-new').onclick = async function () {
      try {
        var r = await api('/snapshots/create', { method: 'POST' });
        var extra = r.pruned > 0 ? ('（已自动清理 ' + r.pruned + ' 份过期旧快照）') : '';
        toast('已创建快照：' + (r.snapshot && r.snapshot.name) + extra);
        render();
      } catch (e) { toast('创建失败：' + e.message, true); }
    };

    document.getElementById('snap-auto-save').onclick = async function () {
      var en = document.getElementById('snap-auto-en').checked;
      var iv = parseInt(document.getElementById('snap-auto-iv').value, 10) || 24;
      var kp = parseInt(document.getElementById('snap-auto-keep').value, 10) || 7;
      try {
        var r = await api('/snapshots/auto', {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ enabled: en, interval_hours: iv, keep_count: kp })
        });
        var extra = r.pruned > 0 ? ('，已清理 ' + r.pruned + ' 份超出保留数的旧快照') : '';
        toast('定时备份策略已保存' + extra);
        loadAutoCfg();
        render();
      } catch (e) { toast('保存策略失败：' + e.message, true); }
    };

    function skippedSuffix(j) {
      var n = (j && (j.skipped_total != null ? j.skipped_total : (j.skipped || []).length)) || 0;
      if (!n) return '';
      var names = ((j && j.skipped) || []).slice(0, 5).join(', ');
      return '；跳过 ' + n + ' 个文件' + (names ? '：' + names + (n > 5 ? ' 等' : '') : '');
    }

    var incSec = document.getElementById('snap-inc-secrets');
    if (incSec) incSec.onchange = function () {
      var w = document.getElementById('snap-pw-wrap');
      if (w) w.style.display = incSec.checked ? 'inline-flex' : 'none';
    };
    document.getElementById('snap-export').onclick = async function () {
      var include = !!(incSec && incSec.checked);
      var pw = '', pw2 = '';
      if (include) {
        pw = document.getElementById('snap-pw').value || '';
        pw2 = document.getElementById('snap-pw2').value || '';
        if (pw.length < 8) { toast('含私密配置必须设置至少 8 位备份密码', true); return; }
        if (pw !== pw2) { toast('两次输入的备份密码不一致', true); return; }
        if (!confirm('导出将包含全部私密配置并加密打包。\n密码忘了将无法恢复，确认导出？')) return;
      }
      try {
        var resp = await fetch('/api/mam/snapshots/export', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ include_secrets: include, password: pw })
        });
        if (!resp.ok) {
          var j = await resp.json().catch(function () { return {}; });
          throw new Error(j.error || ('导出失败 HTTP ' + resp.status));
        }
        var blob = await resp.blob();
        var cd = resp.headers.get('Content-Disposition') || '';
        var m = cd.match(/filename="?([^";]+)"?/);
        var a = document.createElement('a');
        a.href = URL.createObjectURL(blob);
        a.download = m ? m[1] : (include ? 'mam-full-backup.tar.gz.enc' : 'mam-full-backup.tar.gz');
        document.body.appendChild(a); a.click(); a.remove();
        setTimeout(function () { URL.revokeObjectURL(a.href); }, 4000);
        toast(include ? '🔐 加密全量备份已导出，请单独保管密码' : '脱敏备份已导出（不含私密配置）');
      } catch (e) { toast('导出失败：' + e.message, true); }
    };

    var impEl = document.getElementById('snap-import-file');
    if (impEl) {
      impEl.onchange = async function () {
        var f = impEl.files && impEl.files[0];
        if (!f) return;
        if (!confirm('确认上传并导入备份包 ' + f.name + '？（导入前会自动留底当前配置快照，并重启核心服务）')) {
          impEl.value = '';
          return;
        }
        try {
          var fd = new FormData();
          fd.append('file', f);
          var head = new Uint8Array(await f.slice(0, 9).arrayBuffer());
          var magic = String.fromCharCode.apply(null, Array.from(head));
          if (magic.indexOf('MAMBKENC1') === 0 || /\.enc$/i.test(f.name)) {
            var ipw = prompt('这是加密备份包（含私密配置），请输入导出时设置的备份密码：');
            if (!ipw) { toast('已取消导入：未输入备份密码', true); impEl.value = ''; return; }
            fd.append('password', ipw);
          }
          var resp = await fetch('/api/mam/snapshots/import', { method: 'POST', body: fd });
          var j = await resp.json();
          if (!resp.ok || !j.ok) throw new Error((j.error || '导入失败') + skippedSuffix(j));
          toast((j.message || '配置导入成功') + skippedSuffix(j), !!(j.skipped_total > 0));
          render();
        } catch (e) {
          toast('导入失败：' + e.message, true);
        } finally {
          impEl.value = '';
        }
      };
    }

    loadAutoCfg();
    render();
  }

  /* ==========================================================================
   * 12.4 Split Radar & Streaming/AI Unlock Diagnostics
   * ========================================================================== */
  async function loadSplitRadarPage() {
    var root = document.getElementById('wis-custom-view');
    if (!root) return;
    if (!document.getElementById('ldm-radar-css')) {
      var stEl = document.createElement('style');
      stEl.id = 'ldm-radar-css';
      stEl.textContent =
        '.rd-wrap{display:flex;flex-direction:column;gap:14px;font-variant-numeric:tabular-nums}' +
        '.rd-hero{position:relative;overflow:hidden;border:1px solid rgba(56,189,248,.22);background:linear-gradient(135deg,rgba(15,23,42,.55),rgba(30,41,59,.35))}' +
        '.rd-hero::before{content:"";position:absolute;inset:0 0 auto 0;height:2px;background:linear-gradient(90deg,#22d3ee,#6366f1,#a855f7,transparent)}' +
        '.rd-pulse{width:8px;height:8px;border-radius:50%;background:#34d399;box-shadow:0 0 0 0 rgba(52,211,153,.7);animation:rdPulse 2s infinite;display:inline-block;flex:none}' +
        '@keyframes rdPulse{0%{box-shadow:0 0 0 0 rgba(52,211,153,.65)}70%{box-shadow:0 0 0 7px rgba(52,211,153,0)}100%{box-shadow:0 0 0 0 rgba(52,211,153,0)}}' +
        '.rd-eg-grid{display:grid;grid-template-columns:repeat(7,minmax(0,1fr));gap:8px;margin-top:10px}' +
        '@media(max-width:1180px){.rd-eg-grid{grid-template-columns:repeat(auto-fit,minmax(138px,1fr))}}' +
        '.rd-eg-card{position:relative;overflow:hidden;padding:10px 11px;border-radius:12px;border:1px solid rgba(148,163,184,.16);background:rgba(15,23,42,.38);display:flex;flex-direction:column;gap:5px;transition:transform .16s ease,border-color .16s ease,box-shadow .16s ease;min-width:0}' +
        '.rd-eg-card:hover{transform:translateY(-1px);border-color:rgba(56,189,248,.45);box-shadow:0 6px 20px rgba(2,132,199,.15)}' +
        '.rd-eg-card.is-cn::before{content:"";position:absolute;inset:0 0 auto 0;height:2px;background:linear-gradient(90deg,#22d3ee,#34d399)}' +
        '.rd-eg-card.is-prx::before{content:"";position:absolute;inset:0 0 auto 0;height:2px;background:linear-gradient(90deg,#60a5fa,#a78bfa)}' +
        '.rd-eg-hd{display:flex;align-items:center;justify-content:space-between;gap:4px;min-width:0}' +
        '.rd-eg-t{display:flex;align-items:center;gap:5px;font-size:11.5px;font-weight:700;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}' +
        '.rd-eg-ip{font-size:12.5px;font-weight:700;letter-spacing:-.2px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}' +
        '.rd-eg-ft{display:flex;align-items:center;justify-content:space-between;font-size:10.5px;color:var(--w-muted)}' +
        '.rd-sec-hd{display:flex;align-items:center;justify-content:space-between;margin:9px 0 6px;padding-bottom:4px;border-bottom:1px solid rgba(148,163,184,.12);font-size:11.5px;font-weight:700;letter-spacing:.2px}' +
        '.rd-sec-hd:first-child{margin-top:0}' +
        '.rd-un-grid{display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:7px}' +
        '@media(max-width:1180px){.rd-un-grid{grid-template-columns:repeat(3,minmax(0,1fr))}}' +
        '@media(max-width:860px){.rd-un-grid{grid-template-columns:repeat(2,minmax(0,1fr))}}' +
        '@media(max-width:560px){.rd-un-grid{grid-template-columns:1fr}}' +
        '.rd-un-card{padding:8px 10px;border-radius:10px;border:1px solid rgba(148,163,184,.14);background:rgba(15,23,42,.34);display:flex;flex-direction:column;gap:5px;transition:border-color .15s ease,background .15s ease;min-width:0}' +
        '.rd-un-card:hover{border-color:rgba(96,165,250,.4);background:rgba(30,41,59,.45)}' +
        '.rd-un-top{display:flex;align-items:center;justify-content:space-between;gap:6px;min-width:0}' +
        '.rd-un-title{display:flex;align-items:baseline;gap:5px;min-width:0;overflow:hidden}' +
        '.rd-un-key{font-size:10px;color:var(--w-faint);white-space:nowrap;overflow:hidden;text-overflow:ellipsis}' +
        '.rd-un-bot{display:flex;align-items:center;justify-content:space-between;gap:6px;min-width:0}' +
        '.rd-un-meta{font-size:10.5px;color:var(--w-muted);white-space:nowrap;flex:none;text-align:right}' +
        '.rd-pick-btn{display:inline-flex;align-items:center;gap:3px;max-width:62%;padding:1px 7px;border-radius:999px;font-size:10.5px;cursor:pointer;border:1px solid rgba(96,165,250,.35);background:rgba(59,130,246,.14);color:#93c5fd;transition:all .15s ease}' +
        '.rd-pick-btn:hover{background:rgba(59,130,246,.28);border-color:rgba(147,197,253,.65);color:#fff}' +
        '.rd-mx-cols{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:10px}' +
        '@media(max-width:1080px){.rd-mx-cols{grid-template-columns:1fr}}' +
        '.rd-mx-col{padding:11px 13px;border-radius:12px;border:1px solid rgba(148,163,184,.14);background:rgba(15,23,42,.3);display:flex;flex-direction:column;gap:7px}' +
        '.rd-mx-col-hd{display:flex;align-items:center;justify-content:space-between;padding-bottom:6px;border-bottom:1px solid rgba(148,163,184,.12);margin-bottom:2px}' +
        '.rd-mx-col-t{font-size:12px;font-weight:700;color:var(--w-text)}' +
        '.rd-mx-col-avg{font-size:11px;color:var(--w-muted)}' +
        '.rd-mx-row{display:grid;grid-template-columns:72px minmax(60px,1fr) 52px 96px;align-items:center;gap:8px;padding:4px 0;font-size:12px}' +
        '.rd-mx-name{font-weight:600;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}' +
        '.rd-track{position:relative;height:4px;border-radius:999px;background:rgba(148,163,184,.16);overflow:visible}' +
        '.rd-track-fill{height:100%;border-radius:999px;width:0%;transition:width .35s ease}' +
        '.rd-track-dot{position:absolute;top:50%;width:7px;height:7px;border-radius:50%;transform:translate(-50%,-50%);transition:left .35s ease;opacity:0}' +
        '.rd-mx-ms{text-align:right;font-size:11.5px;font-weight:700;white-space:nowrap}' +
        '.rd-mx-rt{justify-self:end;max-width:96px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-size:10.5px;padding:1px 7px}' +
        /* Radar 2.0: Network X-Ray, EgressLens, Dual-Stack IPv6, IP Quality */
        '.rd-xray{display:grid;grid-template-columns:132px minmax(0,1fr);gap:14px;align-items:center;padding:12px 14px;border-radius:14px;border:1px solid rgba(56,189,248,.24);background:linear-gradient(135deg,rgba(14,165,233,.10),rgba(99,102,241,.08) 55%,rgba(15,23,42,.42));margin-top:10px}' +
        '@media(max-width:720px){.rd-xray{grid-template-columns:1fr}}' +
        '.rd-xray-badge{display:flex;flex-direction:column;align-items:center;justify-content:center;padding:10px 8px;border-radius:12px;background:rgba(15,23,42,.55);border:1px solid rgba(148,163,184,.18);text-align:center}' +
        '.rd-xray-grade{font-size:32px;font-weight:900;line-height:1;letter-spacing:-1px}' +
        '.rd-xray-score{font-size:11px;color:var(--w-muted);margin-top:4px}' +
        '.rd-xray-kpis{display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:8px;margin-bottom:8px}' +
        '@media(max-width:860px){.rd-xray-kpis{grid-template-columns:repeat(2,minmax(0,1fr))}}' +
        '.rd-xray-kpi{padding:7px 10px;border-radius:10px;background:rgba(15,23,42,.42);border:1px solid rgba(148,163,184,.14);min-width:0}' +
        '.rd-xray-kpi-l{font-size:10.5px;color:var(--w-muted)}' +
        '.rd-xray-kpi-v{font-size:13.5px;font-weight:800;margin-top:2px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}' +
        '.rd-xray-findings{display:flex;flex-wrap:wrap;gap:6px}' +
        '.rd-xray-chip{font-size:11px;padding:3px 9px;border-radius:999px;background:rgba(15,23,42,.55);border:1px solid rgba(148,163,184,.2);color:var(--w-text)}' +
        '.rd-lens-grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(240px,1fr));gap:10px;margin-top:8px}' +
        '.rd-lens-card{position:relative;overflow:hidden;padding:11px 13px;border-radius:12px;border:1px solid rgba(148,163,184,.18);background:rgba(15,23,42,.4);display:flex;flex-direction:column;gap:7px;min-width:0}' +
        '.rd-lens-card.is-direct::before{content:"";position:absolute;inset:0 0 auto 0;height:2px;background:linear-gradient(90deg,#22d3ee,#34d399)}' +
        '.rd-lens-card.is-proxy::before{content:"";position:absolute;inset:0 0 auto 0;height:2px;background:linear-gradient(90deg,#60a5fa,#a855f7)}' +
        '.rd-lens-tags{display:flex;flex-wrap:wrap;gap:5px}' +
        '.rd-lens-tag{font-size:10.5px;padding:2px 7px;border-radius:6px;background:rgba(59,130,246,.14);border:1px solid rgba(96,165,250,.28);color:#bfdbfe;white-space:nowrap}' +
        '.rd-lens-card.is-direct .rd-lens-tag{background:rgba(16,185,129,.13);border-color:rgba(52,211,153,.28);color:#a7f3d0}' +
        '.rd-ds-grid{display:grid;grid-template-columns:repeat(4,minmax(0,1fr));gap:8px;margin-top:8px}' +
        '@media(max-width:960px){.rd-ds-grid{grid-template-columns:repeat(2,minmax(0,1fr))}}' +
        '.rd-ds-card{padding:9px 11px;border-radius:10px;border:1px solid rgba(148,163,184,.16);background:rgba(15,23,42,.36);display:flex;flex-direction:column;gap:4px;min-width:0}' +
        '.rd-ipq-grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(290px,1fr));gap:10px;margin-top:8px}' +
        '.rd-ipq-card{padding:12px 14px;border-radius:12px;border:1px solid rgba(148,163,184,.18);background:rgba(15,23,42,.4);display:flex;flex-direction:column;gap:8px;min-width:0}' +
        '.rd-ipq-top{display:flex;align-items:center;justify-content:space-between;gap:10px}' +
        '.rd-ipq-scorebox{display:flex;align-items:baseline;gap:6px;flex:none}' +
        '.rd-ipq-grade{font-size:22px;font-weight:900;line-height:1}' +
        '.rd-ipq-meta{display:flex;flex-wrap:wrap;gap:5px;font-size:10.5px}' +
        '.rd-ipq-ded{font-size:11px;color:#fca5a5;background:rgba(239,68,68,.10);border:1px solid rgba(248,113,113,.22);border-radius:8px;padding:6px 9px;display:flex;flex-direction:column;gap:3px}' +
        '.rd-adv-bar{margin-top:8px;padding:8px 11px;border-radius:10px;background:rgba(251,191,36,.09);border:1px solid rgba(251,191,36,.25);font-size:11.5px;color:#fde68a;display:flex;flex-direction:column;gap:4px}' +
        '.rd-sbx-bar{display:flex;flex-wrap:wrap;align-items:center;gap:8px;margin-top:8px}' +
        '.rd-sbx-tabs{display:inline-flex;border-radius:9px;padding:2px;background:rgba(15,23,42,.55);border:1px solid rgba(148,163,184,.2)}' +
        '.rd-sbx-tab{padding:5px 11px;border-radius:7px;font-size:11.5px;font-weight:700;cursor:pointer;border:none;background:transparent;color:var(--w-muted);transition:all .15s ease}' +
        '.rd-sbx-tab.on{background:rgba(56,189,248,.18);color:#7dd3fc;box-shadow:0 1px 4px rgba(0,0,0,.25)}' +
        '.rd-sbx-banner{margin-top:10px;padding:12px 14px;border-radius:12px;border:1px solid rgba(56,189,248,.28);background:linear-gradient(135deg,rgba(14,165,233,.10),rgba(15,23,42,.5));display:flex;flex-direction:column;gap:8px}' +
        '.rd-doc-grid{display:grid;grid-template-columns:repeat(auto-fill,minmax(260px,1fr));gap:10px;margin-top:10px}' +
        '@media(max-width:640px){.rd-doc-grid{grid-template-columns:1fr}.rd-sbx-bar{flex-direction:column;align-items:stretch}.rd-sbx-bar>*{width:100%!important;min-width:0!important}}' +
        '.rd-doc-item{padding:10px 12px;border-radius:10px;border:1px solid rgba(148,163,184,.18);background:rgba(15,23,42,.42);display:flex;flex-direction:column;gap:5px}' +
        '.rd-doc-item.warn{border-color:rgba(251,191,36,.38);background:rgba(251,191,36,.06)}' +
        '.rd-doc-item.error{border-color:rgba(248,113,113,.45);background:rgba(248,113,113,.07)}' +
        '.rd-tr-steps{display:flex;flex-direction:column;gap:8px;margin-top:10px}' +
        '.rd-tr-step{padding:10px 12px;border-radius:10px;border-left:3px solid #38bdf8;background:rgba(15,23,42,.45);display:flex;align-items:flex-start;justify-content:space-between;gap:10px}' +
        '.rd-tr-step.ok{border-left-color:#34d399}.rd-tr-step.warn{border-left-color:#fbbf24}.rd-tr-step.error{border-left-color:#f87171}.rd-tr-step.skip{border-left-color:#64748b}';
      document.head.appendChild(stEl);
    }

    root.innerHTML =
      '<div class="rd-wrap">' +
        '<div class="wis-card rd-hero">' +
          '<div class="wis-card-hd" style="margin-bottom:2px">' +
            '<div style="display:flex;align-items:center;gap:10px">' +
              '<span class="rd-pulse"></span>' +
              '<div><div class="wis-card-t" style="font-size:15px">📡 分流雷达 2.0 · 全链路出口、纯净度与解锁 X 光体检</div><div class="wis-muted" style="font-size:11.5px">Network X-Ray 综合评级 · 单节点沙盒验货 · EgressLens 出口照妖镜 · IPv4/IPv6 双栈核验 · 免 Key IP 纯净度</div></div>' +
            '</div>' +
            '<button type="button" class="wis-btn sm pri" id="radar-run-all">⚡ 一键全量体检</button>' +
          '</div>' +
          '<div id="radar-xray" class="rd-xray">' +
            '<div class="rd-xray-badge"><div class="rd-xray-grade wis-mono" id="rd-xray-grade" style="color:var(--w-acc)">--</div><div class="rd-xray-score wis-mono" id="rd-xray-score">体检汇总中…</div></div>' +
            '<div style="min-width:0">' +
              '<div class="rd-xray-kpis">' +
                '<div class="rd-xray-kpi"><div class="rd-xray-kpi-l">IP 纯净度均分</div><div class="rd-xray-kpi-v wis-mono" id="rd-xk-ipq">--</div></div>' +
                '<div class="rd-xray-kpi"><div class="rd-xray-kpi-l">AI / 流媒体解锁</div><div class="rd-xray-kpi-v wis-mono" id="rd-xk-unlock">--</div></div>' +
                '<div class="rd-xray-kpi"><div class="rd-xray-kpi-l">IPv4/IPv6 双栈</div><div class="rd-xray-kpi-v wis-mono" id="rd-xk-ds">--</div></div>' +
                '<div class="rd-xray-kpi"><div class="rd-xray-kpi-l">活跃出口 / 均值</div><div class="rd-xray-kpi-v wis-mono" id="rd-xk-route">--</div></div>' +
              '</div>' +
              '<div class="rd-xray-findings" id="rd-xray-findings"><span class="rd-xray-chip">正在并发采集全链路体检指标…</span></div>' +
            '</div>' +
          '</div>' +
          '<div id="radar-egress" class="rd-eg-grid"><div class="wis-muted" style="grid-column:1/-1;font-size:12px">并发探测多出口中…</div></div>' +
        '</div>' +
        '<div class="wis-card" style="border-color:rgba(52,211,153,.3)">' +
          '<div class="wis-card-hd" style="margin-bottom:4px;flex-wrap:wrap;gap:8px">' +
            '<div><div class="wis-card-t">🩺 网络医生 · 11 项全链路体检与自愈</div><div class="wis-muted" style="font-size:11.5px">并发检查核心进程、出口 NAT、MosDNS 国内外分流、DNS 泄漏检测、Fake-IP/IPv6、内核调优、默认出口节点、主路由、TLS 证书、磁盘内存与安全备份基线</div></div>' +
            '<div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap">' +
              '<span class="wis-pill wis-mono" id="rd-doc-badge" style="font-size:11.5px">待体检</span>' +
              '<button type="button" class="wis-btn sm" id="rd-doc-copy" style="display:none">📋 复制报告</button>' +
              '<button type="button" class="wis-btn sm" id="rd-doc-fix-all" style="display:none;border-color:rgba(251,191,36,.5);color:#fbbf24">🛠️ 一键安全修复</button>' +
              '<button type="button" class="wis-btn sm pri" id="rd-doc-run">🩺 运行 11 项体检</button>' +
            '</div>' +
          '</div>' +
          '<div id="rd-doc-out"><div class="wis-muted" style="font-size:12px">正在自动执行全屋网关 11 项深度诊断…</div></div>' +
        '</div>' +
        '<div class="wis-card" style="border-color:rgba(56,189,248,.3)">' +
          '<div class="wis-card-hd" style="margin-bottom:4px;flex-wrap:wrap;gap:8px">' +
            '<div><div class="wis-card-t">🧭 全链路流量追踪 (Traffic Trace)</div><div class="wis-muted" style="font-size:11.5px">输入任意域名或 IP，逐层穿透展示：设备策略 → MosDNS 解析 → 代理规则命中 → 策略组/落地节点 → HTTPS 端到端实测</div></div>' +
            '<div style="display:flex;gap:6px;flex-wrap:wrap">' +
              '<button type="button" class="wis-btn sm" data-tr-quick="www.youtube.com">YouTube</button>' +
              '<button type="button" class="wis-btn sm" data-tr-quick="chatgpt.com">ChatGPT</button>' +
              '<button type="button" class="wis-btn sm" data-tr-quick="www.baidu.com">百度(直连)</button>' +
            '</div>' +
          '</div>' +
          '<div class="rd-sbx-bar">' +
            '<input type="text" id="rd-tr-target" class="wis-inp wis-mono" placeholder="输入域名、URL 或 IP（如 www.youtube.com）" style="flex:2;min-width:220px;height:34px;font-size:12px;box-sizing:border-box">' +
            '<input type="text" id="rd-tr-cip" class="wis-inp wis-mono" placeholder="可选：内网设备 IP（查分组策略）" style="flex:1;min-width:160px;height:34px;font-size:12px;box-sizing:border-box">' +
            '<button type="button" class="wis-btn sm pri" id="rd-tr-run" style="height:34px;padding:0 16px;flex:none">🔍 追踪链路</button>' +
          '</div>' +
          '<div id="rd-tr-out"></div>' +
        '</div>' +
        '<div class="wis-card" style="border-color:rgba(99,102,241,.28)">' +
          '<div class="wis-card-hd" style="margin-bottom:2px;flex-wrap:wrap;gap:8px">' +
            '<div><div class="wis-card-t">🧪 单节点全项沙盒验货台（零打扰现网）</div><div class="wis-muted" style="font-size:11.5px">拉起独立瞬时沙盒进程直出物理网卡，不影响全屋在线连接；支持检测网关已有节点或粘贴新节点链接先验货（AI + 流媒体 29 项 + IP 纯净度）</div></div>' +
            '<div class="rd-sbx-tabs">' +
              '<button type="button" class="rd-sbx-tab on" id="rd-sbx-tab-ex">📡 选网关已有节点</button>' +
              '<button type="button" class="rd-sbx-tab" id="rd-sbx-tab-raw">🔗 粘贴新节点链接</button>' +
            '</div>' +
          '</div>' +
          '<div class="rd-sbx-bar">' +
            '<select id="rd-sbx-sel" class="wis-sel" style="flex:1;min-width:220px;height:34px;box-sizing:border-box"><option value="">正在加载节点列表…</option></select>' +
            '<input type="text" id="rd-sbx-raw" class="wis-inp wis-mono" placeholder="粘贴 vless:// trojan:// ss:// vmess:// hysteria2:// tuic:// socks5:// 或 Clash YAML 节点…" style="display:none;flex:1;min-width:240px;height:34px;font-size:12px;box-sizing:border-box">' +
            '<button type="button" class="wis-btn sm" id="rd-sbx-save" style="display:none;height:34px;padding:0 12px;flex:none" title="校验并直接导入到自建单节点库">➕ 一键入库</button>' +
            '<button type="button" class="wis-btn sm pri" id="rd-sbx-run" style="height:34px;padding:0 16px;flex:none">🚀 开始全项沙盒验货</button>' +
          '</div>' +
          '<div id="rd-sbx-out"></div>' +
        '</div>' +
        '<div class="wis-card">' +
          '<div class="wis-card-hd" style="margin-bottom:4px">' +
            '<div><div class="wis-card-t">🔍 出口照妖镜 (EgressLens) &amp; IPv4/IPv6 双栈核验</div><div class="wis-muted" style="font-size:11.5px">并发探测 12 路业务与单栈接口，按真实出口 IP 自动归组，一眼看穿 AI 独立分流与 IPv6 泄漏</div></div>' +
            '<div style="display:flex;align-items:center;gap:8px"><span class="wis-pill wis-mono" id="radar-lens-ts" style="font-size:11px">--</span><button type="button" class="wis-btn sm" id="radar-lens-btn">↻ 重测出口</button></div>' +
          '</div>' +
          '<div id="radar-dualstack"></div>' +
          '<div id="radar-lens" class="rd-lens-grid"><div class="wis-muted" style="font-size:12px">并发探测多业务真实出口中…</div></div>' +
        '</div>' +
        '<div class="wis-card">' +
          '<div class="wis-card-hd" style="margin-bottom:4px;flex-wrap:wrap;gap:8px">' +
            '<div><div class="wis-card-t">🛡️ 出口 IP 纯净度与原生体检 (免 Key 多源评分)</div><div class="wis-muted" style="font-size:11.5px">综合 RDAP 官方注册国（原生/广播）· ipwho.is ASN · Shodan InternetDB 开放端口与风险标签 · DNSBL 黑名单</div></div>' +
            '<div style="display:flex;align-items:center;gap:6px"><input type="text" id="radar-ipq-input" class="wis-inp wis-mono" placeholder="输入任意 IP 体检…" style="width:170px;height:28px;font-size:11.5px;box-sizing:border-box"><button type="button" class="wis-btn sm" id="radar-ipq-btn">🔎 检测 IP</button></div>' +
          '</div>' +
          '<div id="radar-ipq" class="rd-ipq-grid"><div class="wis-muted" style="font-size:12px">等待出口照妖镜发现活跃代理 IP 后自动体检…</div></div>' +
        '</div>' +
        '<div class="wis-card">' +
          '<div class="wis-card-hd" style="margin-bottom:4px">' +
            '<div class="wis-card-t">🔓 AI 与流媒体真解锁矩阵</div>' +
            '<div style="display:flex;align-items:center;gap:10px"><span class="wis-muted" style="font-size:11.5px">点击节点胶囊可直接切换并同步分流规则</span><span class="wis-pill wis-mono" id="radar-unlock-ts" style="font-size:11px">--</span></div>' +
          '</div>' +
          '<div id="radar-unlock"><div class="wis-muted" style="font-size:12px">检测中…</div></div>' +
        '</div>' +
      '</div>';

    var xrayState = { ipqAvg: null, unlockOk: null, unlockTotal: null, dsScore: null, ipv6Leak: false, exitCnt: null, avgLatency: null, findings: [] };

    function updateXRay() {
      var gradeEl = document.getElementById('rd-xray-grade');
      var scoreEl = document.getElementById('rd-xray-score');
      var kIpq = document.getElementById('rd-xk-ipq');
      var kUn = document.getElementById('rd-xk-unlock');
      var kDs = document.getElementById('rd-xk-ds');
      var kRt = document.getElementById('rd-xk-route');
      var fBox = document.getElementById('rd-xray-findings');
      if (!gradeEl) return;

      var parts = [];
      if (xrayState.ipqAvg !== null) {
        parts.push({ w: 30, v: xrayState.ipqAvg });
        if (kIpq) {
          kIpq.textContent = xrayState.ipqAvg + ' / 100';
          kIpq.style.color = xrayState.ipqAvg >= 80 ? '#34d399' : (xrayState.ipqAvg >= 60 ? '#fbbf24' : '#f87171');
        }
      }
      if (xrayState.unlockTotal > 0) {
        var uPct = Math.round((xrayState.unlockOk / xrayState.unlockTotal) * 100);
        parts.push({ w: 30, v: uPct });
        if (kUn) {
          kUn.textContent = xrayState.unlockOk + ' / ' + xrayState.unlockTotal + ' (' + uPct + '%)';
          kUn.style.color = uPct >= 75 ? '#34d399' : (uPct >= 50 ? '#fbbf24' : '#f87171');
        }
      }
      if (xrayState.dsScore !== null) {
        var dsPct = xrayState.ipv6Leak ? 20 : Math.round((xrayState.dsScore / 10) * 100);
        parts.push({ w: 20, v: dsPct });
        if (kDs) {
          kDs.textContent = xrayState.ipv6Leak ? '⚠️ IPv6 泄漏' : (xrayState.dsScore + ' / 10 分');
          kDs.style.color = xrayState.ipv6Leak ? '#f87171' : (xrayState.dsScore >= 8 ? '#34d399' : '#fbbf24');
        }
      }
      if (xrayState.avgLatency !== null) {
        var rtScore = Math.max(40, 100 - (xrayState.avgLatency > 450 ? 25 : (xrayState.avgLatency > 250 ? 10 : 0)));
        parts.push({ w: 20, v: rtScore });
        if (kRt) {
          kRt.textContent = (xrayState.exitCnt || 0) + ' 条出口 · ' + xrayState.avgLatency + 'ms';
          kRt.style.color = xrayState.avgLatency < 260 ? '#34d399' : '#fbbf24';
        }
      }

      if (parts.length > 0) {
        var wSum = parts.reduce(function (a, b) { return a + b.w; }, 0);
        var tot = Math.round(parts.reduce(function (a, b) { return a + b.v * b.w; }, 0) / wSum);
        var g = tot >= 92 ? 'A+' : (tot >= 84 ? 'A' : (tot >= 72 ? 'B' : (tot >= 58 ? 'C' : (tot >= 40 ? 'D' : 'F'))));
        var col = tot >= 84 ? '#34d399' : (tot >= 70 ? '#38bdf8' : (tot >= 55 ? '#fbbf24' : '#f87171'));
        gradeEl.textContent = g;
        gradeEl.style.color = col;
        if (scoreEl) scoreEl.textContent = '综合 ' + tot + ' / 100';
      }

      var chips = xrayState.findings.slice();
      if (fBox && chips.length) {
        fBox.innerHTML = chips.slice(0, 4).map(function (c) {
          var isWarn = c.indexOf('⚠️') >= 0;
          return '<span class="rd-xray-chip" style="' + (isWarn ? 'border-color:rgba(248,113,113,.45);color:#fca5a5;background:rgba(239,68,68,.12)' : '') + '">' + esc(c) + '</span>';
        }).join('');
      }
    }

    async function runIPQuality(ips) {
      var box = document.getElementById('radar-ipq');
      if (!box) return;
      var list = (ips || []).filter(Boolean);
      if (!list.length) {
        box.innerHTML = '<div class="wis-muted" style="font-size:12px">未发现可体检的活跃代理 IP，可在右上角手动输入任意 IP 检测。</div>';
        return;
      }
      box.innerHTML = '<div class="wis-muted" style="font-size:12px">正在并发查询 RDAP / ipwho.is / Shodan InternetDB / DNSBL（' + esc(list.join(', ')) + '）…</div>';
      try {
        var r = await api('/diag/ip-quality?ips=' + encodeURIComponent(list.join(',')));
        var items = (r && r.items) || [];
        var validScores = items.filter(function (x) { return x.ok; }).map(function (x) { return x.score; });
        if (validScores.length) {
          xrayState.ipqAvg = Math.round(validScores.reduce(function (a, b) { return a + b; }, 0) / validScores.length);
          updateXRay();
        }
        box.innerHTML = items.map(function (it) {
          if (!it.ok) {
            return '<div class="rd-ipq-card"><div class="rd-ipq-top"><b class="wis-mono">' + esc(it.ip) + '</b><span class="wis-pill bad">查询失败</span></div><div class="wis-muted" style="font-size:11.5px">' + esc(it.error || '情报源超时') + '</div></div>';
          }
          var col = it.score >= 85 ? '#34d399' : (it.score >= 70 ? '#38bdf8' : (it.score >= 50 ? '#fbbf24' : '#f87171'));
          var isNative = (it.origin_type || '').indexOf('原生') >= 0;
          var isRes = (it.ip_type || '').indexOf('住宅') >= 0;
          var locText = [it.geo_country, it.geo_city].filter(Boolean).join(' · ');
          var portsStr = (it.open_ports && it.open_ports.length) ? ('开放端口: ' + it.open_ports.slice(0, 8).join(', ') + (it.open_ports.length > 8 ? '…' : '')) : 'Shodan 0 高危暴露端口';
          var dnsblPill = (it.dnsbl_hits && it.dnsbl_hits.length)
            ? '<span class="wis-pill bad">黑名单命中 ' + it.dnsbl_hits.length + '</span>'
            : '<span class="wis-pill ok">DNSBL 0 命中</span>';
          var dedHtml = (it.deductions && it.deductions.length)
            ? '<div class="rd-ipq-ded">' + it.deductions.map(function (d) { return '<div>• ' + esc(d.reason) + ' <b class="wis-mono">(-' + d.points + ')</b></div>'; }).join('') + '</div>'
            : '<div style="font-size:11px;color:#6ee7b7">✓ 全维度 0 扣分项</div>';
          return '<div class="rd-ipq-card">' +
            '<div class="rd-ipq-top">' +
              '<div style="min-width:0"><div class="wis-mono" style="font-size:13.5px;font-weight:800;white-space:nowrap;overflow:hidden;text-overflow:ellipsis">' + esc(it.ip) + '</div><div class="wis-muted" style="font-size:11px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis">' + esc([it.asn, it.org || it.isp, locText].filter(Boolean).join(' · ')) + '</div></div>' +
              '<div class="rd-ipq-scorebox"><span class="rd-ipq-grade wis-mono" style="color:' + col + '">' + esc(it.grade) + '</span><span class="wis-mono" style="font-size:12px;color:var(--w-muted)">' + it.score + '/100</span></div>' +
            '</div>' +
            '<div class="rd-ipq-meta">' +
              '<span class="wis-pill ' + (isNative ? 'ok' : 'warn') + '">' + esc(it.origin_type || '未知来源') + '</span>' +
              '<span class="wis-pill ' + (isRes ? 'ok' : 'acc') + '">' + esc(it.ip_type || '未知类型') + '</span>' +
              dnsblPill +
              ((it.shodan_tags && it.shodan_tags.length) ? '<span class="wis-pill warn">标签: ' + esc(it.shodan_tags.join(',')) + '</span>' : '') +
            '</div>' +
            '<div class="wis-muted" style="font-size:11px">' + esc(it.verdict) + ' · ' + esc(portsStr) + '</div>' +
            dedHtml +
          '</div>';
        }).join('');
      } catch (e) {
        box.innerHTML = '<div class="wis-muted" style="color:var(--w-bad)">IP 纯净度查询失败：' + esc(e.message) + '</div>';
      }
    }

    async function runEgressLens() {
      var dsBox = document.getElementById('radar-dualstack');
      var box = document.getElementById('radar-lens');
      var ts = document.getElementById('radar-lens-ts');
      if (!box) return;
      box.innerHTML = '<div class="wis-muted" style="font-size:12px">并发探测 12 路业务与 IPv4/IPv6 单栈出口中…</div>';
      try {
        var r = await api('/diag/egress-lens');
        if (ts) ts.textContent = '更新 ' + (r.checked_at || '--');
        var ds = r.dual_stack || {};
        // If gateway container only has ULA (no public IPv6 GUA), fallback-probe client's real domestic IPv6 from browser
        if (!ds.cn_v6_ok) {
          try {
            var t0v6 = performance.now();
            var ctrl6 = typeof AbortController !== 'undefined' ? new AbortController() : null;
            var tm6 = setTimeout(function () { if (ctrl6) ctrl6.abort(); }, 3500);
            var rv6 = await fetch('https://ipv6.ddnspod.com', { cache: 'no-store', signal: ctrl6 ? ctrl6.signal : undefined });
            clearTimeout(tm6);
            if (rv6 && rv6.ok) {
              var ip6 = (await rv6.text()).trim();
              if (ip6 && ip6.indexOf(':') > 0) {
                ds.cn_v6_ok = true;
                ds.cn_v6_ip = ip6;
                ds.cn_v6_ms = Math.round(performance.now() - t0v6);
                if (ds.proxy_v6_ok && ds.proxy_v6_ip && ip6.split(':').slice(0, 3).join(':') === ds.proxy_v6_ip.split(':').slice(0, 3).join(':')) {
                  ds.ipv6_leak = true;
                  ds.summary = '检测到境外 IPv6 与本机国内宽带同前缀（存在 IPv6 直出泄漏风险）';
                } else {
                  ds.score = Math.min(10, (ds.score || 0) + 2);
                  if (ds.cn_v4_ok && ds.proxy_v4_ok && ds.proxy_v6_ok) {
                    ds.summary = '国内外 IPv4 + IPv6 全双栈就绪（本机端直测验证），0 泄漏';
                  }
                }
              }
            }
          } catch (e) {}
        }
        xrayState.dsScore = typeof ds.score === 'number' ? ds.score : null;
        xrayState.ipv6Leak = !!ds.ipv6_leak;
        xrayState.findings = (r.findings || []).slice();
        updateXRay();

        if (dsBox) {
          var dsItems = [
            { t: '国内直连 IPv4', ok: ds.cn_v4_ok, ip: ds.cn_v4_ip, ms: ds.cn_v4_ms, cls: 'ok' },
            { t: '国内直连 IPv6', ok: ds.cn_v6_ok, ip: ds.cn_v6_ip, ms: ds.cn_v6_ms, cls: 'ok' },
            { t: '境外代理 IPv4', ok: ds.proxy_v4_ok, ip: ds.proxy_v4_ip, ms: ds.proxy_v4_ms, cls: 'acc' },
            { t: '境外代理 IPv6', ok: ds.proxy_v6_ok, ip: ds.proxy_v6_ip, ms: ds.proxy_v6_ms, cls: ds.ipv6_leak ? 'bad' : 'acc', leak: ds.ipv6_leak }
          ];
          dsBox.innerHTML =
            '<div class="rd-ds-grid">' + dsItems.map(function (d) {
              var pill = d.leak ? '<span class="wis-pill bad">⚠️ 泄漏</span>' : (d.ok ? '<span class="wis-pill ' + d.cls + '">正常</span>' : '<span class="wis-pill">未通</span>');
              return '<div class="rd-ds-card">' +
                '<div style="display:flex;align-items:center;justify-content:space-between;gap:6px"><span style="font-size:11.5px;font-weight:700">' + esc(d.t) + '</span>' + pill + '</div>' +
                '<div class="wis-mono" style="font-size:11.5px;font-weight:600;white-space:nowrap;overflow:hidden;text-overflow:ellipsis" title="' + esc(d.ip || '') + '">' + esc(d.ip || '--') + '</div>' +
                '<div class="wis-muted wis-mono" style="font-size:10.5px">' + (d.ok ? ((d.ms || 0) + ' ms') : '无响应或未启用') + '</div>' +
              '</div>';
            }).join('') + '</div>' +
            '<div class="wis-muted" style="font-size:11.5px;margin-top:6px">🧬 双栈综合评估（<b class="wis-mono">' + (ds.score || 0) + '/10</b>）：' + esc(ds.summary || '') + '</div>';
        }

        var groups = (r && r.groups) || [];
        if (groups.length) {
          xrayState.exitCnt = groups.length;
          var validMs = groups.map(function (g) { return Number(g.avg_ms || 0); }).filter(function (n) { return n > 0; });
          if (validMs.length) {
            xrayState.avgLatency = Math.round(validMs.reduce(function (a, b) { return a + b; }, 0) / validMs.length);
          }
          updateXRay();
        }
        if (!groups.length) {
          box.innerHTML = '<div class="wis-muted" style="font-size:12px">未探测到有效出口</div>';
        } else {
          box.innerHTML = groups.map(function (g) {
            var isDir = g.kind === 'direct';
            return '<div class="rd-lens-card ' + (isDir ? 'is-direct' : 'is-proxy') + '">' +
              '<div style="display:flex;align-items:center;justify-content:space-between;gap:6px">' +
                '<span style="font-size:12.5px;font-weight:800">' + esc(g.label) + '</span>' +
                '<div style="display:flex;gap:4px;align-items:center">' +
                  '<span class="wis-pill ' + (isDir ? 'ok' : 'acc') + ' wis-mono" style="font-size:10px;padding:1px 6px">' + esc((g.stack || 'v4').toUpperCase()) + '</span>' +
                  (g.loc ? '<span class="wis-pill wis-mono" style="font-size:10px;padding:1px 6px">' + esc([g.loc, g.colo].filter(Boolean).join('·')) + '</span>' : '') +
                '</div>' +
              '</div>' +
              '<div class="wis-mono" style="font-size:13px;font-weight:700;white-space:nowrap;overflow:hidden;text-overflow:ellipsis" title="' + esc(g.ip) + '">' + esc(g.ip) + '</div>' +
              '<div class="rd-lens-tags">' + (g.services || []).map(function (s) { return '<span class="rd-lens-tag">' + esc(s) + '</span>'; }).join('') + '</div>' +
              '<div class="wis-muted wis-mono" style="font-size:10.5px;display:flex;justify-content:space-between"><span>承接 ' + (g.services || []).length + ' 项探测</span><span>均值 ' + (g.avg_ms || 0) + ' ms</span></div>' +
            '</div>';
          }).join('');
        }

        // Automatically run IP Quality on discovered proxy exit IPs
        var pIPs = (r && r.proxy_ips) || [];
        if (pIPs.length) {
          runIPQuality(pIPs);
        }
      } catch (e) {
        box.innerHTML = '<div class="wis-muted" style="color:var(--w-bad)">出口照妖镜探测失败：' + esc(e.message) + '</div>';
      }
    }

    async function runEgress() {
      var box = document.getElementById('radar-egress');
      if (!box) return;
      box.innerHTML = '<div class="wis-muted" style="grid-column:1/-1;font-size:12px">并发探测 ROS 多线与代理出口中…</div>';
      try {
        var r = await api('/diag/egress');
        var list = (r && r.egress) || [];
        var shortMap = {
          cn_cmcc: '移动目标', cn_cu: '联通目标', cn_ct: '电信目标', cn_other: '其他目标',
          cn_ipip: '国内直连', proxy_default: '代理 (CF)', ai_chatgpt: 'ChatGPT', ai_claude: 'Claude'
        };
        box.innerHTML = list.map(function (it) {
          var isCN = it.mode === 'direct';
          var title = shortMap[it.id] || it.label;
          var dot = '<span class="wis-dot' + (it.ok ? '' : ' bad') + '" style="flex:none"></span>';
          var tag = it.colo ? '<span class="wis-pill ' + (isCN ? 'ok' : 'acc') + ' wis-mono" style="font-size:10px;padding:1px 6px;flex:none">' + esc(it.colo) + '</span>' : (it.loc ? '<span class="wis-pill wis-mono" style="font-size:10px;padding:1px 6px;flex:none">' + esc(it.loc) + '</span>' : '');
          var tip = [it.label, it.ip, it.isp, it.loc, it.colo, it.error].filter(Boolean).join(' · ');
          return '<div class="rd-eg-card ' + (isCN ? 'is-cn' : 'is-prx') + '" title="' + esc(tip) + '">' +
            '<div class="rd-eg-hd"><span class="rd-eg-t">' + dot + esc(title) + '</span>' + tag + '</div>' +
            '<div class="rd-eg-ip wis-mono">' + esc(it.ip || it.error || '--') + '</div>' +
            '<div class="rd-eg-ft"><span class="wis-mono">' + (it.latency_ms || 0) + 'ms</span><span class="wis-mono">' + esc(it.loc || '') + '</span></div>' +
          '</div>';
        }).join('');
      } catch (e) { box.innerHTML = '<div class="wis-muted" style="grid-column:1/-1;color:var(--w-bad)">出口探测失败：' + esc(e.message) + '</div>'; }
    }

    async function runUnlock() {
      var box = document.getElementById('radar-unlock');
      var ts = document.getElementById('radar-unlock-ts');
      if (!box) return;
      box.innerHTML = '<div class="wis-muted" style="font-size:12px">正在经代理并发真测 16 项服务响应体…</div>';
      try {
        var r = await api('/diag/unlock');
        if (ts) ts.textContent = '更新 ' + (r.checked_at || '--');
        var items = (r && r.items) || [];
        var stMap = {
          unlocked: ['ok', '已解锁'],
          originals_only: ['warn', '仅自制剧'],
          blocked: ['bad', '受限'],
          error: ['bad', '异常']
        };
        var groups = [
          { key: 'ai', title: '🤖 AI 服务' },
          { key: 'video', title: '🎬 国际流媒体与音乐' },
          { key: 'local', title: '🌏 港台日区域流媒体' },
          { key: 'social', title: '🌐 社交、开发与核心规则集' }
        ];
        var html = '';
        groups.forEach(function (g) {
          var sub = [];
          items.forEach(function (it, idx) { if (it.category === g.key) sub.push({ it: it, idx: idx }); });
          if (!sub.length) return;
          var okCnt = sub.filter(function (x) { return x.it.status === 'unlocked'; }).length;
          html += '<div class="rd-sec-hd"><span>' + g.title + '</span><span class="wis-muted wis-mono" style="font-weight:500">' + okCnt + ' / ' + sub.length + ' 已解锁</span></div>';
          html += '<div class="rd-un-grid">' + sub.map(function (entry) {
            var it = entry.it, idx = entry.idx;
            var st = stMap[it.status] || ['', it.status];
            var meta = [it.region, it.colo, it.latency_ms ? (it.latency_ms + 'ms') : ''].filter(Boolean).join('·');
            var tip = [it.name, it.rule_key ? ('规则集: ' + it.rule_key) : '', it.detail, it.rule_target ? ('当前策略: ' + it.rule_target) : ''].filter(Boolean).join(' | ');
            return '<div class="rd-un-card" title="' + esc(tip) + '">' +
              '<div class="rd-un-top">' +
                '<div class="rd-un-title"><b style="font-size:12px;white-space:nowrap">' + esc(it.name) + '</b>' + (it.rule_key ? '<span class="rd-un-key wis-mono">' + esc(it.rule_key) + '</span>' : '') + '</div>' +
                '<span class="wis-pill ' + st[0] + '" style="flex:none;font-size:10px;padding:1px 6px">' + st[1] + '</span>' +
              '</div>' +
              '<div class="rd-un-bot">' +
                (it.leaf_node ? '<button type="button" class="rd-pick-btn wis-mono" data-radar-pick="' + idx + '" title="点击切换「' + esc(it.rule_key || it.name) + '」分流规则"><span style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap">↳ ' + esc(it.leaf_node) + '</span><span>▾</span></button>' : '<span></span>') +
                '<span class="rd-un-meta wis-mono">' + esc(meta) + '</span>' +
              '</div>' +
            '</div>';
          }).join('') + '</div>';
        });
        var totalUnlockable = items.length;
        var okUnlockable = items.filter(function (x) { return x.status === 'unlocked'; }).length;
        xrayState.unlockOk = okUnlockable;
        xrayState.unlockTotal = totalUnlockable;
        updateXRay();
        var blockedItems = items.filter(function (x) { return x.status === 'blocked' || x.status === 'originals_only'; });
        if (blockedItems.length) {
          html += '<div class="rd-adv-bar"><div><b>💡 智能路由建议（' + blockedItems.length + ' 项受限或仅自制剧）</b>：点击对应卡片左下角蓝色节点胶囊，即可一键将规则切往其他地区节点（如 🇸🇬 新加坡 / 🇯🇵 日本 / 🇹🇼 台湾 / 🇺🇸 美国）并自动重测。</div>' +
            '<div style="font-size:11px;opacity:.9">待优化项：' + blockedItems.slice(0, 6).map(function (b) { return esc(b.name + (b.region ? ('(' + b.region + ')') : '')); }).join(' · ') + (blockedItems.length > 6 ? ' 等' : '') + '</div></div>';
        }
        box.innerHTML = html;
        box.querySelectorAll('[data-radar-pick]').forEach(function (btn) {
          btn.onclick = function () {
            var item = items[Number(btn.getAttribute('data-radar-pick'))];
            if (item) openRadarRuleSwitchModal(item);
          };
        });
      } catch (e) { box.innerHTML = '<div class="wis-muted" style="color:var(--w-bad)">解锁检测失败：' + esc(e.message) + '</div>'; }
    }

    async function openRadarRuleSwitchModal(item) {
      try {
        var res = await Promise.all([api('/proxies'), api('/rules/managed')]);
        var liveProxies = (res[0] && res[0].proxies) || {};
        var managedItems = ((res[1] && res[1].items) || []).slice();
        var presets = (res[1] && res[1].presets) || [];
        var rulesRevision = (res[1] && res[1].revision) || '';

        var dynGroups = [];
        ['🚀 默认代理', '🇯🇵 日本节点', '🇭🇰 香港节点', '🇸🇬 新加坡节点', '🇹🇼 台湾节点', '🇺🇸 美国节点'].forEach(function (k) { if (liveProxies[k]) dynGroups.push(k); });
        Object.keys(liveProxies).forEach(function (k) { if (isGroupType(liveProxies[k].type) && !isHiddenInternalGroup(k, liveProxies[k]) && k !== 'GLOBAL' && k !== '🐟 漏网之鱼' && dynGroups.indexOf(k) === -1) dynGroups.push(k); });
        var builtInSet = { DIRECT: true, REJECT: true, 'REJECT-DROP': true, COMPATIBLE: true, PASS: true, GLOBAL: true };
        var dynNodes = Object.keys(liveProxies).filter(function (k) { var p = liveProxies[k]; return p && !isGroupType(p.type) && !builtInSet[k]; }).sort();

        var curTarget = item.rule_target || '🚀 默认代理';
        var optHtml =
          '<optgroup label="策略组">' + dynGroups.map(function (g) { return '<option value="' + esc(g) + '" ' + (curTarget === g ? 'selected' : '') + '>' + esc(fmtTarget(g)) + '</option>'; }).join('') + '</optgroup>' +
          '<optgroup label="基础动作"><option value="DIRECT" ' + (curTarget === 'DIRECT' ? 'selected' : '') + '>国内直连</option></optgroup>' +
          '<optgroup label="指定单节点 (' + dynNodes.length + ')">' + dynNodes.map(function (n) {
            var p = liveProxies[n] || {};
            var ms = (Array.isArray(p.history) && p.history.length) ? Number(p.history[p.history.length - 1].delay || 0) : 0;
            var extra = [p.type || '', ms > 0 ? (ms + 'ms') : ''].filter(Boolean).join(' · ');
            return '<option value="' + esc(n) + '" ' + (curTarget === n ? 'selected' : '') + '>' + esc(n + (extra ? (' (' + extra + ')') : '')) + '</option>';
          }).join('') + '</optgroup>';

        var wrap = document.createElement('div');
        wrap.style.cssText = 'position:fixed;inset:0;z-index:99998;background:rgba(8,12,24,.72);backdrop-filter:blur(8px);display:flex;align-items:center;justify-content:center;padding:16px';
        wrap.innerHTML =
          '<div style="width:100%;max-width:380px;background:#111827;border:1px solid rgba(148,163,184,.28);border-radius:16px;padding:20px;color:#e5e7eb;box-shadow:0 24px 64px rgba(0,0,0,.55)">' +
            '<div style="font-size:15px;font-weight:700;margin-bottom:6px">切换「' + esc(item.name) + '」出口</div>' +
            '<div style="font-size:12px;color:#94a3b8;margin-bottom:14px">将自动更新（或新增启用）对应分流规则并热重载内核，保存后自动重测解锁状态。</div>' +
            '<select id="radar-sw-sel" class="wis-sel" style="width:100%;margin-bottom:14px">' + optHtml + '</select>' +
            '<div style="display:flex;gap:8px;justify-content:flex-end">' +
              '<button type="button" id="radar-sw-cancel" class="wis-btn sm">取消</button>' +
              '<button type="button" id="radar-sw-ok" class="wis-btn sm pri">同步到分流规则并重测</button>' +
            '</div>' +
          '</div>';
        document.body.appendChild(wrap);
        function close() { if (wrap.parentNode) wrap.parentNode.removeChild(wrap); }
        document.getElementById('radar-sw-cancel').onclick = close;
        wrap.onclick = function (e) { if (e.target === wrap) close(); };
        document.getElementById('radar-sw-ok').onclick = async function () {
          var newTgt = document.getElementById('radar-sw-sel').value;
          var btn = document.getElementById('radar-sw-ok');
          btn.disabled = true; btn.textContent = '同步生效中…';
          try {
            var rid = item.rule_id || item.id;
            var found = false;
            for (var i = 0; i < managedItems.length; i++) {
              if (managedItems[i].id === rid || (item.domain && managedItems[i].key === ('DOMAIN-SUFFIX,' + item.domain))) {
                managedItems[i].target = newTgt;
                managedItems[i].enabled = true;
                found = true;
                break;
              }
            }
            if (!found) {
              var preset = presets.find(function (p) { return p.id === rid; });
              var newItem = preset ? Object.assign({}, preset, { target: newTgt, enabled: true }) : {
                id: 'radar-' + item.id,
                name: '🎯 ' + item.name,
                kind: 'custom',
                key: 'DOMAIN-SUFFIX,' + (item.domain || (item.id + '.com')),
                target: newTgt,
                enabled: true,
                desc: '由分流雷达一键创建的专属分流规则'
              };
              var insIdx = managedItems.findIndex(function (x) { return x.key === 'mrs-gfw' || x.key === 'mrs-non-cn'; });
              if (insIdx >= 0) managedItems.splice(insIdx, 0, newItem);
              else managedItems.push(newItem);
            }
            await api('/rules/managed', { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ items: managedItems, base_revision: rulesRevision }) });
            managedRulesDraft = null;
            toast('已将「' + item.name + '」同步至 ' + newTgt + '，正在重测…');
            close();
            runUnlock();
          } catch (e) {
            toast('同步失败：' + e.message, true);
            btn.disabled = false; btn.textContent = '同步到分流规则并重测';
          }
        };
      } catch (e) { toast('读取规则失败：' + e.message, true); }
    }

    function runAll() {
      xrayState = { ipqAvg: null, unlockOk: null, unlockTotal: null, dsScore: null, ipv6Leak: false, exitCnt: null, avgLatency: null, findings: [] };
      runEgress();
      runEgressLens();
      runUnlock();
    }
    var btnAll = document.getElementById('radar-run-all');
    if (btnAll) btnAll.onclick = runAll;
    var btnLens = document.getElementById('radar-lens-btn');
    if (btnLens) btnLens.onclick = runEgressLens;
    var btnIpq = document.getElementById('radar-ipq-btn');
    var inpIpq = document.getElementById('radar-ipq-input');
    function triggerManualIPQ() {
      if (!inpIpq) return;
      var v = (inpIpq.value || '').trim();
      if (!v) { toast('请输入要检测的 IPv4 或 IPv6 地址', true); return; }
      runIPQuality(v.split(/[\s,]+/).filter(Boolean));
    }
    if (btnIpq) btnIpq.onclick = triggerManualIPQ;
    if (inpIpq) inpIpq.onkeydown = function (e) { if (e.key === 'Enter') triggerManualIPQ(); };

    // Single-Node Sandbox Inspector logic
    var sbxMode = 'existing';
    var sbxTabEx = document.getElementById('rd-sbx-tab-ex');
    var sbxTabRaw = document.getElementById('rd-sbx-tab-raw');
    var sbxSel = document.getElementById('rd-sbx-sel');
    var sbxRaw = document.getElementById('rd-sbx-raw');
    var sbxSaveBtn = document.getElementById('rd-sbx-save');
    var sbxBtn = document.getElementById('rd-sbx-run');
    var sbxOut = document.getElementById('rd-sbx-out');

    function switchSbxMode(m) {
      sbxMode = m;
      if (sbxTabEx) sbxTabEx.classList.toggle('on', m === 'existing');
      if (sbxTabRaw) sbxTabRaw.classList.toggle('on', m === 'raw');
      if (sbxSel) sbxSel.style.display = m === 'existing' ? '' : 'none';
      if (sbxRaw) sbxRaw.style.display = m === 'raw' ? '' : 'none';
      if (sbxSaveBtn) sbxSaveBtn.style.display = m === 'raw' ? '' : 'none';
    }
    if (sbxSaveBtn) sbxSaveBtn.onclick = async function () {
      var rawVal = (sbxRaw && sbxRaw.value || '').trim();
      if (!rawVal) return toast('请先粘贴节点分享链接或 YAML', true);
      sbxSaveBtn.disabled = true; sbxSaveBtn.textContent = '入库中…';
      try {
        var r = await api('/nodes/manual', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ raw: rawVal }) });
        toast(r.message || '已导入自建单节点库');
      } catch (e) { toast(e.message, true); }
      finally { sbxSaveBtn.disabled = false; sbxSaveBtn.textContent = '➕ 一键入库'; }
    };
    if (sbxTabEx) sbxTabEx.onclick = function () { switchSbxMode('existing'); };
    if (sbxTabRaw) sbxTabRaw.onclick = function () { switchSbxMode('raw'); };

    (async function populateSandboxNodes() {
      if (!sbxSel) return;
      try {
        var r = await api('/proxies');
        var liveProxies = (r && r.proxies) || {};
        var builtInSet = { DIRECT: true, REJECT: true, 'REJECT-DROP': true, COMPATIBLE: true, PASS: true, GLOBAL: true };
        var leafNodes = Object.keys(liveProxies).filter(function (k) {
          var p = liveProxies[k];
          return p && !isGroupType(p.type) && !builtInSet[k];
        }).sort();
        var groups = [];
        ['🚀 默认代理', '🇯🇵 日本节点', '🇭🇰 香港节点', '🇸🇬 新加坡节点', '🇹🇼 台湾节点', '🇺🇸 美国节点'].forEach(function (k) { if (liveProxies[k]) groups.push(k); });
        Object.keys(liveProxies).forEach(function (k) {
          if (isGroupType(liveProxies[k].type) && !isHiddenInternalGroup(k, liveProxies[k]) && k !== 'GLOBAL' && k !== '🐟 漏网之鱼' && groups.indexOf(k) === -1) groups.push(k);
        });
        var html = '';
        if (leafNodes.length) {
          html += '<optgroup label="网关单节点 (' + leafNodes.length + ')">' + leafNodes.map(function (n) {
            var p = liveProxies[n] || {};
            var ms = (Array.isArray(p.history) && p.history.length) ? Number(p.history[p.history.length - 1].delay || 0) : 0;
            var meta = [p.type || '', ms > 0 ? (ms + 'ms') : ''].filter(Boolean).join(' · ');
            return '<option value="' + esc(n) + '">' + esc(n + (meta ? (' (' + meta + ')') : '')) + '</option>';
          }).join('') + '</optgroup>';
        }
        if (groups.length) {
          html += '<optgroup label="策略组（检测其当前生效节点）">' + groups.map(function (g) {
            var now = (liveProxies[g] && liveProxies[g].now) || '';
            return '<option value="' + esc(g) + '">' + esc(g + (now ? (' → ' + now) : '')) + '</option>';
          }).join('') + '</optgroup>';
        }
        sbxSel.innerHTML = html || '<option value="">暂无可用节点（可切到右侧粘贴链接检测）</option>';
      } catch (e) {
        sbxSel.innerHTML = '<option value="">加载节点列表失败：' + esc(e.message) + '</option>';
      }
    })();

    async function applyBatchRulesToNode(targetNode, probeItems) {
      if (!targetNode || !probeItems || !probeItems.length) return;
      try {
        var r = await api('/rules/managed');
        var managedItems = ((r && r.items) || []).slice();
        var presets = (r && r.presets) || [];
        var rulesRevision = (r && r.revision) || '';
        var changed = 0;
        probeItems.forEach(function (item) {
          var rid = item.rule_id || item.id;
          var found = false;
          for (var i = 0; i < managedItems.length; i++) {
            if (managedItems[i].id === rid || (item.domain && managedItems[i].key === ('DOMAIN-SUFFIX,' + item.domain))) {
              managedItems[i].target = targetNode;
              managedItems[i].enabled = true;
              found = true;
              changed++;
              break;
            }
          }
          if (!found) {
            var preset = presets.find(function (p) { return p.id === rid; });
            var newItem = preset ? Object.assign({}, preset, { target: targetNode, enabled: true }) : {
              id: 'radar-' + item.id,
              name: '🎯 ' + item.name,
              kind: 'custom',
              key: 'DOMAIN-SUFFIX,' + (item.domain || (item.id + '.com')),
              target: targetNode,
              enabled: true,
              desc: '由单节点验货台一键创建的专属分流规则'
            };
            var insIdx = managedItems.findIndex(function (x) { return x.key === 'mrs-gfw' || x.key === 'mrs-non-cn'; });
            if (insIdx >= 0) managedItems.splice(insIdx, 0, newItem);
            else managedItems.push(newItem);
            changed++;
          }
        });
        if (!changed) return;
        await api('/rules/managed', { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ items: managedItems, base_revision: rulesRevision }) });
        managedRulesDraft = null;
        toast('已将 ' + changed + ' 项服务分流至「' + targetNode + '」并热重载生效！');
        runUnlock();
      } catch (e) {
        toast('应用分流规则失败：' + e.message, true);
      }
    }

    async function runSandboxProbe() {
      if (!sbxOut || !sbxBtn) return;
      var payload = { mode: sbxMode };
      if (sbxMode === 'existing') {
        payload.node = sbxSel ? sbxSel.value : '';
        if (!payload.node) { toast('请先选择一个节点', true); return; }
      } else {
        payload.raw = sbxRaw ? (sbxRaw.value || '').trim() : '';
        if (!payload.raw) { toast('请粘贴节点分享链接或 YAML 配置', true); return; }
      }
      sbxBtn.disabled = true;
      sbxBtn.textContent = '⏳ 沙盒并发验货中…';
      sbxOut.innerHTML = '<div class="rd-sbx-banner"><div style="font-size:12.5px;color:#7dd3fc">🧪 正在独立瞬时沙盒中并发实测该节点的出口 IPv4/IPv6、纯净度评分及全部 29 项 AI/流媒体真解锁（约需 3~6 秒，不影响现网流量）…</div></div>';
      try {
        var r = await api('/diag/node-probe', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(payload)
        });
        var items = (r && r.items) || [];
        var ipq = r && r.ip_quality;
        var canBind = (r.mode === 'existing' && r.target_node);
        var uPct = r.total_count > 0 ? Math.round((r.unlocked_count / r.total_count) * 100) : 0;

        var ipqPills = '';
        if (ipq && ipq.ok) {
          var gCol = ipq.score >= 85 ? '#34d399' : (ipq.score >= 70 ? '#38bdf8' : (ipq.score >= 50 ? '#fbbf24' : '#f87171'));
          ipqPills =
            '<span class="wis-pill wis-mono" style="font-weight:800;color:' + gCol + ';border-color:' + gCol + '">纯净度 ' + esc(ipq.grade) + ' · ' + ipq.score + '/100</span>' +
            '<span class="wis-pill ' + ((ipq.origin_type || '').indexOf('原生') >= 0 ? 'ok' : 'warn') + '">' + esc(ipq.origin_type || '未知') + '</span>' +
            '<span class="wis-pill acc">' + esc(ipq.ip_type || '未知') + '</span>' +
            ((ipq.dnsbl_hits && ipq.dnsbl_hits.length) ? '<span class="wis-pill bad">黑名单 ' + ipq.dnsbl_hits.length + '</span>' : '<span class="wis-pill ok">DNSBL 0 命中</span>');
        }

        var unlockedAI = items.filter(function (x) { return x.category === 'ai' && x.status === 'unlocked'; });
        var unlockedMedia = items.filter(function (x) { return (x.category === 'video' || x.category === 'local') && x.status === 'unlocked'; });

        var bannerHtml =
          '<div class="rd-sbx-banner">' +
            '<div style="display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:8px">' +
              '<div style="display:flex;flex-wrap:wrap;align-items:center;gap:8px">' +
                '<b style="font-size:14px">🎯 ' + esc(r.tested_label || '测试节点') + '</b>' +
                '<span class="wis-pill ok wis-mono">' + (r.unlocked_count || 0) + ' / ' + (r.total_count || 0) + ' 已解锁 (' + uPct + '%)</span>' +
                '<span class="wis-muted wis-mono" style="font-size:11px">总耗时 ' + ((r.elapsed_ms || 0) / 1000).toFixed(1) + 's</span>' +
              '</div>' +
              '<button type="button" class="wis-btn sm" id="rd-sbx-close" style="font-size:11px">收起报告</button>' +
            '</div>' +
            '<div style="display:flex;flex-wrap:wrap;align-items:center;gap:6px;font-size:12px">' +
              '<span class="wis-mono">出口 IPv4: <b>' + esc(r.exit_ipv4 || '无') + '</b>' + (r.exit_loc ? (' (' + esc([r.exit_loc, r.exit_colo].filter(Boolean).join('·')) + ')') : '') + '</span>' +
              (r.exit_ipv6 ? ('<span class="wis-muted">|</span><span class="wis-mono">出口 IPv6: <b>' + esc(r.exit_ipv6) + '</b></span>') : '<span class="wis-muted wis-mono">(无 IPv6 出口)</span>') +
              ipqPills +
            '</div>' +
            ((ipq && ipq.ok) ? ('<div class="wis-muted" style="font-size:11.5px">' + esc([ipq.asn, ipq.org || ipq.isp, ipq.verdict].filter(Boolean).join(' · ')) + '</div>') : '') +
            (canBind ? (
              '<div style="display:flex;flex-wrap:wrap;gap:8px;padding-top:4px;border-top:1px solid rgba(148,163,184,.15)">' +
                (unlockedAI.length ? ('<button type="button" class="wis-btn sm pri" id="rd-sbx-bind-ai">⚡ 一键将已解锁 AI (' + unlockedAI.length + ' 项) 切至此节点</button>') : '') +
                (unlockedMedia.length ? ('<button type="button" class="wis-btn sm" id="rd-sbx-bind-media">🎬 一键将已解锁流媒体 (' + unlockedMedia.length + ' 项) 切至此节点</button>') : '') +
              '</div>'
            ) : '') +
          '</div>';

        var stMap = {
          unlocked: ['ok', '已解锁'],
          originals_only: ['warn', '仅自制剧'],
          blocked: ['bad', '受限'],
          error: ['bad', '不可达']
        };
        var groups = [
          { key: 'ai', title: '🤖 AI 服务实测' },
          { key: 'video', title: '🎬 国际流媒体与音乐实测' },
          { key: 'local', title: '🌏 港台日区域流媒体实测' },
          { key: 'social', title: '🌐 社交、开发与核心连通实测' }
        ];
        var gridHtml = '';
        groups.forEach(function (g) {
          var sub = [];
          items.forEach(function (it, idx) { if (it.category === g.key) sub.push({ it: it, idx: idx }); });
          if (!sub.length) return;
          var okCnt = sub.filter(function (x) { return x.it.status === 'unlocked'; }).length;
          gridHtml += '<div class="rd-sec-hd" style="margin-top:10px"><span>' + g.title + '</span><span class="wis-muted wis-mono" style="font-weight:500">' + okCnt + ' / ' + sub.length + ' 已解锁</span></div>';
          gridHtml += '<div class="rd-un-grid">' + sub.map(function (entry) {
            var it = entry.it, idx = entry.idx;
            var st = stMap[it.status] || ['', it.status];
            var meta = [it.region, it.colo, it.latency_ms ? (it.latency_ms + 'ms') : ''].filter(Boolean).join('·');
            var tip = [it.name, it.detail, it.rule_target ? ('现网当前策略: ' + it.rule_target) : ''].filter(Boolean).join(' | ');
            var actionBtn = (canBind && it.rule_target !== r.target_node)
              ? '<button type="button" class="rd-pick-btn wis-mono" data-sbx-apply="' + idx + '" title="现网当前走 ' + esc(it.rule_target || '默认') + '，点击将该服务切至「' + esc(r.target_node) + '」">切至此节点</button>'
              : '<span class="wis-muted" style="font-size:10px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap">' + esc(it.detail || '') + '</span>';
            return '<div class="rd-un-card" title="' + esc(tip) + '">' +
              '<div class="rd-un-top">' +
                '<div class="rd-un-title"><b style="font-size:12px;white-space:nowrap">' + esc(it.name) + '</b></div>' +
                '<span class="wis-pill ' + st[0] + '" style="flex:none;font-size:10px;padding:1px 6px">' + st[1] + '</span>' +
              '</div>' +
              '<div class="rd-un-bot">' + actionBtn + '<span class="rd-un-meta wis-mono">' + esc(meta) + '</span></div>' +
            '</div>';
          }).join('') + '</div>';
        });

        sbxOut.innerHTML = bannerHtml + gridHtml;
        var btnClose = document.getElementById('rd-sbx-close');
        if (btnClose) btnClose.onclick = function () { sbxOut.innerHTML = ''; };
        var btnBindAI = document.getElementById('rd-sbx-bind-ai');
        if (btnBindAI) btnBindAI.onclick = function () { applyBatchRulesToNode(r.target_node, unlockedAI); };
        var btnBindMedia = document.getElementById('rd-sbx-bind-media');
        if (btnBindMedia) btnBindMedia.onclick = function () { applyBatchRulesToNode(r.target_node, unlockedMedia); };
        sbxOut.querySelectorAll('[data-sbx-apply]').forEach(function (btn) {
          btn.onclick = function () {
            var item = items[Number(btn.getAttribute('data-sbx-apply'))];
            if (item) applyBatchRulesToNode(r.target_node, [item]);
          };
        });
      } catch (e) {
        sbxOut.innerHTML = '<div class="rd-sbx-banner" style="border-color:rgba(248,113,113,.4)"><div style="font-size:12.5px;color:#fca5a5">❌ 沙盒验货失败：' + esc(e.message) + '</div></div>';
      } finally {
        sbxBtn.disabled = false;
        sbxBtn.textContent = '🚀 开始全项沙盒验货';
      }
    }
    if (sbxBtn) sbxBtn.onclick = runSandboxProbe;
    if (sbxRaw) sbxRaw.onkeydown = function (e) { if (e.key === 'Enter') runSandboxProbe(); };

    // --- Network Doctor (v1.4.5) ---
    var docBtn = document.getElementById('rd-doc-run');
    var docCopy = document.getElementById('rd-doc-copy');
    var docFixAll = document.getElementById('rd-doc-fix-all');
    var docBadge = document.getElementById('rd-doc-badge');
    var docOut = document.getElementById('rd-doc-out');
    var lastDocReport = null;
    function renderDoctorReport(rep, extraMsg) {
      if (!rep || !docOut) return;
      lastDocReport = rep;
      var col = rep.score >= 90 ? '#34d399' : (rep.score >= 70 ? '#fbbf24' : '#f87171');
      if (docBadge) {
        docBadge.style.color = col;
        docBadge.textContent = rep.grade + ' 级 · ' + rep.score + '/100 (' + rep.duration_ms + 'ms)';
      }
      if (docCopy) docCopy.style.display = '';
      if (docFixAll) docFixAll.style.display = rep.fixable_count > 0 ? '' : 'none';
      var summaryBar =
        '<div style="display:flex;align-items:center;gap:10px;flex-wrap:wrap;font-size:11.5px;color:#94a3b8;margin-bottom:8px;padding:6px 10px;border-radius:8px;background:rgba(15,23,42,.38)">' +
          '<span>内核：<b class="wis-mono" style="color:#e2e8f0">' + esc(rep.active_core || '-') + '</b></span>' +
          '<span>物理出口：<b class="wis-mono" style="color:#e2e8f0">' + esc(rep.phys_iface || '-') + '</b></span>' +
          '<span style="color:#34d399">✅ 正常 ' + (rep.ok_count || 0) + '</span>' +
          (rep.warn_count ? '<span style="color:#fbbf24">⚠️ 优化 ' + rep.warn_count + '</span>' : '') +
          (rep.error_count ? '<span style="color:#f87171">❌ 异常 ' + rep.error_count + '</span>' : '') +
          '<span class="wis-mono" style="margin-left:auto">' + esc(rep.checked_at || '') + '</span>' +
        '</div>';
      var banner = extraMsg ? '<div class="rd-sbx-banner" style="margin-bottom:8px;font-size:12px">' + extraMsg + '</div>' : '';
      var html = banner + summaryBar + '<div class="rd-doc-grid">' + (rep.items || []).map(function (it) {
        var stLabel = it.status === 'ok' ? '正常' : (it.status === 'warn' ? '建议优化' : '异常');
        var stCls = it.status === 'ok' ? 'ok' : (it.status === 'warn' ? 'warn' : 'err');
        var fixBtn = (it.fix_action && it.status !== 'ok') ? '<button type="button" class="wis-btn sm" data-doc-fix="' + esc(it.fix_action) + '" style="padding:1px 8px;font-size:11px">一键修复</button>' : '';
        return '<div class="rd-doc-item ' + esc(it.status) + '">' +
          '<div style="display:flex;align-items:center;justify-content:space-between;gap:6px">' +
            '<b style="font-size:12.5px">' + esc(it.name) + '</b>' +
            '<span class="wis-pill ' + stCls + '" style="font-size:10.5px;padding:1px 7px"' + (it.latency_ms ? ' title="检测耗时 ' + it.latency_ms + 'ms"' : '') + '>' + stLabel + '</span>' +
          '</div>' +
          '<div style="font-size:12px;color:#cbd5e1;line-height:1.45">' + esc(it.summary) + '</div>' +
          (it.detail ? '<div class="wis-muted wis-mono" title="' + esc(it.detail) + '" style="font-size:11px;line-height:1.45;display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;overflow:hidden;word-break:break-word">' + esc(it.detail) + '</div>' : '') +
          (fixBtn ? '<div style="margin-top:4px">' + fixBtn + '</div>' : '') +
        '</div>';
      }).join('') + '</div>';
      docOut.innerHTML = html;
      docOut.querySelectorAll('[data-doc-fix]').forEach(function (b) {
        b.onclick = function () { runDoctorFix(b.getAttribute('data-doc-fix')); };
      });
    }
    if (docCopy) {
      docCopy.onclick = function () {
        if (!lastDocReport) return;
        var lines = [
          '=== m@m Gateway 网络医生诊断报告 ===',
          '时间: ' + lastDocReport.checked_at + ' | 评级: ' + lastDocReport.grade + ' (' + lastDocReport.score + '/100)',
          '内核: ' + lastDocReport.active_core + ' | 出口网卡: ' + lastDocReport.phys_iface
        ];
        (lastDocReport.items || []).forEach(function (it) {
          lines.push('[' + it.status.toUpperCase() + '] ' + it.name + ': ' + it.summary);
        });
        copyText(lines.join('\n'));
      };
    }
    async function runDoctorCheck() {
      if (!docBtn || !docOut) return;
      docBtn.disabled = true;
      docBtn.textContent = '⏳ 体检中…';
      docOut.innerHTML = '<div class="wis-muted" style="font-size:12px">正在并发执行 11 项全链路深度检查…</div>';
      try {
        var r = await api('/doctor/run');
        renderDoctorReport(r);
      } catch (e) {
        docOut.innerHTML = '<div style="font-size:12px;color:#fca5a5">❌ 体检失败：' + esc(e.message) + '</div>';
      } finally {
        docBtn.disabled = false;
        docBtn.textContent = '🩺 运行 11 项体检';
      }
    }
    async function runDoctorFix(action) {
      if (!docOut) return;
      docOut.innerHTML = '<div class="wis-muted" style="font-size:12px">正在自动创建配置快照并执行安全修复 (' + esc(action) + ')…</div>';
      try {
        var r = await api('/doctor/fix', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ action: action }) });
        var note = '✅ 修复已执行' + (r.snapshot ? '（已留底快照 <code>' + esc(r.snapshot) + '</code>）' : '') + '：' + esc((r.applied || []).join('；'));
        if (r.errors && r.errors.length) note += ' ⚠️ ' + esc(r.errors.join('；'));
        renderDoctorReport(r.report, note);
      } catch (e) {
        docOut.innerHTML = '<div style="font-size:12px;color:#fca5a5">❌ 修复失败：' + esc(e.message) + '</div>';
      }
    }
    if (docBtn) docBtn.onclick = runDoctorCheck;
    if (docFixAll) docFixAll.onclick = function () { runDoctorFix('all_safe'); };

    // --- Traffic Trace (v1.4.0) ---
    var trInp = document.getElementById('rd-tr-target');
    var trCip = document.getElementById('rd-tr-cip');
    var trBtn = document.getElementById('rd-tr-run');
    var trOut = document.getElementById('rd-tr-out');
    async function runTrafficTraceUI(overrideTarget) {
      if (!trInp || !trOut) return;
      if (overrideTarget) trInp.value = overrideTarget;
      var target = trInp.value.trim();
      var cip = trCip ? trCip.value.trim() : '';
      if (!target) { trOut.innerHTML = '<div style="font-size:12px;color:#fbbf24;margin-top:8px">请输入要追踪的域名或 IP</div>'; return; }
      trBtn.disabled = true;
      trBtn.textContent = '⏳ 追踪中…';
      trOut.innerHTML = '<div class="wis-muted" style="font-size:12px;margin-top:8px">正在逐层穿透追踪 ' + esc(target) + ' 的完整决策链路…</div>';
      try {
        var r = await api('/doctor/trace', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ target: target, client_ip: cip }) });
        var vCol = r.verdict === 'ok' ? 'rgba(52,211,153,.35)' : (r.verdict === 'blocked' ? 'rgba(251,191,36,.4)' : 'rgba(248,113,113,.45)');
        var vIcon = r.verdict === 'ok' ? '✅' : (r.verdict === 'blocked' ? '🛑' : '❌');
        var stepsHtml = (r.steps || []).map(function (st) {
          var tags = (st.tags || []).map(function (tg) { return '<span class="wis-pill wis-mono" style="font-size:10.5px;padding:1px 6px">' + esc(tg) + '</span>'; }).join(' ');
          return '<div class="rd-tr-step ' + esc(st.status) + '">' +
            '<div style="min-width:0">' +
              '<div style="font-size:12.5px;font-weight:700">Step ' + st.step + ' · ' + esc(st.title) + ' ' + tags + '</div>' +
              '<div style="font-size:12px;color:#cbd5e1;margin-top:3px">' + esc(st.summary) + '</div>' +
              (st.detail ? '<div class="wis-muted wis-mono" style="font-size:11px;margin-top:2px;word-break:break-all">' + esc(st.detail) + '</div>' : '') +
            '</div>' +
            (st.latency_ms ? '<span class="wis-muted wis-mono" style="font-size:11px;flex:none">' + st.latency_ms + 'ms</span>' : '') +
          '</div>';
        }).join('');
        trOut.innerHTML =
          '<div class="rd-sbx-banner" style="border-color:' + vCol + '">' +
            '<div style="display:flex;align-items:center;justify-content:space-between;gap:8px;flex-wrap:wrap">' +
              '<div style="font-size:13px;font-weight:700">' + vIcon + ' ' + esc(r.verdict_msg) + '</div>' +
              '<span class="wis-muted wis-mono" style="font-size:11px">总耗时 ' + r.duration_ms + 'ms</span>' +
            '</div>' +
          '</div>' +
          '<div class="rd-tr-steps">' + stepsHtml + '</div>';
      } catch (e) {
        trOut.innerHTML = '<div class="rd-sbx-banner" style="border-color:rgba(248,113,113,.4)"><div style="font-size:12px;color:#fca5a5">❌ 链路追踪失败：' + esc(e.message) + '</div></div>';
      } finally {
        trBtn.disabled = false;
        trBtn.textContent = '🔍 追踪链路';
      }
    }
    if (trBtn) trBtn.onclick = function () { runTrafficTraceUI(); };
    if (trInp) trInp.onkeydown = function (e) { if (e.key === 'Enter') runTrafficTraceUI(); };
    root.querySelectorAll('[data-tr-quick]').forEach(function (btn) {
      btn.onclick = function () { runTrafficTraceUI(btn.getAttribute('data-tr-quick')); };
    });

    runDoctorCheck();
    runAll();
  }

  /* ==========================================================================
   * 12.5 Panel Auth Guard & Security Lock Modal
   * ========================================================================== */
  var authOverlayOpen = false;
  function showAuthModal(mode, username, opts) {
    if (authOverlayOpen) return;
    authOverlayOpen = true;
    var requiredSetup = !!(opts && opts.required);
    var wrap = document.createElement('div');
    wrap.id = 'ldm-auth-overlay';
    wrap.style.cssText = 'position:fixed;inset:0;z-index:99999;background:rgba(8,12,24,.78);backdrop-filter:blur(10px);display:flex;align-items:center;justify-content:center;padding:16px';
    var isLogin = mode === 'login';
    var isManage = mode === 'manage';
    var titleText = isLogin ? '🔐 登录 m@m 网关面板' : (isManage ? '🔒 面板安全锁设置' : (requiredSetup ? '🛡️ 首次启动：设置管理员密码' : '🛡️ 开启面板登录保护'));
    var subText = isLogin ? '请输入管理员账号与密码以访问管理接口' : (requiredSetup ? '请在网关终端读取 /etc/mam/.bootstrap-token（或使用启动前设置的 MAM_BOOTSTRAP_TOKEN 环境变量）完成初始化' : '开启后所有管理 API、凭据与升级入口均需登录验证');
    wrap.innerHTML =
      '<div style="width:100%;max-width:360px;background:#111827;border:1px solid rgba(148,163,184,.25);border-radius:16px;padding:24px;color:#e5e7eb;box-shadow:0 24px 64px rgba(0,0,0,.55);font-family:inherit">' +
        '<div style="font-size:17px;font-weight:700;margin-bottom:6px">' + titleText + '</div>' +
        '<div style="font-size:12px;color:#94a3b8;margin-bottom:16px">' + subText + '</div>' +
        '<div style="display:grid;gap:10px">' +
          (requiredSetup ? '<input id="ldm-auth-boot" class="wis-inp" placeholder="首次引导码 (/etc/mam/.bootstrap-token)" />' : '') +
          '<input id="ldm-auth-u" class="wis-inp" placeholder="用户名" value="' + esc(username || 'admin') + '" />' +
          (isManage ? '<input id="ldm-auth-old" class="wis-inp" type="password" placeholder="原密码（改密时填写）" />' : '') +
          '<input id="ldm-auth-p" class="wis-inp" type="password" placeholder="' + (isLogin ? '密码' : '设置新密码（至少 8 位）') + '" />' +
          '<div id="ldm-auth-err" style="font-size:12px;color:#f87171;min-height:16px"></div>' +
          '<div style="display:flex;gap:8px;justify-content:flex-end;margin-top:4px">' +
            ((!isLogin && !requiredSetup) ? '<button type="button" id="ldm-auth-cancel" class="wis-btn sm">取消</button>' : '') +
            (isManage ? '<button type="button" id="ldm-auth-logout" class="wis-btn sm">退出登录</button>' : '') +
            '<button type="button" id="ldm-auth-ok" class="wis-btn sm pri">' + (isLogin ? '登录' : '保存并启用') + '</button>' +
          '</div>' +
        '</div>' +
      '</div>';
    document.body.appendChild(wrap);
    function close() { authOverlayOpen = false; if (wrap.parentNode) wrap.parentNode.removeChild(wrap); }
    var cBtn = document.getElementById('ldm-auth-cancel');
    if (cBtn) cBtn.onclick = close;
    var loBtn = document.getElementById('ldm-auth-logout');
    if (loBtn) loBtn.onclick = async function () {
      await fetch('/api/mam/auth/logout', { method: 'POST' });
      location.reload();
    };
    async function submit() {
      var u = (document.getElementById('ldm-auth-u').value || 'admin').trim();
      var p = document.getElementById('ldm-auth-p').value || '';
      var oldEl = document.getElementById('ldm-auth-old');
      var bootEl = document.getElementById('ldm-auth-boot');
      var errEl = document.getElementById('ldm-auth-err');
      errEl.textContent = '';
      var ep = isLogin ? '/api/mam/auth/login' : '/api/mam/auth/setup';
      var payload = isLogin ? { username: u, password: p } : { username: u, password: p, old_password: oldEl ? oldEl.value : '', bootstrap_token: bootEl ? bootEl.value.trim() : '' };
      try {
        var r = await fetch(ep, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(payload) });
        var j = await r.json();
        if (!r.ok || !j.ok) { errEl.textContent = j.error || '操作失败'; return; }
        close();
        location.reload();
      } catch (e) { errEl.textContent = e.message || '网络错误'; }
    }
    document.getElementById('ldm-auth-ok').onclick = submit;
    document.getElementById('ldm-auth-p').onkeydown = function (e) { if (e.key === 'Enter') submit(); };
    setTimeout(function () { var el = document.getElementById(requiredSetup ? 'ldm-auth-boot' : 'ldm-auth-p'); if (el) el.focus(); }, 30);
  }

  function initPanelAuthGuard() {
    var origFetch = window.fetch;
    if (origFetch && !window.__LDM_AUTH_PATCHED__) {
      window.__LDM_AUTH_PATCHED__ = true;
      window.fetch = function () {
        var reqArg = arguments[0];
        return origFetch.apply(this, arguments).then(function (resp) {
          if (resp && resp.status === 401) {
            var u = (typeof reqArg === 'string') ? reqArg : (reqArg && reqArg.url || '');
            if (u.indexOf('/api/mam/auth/') === -1 && (u.indexOf('/api/mam/') >= 0 || u.indexOf('/api/v1/') >= 0)) {
              try {
                resp.clone().json().then(function (j) {
                  if (j && j.setup_required) {
                    showAuthModal('setup', 'admin', { required: true });
                  } else {
                    showAuthModal('login', 'admin');
                  }
                }).catch(function () { showAuthModal(window.__LDM_SETUP_REQUIRED__ ? 'setup' : 'login', 'admin', { required: !!window.__LDM_SETUP_REQUIRED__ }); });
              } catch (_) {
                showAuthModal(window.__LDM_SETUP_REQUIRED__ ? 'setup' : 'login', 'admin', { required: !!window.__LDM_SETUP_REQUIRED__ });
              }
            }
          }
          return resp;
        });
      };
    }
    fetch('/api/mam/auth/status').then(function (r) { return r.json(); }).then(function (st) {
      if (!st || !st.ok) return;
      if (st.setup_required) {
        window.__LDM_SETUP_REQUIRED__ = true;
        showAuthModal('setup', st.username || 'admin', { required: true });
        return;
      }
      if (st.enabled && !st.logged_in) {
        showAuthModal('login', st.username);
        return;
      }
      var hdrBtn = document.getElementById('wis-auth-btn');
      if (hdrBtn) {
        hdrBtn.style.display = '';
        hdrBtn.textContent = st.enabled ? '🔒' : '🔓';
        hdrBtn.style.borderColor = st.enabled ? 'rgba(52,211,153,.45)' : 'rgba(251,191,36,.55)';
        hdrBtn.style.color = st.enabled ? '#34d399' : '#fbbf24';
        hdrBtn.title = st.enabled ? '面板已加锁（点击修改密码或退出登录）' : '未设密码（点击开启登录保护）';
        hdrBtn.onclick = function () { showAuthModal(st.enabled ? 'manage' : 'setup', st.username); };
      }
    }).catch(function () {});
  }


  /* ==========================================================================
   * 12.8 MosDNS v5 Native Control Pages (100% Open-Source Replacement for LocalDNS)
   * ========================================================================== */
  function humanizeMosDNSError(errRaw) {
    var s = String(errRaw || '').trim();
    if (!s) return '';
    if (/429|too many requests/i.test(s)) {
      return '上游 DoH 被限流 (HTTP 429) 【可能原因：公共 DoH 免费版单 IP 并发过高，建议在「DNS → 上游与状态」同时开启阿里 223 / 腾讯 119 UDP 分流】';
    }
    if (/i\/o timeout|context deadline exceeded|timeout/i.test(s)) {
      return '上游响应超时 【可能原因：公共上游偶发抖动、走代理的 DoH 节点延迟偏高或丢包（MosDNS 会并发问备用上游兜底）】';
    }
    if (/connection refused/i.test(s)) {
      return '上游端口拒绝连接 【可能原因：代理内核未就绪、SOCKS5 端口未监听，或上游服务器维护】';
    }
    if (/connection reset|broken pipe|\bEOF\b/i.test(s)) {
      return '上游长连接被重置 【可能原因：DoH/DoT 空闲长连接被远端回收（偶发属正常，MosDNS 会自动重建重试）或代理节点瞬断】';
    }
    if (/tls:|x509:|handshake/i.test(s)) {
      return 'TLS 握手或证书失败 【可能原因：链路干扰、代理节点异常，或网关系统时间不准】';
    }
    if (/socks5/i.test(s)) {
      return '代理隧道转发失败 【可能原因：代理内核正在重载，或上游绑定的国家/节点当前不可用】';
    }
    if (/no such host|server misbehaving/i.test(s)) {
      return '无法解析上游域名 【可能原因：加密 DNS 引导地址不可达，建议检查 Bootstrap IP】';
    }
    // 剥离任何 HTML 标签源码
    var clean = s.replace(/<[^>]+>/g, ' ').replace(/\s+/g, ' ').trim();
    return clean.length > 120 ? clean.slice(0, 120) + '…' : clean;
  }

  function parseMosDNSLogLine(raw) {
    var line = String(raw || '').trim();
    if (!line) return null;
    var timeStr = '--:--:--', level = 'INFO', detail = '', meaning = '';
    var mTime = line.match(/(\d{2}:\d{2}:\d{2})/);
    if (mTime) timeStr = mTime[1];
    if (/\bERROR\b|\berr\b/i.test(line)) level = 'ERROR';
    else if (/\bWARN\b/i.test(line)) level = 'WARN';
    else if (/\bDEBUG\b/i.test(line)) level = 'DEBUG';

    // 提取 MosDNS 末尾 JSON 元数据
    var jObj = null;
    var jStart = line.indexOf('{');
    if (jStart >= 0 && line.lastIndexOf('}') > jStart) {
      try { jObj = JSON.parse(line.slice(jStart, line.lastIndexOf('}') + 1)); } catch (_) {}
    }

    var pluginTagCN = {
      geosite_cn: '国内直连域名集',
      geosite_non_cn: '海外代理域名集',
      apple_cn: '苹果国内直连库',
      microsoft_cn: '微软国内直连库',
      google_cn: 'Google 国内直连库',
      ad_block: 'DNS 广告拦截库',
      pcdn_domains: 'PCDN 屏蔽名单',
      learned_cn: '自学习国内直连库',
      geoip_cn: '国内 IP 地址段库',
      direct_domains: '自定义强制直连名单',
      proxy_domains: '自定义强制代理名单',
      realip_domains: '强制境外真实 IP 名单',
      block_domains: '自定义屏蔽名单',
      custom_hosts: '自定义 Hosts 映射',
      lazy_cache: 'DNS 高速缓存（乐观缓存）',
      forward_local: '国内直连上游转发器',
      forward_remote: '境外加密上游转发器',
      forward_fakeip: 'Fake-IP 虚 IP 转发器',
      query_local: '国内直连解析管线',
      query_foreign: '境外代理解析管线',
      query_remote_realip: '境外真实 IP 解析管线',
      query_fallback: '未知域名兜底分流管线',
      main_sequence: '主解析调度管线',
      udp_server: 'UDP 53 端口监听模块',
      tcp_server: 'TCP 53 端口监听模块'
    };
    var pluginTypeCN = {
      domain_set: '域名规则集',
      ip_set: 'IP 地址集',
      cache: '内存缓存',
      forward: '上游转发器',
      sequence: '分流管线',
      hosts: '静态 Hosts',
      udp_server: 'UDP 服务',
      tcp_server: 'TCP 服务'
    };

    if (/main config loaded/i.test(line)) {
      meaning = '主配置加载成功';
      detail = '已读取配置文件 ' + ((jObj && jObj.file) || '/etc/mosdns/config.yaml');
    } else if (/starting shutdown sequences/i.test(line)) {
      meaning = '开始安全关闭服务';
      detail = '正在依次关闭各模块并保存热缓存';
    } else if (/closing plugin/i.test(line)) {
      meaning = '关闭模块';
      var ctg = (jObj && jObj.tag) || '';
      detail = pluginTagCN[ctg] || (ctg.indexOf('custom_rs_') === 0 ? ('自定义规则集 ' + ctg.slice(10)) : ctg);
    } else if (/all plugins were closed/i.test(line)) {
      meaning = '全部模块已关闭';
      detail = '旧进程资源已安全释放';
    } else if (/cache dumped/i.test(line)) {
      meaning = '热缓存已落盘保存';
      detail = '已将 ' + ((jObj && jObj.entries != null) ? jObj.entries : '') + ' 条热缓存写入磁盘，重启后自动恢复';
    } else if (/cache loaded|loaded.*cache/i.test(line)) {
      meaning = '已加载历史热缓存';
      detail = (jObj && jObj.entries != null) ? ('已从磁盘恢复 ' + jObj.entries + ' 条热缓存') : '已从磁盘恢复历史缓存';
    } else if (/Consumed .* CPU time/i.test(line)) {
      var cpuM = line.match(/Consumed\s+([\d.]+s)/i);
      meaning = '服务阶段运行统计';
      detail = '上一运行周期累计占用处理器时间 ' + (cpuM ? cpuM[1] : '');
    } else if (/all plugins are loaded/i.test(line)) {
      meaning = '全部模块加载完成';
      detail = '所有规则集、缓存与上游模块已就绪，开始提供 DNS 服务';
    } else if (/udp server started/i.test(line)) {
      meaning = 'UDP 监听服务已启动';
      detail = '已在 ' + ((jObj && jObj.addr) || ':53') + ' (UDP) 开始接收局域网 DNS 请求';
    } else if (/tcp server started/i.test(line)) {
      meaning = 'TCP 监听服务已启动';
      detail = '已在 ' + ((jObj && jObj.addr) || ':53') + ' (TCP) 开始接收局域网 DNS 请求';
    } else if (/starting api http server/i.test(line)) {
      meaning = '控制与指标接口已启动';
      detail = '监听本地管理地址 ' + ((jObj && jObj.addr) || '127.0.0.1:9099');
    } else if (/loading plugin/i.test(line)) {
      meaning = '加载模块';
      var tg = (jObj && jObj.tag) || '';
      var tp = (jObj && jObj.type) || '';
      var tgCN = pluginTagCN[tg] || (tg.indexOf('custom_rs_') === 0 ? ('自定义规则集 ' + tg.slice(10)) : tg);
      var tpCN = pluginTypeCN[tp] || tp;
      detail = tgCN + (tpCN ? ('（' + tpCN + '）') : '');
    } else if (/signal received/i.test(line)) {
      meaning = '收到重启或停止信号';
      detail = '正在平滑重载配置';
    } else if (/use of closed network connection/i.test(line)) {
      level = 'WARN';
      meaning = '重载期间旧端口关闭（正常现象）';
      detail = '服务重启切换监听端口时产生的常规提示，非故障';
    } else if (/Started mosdns\.service|Stopped mosdns\.service|Stopping mosdns\.service|Deactivated successfully/i.test(line)) {
      meaning = /Started/i.test(line) ? 'DNS 服务启动完成' : 'DNS 服务停止/准备重启';
      detail = '系统服务管理器状态变更';
    } else if (/learn_cn/i.test(line)) {
      meaning = '自学习收录直连域名';
      var qL = (jObj && (jObj.query || jObj.qname)) ? String(jObj.query || jObj.qname) : '';
      detail = (qL ? ('命中国内 IP：' + qL + ' → ') : '') + '已收录至白盒学习「记忆直连」表';
    } else if (/learn_proxy/i.test(line)) {
      meaning = '自学习收录代理域名';
      var qLP = (jObj && (jObj.query || jObj.qname)) ? String(jObj.query || jObj.qname) : '';
      detail = (qLP ? ('非国内 IP：' + qLP + ' → ') : '') + '已收录至白盒学习「记忆代理」表';
    } else if (/learn_override/i.test(line)) {
      meaning = '自学习国内无解析自动纠偏';
      var qLO = (jObj && (jObj.query || jObj.qname)) ? String(jObj.query || jObj.qname) : '';
      detail = (qLO ? ('国内返回 NXDOMAIN：' + qLO + ' → ') : '') + '已提升至「纠偏层」转走代理';
    } else if (/429|too many requests/i.test(line)) {
      level = 'WARN';
      meaning = '上游 DoH 触发限流 (HTTP 429)';
      var q429 = jObj && (jObj.question || jObj.qname || jObj.domain || jObj.query);
      detail = (q429 ? ('域名 ' + String(q429) + ' · ') : '') + humanizeMosDNSError(line);
    } else if (jObj && (jObj.question || jObj.qname || jObj.domain || jObj.query)) {
      var q = jObj.question || jObj.qname || jObj.domain || jObj.query;
      if (Array.isArray(q)) q = q.join(', ');
      meaning = jObj.error ? '域名解析失败' : '实时 DNS 查询记录';
      var parts = ['域名: ' + String(q)];
      if (jObj.client || jObj.remote_addr) parts.push('来源: ' + (jObj.client || jObj.remote_addr));
      if (jObj.elapsed) parts.push('耗时: ' + jObj.elapsed);
      if (jObj.resp || jObj.answer) parts.push('应答: ' + String(jObj.resp || jObj.answer));
      if (jObj.error) parts.push('原因: ' + humanizeMosDNSError(jObj.error));
      detail = parts.join(' · ');
    } else if (/cache.*dump|dumped/i.test(line)) {
      meaning = 'DNS 缓存落盘保存';
      detail = '热缓存已持久化至磁盘';
    } else if (/forward.*err|timeout|i\/o timeout|bad http status|connection refused|socks5/i.test(line)) {
      meaning = '上游查询异常';
      detail = humanizeMosDNSError((jObj && jObj.error) ? jObj.error : line);
    } else {
      meaning = level === 'ERROR' ? '运行异常' : (level === 'WARN' ? '运行提醒' : '运行日志');
      var body = line.replace(/^.*mosdns\[\d+\]:\s*/, '').replace(/^\d{4}-\d{2}-\d{2}T\S+\s+(INFO|WARN|ERROR|DEBUG)\s+/i, '');
      detail = humanizeMosDNSError(body);
    }
    return { time: timeStr, level: level, meaning: meaning, detail: detail, raw: line };
  }

  var mosLogRawMode = false;
  var mosLogTabMode = 'querylog'; // 'querylog' | 'service'
  var mosQLogSearch = '';
  var mosQLogStatus = '';
  var mosQLogType = '';
  var mosQLogAuto = true;
  var mosQLogTimer = null;

  function formatDNSQueryTime(tsMs) {
    if (!tsMs) return '--:--:--';
    var d = new Date(tsMs);
    var p = function (n) { return n < 10 ? ('0' + n) : String(n); };
    return p(d.getHours()) + ':' + p(d.getMinutes()) + ':' + p(d.getSeconds());
  }

  function formatDNSLatencyCell(ms) {
    if (ms === null || ms === undefined || ms < 0) {
      return '<span class="wis-muted wis-mono">-</span>';
    }
    var col = ms < 1 ? 'var(--w-ok)' : (ms < 50 ? 'var(--w-acc)' : (ms < 200 ? 'var(--w-warn)' : 'var(--w-bad)'));
    return '<span class="wis-mono" style="font-weight:700;color:' + col + '">' + Number(ms).toFixed(2) + ' ms</span>';
  }

  function renderDNSQTypeBadge(qt) {
    var t = String(qt || 'A').toUpperCase();
    var style = 'background:rgba(148,163,184,.16);color:var(--w-muted);border:1px solid rgba(148,163,184,.25)';
    if (t === 'A') style = 'background:rgba(59,130,246,.16);color:#60a5fa;border:1px solid rgba(59,130,246,.32)';
    else if (t === 'AAAA') style = 'background:rgba(168,85,247,.16);color:#c084fc;border:1px solid rgba(168,85,247,.32)';
    else if (t === 'CNAME') style = 'background:rgba(245,158,11,.15);color:#fbbf24;border:1px solid rgba(245,158,11,.30)';
    else if (t === 'HTTPS' || t === 'SVCB') style = 'background:rgba(20,184,166,.15);color:#2dd4bf;border:1px solid rgba(20,184,166,.30)';
    return '<span class="wis-mono" style="display:inline-block;min-width:44px;text-align:center;font-size:11px;font-weight:700;padding:1px 6px;border-radius:6px;line-height:1.45;' + style + '">' + esc(t) + '</span>';
  }

  function splitDNSAnswers(it) {
    var cnames = [];
    var others = [];
    var arr = Array.isArray(it.answers) ? it.answers : [];
    var qt = String(it.qtype || '').toUpperCase();
    arr.forEach(function (raw) {
      var m = String(raw).match(/^(.*)\s+\(([A-Z0-9]+)\)$/);
      if (!m) {
        others.push({ val: String(raw), rt: '' });
        return;
      }
      var val = m[1].replace(/\.$/, '');
      var rt = m[2].toUpperCase();
      if (rt === 'CNAME') {
        cnames.push(val);
      } else {
        others.push({ val: val, rt: (rt !== qt ? rt : '') });
      }
    });
    return { cnames: cnames, others: others };
  }

  function renderDNSCNameCell(cnames) {
    if (!cnames || !cnames.length) {
      return '<span class="wis-muted wis-mono">-</span>';
    }
    var txt = cnames.join(' → ');
    return '<span class="wis-mono" style="font-size:12px;color:#fbbf24">' + esc(txt) + '</span>';
  }

  function renderDNSAnswersCell(it, others) {
    var tags = [];
    if (it.rcode && it.rcode !== 'NOERROR') {
      tags.push('<span class="wis-pill bad" style="font-size:11px;padding:1px 7px">' + esc(it.rcode) + '</span>');
    } else if (it.is_fakeip) {
      tags.push('<span class="wis-pill acc" style="font-size:11px;padding:1px 7px">Fake-IP</span>');
    }
    if (!others || !others.length) {
      if (!tags.length) {
        return '<span class="wis-muted wis-mono">-</span>';
      }
      return '<div style="display:flex;align-items:center;gap:6px;overflow:hidden">' + tags.join('') + '</div>';
    }
    var qt = String(it.qtype || 'A').toUpperCase();
    var pillBg = qt === 'AAAA' ? 'rgba(168,85,247,.13)' : (qt === 'A' ? 'rgba(59,130,246,.13)' : 'rgba(148,163,184,.12)');
    var maxShow = 4;
    var itemsHtml = others.slice(0, maxShow).map(function (o) {
      return '<span style="display:inline-flex;align-items:center;gap:4px;padding:1px 7px;border-radius:6px;background:' + pillBg + ';max-width:240px;overflow:hidden;vertical-align:middle">' +
        (o.rt ? ('<span class="wis-mono" style="font-size:10px;font-weight:700;color:var(--w-muted);flex:0 0 auto">' + esc(o.rt) + '</span>') : '') +
        '<span class="wis-mono" style="font-size:12px;color:var(--w-fg);overflow:hidden;text-overflow:ellipsis;white-space:nowrap">' + esc(o.val) + '</span>' +
      '</span>';
    });
    if (others.length > maxShow) {
      itemsHtml.push('<span class="wis-muted wis-mono" style="font-size:11px;flex:0 0 auto">+' + (others.length - maxShow) + '</span>');
    }
    return '<div style="display:flex;align-items:center;flex-wrap:nowrap;gap:5px;overflow:hidden">' + tags.join('') + itemsHtml.join('') + '</div>';
  }

  function renderDNSQueryLogRows(entries) {
    if (!entries || !entries.length) {
      return '<tr><td colspan="7" class="wis-muted" style="text-align:center;padding:28px">暂无实时查询记录（局域网设备发起 DNS 解析后将毫秒级自动出现，支持零侵入旁路抓包）</td></tr>';
    }
    return entries.map(function (it) {
      var sp = splitDNSAnswers(it);
      var cnameTitle = sp.cnames.length ? sp.cnames.join(' → ') : '-';
      var ansTitle = (it.rcode && it.rcode !== 'NOERROR' ? (it.rcode + ' · ') : '') + (sp.others.length ? sp.others.map(function (o) { return o.val; }).join(', ') : '-');
      return '<tr>' +
        '<td class="wis-mono wis-muted" style="font-size:12px;white-space:nowrap;vertical-align:middle">' + esc(formatDNSQueryTime(it.ts)) + '</td>' +
        '<td class="wis-mono" style="font-size:12px;white-space:nowrap;vertical-align:middle">' + esc(it.client_ip || '-') + '</td>' +
        '<td style="text-align:center;white-space:nowrap;vertical-align:middle">' + renderDNSQTypeBadge(it.qtype) + '</td>' +
        '<td style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap;vertical-align:middle" title="' + esc(it.domain || '') + '">' +
          '<span class="wis-mono" style="font-weight:500;font-size:12.5px;color:var(--w-fg)">' + esc(it.domain || '-') + '</span>' +
        '</td>' +
        '<td style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap;vertical-align:middle" title="' + esc(cnameTitle) + '">' + renderDNSCNameCell(sp.cnames) + '</td>' +
        '<td style="overflow:hidden;white-space:nowrap;vertical-align:middle" title="' + esc(ansTitle) + '">' + renderDNSAnswersCell(it, sp.others) + '</td>' +
        '<td style="text-align:right;white-space:nowrap;font-size:12.5px;vertical-align:middle">' + formatDNSLatencyCell(it.elapsed_ms) + '</td>' +
      '</tr>';
    }).join('');
  }

  async function refreshDNSQueryLogTableOnly() {
    if (curSection !== 'dns' || curTab !== 'logs' || mosLogTabMode !== 'querylog') {
      if (mosQLogTimer) { clearInterval(mosQLogTimer); mosQLogTimer = null; }
      return;
    }
    var tbody = document.getElementById('mos-qlog-tbody');
    if (!tbody) {
      if (mosQLogTimer) { clearInterval(mosQLogTimer); mosQLogTimer = null; }
      return;
    }
    try {
      var qs = '/dns/querylog?limit=200' +
        (mosQLogSearch ? ('&q=' + encodeURIComponent(mosQLogSearch)) : '') +
        (mosQLogStatus ? ('&status=' + encodeURIComponent(mosQLogStatus)) : '') +
        (mosQLogType ? ('&qtype=' + encodeURIComponent(mosQLogType)) : '');
      var ql = await api(qs);
      if (!document.getElementById('mos-qlog-tbody')) return;
      var entries = (ql && ql.entries) || [];
      tbody.innerHTML = renderDNSQueryLogRows(entries);
      var statEl = document.getElementById('mos-qlog-stat');
      if (statEl) {
        var tot = Number(ql.total || 0);
        var subPct = tot > 0 ? Math.round((Number(ql.sub_ms_count || 0) / tot) * 100) : 0;
        statEl.textContent = '近 ' + tot + ' 条 · 均值 ' + Number(ql.avg_ms || 0).toFixed(2) + ' ms · <1ms 极速 ' + subPct + '%';
      }
    } catch (_) {}
  }

  async function loadMosDNSLogsPage() {
    if (mosQLogTimer) { clearInterval(mosQLogTimer); mosQLogTimer = null; }
    var root = document.getElementById('wis-custom-view');
    if (!root) return;
    var loadToken = beginViewLoad();
    root.innerHTML = '<div class="wis-card"><div class="wis-sub">正在加载 MosDNS v5 运行指标与实时查询明细...</div></div>';
    try {
      var qs = '/dns/querylog?limit=200' +
        (mosQLogSearch ? ('&q=' + encodeURIComponent(mosQLogSearch)) : '') +
        (mosQLogStatus ? ('&status=' + encodeURIComponent(mosQLogStatus)) : '') +
        (mosQLogType ? ('&qtype=' + encodeURIComponent(mosQLogType)) : '');
      var res = await Promise.all([
        api('/dns/status'),
        api('/logs?unit=mosdns&lines=120'),
        api('/dns/debug-capture').catch(function () { return { active: false }; }),
        api(qs).catch(function () { return { entries: [], total: 0, avg_ms: 0, sub_ms_count: 0 }; })
      ]);
      if (!isViewLoadCurrent(loadToken)) return;
      var st = res[0] || {}, lg = res[1] || {}, cap = res[2] || {}, ql = res[3] || {}, m = st.metrics || {};
      var cfg = st.config || {};
      var rawLines = String(lg.logs || '').split('\n').filter(function (s) { return s.trim(); });
      var parsed = rawLines.map(parseMosDNSLogLine).filter(Boolean).reverse();
      var lvlPill = function (lv) {
        if (lv === 'ERROR') return '<span class="wis-pill bad">错误</span>';
        if (lv === 'WARN') return '<span class="wis-pill warn">提醒</span>';
        if (lv === 'DEBUG') return '<span class="wis-pill acc">抓包</span>';
        return '<span class="wis-pill ok">信息</span>';
      };

      var qlTot = Number(ql.total || 0);
      var qlSubPct = qlTot > 0 ? Math.round((Number(ql.sub_ms_count || 0) / qlTot) * 100) : 0;
      var qlEnabled = ql.enabled !== false;
      var qlBanner = '';
      if (ql.sniffer_state === 'failed' || ql.sniffer_state === 'unsupported') {
        qlBanner = '<div style="margin-bottom:10px;padding:9px 12px;border-radius:10px;background:rgba(239,68,68,.12);border:1px solid rgba(239,68,68,.35);color:#fca5a5;font-size:12.5px">⚠️ 旁路抓包未就绪：' + esc(ql.sniffer_error || '当前环境不支持或缺少 CAP_NET_RAW 权限') + '（可切至「MosDNS 运行日志」使用调试抓包）</div>';
      } else if (!qlEnabled) {
        qlBanner = '<div style="margin-bottom:10px;padding:9px 12px;border-radius:10px;background:rgba(245,158,11,.10);border:1px solid rgba(245,158,11,.30);color:#fcd34d;font-size:12.5px">⏸ 实时查询明细抓包已暂停（不再记录新的解析明细，点击右侧「开启抓包」可随时恢复）</div>';
      }
      var queryLogHtml =
        qlBanner +
        '<div class="wis-row" style="justify-content:space-between;flex-wrap:wrap;gap:8px;margin-bottom:10px">' +
          '<div class="wis-row" style="gap:8px;flex:1;min-width:280px">' +
            '<input id="mos-qlog-q" class="wis-inp" style="flex:1;min-width:160px;box-sizing:border-box" value="' + esc(mosQLogSearch) + '" placeholder="筛选域名、应答 IP 或客户端 IP...">' +
            '<select id="mos-qlog-qt" class="wis-inp" style="width:108px;flex:0 0 108px">' +
              '<option value=""' + (mosQLogType === '' ? ' selected' : '') + '>全部类型</option>' +
              '<option value="A"' + (mosQLogType === 'A' ? ' selected' : '') + '>A</option>' +
              '<option value="AAAA"' + (mosQLogType === 'AAAA' ? ' selected' : '') + '>AAAA</option>' +
              '<option value="HTTPS"' + (mosQLogType === 'HTTPS' ? ' selected' : '') + '>HTTPS</option>' +
              '<option value="OTHER"' + (mosQLogType === 'OTHER' ? ' selected' : '') + '>其他类型</option>' +
            '</select>' +
            '<select id="mos-qlog-st" class="wis-inp" style="width:130px;flex:0 0 130px">' +
              '<option value=""' + (mosQLogStatus === '' ? ' selected' : '') + '>全部状态</option>' +
              '<option value="ok"' + (mosQLogStatus === 'ok' ? ' selected' : '') + '>仅正常应答</option>' +
              '<option value="fakeip"' + (mosQLogStatus === 'fakeip' ? ' selected' : '') + '>仅 Fake-IP</option>' +
              '<option value="error"' + (mosQLogStatus === 'error' ? ' selected' : '') + '>仅异常/NXDOMAIN</option>' +
            '</select>' +
          '</div>' +
          '<div class="wis-row" style="gap:6px;flex-wrap:wrap">' +
            '<span id="mos-qlog-stat" class="wis-sub wis-mono" style="margin-right:4px">近 ' + qlTot + ' 条 · 均值 ' + Number(ql.avg_ms || 0).toFixed(2) + ' ms · &lt;1ms 极速 ' + qlSubPct + '%</span>' +
            '<button class="wis-btn sm ' + (qlEnabled ? '' : 'pri') + '" id="mos-qlog-toggle">' + (qlEnabled ? '暂停记录' : '开启记录') + '</button>' +
            '<button class="wis-btn sm ' + (mosQLogAuto ? 'pri' : '') + '" id="mos-qlog-auto">' + (mosQLogAuto ? '自动刷新: 开' : '自动刷新: 关') + '</button>' +
            '<button class="wis-btn sm" id="mos-qlog-ref">刷新</button>' +
            '<button class="wis-btn sm ghost" id="mos-qlog-clr">清空</button>' +
          '</div>' +
        '</div>' +
        '<div style="overflow-x:auto;max-height:520px;overflow-y:auto">' +
          '<table class="wis-tbl" style="table-layout:fixed;width:100%;min-width:960px">' +
            '<thead><tr><th style="width:74px">时间</th><th style="width:116px">客户端</th><th style="width:66px;text-align:center">类型</th><th style="width:220px">查询域名</th><th style="width:190px">CNAME</th><th>应答结果</th><th style="width:82px;text-align:right">耗时</th></tr></thead>' +
            '<tbody id="mos-qlog-tbody">' + renderDNSQueryLogRows(ql.entries || []) + '</tbody>' +
          '</table>' +
        '</div>';

      var serviceLogHtml = mosLogRawMode
        ? ('<pre class="wis-mono" style="margin:0;padding:12px;border-radius:10px;background:var(--w-fill);font-size:12px;max-height:460px;overflow:auto;white-space:pre-wrap">' + esc(lg.logs || '暂无日志') + '</pre>')
        : ('<div style="overflow-x:auto;max-height:460px;overflow-y:auto"><table class="wis-tbl"><thead><tr><th style="width:76px">时间</th><th style="width:66px">级别</th><th style="width:210px">中文解读</th><th>详情</th></tr></thead><tbody>' +
            (parsed.length ? parsed.map(function (it) {
              return '<tr>' +
                '<td class="wis-mono" style="font-size:12px;white-space:nowrap">' + esc(it.time) + '</td>' +
                '<td>' + lvlPill(it.level) + '</td>' +
                '<td style="font-weight:500">' + esc(it.meaning) + '</td>' +
                '<td class="wis-muted" style="font-size:12px;word-break:break-all">' + esc(it.detail) + '</td>' +
              '</tr>';
            }).join('') : '<tr><td colspan="4" class="wis-muted" style="text-align:center;padding:24px">暂无日志（日常为 warn 静默高性能模式，需要查看逐条域名请求请点右上角「开启抓包」）</td></tr>') +
          '</tbody></table></div>');

      root.innerHTML =
        '<div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(200px,1fr));gap:12px;margin-bottom:14px">' +
          '<div class="wis-card"><div class="wis-sub">DNS 引擎状态</div><div class="wis-kpi-val">' + (st.active ? '运行中' : '已停止') + '</div><div class="wis-sub wis-mono">' + esc(st.version || 'v5') + ' · ' + esc(st.listen || ':53') + '</div></div>' +
          '<div class="wis-card"><div class="wis-sub">累计解析 / 失败</div><div class="wis-kpi-val wis-mono">' + Number(m.query_total || 0).toLocaleString() + '</div><div class="wis-sub">失败 ' + (m.err_total || 0) + ' 次 · 协程 ' + (m.goroutines || 0) + '</div></div>' +
          '<div class="wis-card"><div class="wis-sub">缓存命中率</div><div class="wis-kpi-val wis-mono">' + (cfg.cache_enabled ? (Number(m.cache_hit_rate || 0).toFixed(1) + '%') : '已关闭') + '</div><div class="wis-sub">已缓存 ' + (m.cache_size || 0) + ' 条（普通 ' + (m.cache_hit || 0) + ' · 乐观 ' + (m.cache_lazy_hit || 0) + '）</div></div>' +
          '<div class="wis-card"><div class="wis-sub">内存占用</div><div class="wis-kpi-val wis-mono">' + (m.mem_alloc_mb || 0) + ' MB</div><div class="wis-sub">模式：' + (st.mode === 'realip' ? '真实 IP 零泄漏' : (st.mode === 'realip-geoip' ? '真实 IP 智能分流' : '虚拟 IP 极速')) + '</div></div>' +
        '</div>' +
        '<div class="wis-card" style="margin-bottom:14px">' +
          '<div class="wis-row" style="justify-content:space-between;margin-bottom:10px"><div><div class="wis-h3">域名解析拨测 (:53)</div><div class="wis-sub">输入任意域名，直测当前网关 DNS 解析延迟与结果</div></div></div>' +
          '<div class="wis-row" style="gap:8px;margin-bottom:10px">' +
            '<input id="mos-log-dom" class="wis-inp" style="flex:1;min-width:180px;box-sizing:border-box" value="www.google.com" placeholder="输入域名，例如 www.google.com 或 cn.bing.com">' +
            '<select id="mos-log-qt" class="wis-inp" style="width:120px;flex:0 0 120px"><option value="A">A (IPv4)</option><option value="AAAA">AAAA (IPv6)</option></select>' +
            '<button class="wis-btn sm pri" id="mos-log-run">拨测</button>' +
            '<button class="wis-btn sm" id="mos-leak-run" title="通过 Google / Akamai 权威 DNS 实测海外递归出口 IP 是否落入国内（零外部 API 依赖）">🛡️ DNS 泄漏检测</button>' +
          '</div>' +
          '<div id="mos-log-res" style="padding:10px 14px;border-radius:10px;background:var(--w-fill);font-size:13px;color:var(--w-muted)">点击「拨测」查看实时解析延迟与返回 IP</div>' +
        '</div>' +
        '<div class="wis-card">' +
          '<div class="wis-row" style="justify-content:space-between;margin-bottom:12px;flex-wrap:wrap;gap:8px">' +
            '<div>' +
              '<div class="wis-row" style="gap:8px;align-items:center">' +
                '<div class="wis-h3">DNS 查询日志</div>' +
                '<div class="wis-row" style="gap:4px">' +
                  '<button class="wis-btn sm ' + (mosLogTabMode === 'querylog' ? 'pri' : 'ghost') + '" id="mos-tab-qlog">实时查询明细</button>' +
                  '<button class="wis-btn sm ' + (mosLogTabMode === 'service' ? 'pri' : 'ghost') + '" id="mos-tab-svc">MosDNS 运行日志</button>' +
                '</div>' +
                (cap.active ? '<span class="wis-pill warn">抓包中 · 剩余 ' + (cap.remaining_sec || 0) + 's</span>' : '') +
              '</div>' +
              '<div class="wis-sub" style="margin-top:4px">' +
                (mosLogTabMode === 'querylog'
                  ? '内核态 cBPF 旁路仅过滤 UDP/53 报文，实时呈现完整 CNAME / IP 应答与 0.01ms 级耗时（多接口自动去重，可随时暂停）'
                  : '日常仅记录配置加载与告警以保持 11 万 QPS；排障时可临时开启逐条调试抓包（到期自动关闭）') +
              '</div>' +
            '</div>' +
            (mosLogTabMode === 'service'
              ? ('<div class="wis-row" style="gap:6px">' +
                  '<button class="wis-btn sm" id="mos-log-mode">' + (mosLogRawMode ? '切换中文解读' : '查看原始日志') + '</button>' +
                  (cap.active ? '' : '<input id="mos-cap-sec" class="wis-inp wis-mono" type="number" min="10" max="3600" value="60" style="width:74px;padding:4px 8px;box-sizing:border-box;text-align:center" title="自定义抓包时长（10~3600 秒）"><span class="wis-sub">秒</span>') +
                  '<button class="wis-btn sm ' + (cap.active ? 'danger' : 'pri') + '" id="mos-cap-btn">' + (cap.active ? '停止抓包' : '开启抓包') + '</button>' +
                  '<button class="wis-btn sm" id="mos-log-ref">刷新</button>' +
                '</div>')
              : '') +
          '</div>' +
          (mosLogTabMode === 'querylog' ? queryLogHtml : serviceLogHtml) +
        '</div>';

      document.getElementById('mos-tab-qlog').onclick = function () { mosLogTabMode = 'querylog'; loadMosDNSLogsPage(); };
      document.getElementById('mos-tab-svc').onclick = function () { mosLogTabMode = 'service'; loadMosDNSLogsPage(); };

      if (mosLogTabMode === 'querylog') {
        var qInp = document.getElementById('mos-qlog-q');
        var qtSel = document.getElementById('mos-qlog-qt');
        var stSel = document.getElementById('mos-qlog-st');
        if (qInp) qInp.oninput = function () { mosQLogSearch = qInp.value; refreshDNSQueryLogTableOnly(); };
        if (qtSel) qtSel.onchange = function () { mosQLogType = qtSel.value; refreshDNSQueryLogTableOnly(); };
        if (stSel) stSel.onchange = function () { mosQLogStatus = stSel.value; refreshDNSQueryLogTableOnly(); };
        document.getElementById('mos-qlog-ref').onclick = refreshDNSQueryLogTableOnly;
        var togBtn = document.getElementById('mos-qlog-toggle');
        if (togBtn) togBtn.onclick = async function () {
          try {
            var r = await api('/dns/querylog', {
              method: 'POST',
              headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify({ action: 'toggle', enabled: !qlEnabled })
            });
            toast(r.message || '状态已更新');
            loadMosDNSLogsPage();
          } catch (e) { toast(e.message, true); }
        };
        document.getElementById('mos-qlog-auto').onclick = function () {
          mosQLogAuto = !mosQLogAuto;
          loadMosDNSLogsPage();
        };
        document.getElementById('mos-qlog-clr').onclick = async function () {
          try {
            await api('/dns/querylog', { method: 'DELETE' });
            toast('已清空实时查询明细');
            refreshDNSQueryLogTableOnly();
          } catch (e) { toast(e.message, true); }
        };
        if (mosQLogAuto) {
          mosQLogTimer = setInterval(refreshDNSQueryLogTableOnly, 3000);
        }
      } else {
        document.getElementById('mos-log-ref').onclick = loadMosDNSLogsPage;
        document.getElementById('mos-log-mode').onclick = function () { mosLogRawMode = !mosLogRawMode; loadMosDNSLogsPage(); };
        var capBtn = document.getElementById('mos-cap-btn');
        if (capBtn) capBtn.onclick = async function () {
          var secEl = document.getElementById('mos-cap-sec');
          var sec = secEl ? (parseInt(secEl.value, 10) || 60) : 60;
          if (sec < 10) sec = 10;
          if (sec > 3600) sec = 3600;
          try {
            var r = await api('/dns/debug-capture', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ enable: !cap.active, duration_sec: sec }) });
            toast(r.message || '状态已更新');
            loadMosDNSLogsPage();
          } catch (e) { toast(e.message, true); }
        };
      }

      var leakBtn = document.getElementById('mos-leak-run');
      if (leakBtn) {
        leakBtn.onclick = async function () {
          var out = document.getElementById('mos-log-res');
          leakBtn.disabled = true;
          out.innerHTML = '正在通过 Google / Akamai 权威 DNS 实测海外递归出口与 ECS…';
          try {
            var r = await api('/dns/leak-test');
            var stCls = r.status === 'clean' ? 'ok' : (r.status === 'leak' ? 'bad' : 'warn');
            var stIcon = r.status === 'clean' ? '✅ ' : (r.status === 'leak' ? '❌ ' : '⚠️ ');
            var resChips = (r.resolvers || []).map(function (it) {
              if (it.error) return '<span class="wis-pill warn" style="font-size:11px">' + esc(it.source) + ': 超时</span>';
              var cCls = it.is_cn ? 'bad' : 'ok';
              var txt = it.source + ' ' + (it.ip || '-') + (it.ecs ? (' · ECS ' + it.ecs) : '') + (it.isp ? (' · ' + it.isp) : '') + (it.is_cn ? ' (国内泄漏)' : ' (海外)');
              return '<span class="wis-pill ' + cCls + ' wis-mono" style="font-size:11px">' + esc(txt) + '</span>';
            }).join(' ');
            var pr = r.protection || {};
            var protHtml =
              '<span class="wis-pill ' + (pr.encrypted_foreign ? 'ok' : 'warn') + '" style="font-size:10.5px">' + (pr.encrypted_foreign ? '海外加密上游' : '明文上游') + '</span> ' +
              '<span class="wis-pill ' + (pr.block_svcb ? 'ok' : '') + '" style="font-size:10.5px">' + (pr.block_svcb ? '已屏蔽 HTTPS/SVCB' : '未屏蔽 SVCB') + '</span>';
            out.innerHTML =
              '<div style="display:flex;flex-direction:column;gap:8px">' +
                '<div class="wis-row" style="justify-content:space-between;flex-wrap:wrap;gap:8px">' +
                  '<div class="wis-row" style="gap:8px"><span class="wis-pill ' + stCls + '" style="font-weight:700">' + stIcon + esc(r.verdict || '') + '</span><span style="color:var(--w-fg)">' + esc(r.summary || '') + '</span></div>' +
                  '<div class="wis-row" style="gap:6px">' + protHtml + '</div>' +
                '</div>' +
                '<div class="wis-row" style="flex-wrap:wrap;gap:6px">' + resChips + '</div>' +
              '</div>';
          } catch (e) {
            out.innerHTML = '<span class="wis-pill bad">检测失败：' + esc(e.message) + '</span>';
          } finally {
            leakBtn.disabled = false;
          }
        };
      }
      document.getElementById('mos-log-run').onclick = async function () {
        var dom = (document.getElementById('mos-log-dom').value || '').trim();
        var qt = document.getElementById('mos-log-qt').value;
        var out = document.getElementById('mos-log-res');
        out.innerHTML = '正在拨测…';
        try {
          var r = await api('/dns/test', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ domain: dom, qtype: qt }) });
          var ipsHtml = (r.ips && r.ips.length) ? fmtCompactIPChips(r.ips, 3) : ('<span class="wis-mono" style="color:var(--w-muted)">' + esc(r.error || '无记录') + '</span>');
          var badge = r.ok ? (r.is_fakeip ? '<span class="wis-pill acc">Fake-IP 代理</span>' : '<span class="wis-pill ok">直连 / 真实 IP</span>') : '<span class="wis-pill bad">拦截或失败</span>';
          out.innerHTML =
            '<div class="wis-row" style="justify-content:space-between;flex-wrap:wrap;gap:10px">' +
              '<div class="wis-row" style="gap:10px">' +
                '<span style="font-size:18px;font-weight:700;color:var(--w-ok)" class="wis-mono">' + esc(r.latency_ms) + ' ms</span>' +
                badge +
                '<span class="wis-mono" style="color:var(--w-fg)">' + esc(r.domain) + ' (' + esc(r.qtype || qt) + ')</span>' +
              '</div>' +
              '<div>' + ipsHtml + '</div>' +
            '</div>';
          if (mosLogTabMode === 'querylog') setTimeout(refreshDNSQueryLogTableOnly, 300);
        } catch (e) { out.innerHTML = '<span class="wis-pill bad">' + esc(e.message) + '</span>'; }
      };
    } catch (e) {
      if (!isViewLoadCurrent(loadToken)) return;
      root.innerHTML = '<div class="wis-card"><div class="wis-pill bad">' + esc(e.message) + '</div></div>';
    }
  }

  var mosRuleKind = 'direct';
  async function loadMosDNSRulesPage() {
    var root = document.getElementById('wis-custom-view');
    if (!root) return;
    var loadToken = beginViewLoad();
    root.innerHTML = '<div class="wis-card"><div class="wis-sub">正在加载 MosDNS 规则与名单...</div></div>';
    try {
      var res = await Promise.all([api('/dns/status'), api('/dns/rules')]);
      if (!isViewLoadCurrent(loadToken)) return;
      var st = res[0] || {}, rr = res[1] || {}, rs = st.rule_stats || {};
      var cfg = JSON.parse(JSON.stringify(st.config || {}));
      if (!cfg.rule_urls) cfg.rule_urls = {};
      if (!Array.isArray(cfg.custom_rulesets)) cfg.custom_rulesets = [];
      var defURLs = st.default_rule_urls || {};
      var ruleSets = [
        { key: 'enable_cn', stat: 'geosite_cn', title: '国内直连', tag: '直连加速', desc: '国内常见域名直接返回国内真实 IP，不绕行代理内核' },
        { key: 'enable_apple_cn', stat: 'apple_cn', title: '苹果国内直连', tag: '直连加速', desc: 'AppStore、iCloud 及苹果国内 CDN 走本地直连' },
        { key: 'enable_microsoft_cn', stat: 'microsoft_cn', title: '微软国内直连', tag: '直连加速', desc: 'Windows 更新、Office CDN、Bing 国内版直连' },
        { key: 'enable_google_cn', stat: 'google_cn', title: 'Google 国内直连', tag: '直连加速', desc: 'Google 字体、下载镜像等国内节点资源直连' },
        { key: 'enable_non_cn', stat: 'geosite_non_cn', title: '海外代理名单', tag: '交由代理', desc: '明确海外域名直接发 Fake-IP/境外 IP，交由代理分流' },
        { key: 'enable_ad_block', stat: 'ad_block', title: 'DNS 广告拦截', tag: '源头拦截', desc: '命中开源广告/追踪库直接返回空域名（按需开启）' },
        { key: 'enable_pcdn_block', stat: 'pcdn_domains', title: 'PCDN 屏蔽', tag: '源头拦截', desc: '拦截视频与网盘 PCDN 调度域名，防止偷跑上行带宽' },
        { key: 'enable_auto_learn', stat: 'learned_cn', title: '白盒路由自动学习', tag: '智能学习', desc: '双向记忆直连/代理 + 国内无解析自动纠偏（7 天 TTL · 5000 LRU · 支持人工锁定）' }
      ];
      var actionLabels = { direct: '直连加速', proxy: '交由代理', realip: '境外真实IP', block: '源头拦截' };
      var customCardsHtml = cfg.custom_rulesets.map(function (cr, idx) {
        var sid = String(cr.id || '').toLowerCase().replace(/[^a-z0-9_-]/g, '');
        var cnt = Number(rs['custom_' + sid] || 0).toLocaleString();
        var tag = actionLabels[cr.action] || '交由代理';
        return '<div class="wis-tile" style="display:flex;flex-direction:column;justify-content:space-between;gap:12px;padding:14px 16px">' +
          '<div>' +
            '<div class="wis-row" style="justify-content:space-between;align-items:baseline;gap:8px;margin-bottom:6px">' +
              '<span style="font-size:14px;font-weight:600;color:var(--w-fg)">' + esc(cr.name || cr.id) + '</span>' +
              '<span class="wis-muted" style="font-size:12px;white-space:nowrap">' + cnt + ' 条</span>' +
            '</div>' +
            '<div class="wis-muted wis-mono" style="font-size:11.5px;line-height:1.45;word-break:break-all;margin-bottom:6px">' + esc(cr.url || '未设置链接') + '</div>' +
          '</div>' +
          '<div class="wis-row" style="justify-content:space-between;align-items:center;gap:6px">' +
            '<span class="wis-pill ' + (cr.enabled ? 'ok' : '') + '">' + (cr.enabled ? '已启用' : '已关闭') + ' · ' + tag + '</span>' +
            '<div class="wis-row" style="gap:6px">' +
              '<button class="wis-btn sm mos-cr-upd" data-id="custom_' + esc(sid) + '" style="padding:3px 8px;font-size:11.5px">拉取</button>' +
              '<button class="wis-btn sm danger mos-cr-del" data-idx="' + idx + '" style="padding:3px 8px;font-size:11.5px">删</button>' +
              '<input type="checkbox" class="mos-cr-chk" data-idx="' + idx + '" ' + (cr.enabled ? 'checked' : '') + '>' +
            '</div>' +
          '</div>' +
        '</div>';
      }).join('');
      var urlRowsHtml = [
        ['geosite_cn', '国内直连 (geosite_cn)'],
        ['apple_cn', '苹果国内 (apple_cn)'],
        ['microsoft_cn', '微软国内 (microsoft_cn)'],
        ['google_cn', 'Google 国内 (google_cn)'],
        ['geosite_non_cn', '海外代理 (geosite_non_cn)'],
        ['ad_block', '广告拦截 (ad_block)'],
        ['geoip_cn', '国内 IP 段 (geoip_cn)']
      ].map(function (u) {
        return '<div style="display:grid;grid-template-columns:190px 1fr;gap:10px;align-items:center;margin-bottom:8px">' +
          '<span class="wis-sub" style="font-size:12.5px">' + u[1] + '</span>' +
          '<input class="wis-inp wis-mono mos-rurl-inp" data-k="' + u[0] + '" value="' + esc(cfg.rule_urls[u[0]] || '') + '" placeholder="默认：' + esc(defURLs[u[0]] || '') + '" style="width:100%;box-sizing:border-box;font-size:12px">' +
        '</div>';
      }).join('');
      var tabs = [
        ['direct', '强制直连 (' + (rs.direct_domains || 0) + ')'],
        ['proxy', '强制代理 (' + (rs.proxy_domains || 0) + ')'],
        ['realip', '强制境外真实 IP (' + (rs.realip_domains || 0) + ')'],
        ['learned', '自学习国内 (' + (rs.learned_cn || 0) + ')'],
        ['block', '自定义屏蔽 (' + (rs.block_domains || 0) + ')'],
        ['pcdn', 'PCDN 名单 (' + (rs.pcdn_domains || 0) + ')'],
        ['hosts', '自定义 Hosts (' + (rs.hosts || 0) + ')']
      ];
      var placeholders = {
        direct: '每行一条，最高优先级直连（不进代理），例如：\ndomain:example.cn\nfull:api.example.com',
        proxy: '每行一条，最高优先级走代理（覆盖上方直连规则，交由分流规则选节点），例如：\ndomain:openai.com\nfull:copilot.microsoft.com',
        realip: '每行一条，Fake-IP 模式下也强制返回境外真实 IP，例如：\ndomain:stun.l.google.com',
        learned: '由 Real-IP 智能分流自动学习收录的国内域名（每行一条 full:xxx），可随时手动删改或清空保存',
        block: '每行一条，命中后返回 NXDOMAIN，例如：\ndomain:ads.example.com',
        pcdn: '每行一条，命中后返回 NXDOMAIN 拦截 PCDN 调度，例如：\ndomain:szbdyd.com\ndomain:mcdn.bilivideo.cn',
        hosts: '每行一条，Hosts 格式（域名 IP），例如：\nrouter.lan 192.168.0.1\nnas.home 192.168.0.10'
      };
      root.innerHTML =
        '<div class="wis-card" style="margin-bottom:14px">' +
          '<div class="wis-row" style="justify-content:space-between;flex-wrap:wrap;gap:10px;margin-bottom:12px">' +
            '<div><div class="wis-h3">DNS 规则集与自定义远程名单</div><div class="wis-sub">离线 CN IP 段 ' + Number(rs.geoip_cn || 0).toLocaleString() + ' 条 · 关闭的规则集不加载进内存以保持高吞吐</div></div>' +
            '<div class="wis-row" style="gap:8px;flex-wrap:wrap">' +
              '<button class="wis-btn sm" id="mos-add-cr-tog">＋ 添加自定义规则</button>' +
              '<button class="wis-btn sm" id="mos-urls-tog">更换规则库源</button>' +
              '<button class="wis-btn sm" id="mos-geo-upd">立即更新全部规则库</button>' +
              '<button class="wis-btn sm pri" id="mos-rset-save">保存并生效</button>' +
            '</div>' +
          '</div>' +
          '<div class="wis-tile" style="margin-bottom:14px;display:flex;justify-content:space-between;align-items:center;gap:12px;flex-wrap:wrap;padding:10px 14px">' +
            '<div style="display:flex;align-items:center;gap:12px;flex-wrap:wrap">' +
              '<label style="display:inline-flex;align-items:center;gap:6px;font-size:13px;font-weight:700;cursor:pointer"><input type="checkbox" id="mos-auto-geo" ' + (cfg.auto_update_geo ? 'checked' : '') + '> 定时自动更新规则库</label>' +
              '<select id="mos-auto-geo-hrs" class="wis-sel" style="height:30px;padding:2px 8px;font-size:12px">' +
                [[168, '每 1 星期（默认推荐）'], [72, '每 3 天'], [24, '每 24 小时'], [336, '每 2 星期']].map(function (o) {
                  var curH = Number(cfg.auto_update_geo_hours || 168);
                  return '<option value="' + o[0] + '" ' + (curH === o[0] ? 'selected' : '') + '>' + o[1] + '</option>';
                }).join('') +
              '</select>' +
              '<span class="wis-muted" style="font-size:12px">上次更新：' + (cfg.last_geo_update_at ? new Date(cfg.last_geo_update_at * 1000).toLocaleString() : '尚未记录') + '</span>' +
            '</div>' +
            '<span class="wis-muted" style="font-size:11.5px">含 geosite_cn / geoip_cn / 广告库及自定义远程库，支持在「更换规则库源」中自由替换下载源</span>' +
          '</div>' +
          '<div id="mos-add-cr-box" style="display:none;padding:12px 14px;border-radius:12px;background:var(--w-fill);margin-bottom:14px">' +
            '<div style="font-size:13px;font-weight:600;margin-bottom:8px">新增自定义远程规则集（纯文本每行一条域名，支持 domain:/full: 前缀）</div>' +
            '<div style="display:grid;grid-template-columns:160px 140px 1fr auto;gap:8px;align-items:center">' +
              '<input id="mos-cr-name" class="wis-inp" placeholder="规则名称（如 私有直连）" style="width:100%;box-sizing:border-box">' +
              '<select id="mos-cr-act" class="wis-inp" style="width:100%;box-sizing:border-box"><option value="direct">直连加速</option><option value="proxy">交由代理</option><option value="realip">境外真实IP</option><option value="block">源头拦截</option></select>' +
              '<input id="mos-cr-url" class="wis-inp wis-mono" placeholder="规则获取链接 https://..." style="width:100%;box-sizing:border-box">' +
              '<button class="wis-btn sm pri" id="mos-cr-add">添加并拉取</button>' +
            '</div>' +
          '</div>' +
          '<div id="mos-urls-box" style="display:none;padding:12px 14px;border-radius:12px;background:var(--w-fill);margin-bottom:14px">' +
            '<div class="wis-row" style="justify-content:space-between;margin-bottom:10px"><span style="font-size:13px;font-weight:600">自定义内置规则集获取链接（留空则使用默认开源源）</span><button class="wis-btn sm pri" id="mos-urls-save">保存链接</button></div>' +
            urlRowsHtml +
          '</div>' +
          '<div style="padding:10px 14px;border-radius:12px;background:var(--w-fill);margin-bottom:14px;font-size:12.5px;line-height:1.65;color:var(--w-muted)">' +
            '<strong style="color:var(--w-fg);font-weight:600">与「代理分流规则」的关系（职责解耦 · 不会打架，不是互斥）：</strong>' +
            'DNS 规则是<strong style="color:var(--w-fg);font-weight:500">第 1 道门</strong>，只决定域名返回「国内真实 IP（直出不进代理）」还是「Fake-IP / 境外 IP（进入代理）」；代理分流规则是<strong style="color:var(--w-fg);font-weight:500">第 2 道门</strong>，只决定进入代理后的流量走哪国节点。' +
            '若开启了某项直连（如微软国内直连）但又想让其中个别子域名走代理节点，只需把该子域名填入下方「强制代理」名单即可覆盖。' +
          '</div>' +
          '<div style="display:grid;grid-template-columns:repeat(auto-fill,minmax(265px,1fr));gap:12px">' +
            ruleSets.map(function (item) {
              var on = !!cfg[item.key];
              var cnt = Number(rs[item.stat] || 0).toLocaleString();
              return '<div class="wis-tile" style="display:flex;flex-direction:column;justify-content:space-between;gap:12px;padding:14px 16px">' +
                '<div>' +
                  '<div class="wis-row" style="justify-content:space-between;align-items:baseline;gap:8px;margin-bottom:6px">' +
                    '<span style="font-size:14px;font-weight:600;color:var(--w-fg)">' + item.title + '</span>' +
                    '<span class="wis-muted" style="font-size:12px;white-space:nowrap">' + cnt + ' 条</span>' +
                  '</div>' +
                  '<div class="wis-muted" style="font-size:12.5px;line-height:1.5">' + item.desc + '</div>' +
                '</div>' +
                '<div class="wis-row" style="justify-content:space-between;align-items:center">' +
                  '<span class="wis-pill ' + (on ? 'ok' : '') + '" data-rset-pill="' + item.key + '">' + (on ? '已启用' : '已关闭') + ' · ' + item.tag + '</span>' +
                  '<input type="checkbox" class="mos-rset-chk" data-key="' + item.key + '" data-tag="' + item.tag + '" ' + (on ? 'checked' : '') + '>' +
                '</div>' +
              '</div>';
            }).join('') +
            customCardsHtml +
          '</div>' +
        '</div>' +
        '<div class="wis-card">' +
          '<div class="wis-row" style="justify-content:space-between;flex-wrap:wrap;gap:10px;margin-bottom:12px">' +
            '<div><div class="wis-h3">自定义分流与屏蔽名单</div><div class="wis-sub">最高优先级，优先于上方内置规则集生效</div></div>' +
            '<div class="wis-row" style="gap:6px">' +
              (mosRuleKind === 'learned' ? '<button class="wis-btn sm" id="mos-learn-sync">立即同步自学习</button>' : '') +
              '<button class="wis-btn sm pri" id="mos-rsave">保存当前名单并重载</button>' +
            '</div>' +
          '</div>' +
          '<div class="wis-row" style="gap:6px;flex-wrap:wrap;margin-bottom:12px" id="mos-rtabs">' +
            tabs.map(function (t) { return '<button class="wis-btn sm ' + (mosRuleKind === t[0] ? 'pri' : '') + '" data-k="' + t[0] + '">' + t[1] + '</button>'; }).join('') +
          '</div>' +
          '<textarea id="mos-reditor" class="wis-inp wis-mono" style="width:100%;box-sizing:border-box;min-height:240px;font-size:12.5px;line-height:1.55" placeholder="' + esc(placeholders[mosRuleKind] || '') + '">' + esc((rr.rules && rr.rules[mosRuleKind]) || '') + '</textarea>' +
        '</div>' +
        '<div class="wis-card" style="margin-top:14px" id="mos-learner-card">' +
          '<div class="wis-row" style="justify-content:space-between;flex-wrap:wrap;gap:10px;margin-bottom:12px">' +
            '<div><div class="wis-h3">白盒路由自动学习（记忆直连 · 记忆代理 · 纠偏层）</div><div class="wis-sub" id="ml-meta">自动按 7 天 TTL 过期与 5000 条 LRU 淘汰，人工锁定条目永不过期</div></div>' +
            '<div class="wis-row" style="gap:6px;flex-wrap:wrap">' +
              '<button class="wis-btn sm" id="ml-sync">立即同步学习</button>' +
              '<button class="wis-btn sm danger" id="ml-clear">清空非锁定</button>' +
            '</div>' +
          '</div>' +
          '<div class="wis-row" style="gap:8px;flex-wrap:wrap;margin-bottom:10px;align-items:center">' +
            '<button class="wis-btn sm pri ml-cat" data-c="all">全部 <span id="ml-c-all">0</span></button>' +
            '<button class="wis-btn sm ml-cat" data-c="direct">记忆直连 <span id="ml-c-direct">0</span></button>' +
            '<button class="wis-btn sm ml-cat" data-c="proxy">记忆代理 <span id="ml-c-proxy">0</span></button>' +
            '<button class="wis-btn sm ml-cat" data-c="override">国内纠偏 <span id="ml-c-override">0</span></button>' +
            '<button class="wis-btn sm ml-cat" data-c="pinned">已锁定 <span id="ml-c-pinned">0</span></button>' +
            '<input class="wis-inp" id="ml-q" placeholder="搜索已学习域名…" style="flex:1;min-width:160px;max-width:260px;font-size:12px">' +
          '</div>' +
          '<div id="ml-list" style="max-height:320px;overflow:auto;border:1px solid var(--w-line);border-radius:10px;padding:6px">加载中…</div>' +
        '</div>';
      (function initDNSLearnerPanel() {
        var curCat = 'all', qTimer = null;
        var catBadge = { direct: '<span class="wis-pill ok">记忆直连</span>', proxy: '<span class="wis-pill warn">记忆代理</span>', override: '<span class="wis-pill err">纠偏转代理</span>' };
        var srcName = { learn_cn: '探测国内IP', learn_proxy: '探测非国内IP', learn_override: '国内NXDOMAIN纠偏', legacy_cn: '历史迁移', manual: '手动锁定' };
        async function loadLearner() {
          var qEl = document.getElementById('ml-q');
          var qVal = qEl ? qEl.value.trim() : '';
          var box = document.getElementById('ml-list');
          if (!box) return;
          try {
            var res = await api('/dns/learner?category=' + encodeURIComponent(curCat) + '&q=' + encodeURIComponent(qVal));
            var c = res.counts || {};
            var setTxt = function (id, v) { var el = document.getElementById(id); if (el) el.textContent = String(v || 0); };
            setTxt('ml-c-all', res.total || 0);
            setTxt('ml-c-direct', c.direct || 0);
            setTxt('ml-c-proxy', c.proxy || 0);
            setTxt('ml-c-override', c.override || 0);
            setTxt('ml-c-pinned', c.pinned || 0);
            var entries = res.entries || [];
            if (!entries.length) {
              box.innerHTML = '<div class="wis-muted" style="padding:18px;text-align:center">暂无匹配的学习记录</div>';
              return;
            }
            box.innerHTML = entries.map(function (e) {
              var nextCat = e.category === 'direct' ? 'proxy' : 'direct';
              return '<div style="display:flex;justify-content:space-between;align-items:center;gap:8px;padding:7px 10px;border-bottom:1px solid var(--w-line);font-size:12.5px">' +
                '<div style="min-width:0;flex:1">' +
                  '<span class="wis-mono" style="font-weight:600;word-break:break-all">' + esc(e.domain) + '</span> ' +
                  (catBadge[e.category] || '') + ' ' +
                  (e.pinned ? '<span class="wis-pill">已锁定</span> ' : '') +
                  '<span class="wis-muted" style="font-size:11.5px">' + esc(srcName[e.source] || e.source || '') + ' · 命中 ' + (e.hits || 1) + ' 次</span>' +
                '</div>' +
                '<div class="wis-row" style="gap:4px;flex:0 0 auto">' +
                  '<button class="wis-btn sm ml-pin" data-d="' + esc(e.domain) + '" data-p="' + (e.pinned ? '0' : '1') + '" style="padding:2px 7px;font-size:11px">' + (e.pinned ? '解锁' : '锁定') + '</button>' +
                  '<button class="wis-btn sm ml-flip" data-d="' + esc(e.domain) + '" data-c="' + nextCat + '" style="padding:2px 7px;font-size:11px">改' + (nextCat === 'direct' ? '直连' : '代理') + '</button>' +
                  '<button class="wis-btn sm danger ml-del" data-d="' + esc(e.domain) + '" style="padding:2px 7px;font-size:11px">删</button>' +
                '</div>' +
              '</div>';
            }).join('');
            box.querySelectorAll('.ml-pin').forEach(function (btn) {
              btn.onclick = async function () {
                try {
                  await api('/dns/learner/upsert', { method: 'POST', body: JSON.stringify({ domain: btn.dataset.d, pinned: btn.dataset.p === '1' }) });
                  toast(btn.dataset.p === '1' ? '已锁定，永不过期' : '已解除锁定');
                  loadLearner();
                } catch (err) { toast(err.message, true); }
              };
            });
            box.querySelectorAll('.ml-flip').forEach(function (btn) {
              btn.onclick = async function () {
                try {
                  await api('/dns/learner/upsert', { method: 'POST', body: JSON.stringify({ domain: btn.dataset.d, category: btn.dataset.c, pinned: true }) });
                  toast('已切换并锁定为' + (btn.dataset.c === 'direct' ? '直连' : '代理'));
                  loadLearner();
                } catch (err) { toast(err.message, true); }
              };
            });
            box.querySelectorAll('.ml-del').forEach(function (btn) {
              btn.onclick = async function () {
                try {
                  await api('/dns/learner/delete', { method: 'POST', body: JSON.stringify({ domain: btn.dataset.d }) });
                  loadLearner();
                } catch (err) { toast(err.message, true); }
              };
            });
          } catch (err) {
            box.innerHTML = '<div class="wis-muted" style="padding:12px">加载失败：' + esc(err.message) + '</div>';
          }
        }
        root.querySelectorAll('.ml-cat').forEach(function (b) {
          b.onclick = function () {
            curCat = b.dataset.c;
            root.querySelectorAll('.ml-cat').forEach(function (x) { x.classList.toggle('pri', x === b); });
            loadLearner();
          };
        });
        var qInp = document.getElementById('ml-q');
        if (qInp) qInp.oninput = function () { clearTimeout(qTimer); qTimer = setTimeout(loadLearner, 200); };
        var syncBtn = document.getElementById('ml-sync');
        if (syncBtn) syncBtn.onclick = async function () {
          syncBtn.disabled = true;
          try { var r = await api('/dns/learner/sync', { method: 'POST' }); toast(r.message || '同步完成'); loadLearner(); }
          catch (err) { toast(err.message, true); }
          finally { syncBtn.disabled = false; }
        };
        var clrBtn = document.getElementById('ml-clear');
        if (clrBtn) clrBtn.onclick = async function () {
          if (!confirm('确认清空当前分类下所有未锁定的学习记录？')) return;
          try {
            var r = await api('/dns/learner/clear', { method: 'POST', body: JSON.stringify({ category: curCat === 'pinned' ? 'all' : curCat, include_pinned: false }) });
            toast('已清理 ' + (r.removed || 0) + ' 条非锁定记录');
            loadLearner();
          } catch (err) { toast(err.message, true); }
        };
        loadLearner();
      })();
      var autoGeoChk = document.getElementById('mos-auto-geo');
      var autoGeoSel = document.getElementById('mos-auto-geo-hrs');
      async function saveAutoGeoPrefs() {
        cfg.auto_update_geo = !!(autoGeoChk && autoGeoChk.checked);
        cfg.auto_update_geo_hours = Number((autoGeoSel && autoGeoSel.value) || 168);
        try {
          await api('/dns/config', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(cfg) });
          toast(cfg.auto_update_geo ? ('已开启定时自动更新（周期 ' + (cfg.auto_update_geo_hours / 24) + ' 天）') : '已关闭规则库定时自动更新');
        } catch (e) { toast(e.message, true); }
      }
      if (autoGeoChk) autoGeoChk.onchange = saveAutoGeoPrefs;
      if (autoGeoSel) autoGeoSel.onchange = saveAutoGeoPrefs;
      document.getElementById('mos-add-cr-tog').onclick = function () {
        var bx = document.getElementById('mos-add-cr-box');
        bx.style.display = bx.style.display === 'none' ? '' : 'none';
      };
      document.getElementById('mos-urls-tog').onclick = function () {
        var bx = document.getElementById('mos-urls-box');
        bx.style.display = bx.style.display === 'none' ? '' : 'none';
      };
      document.getElementById('mos-urls-save').onclick = async function () {
        cfg.rule_urls = {};
        root.querySelectorAll('.mos-rurl-inp').forEach(function (inp) {
          var v = (inp.value || '').trim();
          if (v) cfg.rule_urls[inp.dataset.k] = v;
        });
        try {
          var r = await api('/dns/config', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(cfg) });
          toast(r.message || '自定义规则链接已保存');
          loadMosDNSRulesPage();
        } catch (e) { toast(e.message, true); }
      };
      document.getElementById('mos-cr-add').onclick = async function () {
        var name = (document.getElementById('mos-cr-name').value || '').trim();
        var action = document.getElementById('mos-cr-act').value;
        var url = (document.getElementById('mos-cr-url').value || '').trim();
        if (!name || !/^https?:\/\//i.test(url)) return toast('请填写名称和有效的 http(s):// 规则链接', true);
        var id = 'r' + Date.now().toString(36);
        cfg.custom_rulesets.push({ id: id, name: name, action: action, url: url, enabled: true });
        try {
          await api('/dns/config', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(cfg) });
          toast('已添加，正在拉取远程规则...');
          var ur = await api('/dns/rules/update-geo', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ id: 'custom_' + id }) });
          toast(ur.message || '已拉取并生效');
          loadMosDNSRulesPage();
        } catch (e) { toast(e.message, true); }
      };
      root.querySelectorAll('.mos-cr-del').forEach(function (b) {
        b.onclick = async function () {
          cfg.custom_rulesets.splice(Number(b.dataset.idx), 1);
          try {
            await api('/dns/config', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(cfg) });
            toast('已删除自定义规则集');
            loadMosDNSRulesPage();
          } catch (e) { toast(e.message, true); }
        };
      });
      root.querySelectorAll('.mos-cr-upd').forEach(function (b) {
        b.onclick = async function () {
          toast('正在拉取规则...');
          try {
            var r = await api('/dns/rules/update-geo', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ id: b.dataset.id }) });
            toast(r.message || '更新完成');
            loadMosDNSRulesPage();
          } catch (e) { toast(e.message, true); }
        };
      });
      root.querySelectorAll('.mos-rset-chk').forEach(function (chk) {
        chk.onchange = function () {
          var p = root.querySelector('[data-rset-pill="' + chk.dataset.key + '"]');
          if (p) {
            p.className = 'wis-pill ' + (chk.checked ? 'ok' : '');
            p.textContent = (chk.checked ? '已启用' : '已关闭') + ' · ' + chk.dataset.tag;
          }
        };
      });
      document.getElementById('mos-rtabs').querySelectorAll('[data-k]').forEach(function (b) {
        b.onclick = function () { mosRuleKind = b.dataset.k; loadMosDNSRulesPage(); };
      });
      document.getElementById('mos-rset-save').onclick = async function () {
        root.querySelectorAll('.mos-rset-chk').forEach(function (chk) {
          cfg[chk.dataset.key] = chk.checked;
        });
        root.querySelectorAll('.mos-cr-chk').forEach(function (chk) {
          var idx = Number(chk.dataset.idx);
          if (cfg.custom_rulesets[idx]) cfg.custom_rulesets[idx].enabled = chk.checked;
        });
        try {
          var r = await api('/dns/config', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(cfg) });
          toast(r.message || '规则集开关已保存并重载 MosDNS');
          loadMosDNSRulesPage();
        } catch (e) { toast(e.message, true); }
      };
      var lsBtn = document.getElementById('mos-learn-sync');
      if (lsBtn) lsBtn.onclick = async function () {
        try {
          var r = await api('/dns/learn/sync', { method: 'POST' });
          toast(r.message || '同步完成');
          loadMosDNSRulesPage();
        } catch (e) { toast(e.message, true); }
      };
      document.getElementById('mos-rsave').onclick = async function () {
        try {
          var r = await api('/dns/rules', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ kind: mosRuleKind, content: document.getElementById('mos-reditor').value }) });
          toast(r.message || '已保存并重载 MosDNS');
          loadMosDNSRulesPage();
        } catch (e) { toast(e.message, true); }
      };
      document.getElementById('mos-geo-upd').onclick = async function () {
        toast('正在从开源仓库更新全部 7 套 DNS 规则集，请稍候...');
        try {
          var r = await api('/dns/rules/update-geo', { method: 'POST' });
          toast(r.message || '更新完成');
          loadMosDNSRulesPage();
        } catch (e) { toast(e.message, true); }
      };
    } catch (e) {
      if (!isViewLoadCurrent(loadToken)) return;
      root.innerHTML = '<div class="wis-card"><div class="wis-pill bad">' + esc(e.message) + '</div></div>';
    }
  }

  async function loadMosDNSUpstreamsPage() {
    var root = document.getElementById('wis-custom-view');
    if (!root) return;
    var loadToken = beginViewLoad();
    root.innerHTML = '<div class="wis-card"><div class="wis-sub">正在加载 MosDNS 上游配置...</div></div>';
    try {
      var res = await Promise.all([api('/dns/status'), api('/proxies').catch(function () { return {}; })]);
      if (!isViewLoadCurrent(loadToken)) return;
      var st = res[0] || {}, pxResp = res[1] || {};
      var cfg = JSON.parse(JSON.stringify(st.config || {}));
      var pxMap = pxResp.proxies || pxResp || {};
      var groupNames = [], nodeNames = [];
      Object.keys(pxMap).forEach(function (k) {
        var it = pxMap[k];
        if (!it || typeof it !== 'object' || k === 'DIRECT' || k === 'REJECT' || k === 'GLOBAL' || k === 'PASS' || k === 'COMPATIBLE') return;
        var tp = String(it.type || '').toLowerCase();
        if (tp === 'selector' || tp === 'urltest' || tp === 'fallback' || tp === 'loadbalance') groupNames.push(k);
        else if (tp && tp !== 'direct' && tp !== 'reject' && tp !== 'rejectdrop' && tp !== 'pass') nodeNames.push(k);
      });
      groupNames.sort();
      nodeNames.sort();

      function buildProxyOptions(u) {
        var cur = !u.use_proxy ? '__direct__' : (u.proxy_node || '__default__');
        var html = '<option value="__direct__"' + (cur === '__direct__' ? ' selected' : '') + '>直连（不走代理）</option>' +
          '<option value="__default__"' + (cur === '__default__' ? ' selected' : '') + '>代理 · 默认出口 (7890)</option>';
        if (groupNames.length) {
          html += '<optgroup label="指定国家 / 策略组">' + groupNames.map(function (g) {
            return '<option value="' + esc(g) + '"' + (cur === g ? ' selected' : '') + '>' + esc(g) + '</option>';
          }).join('') + '</optgroup>';
        }
        if (nodeNames.length) {
          html += '<optgroup label="指定单个代理节点">' + nodeNames.map(function (n) {
            return '<option value="' + esc(n) + '"' + (cur === n ? ' selected' : '') + '>' + esc(n) + '</option>';
          }).join('') + '</optgroup>';
        }
        return html;
      }

      async function fillLatencies(force) {
        try {
          var r = await api('/dns/upstreams-health' + (force ? '?force=1' : ''));
          var map = {};
          (r.items || []).forEach(function (it) { map[it.group + ':' + it.addr] = it; });
          ['cn', 'foreign'].forEach(function (g) {
            (g === 'cn' ? cfg.cn_upstreams : cfg.foreign_upstreams).forEach(function (u, i) {
              var td = document.getElementById('mu-rtt-' + g + '-' + i);
              var it = map[g + ':' + u.addr];
              if (td && it) {
                td.innerHTML = it.ok
                  ? '<span class="wis-pill ok">' + it.rtt_ms + ' ms</span>'
                  : '<span class="wis-pill ' + (it.enabled ? 'bad' : '') + '">' + (it.enabled ? '超时' : '已停用') + '</span>';
              }
            });
          });
        } catch (_) {}
      }

      function draw() {
        function rows(list, g) {
          return (list || []).map(function (u, i) {
            return '<tr>' +
              '<td style="width:60px;white-space:nowrap"><input type="checkbox" class="mu-en" data-g="' + g + '" data-i="' + i + '" ' + (u.enabled ? 'checked' : '') + '></td>' +
              '<td style="width:190px"><input class="wis-inp mu-lbl" data-g="' + g + '" data-i="' + i + '" value="' + esc(u.label || u.tag) + '" style="width:100%;box-sizing:border-box"></td>' +
              '<td style="min-width:220px"><input class="wis-inp wis-mono mu-addr" data-g="' + g + '" data-i="' + i + '" value="' + esc(u.addr) + '" style="width:100%;box-sizing:border-box"></td>' +
              '<td style="width:190px"><select class="wis-inp mu-pxsel" data-g="' + g + '" data-i="' + i + '" style="width:100%;box-sizing:border-box">' + buildProxyOptions(u) + '</select></td>' +
              '<td class="wis-mono" style="width:92px;white-space:nowrap" id="mu-rtt-' + g + '-' + i + '"><span class="wis-muted">测速中…</span></td>' +
              '<td style="width:52px"><button class="wis-btn sm mu-del" data-g="' + g + '" data-i="' + i + '">删</button></td>' +
            '</tr>';
          }).join('');
        }
        root.innerHTML =
          '<div class="wis-card">' +
            '<div class="wis-row" style="justify-content:space-between;flex-wrap:wrap;gap:8px;margin-bottom:14px">' +
              '<div><div class="wis-h3">DNS 上游服务器管理</div><div class="wis-sub">支持 UDP / TCP / DoT / DoH，可为每条上游独立指定直连、默认代理或任意国家策略组/单节点</div></div>' +
              '<div class="wis-row" style="gap:6px">' +
                '<button class="wis-btn sm" id="mu-probe">刷新延迟</button>' +
                '<button class="wis-btn sm" id="mu-add-cn">＋ 国内上游</button>' +
                '<button class="wis-btn sm" id="mu-add-fg">＋ 境外上游</button>' +
                '<button class="wis-btn sm pri" id="mu-save">保存并重启</button>' +
              '</div>' +
            '</div>' +
            '<div class="wis-sub" style="margin-bottom:6px;font-weight:600">国内直连上游</div>' +
            '<div style="overflow-x:auto;margin-bottom:16px"><table class="wis-tbl"><thead><tr><th>启用</th><th>名称</th><th>上游地址</th><th>代理隧道 / 出口</th><th>延迟</th><th>操作</th></tr></thead><tbody>' + rows(cfg.cn_upstreams, 'cn') + '</tbody></table></div>' +
            '<div class="wis-sub" style="margin-bottom:6px;font-weight:600">境外加密上游</div>' +
            '<div style="overflow-x:auto"><table class="wis-tbl"><thead><tr><th>启用</th><th>名称</th><th>上游地址</th><th>代理隧道 / 出口</th><th>延迟</th><th>操作</th></tr></thead><tbody>' + rows(cfg.foreign_upstreams, 'foreign') + '</tbody></table></div>' +
          '</div>';
        function sync() {
          ['cn', 'foreign'].forEach(function (g) {
            var arr = g === 'cn' ? cfg.cn_upstreams : cfg.foreign_upstreams;
            arr.forEach(function (u, i) {
              var en = root.querySelector('.mu-en[data-g="' + g + '"][data-i="' + i + '"]');
              var lb = root.querySelector('.mu-lbl[data-g="' + g + '"][data-i="' + i + '"]');
              var ad = root.querySelector('.mu-addr[data-g="' + g + '"][data-i="' + i + '"]');
              var ps = root.querySelector('.mu-pxsel[data-g="' + g + '"][data-i="' + i + '"]');
              if (en) u.enabled = en.checked;
              if (lb) u.label = lb.value.trim() || u.tag;
              if (ad) u.addr = ad.value.trim() || u.addr;
              if (ps) {
                if (ps.value === '__direct__') { u.use_proxy = false; u.proxy_node = ''; }
                else if (ps.value === '__default__') { u.use_proxy = true; u.proxy_node = ''; }
                else { u.use_proxy = true; u.proxy_node = ps.value; }
              }
            });
          });
        }
        root.querySelectorAll('.mu-del').forEach(function (b) {
          b.onclick = function () { sync(); (b.dataset.g === 'cn' ? cfg.cn_upstreams : cfg.foreign_upstreams).splice(Number(b.dataset.i), 1); draw(); };
        });
        document.getElementById('mu-add-cn').onclick = function () { sync(); cfg.cn_upstreams.push({ tag: 'cn-' + Date.now(), label: '新国内上游', addr: 'https://223.5.5.5/dns-query', enabled: true, use_proxy: false, proxy_node: '' }); draw(); };
        document.getElementById('mu-add-fg').onclick = function () { sync(); cfg.foreign_upstreams.push({ tag: 'fg-' + Date.now(), label: '新境外上游', addr: 'https://1.1.1.1/dns-query', enabled: true, use_proxy: true, proxy_node: '' }); draw(); };
        document.getElementById('mu-save').onclick = async function () {
          sync();
          try {
            var r = await api('/dns/config', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(cfg) });
            toast(r.message || 'MosDNS 配置已生效');
            loadMosDNSUpstreamsPage();
          } catch (e) { toast(e.message, true); }
        };
        document.getElementById('mu-probe').onclick = async function () {
          toast('正在刷新上游延迟...');
          await fillLatencies(true);
          toast('测速完成');
        };
        fillLatencies(false);
      }
      draw();
    } catch (e) {
      if (!isViewLoadCurrent(loadToken)) return;
      root.innerHTML = '<div class="wis-card"><div class="wis-pill bad">' + esc(e.message) + '</div></div>';
    }
  }

  async function loadMosDNSHealthPage() {
    var root = document.getElementById('wis-custom-view');
    if (!root) return;
    var loadToken = beginViewLoad();
    root.innerHTML = '<div class="wis-card"><div class="wis-sub">正在测速上游延迟...</div></div>';
    try {
      var r = await api('/dns/upstreams-health?force=1');
      if (!isViewLoadCurrent(loadToken)) return;
      var items = r.items || [];
      root.innerHTML =
        '<div class="wis-card">' +
          '<div class="wis-row" style="justify-content:space-between;margin-bottom:12px">' +
            '<div class="wis-h3">上游延迟检测 (' + items.length + ')</div>' +
            '<button class="wis-btn sm pri" id="mh-ref">重新测速</button>' +
          '</div>' +
          '<div style="overflow-x:auto"><table class="wis-tbl"><thead><tr><th>分组</th><th>名称</th><th>地址</th><th>隧道</th><th>延迟</th></tr></thead><tbody>' +
            items.map(function (it) {
              var lat = it.ok ? ('<span class="wis-pill ok wis-mono">' + it.rtt_ms + ' ms</span>') : ('<span class="wis-pill ' + (it.enabled ? 'bad' : '') + '">' + (it.enabled ? '超时' : '已停用') + '</span>');
              return '<tr>' +
                '<td><span class="wis-pill">' + (it.group === 'cn' ? '国内' : '境外') + '</span></td>' +
                '<td style="font-weight:500">' + esc(it.label || it.tag) + '</td>' +
                '<td class="wis-mono" style="font-size:12.5px">' + esc(it.addr) + '</td>' +
                '<td>' + (it.use_proxy ? '<span class="wis-pill acc">SOCKS5</span>' : '<span class="wis-sub">直连</span>') + '</td>' +
                '<td>' + lat + '</td>' +
              '</tr>';
            }).join('') +
          '</tbody></table></div>' +
        '</div>';
      document.getElementById('mh-ref').onclick = loadMosDNSHealthPage;
    } catch (e) {
      if (!isViewLoadCurrent(loadToken)) return;
      root.innerHTML = '<div class="wis-card"><div class="wis-pill bad">' + esc(e.message) + '</div></div>';
    }
  }

  async function loadMosDNSCachePage() {
    var root = document.getElementById('wis-custom-view');
    if (!root) return;
    var loadToken = beginViewLoad();
    root.innerHTML = '<div class="wis-card"><div class="wis-sub">正在加载缓存与开关状态...</div></div>';
    try {
      var st = await api('/dns/status');
      if (!isViewLoadCurrent(loadToken)) return;
      var cfg = JSON.parse(JSON.stringify(st.config || {}));
      var m = st.metrics || {};
      var v6Policy = cfg.ipv6_policy || (cfg.drop_foreign_aaaa ? 'drop_foreign' : 'allow_all');
      var hitRateStr = cfg.cache_enabled ? (Number(m.cache_hit_rate || 0).toFixed(1) + '%') : '已关闭';
      var lazyRate = m.cache_query > 0 ? ((Number(m.cache_lazy_hit || 0) / Number(m.cache_query)) * 100).toFixed(1) + '%' : '0.0%';

      var switches = [
        { id: 'mc-cen', on: !!cfg.cache_enabled, title: '核心缓存', desc: '对国内真实 IP 结果启用内存高速缓存，命中直接回包' },
        { id: 'mc-len', on: !!cfg.lazy_cache_enabled, title: '乐观缓存', desc: '缓存过期时先秒回旧结果，后台静默刷新，体感零延迟' },
        { id: 'mc-den', on: !!cfg.cache_dump_enabled, title: '缓存持久化', desc: '每 10 分钟保存热缓存至磁盘，重启服务后无需重新预热' },
        { id: 'mc-q65', on: !!cfg.block_special_qtypes, title: '类型屏蔽 (HTTPS/SVCB)', desc: '代理与未知域名始终屏蔽 HTTPS/SVCB 防真实 IP 与 ECH 泄漏；国内直连照常解析 HTTPS 保 HTTP/3（全局禁 IPv6 时除外）' },
        { id: 'mc-aln', on: !!cfg.enable_auto_learn, title: '国内域名自学习', desc: 'Real-IP 智能分流查出国内 IP 的未知域名自动收录直连（已学 ' + Number((st.rule_stats && st.rule_stats.learned_cn) || 0) + ' 条）' }
      ];

      root.innerHTML =
        '<div class="wis-card" style="margin-bottom:14px">' +
          '<div class="wis-row" style="justify-content:space-between;flex-wrap:wrap;gap:10px;margin-bottom:14px">' +
            '<div><div class="wis-h3">缓存管理</div><div class="wis-sub">查看 MosDNS 缓存命中率、条目数与内存占用</div></div>' +
            '<div class="wis-row" style="gap:8px">' +
              '<button class="wis-btn sm" id="mc-yaml">查看配置文件</button>' +
              '<button class="wis-btn sm danger" id="mc-flush">清空缓存</button>' +
            '</div>' +
          '</div>' +
          '<div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(210px,1fr));gap:12px">' +
            '<div class="wis-tile" style="padding:14px 16px">' +
              '<div style="font-weight:600;font-size:13.5px;margin-bottom:8px">主缓存（国内直连）</div>' +
              '<div style="font-size:20px;font-weight:700;margin-bottom:6px" class="wis-mono">' + hitRateStr + ' <span style="font-size:12.5px;font-weight:400;color:var(--w-muted)">缓存命中率</span></div>' +
              '<div class="wis-muted" style="font-size:12.5px;line-height:1.7">请求 ' + Number(m.cache_query || 0).toLocaleString() + '<br>条目 ' + Number(m.cache_size || 0).toLocaleString() + ' / ' + Number(cfg.cache_size || 20000).toLocaleString() + '<br>乐观命中 ' + lazyRate + '</div>' +
            '</div>' +
            '<div class="wis-tile" style="padding:14px 16px">' +
              '<div style="font-weight:600;font-size:13.5px;margin-bottom:8px">全局解析统计</div>' +
              '<div style="font-size:20px;font-weight:700;margin-bottom:6px" class="wis-mono">' + Number(m.query_total || 0).toLocaleString() + ' <span style="font-size:12.5px;font-weight:400;color:var(--w-muted)">累计解析</span></div>' +
              '<div class="wis-muted" style="font-size:12.5px;line-height:1.7">失败 ' + (m.err_total || 0) + ' 次<br>并发协程 ' + (m.goroutines || 0) + '<br>内存占用 ' + (m.mem_alloc_mb || 0) + ' MB</div>' +
            '</div>' +
            '<div class="wis-tile" style="padding:14px 16px">' +
              '<div style="font-weight:600;font-size:13.5px;margin-bottom:8px">引擎运行状态</div>' +
              '<div style="font-size:20px;font-weight:700;margin-bottom:6px">' + (st.active ? '运行中' : '已停止') + '</div>' +
              '<div class="wis-muted wis-mono" style="font-size:12.5px;line-height:1.7">' + esc(st.version || 'v5') + '<br>监听 ' + esc(st.listen) + ' · 管理口 :' + st.api_port + '<br>模式：' + (cfg.mode === 'realip' ? '真实 IP 零泄漏' : (cfg.mode === 'realip-geoip' ? '真实 IP 智能分流' : '虚拟 IP 极速')) + '</div>' +
            '</div>' +
          '</div>' +
        '</div>' +
        '<div class="wis-card" style="margin-bottom:14px">' +
          '<div class="wis-row" style="justify-content:space-between;flex-wrap:wrap;gap:10px;margin-bottom:14px">' +
            '<div><div class="wis-h3">功能开关与解析策略</div><div class="wis-sub">管理 DNS 缓存、拦截与分流模式，保存后立即生效</div></div>' +
            '<button class="wis-btn sm pri" id="mc-save">保存并生效</button>' +
          '</div>' +
          '<div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(240px,1fr));gap:12px;margin-bottom:16px">' +
            switches.map(function (sw) {
              return '<div class="wis-tile" style="display:flex;flex-direction:column;justify-content:space-between;gap:14px;padding:14px 16px">' +
                '<div>' +
                  '<div style="font-size:14px;font-weight:600;color:var(--w-fg);margin-bottom:5px">' + sw.title + '</div>' +
                  '<div class="wis-muted" style="font-size:12.5px;line-height:1.5">' + sw.desc + '</div>' +
                '</div>' +
                '<div class="wis-row" style="justify-content:space-between;align-items:center">' +
                  '<span class="wis-pill ' + (sw.on ? 'ok' : '') + '" id="' + sw.id + '-pill">' + (sw.on ? '已启用' : '已关闭') + '</span>' +
                  '<input type="checkbox" id="' + sw.id + '" ' + (sw.on ? 'checked' : '') + '>' +
                '</div>' +
              '</div>';
            }).join('') +
          '</div>' +
          '<div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(240px,1fr));gap:14px;margin-bottom:14px">' +
            '<div><div class="wis-sub" style="margin-bottom:6px">分流解析模式</div><select class="wis-inp" id="mc-mode" style="width:100%;box-sizing:border-box"><option value="fakeip" ' + (cfg.mode === 'fakeip' ? 'selected' : '') + '>Fake-IP（虚 IP 极速分流 · 0 泄漏 · 推荐）</option><option value="realip" ' + (cfg.mode === 'realip' ? 'selected' : '') + '>Real-IP 零泄漏（国内 DoH + 境外直走代理 DoH）</option><option value="realip-geoip" ' + (cfg.mode === 'realip-geoip' ? 'selected' : '') + '>Real-IP 智能分流（未知先查国外 0 泄漏，命中 CN IP 切国内 CDN）</option></select></div>' +
            '<div><div class="wis-sub" style="margin-bottom:6px">IPv6 (AAAA) 策略</div><select class="wis-inp" id="mc-v6" style="width:100%;box-sizing:border-box"><option value="drop_foreign" ' + (v6Policy === 'drop_foreign' ? 'selected' : '') + '>仅丢弃境外 AAAA（国内双栈 · 防 V6 抢跑 · 推荐）</option><option value="allow_all" ' + (v6Policy === 'allow_all' ? 'selected' : '') + '>全部放行 IPv6（国内外完整双栈）</option><option value="drop_all" ' + (v6Policy === 'drop_all' ? 'selected' : '') + '>全局丢弃所有 AAAA（纯 IPv4 模式）</option></select></div>' +
            '<div><div class="wis-sub" style="margin-bottom:6px">日志级别</div><select class="wis-inp" id="mc-log" style="width:100%;box-sizing:border-box"><option value="warn" ' + (cfg.log_level === 'warn' ? 'selected' : '') + '>仅告警（满血性能推荐）</option><option value="error" ' + (cfg.log_level === 'error' ? 'selected' : '') + '>仅错误（最精简）</option><option value="info" ' + (cfg.log_level === 'info' ? 'selected' : '') + '>常规运行日志</option><option value="debug" ' + (cfg.log_level === 'debug' ? 'selected' : '') + '>逐条调试日志（性能降低）</option></select></div>' +
          '</div>' +
          '<div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(200px,1fr));gap:14px;margin-bottom:14px">' +
            '<div><div class="wis-sub" style="margin-bottom:6px">缓存容量上限（条）</div><input class="wis-inp wis-mono" id="mc-csize" type="number" min="1000" max="500000" value="' + cfg.cache_size + '" style="width:100%;box-sizing:border-box"></div>' +
            '<div><div class="wis-sub" style="margin-bottom:6px">乐观缓存宽限（秒）</div><input class="wis-inp wis-mono" id="mc-lttl" type="number" min="0" max="604800" value="' + cfg.lazy_cache_ttl + '" style="width:100%;box-sizing:border-box"></div>' +
            '<div><div class="wis-sub" style="margin-bottom:6px">加密 DNS 引导地址</div><input class="wis-inp wis-mono" id="mc-boot" value="' + esc(cfg.bootstrap_dns || '223.5.5.5') + '" style="width:100%;box-sizing:border-box"></div>' +
          '</div>' +
          '<div class="wis-tile" style="padding:12px 14px">' +
            '<div class="wis-row" style="justify-content:space-between;flex-wrap:wrap;gap:8px;margin-bottom:8px">' +
              '<div><div style="font-size:13.5px;font-weight:600">源 IP 缓存隔离与代理范围 <span class="wis-pill ok" style="font-size:10.5px;margin-left:6px">物理双缓存零毒化</span></div><div class="wis-muted" style="font-size:12px;margin-top:2px">设为 DIRECT 的设备自动走独立国内缓存桶，绝不吃 Fake-IP、绝不串缓存；切为白名单模式后仅白名单设备走代理与海外缓存</div></div>' +
              '<select class="wis-sel" id="mc-scope" style="min-width:210px"><option value="all" ' + (cfg.proxy_client_mode !== 'whitelist' ? 'selected' : '') + '>全屋模式（排除 DIRECT 设备 · 默认）</option><option value="whitelist" ' + (cfg.proxy_client_mode === 'whitelist' ? 'selected' : '') + '>白名单模式（仅指定 IP 走代理）</option></select>' +
            '</div>' +
            '<div id="mc-wl-wrap" style="display:' + (cfg.proxy_client_mode === 'whitelist' ? 'block' : 'none') + '">' +
              '<input class="wis-inp wis-mono" id="mc-wl-ips" style="width:100%;box-sizing:border-box" value="' + esc((cfg.proxy_whitelist_ips || []).join(', ')) + '" placeholder="输入允许走代理的设备 IP 或 CIDR，逗号分隔（如 192.168.0.40, 192.168.0.100）">' +
            '</div>' +
          '</div>' +
        '</div>' +
        '<div class="wis-card" id="mc-yaml-box" style="display:none"><div class="wis-h3" style="margin-bottom:8px">/etc/mosdns/config.yaml</div><pre class="wis-mono" id="mc-yaml-pre" style="margin:0;padding:10px;border-radius:10px;background:var(--w-fill);font-size:12px;max-height:420px;overflow:auto"></pre></div>';

      switches.forEach(function (sw) {
        var el = document.getElementById(sw.id);
        var pill = document.getElementById(sw.id + '-pill');
        if (el && pill) el.onchange = function () {
          pill.className = 'wis-pill ' + (el.checked ? 'ok' : '');
          pill.textContent = el.checked ? '已启用' : '已关闭';
        };
      });
      document.getElementById('mc-flush').onclick = async function () {
        try { var r = await api('/dns/cache/flush', { method: 'POST' }); toast(r.message || '缓存已清空'); loadMosDNSCachePage(); } catch (e) { toast(e.message, true); }
      };
      document.getElementById('mc-yaml').onclick = async function () {
        try {
          var r = await api('/dns/yaml');
          document.getElementById('mc-yaml-pre').textContent = r.yaml || '';
          document.getElementById('mc-yaml-box').style.display = '';
        } catch (e) { toast(e.message, true); }
      };
      var scopeSel = document.getElementById('mc-scope');
      if (scopeSel) {
        scopeSel.onchange = function () {
          var wrap = document.getElementById('mc-wl-wrap');
          if (wrap) wrap.style.display = scopeSel.value === 'whitelist' ? 'block' : 'none';
        };
      }
      document.getElementById('mc-save').onclick = async function () {
        cfg.mode = document.getElementById('mc-mode').value;
        cfg.ipv6_policy = document.getElementById('mc-v6').value;
        cfg.drop_foreign_aaaa = (cfg.ipv6_policy === 'drop_foreign' || cfg.ipv6_policy === 'drop_all');
        cfg.log_level = document.getElementById('mc-log').value;
        cfg.cache_enabled = document.getElementById('mc-cen').checked;
        cfg.lazy_cache_enabled = document.getElementById('mc-len').checked;
        cfg.cache_dump_enabled = document.getElementById('mc-den').checked;
        cfg.block_special_qtypes = document.getElementById('mc-q65').checked;
        cfg.enable_auto_learn = document.getElementById('mc-aln').checked;
        cfg.cache_size = Number(document.getElementById('mc-csize').value) || 20000;
        cfg.lazy_cache_ttl = Number(document.getElementById('mc-lttl').value);
        if (isNaN(cfg.lazy_cache_ttl) || cfg.lazy_cache_ttl < 0) cfg.lazy_cache_ttl = 86400;
        cfg.bootstrap_dns = (document.getElementById('mc-boot').value || '').trim() || '223.5.5.5';
        cfg.proxy_client_mode = (document.getElementById('mc-scope') && document.getElementById('mc-scope').value === 'whitelist') ? 'whitelist' : 'all';
        var rawWL = (document.getElementById('mc-wl-ips') && document.getElementById('mc-wl-ips').value) || '';
        cfg.proxy_whitelist_ips = rawWL.split(/[\s,;]+/).map(function (s) { return s.trim(); }).filter(Boolean);
        try {
          var r = await api('/dns/config', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(cfg) });
          toast(r.message || 'MosDNS 配置已生效');
          loadMosDNSCachePage();
        } catch (e) { toast(e.message, true); }
      };
    } catch (e) {
      if (!isViewLoadCurrent(loadToken)) return;
      root.innerHTML = '<div class="wis-card"><div class="wis-pill bad">' + esc(e.message) + '</div></div>';
    }
  }

  /* ==========================================================================
   * 12.8 Five Next-Gen Gateway Modules:
   *   1) loadRouterAdapterPage     — 多主路由自动对接器 (RouterOS / OpenWrt / 爱快 / OPNsense / VyOS)
   *   2) loadDeviceGroupsPage      — 按 MAC 设备分组策略与儿童定时管控
   *   3) loadDNSHostsOptPage       — Hosts 多 IP 测速优选 & Cloudflare 官方网段优选器
   *   4) loadExternalAccessPage    — 外网入口四合一 (DDNS · TLS 证书 · SNI 反代 · 跟随 MAC 端口映射)
   *   5) loadLongTermAnalyticsPage — 90天/全年长期流量与 DNS 趋势 + 85%→75% 水位自动清理
   * ========================================================================== */

  async function loadRouterAdapterPage() {
    var root = document.getElementById('wis-custom-view');
    if (!root) return;
    var loadToken = beginViewLoad();
    root.innerHTML = '<div class="wis-card"><div class="wis-muted">正在加载主路由自动对接配置…</div></div>';
    try {
      var r = await api('/router-adapter/config');
      if (!isViewLoadCurrent(loadToken)) return;
      var raRevision = (r && r.revision) || '';
      var cfg = (r && r.config) || {};
      var apps = cfg.extra_cidr_apps || ['telegram'];
      var hasApp = function (k) { return apps.indexOf(k) >= 0; };
      var homePorts = r.home_ports || [];

      root.innerHTML =
        '<div style="display:flex;flex-direction:column;gap:14px">' +
          '<div class="wis-card">' +
            '<div class="wis-card-hd" style="flex-wrap:wrap;gap:8px">' +
              '<div><div class="wis-card-t">多主路由自动对接器 (Router Adapters)</div><div class="wis-muted" style="font-size:12px">支持 RouterOS v7 · OpenWrt / ImmortalWrt · 爱快 iKuai v4 · OPNsense · VyOS；一键同步 DHCP 租约、回家端口映射与无损 FastTrack 分流</div></div>' +
              '<div style="display:flex;gap:8px;flex-wrap:wrap">' +
                '<button type="button" class="wis-btn sm" id="ra-wizard-btn">🚀 首次接入引导</button>' +
                '<button type="button" class="wis-btn sm" id="ra-test-btn">测试主路由连通</button>' +
                '<button type="button" class="wis-btn sm" id="ra-sync-btn">同步 DHCP 租约</button>' +
                '<button type="button" class="wis-btn sm pri" id="ra-save-btn">保存配置并生成脚本</button>' +
              '</div>' +
            '</div>' +
            (cfg.last_status ? '<div style="margin-bottom:12px;padding:8px 12px;border-radius:10px;background:rgba(16,185,129,.11);border:1px solid rgba(52,211,153,.3);font-size:12px;color:#6ee7b7">✅ 上次连通状态：<b>' + esc(cfg.last_status) + '</b>' + (cfg.last_check_at ? (' · ' + esc(cfg.last_check_at)) : '') + (cfg.last_sync_count ? (' · 已同步 ' + cfg.last_sync_count + ' 台设备租约') : '') + '</div>' : '') +
            '<div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(220px,1fr));gap:12px">' +
              '<div><div class="wis-muted" style="font-size:11.5px;margin-bottom:4px">主路由系统类型</div>' +
                '<select id="ra-type" class="wis-sel" style="width:100%;box-sizing:border-box">' +
                  [['routeros', 'MikroTik RouterOS v7 (REST API)'], ['openwrt', 'OpenWrt / ImmortalWrt (ubus RPC / UCI)'], ['ikuai', '爱快 iKuai v3/v4 (HTTP API)'], ['opnsense', 'OPNsense'], ['vyos', 'VyOS']].map(function (o) {
                    return '<option value="' + o[0] + '" ' + (cfg.type === o[0] ? 'selected' : '') + '>' + o[1] + '</option>';
                  }).join('') +
                '</select></div>' +
              '<div><div class="wis-muted" style="font-size:11.5px;margin-bottom:4px">主路由管理地址 (HTTP/HTTPS)</div><input id="ra-url" class="wis-inp wis-mono" style="width:100%;box-sizing:border-box" value="' + esc(cfg.base_url || 'http://192.168.0.1') + '" placeholder="http://192.168.0.1"></div>' +
              '<div><div class="wis-muted" style="font-size:11.5px;margin-bottom:4px">管理员账号</div><input id="ra-user" class="wis-inp wis-mono" style="width:100%;box-sizing:border-box" value="' + esc(cfg.username || 'admin') + '"></div>' +
              '<div><div class="wis-muted" style="font-size:11.5px;margin-bottom:4px">管理员密码（留空或星号保持原密码）</div><input id="ra-pass" type="password" class="wis-inp wis-mono" style="width:100%;box-sizing:border-box" value="' + esc(cfg.password || '') + '" placeholder="输入主路由密码"></div>' +
              '<div><div class="wis-muted" style="font-size:11.5px;margin-bottom:4px">本机 m@m 网关 IPv4</div><input id="ra-gw" class="wis-inp wis-mono" style="width:100%;box-sizing:border-box" value="' + esc(cfg.gateway_ip || '') + '"></div>' +
              '<div><div class="wis-muted" style="font-size:11.5px;margin-bottom:4px">主路由内网接口名</div><input id="ra-lan" class="wis-inp wis-mono" style="width:100%;box-sizing:border-box" value="' + esc(cfg.lan_interface || 'bridge-lan') + '" placeholder="bridge-lan / br-lan / lan1"></div>' +
            '</div>' +
            '<div style="margin-top:14px;padding-top:12px;border-top:1px solid rgba(148,163,184,.14);display:grid;grid-template-columns:repeat(auto-fit,minmax(260px,1fr));gap:12px">' +
              '<div><div class="wis-muted" style="font-size:11.5px;margin-bottom:4px">透明分流牵引架构</div>' +
                '<select id="ra-mode" class="wis-sel" style="width:100%;box-sizing:border-box">' +
                  '<option value="fasttrack_minimal" ' + (cfg.split_mode !== 'full_split' ? 'selected' : '') + '>⚡ 极简 FastTrack 无损加速模式（推荐 · 仅牵引 Fake-IP + 纯 IP 通讯段）</option>' +
                  '<option value="full_split" ' + (cfg.split_mode === 'full_split' ? 'selected' : '') + '>🌐 全量非 CN 智能牵引模式（支持 Real-IP 零泄漏 + 防回环）</option>' +
                '</select></div>' +
              '<div><div class="wis-muted" style="font-size:11.5px;margin-bottom:6px">附加纯 IP 直连应用牵引段（解决不走 DNS 的直连 IP 应用）</div>' +
                '<div style="display:flex;gap:12px;flex-wrap:wrap;font-size:12.5px">' +
                  '<label style="display:inline-flex;align-items:center;gap:5px;cursor:pointer"><input type="checkbox" id="ra-app-tg" ' + (hasApp('telegram') ? 'checked' : '') + '> Telegram (9段)</label>' +
                  '<label style="display:inline-flex;align-items:center;gap:5px;cursor:pointer"><input type="checkbox" id="ra-app-nf" ' + (hasApp('netflix') ? 'checked' : '') + '> Netflix (9段)</label>' +
                  '<label style="display:inline-flex;align-items:center;gap:5px;cursor:pointer"><input type="checkbox" id="ra-app-wa" ' + (hasApp('whatsapp') ? 'checked' : '') + '> WhatsApp (5段)</label>' +
                '</div></div>' +
            '</div>' +
            '<div style="margin-top:12px;display:flex;gap:18px;flex-wrap:wrap;font-size:12.5px">' +
              '<label style="display:inline-flex;align-items:center;gap:6px;cursor:pointer"><input type="checkbox" id="ra-dhcp-dns" ' + (cfg.set_dhcp_dns !== false ? 'checked' : '') + '> 将主路由 DHCP 下发 DNS 设为 m@m</label>' +
              '<label style="display:inline-flex;align-items:center;gap:6px;cursor:pointer"><input type="checkbox" id="ra-sync-home" ' + (cfg.sync_home_ports !== false ? 'checked' : '') + '> 一并同步回家入站端口（IPv4 DNAT + IPv6 放行）</label>' +
              '<label style="display:inline-flex;align-items:center;gap:6px;cursor:pointer"><input type="checkbox" id="ra-auto-lease" ' + (cfg.auto_sync_leases ? 'checked' : '') + '> 后台定时自动同步主路由 DHCP 租约与设备备注名</label>' +
              '<label style="display:inline-flex;align-items:center;gap:6px;cursor:pointer"><input type="checkbox" id="ra-skip-tls" ' + (cfg.skip_tls_verify !== false ? 'checked' : '') + '> 忽略主路由自签 HTTPS 证书校验</label>' +
            '</div>' +
            '<div class="wis-tile" style="margin-top:14px;display:flex;justify-content:space-between;align-items:center;gap:12px;flex-wrap:wrap">' +
              '<div>' +
                '<div style="font-size:12.5px;font-weight:700">自动识别到的外网入口端口（回家 + 反代 + 端口映射 · 共 ' + homePorts.length + ' 项）</div>' +
                '<div style="display:flex;gap:6px;flex-wrap:wrap;margin-top:6px">' +
                  (homePorts.length ? homePorts.map(function (hp) {
                    var tag = hp.source === 'reverse_proxy' ? '反代' : (hp.source === 'port_forward' ? '映射' : '回家');
                    return '<span class="wis-pill acc wis-mono">[' + tag + '] ' + esc(hp.name) + ' · ' + esc((hp.net_protos || []).join('/').toUpperCase()) + '/' + hp.port + '</span>';
                  }).join('') : '<span class="wis-muted" style="font-size:12px">暂未启用任何回家入站、反代或端口映射</span>') +
                '</div>' +
              '</div>' +
              '<button type="button" class="wis-btn sm pri" id="ra-sync-home-btn" ' + (homePorts.length ? '' : 'disabled') + '>⚡ 一键同步入口端口到主路由</button>' +
            '</div>' +
          '</div>' +
          '<div class="wis-card">' +
            '<div class="wis-card-hd" style="flex-wrap:wrap;gap:8px">' +
              '<div><div class="wis-card-t" id="ra-prev-title">' + esc(r.preview_title || '对接配置预览') + '</div><div class="wis-muted" style="font-size:11.5px">RouterOS 与爱快在极简模式下支持经 API 幂等自动写入（自动附带中文注释）；也可一键复制下方命令手动执行</div></div>' +
              '<div style="display:flex;gap:8px">' +
                '<button type="button" class="wis-btn sm" id="ra-copy-btn">📋 复制脚本</button>' +
                '<button type="button" class="wis-btn sm pri" id="ra-apply-btn">🚀 一键自动下发至主路由</button>' +
              '</div>' +
            '</div>' +
            '<pre id="ra-prev-code" class="wis-mono" style="margin:0;padding:12px;border-radius:10px;background:rgba(15,23,42,.55);border:1px solid rgba(148,163,184,.18);font-size:11.5px;line-height:1.55;overflow-x:auto;white-space:pre-wrap">' + esc(r.preview || '') + '</pre>' +
          '</div>' +
        '</div>';

      function readForm() {
        var extra = [];
        if (document.getElementById('ra-app-tg').checked) extra.push('telegram');
        if (document.getElementById('ra-app-nf').checked) extra.push('netflix');
        if (document.getElementById('ra-app-wa').checked) extra.push('whatsapp');
        return {
          type: document.getElementById('ra-type').value,
          base_url: document.getElementById('ra-url').value.trim(),
          username: document.getElementById('ra-user').value.trim(),
          password: document.getElementById('ra-pass').value,
          gateway_ip: document.getElementById('ra-gw').value.trim(),
          lan_interface: document.getElementById('ra-lan').value.trim(),
          split_mode: document.getElementById('ra-mode').value,
          extra_cidr_apps: extra,
          set_dhcp_dns: document.getElementById('ra-dhcp-dns').checked,
          sync_home_ports: document.getElementById('ra-sync-home').checked,
          auto_sync_leases: document.getElementById('ra-auto-lease').checked,
          skip_tls_verify: document.getElementById('ra-skip-tls').checked
        };
      }

      async function raSaveConfig() {
        var res = await api('/router-adapter/config', {
          method: 'PUT',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify(Object.assign({}, readForm(), { base_revision: raRevision }))
        });
        if (res && res.revision) raRevision = res.revision;
        return res;
      }

      document.getElementById('ra-wizard-btn').onclick = function () { openOnboardingWizard(true); };
      document.getElementById('ra-sync-home-btn').onclick = async function () {
        var btn = document.getElementById('ra-sync-home-btn');
        btn.disabled = true; btn.textContent = '同步端口中…';
        try {
          await raSaveConfig();
          var res = await api('/router-adapter/sync-inbounds', { method: 'POST' });
          if (!res.ok) throw new Error(res.error || '同步失败');
          toast(res.message || '回家端口同步完成');
          if (res.script) document.getElementById('ra-prev-code').textContent = res.script;
        } catch (e) { toast('回家端口同步失败：' + e.message, true); }
        finally { btn.disabled = false; btn.textContent = '⚡ 一键同步回家端口到主路由'; }
      };

      document.getElementById('ra-save-btn').onclick = async function () {
        try {
          var res = await raSaveConfig();
          toast('主路由对接配置已保存');
          if (res.preview_title) document.getElementById('ra-prev-title').textContent = res.preview_title;
          if (res.preview) document.getElementById('ra-prev-code').textContent = res.preview;
        } catch (e) { toast(e.message, true); }
      };
      document.getElementById('ra-test-btn').onclick = async function () {
        var btn = document.getElementById('ra-test-btn');
        btn.disabled = true; btn.textContent = '探测中…';
        try {
          await raSaveConfig();
          var res = await api('/router-adapter/test', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(readForm()) });
          if (!res.ok) throw new Error(res.error || '连接失败');
          toast('连通成功：' + res.summary);
          loadRouterAdapterPage();
        } catch (e) { toast('连接测试失败：' + e.message, true); } finally { btn.disabled = false; btn.textContent = '🔌 测试主路由连通'; }
      };
      document.getElementById('ra-sync-btn').onclick = async function () {
        var btn = document.getElementById('ra-sync-btn');
        btn.disabled = true; btn.textContent = '同步中…';
        try {
          await raSaveConfig();
          var res = await api('/router-adapter/sync-leases', { method: 'POST' });
          if (!res.ok) throw new Error(res.error || '同步失败');
          toast('成功同步 ' + (res.count || 0) + ' 台局域网设备 MAC 与备注名！');
          loadRouterAdapterPage();
        } catch (e) { toast('租约同步失败：' + e.message, true); } finally { btn.disabled = false; btn.textContent = '🔄 同步 DHCP 租约与备注'; }
      };
      document.getElementById('ra-copy-btn').onclick = function () {
        copyText(document.getElementById('ra-prev-code').textContent || '');
      };
      document.getElementById('ra-apply-btn').onclick = async function () {
        if (!confirm('确认向主路由自动下发所选极简静态路由规则？（仅幂等新增缺失网段，均带中文注释，不删改既有防火墙）')) return;
        try {
          await raSaveConfig();
          var res = await api('/router-adapter/apply', { method: 'POST' });
          if (!res.ok) throw new Error(res.error || '下发失败');
          toast(res.message || '下发完成');
        } catch (e) { toast(e.message, true); }
      };
    } catch (e) {
      if (!isViewLoadCurrent(loadToken)) return;
      root.innerHTML = '<div class="wis-card"><div class="wis-pill bad">' + esc(e.message) + '</div></div>';
    }
  }

  async function loadDeviceGroupsPage() {
    var root = document.getElementById('wis-custom-view');
    if (!root) return;
    var loadToken = beginViewLoad();
    root.innerHTML = '<div class="wis-card"><div class="wis-muted">正在加载设备分组与在线 MAC 列表…</div></div>';
    try {
      var res = await Promise.all([api('/device-groups'), api('/clients'), api('/proxies')]);
      if (!isViewLoadCurrent(loadToken)) return;
      var dg = res[0] || {};
      var dgRevision = dg.revision || '';
      var groups = dg.groups || [];
      var members = dg.members || [];
      var rSt = dg.router_status || {};
      var clients = ((res[1] && res[1].clients) || []);
      var liveProxies = (res[2] && res[2].proxies) || {};

      var targets = ['', 'DIRECT', 'REJECT', '🚀 默认代理', '🇯🇵 日本节点', '🇭🇰 香港节点', '🇸🇬 新加坡节点', '🇹🇼 台湾节点', '🇺🇸 美国节点'];
      Object.keys(liveProxies).forEach(function (k) {
        if (isGroupType(liveProxies[k].type) && !isHiddenInternalGroup(k, liveProxies[k]) && k !== 'GLOBAL' && targets.indexOf(k) === -1) targets.push(k);
      });
      var tgtLabel = function (t) {
        if (!t) return '跟随网关全局分流规则';
        if (t === 'DIRECT') return 'DIRECT (纯直连免代理)';
        if (t === 'REJECT') return 'REJECT (全网断网拦截)';
        return t;
      };
      var routerBanner = rSt.configured
        ? '<div style="margin-bottom:12px;padding:9px 12px;border-radius:10px;background:rgba(16,185,129,.11);border:1px solid rgba(52,211,153,.3);font-size:12px;display:flex;justify-content:space-between;align-items:center;gap:8px;flex-wrap:wrap">' +
            '<span style="color:#6ee7b7">✅ 已通用对接主路由（<b>' + esc(String(rSt.router_type || '').toUpperCase()) + '</b>）：当分组进入「断网拦截 (REJECT)」时，自动向主路由防火墙下发真全网阻断（含国内直连），定时结束自动恢复</span>' +
            (rSt.blocked_count > 0 ? '<span class="wis-pill warn">当前主路由阻断 ' + rSt.blocked_count + ' 台</span>' : '<span class="wis-pill ok">当前无阻断设备</span>') +
          '</div>'
        : '<div style="margin-bottom:12px;padding:9px 12px;border-radius:10px;background:rgba(245,158,11,.10);border:1px solid rgba(245,158,11,.28);font-size:12px;display:flex;justify-content:space-between;align-items:center;gap:8px;flex-wrap:wrap">' +
            '<span>⚠️ 尚未配置主路由对接凭据：当前断网仅拦截走代理的流量；在「设置 → 主路由自动对接」填好地址密码（支持 RouterOS / OpenWrt / 爱快）后，将自动开启主路由全网真断网与自动恢复。</span>' +
            '<button type="button" class="wis-btn sm" id="dg-go-router">去对接主路由 →</button>' +
          '</div>';

      root.innerHTML =
        '<div style="display:flex;flex-direction:column;gap:14px">' +
          '<div class="wis-card">' +
            '<div class="wis-card-hd" style="flex-wrap:wrap;gap:8px">' +
              '<div><div class="wis-card-t">设备分组管控与儿童定时策略 (MAC 身份跟随 · 通用主路由联动)</div><div class="wis-muted" style="font-size:12px">以设备 MAC 地址为主键绑定分组，设备 DHCP 换 IP 后后台 30 秒内自动跟随更新规则；支持跨午夜定时真断网/切换策略（如 22:30-07:00）</div></div>' +
              '<div style="display:flex;gap:8px">' +
                '<button type="button" class="wis-btn sm" id="dg-add-grp">+ 新增自定义分组</button>' +
                '<button type="button" class="wis-btn sm pri" id="dg-save-grps">💾 保存分组策略</button>' +
              '</div>' +
            '</div>' +
            routerBanner +
            '<div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(270px,1fr));gap:12px" id="dg-grp-grid">' +
              groups.map(function (g, gi) {
                return '<div style="padding:12px 14px;border-radius:12px;border:1px solid rgba(148,163,184,.18);background:rgba(15,23,42,.38);display:flex;flex-direction:column;gap:8px">' +
                  '<div style="display:flex;align-items:center;justify-content:space-between;gap:6px">' +
                    '<input class="wis-inp" data-dg-name="' + gi + '" value="' + esc(g.name) + '" style="font-weight:700;font-size:13px;height:28px;flex:1;box-sizing:border-box" ' + (g.id === 'default' ? 'readonly' : '') + '>' +
                    '<span class="wis-pill ' + (g.schedule_active ? 'warn' : 'acc') + ' wis-mono">' + (g.schedule_active ? '⏰ 定时管控中' : (g.member_count + ' 台设备')) + '</span>' +
                    (!g.builtin ? '<button type="button" class="wis-btn sm" data-dg-del="' + gi + '" style="padding:2px 7px;color:#f87171">删</button>' : '') +
                  '</div>' +
                  '<div class="wis-muted" style="font-size:11px">' + esc(g.note || '自定义设备策略分组') + '</div>' +
                  '<div><div class="wis-muted" style="font-size:11px;margin-bottom:3px">日常默认出口策略</div>' +
                    '<select class="wis-sel" data-dg-tgt="' + gi + '" style="width:100%;box-sizing:border-box" ' + (g.id === 'default' ? 'disabled' : '') + '>' +
                      targets.map(function (t) { return '<option value="' + esc(t) + '" ' + ((g.target || '') === t ? 'selected' : '') + '>' + esc(tgtLabel(t)) + '</option>'; }).join('') +
                    '</select></div>' +
                  (g.id !== 'default' ? (
                    '<div style="padding-top:6px;border-top:1px dashed rgba(148,163,184,.16);display:flex;flex-direction:column;gap:6px">' +
                      '<label style="display:flex;align-items:center;justify-content:space-between;font-size:11.5px;cursor:pointer">' +
                        '<span>⏰ 启用定时策略切换（儿童防沉迷/夜间断网）</span>' +
                        '<input type="checkbox" data-dg-schen="' + gi + '" ' + (g.schedule_enable ? 'checked' : '') + '>' +
                      '</label>' +
                      '<div style="display:grid;grid-template-columns:1fr 1fr;gap:6px">' +
                        '<input class="wis-inp wis-mono" data-dg-win="' + gi + '" value="' + esc(g.schedule_window || '22:30-07:00') + '" placeholder="22:30-07:00" style="height:28px;font-size:11.5px;box-sizing:border-box">' +
                        '<select class="wis-sel" data-dg-schtgt="' + gi + '" style="height:28px;font-size:11.5px;box-sizing:border-box">' +
                          '<option value="REJECT" ' + (g.schedule_target === 'REJECT' ? 'selected' : '') + '>时段内：断网拦截</option>' +
                          '<option value="DIRECT" ' + (g.schedule_target === 'DIRECT' ? 'selected' : '') + '>时段内：仅国内直连</option>' +
                        '</select>' +
                      '</div>' +
                    '</div>'
                  ) : '') +
                '</div>';
              }).join('') +
            '</div>' +
          '</div>' +
          '<div class="wis-card">' +
            '<div class="wis-card-hd" style="flex-wrap:wrap;gap:8px">' +
              '<div><div class="wis-card-t">📱 绑定设备至策略分组（按 MAC 自动跟随 IP）</div><div class="wis-muted" style="font-size:11.5px">未绑定的设备自动归属「默认智能分流组」</div></div>' +
            '</div>' +
            '<div style="display:flex;flex-wrap:wrap;gap:8px;margin-bottom:12px;align-items:center">' +
              '<select id="dg-pick-client" class="wis-sel" style="min-width:210px;height:32px;box-sizing:border-box">' +
                '<option value="">— 从在线设备快捷选取 —</option>' +
                clients.filter(function (c) { return c.mac || c.ip; }).map(function (c) {
                  var lbl = [c.alias || c.ros_name || '局域网设备', c.ip, c.mac].filter(Boolean).join(' · ');
                  return '<option value="' + esc((c.mac || '') + '|' + (c.ip || '') + '|' + (c.alias || c.ros_name || '')) + '">' + esc(lbl) + '</option>';
                }).join('') +
              '</select>' +
              '<input id="dg-in-mac" class="wis-inp wis-mono" placeholder="设备 MAC (如 AA:BB:CC:DD:EE:FF)" style="width:190px;height:32px;box-sizing:border-box">' +
              '<input id="dg-in-ip" class="wis-inp wis-mono" placeholder="当前 IPv4" style="width:135px;height:32px;box-sizing:border-box">' +
              '<input id="dg-in-name" class="wis-inp" placeholder="设备备注名（如 客厅电视）" style="width:165px;height:32px;box-sizing:border-box">' +
              '<select id="dg-in-grp" class="wis-sel" style="width:165px;height:32px;box-sizing:border-box">' +
                groups.filter(function (g) { return g.id !== 'default'; }).map(function (g) { return '<option value="' + esc(g.id) + '">' + esc(g.name) + '</option>'; }).join('') +
              '</select>' +
              '<button type="button" class="wis-btn sm pri" id="dg-bind-btn" style="height:32px">+ 绑定分组</button>' +
            '</div>' +
            '<div style="overflow-x:auto"><table class="wis-tbl" style="width:100%">' +
              '<thead><tr><th>设备备注</th><th>锁定 MAC 地址</th><th>当前跟随 IPv4</th><th>所属策略组</th><th>当前生效动作</th><th style="text-align:right">操作</th></tr></thead>' +
              '<tbody>' + (members.length ? members.map(function (m) {
                var grp = groups.find(function (g) { return g.id === m.group_id; }) || { name: m.group_id, effective_target: '' };
                return '<tr>' +
                  '<td><b>' + esc(m.name || '未命名设备') + '</b></td>' +
                  '<td class="wis-mono">' + esc(m.mac) + '</td>' +
                  '<td class="wis-mono">' + esc(m.last_ip || '等待上线') + '</td>' +
                  '<td><span class="wis-pill acc">' + esc(grp.name) + '</span></td>' +
                  '<td class="wis-mono">' + esc(tgtLabel(grp.effective_target)) + '</td>' +
                  '<td style="text-align:right"><button type="button" class="wis-btn sm" data-dg-unbind="' + esc(m.mac) + '">移回默认组</button></td>' +
                '</tr>';
              }).join('') : '<tr><td colspan="6" class="wis-muted" style="text-align:center;padding:18px">暂无特殊分组设备（全部局域网设备当前均走默认智能分流组）</td></tr>') + '</tbody>' +
            '</table></div>' +
          '</div>' +
        '</div>';

      var pickSel = document.getElementById('dg-pick-client');
      if (pickSel) {
        pickSel.onchange = function () {
          if (!pickSel.value) return;
          var pts = pickSel.value.split('|');
          document.getElementById('dg-in-mac').value = pts[0] || '';
          document.getElementById('dg-in-ip').value = pts[1] || '';
          document.getElementById('dg-in-name').value = pts[2] || '';
        };
      }
      var goRouterBtn = document.getElementById('dg-go-router');
      if (goRouterBtn) goRouterBtn.onclick = function () { navigate('settings', 'router-adapter'); };
      document.getElementById('dg-add-grp').onclick = async function () {
        var nm = prompt('请输入新设备分组名称（如：游戏主机专线组）：');
        if (!nm || !nm.trim()) return;
        groups.push({ id: 'grp-' + Date.now(), name: nm.trim(), note: '自定义设备分组', builtin: false, target: '🚀 默认代理', schedule_enable: false, schedule_window: '22:30-07:00', schedule_target: 'REJECT' });
        try {
          var saved = await api('/device-groups', { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ groups: groups, members: members, base_revision: dgRevision }) });
          if (saved && saved.revision) dgRevision = saved.revision;
          toast('已新增设备分组');
        } catch (e) { toast('新增分组失败：' + e.message, true); }
        loadDeviceGroupsPage();
      };
      root.querySelectorAll('[data-dg-del]').forEach(function (b) {
        b.onclick = async function () {
          var idx = Number(b.getAttribute('data-dg-del'));
          var gid = groups[idx] && groups[idx].id;
          groups.splice(idx, 1);
          members = members.filter(function (m) { return m.group_id !== gid; });
          try {
            var saved = await api('/device-groups', { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ groups: groups, members: members, base_revision: dgRevision }) });
            if (saved && saved.revision) dgRevision = saved.revision;
            toast('分组已删除');
          } catch (e) { toast('删除分组失败：' + e.message, true); }
          loadDeviceGroupsPage();
        };
      });
      document.getElementById('dg-save-grps').onclick = async function () {
        groups.forEach(function (g, i) {
          var nEl = root.querySelector('[data-dg-name="' + i + '"]');
          var tEl = root.querySelector('[data-dg-tgt="' + i + '"]');
          var seEl = root.querySelector('[data-dg-schen="' + i + '"]');
          var wEl = root.querySelector('[data-dg-win="' + i + '"]');
          var stEl = root.querySelector('[data-dg-schtgt="' + i + '"]');
          if (nEl && g.id !== 'default') g.name = nEl.value.trim() || g.name;
          if (tEl && g.id !== 'default') g.target = tEl.value;
          if (seEl) g.schedule_enable = seEl.checked;
          if (wEl) g.schedule_window = wEl.value.trim() || '22:30-07:00';
          if (stEl) g.schedule_target = stEl.value;
        });
        try {
          var saved = await api('/device-groups', { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ groups: groups, members: members, base_revision: dgRevision }) });
          if (saved && saved.revision) dgRevision = saved.revision;
          toast('设备分组与定时管控策略已生效');
          loadDeviceGroupsPage();
        } catch (e) { toast(e.message, true); }
      };
      document.getElementById('dg-bind-btn').onclick = async function () {
        var mac = document.getElementById('dg-in-mac').value.trim();
        var ip = document.getElementById('dg-in-ip').value.trim();
        var name = document.getElementById('dg-in-name').value.trim();
        var gid = document.getElementById('dg-in-grp').value;
        try {
          await api('/device-groups/assign', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ mac: mac, ip: ip, name: name, group_id: gid }) });
          toast('设备已绑定至策略组');
          loadDeviceGroupsPage();
        } catch (e) { toast(e.message, true); }
      };
      root.querySelectorAll('[data-dg-unbind]').forEach(function (b) {
        b.onclick = async function () {
          await api('/device-groups/assign', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ mac: b.getAttribute('data-dg-unbind'), group_id: 'default' }) });
          toast('已移回默认智能分流组');
          loadDeviceGroupsPage();
        };
      });
    } catch (e) {
      if (!isViewLoadCurrent(loadToken)) return;
      root.innerHTML = '<div class="wis-card"><div class="wis-pill bad">' + esc(e.message) + '</div></div>';
    }
  }

  async function loadDNSHostsOptPage() {
    var root = document.getElementById('wis-custom-view');
    if (!root) return;
    var loadToken = beginViewLoad();
    root.innerHTML = '<div class="wis-card"><div class="wis-muted">正在加载 Hosts 优选与 Cloudflare 测速状态…</div></div>';
    try {
      var resAll = await Promise.all([api('/dns/hosts-opt'), api('/clients').catch(function () { return null; })]);
      if (!isViewLoadCurrent(loadToken)) return;
      var r = resAll[0];
      var hostsRevision = (r && r.revision) || '';
      var clientsList = (resAll[1] && resAll[1].clients) || [];
      var clientNameByIP = {};
      clientsList.forEach(function (c) {
        if (c && c.ip && (c.remark || c.hostname)) {
          clientNameByIP[String(c.ip).trim()] = String(c.remark || c.hostname).trim();
        }
      });
      var st = (r && r.state) || {};
      var ranked = st.cf_ranked || [];
      var hosts = st.hosts || [];
      var cfDisc = st.cf_discovered || [];
      var cfExcl = st.cf_excluded || [];
      var cfExclSet = {};
      cfExcl.forEach(function (d) { cfExclSet[String(d || '').toLowerCase()] = true; });
      var bestCFIP = ranked.length ? ranked[0].ip : '';

      root.innerHTML =
        '<div style="display:flex;flex-direction:column;gap:14px">' +
          '<div class="wis-card">' +
            '<div class="wis-card-hd" style="flex-wrap:wrap;gap:8px">' +
              '<div><div class="wis-card-t">☁️ Cloudflare 官方边缘网段直连优选器 (CF Anycast Optimizer)</div><div class="wis-muted" style="font-size:12px">两阶段漏斗优选：物理口直出 120 IP 并发粗筛 + Top 6 单路串行独占下行测速（保留卫冕种子），自动以双栈多 IP 冗余写入 MosDNS</div></div>' +
              '<div style="display:flex;gap:8px;align-items:center;flex-wrap:wrap">' +
                '<select id="cfopt-fam" class="wis-sel" style="height:30px;box-sizing:border-box">' +
                  '<option value="ipv4" ' + (st.cf_family === 'ipv4' ? 'selected' : '') + '>仅优选 IPv4</option>' +
                  '<option value="ipv6" ' + (st.cf_family === 'ipv6' ? 'selected' : '') + '>仅优选 IPv6</option>' +
                  '<option value="dual" ' + (st.cf_family === 'dual' ? 'selected' : '') + '>IPv4 + IPv6 双栈优选</option>' +
                '</select>' +
                '<label style="display:inline-flex;align-items:center;gap:5px;font-size:12px;cursor:pointer"><input type="checkbox" id="cfopt-auto" ' + (st.cf_enabled ? 'checked' : '') + '> 每日定时自动重测</label>' +
                '<button type="button" class="wis-btn sm pri" id="cfopt-run-btn">⚡ 立即并发测速优选</button>' +
              '</div>' +
            '</div>' +
            (st.cf_last_run_at ? '<div class="wis-muted" style="font-size:11.5px;margin-bottom:8px">上次优选时间：' + esc(st.cf_last_run_at) + ' · Top ' + ranked.length + ' 边缘节点：</div>' : '') +
            '<div style="display:grid;grid-template-columns:repeat(auto-fill,minmax(215px,1fr));gap:8px">' +
              (ranked.length ? ranked.map(function (it, idx) {
                var coloMap = {
                  HKG: '香港', MFM: '澳门', TPE: '台北', KHH: '高雄',
                  NRT: '东京', HND: '东京', KIX: '大阪', FUK: '福冈', OKA: '冲绳',
                  SIN: '新加坡', ICN: '首尔', BKK: '曼谷', KUL: '吉隆坡', MNL: '马尼拉', SGN: '胡志明', HAN: '河内',
                  LAX: '洛杉矶', SJC: '圣何塞', SEA: '西雅图', SFO: '旧金山', ORD: '芝加哥', DFW: '达拉斯', IAD: '华盛顿', EWR: '纽约', JFK: '纽约', MIA: '迈阿密', ATL: '亚特兰大', DEN: '丹佛',
                  FRA: '法兰克福', AMS: '阿姆斯特丹', LHR: '伦敦', CDG: '巴黎', MAD: '马德里', MXP: '米兰', ZRH: '苏黎世', ARN: '斯德哥尔摩', WAW: '华沙', VIE: '维也纳',
                  SYD: '悉尼', MEL: '墨尔本', AKL: '奥克兰', YVR: '温哥华', YYZ: '多伦多', BOM: '孟买', DEL: '新德里', DXB: '迪拜', GRU: '圣保罗'
                };
                var coloCode = String(it.colo || '').toUpperCase();
                var coloLabel = coloCode ? (coloMap[coloCode] ? (coloCode + ' (' + coloMap[coloCode] + ')') : coloCode) : '';
                var spTag = it.speed_mbps ? ('<span class="wis-pill pri wis-mono" style="font-size:10.5px;padding:1px 7px">' + Number(it.speed_mbps).toFixed(1) + ' MB/s</span>') : '';
                return '<div style="padding:8px 11px;border-radius:10px;border:1px solid rgba(148,163,184,.18);background:rgba(15,23,42,.38);display:flex;align-items:center;justify-content:space-between;gap:8px">' +
                  '<div style="min-width:0"><div class="wis-mono" style="font-size:12px;font-weight:700;overflow:hidden;text-overflow:ellipsis;white-space:nowrap" title="' + esc(it.ip) + '">#' + (idx + 1) + ' ' + esc(it.ip) + '</div><div class="wis-muted wis-mono" style="font-size:10.5px;margin-top:2px">' + esc((it.family || 'v4').toUpperCase() + (coloLabel ? (' · ' + coloLabel) : '')) + '</div></div>' +
                  '<div style="display:flex;flex-direction:column;align-items:flex-end;gap:3px;flex-shrink:0"><span class="wis-pill ok wis-mono" style="font-size:10.5px;padding:1px 7px">' + it.latency_ms + 'ms</span>' + spTag + '</div>' +
                '</div>';
              }).join('') : '<div class="wis-muted" style="grid-column:1/-1;font-size:12px">尚未运行优选测速，点击右上角「⚡ 立即并发测速优选」即可在约 8 秒内完成粗筛与真实下行测速，选出你家宽带直连最快的 Cloudflare 边缘 IP。</div>') +
            '</div>' +
          '</div>' +
          '<div class="wis-card">' +
            '<div class="wis-card-hd" style="flex-wrap:wrap;gap:8px">' +
              '<div><div class="wis-card-t">🤖 CF CDN 网站自动识别与优选绑定</div><div class="wis-muted" style="font-size:12px">每 ' + (Number(st.cf_scan_interval_sec) || 300) + ' 秒经境外可信 DoH 识别真 CF 站点（防 GFW 污染误判），再通过物理直连 TLS/SNI 探活判定可达性；分层直连自动排在 AI / Telegram / GFW 代理规则之后，绝不误伤被墙或锁区站点</div></div>' +
              '<div style="display:flex;gap:8px;align-items:center;flex-wrap:wrap">' +
                '<span class="wis-muted" style="font-size:12px">扫描间隔</span>' +
                '<input id="cfopt-scan-sec" type="number" min="10" max="86400" class="wis-inp wis-mono" value="' + (Number(st.cf_scan_interval_sec) || 300) + '" title="自动扫描间隔（10~86400 秒）" style="width:74px;flex:0 0 74px;height:30px;max-height:30px;padding:0 8px;text-align:center;box-sizing:border-box">' +
                '<span class="wis-muted" style="font-size:12px">秒</span>' +
                '<button type="button" class="wis-btn sm" id="cfopt-scan-btn">🔍 立即扫描 CF 网站</button>' +
                '<button type="button" class="wis-btn sm pri" id="cfopt-auto-save-btn">💾 保存策略</button>' +
              '</div>' +
            '</div>' +
            '<div style="display:flex;flex-wrap:wrap;gap:14px;align-items:center;padding:10px 12px;border-radius:10px;border:1px solid rgba(148,163,184,.16);background:rgba(15,23,42,.35);margin-bottom:10px">' +
              '<label style="display:inline-flex;align-items:center;gap:6px;font-size:12.5px;cursor:pointer;font-weight:600"><input type="checkbox" id="cfopt-autobind" ' + (st.cf_auto_bind ? 'checked' : '') + '> 启用自动识别并绑定优选 IP</label>' +
              '<label style="display:inline-flex;align-items:center;gap:6px;font-size:12.5px;cursor:pointer;font-weight:600"><input type="checkbox" id="cfopt-bypass" ' + (st.cf_bypass_proxy ? 'checked' : '') + '> 绕过代理直连出站（写入分层 cf-auto-direct，排在 AI/TG/GFW 规则之后）</label>' +
              '<span class="wis-muted" style="font-size:11.5px">' + (st.cf_scan_last_at ? ('上次扫描：' + esc(st.cf_scan_last_at) + ' · ') : '') + '已识别 ' + cfDisc.length + ' 个' + (cfExcl.length ? (' · 已排除 ' + cfExcl.length + ' 个') : '') + '</span>' +
            '</div>' +
            '<div style="display:flex;flex-wrap:wrap;gap:8px;align-items:center;justify-content:space-between;margin-bottom:10px">' +
              '<div style="display:flex;flex-wrap:wrap;gap:6px;align-items:center">' +
                '<button type="button" class="wis-btn sm" data-cf-filter="all">全部</button>' +
                '<button type="button" class="wis-btn sm" data-cf-filter="direct">直连优选</button>' +
                '<button type="button" class="wis-btn sm" data-cf-filter="proxy">自动走代理</button>' +
                '<button type="button" class="wis-btn sm" data-cf-filter="excluded">已排除</button>' +
              '</div>' +
              '<input id="cfdisc-search" class="wis-inp wis-mono" placeholder="搜索域名或内网 IP…" value="' + esc(window._cfDiscSearch || '') + '" style="width:220px;max-width:100%;height:30px;padding:0 10px;box-sizing:border-box">' +
            '</div>' +
            '<div style="overflow-x:auto"><table class="wis-tbl" style="width:100%">' +
              '<thead><tr><th>已识别 CF 域名</th><th>来源内网 IP</th><th>原解析 IP</th><th>当前绑定优选 IP</th><th>生效状态</th><th>最近访问</th><th style="text-align:right">操作</th></tr></thead>' +
              '<tbody id="cfdisc-tbody"></tbody>' +
            '</table></div>' +
            '<div id="cfdisc-pager" style="display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:10px;margin-top:10px;padding-top:10px;border-top:1px solid rgba(148,163,184,.14)">' +
              '<div style="display:flex;flex-wrap:wrap;align-items:center;gap:8px;font-size:12px">' +
                '<span class="wis-muted">每页显示</span>' +
                '<select id="cfdisc-ps-sel" class="wis-sel" style="width:auto;min-width:86px;height:30px;max-height:30px;padding:0 8px;box-sizing:border-box">' +
                  '<option value="10">10 条</option>' +
                  '<option value="20">20 条</option>' +
                  '<option value="50">50 条</option>' +
                  '<option value="custom">自定义</option>' +
                '</select>' +
                '<input id="cfdisc-ps-custom" type="number" min="1" max="200" class="wis-inp wis-mono" placeholder="条数" style="display:none;width:68px;flex:0 0 68px;height:30px;max-height:30px;padding:0 8px;box-sizing:border-box">' +
                '<span id="cfdisc-page-info" class="wis-muted wis-mono"></span>' +
              '</div>' +
              '<div style="display:flex;flex-wrap:wrap;align-items:center;gap:6px">' +
                '<button type="button" class="wis-btn sm" id="cfdisc-first">首页</button>' +
                '<button type="button" class="wis-btn sm" id="cfdisc-prev">上一页</button>' +
                '<span class="wis-muted" style="font-size:12px">第</span>' +
                '<input id="cfdisc-jump" type="number" min="1" class="wis-inp wis-mono" style="width:56px;flex:0 0 56px;height:28px;max-height:28px;padding:0 6px;text-align:center;box-sizing:border-box">' +
                '<span id="cfdisc-total-pages" class="wis-muted wis-mono" style="font-size:12px">/ 1 页</span>' +
                '<button type="button" class="wis-btn sm" id="cfdisc-next">下一页</button>' +
                '<button type="button" class="wis-btn sm" id="cfdisc-last">末页</button>' +
              '</div>' +
            '</div>' +
            (cfExcl.length ? (
              '<div style="margin-top:10px;display:flex;flex-wrap:wrap;gap:6px;align-items:center">' +
                '<span class="wis-muted" style="font-size:11.5px">已排除（强制走原分流/代理）：</span>' +
                cfExcl.map(function (ex) {
                  return '<span class="wis-pill wis-mono" style="gap:5px">' + esc(ex) + ' <button type="button" data-cf-unexcl="' + esc(ex) + '" style="background:none;border:none;color:#f87171;cursor:pointer;padding:0;font-size:12px" title="移出排除名单">×</button></span>';
                }).join('') +
              '</div>'
            ) : '') +
          '</div>' +
          '<div class="wis-card">' +
            '<div class="wis-card-hd" style="flex-wrap:wrap;gap:8px">' +
              '<div><div class="wis-card-t">🚀 手动 Hosts 多 IP 自动测速排序（无损联动 MosDNS）</div><div class="wis-muted" style="font-size:12px">手动给任意域名（含非 CF 站点）填写多个候选 IPv4/IPv6，后台并发测速后将最快 IP 排第一写入 MosDNS hosts.txt；同域名优先级高于上方自动识别</div></div>' +
              '<div style="display:flex;gap:8px">' +
                '<button type="button" class="wis-btn sm" id="ho-probe-btn">↻ 重新测速排序</button>' +
                '<button type="button" class="wis-btn sm pri" id="ho-save-btn">💾 保存并写入 MosDNS</button>' +
              '</div>' +
            '</div>' +
            '<div style="display:flex;flex-wrap:wrap;gap:8px;margin-bottom:12px;align-items:center">' +
              '<input id="ho-dom" class="wis-inp wis-mono" placeholder="目标域名 (如 blog.example.com)" style="width:200px;height:32px;box-sizing:border-box">' +
              '<input id="ho-ips" class="wis-inp wis-mono" placeholder="多个候选 IP 用逗号分隔（勾选混入 CF 优选时可留空）" style="flex:1;min-width:220px;height:32px;box-sizing:border-box">' +
              '<input id="ho-port" type="number" class="wis-inp wis-mono" value="443" placeholder="端口" style="width:76px;height:32px;box-sizing:border-box">' +
              '<label style="display:inline-flex;align-items:center;gap:5px;font-size:12px;cursor:pointer" title="将顶部 CF Top 1 优选边缘 IP 一并加入候选池参与测速，优先级高于上方自动识别"><input type="checkbox" id="ho-cf"> ⚡ 混入 CF 优选 IP</label>' +
              '<label style="display:inline-flex;align-items:center;gap:5px;font-size:12px;cursor:pointer" title="勾选后自动同步到代理内核 custom-direct 直连规则，避免仅改 DNS 却仍被代理规则拖走"><input type="checkbox" id="ho-bypass" checked> 直连出站</label>' +
              '<button type="button" class="wis-btn sm" id="ho-add-btn" style="height:32px">+ 添加规则</button>' +
            '</div>' +
            '<div style="overflow-x:auto"><table class="wis-tbl" style="width:100%">' +
              '<thead><tr><th>状态</th><th>域名</th><th>候选源 / CF 优选</th><th>当前胜出最优 IP</th><th>实测延迟</th><th>直连出站</th><th style="text-align:right">操作</th></tr></thead>' +
              '<tbody>' + (hosts.length ? hosts.map(function (h, hi) {
                var srcDesc = (h.use_cf_opt ? ['⚡ CF优选'] : []).concat(h.candidates || []).join(', ');
                return '<tr>' +
                  '<td><input type="checkbox" data-ho-en="' + hi + '" ' + (h.enabled ? 'checked' : '') + '></td>' +
                  '<td class="wis-mono"><b>' + esc(h.domain) + '</b></td>' +
                  '<td class="wis-mono" style="font-size:11.5px;max-width:260px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap" title="' + esc(srcDesc) + '">' + esc(srcDesc || '-') + '</td>' +
                  '<td class="wis-mono" style="color:#34d399;font-weight:700">' + esc(h.best_ip || '待测速') + '</td>' +
                  '<td class="wis-mono">' + (h.best_ms ? (h.best_ms + ' ms') : '--') + '</td>' +
                  '<td><input type="checkbox" data-ho-bypass="' + hi + '" ' + (h.bypass_proxy ? 'checked' : '') + ' title="同步写入 custom-direct 直连"></td>' +
                  '<td style="text-align:right"><button type="button" class="wis-btn sm" data-ho-del="' + hi + '" style="color:#f87171">删除</button></td>' +
                '</tr>';
              }).join('') : '<tr><td colspan="7" class="wis-muted" style="text-align:center;padding:18px">暂无 Hosts 测速优选条目</td></tr>') + '</tbody>' +
            '</table></div>' +
          '</div>' +
        '</div>';

      async function saveState() {
        st.cf_family = document.getElementById('cfopt-fam').value;
        st.cf_enabled = document.getElementById('cfopt-auto').checked;
        st.cf_auto_bind = document.getElementById('cfopt-autobind').checked;
        st.cf_bypass_proxy = document.getElementById('cfopt-bypass').checked;
        var sSec = Math.max(10, Math.min(86400, Math.floor(Number(document.getElementById('cfopt-scan-sec').value) || 300)));
        document.getElementById('cfopt-scan-sec').value = String(sSec);
        st.cf_scan_interval_sec = sSec;
        st.cf_discovered = cfDisc;
        st.cf_excluded = cfExcl;
        hosts.forEach(function (h, idx) {
          var cb = root.querySelector('[data-ho-en="' + idx + '"]');
          if (cb) h.enabled = cb.checked;
          var bp = root.querySelector('[data-ho-bypass="' + idx + '"]');
          if (bp) h.bypass_proxy = bp.checked;
        });
        st.hosts = hosts;
        try {
          var saved = await api('/dns/hosts-opt', { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(Object.assign({}, st, { base_revision: hostsRevision })) });
          if (saved && saved.revision) hostsRevision = saved.revision;
        } catch (e) {
          if (e.code === 'revision_conflict') loadDNSHostsOptPage();
          throw e;
        }
      }

      document.getElementById('cfopt-scan-sec').onchange = async function () {
        try { await saveState(); toast('已更新自动扫描间隔为 ' + st.cf_scan_interval_sec + ' 秒'); loadDNSHostsOptPage(); } catch (e) { toast(e.message, true); }
      };

      document.getElementById('cfopt-auto').onchange = async function () {
        try { await saveState(); toast(this.checked ? '已开启每日定时自动重测（失效也会自动切换新边缘 IP）' : '已关闭每日定时自动重测'); } catch (e) { toast(e.message, true); }
      };
      document.getElementById('cfopt-fam').onchange = async function () {
        try { await saveState(); toast('已切换 CF 优选协议栈配置'); } catch (e) { toast(e.message, true); }
      };
      document.getElementById('cfopt-auto-save-btn').onclick = async function () {
        try { await saveState(); toast('CF 自动识别与直连策略已保存并同步 MosDNS'); loadDNSHostsOptPage(); } catch (e) { toast(e.message, true); }
      };
      document.getElementById('cfopt-scan-btn').onclick = async function () {
        var btn = document.getElementById('cfopt-scan-btn');
        btn.disabled = true; btn.textContent = '⏳ 正在识别 CF 域名…';
        try {
          var res = await api('/dns/cfopt/scan', { method: 'POST' });
          toast('扫描完成：新增 ' + (res.added || 0) + ' 个，累计识别 ' + (res.total || 0) + ' 个 CF CDN 网站');
          loadDNSHostsOptPage();
        } catch (e) { toast(e.message, true); } finally { btn.disabled = false; btn.textContent = '🔍 立即扫描 CF 网站'; }
      };
      var cfPageSize = Number(localStorage.getItem('mam_cf_page_size') || 10);
      if (!cfPageSize || cfPageSize < 1 || cfPageSize > 200) cfPageSize = 10;
      var cfPage = Number(window._cfDiscPage || 1);
      var psSel = document.getElementById('cfdisc-ps-sel');
      var psCustom = document.getElementById('cfdisc-ps-custom');
      if (cfPageSize === 10 || cfPageSize === 20 || cfPageSize === 50) {
        psSel.value = String(cfPageSize);
        psCustom.style.display = 'none';
      } else {
        psSel.value = 'custom';
        psCustom.style.display = 'inline-block';
        psCustom.value = String(cfPageSize);
      }

      var cfFilter = window._cfDiscFilter || 'all';
      var cfSearch = String(window._cfDiscSearch || '').trim().toLowerCase();

      function getFilteredCFDisc() {
        return cfDisc.filter(function (cd) {
          var dom = String(cd.domain || '').toLowerCase();
          var isEx = !!cfExclSet[dom];
          var isPrx = !isEx && String(cd.route_mode || '').toLowerCase() === 'proxy';
          if (cfFilter === 'direct' && (isEx || isPrx)) return false;
          if (cfFilter === 'proxy' && !isPrx) return false;
          if (cfFilter === 'excluded' && !isEx) return false;
          if (cfSearch) {
            var hay = dom + ' ' + String(cd.client_ip || '').toLowerCase() + ' ' + String(cd.route_reason || '').toLowerCase();
            if (hay.indexOf(cfSearch) === -1) return false;
          }
          return true;
        });
      }

      function renderCFDiscTable() {
        root.querySelectorAll('[data-cf-filter]').forEach(function (btn) {
          var active = btn.getAttribute('data-cf-filter') === cfFilter;
          btn.classList.toggle('pri', active);
        });
        var filtered = getFilteredCFDisc();
        var total = filtered.length;
        var totalPages = Math.max(1, Math.ceil(total / cfPageSize));
        if (cfPage < 1) cfPage = 1;
        if (cfPage > totalPages) cfPage = totalPages;
        window._cfDiscPage = cfPage;
        var start = (cfPage - 1) * cfPageSize;
        var slice = filtered.slice(start, start + cfPageSize);
        var tbody = document.getElementById('cfdisc-tbody');
        if (tbody) {
          tbody.innerHTML = slice.length ? slice.map(function (cd) {
            var dom = String(cd.domain || '').toLowerCase();
            var isEx = !!cfExclSet[dom];
            var cip = String(cd.client_ip || '').trim();
            var cname = cip && clientNameByIP[cip] ? clientNameByIP[cip] : '';
            var clientCell = cip
              ? ('<span class="wis-mono" style="font-size:11.5px">' + esc(cip) + '</span>' + (cname ? (' <span class="wis-muted" style="font-size:11px">(' + esc(cname) + ')</span>') : ''))
              : '<span class="wis-muted">-</span>';
            var rMode = String(cd.route_mode || '').toLowerCase();
            var rReason = String(cd.route_reason || '').trim();
            var isProxyBlocked = (rMode === 'proxy');
            var stBadge = isEx
              ? '<span class="wis-pill">已排除 (走代理)</span>'
              : (isProxyBlocked
                ? '<span class="wis-pill warn" title="' + esc(rReason || '直连 TLS/SNI 探活未通过，已自动交由代理') + '">' + esc(rReason || 'SNI受阻 · 走代理') + '</span>'
                : (!st.cf_auto_bind
                  ? '<span class="wis-pill">未启用绑定</span>'
                  : (st.cf_bypass_proxy
                    ? '<span class="wis-pill ok" title="' + esc(rReason || '直连可达 · 排在 AI/TG/GFW 规则之后') + '">直连优选</span>'
                    : '<span class="wis-pill pri" title="' + esc(rReason || '已绑定优选 IP，路由按分流规则决定') + '">仅绑定 Hosts</span>')));
            return '<tr>' +
              '<td class="wis-mono"><b>' + esc(cd.domain) + '</b></td>' +
              '<td>' + clientCell + '</td>' +
              '<td class="wis-mono wis-muted" style="font-size:11.5px">' + esc(cd.orig_ip || '-') + '</td>' +
              '<td class="wis-mono" style="color:#34d399;font-weight:700">' + esc((isEx || isProxyBlocked) ? '-' : (cd.bound_ip || bestCFIP || '待先跑优选')) + '</td>' +
              '<td>' + stBadge + '</td>' +
              '<td class="wis-mono wis-muted" style="font-size:11.5px">' + esc(cd.last_seen || '-') + '</td>' +
              '<td style="text-align:right;white-space:nowrap">' +
                '<button type="button" class="wis-btn sm" data-cf-recheck="' + esc(dom) + '" title="即时重跑 6 关探活（境外 DoH + 污染对照 + TLS/SNI + 代理双端对比）" style="margin-right:4px">↻ 重测</button>' +
                (isEx
                  ? '<button type="button" class="wis-btn sm" data-cf-unexcl="' + esc(dom) + '">恢复优选</button>'
                  : (isProxyBlocked
                    ? '<button type="button" class="wis-btn sm" data-cf-force-direct="' + esc(dom) + '" style="color:#34d399" title="覆盖自动判定，强制绑定 CF 优选 IP 并走直连">强制直连</button>'
                    : '<button type="button" class="wis-btn sm" data-cf-excl="' + esc(dom) + '" style="color:#fbbf24">排除 / 走代理</button>')) +
              '</td>' +
            '</tr>';
          }).join('') : '<tr><td colspan="7" class="wis-muted" style="text-align:center;padding:16px">' + (cfDisc.length ? '当前筛选条件下无匹配域名' : '暂未识别到 CF CDN 网站，开启上方开关或点击「🔍 立即扫描 CF 网站」即可自动整理。') + '</td></tr>';
        }
        var infoEl = document.getElementById('cfdisc-page-info');
        if (infoEl) infoEl.textContent = '共 ' + total + ' 条' + (total !== cfDisc.length ? (' / 总 ' + cfDisc.length + ' 条') : '') + ' · 当前第 ' + cfPage + ' / ' + totalPages + ' 页';
        var tpEl = document.getElementById('cfdisc-total-pages');
        if (tpEl) tpEl.textContent = '/ ' + totalPages + ' 页';
        var jEl = document.getElementById('cfdisc-jump');
        if (jEl) { jEl.value = String(cfPage); jEl.max = String(totalPages); }
        document.getElementById('cfdisc-first').disabled = (cfPage <= 1);
        document.getElementById('cfdisc-prev').disabled = (cfPage <= 1);
        document.getElementById('cfdisc-next').disabled = (cfPage >= totalPages);
        document.getElementById('cfdisc-last').disabled = (cfPage >= totalPages);
        var pager = document.getElementById('cfdisc-pager');
        if (pager) pager.style.display = total ? 'flex' : 'none';
      }
      renderCFDiscTable();

      root.querySelectorAll('[data-cf-filter]').forEach(function (btn) {
        btn.onclick = function () {
          cfFilter = this.getAttribute('data-cf-filter') || 'all';
          window._cfDiscFilter = cfFilter;
          cfPage = 1;
          renderCFDiscTable();
        };
      });
      var cfSearchInp = document.getElementById('cfdisc-search');
      if (cfSearchInp) {
        cfSearchInp.oninput = function () {
          cfSearch = String(this.value || '').trim().toLowerCase();
          window._cfDiscSearch = cfSearch;
          cfPage = 1;
          renderCFDiscTable();
        };
      }

      psSel.onchange = function () {
        if (this.value === 'custom') {
          psCustom.style.display = 'inline-block';
          psCustom.value = String(cfPageSize);
          psCustom.focus();
          psCustom.select();
          return;
        }
        psCustom.style.display = 'none';
        cfPageSize = Math.max(1, Math.min(200, Number(this.value) || 10));
        localStorage.setItem('mam_cf_page_size', String(cfPageSize));
        cfPage = 1;
        renderCFDiscTable();
      };
      function applyCustomPageSize() {
        var n = Math.max(1, Math.min(200, Math.floor(Number(psCustom.value) || 10)));
        psCustom.value = String(n);
        cfPageSize = n;
        localStorage.setItem('mam_cf_page_size', String(cfPageSize));
        cfPage = 1;
        renderCFDiscTable();
      }
      psCustom.onchange = applyCustomPageSize;
      psCustom.onkeydown = function (ev) { if (ev.key === 'Enter') applyCustomPageSize(); };
      document.getElementById('cfdisc-first').onclick = function () { cfPage = 1; renderCFDiscTable(); };
      document.getElementById('cfdisc-prev').onclick = function () { cfPage = Math.max(1, cfPage - 1); renderCFDiscTable(); };
      document.getElementById('cfdisc-next').onclick = function () { cfPage = cfPage + 1; renderCFDiscTable(); };
      document.getElementById('cfdisc-last').onclick = function () { cfPage = Math.max(1, Math.ceil(getFilteredCFDisc().length / cfPageSize)); renderCFDiscTable(); };
      var jumpInp = document.getElementById('cfdisc-jump');
      jumpInp.onchange = function () { cfPage = Math.floor(Number(this.value) || 1); renderCFDiscTable(); };
      jumpInp.onkeydown = function (ev) { if (ev.key === 'Enter') { cfPage = Math.floor(Number(this.value) || 1); renderCFDiscTable(); } };

      async function handleCFExclAction(ev) {
        var btnRC = ev.target && ev.target.closest ? ev.target.closest('[data-cf-recheck]') : null;
        if (btnRC) {
          var dr = String(btnRC.getAttribute('data-cf-recheck') || '').toLowerCase();
          btnRC.disabled = true; btnRC.textContent = '⏳…';
          try {
            var res = await api('/dns/cfopt/recheck', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ domain: dr }) });
            if (res && res.removed) {
              toast(dr + '：' + (res.reason || '非 CF 站已自动移出'));
            } else {
              toast(dr + ' 重测完成：' + ((res && res.route_reason) || (res && res.route_mode) || '已更新'));
            }
            loadDNSHostsOptPage();
          } catch (e) { toast(e.message, true); btnRC.disabled = false; btnRC.textContent = '↻ 重测'; }
          return;
        }
        var btnEx = ev.target && ev.target.closest ? ev.target.closest('[data-cf-excl]') : null;
        if (btnEx) {
          var d = String(btnEx.getAttribute('data-cf-excl') || '').toLowerCase();
          if (d && cfExcl.indexOf(d) === -1) cfExcl.push(d);
          try { await saveState(); toast('已排除 ' + d + '，已移出托管 Hosts 与直连（走原分流/代理）'); loadDNSHostsOptPage(); } catch (e) { toast(e.message, true); }
          return;
        }
        var btnFD = ev.target && ev.target.closest ? ev.target.closest('[data-cf-force-direct]') : null;
        if (btnFD) {
          var d3 = String(btnFD.getAttribute('data-cf-force-direct') || '').toLowerCase();
          cfExcl = cfExcl.filter(function (x) { return String(x || '').toLowerCase() !== d3; });
          cfDisc.forEach(function (item) {
            if (String(item.domain || '').toLowerCase() === d3) {
              item.route_mode = 'direct';
              item.route_reason = '手工强制直连';
            }
          });
          try { await saveState(); toast('已将 ' + d3 + ' 切换为强制直连优选并同步 MosDNS / 代理内核'); loadDNSHostsOptPage(); } catch (e) { toast(e.message, true); }
          return;
        }
        var btnUn = ev.target && ev.target.closest ? ev.target.closest('[data-cf-unexcl]') : null;
        if (btnUn) {
          var d2 = String(btnUn.getAttribute('data-cf-unexcl') || '').toLowerCase();
          cfExcl = cfExcl.filter(function (x) { return String(x || '').toLowerCase() !== d2; });
          try {
            await saveState();
            var rcRes = await api('/dns/cfopt/recheck', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ domain: d2 }) });
            toast('已移出排除并完成 6 关重测：' + ((rcRes && rcRes.route_reason) || '已更新'));
            loadDNSHostsOptPage();
          } catch (e) { toast(e.message, true); loadDNSHostsOptPage(); }
        }
      }
      var cfTbodyEl = document.getElementById('cfdisc-tbody');
      if (cfTbodyEl) cfTbodyEl.onclick = handleCFExclAction;
      root.querySelectorAll('.wis-pill [data-cf-unexcl]').forEach(function (b) {
        b.onclick = handleCFExclAction;
      });

      document.getElementById('cfopt-run-btn').onclick = async function () {
        var btn = document.getElementById('cfopt-run-btn');
        btn.disabled = true; btn.textContent = '⏳ 粗筛 + 单路串行测速中（约 10 秒）…';
        try {
          var fam = document.getElementById('cfopt-fam').value;
          var res = await api('/dns/cfopt/run', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ family: fam }) });
          var top = (res.ranked && res.ranked[0]) || null;
          toast('Cloudflare 两阶段优选完成：Top 1 ' + (top ? (top.ip + (top.speed_mbps ? (' · ' + top.speed_mbps + ' MB/s') : '') + ' · ' + top.latency_ms + 'ms') : ('共 ' + ((res.ranked || []).length) + ' 个节点')));
          loadDNSHostsOptPage();
        } catch (e) { toast(e.message, true); } finally { btn.disabled = false; btn.textContent = '⚡ 立即并发测速优选'; }
      };
      document.getElementById('ho-add-btn').onclick = async function () {
        var dom = document.getElementById('ho-dom').value.trim();
        var ips = document.getElementById('ho-ips').value.split(/[\s,]+/).map(function (s) { return s.trim(); }).filter(Boolean);
        var port = Number(document.getElementById('ho-port').value) || 443;
        var useCF = document.getElementById('ho-cf').checked;
        var bypassProxy = document.getElementById('ho-bypass').checked;
        if (!dom) { toast('请输入目标域名', true); return; }
        if (!ips.length && !useCF) { toast('请填写候选 IP 或勾选「采用 CF 最优 IP」', true); return; }
        hosts.push({ id: 'ho-' + Date.now(), domain: dom, candidates: ips, use_cf_opt: useCF, bypass_proxy: bypassProxy, probe_port: port, enabled: true });
        try { await saveState(); toast('已添加并自动完成测速写入 MosDNS'); loadDNSHostsOptPage(); } catch (e) { toast(e.message, true); }
      };
      root.querySelectorAll('[data-ho-del]').forEach(function (b) {
        b.onclick = async function () {
          hosts.splice(Number(b.getAttribute('data-ho-del')), 1);
          try { await saveState(); toast('已删除并同步 MosDNS'); loadDNSHostsOptPage(); } catch (e) { toast(e.message, true); }
        };
      });
      document.getElementById('ho-save-btn').onclick = async function () {
        try { await saveState(); toast('Hosts 优选配置已保存并同步至 MosDNS'); loadDNSHostsOptPage(); } catch (e) { toast(e.message, true); }
      };
      document.getElementById('ho-probe-btn').onclick = async function () {
        try { await api('/dns/hosts-opt/probe', { method: 'POST' }); toast('已完成全部候选 IP 重新测速排序'); loadDNSHostsOptPage(); } catch (e) { toast(e.message, true); }
      };
    } catch (e) {
      if (!isViewLoadCurrent(loadToken)) return;
      root.innerHTML = '<div class="wis-card"><div class="wis-pill bad">' + esc(e.message) + '</div></div>';
    }
  }

  async function loadExternalAccessPage(silent) {
    var root = document.getElementById('wis-custom-view');
    if (!root) return;
    var loadToken = beginViewLoad();
    var alreadyRendered = !!root.querySelector('#ext-subtabs');
    if (!silent && !alreadyRendered) {
      root.innerHTML = '<div class="wis-card"><div class="wis-muted">正在加载外网入口套件（DDNS · 证书 · 反向代理 · 跟随 MAC 端口映射）…</div></div>';
    }
    try {
      var res = await Promise.all([api('/external/state'), api('/clients'), api('/external/cftunnel/status').catch(function () { return null; })]);
      if (!isViewLoadCurrent(loadToken)) return;
      var extRevision = (res[0] && res[0].revision) || '';
      var st = (res[0] && res[0].state) || {};
      var pfStats = (res[0] && res[0].pf_stats) || {};
      var stunStats = (res[0] && res[0].stun_stats) || {};
      var stunLogs = (res[0] && Array.isArray(res[0].stun_logs)) ? res[0].stun_logs : [];
      window._extDetailsOpen = window._extDetailsOpen || {};
      function detOpenAttr(key) { return window._extDetailsOpen[key] ? ' open' : ''; }
      var clients = (res[1] && res[1].clients) || [];
      var cfTun = res[2] || { installed: false, active: false, has_token: false, config: { enabled: false, protocol: 'http2', edge_ip: 'auto' }, logs: '' };
      var cfCfg = cfTun.config || { enabled: false, protocol: 'http2', edge_ip: 'auto' };
      var ddns = st.ddns || [];
      var certs = st.certificates || [];
      var pl = st.proxy_listener || { enabled: false, http_port: 8080, https_port: 8443, redirect_http: false };
      var rRules = st.reverse_rules || [];
      var pFwds = st.port_forwards || [];
      var stunList = st.stun_tunnels || [];

      var extSaveChain = Promise.resolve();
      var extSaveBlocked = false;
      function saveExtState(msg) {
        if (extSaveBlocked) {
          toast('当前外网入口配置已过期，请刷新页面后再保存', true);
          return Promise.resolve();
        }
        st.ddns = ddns;
        st.proxy_listener = {
          enabled: document.getElementById('ext-rp-en').checked,
          http_port: Number(document.getElementById('ext-rp-http').value) || 0,
          https_port: Number(document.getElementById('ext-rp-https').value) || 0,
          redirect_http: document.getElementById('ext-rp-redir').checked
        };
        st.reverse_rules = rRules;
        st.port_forwards = pFwds;
        st.stun_tunnels = stunList;
        var stunAutoSyncEl = document.getElementById('stun-auto-sync');
        if (stunAutoSyncEl) st.stun_auto_sync_router = !!stunAutoSyncEl.checked;
        var snapshot = JSON.parse(JSON.stringify(st));
        extSaveChain = extSaveChain.then(async function () {
          if (extSaveBlocked) return;
          try {
            var saved = await api('/external/state', {
              method: 'PUT',
              headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify(Object.assign({}, snapshot, { base_revision: extRevision }))
            });
            if (saved && saved.revision) extRevision = saved.revision;
            toast(msg || '外网入口配置已生效');
            if (curSection === 'inbounds' && curTab === 'external') await loadExternalAccessPage(true);
          } catch (e) {
            if (e.code === 'revision_conflict') {
              extSaveBlocked = true;
              toast('外网入口配置已在其他页面修改，已停止保存；请刷新页面后重试', true);
              if (curSection === 'inbounds' && curTab === 'external') loadExternalAccessPage();
            } else {
              toast('外网入口保存失败：' + e.message, true);
            }
          }
        });
        return extSaveChain;
      }

      var curExtTab = window._extSubTab || 'ddns';
      var cfRoutes = (cfTun && Array.isArray(cfTun.routes)) ? cfTun.routes : [];
      var cfOnlineRoutesCount = cfRoutes.filter(function (r) { return r && !r.disabled; }).length;
      var extTabsDef = [
        { id: 'ddns',     label: '🌍 双栈 DDNS',   badge: ddns.length ? String(ddns.length) : '' },
        { id: 'certs',    label: '🔐 TLS 证书',    badge: certs.length ? String(certs.length) : '' },
        { id: 'proxy',    label: '🔀 反向代理',     badge: rRules.length ? String(rRules.length) : '' },
        { id: 'stun',     label: '⚡ STUN 穿透',    badge: stunList.length ? String(stunList.length) : '' },
        { id: 'cftunnel', label: '☁️ CF Tunnel',   badge: cfTun.connected ? (cfOnlineRoutesCount ? (cfOnlineRoutesCount + ' 域名') : ('已连 ' + (cfTun.edge_count || 1) + ' 路')) : (cfTun.active ? '建连中' : (cfTun.installed ? '已停用' : '')) },
        { id: 'portfwd',  label: '🎯 端口映射',     badge: pFwds.length ? String(pFwds.length) : '' }
      ];
      if (!extTabsDef.some(function (t) { return t.id === curExtTab; })) curExtTab = 'ddns';
      var extPaneSty = function (id) { return 'display:' + (curExtTab === id ? 'flex' : 'none') + ';flex-direction:column;gap:14px'; };
      var extGuideBox = function (title, items) {
        var dkey = 'guide:' + title;
        return '<details data-ext-det="' + esc(dkey) + '"' + detOpenAttr(dkey) + ' style="margin-top:2px;padding:10px 14px;border-radius:12px;background:rgba(15,23,42,.32);border:1px solid rgba(148,163,184,.16)">' +
          '<summary style="cursor:pointer;font-size:12.5px;font-weight:700;color:var(--w-tx);user-select:none">📖 ' + title + '</summary>' +
          '<div style="margin-top:10px;display:flex;flex-direction:column;gap:7px;font-size:12px;line-height:1.65;color:var(--w-mut)">' +
            items.map(function (it) { return '<div>' + it + '</div>'; }).join('') +
          '</div>' +
        '</details>';
      };

      root.innerHTML =
        '<div style="display:flex;flex-direction:column;gap:12px">' +
          '<div id="ext-subtabs" style="display:flex;flex-wrap:wrap;gap:6px;padding:6px;border-radius:12px;background:rgba(15,23,42,.38);border:1px solid rgba(148,163,184,.16)">' +
            extTabsDef.map(function (t) {
              var on = t.id === curExtTab;
              return '<button type="button" class="wis-btn sm ' + (on ? 'pri' : '') + '" data-ext-tab="' + t.id + '" style="display:inline-flex;align-items:center;gap:6px">' +
                t.label + (t.badge ? (' <span class="wis-pill ' + (on ? '' : 'acc') + '" style="font-size:10px;padding:1px 6px">' + esc(t.badge) + '</span>') : '') +
              '</button>';
            }).join('') +
          '</div>' +

          /* 1. DDNS */
          '<div data-ext-pane="ddns" style="' + extPaneSty('ddns') + '">' +
          '<div class="wis-card">' +
            '<div class="wis-card-hd" style="flex-wrap:wrap;gap:8px">' +
              '<div><div class="wis-card-t">🌍 DDNS 动态域名自动解析（IPv4 / IPv6 双栈物理口直探）</div><div class="wis-muted" style="font-size:12px">支持 Cloudflare API v4 · DNSPod · 自定义 Webhook；每 5 分钟后台自动巡检公网 IP 变更并同步</div></div>' +
              '<button type="button" class="wis-btn sm pri" id="ext-ddns-run">↻ 立即探测并同步全部</button>' +
            '</div>' +
            '<div style="display:flex;flex-wrap:wrap;gap:8px;margin-bottom:10px">' +
              '<select id="ddns-prov" class="wis-sel" style="width:140px;height:32px;box-sizing:border-box"><option value="cloudflare">Cloudflare</option><option value="dnspod">DNSPod</option><option value="webhook">Webhook URL</option></select>' +
              '<select id="ddns-stk" class="wis-sel" style="width:110px;height:32px;box-sizing:border-box"><option value="ipv4">公网 IPv4</option><option value="ipv6">公网 IPv6</option></select>' +
              '<input id="ddns-dom" class="wis-inp wis-mono" placeholder="完整域名 (如 home.example.com)" style="width:210px;height:32px;box-sizing:border-box">' +
              '<input id="ddns-tok" type="password" class="wis-inp wis-mono" placeholder="CF API Token / DNSPod ID,Token / Webhook" style="flex:1;min-width:210px;height:32px;box-sizing:border-box">' +
              '<button type="button" class="wis-btn sm" id="ddns-add">+ 添加 DDNS</button>' +
            '</div>' +
            '<div style="overflow-x:auto"><table class="wis-tbl" style="width:100%">' +
              '<thead><tr><th>启用</th><th>服务商</th><th>栈</th><th>域名</th><th>当前公网 IP / 状态</th><th>最近检测</th><th style="text-align:right">操作</th></tr></thead>' +
              '<tbody>' + (ddns.length ? ddns.map(function (d, di) {
                return '<tr>' +
                  '<td><input type="checkbox" data-ddns-en="' + di + '" ' + (d.enabled ? 'checked' : '') + '></td>' +
                  '<td>' + esc(d.provider) + '</td>' +
                  '<td class="wis-mono">' + esc((d.ip_stack || 'ipv4').toUpperCase()) + '</td>' +
                  '<td class="wis-mono"><b>' + esc(d.domain) + '</b></td>' +
                  '<td class="wis-mono" style="font-size:11.5px">' + esc(d.last_status || d.last_ip || '待同步') + '</td>' +
                  '<td class="wis-mono" style="font-size:11px">' + esc(d.last_sync_at || '--') + '</td>' +
                  '<td style="text-align:right"><button type="button" class="wis-btn sm" data-ddns-del="' + di + '" style="color:#f87171">删除</button></td>' +
                '</tr>';
              }).join('') : '<tr><td colspan="7" class="wis-muted" style="text-align:center;padding:14px">暂无 DDNS 任务</td></tr>') + '</tbody>' +
            '</table></div>' +
          '</div>' +
          extGuideBox('使用说明与各域名商 Token 获取指南（双栈 DDNS）', [
            '<b>1. Cloudflare API Token 获取：</b>登录 <code>dash.cloudflare.com</code> → 右上角头像 → <b>My Profile（我的个人资料）→ API Tokens → Create Token</b> → 选择模板 <b>Edit zone DNS（编辑区域 DNS）</b>（权限包含 <code>Zone · DNS · Edit</code> 与 <code>Zone · Zone · Read</code>），Zone Resources 选中你的根域名 → 创建后复制 Token 填入。',
            '<b>2. DNSPod（腾讯云）Token 获取：</b>登录 <code>console.dnspod.cn</code> → 右上角头像 → <b>API 密钥 → DNSPod Token → 创建密钥</b>，拿到 <code>ID</code> 和 <code>Token</code> 后按 <code>ID,Token</code>（英文逗号连接，无空格）格式填入。',
            '<b>3. 自定义 Webhook：</b>服务商选 <b>Webhook URL</b> 并填入完整回调地址，公网 IP 变动时将自动发送 POST 请求通知。',
            '<b>4. 双栈探测说明：</b>引擎直接绑定物理出口网卡探测真实公网 IPv4 / IPv6（绕过代理内核），每 5 分钟自动巡检；需先在域名商处手动建好对应 A / AAAA 记录或由权限允许时自动创建。'
          ]) +
          '</div>' +

          /* 2. TLS Certificates */
          '<div data-ext-pane="certs" style="' + extPaneSty('certs') + '">' +
          '<div class="wis-card">' +
            '<div class="wis-card-hd" style="flex-wrap:wrap;gap:8px">' +
              '<div><div class="wis-card-t">🔐 TLS 证书管理中心（Let\'s Encrypt 自动签发 · 自有导入 · ECC 自签泛域名）</div><div class="wis-muted" style="font-size:12px">证书供下方 SNI 多域名反向代理零重启热加载匹配</div></div>' +
              '<div style="display:flex;gap:8px;flex-wrap:wrap">' +
                '<button type="button" class="wis-btn sm" id="cert-self-btn">✨ 一键生成 ECC 自签证书</button>' +
                '<button type="button" class="wis-btn sm" id="cert-imp-btn">📥 导入自有 PEM 证书</button>' +
                '<button type="button" class="wis-btn sm pri" id="cert-acme-btn">🌐 Let\'s Encrypt 自动签发 (CF DNS)</button>' +
              '</div>' +
            '</div>' +
            '<div style="overflow-x:auto"><table class="wis-tbl" style="width:100%">' +
              '<thead><tr><th>名称</th><th>来源</th><th>覆盖域名 (SAN)</th><th>颁发机构</th><th>到期日期</th><th style="text-align:right">操作</th></tr></thead>' +
              '<tbody>' + (certs.length ? certs.map(function (c) {
                return '<tr>' +
                  '<td><b>' + esc(c.name) + '</b></td>' +
                  '<td><span class="wis-pill acc">' + esc(c.source) + '</span></td>' +
                  '<td class="wis-mono" style="font-size:11.5px">' + esc((c.domains || []).join(', ')) + '</td>' +
                  '<td style="font-size:11.5px">' + esc(c.issuer || '-') + '</td>' +
                  '<td class="wis-mono">' + esc(c.not_after) + ' <span class="wis-pill ' + (c.days_left > 14 ? 'ok' : 'warn') + '">' + c.days_left + ' 天</span></td>' +
                  '<td style="text-align:right"><button type="button" class="wis-btn sm" data-cert-del="' + esc(c.id) + '" style="color:#f87171">删除</button></td>' +
                '</tr>';
              }).join('') : '<tr><td colspan="6" class="wis-muted" style="text-align:center;padding:14px">暂无托管证书（开启 HTTPS 反代时若未导入证书将自动启用内置临时 ECC 证书）</td></tr>') + '</tbody>' +
            '</table></div>' +
          '</div>' +
          extGuideBox('使用说明与 Let\'s Encrypt DNS-01 权限说明（TLS 证书）', [
            '<b>1. Let\'s Encrypt 自动签发（推荐）：</b>点击「🌐 Let\'s Encrypt 自动签发」，支持单域名与 <code>*.example.com</code> 泛域名，无需开放 80 端口（走 Cloudflare DNS-01 验证），签发 ECC (EC-384) 证书并在到期前自动续期。',
            '<b>2. 所需 Cloudflare API Token 权限：</b>与双栈 DDNS 完全一致 —— <code>dash.cloudflare.com</code> → <b>API Tokens → Edit zone DNS</b>（需 <code>Zone · DNS · Edit</code> + <code>Zone · Zone · Read</code>），可直接使用同一 Token。',
            '<b>3. 自有 PEM 导入 / 自签 ECC：</b>支持粘贴已有完整链（<code>fullchain.pem</code>）与私钥（<code>privkey.pem</code>），或一键生成 10 年 ECC 自签泛域名证书供内网测试；所有证书由「🔀 反向代理」按 SNI 零重启热加载。'
          ]) +
          '</div>' +

          /* 3. SNI Reverse Proxy */
          '<div data-ext-pane="proxy" style="' + extPaneSty('proxy') + '">' +
          '<div class="wis-card">' +
            '<div class="wis-card-hd" style="flex-wrap:wrap;gap:8px">' +
              '<div><div class="wis-card-t">🔀 多域名 SNI &amp; 路径反向代理（内置轻量 Lucky / WebSocket 透传）</div><div class="wis-muted" style="font-size:12px">双栈监听，支持 *.example.com 泛域名、子路径分流与客户端 CIDR 白名单访问控制</div></div>' +
              '<div style="display:flex;gap:8px;flex-wrap:wrap">' +
                '<button type="button" class="wis-btn sm" id="ext-sync-router-rp">⚡ 同步端口到主路由</button>' +
                '<button type="button" class="wis-btn sm pri" id="ext-rp-save">💾 保存反向代理设置</button>' +
              '</div>' +
            '</div>' +
            '<div style="display:flex;flex-wrap:wrap;gap:14px;align-items:center;padding:10px 12px;border-radius:10px;background:rgba(15,23,42,.38);border:1px solid rgba(148,163,184,.16);margin-bottom:12px;font-size:12.5px">' +
              '<label style="display:inline-flex;align-items:center;gap:6px;font-weight:700;cursor:pointer"><input type="checkbox" id="ext-rp-en" ' + (pl.enabled ? 'checked' : '') + '> 启用反向代理监听</label>' +
              '<span>HTTP 端口 <input id="ext-rp-http" type="number" class="wis-inp wis-mono" value="' + (pl.http_port || 8080) + '" style="width:82px;height:28px;box-sizing:border-box"></span>' +
              '<span>HTTPS 端口 <input id="ext-rp-https" type="number" class="wis-inp wis-mono" value="' + (pl.https_port || 8443) + '" style="width:82px;height:28px;box-sizing:border-box"></span>' +
              '<label style="display:inline-flex;align-items:center;gap:5px;cursor:pointer"><input type="checkbox" id="ext-rp-redir" ' + (pl.redirect_http ? 'checked' : '') + '> HTTP 自动 301 跳转 HTTPS</label>' +
            '</div>' +
            '<div style="display:flex;flex-wrap:wrap;gap:8px;margin-bottom:10px">' +
              '<input id="rp-dom" class="wis-inp wis-mono" placeholder="前端域名 (如 nas.example.com)" style="width:190px;height:32px;box-sizing:border-box">' +
              '<input id="rp-path" class="wis-inp wis-mono" value="/" placeholder="路径前缀 /" style="width:95px;height:32px;box-sizing:border-box">' +
              '<input id="rp-tgt" class="wis-inp wis-mono" placeholder="内网目标 (如 http://192.168.1.10:8006)" style="flex:1;min-width:210px;height:32px;box-sizing:border-box">' +
              '<input id="rp-acl" class="wis-inp wis-mono" placeholder="白名单 CIDR（空=不限）" style="width:165px;height:32px;box-sizing:border-box">' +
              '<label style="display:inline-flex;align-items:center;gap:4px;font-size:12px;cursor:pointer"><input type="checkbox" id="rp-skip" checked> 忽略后端自签</label>' +
              '<button type="button" class="wis-btn sm" id="rp-add">+ 添加反代</button>' +
            '</div>' +
            '<div style="overflow-x:auto"><table class="wis-tbl" style="width:100%">' +
              '<thead><tr><th>启用</th><th>匹配域名</th><th>路径</th><th>转发目标后端</th><th>访问控制</th><th style="text-align:right">操作</th></tr></thead>' +
              '<tbody>' + (rRules.length ? rRules.map(function (rl, ri) {
                return '<tr>' +
                  '<td><input type="checkbox" data-rp-en="' + ri + '" ' + (rl.enabled ? 'checked' : '') + '></td>' +
                  '<td class="wis-mono"><b>' + esc(rl.domain) + '</b></td>' +
                  '<td class="wis-mono">' + esc(rl.path_prefix || '/') + '</td>' +
                  '<td class="wis-mono">' + esc(rl.target_url) + '</td>' +
                  '<td class="wis-mono" style="font-size:11px">' + esc((rl.allowed_cidrs && rl.allowed_cidrs.length) ? rl.allowed_cidrs.join(', ') : '全部放行') + '</td>' +
                  '<td style="text-align:right"><button type="button" class="wis-btn sm" data-rp-del="' + ri + '" style="color:#f87171">删除</button></td>' +
                '</tr>';
              }).join('') : '<tr><td colspan="6" class="wis-muted" style="text-align:center;padding:14px">暂无反向代理规则</td></tr>') + '</tbody>' +
            '</table></div>' +
          '</div>' +
          extGuideBox('使用说明与主路由放行指南（SNI 反向代理）', [
            '<b>1. 监听端口设置：</b>家宽通常封锁 80 / 443 端口，建议将 HTTPS 端口设为高位端口（如 <code>8443</code> / <code>11111</code>），勾选「启用反向代理监听」并点击「💾 保存反向代理设置」。',
            '<b>2. 规则与后端 HTTPS：</b>支持 <code>*.example.com</code> 泛域名与子路径前缀分流，原生透传 WebSocket；后端为 HTTPS 自签服务（如 PVE <code>https://192.168.x.x:8006</code>）时请保持勾选「忽略后端自签」。',
            '<b>3. 联动主路由放行：</b>配置完成后点击右上角「⚡ 同步端口到主路由」，即可自动向 RouterOS（含 <code>dstnat</code> + <code>forward accept</code>）、爱快 iKuai 下发端口映射或生成 OpenWrt UCI 脚本。'
          ]) +
          '</div>' +

          /* 4. Native STUN NAT Traversal (Lucky STUN Equivalent) */
          '<div data-ext-pane="stun" style="' + extPaneSty('stun') + '">' +
          '<div class="wis-card" style="border-color:rgba(56,189,248,.3)">' +
            '<div class="wis-card-hd" style="flex-wrap:wrap;gap:8px">' +
              '<div><div class="wis-card-t">⚡ STUN 内网穿透（无公网 IPv4 打洞 · 原生平替 Lucky）</div><div class="wis-muted" style="font-size:12px">适用于无公网 IPv4 的 NAT1 宽带：TCP 长连接保活打洞并转发至内网服务，端口变动自动推送 Webhook（支持 <code>#{ip}</code> <code>#{port}</code> <code>#{addr}</code>）。旁路由部署时请点击右侧「联动主路由放行」自动下发 DNAT 与防火墙放行。</div></div>' +
              '<div style="display:flex;gap:8px;align-items:center;flex-wrap:wrap">' +
                '<button type="button" class="wis-btn sm" id="stun-nat-btn">🔍 检测当前 NAT 类型</button>' +
                '<button type="button" class="wis-btn sm" id="stun-sync-router">🔗 联动主路由放行</button>' +
                '<label style="display:inline-flex;align-items:center;gap:4px;font-size:12px;white-space:nowrap;cursor:pointer;padding:0 4px" title="开启后，新增或启用 STUN 穿透规则时自动联动主路由下发 DNAT 与防火墙放行"><input type="checkbox" id="stun-auto-sync" ' + (st.stun_auto_sync_router ? 'checked' : '') + '> 自动放行</label>' +
                '<button type="button" class="wis-btn sm" id="stun-ref-btn">🔄 刷新映射</button>' +
              '</div>' +
            '</div>' +
            '<div id="stun-nat-out" style="margin-bottom:8px"></div>' +
            '<div style="display:flex;gap:8px;flex-wrap:wrap;margin-bottom:8px;align-items:center;padding:8px 10px;border-radius:10px;background:rgba(15,23,42,.35);border:1px solid rgba(148,163,184,.16)">' +
              '<span style="font-size:12px;font-weight:600;white-space:nowrap">🔑 CF 302 跳转 Token</span>' +
              '<input id="stun-cf-tok" type="password" class="wis-inp wis-mono" placeholder="' + (st.stun_cf_token ? '已保存 CF 302 Token（留空保持不变）' : '可选：粘贴带 Single Redirect:Edit 权限的 CF Token（留空自动复用 DDNS/CF Tunnel Token）') + '" style="flex:1;min-width:240px;font-size:11.5px">' +
              (st.stun_cf_token ? '<span class="wis-pill ok" style="font-size:10.5px">已配置</span>' : '<span class="wis-pill" style="font-size:10.5px">自动复用</span>') +
              '<button type="button" class="wis-btn sm" id="stun-cf-tok-save">保存 Token</button>' +
              (st.stun_cf_token ? '<button type="button" class="wis-btn sm" id="stun-cf-tok-clear" style="color:#f87171">清空</button>' : '') +
            '</div>' +
            '<div style="display:flex;gap:8px;flex-wrap:wrap;margin-bottom:10px;align-items:center">' +
              '<input id="stun-name" class="wis-inp" placeholder="备注（如 回家入站打洞）" style="width:140px">' +
              '<select id="stun-proto" class="wis-sel" style="width:86px"><option value="tcp">TCP</option><option value="udp">UDP</option></select>' +
              '<input id="stun-lport" type="number" class="wis-inp wis-mono" placeholder="本机源端口" value="15556" style="width:96px">' +
              '<input id="stun-target" class="wis-inp wis-mono" placeholder="内网目标 (如 127.0.0.1:55556)" style="width:195px">' +
              '<input id="stun-host" class="wis-inp wis-mono" list="stun-ddns-list" placeholder="对外域名（可选，A记录联动）" style="width:190px">' +
              '<label style="display:inline-flex;align-items:center;gap:4px;font-size:12px;white-space:nowrap" title="打洞出新公网 IP 时，自动复用双栈 DDNS 中的 Cloudflare Token 更新该域名的 A 记录（建议使用独立子域名防与主 DDNS 冲突）"><input id="stun-sync-a" type="checkbox"> 自动同步 A 记录</label>' +
              '<input id="stun-redir-host" class="wis-inp wis-mono" placeholder="可选：302跳转域名 (如 go.example.com)" style="width:225px" title="固定免记端口域名：外网访问 https://该域名 时由 Cloudflare 自动 302 跳转到当前最新公网端口，大流量直连你家">' +
              '<select id="stun-redir-scheme" class="wis-sel" style="width:92px" title="302 跳转目标协议"><option value="http">跳 http</option><option value="https">跳 https</option></select>' +
              '<input id="stun-server" class="wis-inp wis-mono" placeholder="可选：自建 STUN (如 IP:3478)" style="width:185px" title="留空使用内置公共 STUN；填写自建 RFC 5389 STUN 地址 (IP:端口 或 域名:端口) 后仅走自建不回退">' +
              '<button type="button" class="wis-btn sm pri" id="stun-add" style="margin-left:auto">+ 添加穿透</button>' +
              '<button type="button" class="wis-btn sm" id="stun-cancel-edit" style="display:none">取消</button>' +
            '</div>' +
            '<div id="stun-notify-box" style="margin-bottom:10px;padding:8px 10px;border-radius:10px;background:rgba(15,23,42,.35);border:1px solid rgba(148,163,184,.16)">' +
              '<div style="display:flex;gap:10px;flex-wrap:wrap;align-items:center">' +
                '<span style="font-size:12px;font-weight:600;white-space:nowrap">🔔 联动通知</span>' +
                '<div id="stun-notify-seg" role="tablist" aria-label="联动方式" style="display:inline-flex;flex-wrap:wrap;border:1px solid var(--w-line);border-radius:10px;overflow:hidden">' +
                  '<button type="button" data-stun-notify-mode="" style="border:0;background:var(--w-accent);color:var(--w-on-accent);font-weight:600;padding:6px 14px;font-size:12.5px;cursor:pointer">不启用</button>' +
                  '<button type="button" data-stun-notify-mode="webhook" style="border:0;border-left:1px solid var(--w-line);background:transparent;color:var(--w-muted);padding:6px 14px;font-size:12.5px;cursor:pointer">Webhook</button>' +
                  '<button type="button" data-stun-notify-mode="qbittorrent" style="border:0;border-left:1px solid var(--w-line);background:transparent;color:var(--w-muted);padding:6px 14px;font-size:12.5px;cursor:pointer">qBittorrent</button>' +
                  '<button type="button" data-stun-notify-mode="transmission" style="border:0;border-left:1px solid var(--w-line);background:transparent;color:var(--w-muted);padding:6px 14px;font-size:12.5px;cursor:pointer">Transmission</button>' +
                  '<button type="button" data-stun-notify-mode="deluge" style="border:0;border-left:1px solid var(--w-line);background:transparent;color:var(--w-muted);padding:6px 14px;font-size:12.5px;cursor:pointer">Deluge</button>' +
                  '<button type="button" data-stun-notify-mode="utorrent" style="border:0;border-left:1px solid var(--w-line);background:transparent;color:var(--w-muted);padding:6px 14px;font-size:12.5px;cursor:pointer">μTorrent</button>' +
                  '<button type="button" data-stun-notify-mode="aria2" style="border:0;border-left:1px solid var(--w-line);background:transparent;color:var(--w-muted);padding:6px 14px;font-size:12.5px;cursor:pointer">aria2</button>' +
                '</div>' +
                '<span class="wis-muted" id="stun-notify-hint" style="font-size:11.5px;flex:1;min-width:220px">公网端口变化时不做联动通知。</span>' +
              '</div>' +
              '<div id="stun-notify-webhook" style="display:none;margin-top:8px">' +
                '<input id="stun-webhook" class="wis-inp wis-mono" placeholder="端口变动 Webhook URL（支持 #{ip} #{port} #{addr} 模板变量）" style="width:100%;box-sizing:border-box">' +
              '</div>' +
              '<div id="stun-notify-bt" style="display:none;margin-top:8px;gap:8px;flex-wrap:wrap;align-items:center">' +
                '<label style="display:inline-flex;align-items:center;gap:6px;font-size:12px;white-space:nowrap"><span id="stun-notify-url-label">WebUI 地址</span> <span style="color:#f87171">*</span><input id="stun-notify-url" class="wis-inp wis-mono" placeholder="http://192.168.1.20:8080" style="width:235px"></label>' +
                '<label style="display:inline-flex;align-items:center;gap:6px;font-size:12px;white-space:nowrap">用户名<input id="stun-notify-user" class="wis-inp" placeholder="可选（免认证留空）" autocomplete="off" style="width:150px"></label>' +
                '<label style="display:inline-flex;align-items:center;gap:6px;font-size:12px;white-space:nowrap"><span id="stun-notify-pass-label">密码</span><input id="stun-notify-pass" type="password" class="wis-inp" placeholder="可选（免认证留空）" autocomplete="new-password" style="width:175px"></label>' +
                '<button type="button" class="wis-btn sm" id="stun-notify-test">测试连接</button>' +
              '</div>' +
            '</div>' +
            '<datalist id="stun-ddns-list">' + (ddns || []).map(function (d) {
              var dom = String((d && d.domain) || '').trim();
              return dom ? '<option value="' + esc(dom) + '"></option>' : '';
            }).join('') + '</datalist>' +
            '<div style="overflow-x:auto"><table class="wis-tbl" style="width:100%">' +
              '<thead><tr><th>启用</th><th>名称</th><th>协议 / 源端口 → 目标</th><th>对外域名 / A 记录</th><th>实时公网映射地址</th><th>保活 / 同步 / 流量</th><th style="text-align:right">操作</th></tr></thead>' +
              '<tbody>' + (stunList.length ? stunList.map(function (sr, si) {
                var ss = stunStats[sr.id] || {};
                var pubHostClean = String(sr.public_host || '').trim();
                var pubDomainAddr = (pubHostClean && ss.public_port) ? (pubHostClean + ':' + ss.public_port) : '';
                var redirHostClean = String(sr.redirect_host || '').trim();
                var pubHtml = ss.public_addr
                  ? ('<div style="display:flex;flex-direction:column;align-items:flex-start;gap:4px">' +
                      '<span class="wis-pill ok wis-mono" style="cursor:pointer;white-space:nowrap" data-stun-cp="' + esc(ss.public_addr) + '" title="点击复制公网 IP:端口">' + esc(ss.public_addr) + ' 📋</span>' +
                      (pubDomainAddr ? ('<span class="wis-pill acc wis-mono" style="cursor:pointer;white-space:nowrap" data-stun-cp="' + esc(pubDomainAddr) + '" title="点击复制域名:端口">' + esc(pubDomainAddr) + ' 📋</span>') : '') +
                      (redirHostClean ? ('<a href="https://' + esc(redirHostClean) + '" target="_blank" rel="noopener noreferrer" class="wis-pill wis-mono" style="text-decoration:none;white-space:nowrap;border-color:rgba(250,204,21,.45);color:#fde047" title="固定免记端口入口：由 Cloudflare 自动 302 跳转到当前最新公网端口">🔗 https://' + esc(redirHostClean) + ' ↗</a>') : '') +
                    '</div>')
                  : (ss.last_error ? ('<span class="wis-pill bad" title="' + esc(ss.last_error) + '">异常: ' + esc(ss.last_error.slice(0, 26)) + '</span>') : '<span class="wis-muted">打洞探测中…</span>');
                var statusLine = [];
                if (ss.last_beat_at) statusLine.push('心跳 ' + ss.last_beat_at);
                if (ss.last_dns_sync) statusLine.push('DNS ' + ss.last_dns_sync);
                if (ss.last_redirect_sync) statusLine.push('CF ' + ss.last_redirect_sync);
                if (ss.last_notify) statusLine.push('联动 ' + ss.last_notify);
                else if (ss.last_webhook) statusLine.push('Hook ' + ss.last_webhook);
                var trafficLine = (ss.active_conns || 0) + ' 连接 · ↓' + fmtBytes(ss.rx_bytes || 0) + ' / ↑' + fmtBytes(ss.tx_bytes || 0);
                var syncBadge = sr.router_synced
                  ? ('<span class="wis-pill ok" style="font-size:10.5px;white-space:nowrap" title="已联动主路由放行 (' + esc(sr.router_synced_type || 'Router') + ' · ' + esc(sr.router_synced_at || '') + ')">主路由已放行 ✓</span>')
                  : '<span class="wis-pill warn" style="font-size:10.5px;white-space:nowrap" title="旁路由部署请点击上方「联动主路由放行」下发 DNAT 与防火墙放行">待放行</span>';
                var notifyLabels = { webhook: 'Webhook', qbittorrent: 'qBittorrent', transmission: 'Transmission', deluge: 'Deluge', utorrent: 'μTorrent', aria2: 'aria2' };
                var notifyMode0 = String(sr.notify_mode || '').toLowerCase();
                if (!notifyMode0 && sr.webhook_url) notifyMode0 = 'webhook';
                var notifyBadge = notifyLabels[notifyMode0]
                  ? ('<span class="wis-pill acc" style="font-size:10.5px;white-space:nowrap" title="联动通知：' + esc(notifyLabels[notifyMode0]) + ((sr.notify_url || sr.webhook_url) ? (' · ' + esc(sr.notify_url || sr.webhook_url)) : '') + '">🔔 ' + esc(notifyLabels[notifyMode0]) + '</span>')
                  : '';
                return '<tr data-stun-row="' + si + '" style="cursor:pointer" title="点击此行回显到上方表单进行修改">' +
                  '<td><input type="checkbox" data-stun-en="' + si + '" ' + (sr.enabled ? 'checked' : '') + '></td>' +
                  '<td><div style="display:flex;flex-direction:column;align-items:flex-start;gap:4px"><b>' + esc(sr.name || 'STUN穿透') + '</b><div style="display:flex;gap:4px;flex-wrap:wrap">' + syncBadge + notifyBadge + '</div></div></td>' +
                  '<td class="wis-mono" style="font-size:11.5px;white-space:nowrap"><div style="display:flex;flex-direction:column;align-items:flex-start;gap:3px">' +
                    '<div><span class="wis-pill acc">' + esc((sr.protocol || 'tcp').toUpperCase()) + '</span> :' + sr.listen_port + '</div>' +
                    '<div class="wis-muted" style="font-size:11px">→ ' + esc(sr.target_addr) + '</div>' +
                    '<input class="wis-inp wis-mono" data-stun-srv="' + si + '" value="' + esc(sr.stun_server || '') + '" placeholder="默认 STUN（可填自建）" title="自定义 STUN 服务器 (IP:端口 或 域名:端口)，留空使用内置公共 STUN" style="font-size:10.5px;padding:2px 6px;height:22px;width:165px;box-sizing:border-box;opacity:.9" />' +
                  '</div></td>' +
                  '<td><div style="display:flex;align-items:center;gap:8px;flex-wrap:nowrap">' +
                    '<input class="wis-inp wis-mono" data-stun-host="' + si + '" list="stun-ddns-list" value="' + esc(sr.public_host || '') + '" placeholder="留空自动匹配 DDNS" style="font-size:11.5px;min-width:150px;max-width:200px;flex:1;box-sizing:border-box" />' +
                    '<label style="display:inline-flex;align-items:center;gap:4px;font-size:11px;white-space:nowrap;color:var(--w-muted);cursor:pointer" title="打洞出新公网 IP 时自动更新该域名的 Cloudflare A 记录"><input type="checkbox" data-stun-synca="' + si + '" ' + (sr.sync_dns_a ? 'checked' : '') + '> 同步 A 记录</label>' +
                  '</div></td>' +
                  '<td>' + pubHtml + '</td>' +
                  '<td class="wis-muted wis-mono" style="font-size:11px;white-space:nowrap"><div style="display:flex;flex-direction:column;align-items:flex-start;gap:3px">' +
                    (statusLine.length ? ('<div>' + esc(statusLine.join(' · ')) + '</div>') : '') +
                    '<div>' + esc(trafficLine) + '</div>' +
                  '</div></td>' +
                  '<td style="text-align:right;white-space:nowrap">' +
                    ((sr.webhook_url || notifyMode0 === 'webhook') ? ('<button type="button" class="wis-btn sm" data-stun-wh="' + si + '" style="margin-right:4px">测试Hook</button>') : '') +
                    '<button type="button" class="wis-btn sm" data-stun-del="' + si + '" style="color:#f87171">删除</button>' +
                  '</td>' +
                '</tr>';
              }).join('') : '<tr><td colspan="7" class="wis-muted" style="text-align:center;padding:14px">暂无 STUN 内网穿透规则（可先点击右上角「检测当前 NAT 类型」）</td></tr>') + '</tbody>' +
            '</table></div>' +
            '<details data-ext-det="stun-logs"' + detOpenAttr('stun-logs') + ' style="margin-top:10px">' +
              '<summary class="wis-muted" style="cursor:pointer;font-size:11.5px;user-select:none">查看近期 STUN 打洞与联动日志（共 ' + stunLogs.length + ' 条）</summary>' +
              '<pre class="wis-mono" style="margin-top:6px;padding:10px;border-radius:8px;background:#0b1220;color:#cbd5e1;font-size:11px;max-height:180px;overflow:auto;white-space:pre-wrap">' + (stunLogs.length ? esc(stunLogs.join('\n')) : '暂无日志记录（启动规则、端口变化、DNS A 记录同步或 Webhook 推送时会自动记录）') + '</pre>' +
            '</details>' +
          '</div>' +
          extGuideBox('使用说明与 NAT1 前置条件（STUN 内网穿透）', [
            '<b>1. 先测 NAT 类型：</b>点击右上角「🔍 检测当前 NAT 类型」。只有 <b>Full Cone (NAT1 / 全锥型)</b> 宽带支持任意外网客户端直连打洞；若为 <b>NAT3 / NAT4</b>（或主路由未开 Full Cone），建议直接使用「☁️ CF Tunnel」。',
            '<b>2. 协议、保活与自建 STUN：</b><b>TCP</b> 适合 VLESS+REALITY / Trojan / Web 反代（内置 <code>SO_KEEPALIVE</code> 长连接保活防运营商 CGNAT 回收端口）；<b>UDP</b> 适合 WireGuard / Hysteria2。支持填写自建 RFC 5389 STUN 服务器（如 <code>IP:3478</code>，填后仅走自建不回退公共服务器）；点击任意规则行可回显到上方表单修改全部参数。',
            '<b>3. 旁路由主路由放行与自动回收：</b>添加规则后点击「🔗 联动主路由放行」（或勾选右侧 <b>「自动放行」</b>），将本机源端口（如 <code>15556</code>）在主路由做好 <code>DNAT + 防火墙 Forward 放行</code>；开启自动放行后，新增、停用、删除或改端口均自动同步并回收主路由上已失效的 <code>【m@mSTUN】</code> 规则。',
            '<b>4. 联动通知（BT 下载器自动改端口）：</b>穿透公网端口会变，BT 监听端口不跟着改就没有入站连接。在规则表单下方「🔔 联动通知」分段选择 <b>不启用 / Webhook / qBittorrent / Transmission / Deluge / μTorrent / aria2</b>，保存后端口每次变化网关自动登录下载器改监听端口（qBittorrent 同时关闭随机端口），失败重试 3 次，结果看规则列表状态与下方日志。<br>' +
              '• <b>怎么填：</b><b>WebUI 地址</b>填下载器的内网地址，如 <code>http://192.168.1.20:8080</code>（qBittorrent 常用 8080、Transmission 常用 9091、Deluge 常用 8112、μTorrent 常用 8080）；aria2 填 RPC 地址，如 <code>http://192.168.1.20:6800/jsonrpc</code>。<b>用户名/密码</b>开了 WebUI 认证才填，免认证留空；aria2 密码栏填 RPC secret、用户名留空。填完先点<b>「测试连接」</b>确认能登录，再保存规则。<br>' +
              '• <b>BitComet / eMule</b> 没有可靠的远程改端口 API，选项里不列，请用 <b>Webhook</b>（自定义 URL 推送 JSON，模板变量 <code>#{ip}</code>、<code>#{port}</code>、<code>#{addr}</code>、<code>#{name}</code>、<code>#{proto}</code>）自己接脚本，或手动改端口。<br>' +
              '• <b>凭据安全：</b>下载器账号密码只存本机（权限 <code>0600</code>），界面不回显、日志不记录；备份时<b>只进勾选「包含私密配置」的加密全量包，不进脱敏包</b>。WebUI 地址可填内网 NAS/本机，指向面板自身与云元数据地址会被拦截。',
            '<b>5. 导出联动：</b>可在规则上填写「对外域名」（支持选择已有 DDNS 域名），回家入站的「导出回家配置」会自动列出目标端口匹配的 TCP STUN 规则，并使用该域名和当前公网端口；没填对外域名时，会优先匹配解析到当前 STUN 公网 IP 的 DDNS 域名，否则回退为公网 IP。STUN 公网端口变化后，在导出弹窗点「刷新 STUN 地址」重新生成客户端配置。',
            '<b>6. 固定域名 302 自动跳转（免记端口 · 零中转服务器 · Cloudflare 免费版直接可用）：</b><br>' +
              '• <b>怎么用：</b>在规则里填写一个固定跳转域名（如 <code>go.example.com</code>，随时可点击该行回显到上方更换）。STUN 每次打洞拿到新端口后，面板会自动为该域名建好小黄云占位 DNS（<code>AAAA 100::</code>），并更新 Cloudflare <b>Dynamic Redirect Rule（302）</b>；你在外面永远只打开 <code>https://go.example.com</code>（无需记任何端口号），Cloudflare 边缘秒回 302 跳去最新的 <code>http://对外域名或公网IP:最新端口</code>，后续全部测速/视频大流量 <b>100% 直连你家不走中转</b>。<br>' +
              '• <b>获取 Cloudflare API Token（3 步）：</b>登录 <code>dash.cloudflare.com</code> → 右上角头像 → <b>My Profile → API Tokens → Create Token → Create Custom Token（创建自定义令牌）</b>，添加以下 3 条最小权限：<br>' +
              '&nbsp;&nbsp;1) <code>Zone</code> → <b>Single Redirect（单一重定向）</b> → <b>Edit（编辑）</b>（自动写入/更新 302 重定向规则）<br>' +
              '&nbsp;&nbsp;2) <code>Zone</code> → <b>DNS</b> → <b>Edit</b>（自动为跳转域名建小黄云代理占位记录）<br>' +
              '&nbsp;&nbsp;3) <code>Zone</code> → <b>Zone</b> → <b>Read</b>（自动匹配域名所属 Zone）<br>' +
              '&nbsp;&nbsp;Zone Resources 选你的目标域名 → 创建后粘贴到上方 <b>🔑 CF 302 跳转 Token</b> 保存即可（如果「双栈 DDNS」或「CF Tunnel」已配过含这 3 项权限的 Token，此处留空也会自动复用）。'
          ]) +
          '</div>' +

          /* 5. Cloudflare Tunnel (cloudflared) */
          '<div data-ext-pane="cftunnel" style="' + extPaneSty('cftunnel') + '">' +
          '<div class="wis-card" style="border-color:rgba(249,115,22,.32)">' +
            '<div class="wis-card-hd" style="flex-wrap:wrap;gap:8px">' +
              '<div>' +
                '<div class="wis-card-t">☁️ Cloudflare Tunnel (cloudflared) ' +
                  (cfTun.installed
                    ? (cfTun.connected
                        ? ('<span class="wis-pill ok">● 已连接 (' + (cfTun.edge_count || 1) + ' 路边缘)</span>')
                        : (cfTun.active
                            ? '<span class="wis-pill warn">⏳ 建连中 / 重试</span>'
                            : '<span class="wis-pill bad">⏹ 隧道已关闭（公网入口已断开）</span>')) +
                      ' <span class="wis-pill wis-mono" style="font-size:10.5px">' + esc(cfTun.version || '已安装') + '</span>'
                    : '<span class="wis-pill warn">未安装 cloudflared</span>') +
                '</div>' +
                '<div class="wis-muted" style="font-size:12px">零公网 IP、免端口转发、穿透 NAT4：粘贴 Cloudflare Zero Trust Tunnel Token，自动托管运行（凭据隔离写入 0600 文件，不暴露命令行）</div>' +
              '</div>' +
              '<div style="display:flex;gap:8px;align-items:center;flex-wrap:wrap">' +
                '<button type="button" class="wis-btn sm" id="cft-refresh">🔄 刷新域名</button>' +
                '<button type="button" class="wis-btn sm ' + (cfTun.installed ? '' : 'pri') + '" id="cft-install">' + (cfTun.installed ? '🔄 更新 cloudflared' : '⬇️ 一键安装 cloudflared') + '</button>' +
                (cfTun.installed && cfCfg.enabled ? '<button type="button" class="wis-btn sm" id="cft-restart">↻ 重启隧道</button>' : '') +
              '</div>' +
            '</div>' +
            '<div style="display:flex;gap:8px;flex-wrap:wrap;align-items:center;margin-bottom:10px">' +
              '<label style="display:inline-flex;align-items:center;gap:6px;font-size:12.5px;font-weight:700;cursor:pointer"><input type="checkbox" id="cft-en" ' + (cfCfg.enabled ? 'checked' : '') + '> 启用隧道</label>' +
              '<input id="cft-tok" type="password" class="wis-inp wis-mono" placeholder="' + (cfTun.has_token ? '已保存 Tunnel Token（留空保持不变）' : '粘贴 Cloudflare Tunnel Token (eyJ...)') + '" style="flex:1;min-width:240px">' +
              '<select id="cft-proto" class="wis-sel" style="width:135px">' +
                '<option value="http2" ' + (cfCfg.protocol === 'http2' ? 'selected' : '') + '>HTTP/2 (推荐)</option>' +
                '<option value="auto" ' + (cfCfg.protocol === 'auto' ? 'selected' : '') + '>Auto 自动</option>' +
                '<option value="quic" ' + (cfCfg.protocol === 'quic' ? 'selected' : '') + '>QUIC</option>' +
              '</select>' +
              '<select id="cft-ip" class="wis-sel" style="width:110px">' +
                '<option value="auto" ' + (cfCfg.edge_ip === 'auto' ? 'selected' : '') + '>双栈自动</option>' +
                '<option value="4" ' + (cfCfg.edge_ip === '4' ? 'selected' : '') + '>仅 IPv4</option>' +
                '<option value="6" ' + (cfCfg.edge_ip === '6' ? 'selected' : '') + '>仅 IPv6</option>' +
              '</select>' +
              '<button type="button" class="wis-btn sm pri" id="cft-save">保存并应用</button>' +
            '</div>' +
            '<div style="display:flex;gap:8px;flex-wrap:wrap;align-items:center;margin-bottom:10px">' +
              '<span class="wis-muted" style="font-size:12px;white-space:nowrap">🔑 CF API Token</span>' +
              '<input id="cft-apitok" type="password" class="wis-inp wis-mono" placeholder="' + (cfTun.has_api_token ? '已保存 Cloudflare API Token（留空保持不变）' : '可选：填入含 Tunnel:Edit + DNS:Edit 权限的 CF API Token，即可直接在下方增删公网域名') + '" style="flex:1;min-width:260px">' +
              (cfTun.has_api_token ? '<span class="wis-pill ok" style="font-size:10.5px">已启用面板直管域名</span>' : '<span class="wis-pill" style="font-size:10.5px">未配置（仅只读展示）</span>') +
            '</div>' +
            (cfTun.has_api_token ? (
              '<div style="display:flex;gap:8px;flex-wrap:wrap;align-items:center;margin-bottom:10px;padding:8px 10px;border-radius:10px;background:rgba(15,23,42,.35);border:1px solid rgba(249,115,22,.22)">' +
                '<input id="cft-r-host" class="wis-inp wis-mono" placeholder="公网域名 (如 nas.example.com)" style="width:220px">' +
                '<input id="cft-r-svc" class="wis-inp wis-mono" placeholder="内网服务 (如 http://192.168.1.10:80)" style="flex:1;min-width:220px">' +
                '<label style="display:inline-flex;align-items:center;gap:4px;font-size:12px;cursor:pointer"><input type="checkbox" id="cft-r-notls"> 忽略后端自签</label>' +
                '<button type="button" class="wis-btn sm pri" id="cft-r-add">+ 添加域名路由</button>' +
              '</div>'
            ) : '') +
            (!cfTun.active && !cfTun.connected && cfTun.installed ? (
              '<div style="font-size:12px;margin-bottom:10px;padding:9px 12px;border-radius:10px;background:rgba(239,68,68,.12);border:1px solid rgba(239,68,68,.35);color:#fca5a5;display:flex;align-items:center;gap:8px">' +
                '<span>⏹ <b>当前隧道已关闭</b>' + (cfRoutes.length ? '：以下云端域名路由仅作配置保留，外网当前已完全无法访问。如需恢复请打开上方「启用隧道」并点击「保存并应用」。' : '：cloudflared 进程已停止，未向外网暴露任何内网服务。') + '</span>' +
              '</div>'
            ) : '') +
            (cfRoutes.length ? (
              '<div style="overflow-x:auto;margin-bottom:10px;' + (!cfTun.connected ? 'opacity:.62' : '') + '"><table class="wis-tbl" style="width:100%">' +
                '<thead><tr><th>已发布公网域名</th><th>映射内网目标服务</th><th>隧道状态</th><th style="text-align:right">快捷操作</th></tr></thead>' +
                '<tbody>' + cfRoutes.map(function (rt, ri) {
                  var fullUrl = 'https://' + rt.hostname;
                  var isPaused = !!rt.disabled;
                  var isOnline = cfTun.connected && !isPaused;
                  var rtBadge = isPaused
                    ? '<span class="wis-pill bad" style="font-size:10.5px;white-space:nowrap">已停用</span>'
                    : (cfTun.connected
                        ? '<span class="wis-pill ok" style="font-size:10.5px;white-space:nowrap">在线转发</span>'
                        : (cfTun.active ? '<span class="wis-pill warn" style="font-size:10.5px;white-space:nowrap">建连中</span>' : '<span class="wis-pill bad" style="font-size:10.5px;white-space:nowrap">已停用</span>'));
                  var svcCell = cfTun.has_api_token
                    ? ('<div style="display:flex;align-items:center;gap:6px;flex-wrap:nowrap">' +
                        '<input class="wis-inp wis-mono" data-cft-rsvc="' + ri + '" value="' + esc(rt.service || '') + '" placeholder="http://192.168.x.x:端口" style="font-size:11.5px;min-width:170px;flex:1;box-sizing:border-box" />' +
                        '<label style="display:inline-flex;align-items:center;gap:4px;font-size:11px;white-space:nowrap;color:var(--w-muted);cursor:pointer" title="后端为自签名 HTTPS 证书时勾选"><input type="checkbox" data-cft-rnotls="' + ri + '" ' + (rt.no_tls_verify ? 'checked' : '') + '> 忽略自签</label>' +
                        '<button type="button" class="wis-btn sm pri" data-cft-rsave="' + ri + '" data-cft-rhost="' + esc(rt.hostname) + '" data-cft-rdis="' + (isPaused ? '1' : '0') + '">保存</button>' +
                      '</div>')
                    : (esc(rt.service || '-') + (rt.no_tls_verify ? ' <span class="wis-pill" style="font-size:10px">忽略自签</span>' : ''));
                  var toggleBtn = cfTun.has_api_token
                    ? (isPaused
                        ? ('<button type="button" class="wis-btn sm pri" data-cft-rtoggle="' + esc(rt.hostname) + '" data-cft-ren="1" style="margin-right:4px">▶ 启用</button>')
                        : ('<button type="button" class="wis-btn sm" data-cft-rtoggle="' + esc(rt.hostname) + '" data-cft-ren="0" style="margin-right:4px;color:#fbbf24">⏸ 停用</button>'))
                    : '';
                  return '<tr style="' + (isPaused ? 'opacity:.72' : '') + '">' +
                    '<td class="wis-mono" style="white-space:nowrap">' + (isOnline
                      ? ('<a href="' + esc(fullUrl) + '" target="_blank" rel="noopener noreferrer" style="color:var(--w-acc);font-weight:700;text-decoration:none">' + esc(fullUrl) + ' ↗</a>')
                      : ('<span style="color:var(--w-mut);text-decoration:line-through">' + esc(fullUrl) + '</span>')) + '</td>' +
                    '<td class="wis-mono" style="font-size:12px">' + svcCell + '</td>' +
                    '<td>' + rtBadge + '</td>' +
                    '<td style="text-align:right;white-space:nowrap">' +
                      toggleBtn +
                      '<button type="button" class="wis-btn sm" data-cft-cp="' + esc(fullUrl) + '">📋 复制地址</button>' +
                      (cfTun.has_api_token ? (' <button type="button" class="wis-btn sm" data-cft-rdel="' + esc(rt.hostname) + '" style="color:#f87171">删除</button>') : '') +
                    '</td>' +
                  '</tr>';
                }).join('') + '</tbody>' +
              '</table></div>'
            ) : (cfTun.connected
                ? '<div class="wis-muted" style="font-size:12px;margin-bottom:10px;padding:8px 10px;border-radius:8px;background:rgba(15,23,42,.35);border:1px solid rgba(148,163,184,.16)">已连上 Cloudflare 边缘，但尚未检测到已发布的公网域名。请在 Cloudflare Zero Trust → Tunnels → <b>已发布的应用程序路由</b> 中添加域名后点击右上角「🔄 刷新域名」。</div>'
                : (cfTun.active
                    ? ('<div style="font-size:12px;margin-bottom:10px;padding:8px 10px;border-radius:8px;background:rgba(245,158,11,.12);border:1px solid rgba(245,158,11,.35);color:#fde68a">⏳ 隧道进程已启动，但尚未连上 Cloudflare 边缘' + (cfTun.last_error ? ('：<code>' + esc(cfTun.last_error) + '</code>') : '') + '。请点击「保存并应用」重新生成直出配置，或展开下方日志排查。</div>')
                    : ''))) +
            (cfTun.logs ? ('<details data-ext-det="cft-logs"' + detOpenAttr('cft-logs') + '><summary class="wis-muted" style="cursor:pointer;font-size:11.5px">查看近期隧道连接日志（已自动脱敏）</summary><pre class="wis-mono" style="margin-top:6px;padding:10px;border-radius:8px;background:#0b1220;color:#cbd5e1;font-size:11px;max-height:180px;overflow:auto;white-space:pre-wrap">' + esc(cfTun.logs) + '</pre></details>') : '') +
          '</div>' +
          extGuideBox('使用说明与 Token / 权限获取指南（Cloudflare Tunnel）', [
            '<b>1. 获取 Tunnel Token（必填 · 用于连线）：</b>登录 <b>Cloudflare Zero Trust</b>（<code>one.dash.cloudflare.com</code>）→ 左侧 <b>Networks（网络）→ Connectors（连接器）/ Tunnels（隧道）→ Create a tunnel → 选择 Cloudflared</b> → 命名创建后，在页面安装命令 <code>cloudflared tunnel run --token eyJ...</code> 中仅复制 <code>eyJ...</code> 整段粘贴到上方输入框，勾选启用并「保存并应用」。',
            '<b>2. 获取 Cloudflare API Token（可选 · 开启面板内直接增删改停公网域名）：</b>登录 <code>dash.cloudflare.com</code> → 右上角头像 → <b>My Profile → API Tokens → Create Token → Create Custom Token（创建自定义令牌）</b>，添加以下最小权限：<br>• <code>Account</code> → <b>Cloudflare Tunnel</b> → <b>Edit</b>（读写隧道路由）<br>• <code>Zone</code> → <b>DNS</b> → <b>Edit</b>（自动创建/清理代理 CNAME）<br>• <code>Zone</code> → <b>Zone</b> → <b>Read</b>（自动匹配根域名 Zone）<br>Account Resources 选当前账号、Zone Resources 选目标域名 → 创建后粘贴到 <b>🔑 CF API Token</b> 并保存，即可在面板内直接添加、行内编辑内网目标地址、单条停用/启用或删除公网域名（如需同时给 STUN 302 跳转复用，再多勾一条 <code>Zone → Single Redirect → Edit</code> 即可）。',
            '<b>3. 网页端配置路由（不填 API Token 时）：</b>在 Zero Trust 隧道详情页进入 <b>已发布的应用程序路由（Published application routes）</b>（旧版称 Public Hostname，注意不是「私有主机名」）→ 添加子域与内网 URL（如 <code>http://192.168.1.10:80</code>），保存后回本页点「🔄 刷新域名」即可显示。',
            '<b>4. 旁路由直连机制：</b>本机自动探测物理网卡 IPv4 并传入 <code>--edge-bind-address</code> 绕过 Mihomo / sing-box 透明代理直连 Cloudflare 边缘，无需改主路由防火墙或开放任何公网端口。'
          ]) +
          '</div>' +

          /* 6. Port Forwards & Main Router Active Port Mappings (Last Tab) */
          '<div data-ext-pane="portfwd" style="' + extPaneSty('portfwd') + '">' +
          '<div class="wis-card">' +
            '<div class="wis-card-hd" style="flex-wrap:wrap;gap:8px">' +
              '<div><div class="wis-card-t">🎯 端口映射管理（自动跟随局域网设备 MAC 换 IP + 实时流量统计）</div><div class="wis-muted" style="font-size:12px">本机统一监听并按 MAC 追踪内网设备换 IP；点击右侧按钮可将外部入口端口一键同步到主路由（RouterOS / OpenWrt / 爱快通用）</div></div>' +
              '<button type="button" class="wis-btn sm pri" id="ext-sync-router-pf">⚡ 一键同步端口到主路由</button>' +
            '</div>' +
            '<div style="display:flex;flex-wrap:wrap;gap:8px;margin-bottom:10px;align-items:center">' +
              '<input id="pf-name" class="wis-inp" placeholder="备注（如 NAS 远程）" style="width:140px;height:32px;box-sizing:border-box">' +
              '<select id="pf-proto" class="wis-sel" style="width:105px;height:32px;box-sizing:border-box"><option value="tcp">TCP</option><option value="udp">UDP</option><option value="both">TCP+UDP</option></select>' +
              '<input id="pf-lport" type="number" class="wis-inp wis-mono" placeholder="外部监听端口" style="width:118px;height:32px;box-sizing:border-box">' +
              '<select id="pf-dev" class="wis-sel" style="width:190px;height:32px;box-sizing:border-box"><option value="">— 选设备自动绑 MAC —</option>' +
                clients.filter(function (c) { return c.ip; }).map(function (c) {
                  return '<option value="' + esc((c.mac || '') + '|' + c.ip + '|' + (c.alias || c.ros_name || '')) + '">' + esc([c.alias || c.ros_name || '设备', c.ip, c.mac].filter(Boolean).join(' · ')) + '</option>';
                }).join('') +
              '</select>' +
              '<input id="pf-mac" class="wis-inp wis-mono" placeholder="目标 MAC (可选)" style="width:155px;height:32px;box-sizing:border-box">' +
              '<input id="pf-tip" class="wis-inp wis-mono" placeholder="目标 IP" style="width:128px;height:32px;box-sizing:border-box">' +
              '<input id="pf-tport" type="number" class="wis-inp wis-mono" placeholder="内部端口" style="width:96px;height:32px;box-sizing:border-box">' +
              '<button type="button" class="wis-btn sm pri" id="pf-add">+ 添加映射</button>' +
            '</div>' +
            '<div style="overflow-x:auto"><table class="wis-tbl" style="width:100%">' +
              '<thead><tr><th>启用</th><th>名称</th><th>协议 / 外部端口</th><th>跟随目标 (MAC → 实时 IP:端口)</th><th>实时连接 / 累计流量</th><th style="text-align:right">操作</th></tr></thead>' +
              '<tbody>' + (pFwds.length ? pFwds.map(function (pf, pi) {
                var stObj = pfStats[pf.id] || { rx_bytes: 0, tx_bytes: 0, active_conns: 0 };
                return '<tr>' +
                  '<td><input type="checkbox" data-pf-en="' + pi + '" ' + (pf.enabled ? 'checked' : '') + '></td>' +
                  '<td><b>' + esc(pf.name || '端口映射') + '</b></td>' +
                  '<td class="wis-mono"><span class="wis-pill acc">' + esc((pf.protocol || 'tcp').toUpperCase()) + '</span> :' + pf.listen_port + '</td>' +
                  '<td class="wis-mono" style="font-size:11.5px">' + (pf.target_mac ? ('<span class="wis-muted">' + esc(pf.target_mac) + ' → </span>') : '') + '<b>' + esc(pf.target_ip || '?') + ':' + pf.target_port + '</b>' + (pf.last_follow ? (' <span class="wis-pill ok" style="font-size:10px">已自动换址 ' + esc(pf.last_follow) + '</span>') : '') + '</td>' +
                  '<td class="wis-mono" style="font-size:11.5px">' + stObj.active_conns + ' 连接 · ↓' + fmtBytes(stObj.rx_bytes) + ' / ↑' + fmtBytes(stObj.tx_bytes) + '</td>' +
                  '<td style="text-align:right"><button type="button" class="wis-btn sm" data-pf-del="' + pi + '" style="color:#f87171">删除</button></td>' +
                '</tr>';
              }).join('') : '<tr><td colspan="6" class="wis-muted" style="text-align:center;padding:14px">暂无本机托管端口映射规则</td></tr>') + '</tbody>' +
            '</table></div>' +
          '</div>' +

          '<div class="wis-card">' +
            '<div class="wis-card-hd" style="flex-wrap:wrap;gap:8px;cursor:pointer" id="ext-rmap-hd">' +
              '<div><div class="wis-card-t">📡 主路由现役端口映射总表 <span class="wis-pill acc" id="ext-rmap-badge">同步中…</span></div><div class="wis-muted" style="font-size:12px">从已对接主路由（RouterOS / OpenWrt / 爱快）自动拉取全部 WAN 端口映射，默认折叠不占屏；新建本机映射时自动防端口冲突</div></div>' +
              '<div style="display:flex;gap:8px;align-items:center">' +
                '<button type="button" class="wis-btn sm" id="ext-rmap-ref">🔄 重新拉取</button>' +
                '<button type="button" class="wis-btn sm pri" id="ext-rmap-toggle">展开查看 ▾</button>' +
              '</div>' +
            '</div>' +
            '<div id="ext-rmap-body" style="display:none;margin-top:8px"><div class="wis-muted" style="font-size:12px">正在从主路由读取现役端口映射…</div></div>' +
          '</div>' +
          extGuideBox('使用说明与主路由协同指南（端口映射）', [
            '<b>1. MAC 跟随换 IP：</b>新建映射时从「选设备自动绑 MAC」下拉框选中内网主机，后台每 30 秒同步主路由 DHCP / ARP 表，目标设备换 IP 后自动热切换转发目标。',
            '<b>2. 一键同步到主路由：</b>点击「⚡ 一键同步端口到主路由」可将回家入站、反代、本机端口映射与 STUN 穿透端口统一同步至 RouterOS（自动补 <code>dstnat</code> + 置于兜底丢弃前的 <code>forward accept</code>）、爱快 iKuai 或生成 OpenWrt UCI 脚本。',
            '<b>3. 端口冲突防护：</b>上方「📡 主路由现役端口映射总表」会自动读取主路由已有映射，新建本机映射时自动检测是否与主路由现有端口冲突。'
          ]) +
          '</div>' +
        '</div>';

      root.querySelectorAll('details[data-ext-det]').forEach(function (det) {
        det.addEventListener('toggle', function () {
          window._extDetailsOpen[det.getAttribute('data-ext-det')] = !!det.open;
        });
      });

      root.querySelectorAll('[data-ext-tab]').forEach(function (btn) {
        btn.onclick = function () {
          var tid = btn.getAttribute('data-ext-tab');
          window._extSubTab = tid;
          root.querySelectorAll('[data-ext-tab]').forEach(function (b) {
            var active = b.getAttribute('data-ext-tab') === tid;
            b.classList.toggle('pri', active);
          });
          root.querySelectorAll('[data-ext-pane]').forEach(function (p) {
            p.style.display = (p.getAttribute('data-ext-pane') === tid) ? 'flex' : 'none';
          });
          if (typeof applyPrivacyMode === 'function' && document.body.classList.contains('ldm-privacy')) {
            try { applyPrivacyMode(true, true); } catch (_) {}
          }
        };
      });

      var routerUsedPorts = {};
      var rmapExpanded = false;
      function setRmapExpanded(exp) {
        rmapExpanded = !!exp;
        var box = document.getElementById('ext-rmap-body');
        var tbtn = document.getElementById('ext-rmap-toggle');
        if (box) box.style.display = rmapExpanded ? '' : 'none';
        if (tbtn) tbtn.textContent = rmapExpanded ? '收起 ▴' : '展开查看 ▾';
      }
      var rmapHd = document.getElementById('ext-rmap-hd');
      if (rmapHd) rmapHd.onclick = function (e) {
        if (e.target && e.target.id === 'ext-rmap-ref') return;
        setRmapExpanded(!rmapExpanded);
      };
      async function loadRouterPortMappingsCard() {
        var box = document.getElementById('ext-rmap-body');
        var badge = document.getElementById('ext-rmap-badge');
        if (!box) return;
        try {
          var pm = await api('/router-adapter/port-mappings');
          if (!pm.configured) {
            if (badge) { badge.className = 'wis-pill warn'; badge.textContent = '未对接主路由'; }
            box.innerHTML = '<div class="wis-muted" style="font-size:12px">尚未在「设置 → 主路由自动对接」填写主路由凭据，配置后将自动拉取主路由现役端口映射总表。</div>';
            return;
          }
          if (!pm.ok) {
            if (badge) { badge.className = 'wis-pill bad'; badge.textContent = '拉取失败'; }
            box.innerHTML = '<div class="wis-muted" style="font-size:12px;color:#f87171">' + esc(pm.error || '无法连接主路由') + '</div>';
            return;
          }
          var items = pm.items || [];
          routerUsedPorts = {};
          items.forEach(function (it) { if (it.enabled && it.listen_port) routerUsedPorts[String(it.listen_port)] = it.comment || it.target_addr; });
          if (badge) { badge.className = 'wis-pill ok'; badge.textContent = String(pm.router_type || '').toUpperCase() + ' · ' + items.length + ' 条'; }
          if (!items.length) {
            box.innerHTML = '<div class="wis-muted" style="font-size:12px;text-align:center;padding:12px">主路由当前暂无 WAN 端口映射规则</div>';
            return;
          }
          box.innerHTML = '<div style="overflow-x:auto"><table class="wis-tbl" style="width:100%">' +
            '<thead><tr><th>协议栈</th><th>协议 / 外部端口</th><th>内网映射目标</th><th>状态</th><th>主路由备注</th></tr></thead>' +
            '<tbody>' + items.map(function (it) {
              var stkCls = it.stack === 'ipv6' ? 'acc' : 'ok';
              var tgt = (it.target_addr || '-') + (it.target_port ? (':' + it.target_port) : '');
              return '<tr>' +
                '<td><span class="wis-pill ' + stkCls + '">' + esc((it.stack || 'ipv4').toUpperCase()) + '</span></td>' +
                '<td class="wis-mono"><span class="wis-pill">' + esc(it.protocol || '-') + '</span> <b>:' + esc(it.listen_port || '-') + '</b></td>' +
                '<td class="wis-mono" style="font-size:11.5px">' + esc(tgt) + '</td>' +
                '<td>' + (it.enabled ? '<span class="wis-pill ok">已启用</span>' : '<span class="wis-pill">已停用</span>') + '</td>' +
                '<td style="font-size:12px">' + esc(it.comment || '-') + '</td>' +
              '</tr>';
            }).join('') + '</tbody></table></div>';
        } catch (e) {
          if (badge) { badge.className = 'wis-pill bad'; badge.textContent = '异常'; }
          box.innerHTML = '<div class="wis-muted" style="font-size:12px;color:#f87171">' + esc(e.message) + '</div>';
        }
      }
      var rmapRefBtn = document.getElementById('ext-rmap-ref');
      if (rmapRefBtn) rmapRefBtn.onclick = loadRouterPortMappingsCard;
      loadRouterPortMappingsCard();

      // Bind handlers
      document.getElementById('ddns-add').onclick = function () {
        var dom = document.getElementById('ddns-dom').value.trim();
        var tok = document.getElementById('ddns-tok').value.trim();
        if (!dom || !tok) { toast('请填写域名与 Token/Webhook', true); return; }
        ddns.push({ id: 'ddns-' + Date.now(), name: dom, enabled: true, provider: document.getElementById('ddns-prov').value, ip_stack: document.getElementById('ddns-stk').value, domain: dom, token: tok });
        saveExtState('已添加 DDNS 任务');
      };
      root.querySelectorAll('[data-ddns-del]').forEach(function (b) {
        b.onclick = function () { ddns.splice(Number(b.getAttribute('data-ddns-del')), 1); saveExtState('已删除 DDNS 任务'); };
      });
      root.querySelectorAll('[data-ddns-en]').forEach(function (b) {
        b.onchange = function () { ddns[Number(b.getAttribute('data-ddns-en'))].enabled = b.checked; saveExtState(); };
      });
      document.getElementById('ext-ddns-run').onclick = async function () {
        var btn = document.getElementById('ext-ddns-run');
        btn.disabled = true; btn.textContent = '同步中…';
        try { await api('/external/ddns/run', { method: 'POST' }); toast('DDNS 同步执行完毕'); loadExternalAccessPage(); } catch (e) { toast(e.message, true); } finally { btn.disabled = false; btn.textContent = '↻ 立即探测并同步全部'; }
      };

      document.getElementById('cert-self-btn').onclick = async function () {
        var d = prompt('输入要生成 ECC 自签证书的域名（多个用逗号分隔，支持 *.lan / *.example.com）：', '*.lan,mam.lan');
        if (!d) return;
        try {
          await api('/external/certs/selfsign', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ domains: d.split(','), days: 3650 }) });
          toast('已生成 10 年期 ECDSA P-256 自签证书');
          loadExternalAccessPage();
        } catch (e) { toast(e.message, true); }
      };
      document.getElementById('cert-imp-btn').onclick = function () {
        var wrap = document.createElement('div');
        wrap.style.cssText = 'position:fixed;inset:0;z-index:99998;background:rgba(8,12,24,.75);backdrop-filter:blur(8px);display:flex;align-items:center;justify-content:center;padding:16px';
        wrap.innerHTML = '<div style="width:100%;max-width:520px;background:#111827;border:1px solid rgba(148,163,184,.28);border-radius:16px;padding:20px;color:#e5e7eb;display:flex;flex-direction:column;gap:10px">' +
          '<div style="font-size:15px;font-weight:700">📥 导入自有 PEM 证书与私钥</div>' +
          '<input id="ci-name" class="wis-inp" placeholder="证书备注名（可选，留空自动取域名）" style="width:100%;box-sizing:border-box">' +
          '<textarea id="ci-crt" class="wis-inp wis-mono" rows="5" placeholder="粘贴完整证书链 (-----BEGIN CERTIFICATE----- ...)" style="width:100%;box-sizing:border-box;font-size:11px"></textarea>' +
          '<textarea id="ci-key" class="wis-inp wis-mono" rows="5" placeholder="粘贴私钥 (-----BEGIN PRIVATE KEY----- ...)" style="width:100%;box-sizing:border-box;font-size:11px"></textarea>' +
          '<div style="display:flex;justify-content:flex-end;gap:8px"><button type="button" class="wis-btn sm" id="ci-cancel">取消</button><button type="button" class="wis-btn sm pri" id="ci-ok">验证并导入</button></div></div>';
        document.body.appendChild(wrap);
        document.getElementById('ci-cancel').onclick = function () { wrap.remove(); };
        document.getElementById('ci-ok').onclick = async function () {
          try {
            await api('/external/certs/import', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ name: document.getElementById('ci-name').value, cert_pem: document.getElementById('ci-crt').value, key_pem: document.getElementById('ci-key').value }) });
            wrap.remove(); toast('证书导入并热加载成功'); loadExternalAccessPage();
          } catch (e) { toast(e.message, true); }
        };
      };
      document.getElementById('cert-acme-btn').onclick = async function () {
        var dom = prompt('输入要申请 Let\'s Encrypt 证书的域名（支持泛域名如 *.example.com）：');
        if (!dom) return;
        var tok = prompt('输入该域名所在的 Cloudflare DNS API Token（需具备 Zone:DNS:Edit 权限）：');
        if (!tok) return;
        toast('正在调用 ACME DNS-01 签发证书，约需 20~50 秒，请稍候…');
        try {
          var r0 = await api('/external/certs/acme', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ domain: dom, cf_token: tok }) });
          if (!r0.ok) throw new Error(r0.error || '签发失败');
          toast('Let\'s Encrypt 证书签发成功！'); loadExternalAccessPage();
        } catch (e) { toast(e.message, true); }
      };
      root.querySelectorAll('[data-cert-del]').forEach(function (b) {
        b.onclick = async function () {
          await api('/external/certs/' + encodeURIComponent(b.getAttribute('data-cert-del')), { method: 'DELETE' });
          toast('证书已删除'); loadExternalAccessPage();
        };
      });

      async function syncExtPortsToRouter(btn) {
        if (btn) { btn.disabled = true; btn.textContent = '同步中…'; }
        try {
          var res = await api('/router-adapter/sync-inbounds', { method: 'POST' });
          if (!res.ok) throw new Error(res.error || '同步失败');
          if (res.manual && res.script) {
            openModal('主路由端口映射同步脚本',
              '<div class="wis-muted" style="font-size:12px;margin-bottom:8px">' + esc(res.message || '请复制下方命令到主路由终端执行') + '</div>' +
              '<pre class="wis-mono" style="margin:0;padding:12px;border-radius:10px;background:var(--w-fill);font-size:11.5px;max-height:360px;overflow:auto;white-space:pre-wrap">' + esc(res.script) + '</pre>',
              '<button type="button" class="wis-btn pri" id="ext-cp-sync-script">复制脚本</button>'
            );
            var cp = document.getElementById('ext-cp-sync-script');
            if (cp) cp.onclick = function () { copyText(res.script); };
          } else {
            toast(res.message || '入口端口已同步到主路由');
          }
        } catch (e) { toast('同步失败：' + e.message, true); }
        finally { if (btn) { btn.disabled = false; btn.textContent = '⚡ 一键同步端口到主路由'; } }
      }
      var bSyncRP = document.getElementById('ext-sync-router-rp');
      if (bSyncRP) bSyncRP.onclick = function () { syncExtPortsToRouter(bSyncRP); };
      var bSyncPF = document.getElementById('ext-sync-router-pf');
      if (bSyncPF) bSyncPF.onclick = function () { syncExtPortsToRouter(bSyncPF); };

      document.getElementById('ext-rp-save').onclick = function () { saveExtState('反向代理监听配置已更新'); };
      document.getElementById('rp-add').onclick = function () {
        var dom = document.getElementById('rp-dom').value.trim();
        var tgt = document.getElementById('rp-tgt').value.trim();
        if (!dom || !tgt) { toast('请填写前端域名与内网目标 URL', true); return; }
        var acl = document.getElementById('rp-acl').value.split(/[\s,]+/).map(function (s) { return s.trim(); }).filter(Boolean);
        rRules.push({ id: 'rp-' + Date.now(), name: dom, enabled: true, domain: dom, path_prefix: document.getElementById('rp-path').value.trim() || '/', target_url: tgt, skip_backend_tls: document.getElementById('rp-skip').checked, allowed_cidrs: acl });
        saveExtState('已添加反向代理规则');
      };
      root.querySelectorAll('[data-rp-del]').forEach(function (b) {
        b.onclick = function () { rRules.splice(Number(b.getAttribute('data-rp-del')), 1); saveExtState('已删除反代规则'); };
      });
      root.querySelectorAll('[data-rp-en]').forEach(function (b) {
        b.onchange = function () { rRules[Number(b.getAttribute('data-rp-en'))].enabled = b.checked; saveExtState(); };
      });

      var pfDevSel = document.getElementById('pf-dev');
      if (pfDevSel) {
        pfDevSel.onchange = function () {
          if (!pfDevSel.value) return;
          var pts = pfDevSel.value.split('|');
          document.getElementById('pf-mac').value = pts[0] || '';
          document.getElementById('pf-tip').value = pts[1] || '';
          if (!document.getElementById('pf-name').value && pts[2]) document.getElementById('pf-name').value = pts[2];
        };
      }
      document.getElementById('pf-add').onclick = function () {
        var lp = Number(document.getElementById('pf-lport').value);
        var tp = Number(document.getElementById('pf-tport').value);
        var tip = document.getElementById('pf-tip').value.trim();
        var tmac = document.getElementById('pf-mac').value.trim();
        if (!lp || !tp || (!tip && !tmac)) { toast('请完整填写外部端口、目标设备 IP/MAC 与内部端口', true); return; }
        if (routerUsedPorts[String(lp)] && !confirm('⚠️ 主路由已存在外部端口 :' + lp + ' 的映射（' + routerUsedPorts[String(lp)] + '），是否仍要在本机添加监听？')) return;
        pFwds.push({ id: 'pf-' + Date.now(), name: document.getElementById('pf-name').value.trim() || ('端口 ' + lp), enabled: true, protocol: document.getElementById('pf-proto').value, listen_port: lp, target_mac: tmac, target_ip: tip, target_port: tp });
        saveExtState('端口映射已生效');
      };
      root.querySelectorAll('[data-pf-del]').forEach(function (b) {
        b.onclick = function () { pFwds.splice(Number(b.getAttribute('data-pf-del')), 1); saveExtState('端口映射已删除'); };
      });
      root.querySelectorAll('[data-pf-en]').forEach(function (b) {
        b.onchange = function () { pFwds[Number(b.getAttribute('data-pf-en'))].enabled = b.checked; saveExtState(); };
      });

      // --- STUN Tunnel Handlers ---
      var natBtn = document.getElementById('stun-nat-btn');
      var natOut = document.getElementById('stun-nat-out');
      if (natBtn && natOut) {
        natBtn.onclick = async function () {
          natBtn.disabled = true;
          natBtn.textContent = '⏳ 探测中…';
          natOut.innerHTML = '<div class="wis-muted" style="font-size:12px">正在通过物理出口网卡向多台公网 STUN 服务器探测 NAT 映射特性…</div>';
          try {
            var r = await api('/external/stun/nat-test');
            if (!r.ok) throw new Error(r.error || '探测失败');
            var cls = r.punchable ? 'ok' : 'warn';
            natOut.innerHTML =
              '<div style="padding:10px 12px;border-radius:10px;border:1px solid rgba(56,189,248,.28);background:rgba(15,23,42,.42);font-size:12px">' +
                '<div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap;margin-bottom:4px">' +
                  '<span class="wis-pill ' + cls + '">' + esc(r.nat_type) + '</span>' +
                  '<span class="wis-mono wis-muted">出口网卡: ' + esc(r.phys_iface || '-') + '</span>' +
                  '<span class="wis-mono wis-muted">映射1: ' + esc(r.mapping_1 || '-') + ' | 映射2: ' + esc(r.mapping_2 || '-') + '</span>' +
                '</div>' +
                '<div style="color:#cbd5e1">' + esc(r.recommendation || '') + '</div>' +
              '</div>';
          } catch (e) {
            natOut.innerHTML = '<div style="font-size:12px;color:#fca5a5">❌ NAT 探测失败：' + esc(e.message) + '</div>';
          } finally {
            natBtn.disabled = false;
            natBtn.textContent = '🔍 检测当前 NAT 类型';
          }
        };
      }
      var stunRef = document.getElementById('stun-ref-btn');
      if (stunRef) stunRef.onclick = function () {
        stunRef.disabled = true;
        stunRef.textContent = '⏳ 刷新中…';
        loadExternalAccessPage(true);
      };
      var stunSyncBtn = document.getElementById('stun-sync-router');
      async function runSTUNRouterSync(isAuto) {
        if (stunSyncBtn) {
          stunSyncBtn.disabled = true;
          stunSyncBtn.textContent = isAuto ? '⏳ 自动放行中…' : '⏳ 正在同步到主路由…';
        }
        try {
          var sr = await api('/router-adapter/sync-inbounds', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}' });
          if (sr.manual && sr.script) {
            try { await navigator.clipboard.writeText(sr.script); } catch (_) {}
            toast((sr.message || '已生成主路由联动脚本') + '（已复制脚本到剪贴板）');
          } else {
            toast((isAuto ? '已自动联动主路由放行：' : '') + (sr.message || '已同步外网与 STUN 端口到主路由'));
            loadExternalAccessPage();
          }
        } catch (e) {
          toast((isAuto ? '自动放行失败：' : '主路由联动失败：') + e.message, true);
        } finally {
          if (stunSyncBtn) {
            stunSyncBtn.disabled = false;
            stunSyncBtn.textContent = '🔗 联动主路由放行';
          }
        }
      }
      if (stunSyncBtn) {
        stunSyncBtn.onclick = function () { runSTUNRouterSync(false); };
      }
      var stunAutoSyncChk = document.getElementById('stun-auto-sync');
      if (stunAutoSyncChk) {
        stunAutoSyncChk.onchange = async function () {
          var on = !!stunAutoSyncChk.checked;
          st.stun_auto_sync_router = on;
          await saveExtState(on ? '已开启 STUN 自动联动主路由放行' : '已关闭 STUN 自动联动主路由放行');
          if (on && stunList.some(function (r) { return r && r.enabled && !r.router_synced; })) {
            runSTUNRouterSync(true);
          }
        };
      }
      var stunCfTokSave = document.getElementById('stun-cf-tok-save');
      if (stunCfTokSave) {
        stunCfTokSave.onclick = function () {
          var v = (document.getElementById('stun-cf-tok') && document.getElementById('stun-cf-tok').value || '').trim();
          if (!v) { toast('请先输入 Cloudflare API Token', true); return; }
          st.stun_cf_token = v;
          saveExtState('CF 302 跳转 Token 已保存');
        };
      }
      var stunCfTokClear = document.getElementById('stun-cf-tok-clear');
      if (stunCfTokClear) {
        stunCfTokClear.onclick = function () {
          st.stun_cf_token = '__CLEAR__';
          saveExtState('已清空独立 CF 302 Token（将自动复用 DDNS / CF Tunnel Token）');
        };
      }
      var stunEditingIdx = -1;
      var stunAdd = document.getElementById('stun-add');
      var stunCancelEdit = document.getElementById('stun-cancel-edit');
      // --- STUN 联动通知（notify_mode: ''|webhook|qbittorrent|transmission|deluge|utorrent|aria2）---
      var stunNotifyMode = '';
      var stunNotifyPassSaved = false;
      var stunNotifyBTModes = ['qbittorrent', 'transmission', 'deluge', 'utorrent', 'aria2'];
      var stunNotifyHints = {
        '': '公网端口变化时不做联动通知。',
        webhook: '公网端口变化时向该 URL 推送通知（支持 #{ip} #{port} #{addr} 模板变量）。',
        qbittorrent: '公网端口变化时自动同步到 qBittorrent 的监听端口（需开启 WebUI）。',
        transmission: '公网端口变化时自动同步到 Transmission 的监听端口（需开启远程访问 / RPC）。',
        deluge: '公网端口变化时自动同步到 Deluge 的监听端口（需开启 WebUI）。',
        utorrent: '公网端口变化时自动同步到 μTorrent 的监听端口（需开启 WebUI）。',
        aria2: '公网端口变化时通过 RPC 自动同步 aria2 的监听端口；密码栏填 RPC secret，用户名可留空。'
      };
      var stunNotifyURLPlaceholders = {
        qbittorrent: 'http://192.168.1.20:8080',
        transmission: 'http://192.168.1.20:9091',
        deluge: 'http://192.168.1.20:8112',
        utorrent: 'http://192.168.1.20:8080',
        aria2: 'http://192.168.1.20:6800/jsonrpc'
      };
      function setSTUNNotifyMode(mode) {
        mode = String(mode || '').toLowerCase();
        if (mode !== 'webhook' && stunNotifyBTModes.indexOf(mode) < 0) mode = '';
        stunNotifyMode = mode;
        root.querySelectorAll('[data-stun-notify-mode]').forEach(function (b) {
          var active = b.getAttribute('data-stun-notify-mode') === mode;
          b.style.background = active ? 'var(--w-accent)' : 'transparent';
          b.style.color = active ? 'var(--w-on-accent)' : 'var(--w-muted)';
          b.style.fontWeight = active ? '600' : '400';
          b.setAttribute('aria-selected', active ? 'true' : 'false');
        });
        var whPane = document.getElementById('stun-notify-webhook');
        if (whPane) whPane.style.display = (mode === 'webhook') ? '' : 'none';
        var btPane = document.getElementById('stun-notify-bt');
        if (btPane) btPane.style.display = (stunNotifyBTModes.indexOf(mode) >= 0) ? 'flex' : 'none';
        var hint = document.getElementById('stun-notify-hint');
        if (hint) hint.textContent = stunNotifyHints[mode] || '';
        var isAria2 = mode === 'aria2';
        var urlLabel = document.getElementById('stun-notify-url-label');
        if (urlLabel) urlLabel.textContent = isAria2 ? 'RPC 地址' : 'WebUI 地址';
        var passLabel = document.getElementById('stun-notify-pass-label');
        if (passLabel) passLabel.textContent = isAria2 ? 'RPC secret' : '密码';
        var urlEl = document.getElementById('stun-notify-url');
        if (urlEl && stunNotifyURLPlaceholders[mode]) urlEl.placeholder = stunNotifyURLPlaceholders[mode];
        var userEl = document.getElementById('stun-notify-user');
        if (userEl) userEl.placeholder = isAria2 ? '可留空（aria2 无用户名）' : '可选（免认证留空）';
        var passEl = document.getElementById('stun-notify-pass');
        if (passEl) {
          passEl.placeholder = stunNotifyPassSaved
            ? (isAria2 ? '已保存 RPC secret（留空保持不变）' : '已保存密码（留空保持不变）')
            : (isAria2 ? 'RPC secret（可选，未设 secret 留空）' : '可选（免认证留空）');
        }
      }
      function collectSTUNNotify() {
        var wh = (document.getElementById('stun-webhook') && document.getElementById('stun-webhook').value || '').trim();
        if (stunNotifyMode === 'webhook') {
          // Webhook URL 走既有 webhook_url；notify_url 只装 BT 客户端 WebUI 地址
          return { notify_mode: 'webhook', notify_url: '', notify_username: '', notify_password: '__CLEAR__', webhook_url: wh };
        }
        if (stunNotifyBTModes.indexOf(stunNotifyMode) >= 0) {
          return {
            notify_mode: stunNotifyMode,
            notify_url: (document.getElementById('stun-notify-url') && document.getElementById('stun-notify-url').value || '').trim(),
            notify_username: (document.getElementById('stun-notify-user') && document.getElementById('stun-notify-user').value || '').trim(),
            // 编辑时密码不回显：留空传 '' 表示保持已保存密码，填了才更新
            notify_password: (document.getElementById('stun-notify-pass') && document.getElementById('stun-notify-pass').value) || '',
            webhook_url: ''
          };
        }
        return { notify_mode: '', notify_url: '', notify_username: '', notify_password: '__CLEAR__', webhook_url: '' };
      }
      root.querySelectorAll('[data-stun-notify-mode]').forEach(function (b) {
        b.onclick = function () { setSTUNNotifyMode(b.getAttribute('data-stun-notify-mode')); };
      });
      setSTUNNotifyMode('');
      var stunNotifyTest = document.getElementById('stun-notify-test');
      if (stunNotifyTest) {
        stunNotifyTest.onclick = async function () {
          var nf = collectSTUNNotify();
          if (stunNotifyBTModes.indexOf(nf.notify_mode) < 0) return;
          if (!nf.notify_url) { toast('请先填写联动通知的 ' + (nf.notify_mode === 'aria2' ? 'RPC 地址' : 'WebUI 地址'), true); return; }
          var editing = (stunEditingIdx >= 0 && stunList[stunEditingIdx]) ? stunList[stunEditingIdx] : null;
          var lp0 = Number(document.getElementById('stun-lport').value) || 0;
          var rule = Object.assign({}, editing || {}, {
            name: document.getElementById('stun-name').value.trim() || (editing && editing.name) || ('STUN-' + lp0),
            protocol: document.getElementById('stun-proto').value,
            listen_port: lp0,
            target_addr: document.getElementById('stun-target').value.trim(),
            public_host: document.getElementById('stun-host').value.trim(),
            sync_dns_a: !!(document.getElementById('stun-sync-a') && document.getElementById('stun-sync-a').checked),
            redirect_host: (document.getElementById('stun-redir-host') && document.getElementById('stun-redir-host').value || '').trim(),
            redirect_scheme: (document.getElementById('stun-redir-scheme') && document.getElementById('stun-redir-scheme').value) || 'http',
            stun_server: (document.getElementById('stun-server') && document.getElementById('stun-server').value || '').trim()
          }, nf);
          if (!editing) delete rule.id;
          stunNotifyTest.disabled = true;
          stunNotifyTest.textContent = '⏳ 测试中…';
          try {
            var rr = await api('/external/stun/test-notify', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ rule: rule }) });
            if (rr && rr.ok === false) throw new Error(rr.error || rr.message || '连接失败');
            var detail = rr && (rr.message || rr.status || rr.detail);
            toast('联动通知测试成功' + (detail ? '：' + detail : ''));
          } catch (e) {
            toast('联动通知测试失败：' + e.message, true);
          } finally {
            stunNotifyTest.disabled = false;
            stunNotifyTest.textContent = '测试连接';
          }
        };
      }
      function resetSTUNForm() {
        stunEditingIdx = -1;
        var el;
        if ((el = document.getElementById('stun-name'))) el.value = '';
        if ((el = document.getElementById('stun-proto'))) el.value = 'tcp';
        if ((el = document.getElementById('stun-lport'))) el.value = '15556';
        if ((el = document.getElementById('stun-target'))) el.value = '';
        if ((el = document.getElementById('stun-host'))) el.value = '';
        if ((el = document.getElementById('stun-sync-a'))) el.checked = false;
        if ((el = document.getElementById('stun-redir-host'))) el.value = '';
        if ((el = document.getElementById('stun-redir-scheme'))) el.value = 'http';
        if ((el = document.getElementById('stun-server'))) el.value = '';
        if ((el = document.getElementById('stun-webhook'))) el.value = '';
        if ((el = document.getElementById('stun-notify-url'))) el.value = '';
        if ((el = document.getElementById('stun-notify-user'))) el.value = '';
        if ((el = document.getElementById('stun-notify-pass'))) el.value = '';
        stunNotifyPassSaved = false;
        setSTUNNotifyMode('');
        if (stunAdd) stunAdd.textContent = '+ 添加穿透';
        if (stunCancelEdit) stunCancelEdit.style.display = 'none';
        root.querySelectorAll('tr[data-stun-row]').forEach(function (tr) { tr.style.background = ''; });
      }
      if (stunCancelEdit) stunCancelEdit.onclick = resetSTUNForm;
      root.querySelectorAll('tr[data-stun-row]').forEach(function (tr) {
        tr.onclick = function (ev) {
          if (ev.target && ev.target.closest('input,button,select,label,a,[data-stun-cp]')) return;
          var idx = Number(tr.getAttribute('data-stun-row'));
          var r0 = stunList[idx];
          if (!r0) return;
          stunEditingIdx = idx;
          root.querySelectorAll('tr[data-stun-row]').forEach(function (row) {
            row.style.background = (row === tr) ? 'rgba(56,189,248,.14)' : '';
          });
          var el;
          if ((el = document.getElementById('stun-name'))) el.value = r0.name || '';
          if ((el = document.getElementById('stun-proto'))) el.value = (r0.protocol || 'tcp').toLowerCase();
          if ((el = document.getElementById('stun-lport'))) el.value = String(r0.listen_port || '');
          if ((el = document.getElementById('stun-target'))) el.value = r0.target_addr || '';
          if ((el = document.getElementById('stun-host'))) el.value = r0.public_host || '';
          if ((el = document.getElementById('stun-sync-a'))) el.checked = !!r0.sync_dns_a;
          if ((el = document.getElementById('stun-redir-host'))) el.value = r0.redirect_host || '';
          if ((el = document.getElementById('stun-redir-scheme'))) el.value = (r0.redirect_scheme || 'http').toLowerCase();
          if ((el = document.getElementById('stun-server'))) el.value = r0.stun_server || '';
          var notifyMode1 = String(r0.notify_mode || '').toLowerCase();
          if (!notifyMode1 && r0.webhook_url) notifyMode1 = 'webhook';
          if ((el = document.getElementById('stun-webhook'))) el.value = r0.webhook_url || (notifyMode1 === 'webhook' ? (r0.notify_url || '') : '');
          if ((el = document.getElementById('stun-notify-url'))) el.value = (notifyMode1 && notifyMode1 !== 'webhook') ? (r0.notify_url || '') : '';
          if ((el = document.getElementById('stun-notify-user'))) el.value = r0.notify_username || '';
          // 密码不回显明文（后端回 ********）：输入框留空，保存传空表示保持不变
          if ((el = document.getElementById('stun-notify-pass'))) el.value = '';
          stunNotifyPassSaved = !!r0.notify_password;
          setSTUNNotifyMode(notifyMode1);
          if (stunAdd) stunAdd.textContent = '💾 保存修改';
          if (stunCancelEdit) stunCancelEdit.style.display = '';
        };
      });
      if (stunAdd) {
        stunAdd.onclick = async function () {
          var lp = Number(document.getElementById('stun-lport').value);
          var tgt = document.getElementById('stun-target').value.trim();
          var host = document.getElementById('stun-host').value.trim();
          var syncA = !!(document.getElementById('stun-sync-a') && document.getElementById('stun-sync-a').checked);
          var redirHost = (document.getElementById('stun-redir-host') && document.getElementById('stun-redir-host').value || '').trim();
          var redirScheme = (document.getElementById('stun-redir-scheme') && document.getElementById('stun-redir-scheme').value) || 'http';
          var stunSrv = (document.getElementById('stun-server') && document.getElementById('stun-server').value || '').trim();
          var nf = collectSTUNNotify();
          var proto = document.getElementById('stun-proto').value;
          var name = document.getElementById('stun-name').value.trim() || ('STUN-' + lp);
          if (!lp || !tgt) { toast('请填写本机源端口与内网目标地址 (IP:端口)', true); return; }
          if (nf.notify_mode === 'webhook' && !nf.webhook_url) { toast('已选 Webhook 联动，请填写 Webhook URL', true); return; }
          if (stunNotifyBTModes.indexOf(nf.notify_mode) >= 0) {
            if (!nf.notify_url) { toast('请填写联动通知的 ' + (nf.notify_mode === 'aria2' ? 'RPC 地址' : 'WebUI 地址'), true); return; }
            if (!/^https?:\/\//i.test(nf.notify_url)) { toast('联动通知地址须以 http:// 或 https:// 开头（如 http://192.168.1.20:8080）', true); return; }
          }
          var autoSync = !!(stunAutoSyncChk && stunAutoSyncChk.checked);
          if (stunEditingIdx >= 0 && stunList[stunEditingIdx]) {
            var old = stunList[stunEditingIdx];
            var portOrProtoChanged = (Number(old.listen_port) !== lp || String(old.protocol || 'tcp').toLowerCase() !== proto);
            stunList[stunEditingIdx] = Object.assign({}, old, {
              name: name,
              protocol: proto,
              listen_port: lp,
              target_addr: tgt,
              public_host: host,
              sync_dns_a: syncA,
              redirect_host: redirHost,
              redirect_scheme: redirScheme,
              stun_server: stunSrv,
              webhook_url: nf.webhook_url,
              notify_mode: nf.notify_mode,
              notify_url: nf.notify_url,
              notify_username: nf.notify_username,
              notify_password: nf.notify_password,
              router_synced: portOrProtoChanged ? false : !!old.router_synced
            });
            var needSync = autoSync && (portOrProtoChanged || (stunList[stunEditingIdx].enabled && !stunList[stunEditingIdx].router_synced));
            stunEditingIdx = -1;
            await saveExtState('STUN 穿透规则已更新');
            if (needSync) runSTUNRouterSync(true);
            return;
          }
          stunList.push({
            id: 'stun-' + Date.now(),
            name: name,
            enabled: true,
            protocol: proto,
            listen_port: lp,
            target_addr: tgt,
            public_host: host,
            sync_dns_a: syncA,
            redirect_host: redirHost,
            redirect_scheme: redirScheme,
            stun_server: stunSrv,
            keepalive_sec: 25,
            webhook_url: nf.webhook_url,
            notify_mode: nf.notify_mode,
            notify_url: nf.notify_url,
            notify_username: nf.notify_username,
            notify_password: nf.notify_password
          });
          await saveExtState('STUN 穿透规则已启动');
          if (autoSync) runSTUNRouterSync(true);
        };
      }
      root.querySelectorAll('[data-stun-cp]').forEach(function (el) {
        el.onclick = function () { copyText(el.getAttribute('data-stun-cp')); };
      });
      root.querySelectorAll('[data-stun-en]').forEach(function (b) {
        b.onchange = async function () {
          var idx = Number(b.getAttribute('data-stun-en'));
          stunList[idx].enabled = b.checked;
          if (!b.checked) stunList[idx].router_synced = false;
          var autoSync = !!(stunAutoSyncChk && stunAutoSyncChk.checked);
          await saveExtState();
          if (autoSync) runSTUNRouterSync(true);
        };
      });
      root.querySelectorAll('[data-stun-host]').forEach(function (inp) {
        inp.onkeydown = function (ev) { if (ev.key === 'Enter') { ev.preventDefault(); inp.blur(); } };
        inp.onchange = function () {
          var idx = Number(inp.getAttribute('data-stun-host'));
          if (!stunList[idx]) return;
          stunList[idx].public_host = inp.value.trim();
          saveExtState('STUN 对外域名已保存');
        };
      });
      root.querySelectorAll('[data-stun-srv]').forEach(function (inp) {
        inp.onkeydown = function (ev) { if (ev.key === 'Enter') { ev.preventDefault(); inp.blur(); } };
        inp.onchange = function () {
          var idx = Number(inp.getAttribute('data-stun-srv'));
          if (!stunList[idx]) return;
          stunList[idx].stun_server = inp.value.trim();
          saveExtState(stunList[idx].stun_server ? ('已切换自定义 STUN：' + stunList[idx].stun_server) : '已恢复使用默认公共 STUN');
        };
      });
      root.querySelectorAll('[data-stun-synca]').forEach(function (cb) {
        cb.onchange = function () {
          var idx = Number(cb.getAttribute('data-stun-synca'));
          if (!stunList[idx]) return;
          stunList[idx].sync_dns_a = cb.checked;
          saveExtState(cb.checked ? '已开启 STUN 自动同步 Cloudflare A 记录' : '已关闭 STUN 自动同步 A 记录');
        };
      });
      root.querySelectorAll('[data-stun-del]').forEach(function (b) {
        b.onclick = async function () {
          stunList.splice(Number(b.getAttribute('data-stun-del')), 1);
          var autoSync = !!(stunAutoSyncChk && stunAutoSyncChk.checked);
          await saveExtState('STUN 穿透规则已删除');
          if (autoSync) runSTUNRouterSync(true);
        };
      });
      root.querySelectorAll('[data-stun-wh]').forEach(function (b) {
        b.onclick = async function () {
          var rule = stunList[Number(b.getAttribute('data-stun-wh'))];
          try {
            var rr = await api('/external/stun/test-webhook', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ rule: rule }) });
            toast('Webhook 测试成功：' + (rr.status || 'OK'));
          } catch (e) { toast('Webhook 测试失败：' + e.message, true); }
        };
      });

      // --- Cloudflare Tunnel Handlers ---
      var cftRef = document.getElementById('cft-refresh');
      if (cftRef) cftRef.onclick = function () { loadExternalAccessPage(); };
      root.querySelectorAll('[data-cft-cp]').forEach(function (el) {
        el.onclick = function () { copyText(el.getAttribute('data-cft-cp')); };
      });
      var cftInst = document.getElementById('cft-install');
      if (cftInst) {
        cftInst.onclick = async function () {
          cftInst.disabled = true;
          cftInst.textContent = '⏳ 正在下载安装 cloudflared…';
          try {
            var rr = await api('/external/cftunnel/install', { method: 'POST' });
            toast('cloudflared 安装成功：' + (rr.version || 'OK'));
            loadExternalAccessPage();
          } catch (e) {
            toast('安装失败：' + e.message, true);
            cftInst.disabled = false;
            cftInst.textContent = '⬇️ 一键安装 cloudflared';
          }
        };
      }
      var cftSave = document.getElementById('cft-save');
      if (cftSave) {
        cftSave.onclick = async function () {
          cftSave.disabled = true;
          try {
            await api('/external/cftunnel/config', {
              method: 'PUT',
              headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify({
                enabled: document.getElementById('cft-en').checked,
                token: document.getElementById('cft-tok').value.trim(),
                api_token: (document.getElementById('cft-apitok') ? document.getElementById('cft-apitok').value.trim() : ''),
                protocol: document.getElementById('cft-proto').value,
                edge_ip: document.getElementById('cft-ip').value
              })
            });
            toast('Cloudflare Tunnel 配置已生效');
            loadExternalAccessPage();
          } catch (e) {
            toast('保存失败：' + e.message, true);
            cftSave.disabled = false;
          }
        };
      }
      var cftAddBtn = document.getElementById('cft-r-add');
      if (cftAddBtn) {
        cftAddBtn.onclick = async function () {
          var host = (document.getElementById('cft-r-host').value || '').trim();
          var svc = (document.getElementById('cft-r-svc').value || '').trim();
          var noTls = !!(document.getElementById('cft-r-notls') && document.getElementById('cft-r-notls').checked);
          if (!host || !svc) { toast('请填写公网域名与内网目标服务', true); return; }
          cftAddBtn.disabled = true;
          cftAddBtn.textContent = '⏳ 同步中…';
          try {
            var rr = await api('/external/cftunnel/routes', {
              method: 'POST',
              headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify({ hostname: host, service: svc, no_tls_verify: noTls })
            });
            toast('已添加 ' + (rr.hostname || host) + '（' + (rr.message || '已同步') + '）');
            loadExternalAccessPage();
          } catch (e) {
            toast('添加路由失败：' + e.message, true);
            cftAddBtn.disabled = false;
            cftAddBtn.textContent = '+ 添加域名路由';
          }
        };
      }
      root.querySelectorAll('[data-cft-rsave]').forEach(function (btn) {
        var doSave = async function () {
          var ri = btn.getAttribute('data-cft-rsave');
          var host = btn.getAttribute('data-cft-rhost');
          var svcInp = root.querySelector('[data-cft-rsvc="' + ri + '"]');
          var noTlsChk = root.querySelector('[data-cft-rnotls="' + ri + '"]');
          var svc = (svcInp && svcInp.value || '').trim();
          var noTls = !!(noTlsChk && noTlsChk.checked);
          var isDis = btn.getAttribute('data-cft-rdis') === '1';
          if (!svc) { toast('请填写内网目标服务地址（如 http://192.168.1.10:80）', true); return; }
          btn.disabled = true;
          btn.textContent = '⏳';
          try {
            var rr = await api('/external/cftunnel/routes', {
              method: 'POST',
              headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify({ hostname: host, service: svc, no_tls_verify: noTls, disabled: isDis })
            });
            toast('已更新 ' + host + ' → ' + svc + (rr.message ? ('（' + rr.message + '）') : ''));
            loadExternalAccessPage();
          } catch (e) {
            toast('更新路由失败：' + e.message, true);
            btn.disabled = false;
            btn.textContent = '保存';
          }
        };
        btn.onclick = doSave;
        var ri = btn.getAttribute('data-cft-rsave');
        var svcInp = root.querySelector('[data-cft-rsvc="' + ri + '"]');
        if (svcInp) svcInp.onkeydown = function (ev) { if (ev.key === 'Enter') doSave(); };
      });
      root.querySelectorAll('[data-cft-rtoggle]').forEach(function (btn) {
        btn.onclick = async function () {
          var host = btn.getAttribute('data-cft-rtoggle');
          var wantEn = btn.getAttribute('data-cft-ren') === '1';
          btn.disabled = true;
          btn.textContent = wantEn ? '⏳ 启用中…' : '⏳ 停用中…';
          try {
            var rr = await api('/external/cftunnel/routes/toggle', {
              method: 'POST',
              headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify({ hostname: host, enabled: wantEn })
            });
            toast(rr.message || (wantEn ? ('已启用：' + host) : ('已停用：' + host)));
            loadExternalAccessPage();
          } catch (e) {
            toast((wantEn ? '启用失败：' : '停用失败：') + e.message, true);
            btn.disabled = false;
            btn.textContent = wantEn ? '▶ 启用' : '⏸ 停用';
          }
        };
      });
      root.querySelectorAll('[data-cft-rdel]').forEach(function (btn) {
        btn.onclick = async function () {
          var host = btn.getAttribute('data-cft-rdel');
          if (!confirm('确认从 Cloudflare Tunnel 删除域名 ' + host + ' 并清理对应 CNAME 记录？')) return;
          btn.disabled = true;
          try {
            await api('/external/cftunnel/routes', {
              method: 'DELETE',
              headers: { 'Content-Type': 'application/json' },
              body: JSON.stringify({ hostname: host })
            });
            toast('已删除隧道域名：' + host);
            loadExternalAccessPage();
          } catch (e) {
            toast('删除失败：' + e.message, true);
            btn.disabled = false;
          }
        };
      });
      var cftRest = document.getElementById('cft-restart');
      if (cftRest) {
        cftRest.onclick = async function () {
          cftRest.disabled = true;
          try {
            await api('/external/cftunnel/restart', { method: 'POST' });
            toast('Cloudflare Tunnel 已重启');
            loadExternalAccessPage();
          } catch (e) {
            toast('重启失败：' + e.message, true);
            cftRest.disabled = false;
          }
        };
      }
    } catch (e) {
      if (!isViewLoadCurrent(loadToken)) return;
      root.innerHTML = '<div class="wis-card"><div class="wis-pill bad">' + esc(e.message) + '</div></div>';
    }
  }

  async function loadLongTermAnalyticsPage(viewMode) {
    var mode = viewMode || '90';
    var root = document.getElementById('wis-custom-view');
    if (!root) return;
    var loadToken = beginViewLoad();
    root.innerHTML = '<div class="wis-card"><div class="wis-muted">正在读取长期流量与 DNS 统计序列…</div></div>';
    try {
      var qDays = mode === '7h' ? '30' : mode;
      var r = await api('/analytics/longterm?days=' + qDays);
      if (!isViewLoadCurrent(loadToken)) return;
      var cfg = r.config || { budget_kb: 4096, hourly_keep_days: 30, daily_keep_days: 365 };
      var series = mode === '7h'
        ? ((r.hourly_7d || []).map(function (h) {
            var dt = new Date(h.hour_unix * 1000);
            var lbl = (dt.getMonth() + 1) + '/' + dt.getDate() + ' ' + String(dt.getHours()).padStart(2, '0') + ':00';
            return { label: lbl, up: h.up_bytes || 0, down: h.down_bytes || 0, dns: h.dns_queries || 0, conns: h.peak_conns || 0 };
          }))
        : ((r.daily || []).map(function (d) {
            return { label: d.date, up: d.up_bytes || 0, down: d.down_bytes || 0, dns: d.dns_queries || 0, conns: d.peak_conns || 0 };
          }));

      var maxTraffic = 1;
      var maxDNS = 1;
      series.forEach(function (s) {
        if (s.up + s.down > maxTraffic) maxTraffic = s.up + s.down;
        if (s.dns > maxDNS) maxDNS = s.dns;
      });

      var barsHtml = series.length ? series.map(function (s) {
        var downH = Math.max(2, Math.round((s.down / maxTraffic) * 120));
        var upH = Math.max(1, Math.round((s.up / maxTraffic) * 120));
        var tip = s.label + ' | 下行: ' + fmtBytes(s.down) + ' · 上行: ' + fmtBytes(s.up) + ' · DNS查询: ' + s.dns + ' · 峰值连接: ' + s.conns;
        return '<div title="' + esc(tip) + '" style="flex:1;min-width:6px;max-width:28px;display:flex;flex-direction:column;align-items:center;justify-content:flex-end;height:145px;gap:2px;cursor:pointer">' +
          '<div style="width:100%;border-radius:3px 3px 0 0;background:#a78bfa;height:' + upH + 'px"></div>' +
          '<div style="width:100%;border-radius:0 0 3px 3px;background:linear-gradient(180deg,#38bdf8,#0284c7);height:' + downH + 'px"></div>' +
        '</div>';
      }).join('') : '<div class="wis-muted" style="padding:32px;text-align:center;width:100%">刚刚开启统计采样，数据每 60 秒自动聚合落盘一次</div>';

      root.innerHTML =
        '<div style="display:flex;flex-direction:column;gap:14px">' +
          '<div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(200px,1fr));gap:12px">' +
            '<div class="wis-card"><div class="wis-muted" style="font-size:11.5px">累计下行总流量</div><div class="wis-mono" style="font-size:22px;font-weight:800;color:#38bdf8;margin-top:4px">' + fmtBytes(r.total_down_bytes || 0) + '</div><div class="wis-muted" style="font-size:11px;margin-top:2px">统计时区: ' + esc(r.timezone || 'Local') + '</div></div>' +
            '<div class="wis-card"><div class="wis-muted" style="font-size:11.5px">累计上行总流量</div><div class="wis-mono" style="font-size:22px;font-weight:800;color:#a78bfa;margin-top:4px">' + fmtBytes(r.total_up_bytes || 0) + '</div><div class="wis-muted" style="font-size:11px;margin-top:2px">覆盖 ' + (r.daily || []).length + ' 个统计日</div></div>' +
            '<div class="wis-card"><div class="wis-muted" style="font-size:11.5px">累计 DNS 解析总量</div><div class="wis-mono" style="font-size:22px;font-weight:800;color:#34d399;margin-top:4px">' + Number(r.total_dns || 0).toLocaleString() + '</div><div class="wis-muted" style="font-size:11px;margin-top:2px">MosDNS 实时计数聚合</div></div>' +
            '<div class="wis-card"><div class="wis-muted" style="font-size:11.5px">分析存储水位（85%自动清理→75%）</div><div class="wis-mono" style="font-size:22px;font-weight:800;margin-top:4px">' + fmtBytes(r.storage_bytes || 0) + ' <span style="font-size:12px;color:var(--w-muted)">/ ' + cfg.budget_kb + ' KB (' + (r.usage_pct || 0) + '%)</span></div><div class="wis-muted" style="font-size:11px;margin-top:2px">自动分级清理触发 ' + (r.auto_clean_count || 0) + ' 次</div></div>' +
          '</div>' +
          '<div class="wis-card">' +
            '<div class="wis-card-hd" style="flex-wrap:wrap;gap:8px">' +
              '<div><div class="wis-card-t">📊 长期流量与 DNS 趋势序列（蓝色下行 · 紫色上行，悬停查看单点详情）</div></div>' +
              '<div style="display:flex;gap:6px">' +
                [['7h', '近 7 天按小时'], ['30', '近 30 天按日'], ['90', '近 90 天按日'], ['365', '近 1 年按日']].map(function (t) {
                  return '<button type="button" class="wis-btn sm ' + (mode === t[0] ? 'pri' : '') + '" data-an-mode="' + t[0] + '">' + t[1] + '</button>';
                }).join('') +
              '</div>' +
            '</div>' +
            '<div style="display:flex;align-items:flex-end;gap:3px;padding:14px 10px 6px;border-radius:12px;background:rgba(15,23,42,.42);border:1px solid rgba(148,163,184,.14);overflow-x:auto">' + barsHtml + '</div>' +
            (series.length ? '<div style="display:flex;justify-content:space-between;font-size:11px;color:var(--w-muted);margin-top:6px" class="wis-mono"><span>起点: ' + esc(series[0].label) + '</span><span>终点: ' + esc(series[series.length - 1].label) + '</span></div>' : '') +
          '</div>' +
          '<div class="wis-card">' +
            '<div class="wis-card-hd" style="flex-wrap:wrap;gap:8px">' +
              '<div><div class="wis-card-t">🧹 分析存储预算与分级清理策略</div><div class="wis-muted" style="font-size:12px">当存储占用达到预算的 85% 时，自动优先裁剪最旧的小时明细直至回落至 75%，永久保护按日汇总趋势不丢失</div></div>' +
              '<button type="button" class="wis-btn sm pri" id="an-save-cfg">💾 保存存储预算</button>' +
            '</div>' +
            '<div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(200px,1fr));gap:12px;margin-bottom:12px">' +
              '<div><div class="wis-muted" style="font-size:11.5px;margin-bottom:4px">存储容量预算上限 (KB)</div><input id="an-budget" type="number" class="wis-inp wis-mono" value="' + cfg.budget_kb + '" style="width:100%;box-sizing:border-box"></div>' +
              '<div><div class="wis-muted" style="font-size:11.5px;margin-bottom:4px">小时级明细保留天数</div><input id="an-hdays" type="number" class="wis-inp wis-mono" value="' + cfg.hourly_keep_days + '" style="width:100%;box-sizing:border-box"></div>' +
              '<div><div class="wis-muted" style="font-size:11.5px;margin-bottom:4px">按日长期趋势保留天数</div><input id="an-ddays" type="number" class="wis-inp wis-mono" value="' + cfg.daily_keep_days + '" style="width:100%;box-sizing:border-box"></div>' +
            '</div>' +
            '<div style="display:flex;flex-wrap:wrap;gap:8px">' +
              '<button type="button" class="wis-btn sm" data-an-clean="hourly">清理小时级明细（保留按日总量）</button>' +
              '<button type="button" class="wis-btn sm" data-an-clean="older_30d">清理 30 天以前历史</button>' +
              '<button type="button" class="wis-btn sm" data-an-clean="all" style="color:#f87171">清空全部长期趋势数据</button>' +
            '</div>' +
          '</div>' +
        '</div>';

      root.querySelectorAll('[data-an-mode]').forEach(function (b) {
        b.onclick = function () { loadLongTermAnalyticsPage(b.getAttribute('data-an-mode')); };
      });
      document.getElementById('an-save-cfg').onclick = async function () {
        try {
          await api('/analytics/config', {
            method: 'PUT',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({
              budget_kb: Number(document.getElementById('an-budget').value) || 4096,
              hourly_keep_days: Number(document.getElementById('an-hdays').value) || 30,
              daily_keep_days: Number(document.getElementById('an-ddays').value) || 365
            })
          });
          toast('分析存储预算已保存');
          loadLongTermAnalyticsPage(mode);
        } catch (e) { toast(e.message, true); }
      };
      root.querySelectorAll('[data-an-clean]').forEach(function (b) {
        b.onclick = async function () {
          var sc = b.getAttribute('data-an-clean');
          if (sc === 'all' && !confirm('确定清空全部长期历史趋势？')) return;
          await api('/analytics/cleanup', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ scope: sc }) });
          toast('已按所选范围完成清理');
          loadLongTermAnalyticsPage(mode);
        };
      });
    } catch (e) {
      if (!isViewLoadCurrent(loadToken)) return;
      root.innerHTML = '<div class="wis-card"><div class="wis-pill bad">' + esc(e.message) + '</div></div>';
    }
  }

  /* ==========================================================================
   * 12.9 First-Run Interactive Onboarding Wizard (Match-style 4-Step Setup)
   * ========================================================================== */
  async function openOnboardingWizard(manual) {
    var st = {};
    try { st = await api('/onboarding/status'); } catch (e) { if (!manual) return; }
    if (!manual && !st.needs_wizard) return;

    var step = 1;
    var ra = { type: st.router_type || 'routeros', base_url: st.router_url || 'http://192.168.0.1', username: 'admin', password: '', gateway_ip: st.gateway_ip || '', split_mode: 'fasttrack_minimal', set_dhcp_dns: true, sync_home_ports: true, skip_tls_verify: true };
    var raRevision = '';
    try {
      var rc = await api('/router-adapter/config');
      if (rc && rc.revision) raRevision = rc.revision;
      if (rc && rc.config) Object.assign(ra, rc.config);
    } catch (e) {}

    async function raSaveFromWizard() {
      var res = await api('/router-adapter/config', {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(Object.assign({}, ra, { base_revision: raRevision }))
      });
      if (res && res.revision) raRevision = res.revision;
      return res;
    }

    function renderStep() {
      var stepsBar = ['1. 主路由与回家端口', '2. 订阅与核心模式', '3. 面板安全锁', '4. 校验完成'].map(function (lbl, idx) {
        var n = idx + 1;
        var cls = n === step ? 'wis-pill acc' : (n < step ? 'wis-pill ok' : 'wis-pill');
        return '<span class="' + cls + '" style="cursor:pointer" data-ob-step="' + n + '">' + (n < step ? '✓ ' : '') + lbl + '</span>';
      }).join('');

      var body = '<div style="display:flex;gap:8px;flex-wrap:wrap;margin-bottom:14px;padding-bottom:10px;border-bottom:1px solid var(--w-line)">' + stepsBar + '</div>';
      var foot = '';

      if (step === 1) {
        var hpList = st.home_ports || [];
        body +=
          '<div class="wis-muted" style="font-size:12.5px;margin-bottom:10px">选择你的主路由系统并测试连通性；m@m 将自动保留主路由 FastTrack 硬件加速，并同步回家入站端口（IPv4 DNAT + IPv6 放行）。</div>' +
          '<div style="display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:10px">' +
            '<div><div class="wis-muted" style="font-size:11.5px;margin-bottom:4px">主路由类型</div><select id="ob-rtype" class="wis-sel" style="width:100%;box-sizing:border-box">' +
              [['routeros', 'MikroTik RouterOS v7'], ['openwrt', 'OpenWrt / ImmortalWrt'], ['ikuai', '爱快 iKuai v3/v4'], ['opnsense', 'OPNsense'], ['vyos', 'VyOS']].map(function (o) {
                return '<option value="' + o[0] + '" ' + (ra.type === o[0] ? 'selected' : '') + '>' + o[1] + '</option>';
              }).join('') +
            '</select></div>' +
            '<div><div class="wis-muted" style="font-size:11.5px;margin-bottom:4px">主路由管理地址</div><input id="ob-rurl" class="wis-inp wis-mono" style="width:100%;box-sizing:border-box" value="' + esc(ra.base_url || 'http://192.168.0.1') + '"></div>' +
            '<div><div class="wis-muted" style="font-size:11.5px;margin-bottom:4px">管理员账号</div><input id="ob-ruser" class="wis-inp wis-mono" style="width:100%;box-sizing:border-box" value="' + esc(ra.username || 'admin') + '"></div>' +
            '<div><div class="wis-muted" style="font-size:11.5px;margin-bottom:4px">管理员密码</div><input id="ob-rpass" type="password" class="wis-inp wis-mono" style="width:100%;box-sizing:border-box" value="' + esc(ra.password || '') + '" placeholder="留空保持原密码"></div>' +
          '</div>' +
          '<div class="wis-tile" style="margin-top:12px;display:flex;justify-content:space-between;align-items:center;gap:8px;flex-wrap:wrap">' +
            '<div style="font-size:12px"><div>本机网关：<b>' + esc(ra.gateway_ip || '-') + '</b>' + (st.gateway_ipv6 ? (' · IPv6 <span class="wis-mono">' + esc(st.gateway_ipv6) + '</span>') : '') + '</div>' +
            '<div class="wis-muted" style="margin-top:3px">待同步回家端口：' + (hpList.length ? hpList.map(function (p) { return esc(p.name) + ':' + p.port; }).join(' · ') : '暂无（可在入站页随时创建）') + '</div></div>' +
            '<div style="display:flex;gap:6px"><button type="button" class="wis-btn sm" id="ob-test-r">测试连通</button><button type="button" class="wis-btn sm pri" id="ob-sync-hp" ' + (hpList.length ? '' : 'disabled') + '>同步回家端口</button></div>' +
          '</div>' +
          '<div id="ob-r-msg" class="wis-muted" style="font-size:12px;margin-top:8px"></div>';
        foot = '<button type="button" class="wis-btn ghost" id="ob-skip">稍后配置</button><button type="button" class="wis-btn pri" id="ob-next">保存并下一步 →</button>';
      } else if (step === 2) {
        var curCore = (st.active_core === 'sing-box') ? 'sing-box' : 'mihomo';
        var curDnsMode = st.dns_mode || 'fakeip';
        body +=
          '<div class="wis-muted" style="font-size:12.5px;margin-bottom:10px">自由选择代理核心与 MosDNS 分流模式，并可在此直接导入节点订阅链接。</div>' +
          '<div style="display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:10px;margin-bottom:12px">' +
            '<div class="wis-tile">' +
              '<div class="wis-muted" style="font-size:11.5px;margin-bottom:6px">代理核心引擎</div>' +
              '<select id="ob-core" class="wis-sel" style="width:100%;box-sizing:border-box">' +
                '<option value="mihomo" ' + (curCore === 'mihomo' ? 'selected' : '') + '>Mihomo (Meta · 推荐)</option>' +
                '<option value="sing-box" ' + (curCore === 'sing-box' ? 'selected' : '') + '>sing-box (轻量高性能)</option>' +
              '</select>' +
            '</div>' +
            '<div class="wis-tile">' +
              '<div class="wis-muted" style="font-size:11.5px;margin-bottom:6px">MosDNS 分流模式 · <span class="wis-pill ' + (st.provider_count > 0 ? 'ok' : 'warn') + '" style="font-size:10px">订阅 ' + (st.provider_count || 0) + ' 个</span></div>' +
              '<select id="ob-dnsmode" class="wis-sel" style="width:100%;box-sizing:border-box">' +
                '<option value="fakeip" ' + (curDnsMode === 'fakeip' ? 'selected' : '') + '>Fake-IP (极速分流 · 推荐)</option>' +
                '<option value="realip-geoip" ' + (curDnsMode === 'realip-geoip' ? 'selected' : '') + '>Real-IP 智能分流 + 国内自学习</option>' +
                '<option value="realip" ' + (curDnsMode === 'realip' ? 'selected' : '') + '>Real-IP 零泄漏 (纯真实 IP)</option>' +
              '</select>' +
            '</div>' +
          '</div>' +
          '<div style="display:flex;justify-content:space-between;align-items:center;gap:8px;margin-bottom:12px">' +
            '<span id="ob-core-msg" class="wis-muted" style="font-size:12px">切换核心或模式后可点右侧立即生效，或点「下一步」自动应用</span>' +
            '<button type="button" class="wis-btn sm" id="ob-apply-core">⚡ 立即应用核心与模式</button>' +
          '</div>' +
          '<div class="wis-tile">' +
            '<div style="font-size:12.5px;font-weight:700;margin-bottom:8px">快速新增节点订阅（可选）</div>' +
            '<div style="display:flex;gap:8px;flex-wrap:wrap">' +
              '<input id="ob-sub-name" class="wis-inp" style="max-width:160px" placeholder="订阅名称（如 主力机场）">' +
              '<input id="ob-sub-url" class="wis-inp wis-mono" style="flex:1;min-width:220px" placeholder="粘贴 Clash / Mihomo 订阅 URL (https://...)">' +
              '<button type="button" class="wis-btn sm pri" id="ob-sub-add">立即导入</button>' +
            '</div>' +
          '</div>';
        foot = '<button type="button" class="wis-btn" id="ob-prev">← 上一步</button><button type="button" class="wis-btn pri" id="ob-next">保存并下一步 →</button>';
      } else if (step === 3) {
        body +=
          '<div class="wis-muted" style="font-size:12.5px;margin-bottom:10px">为防止局域网未授权设备或恶意网页篡改网关配置，建议开启面板登录密码保护（已内置 CSRF 跨站拦截与写操作审计）。</div>' +
          '<div class="wis-tile">' +
            '<div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:10px"><b>面板管理登录保护</b>' +
              (st.auth_enabled ? '<span class="wis-pill ok">已开启保护</span>' : '<span class="wis-pill warn">尚未设置密码</span>') +
            '</div>' +
            (st.auth_enabled
              ? '<div class="wis-muted" style="font-size:12px">当前面板已开启密码登录保护，如需修改密码可前往「设置 → 面板与外观」。</div>'
              : '<div style="display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:10px">' +
                  '<input id="ob-au" class="wis-inp" value="admin" placeholder="管理员用户名">' +
                  '<input id="ob-ap" type="password" class="wis-inp" placeholder="设置登录密码（至少 8 位，留空则跳过）">' +
                '</div><div style="margin-top:10px"><button type="button" class="wis-btn sm pri" id="ob-auth-save">🔒 立即启用登录保护</button></div>') +
          '</div>';
        foot = '<button type="button" class="wis-btn" id="ob-prev">← 上一步</button><button type="button" class="wis-btn pri" id="ob-next">下一步 →</button>';
      } else {
        body +=
          '<div style="text-align:center;padding:12px 6px">' +
            '<div style="font-size:32px;margin-bottom:8px">🎉</div>' +
            '<div style="font-size:16px;font-weight:800;margin-bottom:6px">m@m Gateway 接入就绪</div>' +
            '<div class="wis-muted" style="font-size:12.5px;margin-bottom:14px">所有基础项已核验完毕，现在可以前往分流雷达验货或直接享受零泄漏透明代理与回家通道。</div>' +
            '<div style="display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:10px;text-align:left">' +
              '<div class="wis-tile"><div class="wis-muted" style="font-size:11.5px">主路由对接</div><div style="font-weight:700;margin-top:4px">' + esc(ra.type) + ' · ' + esc(ra.base_url) + '</div></div>' +
              '<div class="wis-tile"><div class="wis-muted" style="font-size:11.5px">代理与 DNS 核心</div><div style="font-weight:700;margin-top:4px">' + esc(st.active_core || 'mihomo') + ' + MosDNS (' + esc(st.dns_mode || 'realip') + ')</div></div>' +
              '<div class="wis-tile"><div class="wis-muted" style="font-size:11.5px">回家入站端口</div><div style="font-weight:700;margin-top:4px">' + ((st.home_ports || []).length) + ' 个通道已识别</div></div>' +
              '<div class="wis-tile"><div class="wis-muted" style="font-size:11.5px">面板安全锁</div><div style="font-weight:700;margin-top:4px">' + (st.auth_enabled ? '<span class="wis-pill ok">已开启</span>' : '<span class="wis-pill warn">未开启</span>') + '</div></div>' +
            '</div>' +
          '</div>';
        foot = '<button type="button" class="wis-btn" id="ob-prev">← 上一步</button><button type="button" class="wis-btn pri" id="ob-done">完成并开始使用</button>';
      }

      openModal('🚀 m@m Gateway 快速接入引导 (' + step + '/4)', body, foot);
      document.querySelectorAll('[data-ob-step]').forEach(function (el) {
        el.onclick = function () { step = Number(el.dataset.obStep) || 1; renderStep(); };
      });
      var bSkip = document.getElementById('ob-skip');
      if (bSkip) bSkip.onclick = async function () {
        await api('/onboarding/complete', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ skipped: true }) }).catch(function () {});
        closeModal();
      };
      var bPrev = document.getElementById('ob-prev');
      if (bPrev) bPrev.onclick = function () { step = Math.max(1, step - 1); renderStep(); };
      async function applyStep2CoreAndMode() {
        var coreEl = document.getElementById('ob-core');
        var dmEl = document.getElementById('ob-dnsmode');
        if (!coreEl || !dmEl) return;
        var wantCore = coreEl.value;
        var wantMode = dmEl.value;
        var msgEl = document.getElementById('ob-core-msg');
        if (wantCore && wantCore !== (st.active_core || 'mihomo')) {
          if (msgEl) msgEl.textContent = '⏳ 正在切换代理核心至 ' + wantCore + '…';
          var sr = await api('/backend/switch', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ target: wantCore }) });
          if (!sr.ok) throw new Error(sr.error || '切换核心失败');
          st.active_core = wantCore;
        }
        if (wantMode && wantMode !== (st.dns_mode || 'fakeip')) {
          if (msgEl) msgEl.textContent = '⏳ 正在切换 MosDNS 模式至 ' + wantMode + '…';
          var ds = await api('/dns/status');
          var dcfg = (ds && ds.config) ? ds.config : {};
          dcfg.mode = wantMode;
          var dr = await api('/dns/config', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(dcfg) });
          if (!dr.ok) throw new Error(dr.error || '切换 DNS 模式失败');
          st.dns_mode = wantMode;
        }
        if (msgEl) msgEl.innerHTML = '<span style="color:#34d399">✅ 已应用：' + esc(st.active_core || wantCore) + ' + MosDNS (' + esc(st.dns_mode || wantMode) + ')</span>';
      }
      var bApplyCore = document.getElementById('ob-apply-core');
      if (bApplyCore) bApplyCore.onclick = async function () {
        bApplyCore.disabled = true; bApplyCore.textContent = '应用中…';
        try {
          await applyStep2CoreAndMode();
          toast('核心与 DNS 模式已生效');
        } catch (e) {
          var m = document.getElementById('ob-core-msg');
          if (m) m.innerHTML = '<span style="color:#f87171">❌ ' + esc(e.message) + '</span>';
          toast('应用失败：' + e.message, true);
        } finally { bApplyCore.disabled = false; bApplyCore.textContent = '⚡ 立即应用核心与模式'; }
      };
      var bNext = document.getElementById('ob-next');
      if (bNext) bNext.onclick = async function () {
        if (step === 1) {
          ra.type = document.getElementById('ob-rtype').value;
          ra.base_url = document.getElementById('ob-rurl').value.trim();
          ra.username = document.getElementById('ob-ruser').value.trim();
          ra.password = document.getElementById('ob-rpass').value;
          await raSaveFromWizard().catch(function () {});
        } else if (step === 2) {
          bNext.disabled = true; bNext.textContent = '应用中…';
          try { await applyStep2CoreAndMode(); } catch (e) {
            toast('核心或模式应用失败：' + e.message, true);
            bNext.disabled = false; bNext.textContent = '保存并下一步 →';
            return;
          }
        }
        step = Math.min(4, step + 1);
        renderStep();
      };
      var bTest = document.getElementById('ob-test-r');
      if (bTest) bTest.onclick = async function () {
        ra.type = document.getElementById('ob-rtype').value;
        ra.base_url = document.getElementById('ob-rurl').value.trim();
        ra.username = document.getElementById('ob-ruser').value.trim();
        ra.password = document.getElementById('ob-rpass').value;
        bTest.disabled = true; bTest.textContent = '测试中…';
        try {
          var r = await api('/router-adapter/test', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(ra) });
          var msg = document.getElementById('ob-r-msg');
          if (!r.ok) throw new Error(r.error || '连通失败');
          if (msg) msg.innerHTML = '<span style="color:#34d399">✅ ' + esc(r.summary) + '</span>';
        } catch (e) {
          var msg2 = document.getElementById('ob-r-msg');
          if (msg2) msg2.innerHTML = '<span style="color:#f87171">❌ ' + esc(e.message) + '</span>';
        } finally { bTest.disabled = false; bTest.textContent = '测试连通'; }
      };
      var bSyncHp = document.getElementById('ob-sync-hp');
      if (bSyncHp) bSyncHp.onclick = async function () {
        bSyncHp.disabled = true; bSyncHp.textContent = '同步中…';
        try {
          ra.type = document.getElementById('ob-rtype').value;
          ra.base_url = document.getElementById('ob-rurl').value.trim();
          ra.username = document.getElementById('ob-ruser').value.trim();
          ra.password = document.getElementById('ob-rpass').value;
          await raSaveFromWizard();
          var r = await api('/router-adapter/sync-inbounds', { method: 'POST' });
          if (!r.ok) throw new Error(r.error || '同步失败');
          toast(r.message || '回家端口已同步');
        } catch (e) { toast(e.message, true); } finally { bSyncHp.disabled = false; bSyncHp.textContent = '同步回家端口'; }
      };
      var bSubAdd = document.getElementById('ob-sub-add');
      if (bSubAdd) bSubAdd.onclick = async function () {
        var nm = (document.getElementById('ob-sub-name').value || '').trim() || '主力订阅';
        var u = (document.getElementById('ob-sub-url').value || '').trim();
        if (!u) return toast('请先粘贴订阅链接', true);
        bSubAdd.disabled = true; bSubAdd.textContent = '导入中…';
        try {
          await api('/providers/add', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ name: nm, url: u, mount: true }) });
          st.provider_count = (st.provider_count || 0) + 1;
          toast('订阅导入成功');
          renderStep();
        } catch (e) { toast('导入失败：' + e.message, true); bSubAdd.disabled = false; bSubAdd.textContent = '立即导入'; }
      };
      var bAuthSave = document.getElementById('ob-auth-save');
      if (bAuthSave) bAuthSave.onclick = async function () {
        var u = (document.getElementById('ob-au').value || '').trim() || 'admin';
        var p = (document.getElementById('ob-ap').value || '').trim();
        if (p.length < 8) return toast('密码长度至少 8 位', true);
        try {
          var r = await api('/auth/setup', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ username: u, password: p }) });
          if (!r.ok) throw new Error(r.error || '设置失败');
          st.auth_enabled = true;
          toast('面板登录保护已开启');
          renderStep();
        } catch (e) { toast(e.message, true); }
      };
      var bDone = document.getElementById('ob-done');
      if (bDone) bDone.onclick = async function () {
        await api('/onboarding/complete', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ skipped: false }) }).catch(function () {});
        toast('接入引导已完成！');
        closeModal();
      };
    }
    renderStep();
  }


  /* ==========================================================================
   * 13. Bootstrapping (Wait until MosDNS DOM is ready)
   * ========================================================================== */
  function tryMount() {
    if (document.getElementById('page-content') && document.getElementById('side-nav')) {
      mountShell();
      initPanelAuthGuard();
      setTimeout(function () { openOnboardingWizard(false); }, 900);
      return true;
    }
    return false;
  }
  if (!tryMount()) {
    var bootTimer = setInterval(function () { if (tryMount()) clearInterval(bootTimer); }, 120);
  }
})();
