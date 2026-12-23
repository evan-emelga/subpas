const $ = id => document.getElementById(id);

// An error from the app is text with a code and a detail inside. See formatError.
function problem(error) {
  try {
    const { code, detail } = JSON.parse(error.message);
    if (code) return { code, detail };
  } catch { /* not from formatError */ }
  return { code: 'other', detail: String(error) };
}
const backend = new Proxy(window.go.main.App, {
  get: (app, name) => async (...args) => {
    try { return await app[name](...args); } catch (e) { throw problem(e); }
  },
});

let lang = localStorage.getItem('language') || (navigator.language.startsWith('en') ? 'en' : 'id');
let t = TEXT[lang];

// view: "files", "working", "unsure", "done", "combined" or "error"
const state = { view: 'files', video: null, subtitle: null, result: null, saved: null, mkv: '', nudge: 0, error: null };
// The list of subtitles to choose from: from the internet, or from a ZIP file.
const finder = { open: false, status: '', query: '', movies: [], movie: '', items: [], all: false, files: false, search: 0 };
const tried = new Set(); // subtitles from the list that did not fit
let picked = ''; // the subtitle from the list that is in use
let version = '';
let newVersion = null;
let work = null; // progress of the current work
let focusMain = false; // move the keyboard focus to the next main button

const number = (n, digits = 0) =>
  n.toLocaleString(lang, { minimumFractionDigits: digits, maximumFractionDigits: digits });
const baseName = path => path.split(/[\\/]/).pop();

function clock(seconds) {
  const m = Math.floor(seconds / 60);
  return `${Math.floor(m / 60)}:${String(m % 60).padStart(2, '0')}`;
}

function videoDetails(v) {
  const minutes = Math.round(v.duration / 60);
  const length = minutes < 60 ? `${minutes} ${t.minute}`
    : `${Math.floor(minutes / 60)} ${t.hour} ${minutes % 60} ${t.minute}`;
  const size = v.width >= 3200 ? '4K' : v.width >= 1800 ? '1080p' : v.width >= 1200 ? '720p' : `${v.height}p`;
  const codec = { hevc: 'H.265', h264: 'H.264', av1: 'AV1' }[v.codec] || v.codec;
  return [[size, v.hdr].filter(Boolean).join(' '), codec, length, `${number(v.size / 1e9, 1)} GB`].join(', ');
}

function subtitleDetails(s) {
  return [t.lines(number(s.lines), s.lines), t[s.language]].filter(Boolean).join(', ');
}

// message returns the title and the text for the current view.
function message() {
  const { view, video, subtitle, result } = state;
  switch (view) {
    case 'working': {
      if (work.stage === 'fetching') return [t.fetching, ''];
      const text = [t.percent(Math.floor(work.fraction * 100))];
      if (work.minutesLeft !== null) text.push(t.left(work.minutesLeft));
      return [t[work.stage], text.join(', ')];
    }
    case 'error': {
      const [title, text] = t.errors[state.error.code] || t.errors.other;
      return [title, state.error.code in t.errors && state.error.code !== 'other' ? text : `${text}\n${state.error.detail}`];
    }
    case 'unsure':
      return [t.unsureTitle, t.unsureText];
    case 'combined':
      return [t.mkvDone, t.mkvCopy];
    case 'done':
      return [result.sure ? t.doneTitle : t.savedUnsure, `${summary(result)}\n${t.copy}`];
  }
  if (video && subtitle) return [t.readyTitle, t.readyText];
  if (video) return [t.chooseTitle, t.chooseText];
  if (subtitle) return [t.needVideo, t.needText];
  return [t.startTitle, t.startText];
}

function summary(r) {
  const out = [];
  const shift = r.parts[0].shift;
  if (r.ratio !== 1) out.push(t.speed);
  else if (r.parts.length > 1) out.push(t.parts(r.parts.length));
  else if (Math.abs(shift) < 0.25) out.push(t.exact);
  else out.push((shift < 0 ? t.late : t.early)(number(Math.abs(shift), 1)));
  const points = r.points || [];
  if (r.sure && points.length) out.push(t.points(points.filter(p => p.state === 'ok').length, points.length));
  return out.join(' ');
}

// rows returns what the file box shows: the input files, or the saved files.
function rows() {
  const { view, video, subtitle, saved, mkv } = state;
  const finished = view === 'done' || view === 'combined';
  const film = video
    ? { name: video.name, details: videoDetails(video), button: !finished && t.change }
    : { name: t.noVideo, empty: true, button: t.pick };
  const text = subtitle
    ? { name: subtitle.name, details: subtitleDetails(subtitle), button: !finished && t.change }
    : { name: t.noSubtitle, empty: true, button: t.pick };
  if (view === 'combined') {
    return [{ id: 'video', label: t.newFile, name: baseName(mkv), details: t.mkvSaved },
      { id: 'subtitle', label: '', name: '', hidden: true }];
  }
  if (view === 'done') {
    text.name = baseName(saved.path);
    text.details = saved.backup ? t.savedBackup(baseName(saved.backup).split('.').pop()) : t.saved;
  }
  return [{ id: 'video', label: t.video, ...film }, { id: 'subtitle', label: view === 'done' ? t.newSubtitle : t.subtitle, ...text }];
}

// showName cuts a long name in the middle, because the end shows the file type.
function showName(box, name, empty) {
  const tail = name.length > 30 ? 14 : 0;
  const [head, end] = [document.createElement('span'), document.createElement('span')];
  head.textContent = name.slice(0, name.length - tail);
  end.textContent = tail ? name.slice(-tail) : '';
  box.replaceChildren(head, end);
  box.title = empty ? '' : name;
  box.classList.toggle('empty', !!empty);
}

function render() {
  const { view, video, result } = state;
  const working = view === 'working';
  document.documentElement.lang = lang;
  for (const b of document.querySelectorAll('[data-lang]')) b.setAttribute('aria-pressed', b.dataset.lang === lang);

  const [title, text] = message();
  $('title').textContent = title;
  $('text').textContent = text;
  document.querySelector('.message').classList.toggle('problem', view === 'error');

  for (const row of rows()) {
    $(`${row.id}-row`).hidden = !!row.hidden;
    $(`${row.id}-label`).textContent = row.label;
    showName($(`${row.id}-name`), row.name, row.empty);
    $(`${row.id}-details`).textContent = row.details || '';
    const button = $(`${row.id}-pick`);
    button.hidden = !row.button;
    button.textContent = row.button || '';
    button.setAttribute('aria-label', `${row.button}: ${row.label}`);
    button.disabled = working;
  }

  const finished = view === 'done' || view === 'combined';
  $('film').hidden = !(working || finished);
  $('fill').style.transform = `scaleX(${working ? work.fraction : 0})`;
  drawFilm(finished ? result : null);

  $('extras').hidden = view !== 'done';
  $('nudge-title').textContent = t.nudgeTitle;
  $('nudge-text').textContent = t.nudgeText;
  $('earlier').textContent = t.earlier;
  $('later').textContent = t.later;
  $('nudge-value').textContent = `${state.nudge > 0 ? '+' : ''}${number(state.nudge / 1000, 1)} ${t.seconds}`;
  $('mkv-title').textContent = t.mkvTitle;
  $('mkv-text').textContent = video ? t.mkvText(number(video.size / 1e9, 1)) : '';
  $('mkv').textContent = t.mkv;

  $('version').textContent = version && t.version(version);
  $('update').hidden = !newVersion;
  $('update').disabled = working;
  if (newVersion) $('update').textContent = (newVersion.ready ? t.updateReady : t.updateOut)(newVersion.version);

  renderActions();
  renderFinder();
}

const firstRows = 8; // of the subtitle list, before "Show all"
const finderVisible = () => ['files', 'error'].includes(state.view) && state.video && (finder.open || !state.subtitle);

function renderFinder() {
  $('finder').hidden = !finderVisible();
  if (!finderVisible()) return;
  const { status, movies, movie, items, all, files } = finder;
  const text = { searching: t.searching, offline: t.offline, noMovie: t.noMovie, ready: items.length ? t.found(items.length) : t.noneFound }[status];
  $('finder-title').textContent = files ? t.inZip : t.online;
  $('search').hidden = files;
  $('query').setAttribute('aria-label', t.query);
  $('query').placeholder = t.query;
  $('search-button').textContent = t.search;
  $('movie').hidden = files || movies.length < 2;
  $('movie').setAttribute('aria-label', t.movie);
  $('movie').replaceChildren(...movies.map(m => new Option(m.year ? `${m.name} (${m.year})` : m.name, m.id, false, m.id === movie)));
  $('finder-text').hidden = files;
  $('finder-text').textContent = text || '';
  $('more').hidden = all || items.length <= firstRows;
  $('more').textContent = t.more(items.length);
  $('elsewhere').hidden = files || status === 'searching';
  $('elsewhere-title').textContent = t.elsewhereTitle;
  $('elsewhere-text').textContent = t.elsewhereText;
  $('elsewhere-button').textContent = t.elsewhere;

  const shown = status === 'ready' ? items.slice(0, all ? items.length : firstRows) : [];
  $('choices').hidden = !shown.length;
  $('choices').replaceChildren(...shown.map(item => {
    const [li, about, name, details, use] = ['li', 'div', 'span', 'span', 'button'].map(e => document.createElement(e));
    about.className = 'about';
    name.textContent = item.release;
    details.className = 'details';
    details.textContent = tried.has(item.id) ? t.tried
      : item.file ? subtitleDetails(item.file) : (item.same || []).length ? t.same(item.same.join(', ')) : '';
    about.append(...(details.textContent ? [name, details] : [name]));
    use.type = 'button';
    use.className = 'plain';
    use.textContent = t.use;
    use.setAttribute('aria-label', `${t.use}: ${item.release}`);
    use.onclick = () => choose(item);
    li.append(about, use);
    return li;
  }));
}

// search asks for subtitles. query is '' to use the file name, and movie is ''
// to use the best movie for the title.
async function search(query = '', movie = '') {
  const number = ++finder.search;
  Object.assign(finder, { open: true, status: 'searching', items: [], all: false, files: false });
  if (!movie) Object.assign(finder, { movies: [], movie: '' });
  render();
  let found = null;
  if (!$('query').value) $('query').value = await backend.Title(state.video.path);
  try { found = await backend.Find(state.video.path, query, movie); } catch { /* shown as "offline" */ }
  if (number !== finder.search) return; // a newer search is on its way
  if (!found) {
    finder.status = 'offline';
  } else {
    if (!movie) finder.movies = found.movies || [];
    finder.movie = found.movie;
    finder.items = found.subtitles || [];
    finder.status = found.movie ? 'ready' : 'noMovie';
  }
  render();
}

// choose takes a subtitle from the list and matches it at once.
async function choose(item) {
  picked = item.id;
  if (!item.file) {
    begin('fetching');
    try {
      state.subtitle = await backend.Fetch(item.id);
    } catch (e) {
      state.subtitle = null;
      return fail(e.code === 'other' ? { code: 'download' } : e);
    }
  } else {
    state.subtitle = item.file;
  }
  await match();
}

// showList goes back to the list after a subtitle that did not fit.
function showList() {
  Object.assign(state, { view: 'files', subtitle: null, result: null, error: null });
  finder.open = true;
  if (finder.status) render();
  else search();
  window.scrollTo(0, 0);
}

function openList() {
  finder.open = true;
  if (finder.status && !finder.files) render();
  else search();
}

function forgetList() {
  finder.search++; // an answer that is on its way is for the old movie
  Object.assign(finder, { open: false, status: '', movies: [], movie: '', items: [], all: false, files: false });
  tried.clear();
  $('query').value = '';
}

function renderActions() {
  const ready = state.video && state.subtitle;
  const buttons = {
    files: ready || !state.video ? [['main', t.match, match, !ready], ...(ready && !finder.open ? [['plain', t.findOnline, openList]] : [])]
      : finder.files ? [['plain', t.findOnline, openList]] : [],
    error: ready ? [['main', t.match, match]] : [],
    working: [['plain', t.cancel, () => backend.Cancel()]],
    unsure: [['main', t.other, showList], ['plain', t.saveAnyway, () => save()]],
    done: [['main', t.play, () => attempt(backend.Play)], ['plain', t.reveal, () => attempt(backend.Reveal)], ['plain', t.again, reset]],
    combined: [['main', t.reveal, () => attempt(backend.Reveal)], ['plain', t.again, reset]],
  }[state.view];

  // Keep the same elements while the labels stay the same, so that progress
  // updates do not take away the keyboard focus.
  const key = JSON.stringify([state.view, ...buttons.map(b => [b[1], !!b[3]])]);
  const box = $('actions');
  if (box.dataset.key === key) return;
  box.dataset.key = key;
  box.hidden = !buttons.length;
  focusMain ||= box.contains(document.activeElement) || (state.view === 'files' && !!ready);
  box.replaceChildren(...buttons.map(([style, label, action, disabled]) => {
    const b = document.createElement('button');
    b.type = 'button';
    b.className = style;
    b.textContent = label;
    b.disabled = !!disabled;
    b.onclick = action;
    return b;
  }));
  const main = box.querySelector('.main:enabled');
  if (main && focusMain) {
    main.focus();
    focusMain = false;
  }
}

// drawFilm shows the subtitle lines and the check points on the film strip.
function drawFilm(result) {
  const points = (result && result.points) || [];
  $('points').hidden = !points.length;
  if (!result) {
    $('lines').replaceChildren();
    $('ticks').replaceChildren();
    $('points').replaceChildren();
    return;
  }

  const columns = 240;
  const counts = new Array(columns).fill(0);
  for (const at of result.lines || []) {
    const c = Math.floor(at / result.duration * columns);
    if (c >= 0 && c < columns) counts[c]++;
  }
  const most = Math.max(1, ...counts);
  $('lines').setAttribute('viewBox', `0 0 ${columns} 100`);
  $('lines').innerHTML = counts.map((n, x) => {
    const h = n / most * 70;
    return n ? `<rect x="${x + 0.15}" y="${(100 - h) / 2}" width="0.7" height="${h}"/>` : '';
  }).join('');

  const width = $('strip').clientWidth;
  const exact = points.map(p => Math.min(Math.max(p.time / result.duration, 0), 1) * width);
  $('ticks').replaceChildren(...points.map((p, i) => {
    const tick = document.createElement('i');
    tick.className = p.state;
    tick.style.left = `${exact[i]}px`;
    return tick;
  }));
  const spots = spread(exact, Math.min(72, width / Math.max(points.length, 1)), width);
  $('points').replaceChildren(...points.map((p, i) => {
    const li = document.createElement('li');
    li.className = p.state;
    li.style.left = `${spots[i]}px`;
    const label = document.createElement('b');
    label.textContent = p.state === 'off'
      ? `${p.error > 0 ? '+' : ''}${number(p.error, 1)} ${t.seconds}` : t[p.state];
    li.append(clock(p.time), label);
    return li;
  }));
}

// spread moves labels apart, so that they do not cover each other.
function spread(at, gap, width) {
  const out = [...at];
  for (let i = 0; i < out.length; i++) out[i] = Math.max(out[i], i ? out[i - 1] + gap : gap / 2);
  for (let i = out.length - 1; i >= 0; i--) out[i] = Math.min(out[i], i < out.length - 1 ? out[i + 1] - gap : width - gap / 2);
  return out;
}

function fail(error) {
  if (error && error.code === 'canceled') {
    state.view = state.saved ? 'done' : 'files';
  } else {
    state.view = 'error';
    state.error = error && error.code ? error : problem(error);
  }
  render();
}

async function attempt(action) {
  try { await action(); } catch (e) { fail(e); }
}

async function add(paths) {
  if (state.view === 'working' || !paths.length) return;
  await attempt(async () => {
    const files = await backend.Inspect(paths, state.video ? state.video.path : '');
    const film = files.find(f => f.kind === 'video');
    if (film && (!state.video || film.path !== state.video.path)) {
      forgetList();
      // The old subtitle was for the old movie, if it came from the list.
      if (picked) state.subtitle = null;
    }
    picked = '';
    const subtitles = files.filter(f => f.kind === 'subtitle');
    if (subtitles.length > 1) {
      // For example a ZIP file with many subtitles: the user selects one.
      finder.search++;
      Object.assign(finder, {
        open: true, status: 'ready', files: true, all: false, movies: [], movie: '',
        items: subtitles.map(f => ({ id: f.path, release: f.name, file: f })),
      });
      state.subtitle = null;
      files.splice(0, files.length, ...(film ? [film] : []));
    } else if (subtitles.length) {
      finder.open = false; // the user has an own subtitle
    }
    for (const f of files) {
      // A subtitle from the same folder is only a suggestion.
      if (f.kind === 'subtitle' && state.subtitle && !paths.includes(f.path)) continue;
      state[f.kind] = f;
    }
    Object.assign(state, { view: 'files', result: null, saved: null, mkv: '', nudge: 0, error: null });
    if (state.video && !state.subtitle && !finder.status) search();
    else render();
  });
}

async function pick(kind) {
  await attempt(async () => {
    const path = await (kind === 'video' ? backend.PickVideo(t.pickVideo) : backend.PickSubtitle(t.pickSubtitle));
    if (path) await add([path]);
  });
}

function begin(stage) {
  work = { stage, fraction: 0, minutesLeft: null, since: Date.now(), from: 0 };
  state.view = 'working';
  render();
}

// Each stage covers a part of the bar: [start, end].
const SHARE = { reading: [0, 0.8], checking: [0.8, 1], listening: [0, 0.97], combining: [0, 1] };

function onProgress(stage, fraction) {
  if (state.view !== 'working') return;
  if (stage === 'listening' && work.stage !== 'listening') {
    // The subtitle inside the movie did not help, so the bar starts again.
    Object.assign(work, { fraction: 0, minutesLeft: null, since: Date.now() });
  }
  work.stage = stage;
  if (SHARE[stage]) {
    const [from, to] = SHARE[stage];
    work.fraction = Math.max(work.fraction, from + (to - from) * fraction);
  }
  const elapsed = (Date.now() - work.since) / 60000;
  if (elapsed > 0.08 && work.fraction > 0.02) work.minutesLeft = Math.round(elapsed / work.fraction - elapsed);
  render();
}

async function match() {
  begin('reading');
  await attempt(async () => {
    state.result = await backend.Match(state.video.path, state.subtitle.path);
    state.nudge = 0;
    if (!state.result.sure) {
      if (picked) tried.add(picked);
      state.view = 'unsure';
      render();
      return;
    }
    await save();
  });
}

async function save() {
  await attempt(async () => {
    const saved = await backend.Save(state.nudge);
    // Later saves replace our own file, so keep the name of the first backup.
    state.saved = { path: saved.path, backup: saved.backup || (state.saved && state.saved.backup) };
    state.view = 'done';
    render();
  });
}

function nudge(ms) {
  state.nudge += ms;
  save();
}

async function combine() {
  begin('combining');
  await attempt(async () => {
    state.mkv = await backend.Combine(state.nudge);
    state.view = 'combined';
    render();
  });
}

function reset() {
  forgetList();
  picked = '';
  Object.assign(state, { view: 'files', video: null, subtitle: null, result: null, saved: null, mkv: '', nudge: 0, error: null });
  render();
}

$('video-pick').onclick = () => pick('video');
$('subtitle-pick').onclick = () => pick('subtitle');
$('earlier').onclick = () => nudge(-100);
$('later').onclick = () => nudge(100);
$('mkv').onclick = combine;
$('search').onsubmit = e => {
  e.preventDefault();
  search($('query').value);
};
$('movie').onchange = e => search('', e.target.value);
$('more').onclick = () => {
  finder.all = true;
  render();
  // The button is gone now, so the keyboard goes on with the first new row.
  $('choices').querySelectorAll('button')[firstRows]?.focus();
};
$('elsewhere-button').onclick = () => backend.OpenSubSource($('query').value);
$('update').onclick = () => backend.InstallUpdate();
for (const b of document.querySelectorAll('[data-lang]')) {
  b.onclick = () => {
    lang = b.dataset.lang;
    t = TEXT[lang];
    localStorage.setItem('language', lang);
    render();
  };
}
window.addEventListener('keydown', e => {
  if (e.key === 'Escape' && state.view === 'working') backend.Cancel();
});
window.addEventListener('resize', render);

const files = document.querySelector('.files');
window.addEventListener('dragover', () => files.classList.toggle('dropping', state.view !== 'working'));
for (const e of ['dragleave', 'drop']) window.addEventListener(e, () => files.classList.remove('dropping'));

window.runtime.EventsOn('progress', onProgress);
window.runtime.OnFileDrop((x, y, paths) => {
  files.classList.remove('dropping');
  add(paths);
}, false);

function onUpdate(version) {
  newVersion = version;
  render();
}
window.runtime.EventsOn('update', onUpdate);

render();
backend.Opened().then(add);
backend.Update().then(onUpdate);
backend.Version().then(v => {
  version = v;
  render();
});
