#!/bin/sh
# Starts the proxies that TestLiveDomainProxy asks the world's registries
# through, on 127.0.0.1: squid on 3130 and microsocks on 3132, both for the
# user mon with the password geheim, and tinyproxy on 3131 for anybody. When
# this machine itself reaches the network through HTTPS_PROXY, squid and
# tinyproxy pass on to it what is not for this machine. "proxies.sh stop" ends them.
# Debian and Ubuntu: apt-get install squid tinyproxy-bin microsocks
set -e
D=/tmp/live/px
mkdir -p $D
for p in squid tiny socks; do
	pid=$(cat $D/$p.pid 2>/dev/null) || continue
	kill "$pid" 2>/dev/null || true
	while kill -0 "$pid" 2>/dev/null; do sleep 1; done
	rm -f $D/$p.pid
done
[ "$1" = stop ] && exit 0
UP=$(echo "$HTTPS_PROXY" | sed -E 's#^[a-z]+://([^@/]*@)?##; s#/.*##')
{
	echo "http_port 127.0.0.1:3130"
	echo "auth_param basic program $(ls /usr/lib/squid*/basic_ncsa_auth /usr/lib64/squid/basic_ncsa_auth 2>/dev/null | head -1) $D/pw"
	echo "auth_param basic realm live"
	echo "acl who proxy_auth REQUIRED"
	echo "http_access allow who"
	echo "http_access deny all"
	[ -z "$UP" ] || echo "cache_peer ${UP%:*} parent ${UP##*:} 0 no-query default"
	[ -z "$UP" ] || echo "acl here dst 127.0.0.0/8"
	[ -z "$UP" ] || echo "always_direct allow here"
	[ -z "$UP" ] || echo "never_direct allow all"
	echo "access_log stdio:$D/access.log"
	echo "cache_log $D/cache.log"
	echo "pid_filename none"
	echo "cache deny all"
	echo "shutdown_lifetime 1 second"
} >$D/squid.conf
echo "mon:$(openssl passwd -apr1 geheim)" >$D/pw
{
	echo "Port 3131"
	echo "Listen 127.0.0.1"
	echo "Timeout 30"
	echo "MaxClients 20"
	[ -z "$UP" ] || echo "Upstream http $UP"
	[ -z "$UP" ] || echo 'Upstream none "127.0.0.0/8"'
	echo "LogFile \"$D/tiny.log\""
} >$D/tiny.conf
chmod -R a+rwX $D
squid -N -f $D/squid.conf >/dev/null 2>&1 &
echo $! >$D/squid.pid
tinyproxy -d -c $D/tiny.conf >/dev/null 2>&1 &
echo $! >$D/tiny.pid
microsocks -i 127.0.0.1 -p 3132 -u mon -P geheim >/dev/null 2>&1 &
echo $! >$D/socks.pid
sleep 2
echo started
