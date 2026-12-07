// Hostile-peer eval: every protocol check is pointed at a listener that does
// not behave. Whatever the protocol, a monitor must conclude "down" (never
// "up", never hang) and must conclude it within its own timeout plus a small
// allowance: a check that a silent, dribbling or flooding peer can keep busy
// past its timeout lets one bad service stall the monitoring of the rest.
const PROTOS = ["redis", "postgres", "mysql", "grpc", "smtp", "websocket", "mqtt", "amqp", "mongodb", "ssh", "kafka", "mssql", "oracle"];
// Behaviours, each on its own port (see peers.js).
const PEERS = [
  ["tarpit", 7501],      // accepts, never says anything
  ["drip", 7502],        // one byte every 200 ms, forever
  ["garbage", 7503],     // 64 KiB of random bytes, then keeps the line open
  ["flood", 7504],       // endless stream, as fast as the reader takes it
  ["fin", 7505],         // accepts and closes at once
  ["rst", 7506],         // accepts and resets the connection
  ["http", 7507],        // a web server answering 200 OK to anything
  ["echo", 7508],        // sends back whatever it receives
  ["huge-line", 7509],   // one line of 8 MiB without a line end
];
const TIMEOUT = 3, ALLOW = 2.5; // seconds
const MEM_MB = 128; // peak resident memory of the whole check
const C = [];
for (const [peer, port] of PEERS) for (const p of PROTOS)
  C.push({ id: `${p}-${peer}`, want: "down", line: `IN TCP 127.0.0.1:${port} proto=${p} timeout=${TIMEOUT}s`, limit: TIMEOUT + ALLOW });
module.exports = { C, MEM_MB, PEERS, TIMEOUT, ALLOW };
