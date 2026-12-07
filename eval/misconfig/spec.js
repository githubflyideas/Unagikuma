// Bad-setting eval: a configuration a person could plausibly get wrong, as
// the public `check` command reads it. "reject" means the check ends with an
// error that names the line holding the setting; "accept" means it passes
// (boundary values that are fine, so a rule is not met by refusing everything).
// A setting that would make the monitor useless or hurt the monitored
// service or this machine is refused when the file is loaded, not at 3 a.m.
const HEAD = "$FILE revision=1 interval=1m timeout=5s attempts=1";
const C = [];
const reject = (id, body, head = HEAD) => C.push({ id, want: "reject", head, body });
const accept = (id, body, head = HEAD) => C.push({ id, want: "accept", head, body });
const head = (iv, to = "5s", extra = "") => `$FILE revision=1 interval=${iv} timeout=${to} attempts=1 ${extra}`.trim();

// How often and how long
reject("interval-1ms", "a IN TCP 127.0.0.1:1", head("1ms", "1ms"));
reject("interval-500ms", "a IN TCP 127.0.0.1:1", head("500ms", "100ms"));
accept("interval-1s", "a IN TCP 127.0.0.1:1", head("1s", "500ms"));
reject("interval-100000h", "a IN TCP 127.0.0.1:1", head("100000h"));
accept("interval-1d", "a IN TCP 127.0.0.1:1", head("1d"));
reject("timeout-1ms", "a IN TCP 127.0.0.1:1", head("1m", "1ms"));
accept("timeout-100ms", "a IN TCP 127.0.0.1:1", head("1m", "100ms"));
reject("timeout-24h", "a IN TCP 127.0.0.1:1", head("48h", "24h"));
accept("timeout-10m", "a IN TCP 127.0.0.1:1", head("1h", "10m"));
reject("monitor-timeout-1ms", "a IN TCP 127.0.0.1:1 timeout=1ms");
reject("monitor-timeout-24h", "a IN TCP 127.0.0.1:1 timeout=24h", head("48h"));
reject("attempts-0", "a IN TCP 127.0.0.1:1 attempts=0");
reject("attempts-101", "a IN TCP 127.0.0.1:1 attempts=101");
accept("attempts-100", "a IN TCP 127.0.0.1:1 attempts=100");

// What is sent
reject("http-method-brew", "a IN HTTP http://127.0.0.1:1/ method=BREW");
accept("http-method-patch", "a IN HTTP http://127.0.0.1:1/ method=PATCH");
reject("http-regex-open-paren", "a IN HTTP http://127.0.0.1:1/ keyword-regex=(");
accept("http-regex-valid", "a IN HTTP http://127.0.0.1:1/ keyword-regex=^ok");
reject("http-expect-999", "a IN HTTP http://127.0.0.1:1/ expect=999");
reject("http-expect-word", "a IN HTTP http://127.0.0.1:1/ expect=fine");
reject("http-no-host", "a IN HTTP http:///path");
reject("http-ftp", "a IN HTTP ftp://127.0.0.1/");
reject("http-proxy-not-url", "a IN HTTP http://127.0.0.1:1/ proxy=notaurl");
reject("tcp-port-0", "a IN TCP 127.0.0.1:0");
reject("tcp-port-70000", "a IN TCP 127.0.0.1:70000");
reject("ping-count-0", "a IN PING 127.0.0.1 count=0");
reject("ping-count-21", "a IN PING 127.0.0.1 count=21");
reject("ping-size-65000", "a IN PING 127.0.0.1 size=65000");
accept("ping-count-20", "a IN PING 127.0.0.1 count=20");
reject("udp-retransmit-9", "a IN UDP 127.0.0.1:1 template=sip retransmit=9");
reject("redis-warn-without-field", "a IN TCP 127.0.0.1:1 proto=redis warn=abc");

// Names and references
reject("name-twice", "a IN TCP 127.0.0.1:1\na IN TCP 127.0.0.1:2");
reject("option-twice", "a IN TCP 127.0.0.1:1 timeout=5s timeout=9s");
reject("unknown-option", "a IN TCP 127.0.0.1:1 bogus=1");
reject("option-for-other-type", "a IN TCP 127.0.0.1:1 keyword=x");
reject("composite-self", "a IN COMPOSITE members=a");
reject("composite-unknown", "a IN COMPOSITE members=zzz");
reject("composite-need-too-big", "a IN TCP 127.0.0.1:1\nb IN COMPOSITE members=a need=5");
module.exports = { C };
