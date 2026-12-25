#!/bin/sh
# Starts real replicated servers on 127.0.0.1, whose members
# TestLiveReplicas stops, cuts off and lets take over from each other:
#
#   Redis       primary 17001, replicas 17002 and 17003, Sentinels 17011-17013
#   Redis Cluster of three masters 17101-17103 with a replica each 17104-17106
#   MongoDB     a replica set of three, 28101-28103
#   RabbitMQ    a cluster of three, 15681-15683, with the quorum queue "orders"
#   PostgreSQL  primary 15501, streaming standby 15502
#   MariaDB     primary 13501, replica 13502
#
# "replicas.sh stop" ends them. Debian and Ubuntu: apt-get install
# redis-server redis-sentinel postgresql mariadb-server; the others run in
# Docker.
set -e
PW=Unagi-Test-1 # of throwaway servers that listen on this machine only
D=/tmp/live/repl
PGBIN=$(ls -d /usr/lib/postgresql/*/bin | head -1)
docker rm -f live-mr1 live-mr2 live-mr3 live-rq1 live-rq2 live-rq3 >/dev/null 2>&1 || true
docker network rm live-repl >/dev/null 2>&1 || true
for f in $D/*.pid; do
	pid=$(cat "$f" 2>/dev/null) || continue
	kill -CONT "$pid" 2>/dev/null || true
	kill -9 "$pid" 2>/dev/null || true
done
for n in pg1 pg2; do
	[ -d $D/$n ] && runuser -u postgres -- "$PGBIN/pg_ctl" -D $D/$n -m immediate stop >/dev/null 2>&1 || true
done
sleep 1
rm -rf $D
[ "$1" = stop ] && exit 0
mkdir -p $D && chmod 777 $D && cd $D
until_ok() { i=0; until "$@" >/dev/null 2>&1; do i=$((i + 1)); [ $i -gt 45 ] && { echo "not ready: $*" >&2; exit 1; }; sleep 1; done; }

redis() { # port options
	p=$1 && shift && mkdir -p r$p
	redis-server --port $p --bind 127.0.0.1 --requirepass $PW --masterauth $PW --save "" --dir $D/r$p --daemonize yes --pidfile $D/r$p.pid "$@" >/dev/null
}
redis 17001
redis 17002 --replicaof 127.0.0.1 17001
redis 17003 --replicaof 127.0.0.1 17001
for p in 17011 17012 17013; do
	mkdir -p s$p
	printf 'port %s\nbind 127.0.0.1\ndaemonize yes\npidfile %s/s%s.pid\ndir %s/s%s\nsentinel monitor shop 127.0.0.1 17001 2\nsentinel auth-pass shop %s\nsentinel down-after-milliseconds shop 2000\nsentinel failover-timeout shop 5000\n' $p $D $p $D $p $PW >s$p.conf
	redis-server s$p.conf --sentinel >/dev/null
done
for p in 17101 17102 17103 17104 17105 17106; do redis $p --cluster-enabled yes --cluster-node-timeout 2000; done
sleep 1
redis-cli -a $PW --no-auth-warning --cluster create 127.0.0.1:17101 127.0.0.1:17102 127.0.0.1:17103 127.0.0.1:17104 127.0.0.1:17105 127.0.0.1:17106 --cluster-replicas 1 --cluster-yes >/dev/null

docker network create live-repl >/dev/null
openssl rand -base64 300 | tr -d '\n' >key && chmod 644 key
for i in 1 2 3; do
	docker run -d --name live-mr$i --hostname live-mr$i --network live-repl -p 127.0.0.1:2810$i:27017 -v $D/key:/key.in:ro --entrypoint sh mongo:8 -c \
		"install -m 400 -o mongodb -g mongodb /key.in /tmp/key && exec docker-entrypoint.sh mongod --replSet shop --bind_ip_all --keyFile /tmp/key --setParameter enableTestCommands=1" >/dev/null
	docker run -d --name live-rq$i --hostname live-rq$i --network live-repl -p 127.0.0.1:1568$i:5672 -e RABBITMQ_ERLANG_COOKIE=live -e RABBITMQ_DEFAULT_USER=mon -e RABBITMQ_DEFAULT_PASS=$PW rabbitmq:4-management >/dev/null
done
until_ok docker exec live-mr1 mongosh --quiet --eval 'db.version()'
until_ok docker exec live-mr3 mongosh --quiet --eval 'db.version()'
docker exec live-mr1 mongosh --quiet --eval "rs.initiate({_id:'shop',settings:{electionTimeoutMillis:3000},members:[{_id:0,host:'live-mr1:27017',priority:5},{_id:1,host:'live-mr2:27017'},{_id:2,host:'live-mr3:27017'}]})" >/dev/null
until_ok docker exec live-mr1 mongosh --quiet --eval 'if(!db.hello().isWritablePrimary) quit(1)'
docker exec live-mr1 mongosh --quiet --eval "db.getSiblingDB('admin').createUser({user:'mon',pwd:'$PW',roles:['root']})" >/dev/null

mkdir pg1 pg2 && chown postgres:postgres pg1 pg2 && chmod 700 pg1 pg2
echo $PW >pw && chmod 644 pw
runuser -u postgres -- "$PGBIN/initdb" -D $D/pg1 -A scram-sha-256 --pwfile=$D/pw -U mon >/dev/null
echo "host all,replication all 127.0.0.1/32 scram-sha-256" >>pg1/pg_hba.conf
PGOPT="-c listen_addresses=127.0.0.1 -c unix_socket_directories=$D"
runuser -u postgres -- "$PGBIN/pg_ctl" -D $D/pg1 -o "-p 15501 $PGOPT" -l $D/pg1/log -w start >/dev/null
runuser -u postgres -- env PGPASSWORD=$PW "$PGBIN/pg_basebackup" -h 127.0.0.1 -p 15501 -U mon -D $D/pg2 -R -X stream >/dev/null
runuser -u postgres -- "$PGBIN/pg_ctl" -D $D/pg2 -o "-p 15502 $PGOPT" -l $D/pg2/log -w start >/dev/null

for i in 1 2; do
	mkdir my$i && chown mysql:mysql my$i
	mariadb-install-db --user=mysql --datadir=$D/my$i --auth-root-authentication-method=normal >/dev/null 2>&1
	mariadbd --user=mysql --datadir=$D/my$i --port=1350$i --bind-address=127.0.0.1 --socket=$D/my$i.sock --pid-file=$D/my$i.pid --server-id=$i --log-bin=b --gtid-domain-id=1 >my$i.log 2>&1 &
done
until_ok mariadb -S $D/my1.sock -e 'SELECT 1'
until_ok mariadb -S $D/my2.sock -e 'SELECT 1'
mariadb -S $D/my2.sock -e "CHANGE MASTER TO MASTER_HOST='127.0.0.1', MASTER_PORT=13501, MASTER_USER='mon', MASTER_PASSWORD='$PW', MASTER_USE_GTID=slave_pos, MASTER_CONNECT_RETRY=1; START SLAVE; SET GLOBAL read_only=1"
mariadb -S $D/my1.sock -e "CREATE USER mon@'127.0.0.1' IDENTIFIED BY '$PW'; GRANT ALL ON *.* TO mon@'127.0.0.1'"

for i in 1 2 3; do until_ok docker exec -u rabbitmq live-rq$i rabbitmqctl await_startup; done
for i in 2 3; do docker exec -u rabbitmq live-rq$i sh -c "rabbitmqctl stop_app && rabbitmqctl reset && rabbitmqctl join_cluster rabbit@live-rq1 && rabbitmqctl start_app" >/dev/null 2>&1; done
docker exec live-rq1 rabbitmqadmin -u mon -p $PW queues declare --name orders --type quorum --durable true >/dev/null
docker exec live-rq1 rabbitmqadmin -u mon -p $PW queues declare --name local --type classic --durable true >/dev/null
echo started
