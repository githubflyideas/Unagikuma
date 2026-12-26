// The options of a monitor as form controls. What an option is (a switch,
// a list, a time, a credential), its limits and what it depends on come
// from the server (GET /monitor_schema), which holds that table against
// its own validation: nothing here is typed as key=value.
import { html, useState, useRef, useEffect } from '../lib.js';
import { t, has, currentLang, fmtNum } from '../i18n.js';
import { Field, Combo } from '../ui.js';

const isOff = (v) => v === '' || v === 'no' || v === 'off' || v === 'false' || v === '0';
const isOn = (v) => ['yes', 'true', 'on', '1', 'tcp'].includes(String(v).toLowerCase());

// A value kept elsewhere: ${secret:name} or ${env:NAME}.
export const isRef = (v) => /\$\{(secret|env):/.test(v || '');

// optApplies: whether an option means anything next to the others. The
// same reading as probe.Applies on the server, plus the conditions about
// the target and the reading, which the editor knows (cond).
export function optApplies(needs, specs, val, cond) {
  const eff = (k) => val(k) || (specs.find((s) => s.key === k) || {}).default || '';
  const set = (k) => !!val(k) && !isOff(val(k));
  return (needs || '').split(',').every((n) => {
    if (!n) return true;
    if (n[0] === '@') return !!cond[n.slice(1)];
    if (n[0] === '!') return !set(n.slice(1));
    const i = n.indexOf('=');
    if (i > 0) return n.slice(i + 1).split('|').includes(eff(n.slice(0, i)));
    return n.split('|').some(set);
  });
}

// changeOpts sets options and takes along those that meant something only
// with the old values (the SNMPv3 passwords when the version goes back to
// 2c): left behind they would be refused, or look set and do nothing.
export function changeOpts(opts, pairs, specs) {
  const valOf = (list) => (k) => (list.find((o) => o.k === k) || {}).v || '';
  let next = opts.filter((o) => !pairs.some(([k]) => k === o.k));
  for (const [k, v] of pairs) if (v !== '') next.push({ k, v });
  const plain = (needs) => (needs || '').split(',').filter((n) => n[0] !== '@').join(',');
  for (let again = true; again;) {
    again = false;
    for (const o of next) {
      const s = specs.find((x) => x.key === o.k);
      const needs = plain(s && s.needs);
      if (!needs || pairs.some(([k]) => k === o.k)) continue;
      if (optApplies(needs, specs, valOf(opts), {}) && !optApplies(needs, specs, valOf(next), {})) {
        next = next.filter((x) => x !== o);
        again = true;
        break;
      }
    }
  }
  return next;
}

const helpKey = (s) => 'ui.opt.' + (s.help || s.key);
const helpText = (s) => (has(helpKey(s)) ? t(helpKey(s)) : s.key);
export const optLabel = (s) => helpText(s).split(' — ')[0];
const optHint = (s) => { const h = helpText(s).split(' — ').slice(1).join(' — '); return h && h[0].toLocaleUpperCase(currentLang()) + h.slice(1); };
const valueLabel = (s, v) => (has('ui.optv.' + s.key + '.' + v) ? t('ui.optv.' + s.key + '.' + v) : v);

// ---- controls ----

const UNITS = ['ms', 's', 'm', 'h', 'd'];
const UNIT_SECONDS = { ms: 0.001, s: 1, m: 60, h: 3600, d: 86400 };
const inSeconds = (v) => { const m = /^(\d+(?:\.\d+)?)(ms|s|m|h|d)$/.exec(v || ''); return m ? Number(m[1]) * UNIT_SECONDS[m[2]] : NaN; };

// DurationInput: a number and its unit. A time written another way (1h30m)
// stays a text.
export function DurationInput({ value, onValue, min, max, fallback, example, required, label, none }) {
  const m = /^(\d+(?:\.\d+)?)\s*(ms|s|m|h|d)?$/.exec(value || '');
  const like = /(ms|s|m|h|d)$/.exec(fallback || example || '');
  const [unit, setUnit] = useState((m && m[2]) || (like && like[1]) || 's');
  const shown = (m && (m[2] || 's')) || unit;
  if (value && !m) return html`<input type="text" class="ltr" value=${value} aria-label=${label} onInput=${(e) => onValue(e.target.value.trim())} />`;
  const lo = inSeconds(min), hi = inSeconds(max);
  const units = UNITS.filter((u) => u === shown || ((u !== 'ms' || !(lo >= 1)) && !(UNIT_SECONDS[u] > hi) && !(u === 'd' && hi <= 86400)));
  const def = /^(\d+(?:\.\d+)?)(ms|s|m|h|d)$/.exec(fallback || '');
  return html`<div class="unit-box">
    <input type="number" class="ltr" min="0" step="any" value=${m ? m[1] : ''} required=${required} aria-label=${label}
      placeholder=${def && def[2] === shown ? def[1] : def ? '' : none || ''} onInput=${(e) => onValue(e.target.value === '' ? '' : e.target.value + shown)} />
    <select value=${shown} aria-label=${t('ui.unit')} onChange=${(e) => { setUnit(e.target.value); if (m) onValue(m[1] + e.target.value); }}>
      ${units.map((u) => html`<option value=${u}>${t('ui.unit.' + u)}</option>`)}</select>
  </div>`;
}

// NumberInput: a number with what it counts beside it. suffix is part of
// the value (20%); unit only says what the number is.
function NumberInput({ value, onValue, min, max, placeholder, unit, suffix = '', required }) {
  const bare = suffix && value.endsWith(suffix) ? value.slice(0, -suffix.length) : value;
  if (value && !/^-?\d+(\.\d+)?$/.test(bare)) return html`<input type="text" class="ltr" value=${value} onInput=${(e) => onValue(e.target.value.trim())} />`;
  return html`<div class="unit-box">
    <input type="number" class="ltr" min=${min} max=${max} step=${suffix ? 'any' : '1'} value=${bare} placeholder=${placeholder} required=${required}
      onInput=${(e) => onValue(e.target.value === '' ? '' : e.target.value + suffix)} />
    ${unit && html`<span class="unit">${unit}</span>`}
  </div>`;
}

// RateInput: how many in a second, a minute or an hour (20/m).
function RateInput({ value, onValue, placeholder, label }) {
  const m = /^(\d+)\s*\/\s*([smh])$/.exec(value || '');
  const [unit, setUnit] = useState((/\/([smh])$/.exec(value || placeholder || '') || [])[1] || 'm');
  if (value && !m) return html`<input type="text" class="ltr" value=${value} aria-label=${label} onInput=${(e) => onValue(e.target.value.trim())} />`;
  const shown = m ? m[2] : unit;
  return html`<div class="unit-box">
    <input type="number" class="ltr" min="0" step="1" value=${m ? m[1] : ''} aria-label=${label} placeholder=${(/^\d+/.exec(placeholder || '') || [''])[0]}
      onInput=${(e) => onValue(e.target.value === '' ? '' : e.target.value + '/' + shown)} />
    <select value=${shown} aria-label=${t('ui.unit')} onChange=${(e) => { setUnit(e.target.value); if (m) onValue(m[1] + '/' + e.target.value); }}>
      ${['s', 'm', 'h'].map((u) => html`<option value=${u}>/ ${t('ui.unit.' + u)}</option>`)}</select>
  </div>`;
}

// SettingInput is the control for a value of one of the kinds the settings
// have; settingText is that value in words.
export function SettingInput({ kind, value, onValue, min, max, placeholder = '', label }) {
  if (kind === 'duration') return html`<${DurationInput} value=${value} onValue=${onValue} min=${min} max=${max} fallback=${placeholder} label=${label} />`;
  if (kind === 'rate') return html`<${RateInput} value=${value} onValue=${onValue} placeholder=${placeholder} label=${label} />`;
  if (kind === 'bool') {
    const v = value || placeholder;
    return html`<label class="switch"><input type="checkbox" checked=${isOn(v)} aria-label=${label} onChange=${(e) => onValue(e.target.checked ? 'on' : 'off')} /> ${t(isOn(v) ? 'ui.val.on' : 'ui.val.off')}</label>`;
  }
  if (kind === 'int' || kind === 'float') {
    return html`<div class="unit-box"><input type="number" class="ltr" min=${min || undefined} max=${max || undefined} step=${kind === 'int' ? '1' : 'any'} value=${value} placeholder=${placeholder} aria-label=${label} onInput=${(e) => onValue(e.target.value)} /></div>`;
  }
  if (kind === 'time-of-day') return html`<div class="unit-box"><input type="time" class="ltr" value=${value} aria-label=${label} onInput=${(e) => onValue(e.target.value)} /></div>`;
  return html`<input type="text" class="ltr" value=${value} placeholder=${placeholder} aria-label=${label} onInput=${(e) => onValue(e.target.value)} />`;
}

export function settingText(kind, v) {
  const m = /^(\d+(?:\.\d+)?)(ms|s|m|h|d)$/.exec(v || '');
  if (kind === 'duration' && m) return m[1] + ' ' + t('ui.unit.' + m[2]);
  const r = /^(\d+)\/([smh])$/.exec(v || '');
  if (kind === 'rate' && r) return r[1] + ' / ' + t('ui.unit.' + r[2]);
  if (kind === 'bool') return t(isOn(v) ? 'ui.val.on' : 'ui.val.off');
  return kind === 'int' && /^\d+$/.test(v || '') ? fmtNum(Number(v)) : v;
}

// SecretInput: a credential. A stored one is never shown; it can be
// replaced, and the replacement taken back while the form is open.
export function SecretInput({ value, onValue, required, long, login, name }) {
  const [show, setShow] = useState(false);
  const kept = useRef(isRef(value) || value === '***' ? value : '');
  const stored = isRef(value) || value === '***';
  if (stored) {
    const other = /^\$\{(secret|env):(?!mon_)/.test(value) ? value : '';
    return html`<div class="secret-box">
      <span class="secret-kept" title=${value}><span aria-hidden="true">🔒</span> ${other ? html`<code class="ltr">${other}</code>` : t('ui.secret.saved')}</span>
      <button type="button" class="btn sm" onClick=${() => { kept.current = value; onValue(''); }}>${t('ui.secret.replace')}</button>
    </div>`;
  }
  const back = kept.current && html`<button type="button" class="btn sm ghost" onClick=${() => onValue(kept.current)}>${t('ui.secret.keep')}</button>`;
  if (long) {
    return html`<div class="secret-box col"><textarea class="ltr mono" rows="4" value=${value.replace(/\\n/g, '\n')} required=${required} spellcheck="false" autocomplete="off"
      onInput=${(e) => onValue(e.target.value)}></textarea>${back}</div>`;
  }
  const eye = html`<button type="button" class="btn sm" aria-pressed=${String(show)} onClick=${() => setShow(!show)}>${t(show ? 'ui.secret.hide' : 'ui.secret.show')}</button>`;
  if (login) {
    // user:password, asked for as the two things it is.
    const i = value.indexOf(':');
    const user = i < 0 ? value : value.slice(0, i), pass = i < 0 ? '' : value.slice(i + 1);
    const join = (u, p) => onValue(u || p ? u + ':' + p : '');
    return html`<div class="secret-box">
      <input type="text" class="ltr" value=${user} placeholder=${t('ui.field.username')} autocomplete="off" aria-label=${t('ui.field.username')} onInput=${(e) => join(e.target.value.replace(/:/g, ''), pass)} />
      <input type=${show ? 'text' : 'password'} class="ltr" value=${pass} placeholder=${t('ui.field.password')} autocomplete="new-password" aria-label=${t('ui.field.password')} onInput=${(e) => join(user, e.target.value)} />
      ${eye}${back}</div>`;
  }
  return html`<div class="secret-box">
    <input type=${show ? 'text' : 'password'} class="ltr" name=${name} value=${value} required=${required} autocomplete="new-password" spellcheck="false" onInput=${(e) => onValue(e.target.value)} />
    ${eye}${back}</div>`;
}

// MonitorPick chooses other monitors by name or title. A name is taken
// when it is picked from the list or finished, not while it is typed:
// "db" must not get in the way of "db2".
function MonitorPick({ value, onValue, monitors, self, required }) {
  const names = value.split(',').map((x) => x.trim()).filter(Boolean);
  const [q, setQ] = useState('');
  const id = useRef('mp-' + Math.random().toString(36).slice(2));
  const free = monitors.filter((m) => m.name !== self && !names.includes(m.name));
  const add = (text) => {
    const m = free.find((x) => x.name === text || x.title === text);
    if (!m) return setQ(text);
    setQ('');
    onValue([...names, m.name].join(','));
  };
  const titleOf = (n) => (monitors.find((m) => m.name === n) || {}).title || n;
  return html`<div class="col" style=${{ gap: 'var(--sp-1)' }}>
    ${names.length > 0 && html`<div class="chips">${names.map((n) => html`<span class="tag" title=${n}>${titleOf(n)}
      <button type="button" class="linkbtn" aria-label=${t('ui.remove') + ' ' + titleOf(n)} onClick=${() => onValue(names.filter((x) => x !== n).join(','))}>×</button></span>`)}</div>`}
    <input type="text" list=${id.current} value=${q} placeholder=${t('ui.monpick.add')} required=${required && !names.length} autocomplete="off"
      onInput=${(e) => (!e.inputType || e.inputType === 'insertReplacementText' ? add(e.target.value) : setQ(e.target.value))}
      onChange=${(e) => add(e.target.value)} onKeyDown=${(e) => { if (e.key === 'Enter') { e.preventDefault(); add(e.target.value); } }} />
    <datalist id=${id.current}>${free.slice(0, 500).map((m) => html`<option value=${m.name}>${m.title !== m.name ? m.title : ''}</option>`)}</datalist>
  </div>`;
}

// HeaderRows edits header.<name> options, a row each. The value of a
// header that carries a credential is masked and stored like a password.
const secretHeader = (n) => /auth|cookie|token|key|secret/i.test(n);
function HeaderRows({ opts, onReplace }) {
  const read = () => opts.filter((o) => o.k.startsWith('header.')).map((o) => ({ n: o.k.slice(7), v: o.v }));
  const [rows, setRows] = useState(read);
  const put = (next) => {
    setRows(next);
    onReplace(next.filter((r) => /^[A-Za-z0-9-]+$/.test(r.n) && r.v !== '').map((r) => ['header.' + r.n, r.v]));
  };
  const set = (i, patch) => put(rows.map((r, j) => (j === i ? { ...r, ...patch } : r)));
  return html`<div class="col" style=${{ gap: 'var(--sp-2)' }}>
    ${rows.map((r, i) => html`<div class="hdr-row">
      <input type="text" class="ltr" list="hdr-names" value=${r.n} placeholder="Authorization" aria-label=${t('ui.key')} onInput=${(e) => set(i, { n: e.target.value.trim() })} />
      ${secretHeader(r.n) ? html`<${SecretInput} value=${r.v} onValue=${(v) => set(i, { v })} />`
        : html`<input type="text" class="ltr" value=${r.v} aria-label=${t('ui.value')} onInput=${(e) => set(i, { v: e.target.value })} />`}
      <button type="button" class="btn sm ghost" aria-label=${t('ui.remove')} onClick=${() => put(rows.filter((_, j) => j !== i))}>✕</button>
    </div>`)}
    <datalist id="hdr-names">${['Accept', 'Accept-Language', 'Authorization', 'Content-Type', 'Cookie', 'Origin', 'Referer', 'X-Api-Key'].map((n) => html`<option value=${n} />`)}</datalist>
    <div><button type="button" class="btn sm" onClick=${() => put([...rows, { n: '', v: '' }])}>+ ${t('ui.hdr.add')}</button></div>
  </div>`;
}

// OptControl is the control of one option. dflt is what applies when it
// is left alone, as text (empty: nothing does).
function OptControl({ s, value, set, dflt, env }) {
  switch (s.kind) {
    case 'choice': {
      // A value named like a switch is there with the switch only: the time
      // of a round trip, when one is made.
      const known = s.values.filter((v) => v === value || !(env.specs || []).some((x) => x.key === v && x.kind === 'switch') || (!!env.val(v) && !isOff(env.val(v))));
      const list = known.includes(value) || !value ? known : [...known, value];
      return html`<select value=${value} required=${s.required} onChange=${(e) => set(e.target.value)}>
        ${!(s.required && value) && html`<option value="">${dflt ? t('ui.optv.default', { v: valueLabel(s, dflt) }) : t(has('ui.optv.' + s.key + '.unset') ? 'ui.optv.' + s.key + '.unset' : 'ui.optv.unset')}</option>`}
        ${list.map((v) => html`<option value=${v}>${valueLabel(s, v)}</option>`)}</select>`;
    }
    case 'int':
      return html`<${NumberInput} value=${value} onValue=${set} min=${s.min} max=${s.max} placeholder=${dflt} required=${s.required} unit=${s.unit ? t('ui.unit.' + s.unit) : ''} />`;
    case 'percent':
      return html`<${NumberInput} value=${value} onValue=${set} min="0" max="100" suffix="%" unit="%" placeholder=${dflt.replace('%', '')} />`;
    case 'duration':
      return html`<${DurationInput} value=${value} onValue=${set} min=${s.min} max=${s.max} fallback=${dflt} example=${s.example} none=${!dflt && !s.required ? '—' : ''} />`;
    case 'secret':
      return html`<${SecretInput} value=${value} onValue=${set} required=${s.required} long=${s.key === 'key'} login=${s.key === 'basic'} name=${'opt-' + s.key} />`;
    case 'monitors':
      return html`<${MonitorPick} value=${value} onValue=${set} monitors=${env.monitors} self=${env.self} required=${s.required} />`;
    case 'headers':
      return html`<${HeaderRows} opts=${env.opts} onReplace=${env.setHeaders} />`;
    case 'long':
      return html`<textarea class="ltr mono" rows="3" value=${value} placeholder=${s.example} onInput=${(e) => set(e.target.value.replace(/\s*\n\s*/g, ' '))}></textarea>`;
  }
  const ph = dflt || (s.example ? t('ui.mon.opt_example', { v: s.example }) : '');
  if (s.suggest) return html`<${Combo} value=${value} onValue=${set} options=${s.suggest} placeholder=${ph} label=${optLabel(s)} />`;
  return html`<input type="text" class="ltr" value=${value} placeholder=${ph} required=${s.required} onInput=${(e) => set(e.target.value)} />`;
}

// A list of headers, a long text or the members of a group take the whole
// row, after the others.
const isWide = (s) => s.kind === 'headers' || s.kind === 'long' || (s.kind === 'monitors' && s.required);
// textWidth is how wide a text is in a control.
let pen = null;
function textWidth(s) {
  if (!pen) {
    pen = document.createElement('canvas').getContext('2d');
    const cs = getComputedStyle(document.querySelector('input, select') || document.body);
    pen.font = ['font-weight', 'font-size', 'font-family'].map((k) => cs.getPropertyValue(k)).join(' ');
  }
  return pen.measureText(s).width;
}
// A field whose longest choice or whose example does not fit into one
// column of the narrowest grid (236px, less the arrow) takes two.
const isLong = (s, dflt) => (s.kind === 'choice' && [...s.values.map((v) => valueLabel(s, v)), dflt ? t('ui.optv.default', { v: valueLabel(s, dflt) }) : ''].some((x) => textWidth(x) > 190))
  || (s.kind === 'text' && textWidth(s.example ? t('ui.mon.opt_example', { v: s.example }) : '') > 210);

function OptField({ s, env }) {
  const value = env.val(s.key);
  const set = (v) => env.set([[s.key, v]]);
  const dflt = env.defaults[s.key] || s.default || '';
  const err = env.errorOf(s.key);
  if (s.kind === 'switch') {
    const onV = (s.values || ['yes'])[0], offV = (s.values || ['yes', 'no'])[1];
    const on = value ? isOn(value) : isOn(s.default);
    return html`<div class="field opt-cell" data-opt=${s.key}>
      <label class="switch"><input type="checkbox" checked=${on} onChange=${(e) => { const v = e.target.checked ? onV : offV; set(v === (s.default || offV) ? '' : v); }} /> <b>${optLabel(s)}</b></label>
      ${err ? html`<div class="hint err-text">${err}</div>` : html`<div class="hint">${optHint(s)}</div>`}
    </div>`;
  }
  return html`<div class=${'opt-cell' + (isWide(s) ? ' wide' : isLong(s, dflt) ? ' long' : '')} data-opt=${s.key}>
    <${Field} label=${optLabel(s)} hint=${optHint(s)} error=${err}><${OptControl} s=${s} value=${value} set=${set} dflt=${dflt} env=${env} /><//>
  </div>`;
}

// OneOf shows options of which only one can be set as a choice between
// them, and the control of the chosen one.
function OneOf({ group, list, env }) {
  const chosen = list.find((s) => env.val(s.key));
  const must = list.some((s) => s.required);
  const [pick, setPick] = useState('');
  const cur = chosen || list.find((s) => s.key === pick) || (must ? list[0] : null);
  const choose = (k) => { setPick(k); if (chosen && chosen.key !== k) env.set([[chosen.key, '']]); };
  const err = list.map((s) => env.errorOf(s.key)).find(Boolean);
  // What is chosen stands beside the choice, and both need the room.
  const long = cur || list.some((s) => textWidth(optLabel(s)) > 190);
  return html`<div class=${'opt-cell' + (long ? ' long' : '')} data-opt=${list.map((s) => s.key).join(' ')}>
    <${Field} label=${t('ui.optgroup.' + group)} hint=${cur ? optHint(cur) : ''} error=${err}>
      <div class="one-of">
        <select value=${cur ? cur.key : ''} aria-label=${t('ui.optgroup.' + group)} onChange=${(e) => choose(e.target.value)}>
          ${!must && html`<option value="">${t(has('ui.optgroup.' + group + '.none') ? 'ui.optgroup.' + group + '.none' : 'ui.optv.unset')}</option>`}
          ${list.map((s) => html`<option value=${s.key}>${optLabel(s)}</option>`)}</select>
        ${cur && html`<${OptControl} key=${cur.key} s=${{ ...cur, required: must }} value=${env.val(cur.key)} set=${(v) => env.set([[cur.key, v]])} dflt=${cur.default || ''} env=${env} />`}
      </div><//>
  </div>`;
}

// OptGrid lays out the options of one section that apply, or are set.
export function OptGrid({ list, env, two }) {
  const done = new Set();
  const cells = [];
  for (const s of [...list.filter((x) => !isWide(x)), ...list.filter(isWide)]) {
    if (s.one_of) {
      if (done.has(s.one_of)) continue;
      done.add(s.one_of);
      cells.push(html`<${OneOf} key=${s.one_of} group=${s.one_of} list=${list.filter((x) => x.one_of === s.one_of)} env=${env} />`);
    } else {
      cells.push(html`<${OptField} key=${s.key} s=${s} env=${env} />`);
    }
  }
  return cells.length ? html`<div class=${'opt-grid' + (two ? ' cols2' : '')}>${cells}</div>` : null;
}

// OptSection is a part of the form that starts closed and says in one line
// what is set in it. It opens by itself for an option that was refused.
export function OptSection({ id, list, env, children, set: more = [] }) {
  const ref = useRef(null);
  const bad = list.some((s) => env.errorOf(s.key));
  useEffect(() => { if (bad && ref.current) ref.current.open = true; }, [bad]);
  const set = [...list.filter((s) => env.val(s.key) || (s.kind === 'headers' && env.opts.some((o) => o.k.startsWith('header.')))).map(optLabel), ...more];
  if (!list.length && !children) return null;
  let names = set.join(', ');
  try { names = new Intl.ListFormat(currentLang(), { type: 'conjunction', style: 'narrow' }).format(set); } catch { /* the plain list does */ }
  return html`<details class="adv-opts opt-sec" ref=${ref} data-section=${id}>
    <summary>${t('ui.sec.' + id)} <span class=${'small ' + (set.length ? 'opt-set' : 'muted')}>${set.length ? names : t('ui.sec.defaults')}</span></summary>
    <div class="col" style=${{ gap: 'var(--sp-4)', paddingBlock: 'var(--sp-3)' }}>${children}<${OptGrid} list=${list} env=${env} /></div>
  </details>`;
}
