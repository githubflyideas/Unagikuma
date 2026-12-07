// Listeners that misbehave in the ways a broken, overloaded or hostile
// service does. None speaks any protocol.
const net = require("net"), crypto = require("crypto");
const { PEERS } = require("./spec.js");
const up = [], socks = new Set();
const mk = (port, fn) => new Promise((res, rej) => {
  const s = net.createServer((c) => { socks.add(c); c.on("close", () => socks.delete(c)); c.on("error", () => {}); fn(c); });
  s.once("error", rej); s.listen(port, "127.0.0.1", () => { up.push(s); res(); });
});
const behave = {
  tarpit: () => {},
  drip: (c) => { const t = setInterval(() => c.write("\0"), 200); c.on("close", () => clearInterval(t)); },
  garbage: (c) => c.write(crypto.randomBytes(65536)),
  flood: (c) => { const buf = Buffer.alloc(65536, 0x41); const pump = () => { while (!c.destroyed && c.write(buf)); if (!c.destroyed) c.once("drain", pump); }; pump(); },
  fin: (c) => c.end(),
  rst: (c) => c.resetAndDestroy(),
  http: (c) => c.on("data", () => c.write("HTTP/1.1 200 OK\r\nContent-Length: 2\r\n\r\nok")),
  echo: (c) => c.pipe(c),
  "huge-line": (c) => { const buf = Buffer.alloc(65536, 0x61); let n = 0; const pump = () => { while (n < 128 && !c.destroyed) { n++; if (!c.write(buf)) { c.once("drain", pump); return; } } }; pump(); },
};
exports.start = async () => { for (const [name, port] of PEERS) await mk(port, behave[name]); };
exports.stop = () => { for (const c of socks) c.destroy(); for (const s of up) s.close(); };
