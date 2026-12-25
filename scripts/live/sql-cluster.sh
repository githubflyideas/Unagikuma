#!/bin/sh
# Starts real database clusters on 127.0.0.1, whose majority
# TestLiveSQLCluster takes away, and a pooler:
#
#   Galera      three MariaDB nodes, 14501-14503
#   MySQL       a replication group of three, 14601-14603
#   PostgreSQL  15601, and PgBouncer in front of it, 16432
#
# "sql-cluster.sh stop" ends them. All but PgBouncer run in Docker; Debian
# and Ubuntu: apt-get install pgbouncer.
set -e
PW=Unagi-Test-1 # of throwaway servers that listen on this machine only
D=/tmp/live/sqlc
docker rm -f live-g1 live-g2 live-g3 live-m1 live-m2 live-m3 live-pg >/dev/null 2>&1 || true
docker network rm live-sqlc >/dev/null 2>&1 || true
[ -f $D/pgb.pid ] && kill "$(cat $D/pgb.pid)" 2>/dev/null || true
rm -rf $D
[ "$1" = stop ] && exit 0
mkdir -p $D && chmod 777 $D
until_ok() { t=0; until "$@" >/dev/null 2>&1; do t=$((t + 1)); [ $t -gt 60 ] && { echo "not ready: $*" >&2; exit 1; }; sleep 1; done; }
my() { n=$1 && shift && docker exec live-$n mysql -h 127.0.0.1 -uroot -p$PW -N -e "$*" 2>/dev/null; }
maria() { n=$1 && shift && docker exec live-$n mariadb -h 127.0.0.1 -uroot -p$PW -N -e "$*" 2>/dev/null; }
size() { [ "$(maria g1 "SHOW STATUS LIKE 'wsrep_cluster_size'" | awk '{print $2}')" = "$1" ]; }
online() { [ "$(my m1 "SELECT COUNT(*) FROM performance_schema.replication_group_members WHERE MEMBER_STATE='ONLINE'")" = "$1" ]; }

docker network create live-sqlc >/dev/null
galera() { # node, address of the cluster
	docker run -d --name live-$1 --hostname $1 --network live-sqlc --network-alias $1 -p 127.0.0.1:1450${1#g}:3306 -e MARIADB_ROOT_PASSWORD=$PW -e MARIADB_USER=mon -e MARIADB_PASSWORD=$PW mariadb:latest \
		--wsrep-on=ON --wsrep-provider=/usr/lib/galera/libgalera_smm.so --binlog-format=ROW --innodb-autoinc-lock-mode=2 \
		--wsrep-cluster-name=live --wsrep-cluster-address=$2 --wsrep-node-address=$1 --wsrep-sst-method=rsync --bind-address=0.0.0.0 >/dev/null
}
galera g1 gcomm://
for i in 1 2 3; do
	docker run -d --name live-m$i --hostname m$i --network live-sqlc --network-alias m$i -p 127.0.0.1:1460$i:3306 -e MYSQL_ROOT_PASSWORD=$PW mysql:8.4 \
		--server-id=$i --gtid-mode=ON --enforce-gtid-consistency=ON --log-bin=b --report-host=m$i --innodb-buffer-pool-size=64M --plugin-load-add=group_replication.so \
		--loose-group-replication-group-name=aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa --loose-group-replication-start-on-boot=OFF --loose-group-replication-recovery-get-public-key=ON \
		--loose-group-replication-local-address=m$i:33061 --loose-group-replication-group-seeds=m1:33061,m2:33061,m3:33061 >/dev/null
done
docker run -d --name live-pg -p 127.0.0.1:15601:5432 -e POSTGRES_USER=mon -e POSTGRES_PASSWORD=$PW postgres:16-alpine >/dev/null
until_ok size 1
galera g2 gcomm://g1,g2,g3
galera g3 gcomm://g1,g2,g3
for i in 1 2 3; do
	until_ok my m$i 'SELECT 1'
	my m$i "SET SQL_LOG_BIN=0; CREATE USER rpl@'%' IDENTIFIED BY '$PW'; GRANT REPLICATION SLAVE, CONNECTION_ADMIN, BACKUP_ADMIN, GROUP_REPLICATION_STREAM ON *.* TO rpl@'%'; SET SQL_LOG_BIN=1; RESET BINARY LOGS AND GTIDS; CHANGE REPLICATION SOURCE TO SOURCE_USER='rpl', SOURCE_PASSWORD='$PW' FOR CHANNEL 'group_replication_recovery'"
done
my m1 "SET GLOBAL group_replication_bootstrap_group=ON; START GROUP_REPLICATION; SET GLOBAL group_replication_bootstrap_group=OFF; CREATE USER mon@'%' IDENTIFIED BY '$PW'; GRANT REPLICATION CLIENT ON *.* TO mon@'%'; GRANT SELECT ON performance_schema.replication_group_members TO mon@'%'; CREATE USER bare@'%' IDENTIFIED BY '$PW'; GRANT REPLICATION CLIENT ON *.* TO bare@'%'"
my m2 "START GROUP_REPLICATION"
my m3 "START GROUP_REPLICATION"

printf '"mon" "%s"\n' $PW >$D/users
printf '[databases]\n* = host=127.0.0.1 port=15601\n[pgbouncer]\nlisten_addr = 127.0.0.1\nlisten_port = 16432\nunix_socket_dir =\nauth_type = plain\nauth_file = %s/users\npool_mode = transaction\nlogfile = %s/pgb.log\npidfile = %s/pgb.pid\n' $D $D $D >$D/pgb.ini
runuser -u nobody -- pgbouncer -q -d $D/pgb.ini
until_ok size 3
until_ok online 3
until_ok docker exec live-pg psql -h 127.0.0.1 -U mon -c 'SELECT 1'
echo ready
