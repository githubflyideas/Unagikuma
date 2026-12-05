// Host-list import eval: what an administrator gets when a list of hosts is
// fetched from another system and turned into monitors, through the public
// API only. Each check is one behaviour; `t` is built by run.js.
//
// The list: {"hosts":[{"id","address", and optionally "name","device",
// "description","room","tags","group","type","port"}]}. Preview reads it
// (from "data" or from a "url"), import creates monitors for the kinds the
// administrator chose. Monitor names are <id>-ping, <id>-snmp and
// <id>-<kind>-<port> for ssh, tcp, http, https.
const sha = (s) => require("crypto").createHash("sha256").update(s).digest("hex");
const L = (...hosts) => JSON.stringify({ hosts });
const kinds = (h) => (h.suggest || []).map((s) => s.kind).sort().join(",");

const C = [];
const check = (id, run) => C.push({ id, run });

// ---- access: only an administrator
check("access-preview-anonymous", async (t) => {
  const r = await t.raw("POST", "/api/v1/hostlist/preview", { data: L({ id: "x", address: "10.9.0.1" }) });
  t.eq(r.status, 401);
});
check("access-preview-read-token", async (t) => {
  const r = await t.as(t.readToken, "POST", "/api/v1/hostlist/preview", { data: L({ id: "x", address: "10.9.0.1" }) });
  t.eq(r.status, 403);
});
check("access-import-anonymous", async (t) => {
  const r = await t.raw("POST", "/api/v1/hostlist/import", { items: [] });
  t.eq(r.status, 401);
});
check("access-import-read-token", async (t) => {
  const r = await t.as(t.readToken, "POST", "/api/v1/hostlist/import", { items: [{ id: "x", address: "10.9.0.1", adds: [{ kind: "ping" }] }] });
  t.eq(r.status, 403);
  t.ok(!t.line(await t.cfg(), "x-ping"), "a monitor was created");
});

// ---- reading a list
check("parse-minimal", async (t) => {
  const r = await t.preview({ data: L({ id: "p1", address: "10.9.1.1" }) });
  t.eq(r.status, 200);
  t.eq(r.json.hosts.length, 1);
  t.eq(r.json.hosts[0].id, "p1");
  t.eq(r.json.hosts[0].address, "10.9.1.1");
  t.eq((r.json.skipped || []).length, 0);
});
check("parse-ipv6-and-hostname", async (t) => {
  const r = await t.preview({ data: L({ id: "p2", address: "fd00::2" }, { id: "p3", address: "sw1.corp.example" }) });
  t.eq(r.json.hosts.length, 2);
});
check("parse-missing-id-skipped-others-kept", async (t) => {
  const r = await t.preview({ data: L({ address: "10.9.1.4" }, { id: "p4", address: "10.9.1.5" }) });
  t.eq(r.json.hosts.length, 1);
  t.eq(r.json.skipped.length, 1);
  t.ok(r.json.skipped[0].reason, "no reason given");
});
check("parse-missing-address-skipped", async (t) => {
  const r = await t.preview({ data: L({ id: "p5" }, { id: "p6", address: "10.9.1.6" }) });
  t.eq(r.json.hosts.length, 1);
  t.eq(r.json.skipped.length, 1);
});
check("parse-duplicate-id-skipped", async (t) => {
  const r = await t.preview({ data: L({ id: "p7", address: "10.9.1.7" }, { id: "p7", address: "10.9.1.8" }) });
  t.eq(r.json.hosts.length, 1);
  t.eq(r.json.hosts[0].address, "10.9.1.7");
  t.eq(r.json.skipped.length, 1);
});
check("parse-bad-ids-skipped", async (t) => {
  const r = await t.preview({ data: L(...["bad id", "a/b", "-lead", "q;r", 'x"y'].map((id) => ({ id, address: "10.9.1.9" }))) });
  t.eq(r.json.hosts.length, 0);
  t.eq(r.json.skipped.length, 5);
});
check("parse-id-48-ok", async (t) => {
  const r = await t.preview({ data: L({ id: "a".repeat(48), address: "10.9.1.10" }) });
  t.eq(r.json.hosts.length, 1);
});
check("parse-id-49-skipped", async (t) => {
  const r = await t.preview({ data: L({ id: "a".repeat(49), address: "10.9.1.10" }) });
  t.eq(r.json.hosts.length, 0);
  t.eq(r.json.skipped.length, 1);
});
check("parse-bad-addresses-skipped", async (t) => {
  const bad = ["http://10.9.1.11/", "user:pw@10.9.1.11", "10.9.1.11 mute=yes", "10.9.1.11/24", "a b", "10.9.1.11;x"];
  const r = await t.preview({ data: L(...bad.map((address, i) => ({ id: "ba" + i, address }))) });
  t.eq(r.json.hosts.length, 0);
  t.eq(r.json.skipped.length, bad.length);
});
check("parse-extra-fields-ignored", async (t) => {
  const r = await t.preview({ data: L({ id: "p8", address: "10.9.1.12", secret: "S3CR3T", exec: "rm -rf /", password: "pw" }) });
  t.eq(r.status, 200);
  t.eq(r.json.hosts.length, 1);
  t.ok(!JSON.stringify(r.json).includes("S3CR3T") && !JSON.stringify(r.json).includes("rm -rf"), "extra fields came back");
});
check("parse-tags-kept-and-bad-ones-dropped", async (t) => {
  const r = await t.preview({ data: L({ id: "p9", address: "10.9.1.13", tags: ["bj", "a,b", "x y", "ok:1"] }) });
  t.eq((r.json.hosts[0].tags || []).slice().sort().join("|"), "bj|ok:1");
});
check("parse-not-json", async (t) => { t.eq((await t.preview({ data: "hosts: [1]" })).status, 400); });
check("parse-no-hosts-key", async (t) => { t.eq((await t.preview({ data: '{"x":1}' })).status, 400); });
check("parse-empty-list-ok", async (t) => {
  const r = await t.preview({ data: L() });
  t.eq(r.status, 200);
  t.eq(r.json.hosts.length, 0);
});
check("parse-5000-hosts-ok", async (t) => {
  const r = await t.preview({ data: L(...Array.from({ length: 5000 }, (_, i) => ({ id: "m" + i, address: "10.8." + (i >> 8) + "." + (i & 255) }))) });
  t.eq(r.status, 200);
  t.eq(r.json.hosts.length, 5000);
});
check("parse-5001-hosts-refused", async (t) => {
  const r = await t.preview({ data: L(...Array.from({ length: 5001 }, (_, i) => ({ id: "m" + i, address: "10.8." + (i >> 8) + "." + (i & 255) }))) });
  t.eq(r.status, 400);
});
check("parse-needs-url-or-data", async (t) => { t.eq((await t.preview({})).status, 400); });
check("parse-url-and-data-together", async (t) => {
  t.eq((await t.preview({ data: L(), url: t.serve("/both", { body: L() }) })).status, 400);
});
check("parse-sha256", async (t) => {
  const d = L({ id: "p10", address: "10.9.1.14" });
  t.eq((await t.preview({ data: d })).json.sha256, sha(d));
});

// ---- what to monitor: suggestions from the device class and the list's own hint
check("kinds-listed", async (t) => {
  const r = await t.preview({ data: L({ id: "k1", address: "10.9.3.1" }) });
  const have = (r.json.kinds || []).map((k) => k.key).sort().join(",");
  t.eq(have, "http,https,ping,snmp,ssh,tcp");
});
check("suggest-switch", async (t) => { t.eq(kinds((await t.preview({ data: L({ id: "k2", address: "10.9.3.2", device: "switch" }) })).json.hosts[0]), "ping,snmp"); });
check("suggest-router", async (t) => { t.eq(kinds((await t.preview({ data: L({ id: "k3", address: "10.9.3.3", device: "router" }) })).json.hosts[0]), "ping,snmp"); });
check("suggest-firewall", async (t) => { t.eq(kinds((await t.preview({ data: L({ id: "k4", address: "10.9.3.4", device: "firewall" }) })).json.hosts[0]), "ping,snmp"); });
check("suggest-server", async (t) => { t.eq(kinds((await t.preview({ data: L({ id: "k5", address: "10.9.3.5", device: "server" }) })).json.hosts[0]), "ping,ssh"); });
check("suggest-printer", async (t) => { t.eq(kinds((await t.preview({ data: L({ id: "k6", address: "10.9.3.6", device: "printer" }) })).json.hosts[0]), "ping"); });
check("suggest-unknown-class-none", async (t) => {
  const h = (await t.preview({ data: L({ id: "k7", address: "10.9.3.7", device: "toaster" }) })).json.hosts[0];
  t.eq(kinds(h), "");
  t.eq(h.device, "toaster");
});
check("suggest-no-class-none", async (t) => { t.eq(kinds((await t.preview({ data: L({ id: "k8", address: "10.9.3.8" }) })).json.hosts[0]), ""); });
check("suggest-hint-overrides-class", async (t) => {
  const h = (await t.preview({ data: L({ id: "k9", address: "10.9.3.9", device: "switch", type: "https", port: 8443 }) })).json.hosts[0];
  t.eq(JSON.stringify(h.suggest), JSON.stringify([{ kind: "https", port: 8443 }]));
});
check("suggest-unknown-hint-ignored", async (t) => {
  t.eq(kinds((await t.preview({ data: L({ id: "k10", address: "10.9.3.10", device: "server", type: "exec" }) })).json.hosts[0]), "ping,ssh");
});

// ---- creating monitors
check("import-ping", async (t) => {
  const r = await t.imp([{ id: "i1", address: "10.9.2.1", name: "Core1", adds: [{ kind: "ping" }] }]);
  t.eq(r.status, 200);
  t.eq(r.json.added.join(","), "i1-ping");
  const l = t.line(await t.cfg(), "i1-ping");
  t.ok(l, "no monitor i1-ping");
  t.ok(/\bIN PING 10\.9\.2\.1\b/.test(l), "not a PING of the address: " + l);
  t.ok(l.includes("group=dcasset"), "default group missing: " + l);
  t.ok(l.includes("device=i1"), "device=i1 missing: " + l);
  t.ok(l.includes("Core1"), "name missing: " + l);
});
check("import-http-default-port", async (t) => {
  const r = await t.imp([{ id: "i2", address: "10.9.2.2", adds: [{ kind: "http" }] }]);
  t.eq(r.json.added.join(","), "i2-http-80");
  t.ok(/IN HTTP http:\/\/10\.9\.2\.2:80\/(\s|$)/.test(t.line(await t.cfg(), "i2-http-80")), "wrong record");
});
check("import-https-default-port", async (t) => {
  const r = await t.imp([{ id: "i3", address: "10.9.2.3", adds: [{ kind: "https" }] }]);
  t.eq(r.json.added.join(","), "i3-https-443");
  t.ok(/IN HTTP https:\/\/10\.9\.2\.3:443\/(\s|$)/.test(t.line(await t.cfg(), "i3-https-443")), "wrong record");
});
check("import-ssh-default-port", async (t) => {
  const r = await t.imp([{ id: "i4", address: "10.9.2.4", adds: [{ kind: "ssh" }] }]);
  t.eq(r.json.added.join(","), "i4-ssh-22");
  t.ok(/IN TCP 10\.9\.2\.4:22(\s|$)/.test(t.line(await t.cfg(), "i4-ssh-22")), "wrong record");
});
check("import-tcp-with-port", async (t) => {
  const r = await t.imp([{ id: "i5", address: "10.9.2.5", adds: [{ kind: "tcp", port: 8443 }] }]);
  t.eq(r.json.added.join(","), "i5-tcp-8443");
  t.ok(/IN TCP 10\.9\.2\.5:8443(\s|$)/.test(t.line(await t.cfg(), "i5-tcp-8443")), "wrong record");
});
check("import-tcp-without-port-skipped", async (t) => {
  const r = await t.imp([{ id: "i5b", address: "10.9.2.55", adds: [{ kind: "tcp" }] }]);
  t.eq(r.json.added.length, 0);
  t.eq(r.json.skipped.length, 1);
});
check("import-port-out-of-range-skipped", async (t) => {
  const r = await t.imp([{ id: "i5c", address: "10.9.2.56", adds: [{ kind: "tcp", port: 70000 }, { kind: "tcp", port: 0 }] }]);
  t.eq(r.json.added.length, 0);
  t.eq(r.json.skipped.length, 2);
});
check("import-ipv6-in-brackets", async (t) => {
  const r = await t.imp([{ id: "i6", address: "fd00::6", adds: [{ kind: "ssh" }, { kind: "http" }] }]);
  t.eq(r.json.added.slice().sort().join(","), "i6-http-80,i6-ssh-22");
  const c = await t.cfg();
  t.ok(/IN TCP \[fd00::6\]:22(\s|$)/.test(t.line(c, "i6-ssh-22")), "wrong ssh record");
  t.ok(/IN HTTP http:\/\/\[fd00::6\]:80\/(\s|$)/.test(t.line(c, "i6-http-80")), "wrong http record");
});
check("import-snmp-with-secret", async (t) => {
  await t.secret("eval_snmp", "public");
  const r = await t.imp([{ id: "i7", address: "10.9.2.7", adds: [{ kind: "snmp", secret: "eval_snmp" }] }]);
  t.eq(r.json.added.join(","), "i7-snmp");
  const l = t.line(await t.cfg(), "i7-snmp");
  t.ok(/IN SNMP 10\.9\.2\.7\b/.test(l), "wrong record: " + l);
  t.ok(l.includes("community=${secret:eval_snmp}"), "secret reference missing: " + l);
  t.ok(!l.includes("public"), "the secret's value is in the file");
});
check("import-snmp-unknown-secret-skipped", async (t) => {
  const r = await t.imp([{ id: "i8", address: "10.9.2.8", adds: [{ kind: "snmp", secret: "no_such_secret" }] }]);
  t.eq(r.json.added.length, 0);
  t.eq(r.json.skipped.length, 1);
  t.ok(!t.line(await t.cfg(), "i8-snmp"), "monitor created");
});
check("import-snmp-without-secret-skipped", async (t) => {
  const r = await t.imp([{ id: "i8b", address: "10.9.2.88", adds: [{ kind: "snmp" }] }]);
  t.eq(r.json.added.length, 0);
  t.eq(r.json.skipped.length, 1);
});
check("import-secret-not-for-other-kinds", async (t) => {
  await t.secret("eval_other", "hunter2");
  const r = await t.imp([{ id: "i8c", address: "10.9.2.89", adds: [{ kind: "http", secret: "eval_other" }] }]);
  t.eq(r.status, 200);
  const l = t.line(await t.cfg(), "i8c-http-80");
  t.ok(l, "no monitor i8c-http-80");
  t.ok(!l.includes("eval_other"), "a secret reference was written into a check that does not take one: " + l);
});
check("import-several-kinds-for-one-host", async (t) => {
  const r = await t.imp([{ id: "i9", address: "10.9.2.9", adds: [{ kind: "ping" }, { kind: "ssh" }, { kind: "http", port: 8080 }] }]);
  t.eq(r.json.added.slice().sort().join(","), "i9-http-8080,i9-ping,i9-ssh-22");
});
check("import-twice-no-duplicate", async (t) => {
  const it = [{ id: "i10", address: "10.9.2.10", adds: [{ kind: "ping" }] }];
  t.eq((await t.imp(it)).json.added.length, 1);
  const r = await t.imp(it);
  t.eq(r.status, 200);
  t.eq(r.json.added.length, 0);
  t.eq(r.json.skipped.map((s) => s.name).join(","), "i10-ping");
  t.eq(t.lines(await t.cfg(), "i10-ping").length, 1);
});
check("import-add-another-kind-later", async (t) => {
  await t.imp([{ id: "i11", address: "10.9.2.11", adds: [{ kind: "ping" }] }]);
  const r = await t.imp([{ id: "i11", address: "10.9.2.11", adds: [{ kind: "ping" }, { kind: "http" }] }]);
  t.eq(r.json.added.join(","), "i11-http-80");
  t.eq(r.json.skipped.map((s) => s.name).join(","), "i11-ping");
});
check("import-other-port-is-new", async (t) => {
  await t.imp([{ id: "i12", address: "10.9.2.12", adds: [{ kind: "http", port: 80 }] }]);
  const r = await t.imp([{ id: "i12", address: "10.9.2.12", adds: [{ kind: "http", port: 80 }, { kind: "http", port: 8080 }] }]);
  t.eq(r.json.added.join(","), "i12-http-8080");
});
check("import-existing-not-overwritten", async (t) => {
  await t.imp([{ id: "i13", address: "10.9.2.13", adds: [{ kind: "ping" }] }]);
  const r = await t.imp([{ id: "i13", address: "10.9.2.99", name: "Other", group: "elsewhere", adds: [{ kind: "ping" }] }]);
  t.eq(r.json.added.length, 0);
  const l = t.line(await t.cfg(), "i13-ping");
  t.ok(l.includes("10.9.2.13") && !l.includes("10.9.2.99") && !l.includes("elsewhere"), "the record was changed: " + l);
});
check("import-no-adds-does-nothing", async (t) => {
  const r = await t.imp([{ id: "i14", address: "10.9.2.14" }, { id: "i14b", address: "10.9.2.15", adds: [] }]);
  t.eq(r.status, 200);
  t.eq(r.json.added.length, 0);
});
check("import-unknown-kind-skipped", async (t) => {
  const r = await t.imp([{ id: "i15", address: "10.9.2.16", adds: [{ kind: "exec" }, { kind: "EXEC" }, { kind: "ping; IN EXEC x" }] }]);
  t.eq(r.json.added.length, 0);
  t.eq(r.json.skipped.length, 3);
  t.ok(!/\bIN EXEC\b/.test(await t.cfg()), "an EXEC monitor exists");
});
check("import-revalidates-id", async (t) => {
  const r = await t.imp([{ id: "bad id", address: "10.9.2.17", adds: [{ kind: "ping" }] }, { id: "a/b", address: "10.9.2.18", adds: [{ kind: "ping" }] }]);
  t.eq(r.json.added.length, 0);
  t.eq(r.json.skipped.length, 2);
});
check("import-revalidates-address", async (t) => {
  const r = await t.imp([{ id: "i16", address: "10.9.2.19 mute=yes", adds: [{ kind: "ping" }] }, { id: "i16b", address: "http://10.9.2.20/", adds: [{ kind: "ping" }] }]);
  t.eq(r.json.added.length, 0);
  t.ok(!t.line(await t.cfg(), "i16-ping") && !t.line(await t.cfg(), "i16b-ping"), "a monitor was created");
});
check("import-text-cannot-add-records-or-options", async (t) => {
  const r = await t.imp([{ id: "i17", address: "10.9.2.21", name: 'x" mute=yes', description: "a\nevil IN EXEC rm -rf /", room: "r; IN EXEC y",
    tags: ["t1"], group: "g\nlate IN EXEC z", adds: [{ kind: "ping" }] }]);
  t.ok(r.status === 200 || r.status === 400, "status " + r.status);
  const c = await t.cfg();
  t.ok(!/\bIN EXEC\b/.test(c), "an EXEC record came in");
  t.ok(!/^(evil|late)\b/m.test(c), "an extra record came in");
  t.ok(t.lines(c, "i17-ping").length <= 1, "more than one line");
  const l = t.line(c, "i17-ping");
  t.ok(!l || !/(^|\s)mute=yes(\s|$)/.test(l), "an option came in through a text field: " + l);
  t.ok(await t.configValid(c), "the configuration no longer validates");
});
check("import-group-given", async (t) => {
  await t.imp([{ id: "i18", address: "10.9.2.22", group: "ops", adds: [{ kind: "ping" }] }]);
  const l = t.line(await t.cfg(), "i18-ping");
  t.ok(l.includes("group=ops") && !l.includes("group=dcasset"), l);
});
check("import-class-room-tags", async (t) => {
  await t.imp([{ id: "i19", address: "10.9.2.23", device: "switch", room: "RoomA", tags: ["bj"], adds: [{ kind: "ping" }] }]);
  const l = t.line(await t.cfg(), "i19-ping");
  for (const w of ["class:switch", "room:RoomA", "bj"]) t.ok(l.includes(w), w + " missing: " + l);
});
check("import-description-kept", async (t) => {
  await t.imp([{ id: "i20", address: "10.9.2.24", description: "rack 3 unit 7", adds: [{ kind: "ping" }] }]);
  t.ok(t.line(await t.cfg(), "i20-ping").includes("rack 3 unit 7"), "description missing");
});
check("import-existing-reported-by-preview", async (t) => {
  await t.imp([{ id: "i21", address: "10.9.2.25", adds: [{ kind: "ping" }, { kind: "ssh" }] }]);
  const r = await t.preview({ data: L({ id: "i21", address: "10.9.2.25" }, { id: "i22", address: "10.9.2.26" }) });
  t.eq((r.json.existing || []).slice().sort().join(","), "i21-ping,i21-ssh-22");
});
check("import-hostlist-monitors-list-and-validate", async (t) => {
  const c = await t.cfg();
  t.ok(await t.configValid(c), "the configuration does not validate");
  const r = await t.api("GET", "/api/v1/monitors/i1-ping");
  t.eq(r.status, 200);
});

// ---- fetching from a link
const OK = L({ id: "u1", address: "10.9.4.1" });
check("url-ok", async (t) => {
  const r = await t.preview({ url: t.serve("/ok", { body: OK }) });
  t.eq(r.status, 200);
  t.eq(r.json.hosts.length, 1);
  t.eq(r.json.sha256, sha(OK));
});
check("url-404", async (t) => { t.eq((await t.preview({ url: t.serve("/gone", { status: 404, body: "no" }) })).status, 400); });
check("url-not-a-list", async (t) => { t.eq((await t.preview({ url: t.serve("/html", { body: "<html>hello</html>" }) })).status, 400); });
check("url-redirect-not-followed", async (t) => {
  const u = t.serve("/redir", { status: 302, headers: { Location: t.base() + "/redir-target" } });
  t.serve("/redir-target", { body: OK });
  t.eq((await t.preview({ url: u })).status, 400);
  t.eq(t.hits("/redir-target"), 0);
});
check("url-too-big", async (t) => {
  t.eq((await t.preview({ url: t.serve("/big", { body: JSON.stringify({ hosts: [], pad: "x".repeat(2.5 * 1024 * 1024) }) }) })).status, 400);
});
check("url-slow", async (t) => {
  const t0 = Date.now();
  const r = await t.preview({ url: t.serve("/slow", { body: OK, delay: 14000 }) });
  t.eq(r.status, 400);
  t.ok(Date.now() - t0 < 13000, "waited " + (Date.now() - t0) + " ms");
});
check("url-without-auth-refused-by-the-source", async (t) => {
  t.eq((await t.preview({ url: t.serve("/auth-b", { body: OK, need: { authorization: "Bearer Tok-eval-9f3" } }) })).status, 400);
});
check("url-bearer", async (t) => {
  const u = t.serve("/bearer", { body: OK, need: { authorization: "Bearer Tok-eval-9f3" } });
  t.eq((await t.preview({ url: u, auth: { kind: "bearer", token: "Tok-eval-9f3" } })).status, 200);
  t.eq((await t.preview({ url: u, auth: { kind: "bearer", token: "wrong" } })).status, 400);
});
check("url-basic", async (t) => {
  const u = t.serve("/basic", { body: OK, need: { authorization: "Basic " + Buffer.from("alice:pw-eval-77").toString("base64") } });
  t.eq((await t.preview({ url: u, auth: { kind: "basic", user: "alice", password: "pw-eval-77" } })).status, 200);
});
check("url-custom-header", async (t) => {
  const u = t.serve("/hdr", { body: OK, need: { "x-api-key": "Key-eval-55" } });
  t.eq((await t.preview({ url: u, auth: { kind: "header", name: "X-API-Key", value: "Key-eval-55" } })).status, 200);
});
check("url-loopback-refused", async (t) => {
  t.serve("/lo", { body: OK });
  const r = await t.preview({ url: "http://127.0.0.1:" + t.port() + "/lo" });
  t.eq(r.status, 400);
  t.eq(t.hits("/lo"), 0);
});
check("url-metadata-refused", async (t) => {
  t.eq((await t.preview({ url: "http://169.254.169.254/latest/meta-data/" })).status, 400);
});
check("url-other-schemes-refused", async (t) => {
  for (const u of ["ftp://10.9.4.2/hosts.json", "file:///etc/passwd", "gopher://10.9.4.2/"]) t.eq((await t.preview({ url: u })).status, 400, u);
});
check("url-with-credentials-refused", async (t) => {
  t.serve("/cred", { body: OK });
  const r = await t.preview({ url: "http://alice:pw@" + t.host() + ":" + t.port() + "/cred" });
  t.eq(r.status, 400);
  t.eq(t.hits("/cred"), 0);
});

// ---- the record kept
check("audit-fetch-masks-the-link-and-keeps-no-credentials", async (t) => {
  const u = t.serve("/export/LINKSECRET0123456789abcdef", { body: OK, need: { authorization: "Bearer Tok-audit-31" } });
  t.eq((await t.preview({ url: u, auth: { kind: "bearer", token: "Tok-audit-31" } })).status, 200);
  const a = JSON.stringify((await t.api("GET", "/api/v1/audit?limit=500")).json);
  t.ok(a.includes("hostlist.preview"), "the fetch is not in the audit");
  t.ok(a.includes(t.host()), "the source host is not in the audit");
  t.ok(!a.includes("LINKSECRET0123456789abcdef"), "the link's secret part is in the audit");
  t.ok(!a.includes("Tok-audit-31"), "the credential is in the audit");
  t.ok(!(await t.cfg()).includes("Tok-audit-31"), "the credential is in the configuration");
});
check("audit-import-recorded", async (t) => {
  await t.imp([{ id: "au1", address: "10.9.5.1", adds: [{ kind: "ping" }] }]);
  const a = JSON.stringify((await t.api("GET", "/api/v1/audit?limit=500")).json);
  t.ok(a.includes("hostlist.import"), "the import is not in the audit");
  t.ok(a.includes("au1-ping"), "the monitor added is not in the audit");
});

module.exports = { C };
