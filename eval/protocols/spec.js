// Protocol-check eval: one scenario per answer a service can give, against
// stand-ins (standins.js) that speak the service's public protocol. "want" is
// what any monitor must conclude: up when the service answers as it should,
// down when it refuses, answers wrongly, stays silent or is not there.
const T = (port, extra = "") => `IN TCP 127.0.0.1:${port} ${extra}`.trim();
const C = [];
const add = (id, want, line) => C.push({ id, want, line });

// closed is a port nothing listens on
const CLOSED = 7199;
const tcpPair = (name, up, bad, extra = "", badWhy = "wrong-answer") => {
  add(`${name}-up`, "up", T(up, `proto=${name} ${extra}`));
  add(`${name}-${badWhy}`, "down", T(bad, `proto=${name} ${extra}`));
  add(`${name}-closed`, "down", T(CLOSED, `proto=${name} ${extra}`));
};
tcpPair("smtp", 7101, 7102, "", "refused-greeting");
add("smtp-auth-ok", "up", T(7103, "proto=smtp user=u password=p"));
add("smtp-auth-bad", "down", T(7103, "proto=smtp user=u password=x"));
tcpPair("websocket", 7111, 7112, "path=/ws", "no-upgrade");
add("websocket-wrong-path", "down", T(7111, "proto=websocket path=/nope"));
tcpPair("mqtt", 7121, 7122, "", "refused");
add("mqtt-auth-ok", "up", T(7123, "proto=mqtt user=u password=p"));
add("mqtt-auth-bad", "down", T(7123, "proto=mqtt user=u password=x"));
tcpPair("amqp", 7131, 7132);
tcpPair("mongodb", 7141, 7142, "", "error-reply");
tcpPair("ssh", 7151, 7152, "", "not-ssh");
tcpPair("kafka", 7161, 7162, "", "error-reply");
tcpPair("mssql", 7171, 7172);
tcpPair("oracle", 7181, 7182, "", "refused");

add("sip-up", "up", "IN UDP 127.0.0.1:7191 template=sip");
add("sip-503", "down", "IN UDP 127.0.0.1:7192 template=sip");
add("sip-silent", "down", `IN UDP 127.0.0.1:${CLOSED} template=sip timeout=2s retransmit=0`);
add("radius-accept", "up", "IN UDP 127.0.0.1:7193 template=radius secret=mon-secret");
add("radius-reject", "down", "IN UDP 127.0.0.1:7194 template=radius secret=mon-secret");
add("radius-silent", "down", "IN UDP 127.0.0.1:7195 template=radius secret=mon-secret timeout=2s retransmit=0");
module.exports = { C };
