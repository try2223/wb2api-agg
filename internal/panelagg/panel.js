// panel.js 注入到 misakano 主面板的小扩展：增加「平台账号」页签。
//
// 为什么要注入而不是改上游 index.html：index.html 是上游的高频改动文件，
// 直接改会让每次同步都解冲突。这里由网关在 GET /panel/ 的响应里插一行
// <script src="/panel/agg/panel.js" defer>，上游文件一个字节不动。
(function () {
  'use strict';
  var LS_KEY = 'wb2api.key'; // 与主面板同一个 api_key
  var VIEW = 'platforms';

  function key() {
    try { return localStorage.getItem(LS_KEY) || ''; } catch (e) { return ''; }
  }

  function api(path, opts) {
    var h = {};
    var k = key();
    if (k) h['Authorization'] = 'Bearer ' + k;
    var init = { headers: h };
    if (opts) {
      if (opts.method) init.method = opts.method;
      if (opts.body) { init.body = opts.body; h['Content-Type'] = 'application/json'; }
    }
    return fetch(path, init).then(function (r) {
      return r.json().then(function (j) {
        if (!r.ok) throw new Error((j.error && j.error.message) || ('HTTP ' + r.status));
        return j;
      });
    });
  }

  function el(tag, cls, text) {
    var e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text != null) e.textContent = text;
    return e;
  }

  function buildSection() {
    var sec = el('section', 'view');
    sec.id = 'view-' + VIEW;
    sec.hidden = true;

    var head = el('div', 'view-head');
    head.appendChild(el('h2', null, '平台账号'));
    sec.appendChild(head);

    sec.appendChild(el('p', 'hint',
      '这里的账号与 WorkBuddy 共用一套调度：谁先到期先用谁。新增平台在下面「添加账号」里登录，不需要另开页面。'));

    // 顶部统计
    var stats = el('div', 'stats');
    stats.id = 'aggStats';
    sec.appendChild(stats);

    // 账号表
    var box = el('div');
    box.id = 'aggPlatformBox';
    sec.appendChild(box);

    // 添加账号（码道）：折叠区，避免把页面撑长
    var det = document.createElement('details');
    det.style.marginTop = '18px';
    var sum = document.createElement('summary');
    sum.textContent = '添加 / 重新登录码道账号';
    sum.style.cursor = 'pointer';
    sum.style.fontWeight = '600';
    det.appendChild(sum);

    var lg = el('div');
    lg.id = 'aggLoginBox';
    lg.style.marginTop = '10px';
    lg.appendChild(el('p', 'hint',
      '① 点「生成授权链接」→ ② 浏览器打开、用华为云账号授权 → ③ 把跳转后打不开的那条地址整条粘回来 → ④ 完成登录。'));

    var btnRow = el('div');
    btnRow.style.cssText = 'display:flex;gap:8px;flex-wrap:wrap;margin:8px 0';
    var bGen = el('button', 'btn', '① 生成授权链接');
    bGen.id = 'aggGenLink';
    var bCopy = el('button', 'btn ghost', '复制链接');
    bCopy.id = 'aggCopyLink';
    bCopy.style.display = 'none';
    btnRow.appendChild(bGen);
    btnRow.appendChild(bCopy);
    lg.appendChild(btnRow);

    var urlBox = el('textarea');
    urlBox.id = 'aggLoginURL';
    urlBox.readOnly = true;
    urlBox.rows = 3;
    urlBox.style.cssText = 'width:100%;font-size:11.5px;display:none;margin-bottom:8px';
    lg.appendChild(urlBox);

    var cb = el('input');
    cb.id = 'aggCallback';
    cb.placeholder = '③ 粘贴回调地址（形如 http://127.0.0.1:18234/oauth/callback?code=...）';
    cb.style.cssText = 'width:100%;margin-bottom:8px';
    lg.appendChild(cb);

    var bDone = el('button', 'btn', '④ 完成登录');
    bDone.id = 'aggLoginDone';
    lg.appendChild(bDone);

    var msg = el('div', 'hint');
    msg.id = 'aggLoginMsg';
    msg.style.marginTop = '8px';
    lg.appendChild(msg);

    det.appendChild(lg);
    sec.appendChild(det);

    // 码道模型（折叠）
    var det2 = document.createElement('details');
    det2.style.marginTop = '14px';
    var sum2 = document.createElement('summary');
    sum2.textContent = '码道可用模型';
    sum2.style.cursor = 'pointer';
    sum2.style.fontWeight = '600';
    det2.appendChild(sum2);
    var mbox = el('div');
    mbox.id = 'aggModelsBox';
    mbox.className = 'hint';
    mbox.textContent = '展开后加载…';
    mbox.style.marginTop = '8px';
    det2.appendChild(mbox);
    det2.addEventListener('toggle', function () {
      if (det2.open) loadModels();
    });
    sec.appendChild(det2);

    // 账号操作
    var h3a = el('h2', null, '账号操作');
    h3a.style.marginTop = '18px';
    sec.appendChild(h3a);
    var opsBox = el('div');
    opsBox.id = 'aggAcctOps';
    opsBox.className = 'hint';
    sec.appendChild(opsBox);

    // 签到状态
    var h3s = el('h2', null, '签到状态');
    h3s.style.marginTop = '18px';
    sec.appendChild(h3s);
    var sbox = el('div');
    sbox.id = 'aggSigninBox';
    sbox.className = 'hint';
    sec.appendChild(sbox);

    // 积分
    var h3c = el('h2', null, '积分构成 / 余额趋势');
    h3c.style.marginTop = '18px';
    sec.appendChild(h3c);
    var cbox = el('div');
    cbox.id = 'aggCreditBox';
    cbox.className = 'hint';
    sec.appendChild(cbox);

    // 最近请求
    var h3 = el('h2', null, '最近请求');
    h3.style.marginTop = '18px';
    sec.appendChild(h3);
    var reqBox = el('div');
    reqBox.id = 'aggReqBox';
    reqBox.className = 'hint';
    sec.appendChild(reqBox);

    return sec;
  }

  // ---- 顶部统计 ----
  function renderStats(data) {
    var box = document.getElementById('aggStats');
    if (!box) return;
    box.innerHTML = '';
    var ca = (data.codearts || [])[0] || {};
    var cards = [
      ['账号数', (data.codearts || []).length],
      ['可用', (data.codearts || []).filter(function (a) { return a.state === 'ok'; }).length],
      ['剩余积分', Math.round(ca.credits || 0)],
      ['总额度', Math.round(ca.credits_total || 0)]
    ];
    cards.forEach(function (c) {
      var d = el('div', 'stat');
      d.appendChild(el('div', 'v', String(c[1])));
      d.appendChild(el('div', 'k', c[0]));
      box.appendChild(d);
    });
  }

  // ---- 添加账号（登录流程） ----
  var pendingTicket = '';

  function loginFlow() {
    var gen = document.getElementById('aggGenLink');
    var copy = document.getElementById('aggCopyLink');
    var urlBox = document.getElementById('aggLoginURL');
    var done = document.getElementById('aggLoginDone');
    var msg = document.getElementById('aggLoginMsg');
    if (!gen || gen.dataset.bound === '1') return;
    gen.dataset.bound = '1';

    gen.onclick = function () {
      gen.disabled = true;
      msg.textContent = '正在生成…';
      api('/panel/agg/api/codearts/login', { method: 'POST' }).then(function (j) {
        if (j.error) throw new Error(j.error.message || j.error.code);
        pendingTicket = j.ticket || '';
        urlBox.value = j.login_url || '';
        urlBox.style.display = 'block';
        copy.style.display = 'inline-block';
        msg.textContent = '链接已生成：浏览器打开它完成授权，然后把跳转后的地址粘贴到下面。';
      }).catch(function (e) {
        msg.textContent = '生成失败：' + e.message;
      }).then(function () { gen.disabled = false; });
    };

    copy.onclick = function () {
      urlBox.select();
      try { document.execCommand('copy'); msg.textContent = '链接已复制'; } catch (e) { msg.textContent = '复制失败，请手动选择'; }
    };

    done.onclick = function () {
      var cbv = document.getElementById('aggCallback').value.trim();
      if (!pendingTicket) { msg.textContent = '请先生成授权链接'; return; }
      if (!cbv) { msg.textContent = '请粘贴回调地址'; return; }
      done.disabled = true;
      msg.textContent = '正在换取凭据…';
      api('/panel/agg/api/codearts/complete', {
        method: 'POST',
        body: JSON.stringify({ ticket: pendingTicket, callback_url: cbv })
      }).then(function (j) {
        if (j.error) throw new Error(j.error.message || j.error.code);
        msg.textContent = '登录成功：' + (j.user_name || j.user_id || '');
        pendingTicket = '';
        document.getElementById('aggCallback').value = '';
        urlBox.style.display = 'none';
        copy.style.display = 'none';
        show(); // 重新拉一遍数据
      }).catch(function (e) {
        msg.textContent = '登录失败：' + e.message;
      }).then(function () { done.disabled = false; });
    };
  }

  // ---- 码道模型列表 ----
  function loadModels() {
    var box = document.getElementById('aggModelsBox');
    if (!box || box.dataset.loaded === '1') return;
    box.textContent = '加载中…';
    api('/panel/agg/api/codearts/models').then(function (j) {
      if (j.error) throw new Error(j.error.message || j.error.code);
      var ms = j.models || [];
      box.textContent = '';
      box.className = '';
      var t = el('table', 'table');
      var th = el('thead'); var tr = el('tr');
      ['模型', '上下文', '输出上限'].forEach(function (x) { tr.appendChild(el('th', null, x)); });
      th.appendChild(tr); t.appendChild(th);
      var tb = el('tbody');
      ms.forEach(function (m) {
        var r = el('tr');
        r.appendChild(el('td', null, m.id || ''));
        r.appendChild(el('td', null, m.context_window ? Math.round(m.context_window / 1024) + 'K' : '-'));
        r.appendChild(el('td', null, m.max_tokens ? Math.round(m.max_tokens / 1024) + 'K' : '-'));
        tb.appendChild(r);
      });
      t.appendChild(tb); box.appendChild(t);
      box.dataset.loaded = '1';
    }).catch(function (e) {
      box.textContent = '加载失败：' + e.message;
    });
  }

  function render(data) {
    var box = document.getElementById('aggPlatformBox');
    if (!box) return;
    box.innerHTML = '';

    var table = el('table', 'table');
    var thead = el('thead');
    var tr = el('tr');
    ['用户', '状态', '积分', 'STS 到期', '账号'].forEach(function (t) {
      tr.appendChild(el('th', null, t));
    });
    thead.appendChild(tr);
    table.appendChild(thead);

    var tbody = el('tbody');
    var rows = 0;
    (data.codearts || []).forEach(function (a) {
      var r = el('tr');
      r.appendChild(el('td', null, a.user || '-'));
      var st = el('td');
      var cls = a.state === 'ok' ? 'ok' : (a.state === 'need_login' || a.state === 'need_relogin') ? 'warn' : 'bad';
      var label = ({ ok: '正常', need_login: '待登录', need_relogin: '需重新登录', unreadable: '记录损坏' })[a.state] || a.state;
      st.className = cls;
      st.textContent = label;
      r.appendChild(st);
      var cred = el('td', null, (a.credits != null ? Math.round(a.credits) : '-') +
        (a.credits_total ? ' / ' + Math.round(a.credits_total) : ''));
      cred.style.whiteSpace = 'nowrap';
      r.appendChild(cred);
      var exp = el('td', null, (a.sts_expires || '-').replace('T', ' ').slice(0, 16));
      exp.style.whiteSpace = 'nowrap';
      r.appendChild(exp);
      var id = el('td', null, String(a.id || '').replace('codearts:', '').slice(0, 8) + '…');
      id.title = a.id || '';
      id.style.cssText = 'font-family:ui-monospace,monospace;font-size:11.5px;white-space:nowrap';
      r.appendChild(id);
      tbody.appendChild(r);
      rows++;
    });

    if (!rows) {
      var r0 = el('tr');
      var td0 = el('td', 'hint', '还没有码道账号 —— 展开下面「添加 / 重新登录码道账号」登录一个');
      td0.colSpan = 5;
      r0.appendChild(td0);
      tbody.appendChild(r0);
    }
    table.appendChild(tbody);
    box.appendChild(table);
  }

  function renderRequests(d) {
    var box = document.getElementById('aggReqBox');
    if (!box) return;
    box.textContent = ''; // 清掉 "加载中…"，否则会和表格叠在一起
    var evs = (d && d.events) || [];
    if (!evs.length) {
      box.className = 'hint';
      box.textContent = '还没有请求记录 —— 用 codearts: 开头的模型发一次对话就会出现。';
      return;
    }
    box.className = '';
    var table = el('table', 'table');
    var thead = el('thead');
    var tr = el('tr');
    ['时间', '平台', '模型', '类型', '状态', '耗时', 'token', '错误'].forEach(function (t) {
      tr.appendChild(el('th', null, t));
    });
    thead.appendChild(tr);
    table.appendChild(thead);
    var tbody = el('tbody');
    evs.forEach(function (e) {
      var r = el('tr');
      var t = String(e.time || '').replace('T', ' ').slice(5, 19);
      r.appendChild(el('td', null, t));
      r.appendChild(el('td', null, e.platform || '-'));
      r.appendChild(el('td', null, e.model_raw || e.model || '-'));
      r.appendChild(el('td', null, e.stream ? '流式' : '非流式'));
      var st = el('td', null, String(e.status || ''));
      st.className = e.ok ? 'ok' : 'bad';
      r.appendChild(st);
      r.appendChild(el('td', null, (e.duration_ms || 0) + 'ms'));
      var tok = (e.prompt_tokens || e.output_tokens)
        ? (e.prompt_tokens || 0) + ' / ' + (e.output_tokens || 0) : '-';
      r.appendChild(el('td', null, tok));
      var err = el('td', 'hint', e.err ? String(e.err).slice(0, 80) : '');
      r.appendChild(err);
      tbody.appendChild(r);
    });
    table.appendChild(tbody);
    box.appendChild(table);
  }

  function accountOps(key) {
    var box = document.getElementById('aggAcctOps');
    if (!box) return;
    api('/panel/agg/api/overview').then(function (d) {
      var list = d.codearts || [];
      if (!list.length) { box.textContent = '还没有码道账号'; return; }
      box.className = '';
      box.innerHTML = '';
      var t = el('table', 'table');
      var th = el('thead'); var tr = el('tr');
      ['账号', '状态', '积分', '操作'].forEach(function (x) { tr.appendChild(el('th', null, x)); });
      th.appendChild(tr); t.appendChild(th);
      var tb = el('tbody');
      list.forEach(function (a) {
        var r = el('tr');
        var c1 = el('td'); c1.appendChild(el('code', null, a.user || a.id)); r.appendChild(c1);
        var st = el('td', null, a.state === 'ok' ? '正常' : a.state);
        st.className = a.state === 'ok' ? 'ok' : 'warn';
        r.appendChild(st);
        var cr = el('td', null, (a.credits || 0) + ' / ' + (a.credits_total || 0));
        r.appendChild(cr);
        var td = el('td');
        var b1 = el('button', 'xs ghost', '刷新');
        b1.onclick = function () { act('/panel/agg/api/accounts/refresh', a.id); };
        var b2 = el('button', 'xs ghost', '删除');
        b2.style.marginLeft = '6px';
        b2.onclick = function () {
          if (!confirm('删除码道账号 ' + (a.user || a.id) + '？')) return;
          act('/panel/agg/api/accounts/delete', a.id, true);
        };
        td.appendChild(b1); td.appendChild(b2);
        r.appendChild(td);
        tb.appendChild(r);
      });
      t.appendChild(tb);
      box.appendChild(t);

      function act(path, account, del) {
        fetch(path, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json', Authorization: 'Bearer ' + key },
          body: JSON.stringify({ account: account })
        }).then(function (r) { return r.json(); }).then(function (j) {
          alert(j.ok ? (del ? '已删除' : '已刷新') : ('失败: ' + JSON.stringify(j)));
          if (del) location.reload();
        }).catch(function (e) { alert('请求失败: ' + e); });
      }
    }).catch(function (e) { box.textContent = String(e); });
  }

  function renderSignin(d) {
    var box = document.getElementById('aggSigninBox');
    if (!box) return;
    box.textContent = '';
    var jobs = (d && d.jobs) || [];
    if (!jobs.length) { box.textContent = '还没有签到记录'; return; }
    box.className = '';
    var t = el('table', 'table');
    var th = el('thead'); var tr = el('tr');
    ['任务', '结果', '上次运行'].forEach(function (x) { tr.appendChild(el('th', null, x)); });
    th.appendChild(tr); t.appendChild(th);
    var tb = el('tbody');
    var label = { wb: 'WorkBuddy 签到', codearts: '码道签到' };
    jobs.forEach(function (j) {
      var r = el('tr');
      var c0 = el('td', null, label[j.name] || j.name);
      c0.style.whiteSpace = 'nowrap';
      r.appendChild(c0);
      var st = el('td', null, j.missing ? '未运行' : (j.ok ? '成功' : '失败(' + j.exit_code + ')'));
      st.className = j.missing ? 'hint' : (j.ok ? 'ok' : 'bad');
      st.style.whiteSpace = 'nowrap';
      r.appendChild(st);
      var tm = el('td', null, (j.finished_at || '-').replace('T', ' ').slice(5, 16));
      tm.style.whiteSpace = 'nowrap';
      r.appendChild(tm);
      tb.appendChild(r);

      var r2 = el('tr');
      var td2 = el('td');
      td2.colSpan = 3;
      td2.className = 'hint';
      td2.style.cssText = 'font-size:11.5px;line-height:1.5;padding-top:0';
      td2.textContent = j.summary || '';
      if (j.log_tail && !j.ok) {
        var pre = el('pre', 'hint', j.log_tail);
        pre.style.cssText = 'white-space:pre-wrap;font-size:11px;max-height:120px;overflow:auto;margin:6px 0 0';
        td2.appendChild(pre);
      }
      r2.appendChild(td2);
      tb.appendChild(r2);
    });
    t.appendChild(tb);
    box.appendChild(t);
  }

  function renderCredits(data, hist) {
    var box = document.getElementById('aggCreditBox');
    if (!box) return;
    box.className = '';
    box.innerHTML = '';

    var ca = (data.codearts || [])[0];
    if (ca && ca.credits_breakdown) {
      var t = el('table', 'table');
      var th = el('thead'); var tr = el('tr');
      ['口径', '数值'].forEach(function (x) { tr.appendChild(el('th', null, x)); });
      th.appendChild(tr); t.appendChild(th);
      var tb = el('tbody');
      Object.keys(ca.credits_breakdown).forEach(function (k) {
        var r = el('tr');
        r.appendChild(el('td', null, k));
        r.appendChild(el('td', null, String(ca.credits_breakdown[k])));
        tb.appendChild(r);
      });
      t.appendChild(tb);
      box.appendChild(t);

      var sum = el('p', 'hint', '剩余 ' + (ca.credits || 0) + ' / 总额 ' + (ca.credits_total || 0) +
        '　已用 ' + (ca.credits_used || 0) + '　即将过期 ' + (ca.credits_expiring || 0));
      box.appendChild(sum);
    }

    var samples = (hist && hist.samples) || [];
    if (samples.length >= 2) {
      var vals = samples.map(function (s) { return s.credits || 0; });
      var max = Math.max.apply(null, vals), min = Math.min.apply(null, vals);
      var w = 520, hgt = 90, pad = 4;
      var pts = vals.map(function (v, i) {
        var x = pad + i * (w - 2 * pad) / (vals.length - 1);
        var y = hgt - pad - (max === min ? (hgt - 2 * pad) / 2 : (v - min) / (max - min) * (hgt - 2 * pad));
        return x.toFixed(1) + ',' + y.toFixed(1);
      }).join(' ');
      var svgNS = 'http://www.w3.org/2000/svg';
      var svg = document.createElementNS(svgNS, 'svg');
      svg.setAttribute('viewBox', '0 0 ' + w + ' ' + hgt);
      svg.setAttribute('width', '100%');
      svg.setAttribute('height', hgt);
      var poly = document.createElementNS(svgNS, 'polyline');
      poly.setAttribute('points', pts);
      poly.setAttribute('fill', 'none');
      poly.setAttribute('stroke', '#4a9eff');
      poly.setAttribute('stroke-width', '1.6');
      svg.appendChild(poly);
      box.appendChild(svg);
      var note = el('p', 'hint', '最近 ' + samples.length + ' 个采样点，区间 ' + min + ' ~ ' + max +
        '（每 10 分钟一次）');
      box.appendChild(note);
    } else if (ca) {
      box.appendChild(el('p', 'hint', '趋势数据还不够（每 10 分钟采一次），过一会儿再看。'));
    } else {
      box.textContent = '还没有码道账号。';
    }
  }

  function show() {
    var all = document.querySelectorAll('section.view');
    for (var i = 0; i < all.length; i++) all[i].hidden = true;
    var mine = document.getElementById('view-' + VIEW);
    if (mine) mine.hidden = false;
    var links = document.querySelectorAll('nav.nav a[data-view]');
    for (var j = 0; j < links.length; j++) {
      links[j].classList.toggle('on', links[j].getAttribute('data-view') === VIEW);
    }
    api('/panel/agg/api/requests?limit=30').then(renderRequests).catch(function () {});
    api('/panel/agg/api/signin').then(renderSignin).catch(function () {});
    accountOps(key());
    Promise.all([
      api('/panel/agg/api/overview'),
      api('/panel/agg/api/credits/history?hours=72&platform=codearts')
    ]).then(function (r) { renderCredits(r[0], r[1]); }).catch(function () {});
    loginFlow();
    api('/panel/agg/api/overview').then(function (d) { renderStats(d); render(d); }).catch(function (e) {
      var box = document.getElementById('aggPlatformBox');
      if (box) box.textContent = '读取失败：' + e.message + '（可能没填 api_key）';
    });
  }

  function hide() {
    var mine = document.getElementById('view-' + VIEW);
    if (mine) mine.hidden = true;
  }

  function install() {
    var nav = document.querySelector('nav.nav ul');
    if (!nav || document.getElementById('nav-' + VIEW)) return;

    // 导航项（放在「账号池」后面）
    var li = el('li');
    li.id = 'nav-' + VIEW;
    var a = el('a', null, '平台账号');
    a.href = '#' + VIEW;
    a.setAttribute('data-view', VIEW);
    li.appendChild(a);
    var first = nav.querySelector('li');
    if (first && first.nextSibling) nav.insertBefore(li, first.nextSibling);
    else nav.appendChild(li);

    // 把我们的 section 插到第一个 section.view 之前
    var target = document.querySelector('section.view');
    if (target && target.parentNode) target.parentNode.insertBefore(buildSection(), target);
    else document.body.appendChild(buildSection());

    // 只有我们这一项接管点击；其他项由主面板自己处理，我们只负责隐藏自己
    nav.addEventListener('click', function (ev) {
      var link = ev.target.closest ? ev.target.closest('a[data-view]') : null;
      if (!link) return;
      if (link.getAttribute('data-view') === VIEW) {
        ev.preventDefault();
        history.replaceState(null, '', '#' + VIEW);
        show();
      } else {
        hide();
      }
    }, true);

    if (location.hash === '#' + VIEW) show();
  }

  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', install);
  } else {
    install();
  }



  // ---- 模型与档位页：修正扩展平台模型的能力列文案 ----
  // 码道不提供 supported_efforts，上游模板会渲染成"固定档 · 默认档上游未报"，
  // 看着像坏了。这里只对 codearts: 开头的行改成"平台不提供档位信息"，
  // 不改上游文件（改的是 DOM）。
  function fixModelEffortCells() {
    var body = document.getElementById('mdBody');
    if (!body) return;
    var rows = body.querySelectorAll('tr');
    for (var i = 0; i < rows.length; i++) {
      var r = rows[i];
      if (r.dataset.minisFixed === '1') continue;
      // 上游模型行结构：td.who > div.nm > span.mid = 模型 id；
      // div.id 是"显示名"，早期版本才是 id。两种都兜住。
      var idEl = r.querySelector('td.who span.mid') || r.querySelector('.id');
      var text = (idEl ? idEl.textContent : '') || '';
      if (text.indexOf('codearts:') !== 0) continue;
      var spans = r.querySelectorAll('td span');
      for (var j = 0; j < spans.length; j++) {
        var t = spans[j].textContent || '';
        if (t.indexOf('固定档') >= 0 || t === '不支持思考') {
          spans[j].textContent = '平台不提供档位信息';
          spans[j].title = '码道接口不返回 reasoning effort 列表；请求会按上游默认档走';
        }
      }
      r.dataset.minisFixed = '1';
    }
  }

  function watchModelTable() {
    var body = document.getElementById('mdBody');
    if (!body || body.dataset.minisWatch === '1') return;
    body.dataset.minisWatch = '1';
    var timer = null;
    var mo = new MutationObserver(function () {
      if (timer) clearTimeout(timer);
      timer = setTimeout(fixModelEffortCells, 120);
    });
    mo.observe(body, { childList: true, subtree: true });
    fixModelEffortCells();
  }

  // 面板切到「模型与档位」时表格才建出来，这里挂一个轻量轮询（1 秒一次，开销可忽略）
  setInterval(watchModelTable, 1000);

  // ---- 账号池：扩展平台的行不该出现「签到 / 任务」按钮 ----
  // 这两个动作走上游 /panel/api/accounts/{uid}/...，码道账号会被网关回
  // 400 not_supported_for_platform（签到归 L0NE 脚本）。按钮留着只会误导，
  // 这里按行把按钮隐藏（DOM 层，不动上游文件）。
  function hidePlatformOnlyActions() {
    var view = document.getElementById('view-accounts');
    if (!view) return;
    var rows = view.querySelectorAll('table tbody tr');
    for (var i = 0; i < rows.length; i++) {
      var r = rows[i];
      if (r.dataset.minisAct === '1') continue;
      var t = (r.innerText || '');
      if (t.indexOf('codearts:') < 0 && t.indexOf('码道') < 0) continue;
      var btns = r.querySelectorAll('button[data-a="checkin"], button[data-a="tasks"], button[data-a="pause"], button[data-a="remark"], button[data-a="probe_ban"], button[data-a="revive"]');
      for (var j = 0; j < btns.length; j++) {
        btns[j].style.display = 'none';
        btns[j].title = '该操作不适用于扩展平台（签到归 L0NE 脚本）';
      }
      r.dataset.minisAct = '1';
    }
  }

  function watchAccountRows() {
    var view = document.getElementById('view-accounts');
    if (!view || view.dataset.minisWatch === '1') return;
    view.dataset.minisWatch = '1';
    var timer = null;
    var mo = new MutationObserver(function () {
      if (timer) clearTimeout(timer);
      timer = setTimeout(hidePlatformOnlyActions, 150);
    });
    mo.observe(view, { childList: true, subtree: true });
    hidePlatformOnlyActions();
  }

  setInterval(watchAccountRows, 1500);

  // ---- 模型限流页：标注「只覆盖 WorkBuddy」 ----
  // 上游那套限流是"按上游额度推算"的 WorkBuddy 专用口径（CN/global 每账号每模型
  // 24h 滚动），码道的积分额度是另一套账，没有对应物。不标注会让人以为码道被限流了。
  function annotateModelLimits() {
    var view = document.getElementById('view-modellimits');
    if (!view || view.dataset.minisNote === '1') return;
    var box = document.createElement('div');
    box.className = 'hint';
    box.style.margin = '0 0 10px';
    box.textContent = '注：本页只覆盖 WorkBuddy（按上游额度推算）。码道走积分包口径，'
      + '额度看「账号池」或「平台账号」页，不在这套限流模型里。';
    view.insertBefore(box, view.firstChild);
    view.dataset.minisNote = '1';
  }

  setInterval(annotateModelLimits, 1500);


})();
