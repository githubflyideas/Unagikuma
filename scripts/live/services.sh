#!/bin/sh
# Starts a real MQTT broker (Mosquitto), RADIUS (FreeRADIUS), SNMP (Net-SNMP),
# DNS (BIND), NTP (chrony), SSH and SFTP (OpenSSH), SIP (Asterisk), SMTP and
# WebSocket (Mailpit) and gRPC (etcd) on 127.0.0.1, for TestLiveServices (go
# test -tags live -run TestLiveServices ./internal/probe). Needs root, Docker
# and the packages (apt-get install mosquitto mosquitto-clients freeradius snmpd bind9 chrony
# openssh-server asterisk). "services.sh stop" ends them.
D=/tmp/live/services PW=Unagi-Test-1 # of services that listen on this machine only
docker rm -f live-mail live-etcd >/dev/null 2>&1
for f in "$D"/*.pid; do [ -s "$f" ] && kill "$(cat "$f")" 2>/dev/null; done
[ "$1" = stop ] && exit 0
set -e
rm -rf "$D" && mkdir -p "$D" && chmod 755 /tmp/live "$D"

mosquitto_passwd -b -c "$D/mqtt.pw" mon $PW
mosquitto_passwd -b "$D/mqtt.pw" ro $PW
printf 'user mon\ntopic readwrite live/#\ntopic read $SYS/#\nuser ro\ntopic read live/#\n' >"$D/mqtt.acl"
printf 'listener 18830 127.0.0.1\nallow_anonymous false\npassword_file %s\nacl_file %s\nsys_interval 1\n' "$D/mqtt.pw" "$D/mqtt.acl" >"$D/mqtt.conf"
chmod 644 "$D"/mqtt.*
mosquitto -c "$D/mqtt.conf" >"$D/mqtt.log" 2>&1 &
echo $! >"$D/mqtt.pid"

cp -r /etc/freeradius/3.0 "$D/radius"
rm -f "$D"/radius/mods-enabled/eap "$D"/radius/sites-enabled/*
sed -i 's/^\(\s*\)user = freerad/\1user = root/; s/^\(\s*\)group = freerad/\1group = root/' "$D/radius/radiusd.conf"
printf 'mon Cleartext-Password := "%s"\n' $PW >"$D/radius/mods-config/files/authorize"
cat >"$D/radius/sites-enabled/live" <<EOF
server live {
	listen {
		type = auth
		ipaddr = 127.0.0.1
		port = 18120
	}
	authorize {
		files
		pap
	}
	authenticate {
		Auth-Type PAP {
			pap
		}
	}
}
EOF
printf 'client live {\n ipaddr = 127.0.0.1\n secret = radius-secret\n require_message_authenticator = yes\n}\n' >"$D/radius/clients.conf"
freeradius -f -d "$D/radius" >"$D/radius.log" 2>&1 &
echo $! >"$D/radius.pid"

cat >"$D/snmpd.conf" <<EOF
agentaddress udp:127.0.0.1:1161
rocommunity live
createUser mon SHA $PW AES $PW
rouser mon authPriv
sysLocation rack 7
persistentDir $D
EOF
snmpd -f -Lf "$D/snmp.log" -C -c "$D/snmpd.conf" &
echo $! >"$D/snmp.pid"

mkdir "$D/dns" && chmod 777 "$D/dns"
printf '$TTL 60\n@ SOA ns. admin. 1 60 60 60 60\n@ NS ns.live.test.\nns A 127.0.0.1\nwww A 192.0.2.10\nwww A 192.0.2.11\n@ MX 10 mail.live.test.\nt TXT "v=live"\n' >"$D/dns/zone"
printf 'options { directory "%s"; listen-on port 1053 { 127.0.0.1; }; listen-on-v6 { none; }; recursion no; pid-file none; dnssec-validation no; };\ncontrols {};\nzone "live.test" { type primary; file "zone"; };\n' "$D/dns" >"$D/dns/named.conf"
named -g -c "$D/dns/named.conf" >"$D/dns.log" 2>&1 &
echo $! >"$D/dns.pid"

printf 'local stratum 8\nport 1123\nbindaddress 127.0.0.1\nallow 127.0.0.1\ncmdport 0\nbindcmdaddress /\npidfile %s\ndriftfile %s\n' "$D/chrony.pid" "$D/drift" >"$D/chrony.conf"
chronyd -x -d -u root -f "$D/chrony.conf" >"$D/ntp.log" 2>&1 &

mkdir -p /run/sshd
ssh-keygen -q -t ed25519 -N '' -f "$D/hostkey"
ssh-keygen -q -t ed25519 -N '' -f "$D/userkey"
cp "$D/userkey.pub" "$D/authorized" && chmod 644 "$D/authorized"
printf 'Port 10022\nListenAddress 127.0.0.1\nHostKey %s\nPidFile %s\nAuthorizedKeysFile %s\nStrictModes no\nPermitRootLogin prohibit-password\nSubsystem sftp internal-sftp\n' "$D/hostkey" "$D/ssh.pid" "$D/authorized" >"$D/sshd.conf"
/usr/sbin/sshd -f "$D/sshd.conf"

cp -r /etc/asterisk "$D/asterisk"
printf '[general]\nudpbindaddr=127.0.0.1:15060\n' >"$D/asterisk/sip.conf"
printf '[modules]\nautoload=yes\nnoload => chan_iax2.so\nnoload => chan_pjsip.so\nnoload => res_pjsip.so\nnoload => chan_unistim.so\nnoload => chan_mgcp.so\nnoload => chan_skinny.so\n' >"$D/asterisk/modules.conf"
sed -i "s|^\[directories\].*|[directories]|; s|^astetcdir.*|astetcdir => $D/asterisk|; s|^astrundir.*|astrundir => $D|" "$D/asterisk/asterisk.conf"
asterisk -f -C "$D/asterisk/asterisk.conf" >"$D/sip.log" 2>&1 &
echo $! >"$D/sip.pid"

docker run -d --name live-mail -p 127.0.0.1:1025:1025 -p 127.0.0.1:8025:8025 -e MP_SMTP_AUTH="mon:$PW" -e MP_SMTP_AUTH_ALLOW_INSECURE=1 axllent/mailpit >/dev/null
docker run -d --name live-etcd -p 127.0.0.1:2379:2379 quay.io/coreos/etcd:v3.5.21 etcd --listen-client-urls http://0.0.0.0:2379 --advertise-client-urls http://127.0.0.1:2379 >/dev/null
sleep 6
mosquitto_pub -p 18830 -u mon -P $PW -t live/temperature -m 21.5 -r
mosquitto_pub -p 18830 -u mon -P $PW -t live/json -m '{"t":21.5}' -r
echo started
