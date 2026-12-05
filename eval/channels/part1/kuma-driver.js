// Drives one Uptime Kuma notification provider: node kuma-driver.js <kumaDir> <id> <down|up>
const path = require("path");
const { C, NAME } = require("./spec.js");
const FILE = { telegram: "telegram", discord: "discord", slack: "slack", teams: "teams", mattermost: "mattermost", rocketchat: "rocket-chat",
  googlechat: "google-chat", feishu: "feishu", dingtalk: "dingding", wecom: "wecom", gotify: "gotify", ntfy: "ntfy", pushover: "pushover",
  pagerduty: "pagerduty", opsgenie: "opsgenie", matrix: "matrix", serverchan: "serverchan", pushplus: "pushplus", bark: "bark", line: "line",
  pushbullet: "pushbullet", pushdeer: "pushdeer", webhook: "webhook", jsm: "jira-service-management", keep: "keep" };
const [dir, id, ev] = process.argv.slice(2);
const c = C.find((x) => x.id === id);
const P = require(path.join(dir, "server/notification-providers", FILE[id] + ".js"));
const down = ev === "down";
const monitorJSON = { id: 1, name: NAME, type: "http", url: "https://www.example.com/", hostname: null, port: null, pathName: NAME, path: [NAME] };
const heartbeatJSON = { monitorID: 1, status: down ? 0 : 1, msg: down ? "connect ECONNREFUSED 203.0.113.9:443" : "200 - OK",
  time: "2026-12-04 10:00:00", localDateTime: "2026-12-04 10:00:00", timezone: "UTC", timezoneOffset: "+00:00", ping: down ? null : 42 };
const msg = `[${NAME}] [${down ? "🔴 Down" : "✅ Up"}] ${heartbeatJSON.msg}`; // the line Kuma builds for every provider
// Providers read Kuma's settings (base URL and the like) from its database, as in the real server.
(async () => {
  const Database = require(path.join(dir, "server/database.js"));
  Database.initDataDir({ "data-dir": path.join(__dirname, "kuma-data") + "/" });
  await Database.connect(false, true, true);
  await Database.patch();
  await new P().send({ ...c.kuma }, msg, monitorJSON, heartbeatJSON);
})()
  .then(() => process.exit(0))
  .catch((e) => { console.error(String(e && e.message || e)); process.exit(1); });
