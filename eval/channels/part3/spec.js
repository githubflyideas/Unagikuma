// Channel benchmark, part 3: six channels the HTTPS-only harness could not reach.
// Each check follows the service's public API or protocol, not either product's code.
const NAME = "web-01";
const C = [
  { id: "alertnow", proto: "https", host: "alertnow.test", S: "ANSEKRET", path: /^\/ANSEKRET$/,
    down: (r) => r.text.includes(NAME), up: (r, d) => /"status"\s*:\s*"close"/.test(r.body) || (r.text.includes(NAME) && r.text !== d.text),
    reply: { status: 200, body: {} },
    kuma: { file: "alertnow", cfg: { alertNowWebhookURL: "https://alertnow.test/ANSEKRET" } },
    unagi: { kind: "webhook", opts: { preset: "alertnow", url: "https://alertnow.test/ANSEKRET" } } },
  // Heii's manual-trigger API: POST /triggers/{id}/alert to raise, /resolve to clear; Bearer key.
  { id: "heii", proto: "https", host: "heiioncall.com", S: "HESEKRET", path: /^\/triggers\/trig1\/(alert|resolve)$/,
    down: (r) => r.path.endsWith("/alert"), up: (r) => r.path.endsWith("/resolve"),
    reply: { status: 200, body: {} },
    kuma: { file: "heii-oncall", cfg: { heiiOnCallApiKey: "HESEKRET", heiiOnCallTriggerId: "trig1" } },
    unagi: { kind: "webhook", opts: { preset: "heii", "api-key": "HESEKRET", key: "trig1" } } },
  // SquadCast incident webhook: status "trigger" opens, "resolve" closes.
  { id: "squadcast", proto: "https", host: "api.squadcast.com", S: "SQSEKRET", path: /^\/v2\/incidents\/api\/SQSEKRET$/,
    down: (r) => r.text.includes(NAME), up: (r) => /"status"\s*:\s*"resolve"/.test(r.body),
    reply: { status: 202, body: "" },
    kuma: { file: "squadcast", cfg: { squadcastWebhookURL: "https://api.squadcast.com/v2/incidents/api/SQSEKRET" } },
    unagi: { kind: "webhook", opts: { preset: "squadcast", url: "https://api.squadcast.com/v2/incidents/api/SQSEKRET" } } },
  // Apprise: one notification reaching the Apprise target; the key is in the path.
  { id: "apprise", proto: "https", host: "apprise.test", S: "APSEKRET", path: /^\/notify\/APSEKRET$/,
    down: (r) => r.text.includes(NAME), up: (r, d) => r.text.includes(NAME) && r.text !== d.text,
    reply: { status: 200, body: {} },
    kuma: { file: "apprise", cfg: { appriseURL: "jsons://apprise.test/notify/APSEKRET" } },
    unagi: { kind: "webhook", opts: { preset: "apprise", server: "https://apprise.test", key: "APSEKRET" } } },
  // Aliyun SendSms (RPC style): the request must carry a valid HMAC-SHA1 signature made with the secret.
  { id: "aliyunsms", proto: "aliyun", host: "dysmsapi.aliyuncs.com", S: "ALISEKRET", path: /^\/$/,
    down: (r) => r.text.includes(NAME), up: (r, d) => r.text.includes(NAME) && r.text !== d.text,
    reply: { status: 200, body: { Code: "OK", Message: "OK", BizId: "1", RequestId: "r" } },
    kuma: { file: "aliyun-sms", cfg: { accessKeyId: "LTAIKEY", secretAccessKey: "ALISEKRET", phonenumber: "13800000000", signName: "Bench", templateCode: "SMS_1" } },
    unagi: { kind: "aliyun-sms", opts: { "access-key-id": "LTAIKEY", "access-key-secret": "ALISEKRET", "sign-name": "Bench", "template-code": "SMS_1", phones: "13800000000" } } },
  // SMTP: AUTH with the password, one mail from/to the configured addresses.
  { id: "smtp", proto: "smtp", host: "smtp.test", S: "SMTPSEKRET", path: /.*/,
    down: (r) => r.text.includes(NAME), up: (r, d) => r.text.includes(NAME) && r.text !== d.text,
    kuma: { file: "smtp", cfg: { smtpHost: "smtp.test", smtpPort: 2525, smtpSecure: false, smtpIgnoreTLSError: false, smtpUsername: "u@example.com", smtpPassword: "SMTPSEKRET", smtpFrom: "a@example.com", smtpTo: "b@example.com" } },
    unagi: { kind: "email", opts: { via: "smtp", host: "smtp.test", port: "2525", tls: "none", username: "u@example.com", password: "SMTPSEKRET", from: "a@example.com", to: "b@example.com" } } },
];
module.exports = { C, NAME };
