// Drives one Uptime Kuma notification provider: node kuma-driver.js <kumaDir> <id> <down|up>
const path = require("path");
const { C, NAME } = require("./spec.js");
const FILE = {"360messenger":"360messenger","46elks":"46elks","halopsa":"HaloPSA","alerta":"alerta","alertnow":"alertnow","bale":"bale","bearsms":"bearsms","bitrix24":"bitrix24","brevo":"brevo","callmebot":"call-me-bot","cellsynt":"cellsynt","clicksend":"clicksendsms","clickup":"clickup","egosms":"egosms","evolution":"evolution","flashduty":"flashduty","flowtriq":"flowtriq","freemobile":"freemobile","goalert":"goalert","gorush":"gorush","grafanaoncall":"grafana-oncall","gtx":"gtx-messaging","heii":"heii-oncall","homeassistant":"home-assistant","kook":"kook","lunasea":"lunasea","max":"max","milky":"milky","notifery":"notifery","notifyapp":"notifyapp","octopush":"octopush","onebot":"onebot","onechat":"onechat","onesender":"onesender","ooredoo":"ooredoo","openwa":"openwa","pagertree":"pagertree","plivo":"plivo","promosms":"promosms","pumble":"pumble","pushy":"pushy","resend":"resend","sendgrid":"send-grid","serwersms":"serwersms","sevenio":"sevenio","signal":"signal","signalgrid":"signalgrid","signl4":"signl4","smsgateway":"sms-gateway","smsplanet":"sms-planet","smseagle":"smseagle","smsmanager":"smsmanager","smspartner":"smspartner","splunk":"splunk","spug":"spugpush","squadcast":"squadcast","stackfield":"stackfield","techulus":"techulus-push","telnyx":"telnyx","threema":"threema","turbosmtp":"turbosmtp","vk":"vk","vkteams":"vkteams","waha":"waha","whapi":"whapi","wpush":"wpush","wxpusher":"wxpusher","yzj":"yzj","zohocliq":"zoho-cliq","nextcloudtalk":"nextcloudtalk","twilio":"twilio"};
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
