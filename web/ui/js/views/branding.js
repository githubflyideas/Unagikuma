// Styles and branding (the Settings tab "Buy me a coffee"): the colour
// themes, the default style, each account's own style, and the
// installation's name, logo and browser icon.
import { html, useState, useEffect } from '../lib.js';
import { t, currentLang } from '../i18n.js';
import { get, put, del, api } from '../api.js';
import { useFetch, Loading, ErrorBox, Field, Card, Seg, toast, toastError, setProduct } from '../ui.js';
import { brand, myStyle, setMyStyle, defaultChanged, currentSkin, onSkinChange, setMySkin, parseTheme, installThemeOf, setInstallTheme, previewStyle, setPreviewStyle, previewLogo, previewTheme, setPreviewTheme, BRAND_THEME, setPreviewLogo, onPreviewChange, PREVIEW_LOGO_MAX, themeWord } from '../styles.js';
import { THEMES } from '../themes.js';

// A style is named by its theme pack (theme.json) in the console's
// language, in English where it has no name there; Classic is named by the
// console's own texts.
function styleName(id) {
  const s = brand.styles.find(x => x.id === id);
  if (s && s.names) return s.names[currentLang()] || s.names.en || id;
  const k = 'ui.style.' + id;
  const v = t(k);
  return v === k ? id : v;
}

// StyleButtons: one button per style. A style this installation may keep is
// applied at once and kept; a registered one is only looked at: it is shown
// in this tab, nothing is saved, and the line below says so.
function StyleButtons({ label, hint, saved, follow, onKeep, note }) {
  const [, bump] = useState(0);
  useEffect(() => onPreviewChange(() => bump(n => n + 1)), []);
  const pv = previewStyle();
  const shown = pv || saved;
  const pick = async (s) => {
    if (s.allowed) { setPreviewStyle(''); await onKeep(s.id); } else setPreviewStyle(s.id);
  };
  return html`<${Field} label=${label} hint=${hint}>
    <div class="style-btns" role="group" aria-label=${label}>
      ${follow !== undefined && html`<button type="button" class=${'style-btn' + (shown === '' ? ' on' : '')} aria-pressed=${String(shown === '')}
        onClick=${() => { setPreviewStyle(''); onKeep(''); }}>${t('ui.style.follow', { name: styleName(brand.style) })}</button>`}
      ${brand.styles.map(s => html`<button type="button" class=${'style-btn' + (shown === s.id ? ' on' : '') + (s.allowed ? '' : ' locked')} aria-pressed=${String(shown === s.id)}
        onClick=${() => pick(s)}>${styleName(s.id)}${!s.allowed && html` <span class="style-tag">${t('ui.style.preview_tag')}</span>`}</button>`)}
    </div>
    ${pv && note && html`<p class="small muted preview-note">${t('ui.style.preview_note')}
      <a href="#/settings/registration">${t('ui.set.tab.registration')}</a>
      <button type="button" class="btn sm ghost" onClick=${() => setPreviewStyle('')}>${t('ui.style.preview_stop')}</button></p>`}
  <//>`;
}

// MyStyle lets anyone pick the style they see; it follows their account.
export function MyStyle({ label }) {
  const [v, setV] = useState(myStyle());
  const keep = async (id) => {
    const old = v;
    setV(id);
    try { await setMyStyle(id); } catch (err) { setV(old); toastError(err); }
  };
  return html`<${StyleButtons} label=${label || t('ui.style')} hint=${t('ui.style.hint')} saved=${v} follow="" onKeep=${keep} />`;
}

function ImageField({ kind, has, allowed, label, hint, onDone, round }) {
  const [busy, setBusy] = useState(false);
  const [, bump] = useState(0);
  useEffect(() => onPreviewChange(() => bump(n => n + 1)), []);
  // Without a registration the logo can only be looked at: it is read in
  // the browser, kept for this tab and never sent.
  const preview = !allowed && kind === 'logo';
  const pvLogo = preview ? previewLogo() : '';
  const look = (f) => {
    if (!/^image\/(png|jpeg|gif)$/.test(f.type) || f.size > PREVIEW_LOGO_MAX) { toastError(new Error(t('ui.brand.preview_big'))); return; }
    const r = new FileReader();
    r.onload = () => { if (typeof r.result === 'string') setPreviewLogo(r.result); };
    r.readAsDataURL(f);
  };
  const upload = async (e) => {
    const f = e.target.files && e.target.files[0];
    e.target.value = '';
    if (!f) return;
    if (preview) { look(f); return; }
    setBusy(true);
    try {
      await api('PUT', '/branding/' + kind, f, { 'Content-Type': f.type || 'application/octet-stream' });
      toast(t('ui.saved'));
      onDone();
    } catch (err) { toastError(err); }
    setBusy(false);
  };
  const remove = async () => {
    try { await del('/branding/' + kind); toast(t('ui.saved')); onDone(); } catch (err) { toastError(err); }
  };
  return html`<${Field} label=${label} hint=${hint}>
    <div class="row brand-img">
      ${pvLogo ? html`<img src=${pvLogo} alt="" />` : has ? html`<img src=${'api/v1/branding/' + kind + '/preview?r=' + round} alt="" />` : html`<span class="brand-none small muted">${t('ui.brand.none')}</span>`}
      <label class="btn sm">${preview ? t('ui.brand.try') : t('ui.brand.upload')}<input type="file" accept="image/png,image/jpeg,image/gif" hidden disabled=${busy} onChange=${upload} /></label>
      ${pvLogo ? html`<button type="button" class="btn sm ghost" onClick=${() => setPreviewLogo('')}>${t('ui.style.preview_stop')}</button>`
        : has && html`<button type="button" class="btn sm ghost" onClick=${remove}>${t('ui.brand.remove')}</button>`}
    </div>
    ${pvLogo && html`<p class="small muted preview-note">${t('ui.brand.preview_note')}</p>`}<//>`;
}


// MyTheme: the account's own colour theme, instead of the installation's.
// "Use installation default" (the default) wears whatever the administrator
// picked; otherwise one of the sixteen, following the device or fixed
// light or dark.
// MyTheme: the account's own colour theme. The default green is free; the
// sixteen need registration, and unregistered they are tried in this tab
// only (marked, and never sent to the server).
export function MyTheme() {
  const [own, setOwn] = useState(parseTheme(currentSkin()));
  const [prev, setPrev] = useState(parseTheme(previewTheme()));
  useEffect(() => onSkinChange((v) => { setOwn(parseTheme(v)); setPrev(parseTheme(previewTheme())); }), []);
  const allowed = brand.themes_allowed === true;
  const keep = (word) => {
    const p = parseTheme(word);
    if (p && p.id !== BRAND_THEME && !allowed) { setPreviewTheme(word); return; }
    setPreviewTheme('');
    setMySkin(word).catch((err) => toastError(err));
  };
  const shown = prev || own;
  return html`<${Field} label=${t('ui.theme.mine')} hint=${t('ui.theme.mine_hint')}>
    <div class="row">
      <select aria-label=${t('ui.theme.mine')} value=${shown ? shown.id : ''} onChange=${(e) => keep(e.target.value ? themeWord(e.target.value, shown ? shown.mode : '') : '')}>
        <option value="">${t('ui.theme.use_default')}</option>
        ${THEMES.map(x => html`<option value=${x.id}>${x.name}${allowed ? '' : ' · ' + t('ui.style.preview_tag')}</option>`)}
      </select>
      ${shown && html`<${Seg} label=${t('ui.theme.mode')} value=${shown.mode} onChange=${(m) => keep(themeWord(shown.id, m))}
        options=${[['', t('ui.theme.mode.system')], ['light', t('ui.theme.mode.light')], ['dark', t('ui.theme.mode.dark')]]} />`}
    </div><//>`;
}

// ThemePicker: sixteen colour themes, each with a light and a dark variant.
// A cell shows both (light on the upper left, dark on the lower right, with
// each one's accent); the buttons above choose whether the theme follows
// the device, or stays light or dark. Every theme is free, and a click
// keeps it at once as the installation's colour theme: everyone without a
// theme of their own wears it, and so do the public status pages.
// Status colours do not change with the theme.
function ThemePicker({ allowed }) {
  const [cur, setCur] = useState(installThemeOf());
  const [mode, setMode] = useState(cur ? cur.mode : '');
  const [prev, setPrev] = useState(parseTheme(previewTheme()));
  useEffect(() => onSkinChange(() => {
    const c = installThemeOf(); setCur(c); if (c) setMode(c.mode);
    setPrev(parseTheme(previewTheme()));
  }), []);
  // The default green is free. A colour of the sixteen is kept only where
  // the installation is registered; unregistered, it is tried in this tab.
  const keep = async (word) => {
    const id = parseTheme(word) ? parseTheme(word).id : '';
    if (id && id !== BRAND_THEME && !allowed) { setPreviewTheme(word); return; }
    setPreviewTheme('');
    try {
      await put('/branding', { theme: word });
      setInstallTheme(word);
    } catch (err) { toastError(err); }
  };
  const shown = prev || cur;
  const choose = (m) => {
    setMode(m);
    if (shown) keep(themeWord(shown.id, m));
  };
  return html`<${Field} label=${t('ui.theme.mode')} hint=${t('ui.theme.hint')}>
    <div class="theme-mode"><${Seg} label=${t('ui.theme.mode')} value=${mode} onChange=${choose}
      options=${[['', t('ui.theme.mode.system')], ['light', t('ui.theme.mode.light')], ['dark', t('ui.theme.mode.dark')]]} /></div>
    <div class="skin-grid theme-grid">
      <button type="button" class=${'skin-cell skin-none' + (shown && shown.id === BRAND_THEME ? ' on' : '')} aria-pressed=${String(!!shown && shown.id === BRAND_THEME)} onClick=${() => keep(themeWord(BRAND_THEME, mode))}>${t('ui.tun.default')}</button>
      ${THEMES.map(x => html`<button type="button" class=${'skin-cell' + (shown && shown.id === x.id ? ' on' : '') + (allowed ? '' : ' locked')} aria-pressed=${String(!!shown && shown.id === x.id)} onClick=${() => keep(themeWord(x.id, mode))}>
        <span class="theme-sw" style=${{ background: `linear-gradient(135deg, ${x.light['--bg']} 0 50%, ${x.dark['--bg']} 50% 100%)` }}>
          <i style=${{ background: x.light['--accent'] }}></i><i style=${{ background: x.dark['--accent'] }}></i></span>
        <span class="skin-n">${x.name}</span>${!allowed && html` <span class="style-tag">${t('ui.style.preview_tag')}</span>`}</button>`)}
    </div><//>`;
}

export function Branding() {
  const d = useFetch(() => get('/branding'), []);
  const f = useFetch(() => get('/status_support'), []);
  const [name, setName] = useState(null);
  const [foot, setFoot] = useState(null);
  const [round, setRound] = useState(0);
  if (!d.data) return d.error ? html`<${ErrorBox} error=${d.error} />` : html`<${Loading} />`;
  const b = d.data;
  const reload = () => { setRound(round + 1); d.reload(); };
  const setDefault = async (id) => {
    try { await put('/branding', { style: id }); defaultChanged(id); toast(t('ui.saved')); d.reload(); } catch (err) { toastError(err); }
  };
  // The name and the status page footer are one brand: one form, one Save.
  const save = async (e) => {
    e.preventDefault();
    try {
      if (name !== null) {
        const r = await put('/branding', { name });
        if (r.allowed) setProduct(r.name || r.product);
        setName(null); d.reload();
      }
      if (foot !== null) { await put('/status_support', { text: foot }); setFoot(null); f.reload(); }
      toast(t('ui.saved'));
    } catch (err) { toastError(err); }
  };
  return html`<div class="col" style=${{ gap: 'var(--sp-4)' }}>
    <${Card} title=${t('ui.brand.style_title')}>
      <div class="form">
        <${StyleButtons} label=${t('ui.brand.style_default')} hint=${t('ui.brand.style_hint')} saved=${b.style} onKeep=${setDefault} note=${true} />
        <${MyStyle} label=${t('ui.brand.style_mine')} />
      </div>
    <//>
    <${Card} title=${t('ui.theme')}>
      <div class="form"><${ThemePicker} allowed=${b.allowed} /></div>
    <//>
    <${Card} title=${t('ui.brand.title')}>
      <form class="form grid" onSubmit=${save}>
        ${!b.allowed && html`<div class="banner warning"><div class="spacer">${t('ui.brand.locked')}</div><a class="btn sm" href="#/settings/registration">${t('ui.set.tab.registration')}</a></div>`}
        <${Field} label=${t('ui.brand.name')} hint=${t('ui.brand.name_hint')}>
          <div class="row nowrap"><input type="text" maxlength="40" class="w-md" value=${name === null ? b.name : name} placeholder=${b.product}
            onInput=${(e) => setName(e.target.value)} /></div><//>
        <${ImageField} kind="logo" allowed=${b.allowed} has=${b.logo} label=${t('ui.brand.logo')} hint=${t('ui.brand.logo_hint')} onDone=${reload} round=${round} />
        <${ImageField} kind="icon" allowed=${b.allowed} has=${b.icon} label=${t('ui.brand.icon')} hint=${t('ui.brand.icon_hint')} onDone=${reload} round=${round} />
        ${f.data && html`<${Field} label=${t('ui.notice.support_text')} hint=${t('ui.notice.support_hint')}>
          <input type="text" maxlength="120" class="w-lg" value=${foot === null ? f.data.text : foot} disabled=${!f.data.allowed}
            placeholder=${t('ui.pub.powered') + ' Unagikuma'} onInput=${(e) => setFoot(e.target.value)} /><//>`}
        <div class="row"><div class="spacer"></div><button class="btn primary" disabled=${name === null && foot === null}>${t('ui.save')}</button></div>
      </form>
    <//>
  </div>`;
}
