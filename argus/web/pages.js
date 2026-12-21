// What each page loads and how it looks. A page: {title, load, view, do, input, form, ready}.
import { NB, RANGES, act, api, clock, color, copy, date, dayName, dev, edit, errIcon, fig, go, html, isoDay, legend, nameOf, num, okIcon, params, plot, reload, say, seg, sentence, span, state, table, top, when, who } from './app.js';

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

// ---------- home ----------
const home = {
  title: 'Почетна',
  load: () => api('home'),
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
<section class="panel"><div class="head"><h2>${d.target}, последња 24${NB}h</h2>${legend(devs, c.games.length)}</div>
${devs.length ? plot(c, { h: 210, aria: `Пинг, ${d.target}, последња 24 сата` }) : html`<p>Прва мерења стижу за неколико секунди.</p>`}</section>
<section class="panel"><div class="head"><h2>Последњи догађаји</h2>${d.events.length ? html`<a class="more" href="/dogadjaji">Сви догађаји</a>` : ''}</div>
${d.events.length ? table('', [['Време', 14], ['Уређај', 24], ['Локација', 12], ['Место', 26], ['Трајање', 12, 1], ['Измерено', 12, 1]],
      d.events.map((e) => html`<tr><th scope="row"><a href="/dogadjaji?dogadjaj=${e.id}">${dayName(e.a)} ${mono(clock(e.a))}</a></th><td>${e.devs.map(who)}</td><td>${e.loc}</td><td>${e.where}</td><td class="num">${lasted(e)}</td><td class="num">${measured(e)}</td></tr>`))
      : html`<p>Нема губитка последњих 7${NB}дана.</p>`}</section>`;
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
</div>
<section class="panel" aria-label="Бројеви по циљу">${table('', [['Циљ', 22], ['Уређај', 22], ['Сада', 14, 1], ['Просек', 14, 1], ['Највиши', 14, 1], ['Губитак', 14, 1]],
      d.rows.map((r) => {
        const n = r.key === 'router' ? 2 : 1, here = dev(r.dev).online && dev(r.dev).loc === d.loc;
        return html`<tr><th scope="row">${r.name}</th><td>${who(r.dev)}</td><td class="num">${here ? ms(r.now, n) : 'није ту'}</td><td class="num">${r.dead ? '–' : ms(r.avg, n)}</td><td class="num">${r.dead ? '–' : ms(r.max, n)}</td><td class="num${r.loss >= 2 ? ' bad' : ''}">${num(r.loss, 2)}${NB}%</td></tr>`;
      }))}</section>`}`;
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
<section class="panel"><h3>${e.jump ? 'Највиши пинг по циљу' : 'Губитак по циљу'}</h3>${table('', [['Циљ', 40], ...e.seen.map((d) => [nameOf(dev(d)), 60 / e.seen.length, 1])],
      e.table.map((r) => html`<tr><th scope="row">${r.name}</th>${r.cells.map((x) => (x == null ? html`<td class="num">–</td>` : e.jump ? html`<td class="num">${ms(x.max, r.key === 'router' ? 1 : 0)}</td>` : html`<td class="num${x.loss > 0 ? ' bad' : ''}">${num(x.loss)}${NB}%</td>`))}</tr>`))}</section>
${e.traces.map((t) => html`<section class="panel"><div class="head"><h3>${t.tool === 'mtr' ? 'mtr' : 'Путања'}, ${nameOf(dev(t.dev))}</h3><span class="measured label">${clock(t.t)}</span></div><pre class="log" tabindex="0" aria-label="Путања пакета">${t.text}</pre></section>`)}
</div></div>`;
  },
};

// ---------- speed tests ----------
const VIA = () => html`преко ${mono('speed.cloudflare.com')}`;
const speedtest = {
  title: 'Speedtest',
  load: () => api(`speed?dev=${encodeURIComponent(picked())}`),
  do: { run: async (b) => { if (await act(b, () => api(`speed?dev=${encodeURIComponent(b.dataset.dev)}`, {}))) reload(true); } },
  view(d) {
    const ok = d.runs.filter((r) => r.state === 'ok'), last = ok[0], newest = d.runs.find((r) => r.state !== 'skip'), failed = newest?.state === 'fail' && !d.job;
    const why = { running: 'мерим…', waiting: 'чека ред' }[d.job] || (!d.online ? 'не јавља се' : d.playing ? 'чека да се Gamemode искључи' : '');
    const button = (text, cls = 'btn--primary') => html`<button type="button" class="btn ${cls}" data-do="run" data-dev="${d.dev}" data-focus="run"${why ? html` disabled` : ''}>${text}</button>`;
    const head = html`<div class="head"><div class="row"><h1>Speedtest</h1>${devSeg()}<span class="label">${VIA()}</span></div><div class="row" data-says><span class="label" role="status">${why || (d.next ? `следећи у ${when(d.next)}` : '')}</span><span class="said"></span>${button('Покрени')}</div></div>`;
    const fail = failed && html`<section class="panel panel--bad note"><div class="row">${errIcon()}<div><h2>Speedtest није успео</h2><p>${newest.note}. ${dayName(newest.t)} у ${clock(newest.t)}.</p></div></div>${button('Покушај поново', '')}</section>`;
    if (!last) return html`${head}${fail || empty('Још нема резултата', d.next ? `Следеће мерење је у ${when(d.next)}.` : 'Распоред је искључен.')}`;
    const at = `${dayName(last.t)} у ${clock(last.t)}`, from = Math.floor(state.now / 3600 - 167) * 3600, week = { from, step: 3600, n: 168 };
    const chart = (i, name) => {
      const vals = Array(168).fill(null);
      for (const r of ok) { const k = Math.floor((r.t - from) / 3600); if (k >= 0 && k < 168) vals[k] = r.v[i]; }
      return html`<section class="panel"><div class="head"><h2>${name}</h2><span class="label">Mbit/s, последњих 7${NB}дана</span></div>${plot(week, { series: [{ name, color: color(d.dev), values: joined(vals), real: vals }], unit: 'Mbit/s', least: 20, tracks: false, h: 160, aria: `${name}, ${nameOf(dev(d.dev))}, последњих 7 дана, у Mbit/s` })}</section>`;
    };
    return html`${head}${fail}
<div class="figs figs--four">${fig('Преузимање', num(last.v[0]), 'Mbit/s', at)}${fig('Слање', num(last.v[1]), 'Mbit/s', at)}${fig('Пинг у миру', String(Math.round(last.v[2])), 'ms')}${fig('Пинг при слању', String(Math.round(last.v[4])), 'ms')}</div>
<div class="two">${chart(0, 'Преузимање')}${chart(1, 'Слање')}</div>
<section class="panel"><div class="head"><h2>Мерења</h2><span class="label">брзине у Mbit/s</span></div>${table('', [['Време', 18], ['Локација', 12], ['Преузимање', 15, 1], ['Слање', 12, 1], ['Пинг', 11, 1], ['При преузимању', 17, 1], ['При слању', 15, 1]],
      d.runs.slice(0, 24).map((r) => html`<tr><th scope="row">${dayName(r.t)} ${mono(clock(r.t))}</th><td>${r.loc}</td>${r.state === 'ok' ? html`<td class="num">${num(r.v[0])}</td><td class="num">${num(r.v[1])}</td>${[2, 3, 4].map((i) => html`<td class="num">${Math.round(r.v[i])}${NB}ms</td>`)}` : html`<td colspan="5">${r.state === 'skip' ? 'прескочен, Gamemode' : `није успео: ${low(r.note)}`}</td>`}</tr>`))}</section>`;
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
let pdfURL = '', pdfTimer = 0;
const exportForm = (root) => { const f = root.querySelector('#ex').elements; return { from: f.from.value, to: f.to.value, location: f.location.value, where: f.where?.value || 'all', customer: f.customer?.value || '', number: f.number?.value || '', mtr: !!f.mtr?.checked, speedtest: !!f.speedtest?.checked, now: true }; };
async function exportFile(kind, body) {
  const r = await fetch(`/api/export/${kind}`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) });
  if (!r.ok) throw new Error((await r.json().catch(() => ({}))).error || 'Извоз није успео.');
  return { blob: await r.blob(), name: decodeURIComponent((r.headers.get('Content-Disposition') || '').match(/filename="([^"]+)"/)?.[1] || `argus.${kind}`) };
}
const kind = () => (['csv', 'json'].includes(q('vrsta')) ? q('vrsta') : 'pdf');
async function preview() {
  const root = document.getElementById('body'), box = root?.querySelector('#prev');
  if (!box) return;
  const k = kind();
  try {
    const { blob, name } = await exportFile(k, { ...exportForm(root), preview: true });
    if (!box.isConnected || k !== kind()) return;
    if (k === 'pdf') {
      URL.revokeObjectURL(pdfURL);
      pdfURL = URL.createObjectURL(blob);
      box.innerHTML = matchMedia('(max-width: 60rem)').matches ? html`<section class="panel"><a class="btn" href="${pdfURL}" target="_blank">Отвори извештај</a></section>`.s : html`<iframe class="pdf" src="${pdfURL}#toolbar=0&view=FitH" title="Извештај, преглед"></iframe>`.s;
    } else box.innerHTML = html`<section class="panel"><div class="head"><h2>${name}</h2></div><pre class="log" tabindex="0" aria-label="Почетак датотеке">${await blob.text()}</pre></section>`.s;
  } catch (e) { box.innerHTML = html`<section class="panel panel--bad"><div class="row">${errIcon()}<p>${sentence(e.message)}</p></div></section>`.s; }
}
const exporting = {
  title: 'Извоз', form: true,
  load: async () => ({}),
  ready: preview,
  input() { clearTimeout(pdfTimer); pdfTimer = setTimeout(preview, 600); },
  do: {
    get: (b) => act(b, async () => {
      const { blob, name } = await exportFile(kind(), exportForm(document.getElementById('body')));
      const a = Object.assign(document.createElement('a'), { href: URL.createObjectURL(blob), download: name });
      a.click(); setTimeout(() => URL.revokeObjectURL(a.href), 60e3);
    }),
  },
  view() {
    const today = new Date(), week = new Date(Date.now() - 6 * 864e5), k = kind(), places = state.locations.filter((l) => l.seen);
    return html`<div class="head"><h1>Извоз</h1><div class="row" data-says><span class="said"></span><button type="button" class="btn btn--primary" data-do="get">Преузми</button></div></div>
<div class="md"><section class="panel" aria-label="Шта се извози">${seg('Формат', 'vrsta', [['pdf', '.pdf'], ['csv', '.csv'], ['json', '.json']], k)}
<form id="ex" class="stack stack--sm" autocomplete="off">
${field('od', 'Од', html`<input class="input" id="od" name="from" type="date" value="${q('od', isoDay(week))}">`)}
${field('do', 'До', html`<input class="input" id="do" name="to" type="date" value="${q('do', isoDay(today))}">`)}
${field('lo', 'Локација', html`<select class="input" id="lo" name="location">${places.map((l) => option(l.id, l.name, dev(state.devices[0]?.id).loc))}</select>`)}
${k !== 'csv' && field('me', 'Место', html`<select class="input" id="me" name="where">${option('isp', 'Провајдер')}${option('all', 'Сва места')}</select>`)}
${k === 'pdf' && html`${field('kr', 'Корисник', html`<input class="input" id="kr" name="customer" type="text">`)}${field('bk', 'Број корисника', html`<input class="input measured" id="bk" name="number" type="text">`)}
${field('mt', 'Путања пакета', html`<input class="check" id="mt" name="mtr" type="checkbox" checked>`)}${field('sp', 'Speedtest', html`<input class="check" id="sp" name="speedtest" type="checkbox" checked>`)}`}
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
    add: () => { document.querySelector('#body tbody').insertAdjacentHTML('beforeend', targetRow().s); document.querySelector('#body [data-target]:last-child input').focus(); },
    drop: (b) => b.closest('tr').remove(),
    save: (b) => saving(b, () => [{ path: ['targets'], value: [...document.querySelectorAll('[data-target]')].map((r) => { const x = { name: r.querySelector('[name="t-name"]').value.trim(), ping: r.querySelector('[name="t-ping"]').value.trim() }; if (r.querySelector('[type="radio"]').checked) x.home = true; return x; }) }]),
  },
  view: () => html`${top1('Циљеви', html`<button type="button" class="btn" data-do="add">Додај циљ</button>`)}
<section class="panel" aria-label="Циљеви">${table('t--form', [['Циљ', 34], ['Адреса', 34], ['На почетној', 18], ['', 14, 1]],
    html`<tr><th scope="row">Рутер</th><td>према локацији</td><td></td><td></td></tr><tr><th scope="row">Провајдер</th><td>према локацији</td><td></td><td></td></tr>${state.targets.map(targetRow)}`)}</section>`,
};

const KINDS = [['no_internet', 'Нема интернета'], ['packet_loss', 'Губитак пакета'], ['new_device', 'Нов уређај'], ['speedtest_failed', 'Speedtest није успео'], ['device_offline', 'Уређај се не јавља']];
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
<section class="panel panel--form"><h2>Gotify</h2>
${field('gu', 'Адреса', html`<input class="input" id="gu" name="url" type="url" autocomplete="off" placeholder="https://" value="${a.url}">`)}
${field('gt', 'Токен', html`<input class="input" id="gt" name="token" type="password" autocomplete="off" placeholder="${state.gotify.token ? 'уписан' : ''}">`)}
${field('ra', 'Најчешће на сваких', unit('gap', 'Најчешће на сваких', a.cooldown, 'мин'))}</section>
<section class="panel panel--form"><h2>Поруке</h2>${table('t--form', [['Порука', 29], ['Укључена', 14], ['Преко', 19], ['Јачина', 16], ['На телефону', 22]],
    KINDS.map(([k, name]) => { const m = a.messages[k]; return html`<tr><th scope="row">${name}</th><td>${check(`on-${k}`, `Укључена, ${name}`, m.enabled)}</td><td>${k === 'packet_loss' && unit('above', 'Губитак преко', num(m.above, m.above % 1 ? 1 : 0), '%')}</td><td><input class="input measured level" name="level-${k}" type="number" min="0" max="10" aria-label="Јачина од 0 до 10, ${name}" value="${m.priority}"></td><td data-loud>${loud(m.priority)}</td></tr>`; }))}</section>`,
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
<section class="panel panel--form"><p>Док траје, Iris мери само пинг и губитак: без Speedtest-а и ажурирања, са што мање ресурса.</p>
${field('pr', 'Укључује се кад ради', html`<textarea class="input measured lines" id="pr" name="programs" spellcheck="false">${programs.join('\n')}</textarea>`)}
<p class="label">Један програм по реду. Ручно се укључује на Iris икони поред сата или са ${mono('iris gamemode on')}.</p></section>
<section class="panel panel--form"><h2>Сада</h2>${table('', [['Уређај', 60], ['Gamemode', 40]], state.devices.filter((d) => !d.argus).map((d) => html`<tr><th scope="row">${who(d.id)}</th><td>${!d.online ? 'не јавља се' : d.game ? 'укључен' : 'искључен'}</td></tr>`))}</section>`,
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
<section class="panel panel--form"><div class="head"><h2>Argus ${mono(state.version)}</h2><div class="row"><button type="button" class="btn" data-do="check"${dev0 ? html` disabled` : ''}>Провери</button>${u.newer && html`<button type="button" class="btn btn--primary" data-do="argus">Ажурирај</button>`}</div></div>
<p>${now}${u.checked ? html` <span class="label">Проверено ${when(u.checked)}.</span>` : ''}</p>${u.bad && html`<p class="bad">Верзија ${u.bad} није могла да се покрене, па је враћена претходна.</p>`}
${field('ua', 'Ажурирај сам', html`<input class="check" id="ua" name="argus_auto" type="checkbox"${c.autoArgus ? html` checked` : ''}>`)}</section>
<section class="panel panel--form"><h2>Iris</h2>${table('t--form', [['Уређај', 40], ['Верзија', 30], ['', 30, 1]], state.devices.filter((d) => !d.argus).map((d) => html`<tr><th scope="row">${who(d.id)}</th><td class="measured">${d.version || '–'}</td><td class="num">${!d.outdated ? 'најновија' : !d.online ? 'чим се јави' : d.game ? 'после Gamemode-а' : html`<button type="button" class="btn" data-do="iris" data-dev="${d.id}">Ажурирај на ${state.version}</button>`}</td></tr>`))}
${field('ui', 'Ажурирај сам', html`<input class="check" id="ui" name="iris_auto" type="checkbox"${c.autoIris ? html` checked` : ''}>`)}<p class="label">Iris добија нову верзију од Argus-а.</p></section></div>`;
  },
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
<p class="label">Покрени је у терминалу новог уређаја. Сама преузима, инсталира и повезује Iris.</p>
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
  view: () => html`<div class="head"><h1>О Panoptikon-у</h1><span class="label measured">${state.version}</span></div>
<section class="panel"><h2>Чему служи</h2><p>Panoptikon сваке секунде мери пинг и губитак пакета на твојим рачунарима. Бележи кад се пакети губе и где: у кући, код провајдера или даље. Од тога прави извештај који може да се пошаље провајдеру.</p></section>
<section class="panel"><h2>Имена</h2><dl class="names">
<dt>Panoptikon</dt><dd>Зграда коју је крајем 18. века замислио Џереми Бентам: из једне куле у средини види се свака просторија. Име је од грчких речи за „све“ и „видети“.</dd>
<dt>Argus</dt><dd>Аргус Паноптес, „онај који све види“, див са сто очију из грчких митова. Никад није затварао све одједном. Овде је сервер: чува сва мерења и показује их.</dd>
<dt>Iris</dt><dd>Ирида, богиња дуге и гласница богова. Овде је програм на сваком рачунару, који своја мерења носи Аргусу.</dd></dl></section>
<section class="panel"><h2>Аутор</h2><p>${state.update.latest ? html`<a href="https://github.com/crnobog69/panoptikon" target="_blank" rel="noopener">crnobog69</a>` : 'crnobog69'}</p></section>`,
};

export const settings = [['/podesavanja/uredjaji', 'Уређаји'], ['/podesavanja/lokacije', 'Локације'], ['/podesavanja/ciljevi', 'Циљеви'], ['/podesavanja/obavestenja', 'Обавештења'], ['/podesavanja/speedtest', 'Speedtest'], ['/podesavanja/gamemode', 'Gamemode'], ['/podesavanja/azuriranje', 'Ажурирање'], ['/podesavanja/config', 'config.json']];
export const pages = {
  '/': home, '/ping': ping, '/dogadjaji': events, '/speedtest': speedtest, '/saobracaj': traffic, '/izvoz': exporting, '/dodaj': add, '/o-panoptikonu': about,
  '/podesavanja/uredjaji': devices, '/podesavanja/lokacije': places, '/podesavanja/ciljevi': targets, '/podesavanja/obavestenja': alerts, '/podesavanja/speedtest': schedule, '/podesavanja/gamemode': gamemode, '/podesavanja/azuriranje': updates, '/podesavanja/config': configFile,
};
