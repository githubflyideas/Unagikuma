// Drives one Uptime Kuma provider with the inputs Uptime Kuma itself builds:
// heartbeat = Heartbeat.toJSON() plus the fields sendNotification adds; monitor = Monitor.toJSON() (it has tags).
// node kuma-driver.js <kumaDir> <id> <down|up>
const path = require("path");
const { C, NAME } = require("./spec.js");
const [dir, id, ev] = process.argv.slice(2);
const c = C.find((x) => x.id === id);
const P = require(path.join(dir, "server/notification-providers", c.kuma.file + ".js"));
const down = ev === "down";
const monitorJSON = { id: 1, name: NAME, type: "http", url: "https://www.example.com/", hostname: null, port: null, pathName: NAME, path: [NAME], tags: [] };
const heartbeatJSON = { monitorID: 1, status: down ? 0 : 1, time: "2026-12-04 10:00:00", msg: down ? "connect ECONNREFUSED 203.0.113.9:443" : "200 - OK",
  ping: down ? null : 42, important: true, duration: 60, retries: 0, response: null,
  timezone: "UTC", timezoneOffset: "+00:00", localDateTime: "2026-12-04 10:00:00" };
const msg = `[${NAME}] [${down ? "🔴 Down" : "✅ Up"}] ${heartbeatJSON.msg}`;
(async () => {
  const Database = require(path.join(dir, "server/database.js"));
  Database.initDataDir({ "data-dir": path.join(__dirname, "kuma-data") + "/" });
  await Database.connect(false, true, true);
  await Database.patch();
  await new P().send({ ...c.kuma.cfg }, msg, monitorJSON, heartbeatJSON);
})().then(() => process.exit(0)).catch((e) => { console.error(String((e && e.message) || e)); process.exit(1); });
