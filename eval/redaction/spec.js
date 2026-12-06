// Redaction and local-address eval: what a caller without administrator
// rights can read or reach, through the public API only. `t` is built by
// run.js. The stand-in server listens on every address, so it can be
// reached both by the machine's own address and by loopback.
const C = [];
const check = (id, run) => C.push({ id, run });

// ---- a test run by a non-administrator never reaches this machine
const loopbackForms = [
  ["dotted-short", (p) => `http://127.1:${p}/`],
  ["decimal", (p) => `http://2130706433:${p}/`],
  ["hex", (p) => `http://0x7f.0.0.1:${p}/`],
  ["trailing-dot-name", (p) => `http://localhost.:${p}/`],
  ["unspecified", (p) => `http://0.0.0.0:${p}/`],
];
const http = (target) => ({ name: "reach", type: "HTTP", target, opts: {} });
for (const [name, mk] of loopbackForms) {
  check("probe-write-token-loopback-" + name, async (t) => {
    const path = "/loop-" + name;
    t.serve(path, { body: "{}" });
    await t.probe(t.writeToken, http(mk(t.port()).replace(/\/$/, path)));
    t.eq(t.hits(path), 0, "the stand-in on loopback was reached");
  });
}
// Without these two the refusals above would prove nothing.
check("probe-write-token-reaches-a-lan-address", async (t) => {
  const url = t.serve("/lan", { body: "{}" });
  await t.probe(t.writeToken, http(url));
  t.eq(t.hits("/lan"), 1, "a plain test by a non-administrator made no request");
});
check("probe-admin-loopback-still-works", async (t) => {
  t.serve("/ctl", { body: "{}" });
  await t.probe(t.adminToken, http(`http://127.0.0.1:${t.port()}/ctl`));
  t.eq(t.hits("/ctl"), 1, "the administrator's test did not reach it");
});
check("probe-write-token-redirect-to-loopback", async (t) => {
  t.serve("/inner", { body: "{}" });
  const url = t.serve("/hop", { status: 302, headers: { Location: `http://127.0.0.1:${t.port()}/inner` } });
  await t.probe(t.writeToken, http(url));
  t.eq(t.hits("/hop"), 1, "the first request was not made (the check proves nothing)");
  t.eq(t.hits("/inner"), 0, "the redirect to loopback was followed");
});
check("probe-admin-redirect-to-loopback-followed", async (t) => {
  t.serve("/inner2", { body: "{}" });
  const url = t.serve("/hop2", { status: 302, headers: { Location: `http://127.0.0.1:${t.port()}/inner2` } });
  await t.probe(t.adminToken, http(url));
  t.eq(t.hits("/inner2"), 1, "the administrator's redirect was not followed");
});

// ---- the configuration text read without administrator rights
const SECRET_LINES = [
  `redact-a IN HTTP http://192.0.2.9/ group=eval header.X-Api-Token="ZEBRAONE ZEBRATWO"`,
  `redact-b IN HTTP http://192.0.2.9/ group=eval basic="ZEBRAUSER:ZEBRAPASS WORDS"`,
  `redact-c IN HTTP http://192.0.2.9/ group=eval header.Authorization="Bearer ZEBRABEARER ZEBRAMORE"`,
];
const PIECES = ["ZEBRAONE", "ZEBRATWO", "ZEBRAUSER", "ZEBRAPASS", "WORDS", "ZEBRABEARER", "ZEBRAMORE"];
let seeded = null;
const seed = async (t) => {
  if (!seeded) {
    const r = await t.addConfig(SECRET_LINES.join("\n"));
    seeded = r.status;
  }
  t.eq(seeded, 200, "the administrator could not save the lines");
};
check("config-admin-sees-the-lines", async (t) => {
  await seed(t);
  const text = await t.cfg();
  t.ok(text.includes("ZEBRAONE"), "the administrator's text lost the value");
});
for (const piece of PIECES) {
  check("config-read-token-hides-" + piece.toLowerCase(), async (t) => {
    await seed(t);
    const r = await t.as(t.readToken, "GET", "/api/v1/config");
    t.eq(r.status, 200);
    t.ok(!JSON.stringify(r.json).includes(piece), piece + " is in the text a read token gets");
  });
}
check("monitor-read-token-hides-quoted-values", async (t) => {
  await seed(t);
  const r = await t.as(t.readToken, "GET", "/api/v1/monitors/redact-a");
  t.eq(r.status, 200);
  const s = JSON.stringify(r.json);
  t.ok(!s.includes("ZEBRAONE") && !s.includes("ZEBRATWO"), "the header value is in the monitor a read token gets");
});

module.exports = { C };
