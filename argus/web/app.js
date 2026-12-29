// The page around the pages: menu, notices, refreshing, charts and the pieces they share.
import { pages, settings } from './pages.js';

export const NB = '\u00a0';

// ---------- html: every value put into a template is escaped unless it is html itself ----------
class Html { constructor(s) { this.s = s; } toString() { return this.s; } }
const esc = (v) => String(v).replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' })[c]);
const put = (v) => (v == null || v === false ? '' : Array.isArray(v) ? v.map(put).join('') : v instanceof Html ? v.s : esc(v));
export const html = (t, ...v) => new Html(t.reduce((a, s, i) => a + put(v[i - 1]) + s));
const raw = (s) => new Html(s);

// a message that starts with a name from config.json keeps it as it is written there
export const sentence = (s) => (/^[a-z]/.test(s) ? s : s[0].toUpperCase() + s.slice(1)) + (/[.!?…]$/.test(s) ? '' : '.');

// ---------- numbers and times ----------
export const num = (v, d = 1) => v.toFixed(d).replace('.', ',');
const two = (n) => String(n).padStart(2, '0');
const DAYS = ['недеља', 'понедељак', 'уторак', 'среда', 'четвртак', 'петак', 'субота'];
const day0 = (d) => new Date(d.getFullYear(), d.getMonth(), d.getDate());
export const clock = (t) => { const d = new Date(t * 1000); return `${two(d.getHours())}:${two(d.getMinutes())}`; };
export const date = (t) => { const d = new Date(t * 1000); return `${two(d.getDate())}.${two(d.getMonth() + 1)}.${d.getFullYear()}.`; };
export const isoDay = (d) => `${d.getFullYear()}-${two(d.getMonth() + 1)}-${two(d.getDate())}`;
export function dayName(t) {
  const n = Math.round((day0(new Date()) - day0(new Date(t * 1000))) / 864e5);
  return n === 0 ? 'данас' : n === 1 ? 'јуче' : n > 1 && n < 7 ? DAYS[new Date(t * 1000).getDay()] : date(t);
}
export const when = (t) => (dayName(t) === 'данас' ? clock(t) : `${dayName(t)} ${clock(t)}`);
export function span(s) {
  if (s < 60) return `${s}${NB}с`;
  const m = Math.round(s / 60);
  return m < 60 ? `${m}${NB}мин` : m < 2880 ? `${Math.floor(m / 60)}${NB}h${m % 60 ? ` ${m % 60}${NB}мин` : ''}` : `${Math.round(m / 1440)}${NB}дана`;
}

// ---------- talking to Argus ----------
export async function api(path, body, method = 'POST') {
  let r;
  try {
    r = await fetch(`/api/${path}`, body === undefined ? {} : { method, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
  } catch { throw new Error('Argus се не јавља.'); }
  const out = await r.json().catch(() => ({}));
  if (!r.ok) throw Object.assign(new Error(out.error || `Argus је вратио ${r.status}.`), { line: out.line, status: r.status });
  return out;
}
export const edit = (ops) => api('config/edit', ops);

export let state = { devices: [], locations: [], targets: [], waiting: [], update: {}, gotify: {} };
export const dev = (id) => state.devices.find((d) => d.id === id) || { id, name: id, color: 'blue' };
export const nameOf = (d) => d.name || d.id;
// a countdown runs by itself between two answers from Argus; the clock of this computer does not matter
const leftOf = (d) => Math.max(0, Math.ceil((d.powerEnd - performance.now()) / 1000));
const busy = (d) => ['waiting', 'stopping', 'cancelling', 'going', 'waking'].includes(d.power);
export const COUNT = 60, WAKE = 180;
export function tick() {
  for (const el of document.querySelectorAll('[data-left]')) {
    const d = dev(el.dataset.left), n = leftOf(d), up = WAKE - n;
    if (el.dataset.as === 'ring') el.style.strokeDashoffset = 1 - Math.min(1, n / COUNT);
    else el.textContent = d.power === 'waking' ? `${Math.floor(up / 60)}:${two(up % 60)}` : n;
  }
}
const COLORS = { blue: '--color-cool', amber: '--color-accent', violet: '--color-dev-3', pink: '--color-dev-4', teal: '--color-dev-5' };
export const color = (id) => COLORS[dev(id).color] || '--color-cool';

// ---------- shared pieces ----------
export const who = (id) => html`<span class="who"><span class="key key--${dev(id).color}" aria-hidden="true"></span>${nameOf(dev(id))}</span>`;
export const fig = (label, value, unit, foot, href) => {
  const inner = html`<span class="label">${label}</span><span class="v">${value}${unit && html`<span class="u">${unit}</span>`}</span>${foot && html`<span class="f">${foot}</span>`}`;
  return href ? html`<a class="fig" href="${href}">${inner}</a>` : html`<div class="fig">${inner}</div>`;
};
export const okIcon = (s = 24) => raw(`<svg width="${s}" height="${s}" viewBox="0 0 20 20" aria-hidden="true" style="flex-shrink: 0; fill: none; stroke: var(--color-ok); stroke-width: 1.6; stroke-linecap: round; stroke-linejoin: round"><circle cx="10" cy="10" r="8"></circle><polyline points="6.5,10.2 9,12.6 13.6,7.6"></polyline></svg>`);
export const errIcon = (s = 20) => raw(`<svg width="${s}" height="${s}" viewBox="0 0 20 20" aria-hidden="true" style="flex-shrink: 0; fill: none; stroke: var(--color-bad); stroke-width: 1.6; stroke-linecap: round"><circle cx="10" cy="10" r="8"></circle><line x1="10" y1="5.5" x2="10" y2="11"></line><line x1="10" y1="14" x2="10" y2="14.2"></line></svg>`);
export const seg = (label, key, items, now) => html`<div class="seg" role="group" aria-label="${label}">${items.map(([v, name]) => html`<button type="button" data-set="${key}" data-value="${v}" data-focus="${key}-${v}" aria-pressed="${v === now}">${name}</button>`)}</div>`;
export const RANGES = [['h1', `1${NB}h`], ['h6', `6${NB}h`], ['h24', `24${NB}h`], ['d7', `7${NB}дана`]];
export const legend = (devs, games) => html`<ul class="legend">${devs.map((d) => html`<li>${who(d)}</li>`)}${games > 0 && html`<li><span class="key key--band" aria-hidden="true"></span>Gamemode</li>`}<li><span class="key key--loss" aria-hidden="true"></span>губитак</li></ul>`;
export const table = (cls, head, rows) => html`<div class="scroll-x"><table class="t ${cls}"><thead><tr>${head.map(([t, w, n]) => html`<th scope="col"${n ? raw(' class="num"') : ''} style="width: ${w}%">${t}</th>`)}</tr></thead><tbody>${rows}</tbody></table></div>`;

// ---------- charts ----------
const CW = 1000, H = 200;
const charts = new Map();
let chartNo = 0;
const steps = [4, 8, 20, 40, 80, 120, 200, 400, 600, 800, 1000, 2000, 4000, 10000];
export const top = (values, least) => { const m = Math.max(least, ...values.filter((v) => v != null)); return steps.find((s) => s >= m) || m; };

function path(vals, max) {
  const x = (i) => ((i + 0.5) * CW) / vals.length, y = (v) => Math.max(2, Math.min(H - 2, H - (v / max) * H));
  let d = '';
  vals.forEach((v, i) => {
    if (v == null) return;
    const on = vals[i - 1] != null;
    d += `${on ? 'L' : 'M'}${x(i).toFixed(1)} ${y(v).toFixed(1)}`;
    if (!on && vals[i + 1] == null) d += 'h0.01'; // a single value still shows, as a dot
  });
  return d;
}
const line = (vals, max, c) => `<path d="${path(vals, max)}" vector-effect="non-scaling-stroke" style="fill: none; stroke: var(${c}); stroke-width: 1.75; stroke-linejoin: round; stroke-linecap: round"></path>`;

function ticksX(from, to) {
  const len = to - from, step = [60, 120, 300, 600, 1800, 3600, 7200, 14400, 21600, 86400, 172800].find((s) => len / s <= 8) || 604800, out = [];
  const d = new Date(from * 1000);
  if (step >= 3600) { d.setMinutes(0, 0, 0); if (step >= 86400) d.setHours(0); else d.setHours(Math.floor(d.getHours() / (step / 3600)) * (step / 3600)); } else d.setTime(Math.floor(d / 1000 / step) * step * 1000);
  while (d / 1000 <= to) {
    const p = (d / 1000 - from) / len;
    if (p > 0.02 && p < 0.98) out.push([p, step >= 86400 ? DAYS[d.getDay()].slice(0, 3) : clock(d / 1000)]);
    if (step >= 86400) d.setDate(d.getDate() + step / 86400); else if (step >= 3600) d.setHours(d.getHours() + step / 3600); else d.setTime(+d + step * 1000);
  }
  return out;
}

// chart: {from, step, n, lines: [{dev, ping, loss}], games}. opt.series replaces the pings.
// each value as a dot of its own, for measurements that are hours apart
const dots = (v, max, c) => `<path d="${v.map((x, i) => (x == null ? '' : `M${(((i + 0.5) / v.length) * CW).toFixed(1)} ${(H - (x / max) * H).toFixed(1)}h0`)).join('')}" vector-effect="non-scaling-stroke" style="fill: none; stroke: var(${c}); stroke-width: 6; stroke-linecap: round"></path>`;
export function plot(c, opt) {
  const { h = 150, unit = 'ms', least = 40, tracks = true, labels = true, aria, digits = 1 } = opt;
  const to = c.from + c.step * c.n, series = opt.series || c.lines.map((l) => ({ name: nameOf(dev(l.dev)), color: color(l.dev), values: l.ping, loss: l.loss }));
  const max = top(series.flatMap((s) => s.values), least), ys = (max === 120 ? [120, 80, 40, 0] : [max, max / 2, 0]);
  const pct = (t) => (((t - c.from) / (to - c.from)) * CW);
  const bands = (c.games || []).map(([a, b]) => { const x0 = Math.max(0, pct(a)), x1 = Math.min(CW, pct(b)); return `<rect x="${x0.toFixed(1)}" y="0" width="${Math.max(1, x1 - x0).toFixed(1)}" height="${H}" style="fill: var(--color-paper)"></rect>`; }).join('');
  const grid = ys.map((v) => { const y = Math.max(0.5, Math.min(H - 0.5, H - (v / max) * H)); return `<line x1="0" x2="${CW}" y1="${y}" y2="${y}" vector-effect="non-scaling-stroke" style="stroke: var(--color-rule); stroke-width: 1"></line>`; }).join('');
  const id = `c${++chartNo}`;
  charts.set(id, { from: c.from, step: c.step, n: c.n, series, unit, digits });
  return html`<div class="plot" data-chart="${id}"><div class="axis axis--y" aria-hidden="true" style="--h: ${h}px">${ys.map((v, i) => html`<span style="top: ${100 - (v / max) * 100}%">${num(v, v % 1 ? 1 : 0)}${i === 0 && unit === 'ms' ? `${NB}ms` : ''}</span>`)}</div>
<svg data-main viewBox="0 0 ${CW} ${H}" preserveAspectRatio="none" style="--h: ${h}px" role="img" aria-label="${aria}">${raw(bands + grid + series.map((s) => line(s.values, max, s.color) + (s.real ? dots(s.real, max, s.color) : '')).join(''))}</svg>
${tracks && series.map((s) => track(s))}
${labels && html`<span></span><div class="axis axis--x" aria-hidden="true">${ticksX(c.from, to).map(([p, l]) => html`<span style="left: ${(p * 100).toFixed(2)}%">${l}</span>`)}</div>`}</div>`;
}

// one row of loss: a ground where the device was measuring, red where packets went missing
function track(s) {
  const w = CW / s.loss.length; let out = '', from = null;
  s.loss.forEach((v, i) => {
    if (v != null && from == null) from = i;
    const end = v == null ? i : i === s.loss.length - 1 ? i + 1 : null;
    if (from != null && end != null) { out += `<rect x="${(from * w).toFixed(1)}" y="0" width="${((end - from) * w).toFixed(1)}" height="14" style="fill: var(--color-paper)"></rect>`; from = null; }
  });
  s.loss.forEach((v, i) => { if (v > 0) out += `<rect x="${(i * w).toFixed(1)}" y="0" width="${Math.max(3, w - 0.5).toFixed(1)}" height="14" style="fill: var(--color-bad); fill-opacity: ${v < 2 ? 0.45 : 1}"></rect>`; });
  return html`<span class="track-name">${s.name}</span><svg viewBox="0 0 ${CW} 14" preserveAspectRatio="none" style="height: 14px" role="img" aria-label="Губитак, ${s.name}">${raw(out)}</svg>`;
}

const tip = Object.assign(document.createElement('div'), { className: 'tip', hidden: true });
const cross = Object.assign(document.createElement('div'), { className: 'cross' });
let hovering = false;
function hover(e) {
  const box = e.target.closest?.('[data-chart]'), c = box && charts.get(box.dataset.chart);
  const r = c && box.querySelector('[data-main]').getBoundingClientRect(), p = r && (e.clientX - r.left) / r.width;
  if (!c || p < 0 || p >= 1) { tip.hidden = true; cross.remove(); hovering = false; return; }
  hovering = true;
  const i = Math.floor(p * c.n), t = c.from + i * c.step, B = box.getBoundingClientRect();
  const seen = (s) => (s.real || s.values)[i], rows = c.series.filter((s) => seen(s) != null || s.loss?.[i] != null); // never a value that was only drawn
  tip.innerHTML = html`<div class="measured">${c.step >= 3600 || dayName(t) !== 'данас' ? `${dayName(t)} ` : ''}${clock(t)}${c.step < 60 ? `:${two(new Date(t * 1000).getSeconds())}` : ''}</div>${rows.length ? html`<table>${rows.map((s) => html`<tr><td><span class="who"><span class="key" style="background: var(${s.color})"></span>${s.name}</span></td><td class="measured">${seen(s) == null ? '' : `${num(seen(s), c.digits)}${NB}${c.unit}`}</td><td class="measured${s.loss?.[i] > 0 ? ' bad' : ''}">${s.loss?.[i] > 0 ? `${num(s.loss[i], 1)}${NB}%` : ''}</td></tr>`)}</table>` : 'нема мерења'}`.s;
  tip.hidden = false;
  Object.assign(cross.style, { left: `${r.left - B.left + ((i + 0.5) / c.n) * r.width}px`, height: `${(box.querySelector('.axis--x')?.getBoundingClientRect().top ?? B.bottom) - B.top - 4}px` });
  if (cross.parentNode !== box) box.append(cross);
  const w = tip.offsetWidth, x = e.clientX + 16 + w > innerWidth ? e.clientX - w - 16 : e.clientX + 16;
  tip.style.transform = `translate(${Math.max(4, x)}px, ${Math.max(4, Math.min(innerHeight - tip.offsetHeight - 4, e.clientY - tip.offsetHeight - 12))}px)`;
}
addEventListener('pointermove', hover, { passive: true });
addEventListener('pointerdown', hover, { passive: true });

// ---------- menu ----------
const icon = (s) => raw(`<svg viewBox="0 0 20 20" aria-hidden="true">${s}</svg>`);
export const LOGO = raw('<svg class="logo" viewBox="374 320 509 679" role="img" aria-label="Panoptikon"><path fill-rule="evenodd" d="M374 320H699A184 217 0 0 1 883 537A197 217 0 0 1 686 754H526V882L374 999ZM633.7 459.7A81.3 81.3 0 1 0 633.7 622.3A81.3 81.3 0 1 0 633.7 459.7Z"></path></svg>');
const NAV = [
  ['/', 'Почетна', '<path d="M3 9.2 10 3.5l7 5.7V16a1 1 0 0 1-1 1h-3.5v-4.5h-5V17H4a1 1 0 0 1-1-1z"></path>'],
  ['/ping', 'Пинг', '<polyline points="2.5,10.5 6,10.5 8.2,4.5 11.8,15.5 14,10.5 17.5,10.5"></polyline>'],
  ['/dogadjaji', 'Догађаји', '<path d="M10 3 17.5 16.5h-15z"></path><line x1="10" y1="8" x2="10" y2="11.5"></line><line x1="10" y1="14" x2="10" y2="14.1"></line>'],
  ['/speedtest', 'Speedtest', '<path d="M3.2 14.5a7.5 7.5 0 1 1 13.6 0"></path><line x1="10" y1="12" x2="13.4" y2="8"></line>'],
  ['/saobracaj', 'Саобраћај', '<path d="M6.5 16.5v-12M3.5 7.5l3-3 3 3M13.5 3.5v12M10.5 12.5l3 3 3-3"></path>'],
  ['/izvoz', 'Извоз', '<path d="M10 3.5v9M6.5 9l3.5 3.5L13.5 9M3.5 13v3a1 1 0 0 0 1 1h11a1 1 0 0 0 1-1v-3"></path>'],
];
const GEAR = '<path d="M3 6h7M14 6h3M3 14h3M10 14h7"></path><circle cx="12" cy="6" r="2"></circle><circle cx="8" cy="14" r="2"></circle>';
let open = false;
function side() {
  const at = location.pathname, here = (p) => (p === at || (p === '/podesavanja/uredjaji' && at === '/dodaj') ? raw(' aria-current="page"') : '');
  const s = html`<div class="brand">${LOGO}<a class="brand-name" href="/" aria-label="Argus, почетна">Argus</a></div>
<nav class="nav" aria-label="Главни мени"><ul>${NAV.map(([p, n, i]) => html`<li><a href="${p}" data-focus="nav-${p}"${here(p)}>${icon(i)}${n}</a></li>`)}
<li class="has-sub"><details id="sub"${open || settings.some(([p]) => p === at) || at === '/dodaj' ? raw(' open') : ''}><summary data-focus="nav-sub">${icon(GEAR)}Подешавања<svg class="chev" viewBox="0 0 20 20" aria-hidden="true"><polyline points="6,8 10,12 14,8"></polyline></svg></summary>
<ul class="sub">${settings.map(([p, n]) => html`<li><a href="${p}" data-focus="nav-${p}"${here(p)}>${n}</a></li>`)}</ul></details></li></ul></nav>
<dl class="devices">${state.devices.map((d) => html`<div${d.online ? '' : raw(' class="off"')}><dt>${who(d.id)}</dt><dd>${d.power === 'stopping' ? html`гаси се за <span data-left="${d.id}"></span>${NB}с` : d.power === 'going' ? 'гаси се' : d.power === 'waking' ? 'пали се' : !d.last ? 'још се није јавио' : !d.online ? `последње ${when(d.last)}` : `${d.known ? d.locName : 'непозната мрежа'}${d.game ? ', Gamemode' : ''}`}</dd></div>`)}</dl>
<a class="about" href="/o-panoptikonu" data-focus="nav-about"${here('/o-panoptikonu')}>О Panoptikon-у</a>`;
  swap(document.getElementById('side'), s.s);
  document.getElementById('sub').addEventListener('toggle', (e) => { open = e.target.open; });
}

// ---------- notices above every page: things that wait for the user ----------
const typed = {}; // text in a notice survives a refresh
function notices() {
  const out = state.waiting.map((w) => html`<section class="panel note"><div><h2>Нов уређај: ${w.name}</h2><p class="measured">${w.host}, ${w.ip}</p></div><div class="row"><button type="button" class="btn btn--primary" data-do="confirm" data-code="${w.code}" data-ok="1" data-focus="ok-${w.code}">Потврди</button><button type="button" class="btn" data-do="confirm" data-code="${w.code}">Одбиј</button></div></section>`);
  const seen = new Set();
  for (const d of state.devices) {
    if (!d.online || d.known || !d.router || seen.has(d.router)) continue;
    seen.add(d.router);
    out.push(html`<section class="panel note"><div><h2>Непозната мрежа</h2><p>${nameOf(d)}, рутер <span class="measured">${d.router}</span></p></div><form class="row" data-form="location" data-mac="${d.router}"><input class="input" name="name" type="text" autocomplete="off" aria-label="Назив локације" placeholder="Назив локације" data-keep="loc-${d.router}" data-focus="loc-${d.router}" value="${typed[`loc-${d.router}`] || ''}"><button class="btn">Додај</button></form></section>`);
  }
  const e = state.configError;
  if (e) out.push(html`<section class="panel panel--bad note"><div class="row">${errIcon()}<div><h2>config.json није учитан</h2><p>${e.line ? `Ред ${e.line}: ` : ''}${e.msg}.${e.since ? ` Важе подешавања од ${when(e.since)}.` : ' Важе почетна подешавања.'}</p></div></div><a class="btn" href="/podesavanja/config">Отвори</a></section>`);
  if (state.gotify.problem) out.push(html`<section class="panel panel--bad note"><div class="row">${errIcon()}<div><h2>Обавештења не стижу</h2><p>${state.gotify.problem}.</p></div></div><a class="btn" href="/podesavanja/obavestenja">Обавештења</a></section>`);
  return out;
}

// ---------- showing a page and keeping it fresh ----------
const page = document.getElementById('page');
export const params = () => new URLSearchParams(location.search);
let current = null, data = null, ticket = 0, down = '';

// on a phone every table row stands by itself, so each cell carries the name of its column
export function label(root) {
  for (const t of root.querySelectorAll('table.t')) {
    const names = [...t.tHead.rows[0].cells].map((c) => c.textContent);
    for (const r of t.tBodies[0].rows) for (const c of r.cells) if (c.colSpan === 1) c.dataset.name = names[c.cellIndex];
  }
}

// swap replaces the content only when it changed, and puts the focus and the scroll back
function swap(el, s) {
  if (el.dataset.now === s) return;
  const f = document.activeElement?.closest?.('[data-focus]')?.dataset.focus, pos = document.activeElement?.selectionStart;
  const scrolls = [...el.querySelectorAll('.scroll-x, pre.log')].map((x) => x.scrollLeft);
  el.innerHTML = s;
  el.dataset.now = s;
  label(el);
  el.querySelectorAll('.scroll-x, pre.log').forEach((x, i) => { x.scrollLeft = scrolls[i] || 0; });
  const again = f && el.querySelector(`[data-focus="${CSS.escape(f)}"]`);
  if (again) { again.focus({ preventScroll: true }); if (pos != null && again.setSelectionRange) try { again.setSelectionRange(pos, pos); } catch { /* not a text field */ } }
}

function render() {
  if (chartNo > 400) chartNo = 0;
  charts.clear();
  side();
  const top = down ? [html`<section class="panel panel--bad note"><div class="row">${errIcon()}<div><h2>Argus се не јавља</h2><p>Покушавам поново.</p></div></div></section>`] : notices();
  // a page with a form is drawn once; after that only the notices above it change
  if (!document.getElementById('notices')) page.innerHTML = '<div id="notices" class="stack"></div><div id="body" class="stack"></div>';
  const n = document.getElementById('notices');
  n.hidden = !top.length;
  swap(n, put(top));
  if (data && !(current.form && document.getElementById('body').dataset.now)) {
    swap(document.getElementById('body'), current.view(data).s);
    current.ready?.(document.getElementById('body'), data);
  }
  tick();
}

// signing in takes the whole page; the address stays, so afterwards the asked page opens
function signIn() {
  data = null; down = '';
  if (page.querySelector('[data-form="login"]')) return;
  state = { devices: [], locations: [], targets: [], waiting: [], update: {}, gotify: {} };
  document.getElementById('side').hidden = true;
  delete document.getElementById('side').dataset.now;
  page.innerHTML = html`<section class="panel signin"><div class="lockup">${LOGO}<h1>Argus</h1></div><form class="stack stack--sm" data-form="login" data-says>
<label for="lu">Корисничко име</label><input class="input" id="lu" name="user" type="text" autocomplete="username" autocapitalize="none" required>
<label for="lp">Лозинка</label><input class="input" id="lp" name="password" type="password" autocomplete="current-password" required>
<div class="row"><button class="btn btn--primary">Пријави се</button><span class="said" role="status"></span></div></form></section>`.s;
  page.querySelector('input').focus();
}

async function refresh(first) {
  const mine = ++ticket, p = current;
  try {
    if (!state.now) state = await api('state'); // pages ask it which devices there are
    const [s, d] = await Promise.all([api('state'), first || !p.form || !data ? p.load() : data]); // no data yet: this one overtook the first
    if (mine !== ticket) return;
    [state, data, down] = [s, d, ''];
    for (const x of state.devices) x.powerEnd = performance.now() + (x.powerLeft || 0);
    document.getElementById('side').hidden = false;
  } catch (e) {
    if (mine !== ticket) return;
    if (e.status === 401) { signIn(); return; }
    if (e.status) { data = null; page.innerHTML = ''; down = ''; render(); document.getElementById('body').innerHTML = html`<section class="panel panel--bad"><div class="row">${errIcon()}<p>${sentence(e.message)}</p></div></section>`.s; return; }
    down = e.message;
  }
  if (hovering && !first) return; // do not pull a chart from under the pointer
  render();
}
export const reload = (whole) => { if (whole) { const b = document.getElementById('body'); if (b) delete b.dataset.now; } return refresh(whole); };

function show() {
  current = pages[location.pathname] || pages['/'];
  data = null;
  document.title = location.pathname === '/' ? 'Argus' : `Argus: ${current.title}`;
  page.innerHTML = '';
  delete page.dataset.now;
  tip.hidden = true; hovering = false;
  return refresh(true);
}
export function go(url, replace) { history[replace ? 'replaceState' : 'pushState'](null, '', url); return show(); }
export function set(values) {
  const q = params();
  for (const [k, v] of Object.entries(values)) q.set(k, v);
  history.replaceState(null, '', `${location.pathname}?${q}`);
  return reload(true);
}

// ---------- acting ----------
export function say(el, text, bad) {
  const box = ((el.isConnected && el.closest('[data-says]')) || page).querySelector('.said'); // the button may have been redrawn meanwhile
  if (box) { box.textContent = bad ? sentence(text) : text; box.classList.toggle('bad', !!bad); }
}
export async function act(el, work, done) {
  el.disabled = true;
  try { const r = await work(); if (done) say(el, done); return r ?? true; } catch (e) { say(el, e.message, true); return null; } finally { el.disabled = false; }
}
export function copy(text) {
  const t = Object.assign(document.createElement('textarea'), { value: text, style: 'position: fixed; opacity: 0' }); // the clipboard API needs https
  document.body.append(t); t.select();
  try { return document.execCommand('copy'); } finally { t.remove(); }
}
const common = {
  confirm: async (b) => { b.disabled = true; try { await api('enroll/confirm', { Code: b.dataset.code, OK: !!b.dataset.ok }); } catch { /* the notice goes away by itself */ } reload(current.form && location.pathname !== '/dodaj'); },
  copy: (b) => { b.textContent = copy(document.getElementById(b.dataset.from)?.value ?? document.getElementById(b.dataset.from).textContent) ? 'Копирано' : 'Није успело'; },
};
document.addEventListener('click', (e) => {
  const a = e.target.closest('a[href^="/"]');
  if (a && !e.ctrlKey && !e.metaKey && !e.shiftKey && !a.hasAttribute('download')) { e.preventDefault(); go(a.getAttribute('href')); scrollTo(0, 0); return; }
  const b = e.target.closest('[data-set]');
  if (b) { set({ [b.dataset.set]: b.dataset.value }); return; }
  const d = e.target.closest('button[data-do]');
  if (d) (current.do?.[d.dataset.do] || common[d.dataset.do])?.(d, data);
});
document.addEventListener('input', (e) => { if (e.target.dataset.keep) typed[e.target.dataset.keep] = e.target.value; current.input?.(e.target, data); });
document.addEventListener('submit', async (e) => {
  e.preventDefault();
  if (e.target.dataset.form === 'login') {
    const f = e.target.elements;
    if (await act(e.target.querySelector('button'), () => api('login', { User: f.user.value, Password: f.password.value }))) show();
    return;
  }
  if (e.target.dataset.form === 'location') {
    const b = e.target.querySelector('button'), i = e.target.elements.name;
    b.disabled = true;
    try { await api('location', { MAC: e.target.dataset.mac, Name: i.value }); delete typed[i.dataset.keep]; reload(true); } catch (x) { i.setCustomValidity(x.message); i.reportValidity(); i.addEventListener('input', () => i.setCustomValidity(''), { once: true }); }
    b.disabled = false;
  }
});
addEventListener('popstate', show);
setInterval(() => { if (!document.hidden) refresh(); }, 10_000);
let beat = 0;
setInterval(() => { if (document.hidden) return; tick(); if (++beat % 2 && state.devices.some(busy)) refresh(); }, 1000);
document.addEventListener('visibilitychange', () => { if (!document.hidden) refresh(); });
document.body.append(tip);
show();
