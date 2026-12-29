// What each page loads and how it looks. A page: {title, load, view, do, input, form, ready}.
import { LOGO, NB, RANGES, act, api, clock, color, copy, date, dayName, dev, edit, errIcon, fig, go, html, isoDay, label, legend, nameOf, num, okIcon, params, plot, reload, say, seg, sentence, span, state, table, top, when, who } from './app.js';

const q = (k, def) => params().get(k) || def;
const range = () => (RANGES.some(([k]) => k === q('opseg')) ? q('opseg') : 'h6');
const rangeName = (k) => RANGES.find(([x]) => x === k)[1];
const picked = () => (state.devices.some((d) => d.id === q('uredjaj')) ? q('uredjaj') : state.devices[0]?.id);
const low = (s) => s[0].toLowerCase() + s.slice(1);
const mono = (s) => html`<span class="measured">${s}</span>`;
const ms = (v, d = 1) => (v == null ? '–' : `${num(v, d)}${NB}ms`);
const measured = (e) => (e.jump && e.peak ? `${Math.round(e.peak)}${NB}ms` : `${num(e.loss)}${NB}%`);
const lasted = (e) => (e.open ? 'траје' : span(e.b - e.a));
const said = () => html`<p class="said" role="status"></p>`;
const devSeg = () => state.devices.length > 1 && seg('Уређај', 'uredjaj', state.devices.map((d) => [d.id, nameOf(d)]), picked());
const empty = (title, text) => html`<section class="panel"><h2>${title}</h2><p>${text}</p></section>`;

// ---------- turning computers on and off ----------
let sure = '', sureTimer = 0; // the device whose button was pressed once
const POWER = { off: 'Укључен', on: 'Искључен', waiting: 'Чека да прими наредбу', stopping: 'Гаси се', cancelling: 'Отказује се', going: 'Гаси се', waking: 'Пали се' };
const RING = { off: 'on', stopping: 'count', waiting: 'spin', cancelling: 'spin', going: 'spin', waking: 'spin wake' };
const unsure = () => { sure = ''; clearTimeout(sureTimer); };
const power = async (b) => {
  const { dev: id, what } = b.dataset;
  if (what === 'ask') { unsure(); sure = id; sureTimer = setTimeout(() => { unsure(); reload(); }, 10_000); reload(); return; }
  unsure();
  if (what === 'no') { reload(); return; }
  if (await act(b, () => api('power', { Dev: id, What: what }))) reload();
};
const ring = (d) => html`<span class="ring ring--${RING[d.power] || (d.online ? 'on' : 'none')}" aria-hidden="true"><svg viewBox="0 0 64 64"><circle cx="32" cy="32" r="29"></circle><circle class="ring-now" cx="32" cy="32" r="29" pathLength="1"${d.power === 'stopping' && html` data-left="${d.id}" data-as="ring"`}></circle>${!['stopping', 'waking'].includes(d.power) && html`<path d="M32 21v10M25 25.5a10 10 0 1 0 14 0"></path>`}</svg>${['stopping', 'waking'].includes(d.power) && html`<b data-left="${d.id}"></b>`}</span>`;
const machines = () => {
  const list = state.devices.filter((d) => d.power || d.powerError);
  const btn = (d, what, name, cls = '') => html`<button type="button" class="btn ${cls}" data-do="power" data-dev="${d.id}" data-what="${what}" data-focus="power-${d.id}${what === 'off' ? '-yes' : ''}">${name}</button>`;
  return list.length > 0 && html`<section class="panel" data-says><div class="head"><h2>Рачунари</h2>${said()}</div><ul class="machines">${list.map((d) => {
    const asked = sure === d.id && d.power === 'off';
    return html`<li>${ring(d)}<div class="machine"><h3>${who(d.id)}</h3><p class="label">${asked ? 'Несачувано се губи' : POWER[d.power] || (d.online ? 'Укључен' : 'Искључен')}${!asked && d.power === 'off' && d.game && ', Gamemode'}</p>${d.powerError && html`<p class="label bad">${sentence(d.powerError)}</p>`}</div>
<div class="row">${asked ? [btn(d, 'off', 'Угаси', 'btn--bad'), btn(d, 'no', 'Не')] : d.power === 'off' ? btn(d, 'ask', 'Угаси') : d.power === 'on' ? btn(d, 'on', 'Упали', 'btn--primary') : d.power === 'waking' ? btn(d, 'on', 'Поново') : ['waiting', 'stopping'].includes(d.power) && btn(d, 'cancel', 'Откажи')}</div></li>`;
  })}</ul></section>`;
};

// ---------- home ----------
const home = {
  title: 'Почетна',
  load: () => api('home'), do: { power },
  view(d) {
    const last = d.events[0], o = d.open;
    const head = o
      ? html`<div class="row">${errIcon(28)}<h1>${o.jump ? 'Висок пинг' : 'Губитак'} управо траје</h1></div><a class="more" href="/dogadjaji?dogadjaj=${o.id}">${o.loc}, од ${clock(o.a)}</a>`
      : html`<div class="row">${okIcon(28)}<h1>Нема губитка</h1></div><span class="label">${last ? `Последњи догађај пре ${span(Math.max(0, state.now - last.b))}` : `Ниједан догађај последњих 7${NB}дана`}</span>`;
    const tiles = d.tiles.map((t) => {
      const x = dev(t.dev), off = !x.online;
      return fig(html`${who(t.dev)}<span>${off ? '' : x.known ? x.locName : ''}</span>`, t.ping == null ? '–' : num(t.ping), t.ping == null ? '' : `ms до ${d.target.split(',')[0]}`,
        off ? `последњи подаци ${when(x.last)}` : t.loss == null ? 'данас још без мерења' : `губитак данас ${num(t.loss, 2)}${NB}%`, '/ping');
    });
    const s = d.speed;
    if (s) tiles.push(fig(html`<span>Speedtest, ${nameOf(dev(s.dev))}</span>`, num(s.down, 0), 'Mbit/s', `${when(s.t)}, слање ${num(s.up, 0)}${NB}Mbit/s`, `/speedtest?uredjaj=${s.dev}`));
    const c = d.chart, devs = c.lines.map((l) => l.dev);
    return html`<div class="head">${head}</div>
${tiles.length ? html`<div class="figs figs--auto">${tiles}</div>` : ''}
${machines()}
<div class="split"><section class="panel"><div class="head"><h2>${d.target}, последња 24${NB}h</h2>${legend(devs, c.games.length)}</div>
${devs.length ? plot(c, { h: 210, aria: `Пинг, ${d.target}, последња 24 сата` }) : html`<p>Прва мерења стижу за неколико секунди.</p>`}</section>
<section class="panel"><div class="head"><h2>Последњи догађаји</h2>${d.events.length ? html`<a class="more" href="/dogadjaji">Сви догађаји</a>` : ''}</div>
${d.events.length ? table('', [['Време', 14], ['Уређај', 24], ['Локација', 12], ['Место', 26], ['Трајање', 12, 1], ['Измерено', 12, 1]],
      d.events.map((e) => html`<tr><th scope="row"><a href="/dogadjaji?dogadjaj=${e.id}">${dayName(e.a)} ${mono(clock(e.a))}</a></th><td>${e.devs.map(who)}</td><td>${e.loc}</td><td>${e.where}</td><td class="num">${lasted(e)}</td><td class="num">${measured(e)}</td></tr>`))
      : html`<p>Нема губитка последњих 7${NB}дана.</p>`}</section></div>`;
  },
};

// ---------- ping ----------
const ping = {
  title: 'Пинг',
  load: () => api(`ping?range=${range()}&loc=${encodeURIComponent(q('lokacija', ''))}`),
  view(d) {
    const places = state.locations.filter((l) => l.seen), devs = d.targets[0]?.lines.map((l) => l.dev) || [], name = rangeName(range());
    return html`<div class="head"><h1>Пинг</h1><div class="row">${legend(devs, d.games.length)}${places.length > 1 && seg('Локација', 'lokacija', places.map((l) => [l.id, l.name]), d.loc)}${seg('Период', 'opseg', RANGES, range())}</div></div>
${!devs.length ? empty('Нема мерења', `На овој локацији нема мерења последњих ${name}.`) : html`<div class="two">
${d.targets.map((t) => html`<section class="panel"><div class="head"><h2>${t.name}</h2>${t.addr && html`<span class="measured label">${t.addr}</span>`}</div>
${t.key === 'isp' && !t.addr ? html`<p>Ниједна адреса провајдера не одговара на пинг.</p>` : plot({ ...d, lines: t.lines }, { least: t.key === 'router' ? 4 : 40, aria: `Пинг, ${t.name}, последњих ${name}` })}</section>`)}
<section class="panel row-all" aria-label="Бројеви по циљу">${table('', [['Циљ', 22], ['Уређај', 22], ['Сада', 14, 1], ['Просек', 14, 1], ['Највиши', 14, 1], ['Губитак', 14, 1]],
      d.rows.map((r) => {
        const n = r.key === 'router' ? 2 : 1, here = dev(r.dev).online && dev(r.dev).loc === d.loc;
        return html`<tr><th scope="row">${r.name}</th><td>${who(r.dev)}</td><td class="num">${here ? ms(r.now, n) : 'није ту'}</td><td class="num">${r.dead ? '–' : ms(r.avg, n)}</td><td class="num">${r.dead ? '–' : ms(r.max, n)}</td><td class="num${r.loss >= 2 ? ' bad' : ''}">${num(r.loss, 2)}${NB}%</td></tr>`;
      }))}</section></div>`}`;
  },
};

// ---------- events ----------
const events = {
  title: 'Догађаји',
  async load() {
    const list = (await api('events')).events, id = Number(q('dogadjaj', 0)) || list[0]?.id;
    return { list, id, one: id ? await api(`event?id=${id}`) : null };
  },
  view({ list, one }) {
    if (!one) return html`<div class="head"><h1>Догађаји</h1></div><section class="panel"><div class="row">${okIcon(20)}<p>Нема губитка последњих 7${NB}дана.</p></div></section>`;
    const c = one.chart, e = one;
    const figs = [fig('Губитак', num(e.loss), '%'), fig('Највиши пинг', e.peak ? String(Math.round(e.peak)) : '–', e.peak ? 'ms' : ''), fig('Трајање', ...(e.open ? ['траје', ''] : lasted(e).split(NB))),
      e.jump && e.up ? fig('Највише слање', num(e.up), 'Mbit/s') : fig('Gamemode', e.game ? 'да' : 'не', '')];
    return html`<div class="head"><h1>Догађаји</h1><span class="label">последњих 7${NB}дана</span></div>
<div class="md"><ul class="evs">${list.map((x) => html`<li><button type="button" class="ev" data-set="dogadjaj" data-value="${x.id}" data-focus="ev-${x.id}" aria-pressed="${x.id === e.id}"><span class="day">${dayName(x.a)}</span>${mono(clock(x.a))}${mono(measured(x))}<span class="sub">${x.loc}, ${low(x.where)}</span></button></li>`)}</ul>
<div class="stack">
<div class="head"><div class="row"><h2>${e.where}</h2><span class="label">${e.loc}, ${dayName(e.a)} ${mono(clock(e.a))} до ${e.open ? 'сада' : mono(clock(e.b))}</span></div><a class="btn" href="/izvoz?od=${isoDay(new Date(e.a * 1000))}&do=${isoDay(new Date(e.b * 1000))}">Извези</a></div>
<div class="figs figs--four">${figs}</div>
<section class="panel"><div class="head"><h3>${e.target}</h3>${legend(e.seen, c.games.length)}</div>
${plot(c, { h: 170, aria: `Пинг, ${e.target}, од ${clock(c.from)}` })}</section>
<div class="cells"><section class="panel"><h3>${e.jump ? 'Највиши пинг по циљу' : 'Губитак по циљу'}</h3>${table('', [['Циљ', 40], ...e.seen.map((d) => [nameOf(dev(d)), 60 / e.seen.length, 1])],
      e.table.map((r) => html`<tr><th scope="row">${r.name}</th>${r.cells.map((x) => (x == null ? html`<td class="num">–</td>` : e.jump ? html`<td class="num">${ms(x.max, r.key === 'router' ? 1 : 0)}</td>` : html`<td class="num${x.loss > 0 ? ' bad' : ''}">${num(x.loss)}${NB}%</td>`))}</tr>`))}</section>
${e.load && html`<section class="panel"><h3>Саобраћај</h3>${table('', [['Смер', 40], ['Mbit/s', 60, 1]], [['Преузимање', e.load.down], ['Слање', e.load.up]].map(([n, v]) => html`<tr><th scope="row">${n}</th><td class="num">${num(v, 0)}</td></tr>`))}${e.load.full && html`<p>Веза је била пуна, па је ${e.jump ? 'виши пинг' : 'део губитка'} уобичајен.</p>`}</section>`}
${e.traces.map((t) => html`<section class="panel"><div class="head"><h3>${t.tool === 'mtr' ? 'mtr' : 'Путања'}, ${nameOf(dev(t.dev))}</h3><span class="measured label">${clock(t.t)}</span></div><pre class="log" tabindex="0" aria-label="Путања пакета">${t.text}</pre></section>`)}</div>
</div></div>`;
  },
};

// ---------- speed tests ----------
const VIA = () => html`преко ${mono('speed.cloudflare.com')}`;
// the gauge has the same step between its marks, so slow and fast lines both use all of it
const MARKS = [0, 5, 10, 50, 100, 250, 500, 1000], TICKS = 32; // points of one direction: 8 seconds, four a second
const turned = (v) => { const i = MARKS.findIndex((m) => m > v); return i < 0 ? 1 : (i - 1 + (v - MARKS[i - 1]) / (MARKS[i] - MARKS[i - 1])) / (MARKS.length - 1); };
const around = (p, r) => { const a = ((150 + 240 * p) * Math.PI) / 180; return [120 + r * Math.cos(a), 120 + r * Math.sin(a)].map((x) => x.toFixed(1)); };
const ARC = `M${around(0, 100).join(' ')}A100 100 0 1 1 ${around(1, 100).join(' ')}`;
const PHASES = { ping: 'Пинг', down: 'Преузимање', up: 'Слање' };
const liveShell = (id) => html`<section class="panel live" id="live" style="--dev: var(${color(id)})" aria-label="Мерење у току">
<svg class="gauge" viewBox="0 0 240 184" aria-hidden="true"><path class="gauge-all" d="${ARC}"></path><path class="gauge-now" d="${ARC}" pathLength="1"></path>
${MARKS.map((m, i) => { const [x, y] = around(i / (MARKS.length - 1), 80); return html`<text class="gauge-mark" x="${x}" y="${y}">${m}</text>`; })}
<text class="gauge-value" x="120" y="120" data-live="value"></text><text class="gauge-unit" x="120" y="146" data-live="unit"></text></svg>
<div class="live-side"><p class="label" role="status" data-live="says"></p>
<dl class="live-figs">${Object.entries(PHASES).map(([k, name]) => html`<div data-phase="${k}"><dt>${name}</dt><dd><span class="v" data-live="${k}">–</span><span class="u">${k === 'ping' ? 'ms' : 'Mbit/s'}</span></dd></div>`)}</dl>
<div class="plot" data-live="curve"></div></div></section>`;
function drawLive(id, x) {
  const box = document.getElementById('live');
  if (!box) return;
  const l = x.live || {}, at = (k) => box.querySelector(`[data-live="${k}"]`), now = l[l.phase];
  const text = (k, s) => { if (at(k).textContent !== s) at(k).textContent = s; };
  text('says', x.job === 'waiting' ? 'Чека ред' : l.phase ? `${PHASES[l.phase]}…` : `Чекам да се јави ${nameOf(dev(id))}…`);
  text('value', now ? num(now) : '–'); text('unit', l.phase === 'ping' ? 'ms' : 'Mbit/s');
  box.querySelector('.gauge-now').style.strokeDashoffset = 1 - (now && l.phase !== 'ping' ? turned(now) : 0);
  for (const k in PHASES) { text(k, l[k] ? num(l[k]) : '–'); box.querySelector(`[data-phase="${k}"]`).classList.toggle('now', k === l.phase); }
  const a = l.downs || [], b = l.ups || [], max = top([...a, ...b], 20), y = (v) => (199 - (v / max) * 198).toFixed(1);
  const curve = (vals, from) => vals.map((v, i) => `${i ? 'L' : 'M'}${(from + ((i + 0.5) * 500) / Math.max(TICKS, vals.length)).toFixed(1)} ${y(v)}`).join('');
  at('curve').innerHTML = html`<div class="axis axis--y" aria-hidden="true">${[max, max / 2, 0].map((v, i) => html`<span style="top: ${i * 50}%">${num(v, 0)}</span>`)}</div>
<svg viewBox="0 0 1000 200" preserveAspectRatio="none" aria-hidden="true"><path class="live-grid" d="M0 1H1000M0 100H1000M0 199H1000M500 0V200" vector-effect="non-scaling-stroke"></path><path class="live-line" d="${curve(a, 0)}${curve(b, 500)}" vector-effect="non-scaling-stroke"></path></svg>
<span></span><div class="axis axis--x" aria-hidden="true"><span style="left: 25%">Преузимање</span><span style="left: 75%">Слање</span></div>`.s;
}
let following = false;
async function follow() {
  if (following) return;
  following = true;
  try {
    while (document.getElementById('live') && !document.hidden) {
      const id = picked(), x = await api(`speed/live?dev=${encodeURIComponent(id)}`);
      if (location.pathname !== '/speedtest' || id !== picked()) continue;
      if (!x.job) { reload(true); return; }
      drawLive(id, x);
      await new Promise((r) => setTimeout(r, 250));
    }
  } catch { /* the next refresh of the page starts it again */ } finally { following = false; }
}
const speedtest = {
  title: 'Speedtest',
  load: () => api(`speed?dev=${encodeURIComponent(picked())}`),
  do: { run: async (b) => { if (await act(b, () => api(`speed?dev=${encodeURIComponent(b.dataset.dev)}`, {}))) reload(true); } },
  ready: () => { follow(); },
  view(d) {
    const ok = d.runs.filter((r) => r.state === 'ok'), last = ok[0], newest = d.runs.find((r) => r.state !== 'skip'), failed = newest?.state === 'fail' && !d.job;
    const why = d.job || (!d.online ? 'не јавља се' : d.playing ? 'чека да се Gamemode искључи' : '');
    const button = (text, cls = 'btn--primary') => html`<button type="button" class="btn ${cls}" data-do="run" data-dev="${d.dev}" data-focus="run"${why ? html` disabled` : ''}>${text}</button>`;
    const head = html`<div class="head"><div class="row"><h1>Speedtest</h1>${devSeg()}<span class="label">${VIA()}</span></div><div class="row" data-says><span class="label" role="status">${!d.job && (why || (d.next ? `следећи у ${when(d.next)}` : ''))}</span><span class="said"></span>${button('Покрени')}</div></div>`;
    const fail = failed && html`<section class="panel panel--bad note"><div class="row">${errIcon()}<div><h2>Speedtest није успео</h2><p>${newest.note}. ${dayName(newest.t)} у ${clock(newest.t)}.</p></div></div>${button('Покушај поново', '')}</section>`;
    if (!last) return html`${head}${d.job ? liveShell(d.dev) : fail || empty('Још нема резултата', d.next ? `Следеће мерење је у ${when(d.next)}.` : 'Распоред је искључен.')}`;
    const at = `${dayName(last.t)} у ${clock(last.t)}`, from = Math.floor(state.now / 3600 - 167) * 3600, week = { from, step: 3600, n: 168 };
    const chart = (i, name) => {
      const vals = Array(168).fill(null);
      for (const r of ok) { const k = Math.floor((r.t - from) / 3600); if (k >= 0 && k < 168) vals[k] = r.v[i]; }
      return html`<section class="panel"><div class="head"><h2>${name}</h2><span class="label">Mbit/s, последњих 7${NB}дана</span></div>${plot(week, { series: [{ name, color: color(d.dev), values: joined(vals), real: vals }], unit: 'Mbit/s', least: 20, tracks: false, h: 160, aria: `${name}, ${nameOf(dev(d.dev))}, последњих 7 дана, у Mbit/s` })}</section>`;
    };
    return html`${head}${fail}
${d.job ? liveShell(d.dev) : html`<div class="figs figs--four">${fig('Преузимање', num(last.v[0]), 'Mbit/s', at)}${fig('Слање', num(last.v[1]), 'Mbit/s', at)}${fig('Пинг у миру', String(Math.round(last.v[2])), 'ms')}${fig('Пинг при слању', String(Math.round(last.v[4])), 'ms')}</div>`}
<div class="split"><div class="two">${chart(0, 'Преузимање')}${chart(1, 'Слање')}</div>
<section class="panel"><div class="head"><h2>Мерења</h2><span class="label">брзине у Mbit/s</span></div>${table('', [['Време', 18], ['Локација', 12], ['Преузимање', 15, 1], ['Слање', 12, 1], ['Пинг', 11, 1], ['При преузимању', 17, 1], ['При слању', 15, 1]],
      d.runs.slice(0, 24).map((r) => html`<tr><th scope="row">${dayName(r.t)} ${mono(clock(r.t))}</th><td>${r.loc}</td>${r.state === 'ok' ? html`<td class="num">${num(r.v[0])}</td><td class="num">${num(r.v[1])}</td>${[2, 3, 4].map((i) => html`<td class="num">${Math.round(r.v[i])}${NB}ms</td>`)}` : html`<td colspan="5">${r.state === 'skip' ? 'прескочен, Gamemode' : `није успео: ${low(r.note)}`}</td>`}</tr>`))}</section></div>`;
  },
};
// tests are hours apart: join them with a line, but leave longer gaps open
function joined(v) {
  const out = [...v]; let a = -1;
  v.forEach((x, i) => { if (x == null) return; if (a >= 0 && i - a <= 13) for (let k = a + 1; k < i; k++) out[k] = v[a] + ((x - v[a]) * (k - a)) / (i - a); a = i; });
  return out;
}

// ---------- traffic ----------
const GB = (b) => { const g = b / 1e9; return num(g, g >= 100 ? 0 : g >= 1 ? 1 : 2); };
const traffic = {
  title: 'Саобраћај',
  load: () => api(`traffic?range=${range()}&dev=${encodeURIComponent(picked())}`),
  view(d) {
    const c = color(d.dev), name = rangeName(range()), one = (key, title) => html`<div class="head"><h2>${title}</h2><span class="label">Mbit/s</span></div>${plot(d, { series: [{ name: title, color: c, values: d[key] }], unit: 'Mbit/s', least: 4, tracks: false, labels: false, h: 130, aria: `${title} у Mbit/s, последњих ${name}` })}`;
    return html`<div class="head"><div class="row"><h1>Саобраћај</h1>${devSeg() || html`<span class="label">${nameOf(dev(d.dev))}</span>`}</div>${seg('Период', 'opseg', RANGES, range())}</div>
${!d.rx && !d.tx ? empty('Нема мерења', `${nameOf(dev(d.dev))} нема мерења последњих ${name}.`) : html`<div class="figs figs--four">${fig('Највише слање', num(d.maxUp), 'Mbit/s', when(d.maxUpAt))}${fig('Највише преузимање', num(d.maxDown), 'Mbit/s', when(d.maxDownAt))}${fig('Послато', GB(d.tx), 'GB')}${fig('Преузето', GB(d.rx), 'GB')}</div>
<section class="panel">${one('up', 'Слање')}${one('down', 'Преузимање')}<h2>Пинг, ${d.target}</h2>${plot(d, { series: [{ name: 'Пинг', color: c, values: d.lines[0].ping, loss: d.lines[0].loss }], tracks: false, h: 130, aria: `Пинг, ${d.target}, последњих ${name}` })}</section>`}`;
  },
};

// ---------- export ----------
const field = (id, label, control) => html`<div class="field"><label for="${id}">${label}</label>${control}</div>`;
const option = (v, t, on) => html`<option value="${v}"${v === on ? html` selected` : ''}>${t}</option>`;
let pdfURL = '', pdfTimer = 0, pdfTurn = 0;
const kept = {}; // what was typed into the form, so that another format does not lose it
const exportForm = (root) => { const f = root.querySelector('#ex').elements; return { from: f.from.value, to: f.to.value, location: f.location.value, where: f.where?.value || 'all', customer: f.customer?.value || '', number: f.number?.value || '', town: f.town?.value || '', signed: f.signed?.value || '', sign: !!f.sign?.checked, mtr: !!f.mtr?.checked, speedtest: !!f.speedtest?.checked, now: true }; };
async function exportFile(kind, body) {
  const r = await fetch(`/api/export/${kind}`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
  if (!r.ok) throw new Error((await r.json().catch(() => ({}))).error || 'Извоз није успео.');
  return { blob: await r.blob(), name: decodeURIComponent((r.headers.get('Content-Disposition') || '').match(/filename="([^"]+)"/)?.[1] || `argus.${kind}`) };
}
const kind = () => (['csv', 'json'].includes(q('vrsta')) ? q('vrsta') : 'pdf');
async function preview() {
  const root = document.getElementById('body'), box = root?.querySelector('#prev');
  if (!box) return;
  const k = kind(), turn = ++pdfTurn;
  try {
    const { blob, name } = await exportFile(k, { ...exportForm(root), preview: true });
    if (!box.isConnected || turn !== pdfTurn) return; // a newer one is on its way
    if (k === 'pdf') {
      URL.revokeObjectURL(pdfURL);
      pdfURL = URL.createObjectURL(blob);
      box.innerHTML = matchMedia('(max-width: 60rem)').matches ? html`<section class="panel"><a class="btn" href="${pdfURL}" target="_blank">Отвори извештај</a></section>`.s : html`<iframe class="pdf" src="${pdfURL}#toolbar=0&view=FitH" title="Извештај, преглед"></iframe>`.s;
    } else box.innerHTML = html`<section class="panel"><div class="head"><h2>${name}</h2></div><pre class="log" tabindex="0" aria-label="Почетак датотеке">${await blob.text()}</pre></section>`.s;
  } catch (e) { if (turn === pdfTurn) box.innerHTML = html`<section class="panel panel--bad"><div class="row">${errIcon()}<p>${sentence(e.message)}</p></div></section>`.s; }
}
const here = () => dev(state.devices[0]?.id).loc;
const townOf = (a, id) => a.places[id]?.town || state.locations.find((l) => l.id === id && l.known)?.name || '';
function ofPlace(f, a) { // both belong to the place; with all of them every number comes from the account
  if (!f.number) return;
  const id = f.location.value, all = id === '*';
  f.number.value = all ? '' : kept.number ?? (a.places[id]?.number || '');
  f.number.disabled = all; f.number.placeholder = all ? 'из Налога' : '';
  f.town.value = kept.town ?? townOf(a, all ? here() : id);
}
const exporting = {
  title: 'Извоз', form: true,
  load() { if (!document.getElementById('ex')) for (const k of Object.keys(kept)) delete kept[k]; return api('config'); }, // a new visit starts clean
  ready(root, { account: a }) {
    const f = root.querySelector('#ex').elements;
    for (const [k, v] of Object.entries(kept)) if (f[k]) f[k][f[k].type === 'checkbox' ? 'checked' : 'value'] = v;
    ofPlace(f, a);
    preview();
  },
  input(el, { account: a }) {
    if (!el.form) return;
    kept[el.name] = el.type === 'checkbox' ? el.checked : el.value;
    if (el.name === 'location') { delete kept.number; delete kept.town; ofPlace(el.form.elements, a); }
    clearTimeout(pdfTimer); pdfTimer = setTimeout(preview, 600); },
  do: {
    get: (b) => act(b, async () => {
      const { blob, name } = await exportFile(kind(), exportForm(document.getElementById('body')));
      const a = Object.assign(document.createElement('a'), { href: URL.createObjectURL(blob), download: name });
      a.click(); setTimeout(() => URL.revokeObjectURL(a.href), 60e3);
    }),
  },
  view({ account: a }) {
    const today = new Date(), week = new Date(Date.now() - 6 * 864e5), k = kind(), places = state.locations.filter((l) => l.seen);
    const loc = (places.find((l) => l.id === dev(state.devices[0]?.id).loc) || places[0])?.id;
    return html`<div class="head"><h1>Извоз</h1><div class="row" data-says><span class="said"></span><button type="button" class="btn btn--primary" data-do="get">Преузми</button></div></div>
<div class="md md--even"><section class="panel" aria-label="Шта се извози"><div class="head">${seg('Формат', 'vrsta', [['pdf', '.pdf'], ['csv', '.csv'], ['json', '.json']], k)}${k === 'pdf' && html`<a class="more" href="/podesavanja/nalog">Налог</a>`}</div>
<form id="ex" class="stack stack--sm fields" autocomplete="off">
${field('od', 'Од', html`<input class="input" id="od" name="from" type="date" value="${q('od', isoDay(week))}">`)}
${field('do', 'До', html`<input class="input" id="do" name="to" type="date" value="${q('do', isoDay(today))}">`)}
${field('lo', 'Локација', html`<select class="input" id="lo" name="location">${places.length > 1 && option('*', 'Све локације')}${places.map((l) => option(l.id, l.name, loc))}</select>`)}
${field('me', 'Губитак', html`<select class="input" id="me" name="where">${option('isp', 'Код провајдера')}${option('all', 'Сва места')}</select>`)}
${field('mt', 'Путања пакета', html`<input class="check" id="mt" name="mtr" type="checkbox" checked>`)}${field('sp', 'Speedtest', html`<input class="check" id="sp" name="speedtest" type="checkbox" checked>`)}
${k === 'pdf' && html`${field('kr', 'Корисник', html`<input class="input" id="kr" name="customer" type="text" value="${a.name}">`)}${field('bk', 'Кориснички број', html`<input class="input measured" id="bk" name="number" type="text" value="${a.places[loc]?.number || ''}">`)}
${field('mp', 'Место потписа', html`<input class="input" id="mp" name="town" type="text" value="${townOf(a, loc)}">`)}${field('dp', 'Датум потписа', html`<input class="input" id="dp" name="signed" type="date" value="${isoDay(today)}">`)}
${field('po', 'Потпис', a.signature ? html`<input class="check" id="po" name="sign" type="checkbox" checked>` : html`<a class="btn" id="po" href="/podesavanja/nalog">Додај потпис</a>`)}`}
</form></section><div class="stack" id="prev"><p class="label" role="status">Правим преглед…</p></div></div>`;
  },
};

// ---------- settings ----------
const config = () => api('config');
const val = (name) => document.querySelector(`#body [name="${CSS.escape(name)}"]`);
const top1 = (title, extra, button = html`<button type="button" class="btn btn--primary" data-do="save">Сачувај</button>`) => html`<div class="head"><h1>${title}</h1><div class="row" data-says><span class="said" role="status"></span>${extra}${button}</div></div>`;
const saving = (b, ops) => act(b, async () => { await edit(ops()); await reload(); }, 'Сачувано');
const input = (name, label, value, hint, cls = '') => html`<input class="input ${cls}" name="${name}" type="text" autocomplete="off" aria-label="${label}" placeholder="${hint || ''}" value="${value ?? ''}">`;
const check = (name, label, on) => html`<input class="check" name="${name}" type="checkbox" aria-label="${label}"${on ? html` checked` : ''}>`;
const unit = (name, label, value, u) => html`<div class="with-unit"><input class="input measured" name="${name}" type="text" inputmode="decimal" aria-label="${label}" value="${value}"><span class="label">${u}</span></div>`;
const number = (name) => { const v = Number(val(name).value.trim().replace(',', '.')); if (val(name).value.trim() === '' || Number.isNaN(v)) throw new Error(`${val(name).ariaLabel}: упиши број`); return v; };

const devices = {
  title: 'Уређаји', form: true, load: config,
  do: {
    save: (b) => saving(b, () => state.devices.map((d) => ({ path: ['devices', d.id, 'name'], value: val(`dev-${d.id}`).value.trim() }))),
    remove: async (b) => {
      if (!b.dataset.sure) { b.dataset.sure = 1; b.textContent = 'Сигурно?'; setTimeout(() => { delete b.dataset.sure; b.textContent = 'Уклони'; }, 4000); return; }
      if (await act(b, () => api('device/remove', { ID: b.dataset.dev }))) reload(true);
    },
  },
  view: () => html`${top1('Уређаји', html`<a class="btn" href="/dodaj">Додај уређај</a>`)}
<section class="panel" aria-label="Уређаји">${table('t--form', [['Рачунар', 16], ['Назив', 24], ['Програм', 14], ['Локација', 13], ['Веза', 9], ['Последњи подаци', 14, 1], ['', 10, 1]],
    state.devices.map((d) => html`<tr><th scope="row"><span class="who measured"><span class="key key--${d.color}" aria-hidden="true"></span>${d.id}</span></th><td>${input(`dev-${d.id}`, `Назив, ${d.id}`, d.name)}</td><td>${d.argus ? 'Argus' : 'Iris'} ${mono(d.version || '')}</td><td>${d.known ? d.locName : '–'}</td><td>${d.last ? (d.wifi ? 'Wi-Fi' : 'кабл') : '–'}</td><td class="num">${d.last ? when(d.last) : '–'}</td><td class="num">${d.argus ? '' : html`<button type="button" class="btn" data-do="remove" data-dev="${d.id}">Уклони</button>`}</td></tr>`))}</section>`,
};

// ---------- the account: who the report is from ----------
const pad = { el: null, changed: false, at: null };
const ink = () => Object.assign(pad.el.getContext('2d'), { lineWidth: 6, lineCap: 'round', lineJoin: 'round', strokeStyle: '#10151c', fillStyle: '#10151c' });
const spot = (e) => { const r = pad.el.getBoundingClientRect(); return [((e.clientX - r.left) / r.width) * pad.el.width, ((e.clientY - r.top) / r.height) * pad.el.height]; };
function pen(e) {
  const c = ink();
  if (e.type === 'pointerdown') {
    if (e.button) return;
    pad.el.setPointerCapture(e.pointerId);
    const [x, y] = spot(e);
    pad.at = { x, y, mx: x, my: y }; pad.changed = true;
    c.beginPath(); c.arc(x, y, 3, 0, 7); c.fill();
  } else if (e.type === 'pointermove' && pad.at) {
    for (const p of e.getCoalescedEvents?.() || [e]) { // a curve through the middles is smooth where straight lines would show corners
      const [x, y] = spot(p), a = pad.at, mx = (a.x + x) / 2, my = (a.y + y) / 2;
      c.beginPath(); c.moveTo(a.mx, a.my); c.quadraticCurveTo(a.x, a.y, mx, my); c.stroke();
      pad.at = { x, y, mx, my };
    }
  } else if (e.type !== 'pointermove' && pad.at) { // the curve stops half a step before the last point
    const a = pad.at;
    c.beginPath(); c.moveTo(a.mx, a.my); c.lineTo(a.x, a.y); c.stroke();
    pad.at = null;
  }
}
async function place(blob, scan) {
  let p;
  try { p = await createImageBitmap(blob); } catch { throw new Error('Слика не може да се отвори.'); }
  const { el } = pad, c = ink(), k = Math.min((el.width * 0.9) / p.width, (el.height * 0.9) / p.height, scan ? 9 : 1), w = p.width * k, h = p.height * k;
  c.clearRect(0, 0, el.width, el.height);
  if (scan) { c.fillStyle = '#fff'; c.fillRect(0, 0, el.width, el.height); }
  c.drawImage(p, (el.width - w) / 2, (el.height - h) / 2, w, h);
  if (!scan) return;
  // a photo of a signature on paper: what is as light as the paper disappears
  const x0 = Math.ceil((el.width - w) / 2), y0 = Math.ceil((el.height - h) / 2), d = c.getImageData(x0, y0, Math.floor(w), Math.floor(h)), light = new Uint8Array(d.data.length / 4), count = new Uint32Array(256);
  for (let i = 0; i < light.length; i++) { light[i] = 0.3 * d.data[i * 4] + 0.59 * d.data[i * 4 + 1] + 0.11 * d.data[i * 4 + 2]; count[light[i]]++; }
  let paper = 255; for (let n = 0; paper > 60 && (n += count[paper]) < light.length / 2;) paper--;
  for (let i = 0; i < light.length; i++) d.data[i * 4 + 3] = Math.max(0, Math.min(1, (paper * 0.85 - light[i]) / (paper * 0.35))) * 255;
  c.clearRect(0, 0, el.width, el.height); c.putImageData(d, x0, y0);
  pad.changed = true;
}
// only the part with ink, so the signature has the same size in every report
function signed() {
  const { el } = pad, { width: w, height: h } = el, d = ink().getImageData(0, 0, w, h).data;
  let x0 = w, y0 = h, x1 = -1, y1 = -1;
  for (let y = 0; y < h; y++) for (let x = 0; x < w; x++) if (d[(y * w + x) * 4 + 3] > 30) { x0 = Math.min(x0, x); x1 = Math.max(x1, x); y0 = Math.min(y0, y); y1 = Math.max(y1, y); }
  if (x1 < 0) return '';
  const out = Object.assign(document.createElement('canvas'), { width: x1 - x0 + 1, height: y1 - y0 + 1 });
  out.getContext('2d').drawImage(el, -x0, -y0);
  return out.toDataURL('image/png');
}
const account = {
  title: 'Налог', form: true, load: config,
  ready(root, { account: a }) {
    Object.assign(pad, { el: root.querySelector('#pad'), changed: false, at: null });
    for (const t of ['pointerdown', 'pointermove', 'pointerup', 'pointercancel']) pad.el.addEventListener(t, pen);
    root.querySelector('#slika').addEventListener('change', (e) => { const [f] = e.target.files, b = root.querySelector('[data-do="photo"]'); e.target.value = ''; if (f) act(b, () => place(f, true)); });
    if (a.signature) fetch('/api/signature').then((r) => r.blob()).then((b) => place(b)).catch(() => {});
  },
  do: {
    wipe: () => { ink().clearRect(0, 0, pad.el.width, pad.el.height); pad.changed = true; },
    photo: () => document.getElementById('slika').click(),
    login: (b) => act(b, async () => {
      if (val('pass').value !== val('again').value) throw new Error('Лозинке нису исте.');
      await api('account', { User: val('user').value, Password: val('pass').value, Old: val('old')?.value || '' });
      reload(true);
    }),
    logout: async (b) => { if (await act(b, () => api('logout', {}))) location.reload(); },
    save: (b) => act(b, async () => {
      await edit([{ path: ['account', 'name'], value: val('name').value.trim() }, ...state.locations.filter((l) => l.known).flatMap((l) => [
        { path: ['locations', l.id, 'isp', 'customer_number'], value: val(`number-${l.id}`).value.trim() || null }, { path: ['locations', l.id, 'town'], value: val(`town-${l.id}`).value.trim() || null }])]);
      if (pad.changed) { await api('signature', { PNG: signed() }); pad.changed = false; }
      await reload();
    }, 'Сачувано'),
  },
  view({ account: a }) {
    const list = state.locations.filter((l) => l.known);
    return html`${top1('Налог', html`<a class="btn" href="/izvoz">Извоз</a>`)}
<div class="cells"><section class="panel"><h2>Корисник</h2>
${field('ime', 'Име и презиме', html`<input class="input" id="ime" name="name" type="text" autocomplete="name" value="${a.name}">`)}
<p class="label">Име и кориснички број су они са рачуна или из уговора са провајдером. Уписују се у извештај.</p>
${list.length > 0 && table('t--form', [['Локација', 20], ['Провајдер', 24], ['Кориснички број', 28], ['Место потписа', 28]],
      list.map((l) => html`<tr><th scope="row">${l.name}</th><td>${l.ispName || l.org || '–'}</td><td>${input(`number-${l.id}`, `Кориснички број, ${l.name}`, a.places[l.id]?.number, '', 'measured')}</td><td>${input(`town-${l.id}`, `Место потписа, ${l.name}`, a.places[l.id]?.town, l.name)}</td></tr>`))}</section>
<section class="panel"><div class="head"><h2>Потпис</h2><div class="row"><button type="button" class="btn" data-do="wipe">Обриши</button><button type="button" class="btn" data-do="photo">Учитај слику</button><input type="file" id="slika" accept="image/*" hidden></div></div>
<canvas class="pad" id="pad" width="1200" height="400" role="img" aria-label="Поље за потпис"></canvas>
<p class="label">Потпиши се мишем или прстом, или учитај слику потписа на белом папиру.</p></section>
<section class="panel" data-says><div class="head"><h2>Пријава</h2>${state.account.exists && html`<button type="button" class="btn" data-do="logout">Одјави се</button>`}</div>
${field('ku', 'Корисничко име', html`<input class="input" id="ku" name="user" type="text" autocomplete="username" autocapitalize="none" value="${state.account.user}">`)}
${state.account.exists && field('ko', 'Садашња лозинка', html`<input class="input" id="ko" name="old" type="password" autocomplete="current-password">`)}
${field('kp', state.account.exists ? 'Нова лозинка' : 'Лозинка', html`<input class="input" id="kp" name="pass" type="password" autocomplete="new-password">`)}
${field('kd', 'Понови лозинку', html`<input class="input" id="kd" name="again" type="password" autocomplete="new-password">`)}
<div class="row"><button type="button" class="btn" data-do="login">${state.account.exists ? 'Промени' : 'Направи налог'}</button>${said()}</div>
<p class="label">${state.account.exists ? 'Рачунар се гаси са почетне стране тек кад то дозволиш на њему: Iris икона поред сата или ' : 'Док нема налога, Argus може да отвори свако у кућној мрежи. Налог је потребан за паљење и гашење рачунара; гашење се дозвољава на самом рачунару: Iris икона поред сата или '}${mono('iris power on')}.</p></section></div>`;
  },
};

const places = {
  title: 'Локације', form: true, load: config,
  do: { save: (b) => saving(b, () => state.locations.filter((l) => l.known).flatMap((l) => [{ path: ['locations', l.id, 'name'], value: val(`loc-${l.id}`).value.trim() || l.id }, { path: ['locations', l.id, 'isp', 'name'], value: val(`isp-${l.id}`).value.trim() || 'auto' }])) },
  view() {
    const list = state.locations.filter((l) => l.known);
    if (!list.length) return html`${top1('Локације', '', '')}${empty('Још нема локација', 'Кад се неки уређај јави са нове мреже, овде изнад се појави поље за њен назив.')}`;
    return html`${top1('Локације')}<section class="panel" aria-label="Локације">${table('t--form', [['Рутер, MAC', 20], ['Назив', 22], ['Провајдер', 28], ['Мрежа', 14], ['Пинг ка', 16]],
      list.map((l) => html`<tr><th scope="row" class="measured">${l.routers.join(' ')}</th><td>${input(`loc-${l.id}`, `Назив, ${l.id}`, l.name)}</td><td>${input(`isp-${l.id}`, `Провајдер, ${l.name}`, l.ispName, l.org)}</td><td class="measured">${l.asn || '–'}</td><td class="measured">${l.ispPing || l.hop || '–'}</td></tr>`))}</section>`;
  },
};

const targetRow = (t = {}) => html`<tr data-target><td>${input('t-name', 'Назив циља', t.name)}</td><td>${input('t-ping', 'Адреса циља', t.ping, '1.1.1.1', 'measured')}</td><td><input class="check" type="radio" name="t-home" aria-label="На почетној"${t.home ? html` checked` : ''}></td><td class="num"><button type="button" class="btn" data-do="drop">Уклони</button></td></tr>`;
const targets = {
  title: 'Циљеви', form: true, load: config,
  do: {
    add: () => { document.querySelector('#body tbody').insertAdjacentHTML('beforeend', targetRow().s); label(document.getElementById('body')); document.querySelector('#body [data-target]:last-child input').focus(); },
    drop: (b) => b.closest('tr').remove(),
    save: (b) => saving(b, () => [{ path: ['targets'], value: [...document.querySelectorAll('[data-target]')].map((r) => { const x = { name: r.querySelector('[name="t-name"]').value.trim(), ping: r.querySelector('[name="t-ping"]').value.trim() }; if (r.querySelector('[type="radio"]').checked) x.home = true; return x; }) }]),
  },
  view: () => html`${top1('Циљеви', html`<button type="button" class="btn" data-do="add">Додај циљ</button>`)}
<section class="panel" aria-label="Циљеви">${table('t--form', [['Циљ', 34], ['Адреса', 34], ['На почетној', 18], ['', 14, 1]],
    html`<tr><th scope="row">Рутер</th><td>према локацији</td><td></td><td></td></tr><tr><th scope="row">Провајдер</th><td>према локацији</td><td></td><td></td></tr>${state.targets.map(targetRow)}`)}</section>`,
};

const KINDS = [['no_internet', 'Нема интернета'], ['packet_loss', 'Губитак пакета'], ['new_device', 'Нов уређај'], ['speedtest_manual', 'Speedtest, ручно покренут'], ['speedtest_scheduled', 'Speedtest, по распореду'], ['speedtest_failed', 'Speedtest није успео'], ['device_offline', 'Уређај се не јавља']];
// what the Gotify app for Android does at each priority
const loud = (p) => (p === '' || !(p >= 0 && p <= 10) ? '' : p < 1 ? 'без обавештења' : p < 4 ? 'без звука' : p < 8 ? 'звук' : 'звук и вибрација');
const alerts = {
  title: 'Обавештења', form: true, load: config,
  input(el) { if (el.name.startsWith('level-')) el.closest('tr').querySelector('[data-loud]').textContent = loud(el.value); },
  do: {
    save: (b) => act(b, async () => {
      const ops = [{ path: ['alerts', 'gotify_url'], value: val('url').value.trim() }, { path: ['alerts', 'cooldown_minutes'], value: number('gap') }];
      for (const [k] of KINDS) ops.push({ path: ['alerts', 'messages', k, 'enabled'], value: val(`on-${k}`).checked }, { path: ['alerts', 'messages', k, 'priority'], value: number(`level-${k}`) });
      ops.push({ path: ['alerts', 'messages', 'packet_loss', 'above_percent'], value: number('above') });
      await edit(ops);
      if (val('token').value) { await api('gotify/token', { Token: val('token').value.trim() }); val('token').value = ''; val('token').placeholder = 'уписан'; }
      await reload();
      document.querySelector('[data-do="test"]').disabled = !state.gotify.ready;
    }, 'Сачувано'),
    test: (b) => act(b, () => api('gotify/test', {}), 'Послато'),
  },
  view: ({ alerts: a }) => html`${top1('Обавештења', html`<button type="button" class="btn" data-do="test"${state.gotify.ready ? '' : html` disabled`}>Пошаљи пробно</button>`)}
<div class="cells"><section class="panel"><h2>Gotify</h2>
${field('gu', 'Адреса', html`<input class="input" id="gu" name="url" type="url" autocomplete="off" placeholder="https://" value="${a.url}">`)}
${field('gt', 'Токен', html`<input class="input" id="gt" name="token" type="password" autocomplete="off" placeholder="${state.gotify.token ? 'уписан' : ''}">`)}
${field('ra', 'Најчешће на сваких', unit('gap', 'Најчешће на сваких', a.cooldown, 'мин'))}</section>
<section class="panel"><h2>Поруке</h2>${table('t--form', [['Порука', 29], ['Укључена', 14], ['Преко', 19], ['Јачина', 16], ['На телефону', 22]],
    KINDS.map(([k, name]) => { const m = a.messages[k]; return html`<tr><th scope="row">${name}</th><td>${check(`on-${k}`, `Укључена, ${name}`, m.enabled)}</td><td>${k === 'packet_loss' && unit('above', 'Губитак преко', num(m.above, m.above % 1 ? 1 : 0), '%')}</td><td><input class="input measured level" name="level-${k}" type="number" min="0" max="10" aria-label="Јачина од 0 до 10, ${name}" value="${m.priority}"></td><td data-loud>${loud(m.priority)}</td></tr>`; }))}</section></div>`,
};

const planOps = (path, id) => {
  const start = val(`start-${id}`).value.trim();
  return [['enabled', val(`on-${id}`).checked], ['every_hours', number(`every-${id}`)], ['start_at', start], ['skip_during_gamemode', val(`skip-${id}`).checked]].map(([k, value]) => ({ path: [...path, k], value }));
};
const schedule = {
  title: 'Speedtest, подешавања', form: true, load: config,
  do: {
    mode: (b) => { for (const x of b.parentNode.children) x.setAttribute('aria-pressed', x === b); document.querySelectorAll('[data-mode]').forEach((x) => { x.hidden = x.dataset.mode !== b.dataset.value; }); },
    save: (b) => act(b, async () => {
      const each = document.querySelector('[data-do="mode"][aria-pressed="true"]').dataset.value === 'per_device';
      await edit([{ path: ['speedtest', 'schedule'], value: each ? 'per_device' : 'together' }, ...(each ? state.devices.flatMap((d) => planOps(['speedtest', 'per_device', d.id], d.id)) : planOps(['speedtest', 'together'], 'all'))]);
      await reload(true);
    }, 'Сачувано'),
  },
  view({ speedtest: s }) {
    const rows = (list) => table('t--form', [['Уређај', 20], ['Укључен', 12], ['На сваких', 18], ['Почетак', 16], ['Прескочи током Gamemode-а', 20], ['Следеће', 14, 1]],
      list.map(([id, name, p]) => html`<tr><th scope="row">${name}</th><td>${check(`on-${id}`, 'Укључен', p.enabled)}</td><td>${unit(`every-${id}`, 'На сваких, у сатима', num(p.every, p.every % 1 ? 1 : 0), 'h')}</td><td><input class="input measured clock" name="start-${id}" type="text" inputmode="numeric" maxlength="5" aria-label="Почетак" value="${p.start}"></td><td>${check(`skip-${id}`, 'Прескочи током Gamemode-а', p.skip)}</td><td class="num">${p.next ? when(p.next) : '–'}</td></tr>`));
    return html`${top1('Speedtest')}<section class="panel" aria-label="Распоред">
<div class="seg" role="group" aria-label="Распоред">${[['together', 'Заједно'], ['per_device', 'Посебно']].map(([v, n]) => html`<button type="button" data-do="mode" data-value="${v}" aria-pressed="${(v === 'per_device') === s.perDevice}">${n}</button>`)}</div>
<div data-mode="together"${s.perDevice ? html` hidden` : ''}>${rows([['all', 'Сви уређаји', s.together]])}</div>
<div data-mode="per_device"${s.perDevice ? '' : html` hidden`}>${rows(state.devices.map((d) => [d.id, who(d.id), s.devices[d.id]]))}</div>
<p class="label">Мери се ${VIA()}. На истој локацији уређаји мере један за другим.</p></section>`;
  },
};

const gamemode = {
  title: 'Gamemode', form: true, load: config,
  do: { save: (b) => saving(b, () => [{ path: ['gamemode', 'programs'], value: val('programs').value.split('\n').map((x) => x.trim()).filter(Boolean) }]) },
  view: ({ programs }) => html`${top1('Gamemode')}
<div class="cells"><section class="panel"><p>Док траје, Iris мери само пинг и губитак: без Speedtest-а и ажурирања, са што мање ресурса.</p>
${field('pr', 'Укључује се кад ради', html`<textarea class="input measured lines" id="pr" name="programs" spellcheck="false">${programs.join('\n')}</textarea>`)}
<p class="label">Један програм по реду. Ручно се укључује на Iris икони поред сата или са ${mono('iris gamemode on')}.</p></section>
<section class="panel"><h2>Сада</h2>${table('', [['Уређај', 60], ['Gamemode', 40]], state.devices.filter((d) => !d.argus).map((d) => html`<tr><th scope="row">${who(d.id)}</th><td>${!d.online ? 'не јавља се' : d.game ? 'укључен' : 'искључен'}</td></tr>`))}</section></div>`,
};

const updates = {
  title: 'Ажурирање', form: true, load: config,
  input: (el) => act(el, () => edit([{ path: ['updates', el.name], value: el.checked }]), 'Сачувано'),
  do: {
    check: async (b) => { if (await act(b, () => api('update', { What: 'check' }))) reload(true); },
    argus: async (b) => {
      if (!await act(b, () => api('update', { What: 'argus' }))) return;
      b.disabled = true; say(b, 'Argus се поново покреће…');
      const old = state.version, t = setInterval(async () => { try { if ((await api('state')).version !== old) { clearInterval(t); location.reload(); } } catch { /* still starting */ } }, 2000);
    },
    iris: async (b) => { if (await act(b, () => api('update', { What: 'iris', Dev: b.dataset.dev }))) { b.disabled = true; b.textContent = 'Ажурирам…'; setTimeout(() => reload(true), 45e3); } },
  },
  view(c) {
    const u = state.update, dev0 = state.version === 'dev';
    const now = u.newer ? `Доступна је ${u.latest}.` : u.problem ? `${u.problem[0].toUpperCase()}${u.problem.slice(1)}.` : u.checked ? 'Најновија верзија.' : 'Још није проверено.';
    return html`<div data-says class="stack"><div class="head"><h1>Ажурирање</h1><span class="said" role="status"></span></div>
<div class="cells"><section class="panel"><div class="head"><h2>Argus ${mono(state.version)}</h2><div class="row"><button type="button" class="btn" data-do="check"${dev0 ? html` disabled` : ''}>Провери</button>${u.newer && html`<button type="button" class="btn btn--primary" data-do="argus">Ажурирај</button>`}</div></div>
<p>${now}${u.checked ? html` <span class="label">Проверено ${when(u.checked)}.</span>` : ''}</p>${u.bad && html`<p class="bad">Верзија ${u.bad} није могла да се покрене, па је враћена претходна.</p>`}
${field('ua', 'Ажурирај сам', html`<input class="check" id="ua" name="argus_auto" type="checkbox"${c.autoArgus ? html` checked` : ''}>`)}</section>
<section class="panel"><h2>Iris</h2>${table('t--form', [['Уређај', 40], ['Верзија', 30], ['', 30, 1]], state.devices.filter((d) => !d.argus).map((d) => html`<tr><th scope="row">${who(d.id)}</th><td class="measured">${d.version || '–'}</td><td class="num">${!d.outdated ? 'најновија' : !d.online ? 'чим се јави' : d.game ? 'после Gamemode-а' : html`<button type="button" class="btn" data-do="iris" data-dev="${d.id}">Ажурирај на ${state.version}</button>`}</td></tr>`))}
${field('ui', 'Ажурирај сам', html`<input class="check" id="ui" name="iris_auto" type="checkbox"${c.autoIris ? html` checked` : ''}>`)}<p class="label">Iris добија нову верзију од Argus-а.</p></section></div></div>`;
  },
};

// ---------- clearing what was measured; devices, places and settings stay ----------
const chosen = () => {
  if (val('what').value !== 'span') return { From: 0, To: 0 };
  const [From, To] = ['from', 'to'].map((n) => (val(n).value ? Math.floor(new Date(val(n).value).getTime() / 1000) : NaN));
  if (!(From >= 0 && To >= 0)) throw new Error('Изабери почетак и крај.');
  return { From, To };
};
const clearing = {
  title: 'Мерења', form: true, load: async () => ({ d: await api('data', { From: 0, To: 0 }) }),
  async input() {
    const box = document.getElementById('found');
    document.getElementById('span').hidden = val('what').value !== 'span';
    clearing.calm();
    try { box.innerHTML = clearing.found(await api('data', chosen())).s; } catch (e) { box.innerHTML = html`<p class="label">${e.message}</p>`.s; }
    label(box);
  },
  calm() { const b = document.querySelector('#body [data-do="wipe"]'); delete b.dataset.sure; b.textContent = 'Обриши'; },
  do: {
    wipe: async (b) => {
      if (!b.dataset.sure) { b.dataset.sure = 1; b.textContent = 'Обриши заувек?'; setTimeout(() => { if (b.dataset.sure) clearing.calm(); }, 5000); return; }
      const done = await act(b, () => api('data/wipe', chosen()), 'Обрисано');
      clearing.calm();
      if (done) { await reload(); clearing.input(); }
    },
  },
  found: (d) => (d.first || d.events || d.speeds ? table('', [['Подаци', 50], ['Вредност', 50]], [['Прво мерење', d.first ? when(d.first) : '–'], ['Последње', d.first ? when(d.last) : '–'], ['Догађаја', d.events], ['Speedtest-ова', d.speeds], ['Величина целе базе', `${num(d.size / 1048576, 1)} MB`]].map(([k, v]) => html`<tr><th scope="row">${k}</th><td class="measured">${v}</td></tr>`)) : html`<p>Нема мерења.</p>`),
  view: ({ d }) => html`${top1('Мерења', '', html`<button type="button" class="btn" data-do="wipe">Обриши</button>`)}
<div class="cells"><section class="panel"><h2>Шта се брише</h2>
${field('wh', 'Мерења', html`<select class="input" id="wh" name="what">${option('all', 'Сва')}${option('span', 'Само из периода')}</select>`)}
<div id="span" class="stack stack--sm" hidden>${field('wf', 'Од', html`<input class="input" id="wf" name="from" type="datetime-local">`)}${field('wt', 'До', html`<input class="input" id="wt" name="to" type="datetime-local">`)}</div>
<p class="label">Брише пинг, губитак, догађаје, Speedtest и саобраћај свих уређаја. Уређаји, локације, подешавања, налог и потпис остају. Обрисано не може да се врати.</p></section>
<section class="panel"><h2>Обухваћено</h2><div id="found">${clearing.found(d)}</div></section></div>`,
};

let cfgOld = '';
const configFile = {
  title: 'config.json', form: true,
  load: async () => { const c = await config(); cfgOld = c.text; return c; },
  do: { save: (b) => act(b, async () => {
    const el = document.getElementById('cfg');
    try { const c = await api('config', { Text: el.value, Old: cfgOld }, 'PUT'); cfgOld = c.text; await reload(); } catch (e) {
      if (!e.line) throw e;
      const lines = el.value.split('\n'), at = lines.slice(0, e.line - 1).join('\n').length + (e.line > 1 ? 1 : 0);
      el.focus(); el.setSelectionRange(at, at + (lines[e.line - 1] || '').length); el.scrollTop = Math.max(0, (e.line - 5) * parseFloat(getComputedStyle(el).lineHeight));
      throw e;
    }
  }, 'Сачувано') },
  view: (c) => html`${top1('config.json', html`<button type="button" class="btn" data-do="copy" data-from="cfg">Копирај</button>`)}
<section class="panel" aria-label="Садржај датотеке"><span class="measured label">${c.path}</span><textarea class="input code" id="cfg" rows="${Math.min(60, c.text.split('\n').length + 1)}" spellcheck="false" aria-label="config.json">${c.text}</textarea></section>`,
};

// ---------- adding a device: the code is the date and time, so the new machine still has to be confirmed here ----------
let code = null, watching = 0;
const step = (title, body) => html`<li><h2>${title}</h2><div class="row">${body}</div></li>`;
const add = {
  title: 'Додај уређај', form: true, load: async () => { code = null; clearInterval(watching); return {}; },
  do: {
    make: (b) => act(b, async () => {
      code = await api('enroll', { Name: document.getElementById('nz').value });
      add.command();
      add.wait();
    }),
    accept: (b) => act(b, async () => { await api('enroll/confirm', { Code: code.code, OK: true }); clearInterval(watching); await reload(); document.getElementById('ok').innerHTML = html`<p role="status">Додат. Први подаци стижу за неколико секунди.</p><a class="btn" href="/">Почетна</a>`.s; }),
    deny: (b) => act(b, async () => { await api('enroll/confirm', { Code: code.code, OK: false }); clearInterval(watching); go('/dodaj', true); }),
    system: (b) => { for (const x of b.parentNode.children) x.setAttribute('aria-pressed', x === b); add.command(); },
  },
  // one line that downloads, installs and connects; the manual way stays below it
  command() {
    const sys = document.querySelector('#body [data-system][aria-pressed="true"]').dataset, box = document.getElementById('cmd');
    box.innerHTML = !code ? html`<p class="label">Прво упиши назив.</p>`.s : html`<div class="row"><code class="cmd" id="kom">${code.install[sys.system]}</code><button type="button" class="btn" data-do="copy" data-from="kom">Копирај</button></div>
<p class="label">Покрени је ${sys.system === 'windows' ? 'у PowerShell-у' : 'у терминалу'} новог уређаја. Сама преузима, инсталира и повезује Iris.</p>
<details class="hand"><summary>Ручно</summary><div class="stack stack--sm"><div class="row"><a class="btn" href="/iris/${sys.file}" download>Преузми</a><span class="label measured">${sys.file}</span></div><div class="row"><code class="cmd" id="rucno">${code.command}</code><button type="button" class="btn" data-do="copy" data-from="rucno">Копирај</button></div></div></details>`.s;
  },
  wait() {
    const box = () => document.getElementById('ok');
    clearInterval(watching);
    box().innerHTML = html`<p class="label" role="status">Чекам уређај…</p>`.s;
    watching = setInterval(async () => {
      if (!box()) { clearInterval(watching); return; }
      const s = await api(`enroll?code=${code.code}`).catch(() => null);
      if (!s || !box()) return;
      if (s.state === 'waiting') { clearInterval(watching); box().innerHTML = html`<p class="measured">${s.host}, ${s.ip}</p><button type="button" class="btn btn--primary" data-do="accept">Потврди</button><button type="button" class="btn" data-do="deny">Одбиј</button>`.s; }
      if (s.state === 'expired') { clearInterval(watching); box().innerHTML = html`<p class="label" role="status">Команда је истекла. Направи нову.</p>`.s; }
    }, 2000);
  },
  view: () => html`<div class="head"><h1>Додај уређај</h1><a class="btn" href="/podesavanja/uredjaji">Назад</a></div>
<section class="panel" aria-label="Кораци" data-says><ol class="steps">
${step('Tailscale', html`<p>Обавезан, укључен на новом уређају.</p>`)}
${step('Argus сервер', state.server ? html`<code class="cmd" id="adr">${state.server}</code><button type="button" class="btn" data-do="copy" data-from="adr">Копирај</button>` : html`<p class="bad">Tailscale није укључен на рачунару где ради Argus.</p>`)}
${step('Систем', html`<div class="seg" role="group" aria-label="Систем">${[['windows', 'iris-setup.exe', 'Windows'], ['linux', 'iris-linux.tar.gz', 'Linux']].map(([s, f, n], i) => html`<button type="button" data-do="system" data-system="${s}" data-file="${f}" aria-pressed="${!i}">${n}</button>`)}</div>`)}
${step(html`<label for="nz">Назив</label>`, html`<input class="input" id="nz" name="device-name" type="text" autocomplete="off"><button type="button" class="btn btn--primary" data-do="make"${state.server ? '' : html` disabled`}>Направи команду</button>`)}
${step('Команда', html`<div class="stack stack--sm" id="cmd"><p class="label">Прво упиши назив.</p></div>`)}
${step('Потврда', html`<div class="row" id="ok"><p class="label">Нови уређај се потврђује овде.</p></div>`)}
</ol>${said()}</section>`,
};

// ---------- about ----------
const about = {
  title: 'О Panoptikon-у', load: async () => ({}),
  view: () => html`<header class="head about-top"><div class="lockup">${LOGO}<div><h1>Panoptikon</h1><p lang="en">It never sleeps, the Panoptikon. It is watching, watching.</p></div></div><span class="label measured">${state.version}</span></header>
<div class="cells"><section class="panel"><h2>О систему</h2><p>Panoptikon непрекидно прати квалитет интернет везе на свим повезаним уређајима. Сваке секунде мери пинг и губитак пакета, редовно проверава брзину и бележи сваки прекид. За сваки проблем показује где је настао: у кућној мрежи, код провајдера или даље на интернету. Из прикупљених мерења саставља извештај који се може приложити уз пријаву провајдеру.</p></section>
<section class="panel"><h2>Порекло имена</h2><dl class="names">
<dt>Panoptikon</dt><dd>Паноптикон је грађевина коју је крајем 18. века замислио енглески филозоф Џереми Бентам: из средишње куле могу се надзирати све просторије. Назив потиче од грчких речи <span lang="grc">πᾶν</span>, „све“, и <span lang="grc">ὀπτικός</span>, „који се тиче вида“.</dd>
<dt>Argus</dt><dd>Аргус Паноптес, „свевидећи“, био је стооки див из грчке митологије. Док су једне очи спавале, друге су остајале отворене. Његово име носи сервер, који прикупља, чува и приказује сва мерења.</dd>
<dt>Iris</dt><dd>Ирида је богиња дуге и гласница олимпских богова. Њено име носи клијент, програм који ради на сваком уређају и своја мерења доставља Аргусу.</dd></dl></section>
<section class="panel"><h2>Аутор</h2><div class="author"><img src="/crnobog69.jpg" alt="" width="64" height="64"><div><p><a href="https://github.com/crnobog69" target="_blank" rel="noopener">crnobog69</a></p><p class="label">власник CRNBG, <a href="https://crnbg.org" target="_blank" rel="noopener">crnbg.org</a></p></div></div>
<p><a href="https://github.com/crnobog69/panoptikon" target="_blank" rel="noopener">Изворни код на GitHub-у</a></p></section></div>`,
};

export const settings = [['/podesavanja/nalog', 'Налог'], ['/podesavanja/uredjaji', 'Уређаји'], ['/podesavanja/lokacije', 'Локације'], ['/podesavanja/ciljevi', 'Циљеви'], ['/podesavanja/obavestenja', 'Обавештења'], ['/podesavanja/speedtest', 'Speedtest'], ['/podesavanja/gamemode', 'Gamemode'], ['/podesavanja/merenja', 'Мерења'], ['/podesavanja/azuriranje', 'Ажурирање'], ['/podesavanja/config', 'config.json']];
export const pages = {
  '/': home, '/ping': ping, '/dogadjaji': events, '/speedtest': speedtest, '/saobracaj': traffic, '/izvoz': exporting, '/dodaj': add, '/o-panoptikonu': about,
  '/podesavanja/nalog': account, '/podesavanja/uredjaji': devices, '/podesavanja/lokacije': places, '/podesavanja/ciljevi': targets, '/podesavanja/obavestenja': alerts, '/podesavanja/speedtest': schedule, '/podesavanja/gamemode': gamemode, '/podesavanja/merenja': clearing, '/podesavanja/azuriranje': updates, '/podesavanja/config': configFile,
};
