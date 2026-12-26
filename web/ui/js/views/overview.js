// Overview: where a failure is on the way to the targets, every monitor at
// a glance, what needs attention and what was held back.
import { StatusMark, statusOf, headlineText } from '../headline.js';
import { tallyOf } from '../tally.js';
import { html, useState, useRef, useLayoutEffect } from '../lib.js';
import { t, tn, tip, dur, fmtNum, fmtTime } from '../i18n.js';
import { get, post, me } from '../api.js';
import { storageGet, storageSet } from '../storage.js';
import { useFetch, useLive, Card, Loading, ErrorBox, Dot, Ago, Empty, Pill, Seg, msText, reasonText, quorumText, pct, openMonitor, enc, toast, toastError, errText, addQuick, useDocTitle, gwBad, Modal, href } from '../ui.js';
import { ObservationCell, observationSummary } from '../observations.js';
import { IncidentList } from './problems.js';
import { machineNames } from '../by-machine.js';
import { timeMachinePath } from './events.js';


function uplinkStatus(u) {
  switch (u.state) {
    case 'ok': return 'ok';
    case 'wan_down': case 'lan_down': case 'no_route': return 'critical';
    default: return 'pending';
  }
}

// NodesCard lists the probe nodes, like a DNS secondary list: connected,
// and running the current configuration serial.
function NodesCard({ nodes, class: cls }) {
  const online = nodes.filter(n => n.online).length;
  return html`<${Card} class=${cls} title=${t('ui.ov.nodes')} flush actions=${html`<span class="small muted">${t('ui.ov.nodes_online', { online, n: nodes.length })}</span>`}>
    <table class="tbl"><tbody>${nodes.map(n => html`<tr class="click" onClick=${() => { location.hash = '#/nodes'; }}>
      <td class="nowrap"><${Dot} status=${n.online ? 'ok' : (n.last_seen ? 'critical' : 'unknown')} /> <span class="name">${n.name}</span>
        ${n.self && html` <span class="tag">${t('ui.node.self')}</span>`}</td>
      <td class="small muted">${[n.title, n.region].filter(Boolean).join(' · ')}</td>
      <td class="nowrap"><span class="mono ltr small">${n.serial || '–'}</span>${!n.self && n.online && !n.synced && html` <span class="tag warn">${t('ui.node.behind')}</span>`}</td>
      <td class="right nowrap small">${n.self ? '' : msText(n.rtt_ms)}${!n.self && n.online && !n.clock_ok ? html` <span class="warn-text">${t('ui.node.clock')}</span>` : ''}</td>
    </tr>`)}</tbody></table>
  <//>`;
}

export function HealthCard({ health, dns, class: cls }) {
  const h = health;
  const up = h.uplink;
  const gw = h.gateway;
  const hb = h.heartbeat;
  const hbStatus = !hb.configured ? 'pending' : hb.last_error ? 'critical' : 'ok';
  return html`<${Card} class=${cls} title=${t('ui.health.title')} actions=${me.groups ? null : html`<a class="btn sm" href="#/settings/general">${t('ui.health.configure')}</a>`}>
    <div class="health">
      <div class="hitem"><${Dot} status=${uplinkStatus(up)} />
        <div><b>${t('ui.health.uplink')}</b>
          <span>${t('ui.health.uplink.' + up.state)}${up.suspected ? ' · ' + t('ui.health.suspected') : ''}</span>
          ${up.state === 'cannot_judge' && html`<span class="small"> · ${t('ui.health.need_anchors')}</span>`}
        </div></div>
      <div class="hitem"><${Dot} status=${gw.addr ? (gw.ok ? 'ok' : gwBad(gw) ? 'critical' : 'pending') : 'pending'} />
        <div><b>${t('ui.health.gateway')}</b>
          <span class="ltr">${gw.addr || t('ui.health.gw_none')}</span>
          ${gw.addr && gw.ok ? html` · <span class="ltr">${msText(gw.rtt_ms)}</span>` : gw.note ? ' · ' + t('ui.health.gw_note.' + gw.note) : ''}
        </div></div>
      <div class="hitem"><${Dot} status=${h.dns_down ? 'critical' : 'ok'} />
        <div><b>${t('ui.health.dns')}</b><span>${h.dns_down ? t('ui.health.dns_down') : t('ui.health.dns_ok')}</span>
          ${dns && dns.servers && dns.servers.length > 0 && html`<span class="small"> · <span class="ltr">${dns.servers.join(', ')}</span> (${t(dns.custom ? 'ui.health.dns_custom' : 'ui.health.dns_system')})</span>`}</div></div>
      ${me.role !== 'admin' ? html`<div class="hitem"><${Dot} status=${hbStatus} />
        <div><b>${t('ui.health.heartbeat')}</b>
          <span>${!hb.configured ? t('ui.health.hb_off') : hb.last_error ? hb.last_error : html`${t('ui.health.hb_ok')} <${Ago} at=${hb.last_ok} />`}</span>
        </div></div>` : html`<a class="hitem click" href="#/settings/heartbeat"><${Dot} status=${hbStatus} />
        <div><b>${t('ui.health.heartbeat')}</b>
          <span>${!hb.configured ? t('ui.health.hb_off') : hb.last_error ? hb.last_error : html`${t('ui.health.hb_ok')} <${Ago} at=${hb.last_ok} />`}</span>
        </div></a>`}
    </div>
    ${(h.anomalies || []).length > 0 && html`<div class="col" style=${{ marginTop: 'var(--sp-3)' }}>
      ${h.anomalies.map(a => html`<div class="banner error">${t('sys.anomaly.' + a.kind + (a.suspected ? '_suspected' : ''), { gateway: a.detail })} · <${Ago} at=${a.since} /></div>`)}
    </div>`}
    ${h.interrupted && html`<p class="small muted" style=${{ marginBottom: 0 }}>${t('ui.health.interrupted', { duration: dur(h.interrupted.duration_s) })} · <${Ago} at=${h.interrupted.at} /></p>`}
  <//>`;
}

function Channels({ channels, alerting }) {
  if (!channels.length) {
    return html`<${Empty} title=${t('ui.ov.no_channels')}><p>${t('ui.ov.no_channels_hint')}</p><a class="btn primary" href="#/alerts/channels">${t('ui.ov.add_channel')}</a><//>`;
  }
  return html`<table class="tbl">
    <thead><tr><th>${t('ui.channel')}</th><th class="right">${t('ui.ov.sent24h')}</th><th class="right">${t('ui.ov.success')}</th></tr></thead>
    <tbody>${channels.map(c => html`<tr>
      <td><div class="name">${c.name}</div><div class="sub">${c.kind}${c.last_error ? html` · <span class="err-text">${c.last_error}</span>` : ''}</div></td>
      <td class="right">${fmtNum(c.sent_24h)}</td>
      <td class="right">${c.success_rate == null ? '–' : html`<span class=${c.success_rate < 0.95 ? 'err-text' : 'ok-text'}>${pct(c.success_rate, 1)}</span>`}</td>
    </tr>`)}</tbody>
  </table>
  ${!alerting && html`<div class="banner warning" style=${{ margin: 'var(--sp-3)' }}>${t('ui.ov.no_default_chain')}</div>`}`;
}


// ---- where it breaks ----

const BAD_UPLINK = ['wan_down', 'lan_down', 'no_route'];

// hopStates reads one node's path: gateway, uplink, internet gateway.
// "dead" is a hop behind a broken one, "unk" one that cannot be judged,
// "idle" an internet gateway not asked because every internet target
// answers (the targets are checked first, the gateway only when one fails).
function hopStates(p) {
  if (!p.online) return { gw: 'dead', up: 'dead', ex: 'dead', off: true };
  const g = p.gateway || {};
  // A gateway that never answered ping (many routers ignore it) cannot be
  // judged: grey, not red. Red only when it answered before and stopped.
  const gw = !g.addr || g.note === 'container' ? 'unk' : g.ok ? 'ok' : gwBad(g) ? 'bad' : 'unk';
  const up = gw === 'bad' ? 'dead' : p.uplink === 'ok' ? 'ok' : BAD_UPLINK.includes(p.uplink) ? 'bad' : 'unk';
  const ex = up === 'dead' || up === 'bad' ? 'dead' : !p.exit ? 'none' : p.exit.idle ? 'idle' : p.exit.ok ? 'ok' : 'warn';
  return { gw, up, ex };
}

// partOf names a machine's part next to its name: the master of a cluster,
// or the machine whose console this is.
const partOf = (p) => p.master ? t('ui.ov.master') : p.self ? t('ui.node.self') : '';

function countScope(rows) {
  const c = { ok: 0, warn: 0, bad: 0, acked: 0, held: 0 };
  for (const r of rows) {
    if (r.status === 'critical') r.incident && r.incident.acked ? c.acked++ : c.bad++;
    else if (r.status === 'degraded' || r.flags.includes('partial')) c.warn++;
    else if (r.status === 'unknown') c.held++;
    else if (r.status === 'ok') c.ok++;
  }
  return c;
}

function Break({ x, y, label, warn, below }) {
  return html`<g class="fp-break"><circle cx=${x} cy=${y} r="12" fill=${warn ? 'var(--degraded)' : 'var(--critical)'} />
    ${warn ? html`<text x=${x} y=${y + 4} text-anchor="middle" class="warn-mark">!</text>`
      : html`<path d=${`M${x - 5},${y - 5} l10,10 m0,-10 l-10,10`} stroke="#fff" stroke-width="2.4" />`}</g>
    <text class="fp-sub" x=${warn ? x + 18 : x} y=${warn ? y - 6 : below ? y + 30 : y - 18} text-anchor=${warn ? 'start' : 'middle'} style=${{ fill: warn ? 'var(--degraded)' : 'var(--critical)' }}>${label}</text>`;
}

// exitText says what the internet gateway is doing.
function exitText(p, st) {
  if (!p.exit) return '';
  if (st === 'warn') return t('ui.ov.exit_down');
  if (st === 'ok') return msText(p.exit.rtt_ms);
  return '';
}

// The hops' pictures: this machine, the gateway, the way out.
const HOP_ICON = {
  node: 'M4 4.5h12v4.5H4zM4 11h12v4.5H4zM6.5 6.75v.01M6.5 13.25v.01',
  gateway: 'M3.5 10.5h13v5h-13zM6 13v.01M9 13v.01M10 10.5V8M6.5 6.5a5 5 0 0 1 7 0M4.5 4.3a8 8 0 0 1 11 0',
  uplink: 'M10 3a7 7 0 1 0 0 14a7 7 0 0 0 0-14zM3 10h14M10 3c2.5 2 3.5 4.3 3.5 7s-1 5-3.5 7c-2.5-2-3.5-4.3-3.5-7s1-5 3.5-7z',
};

function Hop({ x, y, kind, st }) {
  const cls = { ok: 'ok', bad: 'bad', warn: 'warn', dead: 'dead' }[st] || '';
  return html`<g class=${'fp-hop ' + cls}><rect x=${x - 20} y=${y - 20} width="40" height="40" rx="12" />
    <path class="g" transform=${`translate(${x - 11},${y - 11}) scale(1.1)`} d=${HOP_ICON[kind]} /></g>`;
}

// useWidth is the width an element has now.
function useWidth(ref, first) {
  const [w, set] = useState(first);
  useLayoutEffect(() => {
    const el = ref.current;
    if (!el) return undefined;
    const see = () => { const cs = getComputedStyle(el); const x = Math.floor(el.clientWidth - parseFloat(cs.paddingLeft) - parseFloat(cs.paddingRight)); if (x > 0) set(x); };
    see();
    const ro = new ResizeObserver(see);
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  return w;
}

function FaultPath({ paths, rows }) {
  const lane = 68, top = 44;
  const need = top * 2 + lane * (paths.length - 1) + 64, H = Math.max(need, 226);
  // Drawn at the width there is, not scaled to it: the words keep the size
  // of the page's.
  const ref = useRef(null), W = Math.max(760, useWidth(ref, 1160)), k = W / 1160;
  const bw = Math.min(320, 270 * k), xN = 60 * Math.min(k, 1.2), xB = W - 20 - bw, xU = xN + (xB - xN) * .69, xG = xN + (xB - xN) * .36, bh = 68;
  const mid = H / 2 - 4, spread = Math.max(lane * 0.85, 44);
  const yLan = mid - spread, yWan = mid + spread;
  const laneY = i => mid + (i - (paths.length - 1) / 2) * lane;
  const curve = (x1, y1, x2, y2, cls) => html`<path class=${'fp-line ' + cls} d=${`M${x1},${y1} C${(x1 + x2) / 2},${y1} ${(x1 + x2) / 2},${y2} ${x2},${y2}`} />`;
  const line = (x1, x2, y, cls) => html`<line class=${'fp-line ' + cls} x1=${x1} y1=${y} x2=${x2} y2=${y} />`;
  const lan = rows.filter(r => r.scope === 'lan'), wan = rows.filter(r => r.scope !== 'lan');
  // A hop that cannot be judged (a container hides the gateway) is shown
  // by its targets: they answer, so the way to them works.
  const answer = (list) => countScope(list).ok > 0;
  // A group of targets: its name, how many are in each state, and the same
  // as a bar, whose parts are as long as their share.
  const box = (y, label, list) => {
    const c = countScope(list);
    const parts = [[c.ok, 'var(--ok-mark)'], [c.warn, 'var(--degraded-mark)'], [c.bad, 'var(--critical-mark)'], [c.acked, 'color-mix(in srgb, var(--critical-mark) 45%, var(--panel))'], [c.held, 'var(--maint-mark)']].filter(v => v[0]);
    const sum = parts.reduce((a, v) => a + v[0], 0) || 1, w = bw - 36, x0 = xB + 18, yb = y + bh / 2 - 15;
    const gaps = (parts.length - 1) * 3;
    let x = x0, cx = xB + bw - 18;
    const chips = [...parts].reverse().map(([n, col]) => { const txt = fmtNum(n); cx -= txt.length * 8 + 4; const tx = cx; cx -= 12; const dx = cx + 4; cx -= 8; return { txt, tx, dx, col }; });
    return html`<rect class=${'fp-box' + (c.bad ? ' bad' : c.warn ? ' warn' : '')} x=${xB} y=${y - bh / 2} width=${bw} height=${bh} rx="14" />
      <text class="fp-lbl" x=${x0} y=${y - 8}>${label}</text>
      ${chips.map(v => html`<circle cx=${v.dx} cy=${y - 13} r="4" fill=${v.col} /><text class="fp-num" x=${v.tx + 2} y=${y - 8}>${v.txt}</text>`)}
      ${!parts.length && html`<rect x=${x0} y=${yb} width=${w} height="6" rx="3" fill="var(--empty)" />`}
      ${parts.map(([n, col]) => { const pw = Math.max(6, (w - gaps) * n / sum); const px = Math.min(x, x0 + w - 6); x += pw + 3; return html`<rect x=${px} y=${yb} width=${Math.min(pw, x0 + w - px)} height="6" rx="3" fill=${col} />`; })}`;
  };
  // The internet gateway sits under the internet targets: the master's
  // (or the first online node's) view of it.
  const exNode = paths.find(p => p.self && p.exit) || paths.find(p => p.exit && p.online);
  const exSt = exNode ? hopStates(exNode).ex : '';
  const yEx = yWan + bh / 2 + 18, xEx = xB + 24;
  const h = Math.max(H, yEx + 24);
  return html`<div class="fp-scroll" ref=${ref}><svg width=${W} height=${h} viewBox=${`0 0 ${W} ${h}`} role="group" aria-label=${t('ui.ov.path_title')}>
    <text class="fp-col" x=${xN} y="16" text-anchor="middle">${t('ui.ov.col_node')}</text>
    <text class="fp-col" x=${xG} y="16" text-anchor="middle">${t('ui.health.gateway')}</text>
    <text class="fp-col" x=${xU} y="16" text-anchor="middle">${t('ui.ov.col_uplink')}</text>
    ${paths.map((p, i) => { // the lines of every node first, so none runs over a picture
      const y = laneY(i), s = hopStates(p);
      const lanCls = s.off || s.gw === 'bad' ? 'dead' : s.gw === 'ok' || answer(lan) ? 'ok' : 'unk';
      const wanCls = s.off || s.up === 'bad' || s.up === 'dead' ? 'dead' : s.ex === 'warn' ? 'warn' : s.up === 'ok' || answer(wan) ? 'ok' : 'unk';
      return html`<g>
        ${line(xN + 26, xG - 26, y, s.gw === 'ok' ? 'ok' : s.gw === 'unk' && (answer(lan) || answer(wan)) ? 'ok' : s.gw)}
        ${line(xG + 26, xU - 26, y, s.up === 'ok' ? 'ok' : s.up === 'unk' && answer(wan) ? 'ok' : s.up)}
        ${curve(xG + 26, y - 6, xB - 6, yLan, lanCls)}
        ${curve(xU + 26, y, xB - 6, yWan, wanCls)}
      </g>`;
    })}
    ${paths.map((p, i) => {
      const y = laneY(i), s = hopStates(p);
      const node = s.off ? 'dead' : s.gw === 'bad' || s.up === 'bad' ? 'bad' : s.ex === 'warn' ? 'warn' : 'ok';
      return html`<g>
        ${s.gw === 'bad' && html`<${Break} below x=${(xN + xG) / 2} y=${y} label=${t('ui.ov.break_gateway')} />`}
        ${s.up === 'bad' && html`<${Break} x=${(xG + xU) / 2} y=${y} label=${t(p.self ? 'ui.ov.break_uplink_self' : 'ui.ov.break_uplink_node')} />`}
        ${s.ex === 'warn' && html`<${Break} warn x=${(xU + xB) / 2} y=${y + (yWan - y) / 2} label=${t('ui.ov.break_exit', { addr: p.exit.addr })} />`}
        <${Hop} x=${xN} y=${y} kind="node" st=${node} />
        <text class="fp-lbl" x=${xN + 28} y=${y - 12}>${p.title || p.name}${partOf(p) ? html` <tspan class="fp-sub">${partOf(p)}</tspan>` : ''}${s.off ? html` <tspan class="fp-sub" style="fill:var(--critical)">${t('ui.ov.node_offline')}</tspan>` : ''}</text>
        <${Hop} x=${xG} y=${y} kind="gateway" st=${s.gw} />
        <text class="fp-sub" x=${xG} y=${y + 37} text-anchor="middle">${(p.gateway && p.gateway.addr) || '–'}</text>
        <${Hop} x=${xU} y=${y} kind="uplink" st=${s.up} />
        <text class="fp-sub" x=${xU} y=${y + 37} text-anchor="middle">${p.region || ''}</text>
      </g>`;
    })}
    ${box(yLan, t('ui.ov.lan_targets'), lan)}
    ${box(yWan, t('ui.ov.wan_targets'), wan)}
    ${exNode && html`<g>
      <circle cx=${xEx} cy=${yEx} r="4" fill=${{ ok: 'var(--ok-mark)', idle: 'var(--ok-mark)', warn: 'var(--degraded-mark)' }[exSt] || 'var(--faint)'} />
      <a href="#/settings/gateway"><title>${t('ui.ov.exit_change')}</title>
        <text class="fp-sub fp-link" x=${xEx + 12} y=${yEx + 5}><tspan style=${{ fill: 'var(--text)' }}>${t('ui.ov.col_exit')}</tspan> ${exNode.exit.addr} ✎${exitText(exNode, exSt) ? html` <tspan style=${{ fill: exSt === 'warn' ? 'var(--degraded)' : 'var(--muted)' }}>${exitText(exNode, exSt)}</tspan>` : ''}</text></a>
    </g>`}
  </svg></div>
  <${PathList} paths=${paths} lan=${lan} wan=${wan} />`;
}

// PathList is the diagram for narrow screens: one line of hops per node.
const HOP_STATUS = { ok: 'ok', bad: 'critical', warn: 'degraded', dead: 'paused', unk: 'pending', none: 'pending', idle: 'ok' };

function PathList({ paths, lan, wan }) {
  const hop = (st, label, addr) => html`<span class=${'hop ' + st}><${Dot} status=${HOP_STATUS[st]} />${label}${addr && html` <span class="mono ltr">${addr}</span>`}</span>`;
  const sum = (label, list) => {
    const c = countScope(list);
    return html`<div class="fp-sum"><b>${label}</b>
      ${[['ok', c.ok], ['degraded', c.warn], ['critical', c.bad + c.acked], ['maintenance', c.held]].filter(x => x[1]).map(([s, n]) => html`<span class="nowrap"><${Dot} status=${s} /> ${n}</span>`)}</div>`;
  };
  return html`<div class="fp-list">
    ${paths.map(p => {
      const s = hopStates(p);
      return html`<div class="fp-node">
        <div class="row nowrap"><${Dot} status=${s.off ? 'paused' : s.gw === 'bad' || s.up === 'bad' ? 'critical' : 'ok'} /><b class="ellipsis">${p.title || p.name}</b>
          ${partOf(p) && html`<span class="tag">${partOf(p)}</span>`}${s.off && html`<span class="tag">${t('ui.ov.node_offline')}</span>`}</div>
        <div class="hops">${hop(s.gw, t('ui.health.gateway'), p.gateway && p.gateway.addr)}<i>→</i>${hop(s.up, t('ui.ov.col_uplink'))}<i>→</i>${t('ui.ov.col_targets')}</div>
        ${p.exit && s.ex !== 'dead' && html`<div class="hops">${hop(s.ex, t('ui.ov.col_exit'), p.exit.addr)} <span class="muted">${exitText(p, s.ex)}</span></div>`}
        ${s.gw === 'bad' && html`<div class="small err-text">${t('ui.ov.break_gateway')}</div>`}
        ${s.up === 'bad' && html`<div class="small err-text">${t(p.self ? 'ui.ov.break_uplink_self' : 'ui.ov.break_uplink_node')}</div>`}
        ${s.ex === 'warn' && html`<div class="small warn-text">${t('ui.ov.break_exit', { addr: p.exit.addr })}</div>`}
      </div>`;
    })}
    <div class="fp-sums">${sum(t('ui.ov.lan_targets'), lan)}${sum(t('ui.ov.wan_targets'), wan)}</div>
  </div>`;
}

// storyOf says in one sentence what the diagram shows.
function storyOf(d, rows) {
  const health = d.health || {}, paths = d.paths || [];
  const held = rows.filter(r => r.status === 'unknown').length;
  if ((health.anomalies || []).length) {
    return { cls: 'held', title: t('ui.story.local', { n: held || rows.length }), text: t('ui.story.local_text') };
  }
  const down = paths.find(p => !p.self && p.online && BAD_UPLINK.includes(p.uplink));
  if (down) {
    const n = rows.filter(r => r.scope !== 'lan').length;
    return { cls: 'held', title: t('ui.story.node_down', { node: down.title || down.name, n }), text: t('ui.story.node_down_text') };
  }
  const crit = rows.filter(r => r.status === 'critical' && !(r.incident && r.incident.acked));
  if (crit.length === 1) {
    const r = crit[0];
    return { cls: 'critical', title: t('ui.story.crit_single', { name: r.title }), text: [reasonText(r.reason, r.detail), quorumText(r.quorum)].filter(Boolean).join(' · ') };
  }
  if (crit.length > 1) return { cls: 'critical', title: t('ui.story.crit_several', { n: crit.length }), text: '' };
  const partial = rows.filter(r => r.flags.includes('partial'));
  if (partial.length) return { cls: 'warn', title: t('ui.story.partial', { n: partial.length }), text: t('ui.story.partial_text') };
  const slow = rows.filter(r => r.status === 'degraded');
  if (slow.length) return { cls: 'warn', title: t('ui.story.slow', { n: slow.length }), text: t('ui.story.slow_text') };
  if (paths.length > 1) return { cls: 'ok', title: t('ui.story.ok_cluster', { n: paths.filter(p => p.online).length }), text: t('ui.story.ok_cluster_text') };
  const g = (paths[0] && paths[0].gateway) || {};
  return { cls: 'ok', title: t('ui.story.ok_single'), text: g.addr && g.ok ? t('ui.story.ok_single_text', { gateway: g.addr, rtt: msText(g.rtt_ms) }) : '' };
}

// networkOf says what the checks know about the way out of this host: the
// first hop that does not answer, or that all of them do. Nothing is said
// about a hop that cannot be judged.
function networkOf(paths) {
  const p = paths.find(x => x.self) || paths[0];
  if (!p || !p.online) return null;
  const s = hopStates(p);
  if (s.gw === 'bad') return { st: 'critical', text: t('ui.ov.break_gateway') };
  if (s.up === 'bad') return { st: 'critical', text: t('ui.ov.break_uplink_self') };
  if (s.ex === 'warn') return { st: 'degraded', text: t('ui.ov.break_exit', { addr: p.exit.addr }) };
  if (s.gw === 'ok' && s.up === 'ok') return { st: 'ok', text: t('ui.ov.net_ok') };
  return null;
}

const COUNTS = ['critical', 'degraded', 'unknown', 'unreachable', 'pending', 'maintenance', 'paused', 'ok'];
const MARK = { critical: 'critical', held: 'paused', warn: 'degraded', ok: 'ok' };

// Situation is the page's one conclusion: what is wrong, where, and how many
// monitors are in each state. Each name and number opens what it is about.
function Situation({ d, rows, loaded, machines }) {
  const s = storyOf(d, rows), net = networkOf(d.paths || []);
  const crit = rows.filter(r => r.status === 'critical' && !(r.incident && r.incident.acked));
  const n = {};
  for (const r of rows) n[r.status] = (n[r.status] || 0) + 1;
  const total = d.counts.total || 0;
  // While most of them have not been checked yet, "all is well" would say too much.
  const first = !loaded || !total || n.pending === rows.length || (s.cls === 'ok' && (n.pending || 0) > (n.ok || 0));
  const tl = tallyOf(d.counts, { unhandled: d.unhandled, confirming: d.confirming });
  // The machines are known once the problems are: until then each is named.
  const named = machineNames(crit, machines), only = s.cls === 'critical' && named.length === 1 && named[0].machine;
  const title = first ? headlineText(tl) : s.cls === 'ok' ? tn('ui.head.ok', n.ok || 0)
    : only ? only.name + ' — ' + t('ui.inc.host_open', { n: crit.length, total: Math.max(crit.length, only.total) }) : s.title;
  const names = s.cls === 'critical' && crit.length > 1;
  const said = only ? crit.map(r => ({ row: r, n: 1 })) : named, shown = said.slice(0, 4), more = crit.length - shown.reduce((a, x) => a + x.n, 0);
  return html`<div class=${'situation ' + (first ? 'idle' : s.cls)} role="status">
    <${StatusMark} status=${first ? statusOf(tl) : MARK[s.cls]} size=${52} />
    <div class="sit-text"><h2>${title}</h2>
      <p>${names ? html`<span>${shown.map(({ row: r, machine: m, n: k }, i) => html`${i ? ' · ' : ''}${m ? html`<a href="#/problems" title=${t('ui.inc.host_open', { n: k, total: Math.max(k, m.total) })}>${m.name} (${fmtNum(k)})</a>`
          : html`<a href=${'#/monitors/' + enc(r.name)} title=${reasonText(r.reason, r.detail)}>${r.title}</a>`}`)}${more > 0 && html` · <a href="#/problems">+${fmtNum(more)}</a>`}</span>` : first ? '' : s.text}
        ${net && s.cls !== 'held' && html` <span class=${'sit-net ' + net.st}><${Dot} status=${net.st} />${net.text}</span>`}</p></div>
    <div class="sit-counts">${COUNTS.filter(k => n[k]).map(k => html`<a class=${'sit-n ' + k} href=${'#/monitors?q=' + encodeURIComponent('status:' + k)}><b>${fmtNum(n[k])}</b><span>${t('status.' + k)}</span></a>`)}</div>
  </div>`;
}

// ---- key figures ----

// The four figures an operator asks for first: how available everything
// was (with when it was not), how fast it answers, how much is being
// checked, and whether the alerts go out.
function Figures({ d, rows, beats }) {
  const up = rows.map(r => r.uptime_24h).filter(v => v != null);
  const live = rows.filter(r => !r.disabled && r.interval_s > 0);
  const lat = live.filter(r => r.status === 'ok' || r.status === 'degraded').filter(r => r.latency_ms > 0).sort((a, b) => a.latency_ms - b.latency_ms);
  const slow = lat[lat.length - 1];
  const sent = d.channels.reduce((a, c) => a + (c.sent_24h || 0), 0), failed = d.channels.reduce((a, c) => a + (c.failed_24h || 0), 0);
  // Per slot of the day: how many monitors failed or were slow in it.
  const lists = beats && beats.items ? Object.values(beats.items) : [];
  const slots = (lists[0] || []).map((c, i) => {
    let bad = 0, warn = 0, seen = 0;
    for (const l of lists) {
      const x = l[i];
      if (!x || !x.n) continue;
      seen++;
      if (x.s === 'critical') bad++; else if (x.s === 'degraded') warn++;
    }
    return { t: c.t, bad, warn, seen };
  });
  const top = Math.max(4, ...slots.map(s => s.bad + s.warn));
  return html`<div class="kpis">
    <div class="kpi-c wide"><div class="kpi-t"><span>${t('ui.uptime24h')}</span><b class=${up.length ? '' : 'none'}>${up.length ? pct(up.reduce((a, v) => a + v, 0) / up.length) : t('ui.uptime.collecting')}</b></div>
      <div class="fleet" role="img" aria-label=${t('ui.ov.fig_day')}>${slots.map(s => html`<i class=${!s.seen ? 'none' : s.bad ? 'critical' : s.warn ? 'degraded' : ''}
        style=${{ height: (s.bad + s.warn ? 24 + 76 * (s.bad + s.warn) / top : 14) + '%' }} title=${fmtTime(s.t) + ' · ' + (!s.seen ? t('ui.beats.nodata') : s.bad + s.warn ? t('ui.ov.fig_affected', { n: s.bad + s.warn }) : t('status.ok'))}></i>`)}</div></div>
    <a class="kpi-c" href="#/monitors?sort=-latency"><span>${t('ui.ov.fig_latency')}</span><b>${lat.length ? msText(lat[Math.floor((lat.length - 1) / 2)].latency_ms) : '–'}</b>
      <small title=${slow ? slow.title : ''}>${slow ? t('ui.ov.fig_slowest', { name: slow.title, value: msText(slow.latency_ms) }) : ' '}</small></a>
    <a class="kpi-c" href="#/monitors"><span>${t('ui.ov.fig_checks')}</span><b>${fmtNum(Math.round(live.reduce((a, r) => a + 60 / r.interval_s, 0)))}</b>
      <small>${tn('ui.ov.n_targets', live.length)}</small></a>
    <a class="kpi-c" href="#/alerts/channels"><span>${t('ui.ov.fig_sent')}</span><b>${fmtNum(sent)}</b>
      <small class=${failed ? 'err-text' : ''}>${sent ? t('ui.ov.success') + ' ' + pct((sent - failed) / sent, 1) : t('ui.ov.fig_channels', { n: d.channels.length })}</small></a>
  </div>`;
}

// ---- every monitor ----

const R = 18, HW = Math.sqrt(3) * R, GAP = 4;

function hexPts(cx, cy, r) {
  const p = [];
  for (let i = 0; i < 6; i++) { const a = Math.PI / 180 * (60 * i - 90); p.push((cx + r * Math.cos(a)).toFixed(1) + ',' + (cy + r * Math.sin(a)).toFixed(1)); }
  return p.join(' ');
}

function slicePath(cx, cy, r, frac) {
  const a0 = -Math.PI / 2, a1 = a0 + frac * 2 * Math.PI, large = frac > .5 ? 1 : 0;
  return `M${cx},${cy} L${cx + r * Math.cos(a0)},${cy + r * Math.sin(a0)} A${r},${r} 0 ${large} 1 ${cx + r * Math.cos(a1)},${cy + r * Math.sin(a1)} Z`;
}

function hexClass(r) {
  const acked = r.status === 'critical' && r.incident && r.incident.acked;
  const st = { degraded: 'degraded', critical: 'critical', maintenance: 'maintenance', ok: 'ok' }[r.status]
    || (r.status === 'unknown' ? (r.unknown_reason === 'local_network' ? 'held' : 'unknown') : 'idle');
  return ['hex', st, acked ? 'acked' : '', r.flags.includes('weak') ? 'weak' : ''].join(' ');
}

export function Hive({ rows }) {
  const [tip, setTip] = useState(null);
  const groups = [];
  const by = {};
  for (const r of rows) {
    const g = r.group || r.area || '';
    if (!by[g]) { by[g] = []; groups.push(g); }
    by[g].push(r);
  }
  groups.sort((a, b) => (a === '') - (b === '') || a.localeCompare(b));
  // One group has the whole width to itself; several share it.
  const one = groups.length === 1, PER = one ? 17 : 8;
  return html`<div class=${'hive' + (one ? ' one' : '')}>${groups.map(g => {
    const list = by[g], n = Math.min(PER, list.length), lines = Math.ceil(list.length / PER);
    const w = n * (HW + GAP) + (lines > 1 ? HW / 2 : 0) + 6, h = lines * (R * 1.5 + GAP) + R * 0.6 + 6;
    const bad = list.filter(r => r.status === 'critical').length;
    return html`<div>
      <h4>${g || t('ui.ov.ungrouped')} <small>${list.length}${bad ? html` · <span class="err-text">${tn('ui.ov.n_down', bad)}</span>` : ''}</small></h4>
      <svg width=${w} height=${h} viewBox=${`0 0 ${w} ${h}`} role="group" aria-label=${g || t('ui.ov.ungrouped')}>${list.map((r, i) => {
        const row = Math.floor(i / PER), c = i % PER;
        const cx = 3 + HW / 2 + c * (HW + GAP) + (row % 2 ? (HW + GAP) / 2 : 0), cy = 3 + R + row * (R * 1.5 + GAP);
        const q = r.quorum, partial = r.flags.includes('partial') && q && q.n;
        const open = () => { setTip(null); openMonitor(r.name); };
        const at = (el) => { const b = el.getBoundingClientRect(); return { r, x: Math.min(b.right + 8, innerWidth - 330), y: b.bottom + 8 }; };
        return html`<g class=${hexClass(r)} role="link" tabindex="0" aria-label=${r.title + ', ' + t('status.' + r.status)} onClick=${open}
          onKeyDown=${(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); open(); } }}
          onFocus=${(e) => setTip(at(e.currentTarget))} onBlur=${() => setTip(null)}
          onMouseMove=${(e) => setTip({ r, x: Math.min(e.clientX + 16, innerWidth - 330), y: e.clientY + 16 })} onMouseLeave=${() => setTip(null)}>
          <polygon class="body" points=${hexPts(cx, cy, R)} />
          ${partial && html`<clipPath id=${'cp-' + i + '-' + g}><polygon points=${hexPts(cx, cy, R - 1)} /></clipPath>
            <path class="slice" clip-path=${`url(#cp-${i}-${g})`} d=${slicePath(cx, cy, R + 2, q.fail / q.n)} />`}
          ${r.status === 'critical' && !(r.incident && r.incident.acked) && html`<path class="sym" d=${`M${cx - 4.5},${cy - 4.5}l9,9m0,-9l-9,9`} />`}
          ${r.status === 'degraded' && html`<path class="sym" d=${`M${cx},${cy - 6}v7m0,5v.01`} />`}
          ${r.status === 'critical' && r.incident && r.incident.acked && html`<text x=${cx} y=${cy + 3} text-anchor="middle">✓</text>`}
          ${r.status === 'unknown' && r.unknown_reason === 'local_network' && html`<text x=${cx} y=${cy + 3} text-anchor="middle">⏸</text>`}
        </g>`;
      })}</svg>
    </div>`;
  })}
  ${tip && html`<div class="hextip" style=${{ left: tip.x + 'px', top: tip.y + 'px' }}>
    <div class="row nowrap"><b class="ellipsis">${tip.r.title}</b><${Pill} status=${tip.r.status} /><span class="tag">${tip.r.depth}</span></div>
    <div class="mono muted ltr" style=${{ margin: 'var(--sp-1) 0' }}>${tip.r.target}</div>
    ${tip.r.status !== 'ok' && (tip.r.reason || tip.r.unknown_reason) && html`<div>${reasonText(tip.r.reason || tip.r.unknown_reason, tip.r.detail)}</div>`}
    ${(tip.r.observations?.rows || []).map(v => html`<div class="row nowrap" style=${{ justifyContent: 'space-between' }}><span class="muted">${v.node_id}</span><${ObservationCell} value=${v} /></div>`)}
  </div>`}
  </div>`;
}

function Matrix({ rows, nodes }) {
 const list = rows.filter(r => r.observations?.rows?.length);
 if (!list.length) return html`<${Empty}>${t('ui.ov.matrix_none')}<//>`;
 const names = [...new Set(list.flatMap(r => r.observations.rows.map(o => o.node_id)))].sort();
 return html`<div class="tbl-wrap"><p class="small muted">${t('ui.node.intro')}</p><table class="tbl"><thead><tr><th>${t('ui.ov.matrix_monitor')}</th>${names.map(n => html`<th>${n}</th>`)}<th>${t('ui.obs.local')}</th></tr></thead>
 <tbody>${list.map(r => {
 const by = Object.fromEntries(r.observations.rows.map(o => [o.node_id, o]));
 return html`<tr class="click" onClick=${() => openMonitor(r.name)}><td>${r.title}<div class="small mono">${observationSummary(r.observations)}</div></td>${names.map(n => html`<td><${ObservationCell} value=${by[n]} /></td>`)}<td><${Pill} status=${r.status} /></td></tr>`;
 })}</tbody></table></div>`;
}

export function Legend() {
  const items = [['color-mix(in srgb, var(--ok-mark) 74%, var(--panel))', 'status.ok'], ['var(--degraded-mark)', 'ui.legend.partial'], ['var(--critical-mark)', 'status.critical'],
    ['var(--maint-mark)', 'ui.legend.held'], ['var(--faint)', 'ui.legend.idle']];
  return html`<div class="legend hide-sm">${items.map(([c, k]) => html`<span><i style=${{ background: c }}></i>${t(k)}</span>`)}</div>`;
}

// ---- first run ----

function onboardDismissed() { return storageGet('unagikuma.onboard') === 'done'; }

// Onboarding walks a new installation through its first monitors, a
// channel, the default policy, who receives alerts and an announcement,
// ticking each step off as it is done.
function Onboarding({ d, reload }) {
  const [text, setText] = useState('');
  const [busy, setBusy] = useState(false);
  const [errs, setErrs] = useState([]);
  const [hidden, setHidden] = useState(onboardDismissed());
  const steps = [(d.counts.total || 0) > 0, d.channels.length > 0, !!d.alerting_configured,
    d.channels.length > 0 && !d.contact_issues, (d.announcements || 0) > 0]; // who receives alerts is asked for once a channel writes to people
  if (hidden || steps.every(Boolean)) return null;
  // A line that cannot be read is named under the box and nothing is added:
  // this step goes away with the first monitor, and the line with it.
  const add = async () => {
    setBusy(true);
    setErrs([]);
    try {
      const p = await post('/quickadd/parse', { text });
      if (p.errors.length) { setErrs(p.errors); setBusy(false); return; }
      let n = 0;
      for (const r of p.records) {
        try { await addQuick(r, 'first monitors'); n++; } catch (e) { toast(r.name + ': ' + errText(e), 'error'); }
      }
      if (n) { toast(t('ui.quick.added', { n })); setText(''); reload(); }
    } catch (e) { toastError(e); }
    setBusy(false);
  };
  const dismiss = () => { storageSet('unagikuma.onboard', 'done'); setHidden(true); };
  // Done steps fold away: only what is left to do is shown.
  // Each step left is one line: what, why (cut short; the whole text is its
  // tooltip) and the action. Only the first step, which takes a list of
  // addresses, keeps a box of its own.
  const step = (i, title, hint, body) => steps[i] ? null : html`<div class=${'ob-step' + (steps[i] ? ' done' : '') + (i === 0 ? ' wide' : '')}>
    <div class="ob-n" aria-label=${steps[i] ? t('ui.ob.done') : t('ui.ob.todo')} title=${steps[i] ? t('ui.ob.done') : t('ui.ob.todo')}>${steps[i] ? '✓' : '!'}</div>
    <div class="ob-b"><b>${title}</b><p class="muted small" title=${hint}>${hint}</p>${!steps[i] && body}</div></div>`;
  const doneN = steps.filter(Boolean).length;
  return html`<${Card} class="ob-card" title=${doneN ? t('ui.ob.title') + ' · ' + t('ui.ob.progress', { done: doneN, n: steps.length }) : t('ui.ob.title')} actions=${html`<button class="btn sm ghost" onClick=${dismiss}>${t('ui.ob.hide')}</button>`}>
    <div class="ob">
      ${step(0, t('ui.ob.s1'), t('ui.ob.s1_hint'), html`<div class="col">
        <textarea class="ltr mono" rows="4" value=${text} onInput=${(e) => setText(e.target.value)} placeholder=${'https://www.example.com\n10.0.0.5:5432\nredis://10.0.0.6\nping 192.168.1.1'}></textarea>
        ${errs.map(e => html`<div class="banner error small">${t('ui.quick.line', { line: e.line })}: ${e.msg}</div>`)}
        <div class="row"><button class="btn primary" disabled=${busy || !text.trim()} onClick=${add}>${t('ui.ob.add')}</button>
          <a class="btn" href="#/config/import">${t('ui.ob.import')}</a></div></div>`)}
      ${step(1, t('ui.ob.s2'), t('ui.ob.s2_hint'), html`<a class="btn sm primary" href="#/alerts/channels">${t('ui.ov.add_channel')}</a>`)}
      ${step(2, t('ui.ob.s3'), t('ui.ob.s3_hint'), steps[1]
        ? html`<a class="btn sm" href="#/alerts/channels">${t('ui.ob.policy')}</a>`
        : html`<a class="btn sm" href="#/alerts/channels">${t('ui.ob.channel_first')}</a>`)}
      ${step(3, t('ui.ob.s4'), t('ui.ob.s4_hint'), html`<a class="btn sm" href="#/alerts/contacts">${t('ui.ob.contacts')}</a>`)}
      ${step(4, t('ui.ob.s5'), t('ui.ob.s5_hint'), html`<a class="btn sm" href="#/notices/pages">${t('ui.ob.announce')}</a>`)}
    </div>
  <//>`;
}

// ---- side ----

// Alerts held back that would otherwise have been sent. A blip that
// recovered before the failure count was never going to alert: it is
// shown apart, for reference, and not counted with them.
const SAVED = [['outage_saved', 'ui.value.outage_saved'], ['outage_merged', 'ui.value.outage_merged'], ['cap_saved', 'ui.value.cap_saved']];
const SOFT = 'soft_filtered';
export const heldCount = (counts) => SAVED.reduce((a, [k]) => a + ((counts && counts[k]) || 0), 0);

// Saved shows the alerts not sent in the last seven days: the total, a
// bar per day, and a row per reason that opens the list of those alerts.
function Saved({ week }) {
  const d = useFetch(() => get('/saved_alerts').catch(() => null), []);
  const [open, setOpen] = useState(null);
  const parts = SAVED.map(([k, label]) => [k, t(label), week[k] || 0]);
  const total = parts.reduce((a, p) => a + p[2], 0);
  const soft = week[SOFT] || 0;
  const mx = Math.max(1, ...parts.map(p => p[2]));
  const days = (d.data && d.data.days) || [];
  const dmx = Math.max(1, ...days.map(x => heldCount(x.counts)));
  const items = ((d.data && d.data.items) || []).filter(x => x.name === open);
  return html`${!total ? html`<p class="muted small" style=${{ margin: 0 }}>${t('ui.value.none')}</p>` : html`<div class="bignum"><strong>${fmtNum(total)}</strong><span class="muted">${t('ui.ov.saved_unit')}</span></div>
    <p class="small" style=${{ margin: '0 0 var(--sp-3)' }}>${t('ui.value.summary', { n: fmtNum(total) })}</p>
    ${days.length > 0 && html`<div class="dbars" role="img" aria-label=${t('ui.value.by_day')}>${days.map(x => html`<div class="dbar" title=${x.day + ': ' + heldCount(x.counts)}>
      <i style=${{ height: (heldCount(x.counts) / dmx * 100) + '%' }}></i><span>${x.day.slice(5).replace('-', '/')}</span></div>`)}</div>`}
    <div class="sbars">${parts.map(([k, l, n]) => html`<button type="button" class="sbar" disabled=${!n} onClick=${() => setOpen(k)} title=${n ? t('ui.value.show') : ''}>
      <span>${l}</span><b class="mono">${fmtNum(n)}</b><div class="track"><i style=${{ width: (n / mx * 100) + '%' }}></i></div></button>`)}</div>`}
    ${soft > 0 && html`<p class="small muted" style=${{ margin: 'var(--sp-3) 0 0' }}><a href="#/" onClick=${(e) => { e.preventDefault(); setOpen(SOFT); }} title=${t('ui.value.soft_tip')}>${t('ui.value.soft_note', { n: fmtNum(soft) })}</a></p>`}
    ${open && html`<${Modal} title=${t('ui.value.' + open)} onClose=${() => setOpen(null)}>
      ${!items.length ? html`<p class="muted small">${t('ui.value.list_none')}</p>` : html`<table class="tbl small">
        <thead><tr><th>${t('ui.time')}</th><th>${t('ui.value.monitor')}</th><th></th></tr></thead>
        <tbody>${items.map(x => html`<tr><td class="nowrap">${fmtTime(x.at)}</td><td><a href=${'#/monitors/' + enc(x.monitor)}>${x.monitor}</a>${x.n > 1 ? ' ×' + x.n : ''}</td>
          <td class="nowrap"><a class="btn sm tm-open" href=${href(timeMachinePath(x.at, x.monitor, open))} title=${tip('ui.tm.open')}>${t('ui.tm.open')}</a></td></tr>`)}</tbody></table>`}
      <p class="small muted">${t('ui.value.hint.' + open)}</p>
    <//>`}`;
}

export function Overview() {
  useDocTitle(t('ui.nav.overview'));
  const [view, setView] = useState('hive');
  const ov = useFetch(() => get('/overview'), []);
  const mons = useFetch(() => get('/monitors'), []);
  const inc = useFetch(() => get('/incidents?state=unhandled'), []);
  const beats = useFetch(() => get('/monitors/heartbeats?range=24h&cells=36').catch(() => null), []);
  useLive(['heartbeat'], beats.reload, 15000);
  useLive(['state', 'incident', 'event'], () => { ov.reload(); mons.reload(); inc.reload(); }, 800);
  if (!ov.data) return html`<div class="page">${ov.error ? html`<${ErrorBox} error=${ov.error} retry=${ov.reload} />` : html`<${Loading} />`}</div>`;
  const d = ov.data;
  const rows = mons.data ? mons.data.items : [];
  const cluster = d.layout === 'cluster';
  // Until there is something to watch and somewhere to send alerts, the
  // first steps lead; after that they wait at the end of the side column.
  const early = !(d.counts.total > 0) || !d.channels.length;
  const steps = html`<${Onboarding} d=${d} reload=${() => { ov.reload(); mons.reload(); }} />`;
  // The conclusion and the path map come first: what is wrong, and where.
  return html`<div class="page">
    ${early && steps}
    <${Card} class="ov-path" flush>
      <${Situation} d=${d} rows=${rows} loaded=${!!mons.data} machines=${inc.data ? inc.data.machines : []} />
      <${FaultPath} paths=${d.paths || []} rows=${rows} />
    <//>
    ${rows.length > 0 && html`<${Figures} d=${d} rows=${rows} beats=${beats.data} />`}
    <div class="grid g-side ov-grid">
      <div class="col" style=${{ gap: 'var(--sp-4)' }}>
        <${Card} class="ov-o1" title=${view === 'matrix' ? t('ui.ov.votes_title') : t('ui.ov.all_monitors')} flush actions=${html`<${Legend} />
          ${cluster && html`<${Seg} value=${view} onChange=${setView} options=${[['hive', t('ui.ov.view_hive')], ['matrix', t('ui.ov.view_matrix')]]} />`}`}>
          ${!mons.data ? html`<${Loading} />` : view === 'matrix' && cluster ? html`<${Matrix} rows=${rows} nodes=${d.paths || []} />` : html`<${Hive} rows=${rows} />`}
        <//>
        ${d.expiring.length > 0 && html`<${Card} class="ov-o3" title=${t('ui.ov.expiring')} flush actions=${html`<a class="btn sm" href="#/expiry">${t('ui.exp.all')}</a>`}>
          <table class="tbl"><tbody>${d.expiring.map(x => html`<tr class="click" onClick=${() => { location.hash = '#/monitors/' + enc(x.monitor); }}>
            <td class="name">${x.title} <span class="tag">${t('ui.exp.kind.' + x.what)}</span></td><td class="right"><span class=${x.days < 7 ? 'err-text' : 'warn-text'}>${tn('ui.ov.days_left', Math.floor(x.days))}</span></td></tr>`)}</tbody></table>
        <//>`}
        <${HealthCard} class="ov-o6" health=${d.health} dns=${d.dns} />
      </div>
      <div class="col" style=${{ gap: 'var(--sp-4)' }}>
        <${Card} class="ov-o2" title=${t('ui.ov.todo')} flush actions=${html`<a class="btn sm" href="#/problems">${t('ui.ov.all_problems')}</a>`}>
          ${inc.data ? html`<${IncidentList} items=${inc.data.items} machines=${inc.data.machines} reload=${() => { inc.reload(); ov.reload(); }} compact empty=${d.confirming > 0 ? html`<b>${t('ui.top.confirming', { n: d.confirming })}</b>${t('ui.inc.confirming_hint')}` : null} />` : html`<${Loading} />`}
        <//>
        <${Card} class="ov-o4" title=${t('ui.ov.saved_title')}><${Saved} week=${d.value_week || {}} /><//>
        ${cluster && html`<${NodesCard} class="ov-o5" nodes=${d.nodes} serial=${d.serial} />`}
        <${Card} class="ov-o7" title=${t('ui.ov.channels')} flush><${Channels} channels=${d.channels} alerting=${d.alerting_configured} /><//>
        ${!early && steps}
        ${d.pending_notifications > 0 && html`<div class="banner info ov-o8">${tn('ui.ov.pending_notifications', d.pending_notifications)}</div>`}
      </div>
    </div>
  </div>`;
}

export { reasonText };
