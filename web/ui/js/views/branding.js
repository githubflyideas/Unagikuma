// Styles and branding (the Settings tab "Buy me a coffee"): the colour
// themes, the default style, each account's own style, and the
// installation's name, logo and browser icon.
import { html, useState, useEffect } from '../lib.js';
import { t, currentLang } from '../i18n.js';
import { get, put, del, api } from '../api.js';
import { useFetch, Loading, ErrorBox, Field, Card, Seg, toast, toastError, setProduct } from '../ui.js';
import { brand, myStyle, setMyStyle, defaultChanged, currentSkin, onSkinChange, setMySkin, previewStyle, setPreviewStyle, previewLogo, setPreviewLogo, onPreviewChange, PREVIEW_LOGO_MAX, currentTheme, themeWord } from '../styles.js';
import { SKINS } from '../skins.js';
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


// SkinPicker: the 100 numbered colour schemes. Click one to use it; its
// number shows beside the logo so favourites can be noted before the set
// is pruned down to the keepers. (Internal names keep "skin" so stored
// preferences survive; the user-facing word is colour scheme.)
// Specials (#101+) carry a designed name; Chinese locales show it in
// Chinese, everywhere else in English.
function skinName(s) {
  const l = currentLang();
  return l === 'zh' || l === 'zh-TW' ? s.name : s.nameEn;
}

function SkinPicker() {
  const [skin, setSkin] = useState(currentSkin());
  useEffect(() => onSkinChange(setSkin), []);
  const pick = (n) => { setMySkin(n).catch((err) => toastError(err)); };
  return html`<${Field} label=${t('ui.skin.title')} hint=${t('ui.skin.hint')}>
    <div class="skin-grid">
      <button type="button" class=${'skin-cell skin-none' + (skin === 0 ? ' on' : '')} aria-pressed=${String(skin === 0)} onClick=${() => pick(0)}>${t('ui.skin.none')}</button>
      ${SKINS.map(s => html`<button type="button" class=${'skin-cell' + (skin === s.n ? ' on' : '')} aria-pressed=${String(skin === s.n)}
        title=${s.name ? skinName(s) : ''} onClick=${() => pick(s.n)}>
        <span class="skin-sw" style=${{ background: `linear-gradient(135deg, ${s.tokens['--side']} 0 30%, ${s.tokens['--bg']} 30% 55%, ${s.tokens['--accent']} 55% 80%, ${s.tokens['--accent2']} 80% 100%)` }}></span>
        ${s.name && html`<span class="skin-n">${skinName(s)}</span>`}</button>`)}
    </div><//>`;
}

// ThemePicker: sixteen colour themes, each with a light and a dark variant.
// A cell shows both (light on the upper left, dark on the lower right, with
// each one's accent); the buttons below choose whether the theme follows
// the device, or stays light or dark. The choice follows the account, like
// the numbered schemes. Status colours do not change with the theme.
function ThemePicker() {
  const [cur, setCur] = useState(currentTheme());
  const [mode, setMode] = useState(cur ? cur.mode : '');
  const [sk, setSk] = useState(currentSkin());
  useEffect(() => onSkinChange((v) => { const c = currentTheme(); setCur(c); setSk(v); if (c) setMode(c.mode); }), []);
  const keep = (word) => setMySkin(word).catch((err) => toastError(err));
  const pick = (id) => keep(themeWord(id, mode));
  const choose = (m) => { setMode(m); if (cur) keep(themeWord(cur.id, m)); };
  return html`<${Field} label=${t('ui.theme')} hint=${t('ui.theme.hint')}>
    <div class="theme-mode"><${Seg} label=${t('ui.theme.mode')} value=${mode} onChange=${choose}
      options=${[['', t('ui.theme.mode.system')], ['light', t('ui.theme.mode.light')], ['dark', t('ui.theme.mode.dark')]]} /></div>
    <div class="skin-grid theme-grid">
      <button type="button" class=${'skin-cell skin-none' + (sk === 0 ? ' on' : '')} aria-pressed=${String(sk === 0)} onClick=${() => keep(0)}>${t('ui.tun.default')}</button>
      ${THEMES.map(x => html`<button type="button" class=${'skin-cell' + (cur && cur.id === x.id ? ' on' : '')} aria-pressed=${String(!!cur && cur.id === x.id)} onClick=${() => pick(x.id)}>
        <span class="theme-sw" style=${{ background: `linear-gradient(135deg, ${x.light['--bg']} 0 50%, ${x.dark['--bg']} 50% 100%)` }}>
          <i style=${{ background: x.light['--accent'] }}></i><i style=${{ background: x.dark['--accent'] }}></i></span>
        <span class="skin-n">${x.name}</span></button>`)}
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
  return html`<div class="col" style=${{ gap: '16px' }}>
    <${Card} title=${t('ui.brand.style_title')}>
      <div class="form">
        <${StyleButtons} label=${t('ui.brand.style_default')} hint=${t('ui.brand.style_hint')} saved=${b.style} onKeep=${setDefault} note=${true} />
        <${MyStyle} label=${t('ui.brand.style_mine')} />
        <${SkinPicker} />
      </div>
    <//>
    <${Card} title=${t('ui.theme')}>
      <div class="form"><${ThemePicker} /></div>
    <//>
    <${Card} title=${t('ui.brand.title')}>
      <form class="form" onSubmit=${save}>
        ${!b.allowed && html`<div class="banner warning"><div class="spacer">${t('ui.brand.locked')}</div><a class="btn sm" href="#/settings/registration">${t('ui.set.tab.registration')}</a></div>`}
        <${Field} label=${t('ui.brand.name')} hint=${t('ui.brand.name_hint')}>
          <div class="row nowrap"><input type="text" maxlength="40" class="spacer" value=${name === null ? b.name : name} placeholder=${b.product}
            onInput=${(e) => setName(e.target.value)} /></div><//>
        <${ImageField} kind="logo" allowed=${b.allowed} has=${b.logo} label=${t('ui.brand.logo')} hint=${t('ui.brand.logo_hint')} onDone=${reload} round=${round} />
        <${ImageField} kind="icon" allowed=${b.allowed} has=${b.icon} label=${t('ui.brand.icon')} hint=${t('ui.brand.icon_hint')} onDone=${reload} round=${round} />
        ${f.data && html`<${Field} label=${t('ui.notice.support_text')} hint=${t('ui.notice.support_hint')}>
          <input type="text" maxlength="120" value=${foot === null ? f.data.text : foot} disabled=${!f.data.allowed}
            placeholder=${t('ui.pub.powered') + ' Unagikuma'} onInput=${(e) => setFoot(e.target.value)} /><//>`}
        <div class="row"><div class="spacer"></div><button class="btn primary" disabled=${name === null && foot === null}>${t('ui.save')}</button></div>
      </form>
    <//>
  </div>`;
}
