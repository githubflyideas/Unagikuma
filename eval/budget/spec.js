// Send-budget eval: how much a check may put on the wire. A monitor sends
// what the person who wrote it asked for, so a number someone sets in a
// hurry (a 2 MB body, a 1400-byte ping every second, a datagram that
// fragments) must not turn Unagikuma into a traffic source aimed at their
// own service or the path to it. Two limits, both read from the file:
//   one run of a check sends at most 64 KiB, and a UDP datagram at most
//   1472 bytes (one packet, no fragmenting);
//   what a monitor can send per second (bytes x attempts / interval) is
//   at most 16 KiB.
// "reject" = the check command ends with an error naming the line;
// "accept" = it passes, so the limits are not met by refusing everything.
const C = [];
const hd = (iv = "1m", att = 1) => `$FILE revision=1 interval=${iv} timeout=5s attempts=${att}`;
const reject = (id, body, head = hd()) => C.push({ id, want: "reject", head, body });
const accept = (id, body, head = hd()) => C.push({ id, want: "accept", head, body });
const a = (n) => "a".repeat(n);
const hex = (n) => "ab".repeat(n);
const T = "127.0.0.1:1";

// One run
accept("tcp-send-64k", `a IN TCP ${T} send=${a(65536)}`);
reject("tcp-send-64k-plus-1", `a IN TCP ${T} send=${a(65537)}`);
accept("tcp-send-hex-64k", `a IN TCP ${T} send-hex=${hex(65536)}`);
reject("tcp-send-hex-64k-plus-1", `a IN TCP ${T} send-hex=${hex(65537)}`);
accept("http-body-60000", `a IN HTTP http://${T}/ method=POST body=${a(60000)}`);
reject("http-body-64k-plus-1", `a IN HTTP http://${T}/ method=POST body=${a(65537)}`);
accept("udp-raw-1472", `a IN UDP ${T} template=raw send=${a(1472)}`);
reject("udp-raw-1473", `a IN UDP ${T} template=raw send=${a(1473)}`);
reject("udp-raw-hex-1473", `a IN UDP ${T} template=raw send-hex=${hex(1473)}`);
accept("udp-raw-hex-1472", `a IN UDP ${T} template=raw send-hex=${hex(1472)}`);
accept("ping-max-once-a-minute", "a IN PING 127.0.0.1 count=20 size=1400");

// Per second
reject("tcp-send-60000-every-1s", `a IN TCP ${T} send=${a(60000)}`, hd("1s"));
accept("tcp-send-60000-every-10s", `a IN TCP ${T} send=${a(60000)}`, hd("10s"));
reject("tcp-send-20000-3-attempts-every-2s", `a IN TCP ${T} send=${a(20000)}`, hd("2s", 3));
accept("tcp-send-20000-3-attempts-every-10s", `a IN TCP ${T} send=${a(20000)}`, hd("10s", 3));
reject("http-body-60000-every-1s", `a IN HTTP http://${T}/ method=POST body=${a(60000)}`, hd("1s"));
reject("ping-max-every-1s", "a IN PING 127.0.0.1 count=20 size=1400", hd("1s"));
accept("ping-max-every-10s", "a IN PING 127.0.0.1 count=20 size=1400", hd("10s"));
accept("ping-default-every-1s", "a IN PING 127.0.0.1", hd("1s"));
reject("udp-raw-1472-every-1s-12-attempts", `a IN UDP ${T} template=raw send=${a(1472)} attempts=12`, hd("1s"));
accept("udp-raw-1472-every-1s", `a IN UDP ${T} template=raw send=${a(1472)}`, hd("1s"));

// Bursts inside one run
reject("ping-gap-1ms", "a IN PING 127.0.0.1 count=20 interval=1ms");
accept("ping-gap-10ms", "a IN PING 127.0.0.1 count=20 interval=10ms");
module.exports = { C };
