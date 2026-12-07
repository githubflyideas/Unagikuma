// Stand-ins that speak each service's public protocol, one that answers
// properly and one that does not, on fixed local ports. Each answers the
// way the protocol's own documents say; none keeps state between checks.
const net = require("net"), dgram = require("dgram"), crypto = require("crypto");
const up = [];
const tcp = (port, fn) => new Promise((res, rej) => { const s = net.createServer(fn); s.once("error", rej); s.listen(port, "127.0.0.1", () => { up.push(s); res(); }); });
const udp = (port, fn) => new Promise((res, rej) => { const s = dgram.createSocket("udp4"); s.once("error", rej); s.on("message", (m, r) => fn(m, r, s)); s.bind(port, "127.0.0.1", () => { up.push(s); res(); }); });
const lines = (sock, onLine) => { let b = ""; sock.on("data", (d) => { b += d; let i; while ((i = b.indexOf("\r\n")) >= 0) { const l = b.slice(0, i); b = b.slice(i + 2); onLine(l); } }); sock.on("error", () => {}); };

// ---- SMTP (RFC 5321): 220 greeting, EHLO answered 250, AUTH PLAIN, QUIT 221
function smtp(good, auth) {
  return (s) => {
    s.on("error", () => {});
    if (!good) { s.end("421 4.3.2 service shutting down\r\n"); return; }
    s.write("220 mail.mon.test ESMTP ready\r\n");
    lines(s, (l) => {
      const c = l.toUpperCase();
      if (c.startsWith("EHLO") || c.startsWith("HELO")) s.write("250-mail.mon.test\r\n250 " + (auth ? "AUTH PLAIN LOGIN\r\n" : "8BITMIME\r\n"));
      else if (c.startsWith("AUTH PLAIN")) {
        const parts = Buffer.from(l.split(/\s+/)[2] || "", "base64").toString().split("\0");
        s.write(parts[1] === "u" && parts[2] === "p" ? "235 2.7.0 Authentication successful\r\n" : "535 5.7.8 Authentication credentials invalid\r\n");
      } else if (c.startsWith("NOOP")) s.write("250 OK\r\n");
      else if (c.startsWith("QUIT")) { s.write("221 bye\r\n"); s.end(); }
      else s.write("502 5.5.2 command not recognized\r\n");
    });
  };
}

// ---- WebSocket (RFC 6455): 101 with the accept key for a GET upgrade on /ws
function ws(good) {
  return (s) => {
    s.on("error", () => {});
    let b = "";
    s.on("data", (d) => {
      b += d;
      if (!b.includes("\r\n\r\n")) return;
      const path = b.split(" ")[1], key = (b.match(/Sec-WebSocket-Key: *(.+)\r/i) || [])[1];
      if (good && path === "/ws" && key) {
        const acc = crypto.createHash("sha1").update(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11").digest("base64");
        s.write("HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: " + acc + "\r\n\r\n");
      } else s.write("HTTP/1.1 " + (path === "/ws" ? "200 OK" : "404 Not Found") + "\r\nContent-Length: 2\r\n\r\nno");
      b = "";
    });
  };
}

// ---- MQTT 3.1.1: CONNECT answered by CONNACK; return code 0 accepted, 4 bad credentials, 5 not authorised
function mqtt(mode) {
  return (s) => {
    s.on("error", () => {});
    s.once("data", (d) => {
      if ((d[0] >> 4) !== 1) { s.end(); return; }
      let rc = 0;
      if (mode === "refuse") rc = 5;
      if (mode === "auth") {
        // fixed header, remaining length, then: protocol name, level, flags, keep-alive, and the payload
        let i = 1; while (d[i] & 0x80) i++; i++;
        const nameLen = d.readUInt16BE(i); i += 2 + nameLen + 1;
        const flags = d[i]; i += 1 + 2;
        const str = () => { const n = d.readUInt16BE(i); const v = d.slice(i + 2, i + 2 + n).toString(); i += 2 + n; return v; };
        str(); // client id
        const user = flags & 0x80 ? str() : "", pass = flags & 0x40 ? str() : "";
        rc = user === "u" && pass === "p" ? 0 : 4;
      }
      s.write(Buffer.from([0x20, 0x02, 0x00, rc]));
    });
  };
}

// ---- AMQP 0-9-1: the protocol header is answered by connection.start (class 10, method 10)
function amqp(good) {
  return (s) => {
    s.on("error", () => {});
    s.once("data", (d) => {
      if (!good) { s.end(Buffer.from("AMQP\x00\x00\x09\x01")); return; }
      const props = Buffer.concat([Buffer.from([0, 9]), Buffer.from([0, 0, 0, 0]), Buffer.from([0, 0, 0, 5]), Buffer.from("PLAIN"), Buffer.from([0, 0, 0, 5]), Buffer.from("en_US")]);
      const pl = Buffer.concat([Buffer.from([0, 10, 0, 10]), props]);
      const fr = Buffer.alloc(7 + pl.length + 1);
      fr[0] = 1; fr.writeUInt16BE(0, 1); fr.writeUInt32BE(pl.length, 3); pl.copy(fr, 7); fr[fr.length - 1] = 0xce;
      s.write(fr);
    });
  };
}

// ---- MongoDB wire protocol: an OP_MSG command answered by an OP_MSG reply {ok: 1.0}
// A small BSON writer: doubles, int32, booleans and strings are all a hello reply needs.
const cstr = (k) => Buffer.concat([Buffer.from(k, "utf8"), Buffer.from([0])]);
const bson = (obj) => {
  const parts = [];
  for (const [k, v] of Object.entries(obj)) {
    if (typeof v === "boolean") parts.push(Buffer.from([0x08]), cstr(k), Buffer.from([v ? 1 : 0]));
    else if (Number.isInteger(v) && k !== "ok") { const b = Buffer.alloc(4); b.writeInt32LE(v); parts.push(Buffer.from([0x10]), cstr(k), b); }
    else if (typeof v === "number") { const b = Buffer.alloc(8); b.writeDoubleLE(v); parts.push(Buffer.from([0x01]), cstr(k), b); }
    else { const t = Buffer.from(v + "\0", "utf8"), l = Buffer.alloc(4); l.writeInt32LE(t.length); parts.push(Buffer.from([0x02]), cstr(k), l, t); }
  }
  const body = Buffer.concat(parts), out = Buffer.alloc(4 + body.length + 1);
  out.writeInt32LE(out.length, 0); body.copy(out, 4); return out;
};
const bsonDoc = (ok) => ok
  ? bson({ isWritablePrimary: true, ismaster: true, maxBsonObjectSize: 16777216, maxMessageSizeBytes: 48000000, maxWriteBatchSize: 100000, minWireVersion: 0, maxWireVersion: 21, readOnly: false, ok: 1 })
  : bson({ ok: 0, errmsg: "not authorized", code: 13 });
function mongo(good) {
  return (s) => {
    s.on("error", () => {});
    s.on("data", (d) => {
      if (d.length < 16) return;
      const reqId = d.readInt32LE(4), op = d.readInt32LE(12), doc = bsonDoc(good);
      if (op === 2004) { // legacy OP_QUERY handshake: OP_REPLY (1) = flags, cursor id, start, count, document
        const body = Buffer.concat([Buffer.alloc(4), Buffer.alloc(8), Buffer.alloc(4), Buffer.from([1, 0, 0, 0]), doc]);
        const h = Buffer.alloc(16); h.writeInt32LE(16 + body.length, 0); h.writeInt32LE(1, 4); h.writeInt32LE(reqId, 8); h.writeInt32LE(1, 12);
        s.write(Buffer.concat([h, body]));
        return;
      }
      const body = Buffer.concat([Buffer.alloc(4), Buffer.from([0]), doc]);
      const h = Buffer.alloc(16); h.writeInt32LE(16 + body.length, 0); h.writeInt32LE(1, 4); h.writeInt32LE(reqId, 8); h.writeInt32LE(2013, 12);
      s.write(Buffer.concat([h, body]));
    });
  };
}

// ---- SSH (RFC 4253): the server speaks first with an identification line "SSH-2.0-..."
const ssh = (good) => (s) => { s.on("error", () => {}); s.write(good ? "SSH-2.0-OpenSSH_9.6 mon\r\n" : "HTTP/1.1 400 Bad Request\r\n\r\n"); };

// ---- Kafka: ApiVersions (key 18) v0 answered with the request's correlation id and error code 0 (35 = unsupported version)
function kafka(good) {
  return (s) => {
    s.on("error", () => {});
    s.once("data", (d) => {
      const corr = d.readInt32BE(8);
      const entries = [[0, 0, 9], [1, 0, 12], [2, 0, 7], [3, 0, 9], [8, 0, 8], [9, 0, 8], [10, 0, 4], [11, 0, 7], [12, 0, 4], [13, 0, 4], [14, 0, 5], [15, 0, 5], [16, 0, 4], [17, 0, 1], [18, 0, 3], [19, 0, 7], [20, 0, 6]];
      const b = Buffer.alloc(4 + 2 + 4 + entries.length * 6);
      b.writeInt32BE(corr, 0); b.writeInt16BE(good ? 0 : 35, 4); b.writeInt32BE(entries.length, 6);
      entries.forEach((e, i) => { b.writeInt16BE(e[0], 10 + i * 6); b.writeInt16BE(e[1], 12 + i * 6); b.writeInt16BE(e[2], 14 + i * 6); });
      const len = Buffer.alloc(4); len.writeInt32BE(b.length, 0);
      s.write(Buffer.concat([len, b]));
    });
  };
}

// ---- SQL Server TDS: a pre-login packet (type 0x12) answered by a type 0x04 pre-login response
function mssql(good) {
  return (s) => {
    s.on("error", () => {});
    s.once("data", (d) => {
      if (!good || d[0] !== 0x12) { s.end(Buffer.from("not tds")); return; }
      // tokens: VERSION(0) at offset 11 len 6, ENCRYPTION(1) at 17 len 1, terminator
      const pl = Buffer.from([0x00, 0, 11, 0, 6, 0x01, 0, 17, 0, 1, 0xff, 15, 0, 0, 0, 0, 0, 0x02]);
      const h = Buffer.from([0x04, 0x01, 0, 8 + pl.length, 0, 0, 1, 0]);
      s.write(Buffer.concat([h, pl]));
    });
  };
}

// ---- Oracle TNS: a CONNECT packet (type 1) answered by ACCEPT (2); REFUSE is 4
function oracle(good) {
  return (s) => {
    s.on("error", () => {});
    s.once("data", (d) => {
      if (d.length < 8 || d[4] !== 1) { s.end(Buffer.from("junk")); return; }
      const acc = Buffer.alloc(36); // version 316, service options, SDU, TDU, accept data length 0, then the 12c fields
      acc.writeUInt16BE(316, 0); acc.writeUInt16BE(0x0c41, 2); acc.writeUInt16BE(0x2000, 4); acc.writeUInt16BE(0x7fff, 6); acc.writeUInt16BE(0x0001, 8); acc.writeUInt16BE(4, 10); acc.writeUInt16BE(40, 12);
      acc.writeUInt32BE(0x00002000, 16); acc.writeUInt32BE(0x0000ffff, 20);
      const body = good ? acc : Buffer.concat([Buffer.from([0, 0]), Buffer.from("(ERR=12514)")]);
      const h = Buffer.alloc(8); h.writeUInt16BE(8 + body.length, 0); h[4] = good ? 2 : 4;
      s.write(Buffer.concat([h, body]));
    });
  };
}

// ---- SIP (RFC 3261) over UDP: OPTIONS answered by a response echoing Via, From, To, Call-ID, CSeq
function sip(status) {
  return (m, r, sock) => {
    const t = m.toString(), h = (n) => (t.match(new RegExp("^" + n + ":.*$", "im")) || [""])[0];
    if (!/^OPTIONS /.test(t)) return;
    sock.send(`SIP/2.0 ${status}\r\n${h("Via")}\r\n${h("From")}\r\n${h("To")};tag=mon\r\n${h("Call-ID")}\r\n${h("CSeq")}\r\nContent-Length: 0\r\n\r\n`, r.port, r.address);
  };
}

// ---- RADIUS (RFC 5997): Status-Server (12) answered by Access-Accept (2) with a valid response authenticator
const SECRET = "mon-secret";
function radius(mode) {
  return (m, r, sock) => {
    if (m.length < 20 || m[0] !== 12) return;
    // RFC 5997: a Status-Server request carries a Message-Authenticator (HMAC-MD5 over the packet with it zeroed); one that is wrong is dropped
    const at = m.indexOf(Buffer.from([80, 18]), 20);
    if (at < 0) return;
    const zeroed = Buffer.from(m); zeroed.fill(0, at + 2, at + 18);
    if (!crypto.createHmac("md5", SECRET).update(zeroed).digest().equals(m.slice(at + 2, at + 18))) return;
    if (mode === "silent") return;
    const out = Buffer.alloc(20 + 18); out[0] = mode === "reject" ? 3 : 2; out[1] = m[1]; out.writeUInt16BE(out.length, 2);
    m.copy(out, 4, 4, 20); out[20] = 80; out[21] = 18;
    crypto.createHmac("md5", SECRET).update(out).digest().copy(out, 22);
    crypto.createHash("md5").update(Buffer.concat([out, Buffer.from(SECRET)])).digest().copy(out, 4);
    sock.send(out, r.port, r.address);
  };
}

async function start() {
  await tcp(7101, smtp(true, false)); await tcp(7102, smtp(false)); await tcp(7103, smtp(true, true));
  await tcp(7111, ws(true)); await tcp(7112, ws(false));
  await tcp(7121, mqtt("ok")); await tcp(7122, mqtt("refuse")); await tcp(7123, mqtt("auth"));
  await tcp(7131, amqp(true)); await tcp(7132, amqp(false));
  await tcp(7141, mongo(true)); await tcp(7142, mongo(false));
  await tcp(7151, ssh(true)); await tcp(7152, ssh(false));
  await tcp(7161, kafka(true)); await tcp(7162, kafka(false));
  await tcp(7171, mssql(true)); await tcp(7172, mssql(false));
  await tcp(7181, oracle(true)); await tcp(7182, oracle(false));
  await udp(7191, sip("200 OK")); await udp(7192, sip("503 Service Unavailable"));
  await udp(7193, radius("accept")); await udp(7194, radius("reject")); await udp(7195, radius("silent"));
}
const stop = () => up.forEach((s) => s.close());
module.exports = { start, stop, SECRET };
