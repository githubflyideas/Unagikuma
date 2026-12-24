#!/bin/sh
# Starts real Oracle databases in containers on 127.0.0.1, with the accounts
# and data that TestLiveOracle expects (LIVE_ORACLE="23" go test -tags live
# -run TestLiveOracle ./internal/probe): "oracle.sh 23 21 11", all three
# without a word. "oracle.sh stop" removes them, "oracle.sh log" fails when
# a server has complained about a connection of the check.
set -e
PW=Unagi-Test-1 # of throwaway containers that listen on this machine only
DBS="live-or23 live-or21 live-or11"
case "$1" in
stop)
	docker rm -f $DBS >/dev/null 2>&1 || true
	exit 0
	;;
log)
	bad=0
	for db in $DBS; do
		docker inspect $db >/dev/null 2>&1 || continue
		n=$(docker exec $db sh -c "cat \$(find / -name 'alert_*.log' 2>/dev/null) | grep -c 'ORA-609\|TNS-12592\|TNS-12537'" || true)
		echo "$db: $n complaints"
		[ "$n" = 0 ] || bad=1
	done
	exit $bad
	;;
esac
[ $# -gt 0 ] || set -- 23 21 11
until_ok() { i=0; until "$@" >/dev/null 2>&1; do i=$((i + 1)); [ $i -gt 90 ] && { echo "not ready: $*" >&2; exit 1; }; sleep 2; done; }
of() { # release: image, port, service
	case "$1" in
	23) echo "free:23 1522 FREEPDB1" ;;
	21) echo "xe:21 1523 XEPDB1" ;;
	11) echo "xe:11 1524 XE" ;;
	*) echo "unknown release $1" >&2 && exit 1 ;;
	esac
}
start() { # release image port
	docker rm -f "live-or$1" >/dev/null 2>&1 || true
	docker run -d --name "live-or$1" -p 127.0.0.1:"$3":1521 --shm-size 1g -e ORACLE_PASSWORD=$PW -e APP_USER=mon -e APP_USER_PASSWORD=$PW gvenzl/oracle-"$2"-slim-faststart >/dev/null
}
fill() { # release image port service
	until_ok docker exec "live-or$1" sh -c "echo exit | sqlplus -s -L mon/$PW@//localhost/$4"
	docker exec -i "live-or$1" sqlplus -s "system/$PW@//localhost/$4" >/dev/null <<EOF
CREATE TABLE mon.orders (id NUMBER);
INSERT INTO mon.orders SELECT level FROM dual CONNECT BY level <= 4;
COMMIT;
CREATE PROFILE soon LIMIT PASSWORD_LIFE_TIME 1/1440 PASSWORD_GRACE_TIME 30;
CREATE USER soon IDENTIFIED BY "$PW" PROFILE soon;
CREATE USER locked IDENTIFIED BY "$PW" ACCOUNT LOCK;
CREATE USER nosession IDENTIFIED BY "$PW";
GRANT CREATE SESSION TO soon, locked;
ALTER PROFILE DEFAULT LIMIT FAILED_LOGIN_ATTEMPTS UNLIMITED;
EXIT
EOF
}
for r in "$@"; do start "$r" $(of "$r"); done
for r in "$@"; do fill "$r" $(of "$r"); done
sleep 90 # the password of "soon" lasts one minute, and then 30 days of grace
echo started
