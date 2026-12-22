const $ = id => document.getElementById(id);
const backend = window.go.main.App;

let lang = localStorage.getItem('language') || (navigator.language.startsWith('en') ? 'en' : 'id');
let t = TEXT[lang];

// view: "files", "working", "unsure", "done", "combined" or "error"
const state = { view: 'files', video: null, subtitle: null, result: null, saved: null, mkv: '', nudge: 0, error: null };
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
  return [t.lines(number(s.lines)), t[s.language]].filter(Boolean).join(', ');
}

// message returns the title and the text for the current view.
function message() {
  const { view, video, subtitle, result } = state;
  switch (view) {
    case 'working': {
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
  if (video) return [t.needSubtitle, t.needText];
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

  renderActions();
}

function renderActions() {
  const ready = state.video && state.subtitle;
  const buttons = {
    files: [['main', t.match, match, !ready]],
    error: ready ? [['main', t.match, match]] : [],
    working: [['plain', t.cancel, () => backend.Cancel()]],
    unsure: [['main', t.other, () => pick('subtitle')], ['plain', t.saveAnyway, () => save()]],
    done: [['main', t.play, () => attempt(backend.Play)], ['plain', t.reveal, () => attempt(backend.Reveal)], ['plain', t.again, reset]],
    combined: [['main', t.reveal, () => attempt(backend.Reveal)], ['plain', t.again, reset]],
  }[state.view];

  // Keep the same elements while the labels stay the same, so that progress
  // updates do not take away the keyboard focus.
  const key = JSON.stringify([state.view, ...buttons.map(b => [b[1], !!b[3]])]);
  const box = $('actions');
  if (box.dataset.key === key) return;
  box.dataset.key = key;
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
    state.error = error && error.code ? error : { code: 'other', detail: String(error) };
  }
  render();
}

async function attempt(action) {
  try { await action(); } catch (e) { fail(e); }
}

async function add(paths) {
  if (state.view === 'working' || !paths.length) return;
  await attempt(async () => {
    const files = await backend.Inspect(paths);
    for (const f of files) {
      // A subtitle from the same folder is only a suggestion.
      if (f.kind === 'subtitle' && state.subtitle && !paths.includes(f.path)) continue;
      state[f.kind] = f;
    }
    Object.assign(state, { view: 'files', result: null, saved: null, mkv: '', nudge: 0, error: null });
    render();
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
  Object.assign(state, { view: 'files', video: null, subtitle: null, result: null, saved: null, mkv: '', nudge: 0, error: null });
  render();
}

$('video-pick').onclick = () => pick('video');
$('subtitle-pick').onclick = () => pick('subtitle');
$('earlier').onclick = () => nudge(-100);
$('later').onclick = () => nudge(100);
$('mkv').onclick = combine;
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

render();
backend.Opened().then(add);
