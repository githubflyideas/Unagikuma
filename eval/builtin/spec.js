// Service-check eval: real Redis, PostgreSQL, MariaDB and snmpd servers (fix.js
// starts them on local ports), a stand-in NTP server, and ICMP. "want" is what
// any monitor must conclude: up when the service answers and lets the
// credentials in, down when it refuses them, is not there or stays silent.
const C = [];
const add = (id, want, line) => C.push({ id, want, line });
const R = 7201, RP = 7202, PG = 7211, MY = 7221, SN = 7231, NTP = 7241, NTP16 = 7242, CLOSED = 7299;
add("ping-up", "up", "IN PING 127.0.0.1");
add("ping-unreachable", "down", "IN PING 10.255.255.1 timeout=4s");
add("ping-nxdomain", "down", "IN PING nx.invalid");
add("redis-up", "up", `IN TCP 127.0.0.1:${R} proto=redis`);
add("redis-needs-password", "down", `IN TCP 127.0.0.1:${RP} proto=redis`);
add("redis-auth-ok", "up", `IN TCP 127.0.0.1:${RP} proto=redis password=secret`);
add("redis-auth-bad", "down", `IN TCP 127.0.0.1:${RP} proto=redis password=wrong`);
add("redis-closed", "down", `IN TCP 127.0.0.1:${CLOSED} proto=redis`);
add("postgres-up", "up", `IN TCP 127.0.0.1:${PG} proto=postgres user=mon password=p database=app`);
add("postgres-bad-password", "down", `IN TCP 127.0.0.1:${PG} proto=postgres user=mon password=x database=app`);
add("postgres-closed", "down", `IN TCP 127.0.0.1:${CLOSED} proto=postgres user=mon password=p database=app`);
add("mysql-up", "up", `IN TCP 127.0.0.1:${MY} proto=mysql user=mon password=p`);
add("mysql-bad-password", "down", `IN TCP 127.0.0.1:${MY} proto=mysql user=mon password=x`);
add("mysql-closed", "down", `IN TCP 127.0.0.1:${CLOSED} proto=mysql user=mon password=p`);
add("snmp-up", "up", `IN SNMP 127.0.0.1:${SN} community=public`);
add("snmp-bad-community", "down", `IN SNMP 127.0.0.1:${SN} community=nope timeout=3s retransmit=0`);
add("snmp-closed", "down", `IN SNMP 127.0.0.1:${CLOSED} community=public timeout=3s retransmit=0`);
add("ntp-up", "up", `IN NTP 127.0.0.1:${NTP}`);
add("ntp-unsynchronised", "down", `IN NTP 127.0.0.1:${NTP16}`);
add("ntp-silent", "down", `IN NTP 127.0.0.1:${CLOSED} timeout=3s retransmit=0`);
module.exports = { C, R, RP, PG, MY, SN, NTP, NTP16 };
