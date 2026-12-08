// Styles and branding: the default style, each account's own style, and
// the installation's name, logo and browser icon.
import { html, useState, useEffect } from '../lib.js';
import { t, currentLang } from '../i18n.js';
import { get, put, del, api } from '../api.js';
import { useFetch, Loading, ErrorBox, Field, Card, toast, toastError, setProduct } from '../ui.js';
import { brand, myStyle, setMyStyle, defaultChanged, currentSkin, onSkinChange, setMySkin } from '../styles.js';
import { SKINS } from '../skins.js';
import { SupportFooter } from './notices.js';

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

function styleOptions(selected) {
  return brand.styles.map(s => html`<option value=${s.id} disabled=${!s.allowed}>${styleName(s.id)}</option>`);
}

// MyStyle lets anyone pick the style they see; it follows their account.
export function MyStyle({ label }) {
  const [v, setV] = useState(myStyle());
  const change = async (id) => {
    const old = v;
    setV(id);
    try { await setMyStyle(id); } catch (err) { setV(old); toastError(err); }
  };
  return html`<${Field} label=${label || t('ui.style')} hint=${t('ui.style.hint')}>
    <select value=${v} onChange=${(e) => change(e.target.value)}>
      <option value="">${t('ui.style.follow', { name: styleName(brand.style) })}</option>
      ${styleOptions(v)}
    </select><//>`;
}

function ImageField({ kind, has, label, hint, onDone, round }) {
  const [busy, setBusy] = useState(false);
  const upload = async (e) => {
    const f = e.target.files && e.target.files[0];
    e.target.value = '';
    if (!f) return;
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
      ${has ? html`<img src=${'api/v1/branding/' + kind + '/preview?r=' + round} alt="" />` : html`<span class="brand-none small muted">${t('ui.brand.none')}</span>`}
      <label class="btn sm">${t('ui.brand.upload')}<input type="file" accept="image/png,image/jpeg,image/gif" hidden disabled=${busy} onChange=${upload} /></label>
      ${has && html`<button type="button" class="btn sm ghost" onClick=${remove}>${t('ui.brand.remove')}</button>`}
    </div><//>`;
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
        title=${'#' + s.n + (s.name ? ' ' + skinName(s) : '')} onClick=${() => pick(s.n)}>
        <span class="skin-sw" style=${{ background: `linear-gradient(135deg, ${s.tokens['--side']} 0 30%, ${s.tokens['--bg']} 30% 55%, ${s.tokens['--accent']} 55% 80%, ${s.tokens['--accent2']} 80% 100%)` }}></span>
        <span class="skin-n">#${s.n}${s.name ? ' ' + skinName(s) : ''}</span></button>`)}
    </div><//>`;
}

export function Branding() {
  const d = useFetch(() => get('/branding'), []);
  const [name, setName] = useState(null);
  const [round, setRound] = useState(0);
  if (!d.data) return d.error ? html`<${ErrorBox} error=${d.error} />` : html`<${Loading} />`;
  const b = d.data;
  const reload = () => { setRound(round + 1); d.reload(); };
  const setDefault = async (id) => {
    try { await put('/branding', { style: id }); defaultChanged(id); toast(t('ui.saved')); d.reload(); } catch (err) { toastError(err); }
  };
  const saveName = async (e) => {
    e.preventDefault();
    try {
      const r = await put('/branding', { name: name === null ? b.name : name });
      if (r.allowed) setProduct(r.name || r.product);
      toast(t('ui.saved')); setName(null); d.reload();
    } catch (err) { toastError(err); }
  };
  return html`<div class="col" style=${{ gap: '16px' }}>
    <${Card} title=${t('ui.brand.style_title')}>
      <div class="form">
        <${Field} label=${t('ui.brand.style_default')} hint=${t('ui.brand.style_hint')}>
          <select value=${b.style} onChange=${(e) => setDefault(e.target.value)}>${styleOptions(b.style)}</select><//>
        <${MyStyle} label=${t('ui.brand.style_mine')} />
        <${SkinPicker} />
        ${b.style_trial && b.style_trial.state === 'active' && html`<p class="small muted" style=${{ margin: 0 }}>${t('ui.style.trial', { days: b.style_trial.days_left })}</p>`}
        ${b.style_trial && b.style_trial.state === 'ended' && html`<p class="small warn-text" style=${{ margin: 0 }}>${t('ui.style.trial_ended')} ${t('ui.reg.contact')}</p>`}
      </div>
    <//>
    <${Card} title=${t('ui.brand.title')}>
      <form class="form" onSubmit=${saveName}>
        ${!b.allowed && html`<div class="banner warning"><div class="spacer">${t('ui.brand.locked')}</div><a class="btn sm" href="#/settings/registration">${t('ui.set.tab.registration')}</a></div>`}
        <${Field} label=${t('ui.brand.name')} hint=${t('ui.brand.name_hint')}>
          <div class="row nowrap"><input type="text" maxlength="40" class="spacer" value=${name === null ? b.name : name} placeholder=${b.product}
            onInput=${(e) => setName(e.target.value)} /><button class="btn primary">${t('ui.save')}</button></div><//>
        <${ImageField} kind="logo" has=${b.logo} label=${t('ui.brand.logo')} hint=${t('ui.brand.logo_hint')} onDone=${reload} round=${round} />
        <${ImageField} kind="icon" has=${b.icon} label=${t('ui.brand.icon')} hint=${t('ui.brand.icon_hint')} onDone=${reload} round=${round} />
      </form>
    <//>
    <${SupportFooter} />
  </div>`;
}
