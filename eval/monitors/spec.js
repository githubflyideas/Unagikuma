// Monitor-check eval: one check per scenario against a stand-in on this machine.
// "want" is what any monitor must conclude; Uptime Kuma 2.5.13 is calibrated to it.
const W = "https://www.mon.test";
const base = { interval: 20, retryInterval: 20, maxretries: 0, timeout: 5, accepted_statuscodes: ["200-299"], maxredirects: 10, ignoreTls: false };
const http = (url, more = {}) => ({ ...base, type: "http", url, ...more });
const C = [
  // HTTP status
  { id: "http-200", want: "up", kuma: http(W + "/ok"), unagi: `IN HTTP ${W}/ok` },
  { id: "http-500", want: "down", kuma: http(W + "/500"), unagi: `IN HTTP ${W}/500` },
  { id: "http-404", want: "down", kuma: http(W + "/404"), unagi: `IN HTTP ${W}/404` },
  { id: "http-404-accepted", want: "up", kuma: http(W + "/404", { accepted_statuscodes: ["404"] }), unagi: `IN HTTP ${W}/404 expect=404` },
  { id: "http-refused", want: "down", kuma: http("https://www.mon.test:8446/"), unagi: "IN HTTP https://www.mon.test:8446/" },
  { id: "http-nxdomain", want: "down", kuma: http("https://nx.invalid/"), unagi: "IN HTTP https://nx.invalid/" },
  { id: "http-timeout", want: "down", kuma: http(W + "/slow", { timeout: 2 }), unagi: `IN HTTP ${W}/slow timeout=2s` },
  // redirects
  { id: "redirect-followed", want: "up", kuma: http(W + "/redir"), unagi: `IN HTTP ${W}/redir` },
  { id: "redirect-loop", want: "down", kuma: http(W + "/loop"), unagi: `IN HTTP ${W}/loop` },
  // content
  { id: "keyword-present", want: "up", kuma: http(W + "/ok", { type: "keyword", keyword: "Welcome" }), unagi: `IN HTTP ${W}/ok keyword=Welcome` },
  { id: "keyword-missing", want: "down", kuma: http(W + "/ok", { type: "keyword", keyword: "Goodbye" }), unagi: `IN HTTP ${W}/ok keyword=Goodbye` },
  { id: "keyword-must-be-absent", want: "down", kuma: http(W + "/ok", { type: "keyword", keyword: "Welcome", invertKeyword: true }), unagi: `IN HTTP ${W}/ok absent=Welcome` },
  { id: "json-match", want: "up", kuma: http(W + "/json", { type: "json-query", jsonPath: "status", jsonPathOperator: "==", expectedValue: "ok" }), unagi: `IN HTTP ${W}/json json-path=$.status json-expect=ok` },
  { id: "json-mismatch", want: "down", kuma: http(W + "/json", { type: "json-query", jsonPath: "status", jsonPathOperator: "==", expectedValue: "degraded" }), unagi: `IN HTTP ${W}/json json-path=$.status json-expect=degraded` },
  // requests the server insists on
  { id: "basic-auth", want: "up", kuma: http(W + "/auth", { authMethod: "basic", basic_auth_user: "u", basic_auth_pass: "p" }), unagi: `IN HTTP ${W}/auth basic=u:p` },
  { id: "basic-auth-missing", want: "down", kuma: http(W + "/auth"), unagi: `IN HTTP ${W}/auth` },
  { id: "post-body", want: "up", kuma: http(W + "/post", { method: "POST", body: "ping=1", httpBodyEncoding: "form" }), unagi: `IN HTTP ${W}/post method=POST body=ping=1` },
  { id: "custom-header", want: "up", kuma: http(W + "/header", { headers: JSON.stringify({ "X-Token": "T1" }) }), unagi: `IN HTTP ${W}/header header.X-Token=T1` },
  // TLS
  { id: "tls-expired", want: "down", kuma: http("https://expired.mon.test:8443/"), unagi: "IN HTTP https://expired.mon.test:8443/" },
  { id: "tls-untrusted", want: "down", kuma: http("https://self.mon.test:8444/"), unagi: "IN HTTP https://self.mon.test:8444/" },
  { id: "tls-untrusted-ignored", want: "up", kuma: http("https://self.mon.test:8444/", { ignoreTls: true }), unagi: "IN HTTP https://self.mon.test:8444/ insecure=yes" },
  { id: "tls-wrong-name", want: "down", kuma: http("https://wrong.mon.test:8445/"), unagi: "IN HTTP https://wrong.mon.test:8445/" },
  // TCP
  { id: "tcp-open", want: "up", kuma: { ...base, type: "port", hostname: "127.0.0.1", port: 7001 }, unagi: "IN TCP 127.0.0.1:7001" },
  { id: "tcp-closed", want: "down", kuma: { ...base, type: "port", hostname: "127.0.0.1", port: 7002 }, unagi: "IN TCP 127.0.0.1:7002" },
  // DNS
  { id: "dns-resolves", want: "up", kuma: { ...base, type: "dns", hostname: "a.dns.test", dns_resolve_server: "127.0.0.1", port: 5300, dns_resolve_type: "A", conditions: [] },
    unagi: "IN UDP 127.0.0.1:5300 template=dns query=a.dns.test qtype=A" },
  { id: "dns-nxdomain", want: "down", kuma: { ...base, type: "dns", hostname: "nx.dns.test", dns_resolve_server: "127.0.0.1", port: 5300, dns_resolve_type: "A", conditions: [] },
    unagi: "IN UDP 127.0.0.1:5300 template=dns query=nx.dns.test qtype=A" },
];
module.exports = { C, HOSTS: ["www.mon.test", "expired.mon.test", "self.mon.test", "wrong.mon.test", "other.test"] };
