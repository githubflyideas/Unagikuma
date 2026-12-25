#!/bin/sh
# Starts what stands behind the address of an Oracle cluster: a listener that
# has no database of its own and sends clients on to two that have (23ai and
# 21c), over TCP on 127.0.0.1:1525 and over TLS on :2485. The first database
# also answers by itself, on :1522 and over TLS on :2484. It then prints the
# variables that TestLiveOracleCluster needs. "oracle-cluster.sh stop"
# removes everything. Needs docker, java and openssl, and fetches Oracle's
# own wallet tool from Maven Central.
#
# This is the listener and the redirect of a RAC SCAN address, not RAC: the
# two databases do not share their data.
set -e
PW=Unagi-Test-1 # of throwaway containers that listen on this machine only
D=/tmp/live/ora
docker rm -f live-ora live-orb live-scan >/dev/null 2>&1 || true
docker network rm live-ora >/dev/null 2>&1 || true
[ "$1" = stop ] && exit 0

# A certificate authority, a certificate for localhost, and the wallet that
# Oracle reads them from.
mkdir -p $D && cd $D
get() { # artifact sha256
	[ -f "$1.jar" ] && echo "$2  $1.jar" | sha256sum -c --quiet 2>/dev/null && return
	curl -fsSL --retry 5 --retry-delay 10 --retry-all-errors -o "$1.jar" "https://repo1.maven.org/maven2/com/oracle/database/security/$1/21.11.0.0/$1-21.11.0.0.jar"
	echo "$2  $1.jar" | sha256sum -c --quiet
}
get oraclepki eb199ce8b586c383c4d3d019892d816654f2c2bbeafa360d7918b1d07ba99ba9
get osdt_core df4576f0c243b754725b781cce329fae48b83887c1c422ca3fce494228f11371
get osdt_cert 06ce7a9456e6d8e206779f4fab5c089e0bc2221ae6090b227b82474d1d3d0787
rm -rf w && mkdir -p w/tls
openssl req -x509 -newkey rsa:2048 -nodes -keyout ca.key -out ca.crt -days 3650 -subj /CN=live-ora-ca -addext basicConstraints=critical,CA:TRUE 2>/dev/null
openssl req -new -newkey rsa:2048 -nodes -keyout s.key -subj /CN=localhost -out s.csr 2>/dev/null
printf 'subjectAltName=DNS:localhost,IP:127.0.0.1\nextendedKeyUsage=serverAuth\n' >ext
openssl x509 -req -in s.csr -CA ca.crt -CAkey ca.key -CAcreateserial -days 3650 -extfile ext -out s.crt 2>/dev/null
openssl pkcs12 -export -inkey s.key -in s.crt -certfile ca.crt -out s.p12 -passout pass:$PW
pki() { java -cp oraclepki.jar:osdt_core.jar:osdt_cert.jar oracle.security.pki.textui.OraclePKITextUI "$@" -pwd $PW >/dev/null 2>&1; }
pki wallet create -wallet w/tls -auto_login
pki wallet add -wallet w/tls -trusted_cert -cert ca.crt
pki wallet import_pkcs12 -wallet w/tls -pkcs12file s.p12 -pkcs12pwd $PW
chmod -R a+rX w

FREE=gvenzl/oracle-free:23-slim-faststart XE=gvenzl/oracle-xe:21-slim-faststart
WALLET="SSL_CLIENT_AUTHENTICATION = FALSE
WALLET_LOCATION = (SOURCE = (METHOD = FILE)(METHOD_DATA = (DIRECTORY = /opt/oracle/w/tls)))"
docker network create live-ora >/dev/null
docker run -d --name live-ora --network live-ora -p 127.0.0.1:1522:1521 -p 127.0.0.1:2484:2484 -v $D/w:/opt/oracle/w:ro --shm-size 1g \
	-e ORACLE_PASSWORD=$PW -e APP_USER=mon -e APP_USER_PASSWORD=$PW $FREE >/dev/null
docker run -d --name live-orb --network live-ora --shm-size 1g -e ORACLE_PASSWORD=$PW -e APP_USER=mon -e APP_USER_PASSWORD=$PW $XE >/dev/null
docker run -d --name live-scan --network live-ora -p 127.0.0.1:1525:1521 -p 127.0.0.1:2485:2484 -v $D/w:/opt/oracle/w:ro --entrypoint sh $FREE -c "cat > \$ORACLE_HOME/network/admin/listener.ora <<L
LISTENER = (DESCRIPTION_LIST = (DESCRIPTION = (ADDRESS = (PROTOCOL = TCP)(HOST=)(PORT = 1521))(ADDRESS = (PROTOCOL = TCPS)(HOST=)(PORT = 2484))))
VALID_NODE_CHECKING_REGISTRATION_LISTENER = OFF
$WALLET
L
lsnrctl start; exec sleep infinity" >/dev/null
ip() { docker inspect -f '{{range .NetworkSettings.Networks}}{{.IPAddress}}{{end}}' "$1"; }
A=$(ip live-ora) B=$(ip live-orb) L=$(ip live-scan)
ready() { i=0; until docker logs "$1" 2>&1 | grep -q "DATABASE IS READY"; do i=$((i + 1)); [ $i -gt 90 ] && { echo "$1 is not ready" >&2; exit 1; }; sleep 2; done; }
sql() { docker exec -i "$1" sqlplus -s / as sysdba | grep -i "ora-" && exit 1 || true; }
ready live-ora
ready live-orb

# TLS on the first database: its listener, and the wallet of the instance,
# which has to trust that listener to offer the TLS address to the other one.
docker exec live-ora sh -c "cd /opt/oracle/oradata/dbconfig/FREE && cat > listener.ora <<L
LISTENER = (DESCRIPTION_LIST = (DESCRIPTION = (ADDRESS = (PROTOCOL = IPC)(KEY = EXTPROC_FOR_FREE))(ADDRESS = (PROTOCOL = TCP)(HOST=)(PORT = 1521))(ADDRESS = (PROTOCOL = TCPS)(HOST=)(PORT = 2484))))
DEFAULT_SERVICE_LISTENER = FREE
$WALLET
L
echo '$WALLET' >> sqlnet.ora; lsnrctl stop; lsnrctl start" >/dev/null
join() { # container pluggable-database own-service local-listener
	sql "$1" <<Q
ALTER SYSTEM SET local_listener='$4' SCOPE=MEMORY;
ALTER SYSTEM SET remote_listener='(ADDRESS=(PROTOCOL=TCP)(HOST=$L)(PORT=1521))' SCOPE=MEMORY;
ALTER SESSION SET CONTAINER=$2;
EXEC dbms_service.create_service('shop','shop');
EXEC dbms_service.start_service('shop');
EXEC dbms_service.create_service('$3','$3');
EXEC dbms_service.start_service('$3');
ALTER SYSTEM REGISTER;
Q
}
sql live-ora <<Q
ALTER SYSTEM SET wallet_root='/opt/oracle/w' SCOPE=SPFILE;
SHUTDOWN IMMEDIATE;
STARTUP;
Q
join live-ora FREEPDB1 shop1 "(DESCRIPTION=(ADDRESS_LIST=(ADDRESS=(PROTOCOL=TCP)(HOST=$A)(PORT=1521))(ADDRESS=(PROTOCOL=TCPS)(HOST=$A)(PORT=2484))))"
join live-orb XEPDB1 shop2 "(ADDRESS=(PROTOCOL=TCP)(HOST=$B)(PORT=1521))"
sleep 8 # until both have registered
echo "SSL_CERT_FILE=$D/ca.crt LIVE_ORA_A=$A LIVE_ORA_B=$B go test -tags live -run TestLiveOracleCluster ./internal/probe"
