// localStorage keys are scoped by installation so two consoles on the
// same host (different ports) keep their own language, style and view.

function installPrefix() {
  const id = (document.documentElement.dataset.install || '').replace(/[^0-9A-Za-z_-]/g, '');
  return id;
}

export function storageKey(k) {
  const id = installPrefix();
  if (!id || !k.startsWith('unagikuma.')) return k;
  return 'unagikuma.' + id + k.slice('unagikuma'.length);
}

export function storageGet(k) {
  try {
    return localStorage.getItem(storageKey(k));
  } catch { return null; }
}

export function storageSet(k, v) {
  try { localStorage.setItem(storageKey(k), v); } catch { /* unavailable */ }
}

// Session storage: what lives only as long as this browser tab (a preview
// that is not kept).
export function sessionGet(k) {
  try { return sessionStorage.getItem(storageKey(k)); } catch { return null; }
}

export function sessionSet(k, v) {
  try {
    if (v === null || v === '') sessionStorage.removeItem(storageKey(k)); else sessionStorage.setItem(storageKey(k), v);
  } catch { /* unavailable or full */ }
}
