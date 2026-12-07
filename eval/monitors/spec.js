// Monitor-check eval: one check per scenario against a stand-in on this machine.
// "want" is what any monitor must conclude. "tier" is "core" (the default) for what the common
// monitoring tools all do, "extra" for what only some do; both are scored.
const W = "https://www.mon.test";
const C = [
  // HTTP status
  { id: "http-200", want: "up", unagi: `IN HTTP ${W}/ok` },
  { id: "http-500", want: "down", unagi: `IN HTTP ${W}/500` },
  { id: "http-404", want: "down", unagi: `IN HTTP ${W}/404` },
  { id: "http-404-accepted", want: "up", unagi: `IN HTTP ${W}/404 expect=404` },
  { id: "http-refused", want: "down", unagi: "IN HTTP https://www.mon.test:8446/" },
  { id: "http-nxdomain", want: "down", unagi: "IN HTTP https://nx.invalid/" },
  { id: "http-timeout", want: "down", unagi: `IN HTTP ${W}/slow timeout=2s` },
  // redirects
  { id: "redirect-followed", want: "up", unagi: `IN HTTP ${W}/redir` },
  { id: "redirect-loop", want: "down", unagi: `IN HTTP ${W}/loop` },
  // content
  { id: "keyword-present", want: "up", unagi: `IN HTTP ${W}/ok keyword=Welcome` },
  { id: "keyword-missing", want: "down", unagi: `IN HTTP ${W}/ok keyword=Goodbye` },
  { id: "keyword-must-be-absent", want: "down", unagi: `IN HTTP ${W}/ok absent=Welcome` },
  { id: "json-match", tier: "extra", want: "up", unagi: `IN HTTP ${W}/json json-path=$.status json-expect=ok` },
  { id: "json-mismatch", tier: "extra", want: "down", unagi: `IN HTTP ${W}/json json-path=$.status json-expect=degraded` },
  // requests the server insists on
  { id: "basic-auth", want: "up", unagi: `IN HTTP ${W}/auth basic=u:p` },
  { id: "basic-auth-missing", want: "down", unagi: `IN HTTP ${W}/auth` },
  { id: "post-body", want: "up", unagi: `IN HTTP ${W}/post method=POST body=ping=1` },
  { id: "custom-header", want: "up", unagi: `IN HTTP ${W}/header header.X-Token=T1` },
  // TLS
  { id: "tls-expired", want: "down", unagi: "IN HTTP https://expired.mon.test:8443/" },
  { id: "tls-untrusted", want: "down", unagi: "IN HTTP https://self.mon.test:8444/" },
  { id: "tls-untrusted-ignored", want: "up", unagi: "IN HTTP https://self.mon.test:8444/ insecure=yes" },
  { id: "tls-wrong-name", want: "down", unagi: "IN HTTP https://wrong.mon.test:8445/" },
  // TCP
  { id: "tcp-open", want: "up", unagi: "IN TCP 127.0.0.1:7001" },
  { id: "tcp-closed", want: "down", unagi: "IN TCP 127.0.0.1:7002" },
  // DNS
  { id: "dns-resolves", want: "up", unagi: "IN UDP 127.0.0.1:53 template=dns query=a.dns.test qtype=A" },
  { id: "dns-nxdomain", want: "down", unagi: "IN UDP 127.0.0.1:53 template=dns query=nx.dns.test qtype=A" },
];
module.exports = { C, HOSTS: ["www.mon.test", "expired.mon.test", "self.mon.test", "wrong.mon.test", "other.test"] };
