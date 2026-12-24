#!/bin/sh
# Starts real RabbitMQ, Kafka 3 and 4, MongoDB 8 and 4.4, SQL Server and
# Oracle 23ai, 21c and 11.2 in containers on 127.0.0.1, with the accounts and data that TestLiveDeep
# expects (go test -tags live -run TestLiveDeep ./internal/probe). Needs
# Docker and about 10 GB of memory. "deep.sh stop" removes them.
set -e
PW=Unagi-Test-1 # of throwaway containers that listen on this machine only
ALL="live-rmq live-kf3 live-kf4 live-mg8 live-mg4 live-ms live-or23 live-or21 live-or11"
docker rm -f $ALL >/dev/null 2>&1 || true
[ "$1" = stop ] && exit 0
mkdir -p /tmp/live
cat >/tmp/live/jaas.conf <<EOF
KafkaServer {
  org.apache.kafka.common.security.plain.PlainLoginModule required username="admin" password="$PW" user_admin="$PW" user_mon="$PW";
  org.apache.kafka.common.security.scram.ScramLoginModule required username="admin" password="$PW";
};
EOF
kafka() { # name image port
	docker run -d --name "$1" -p 127.0.0.1:"$3":9094 -v /tmp/live/jaas.conf:/jaas.conf:ro \
		-e KAFKA_NODE_ID=1 -e KAFKA_PROCESS_ROLES=broker,controller -e KAFKA_CONTROLLER_QUORUM_VOTERS=1@localhost:9093 -e KAFKA_CONTROLLER_LISTENER_NAMES=CONTROLLER \
		-e KAFKA_LISTENERS=PLAINTEXT://:9092,CONTROLLER://:9093,SASL://:9094 -e KAFKA_ADVERTISED_LISTENERS=PLAINTEXT://localhost:9092,SASL://127.0.0.1:"$3" \
		-e KAFKA_LISTENER_SECURITY_PROTOCOL_MAP=PLAINTEXT:PLAINTEXT,CONTROLLER:PLAINTEXT,SASL:SASL_PLAINTEXT -e KAFKA_INTER_BROKER_LISTENER_NAME=PLAINTEXT \
		-e KAFKA_SASL_ENABLED_MECHANISMS=PLAIN,SCRAM-SHA-256,SCRAM-SHA-512 -e KAFKA_OPTS=-Djava.security.auth.login.config=/jaas.conf \
		-e KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR=1 -e KAFKA_AUTO_CREATE_TOPICS_ENABLE=true "$2" >/dev/null
}
docker run -d --name live-rmq -p 127.0.0.1:5673:5672 -e RABBITMQ_DEFAULT_USER=root -e RABBITMQ_DEFAULT_PASS=$PW rabbitmq:4-management >/dev/null
kafka live-kf3 apache/kafka:3.9.1 9391
kafka live-kf4 apache/kafka:4.1.1 9411
docker run -d --name live-mg8 -p 127.0.0.1:27018:27017 -e MONGO_INITDB_ROOT_USERNAME=root -e MONGO_INITDB_ROOT_PASSWORD=$PW mongo:8 >/dev/null
docker run -d --name live-mg4 -p 127.0.0.1:27014:27017 -e MONGO_INITDB_ROOT_USERNAME=root -e MONGO_INITDB_ROOT_PASSWORD=$PW mongo:4.4 >/dev/null
docker run -d --name live-ms -p 127.0.0.1:1434:1433 -e ACCEPT_EULA=Y -e MSSQL_SA_PASSWORD=$PW mcr.microsoft.com/mssql/server:2022-latest >/dev/null
oracle() { # name image port
	docker run -d --name "$1" -p 127.0.0.1:"$3":1521 --shm-size 1g -e ORACLE_PASSWORD=$PW -e APP_USER=mon -e APP_USER_PASSWORD=$PW gvenzl/oracle-"$2"-slim-faststart >/dev/null
}
oracle live-or23 free:23 1522
oracle live-or21 xe:21 1523
oracle live-or11 xe:11 1524
until_ok() { i=0; until "$@" >/dev/null 2>&1; do i=$((i + 1)); [ $i -gt 60 ] && { echo "not ready: $*" >&2; exit 1; }; sleep 2; done; }
# As its own user: a cookie made by root would keep the server from starting.
until_ok docker exec -u rabbitmq live-rmq rabbitmqctl await_startup
docker exec live-rmq sh -c "rabbitmqctl add_vhost shop && rabbitmqctl set_permissions -p shop root '.*' '.*' '.*' && rabbitmqctl add_user ro $PW && rabbitmqctl set_permissions -p / ro '' '' '.*' && rabbitmqadmin -u root -p $PW queues declare --name orders --type classic && for i in 1 2 3; do rabbitmqadmin -u root -p $PW publish message --routing-key orders --payload x; done" >/dev/null
for k in live-kf3 live-kf4; do
	until_ok docker exec $k /opt/kafka/bin/kafka-topics.sh --bootstrap-server localhost:9092 --list
	docker exec $k sh -c "/opt/kafka/bin/kafka-topics.sh --bootstrap-server localhost:9092 --create --topic orders --partitions 6 --replication-factor 1; for m in SCRAM-SHA-256 SCRAM-SHA-512; do /opt/kafka/bin/kafka-configs.sh --bootstrap-server localhost:9092 --alter --add-config \"\$m=[password=$PW]\" --entity-type users --entity-name scr; done" >/dev/null
done
until_ok docker exec live-mg8 mongosh -u root -p $PW --quiet --eval 'db.adminCommand({ping:1})'
docker exec live-mg8 mongosh -u root -p $PW --quiet --eval "db=db.getSiblingDB('shop'); db.orders.insertMany([{status:'failed',n:1},{status:'ok',n:2},{status:'failed',n:3}]); db.getSiblingDB('admin').createUser({user:'mon',pwd:'$PW',roles:['clusterMonitor',{role:'read',db:'shop'}]}); db.createUser({user:'app',pwd:'$PW',roles:['read']})" >/dev/null
until_ok docker exec live-mg4 mongo -u root -p $PW --quiet --eval 'db.adminCommand({ping:1})'
docker exec live-mg4 mongo -u root -p $PW --quiet --eval "db.getSiblingDB('admin').createUser({user:'old',pwd:'$PW',roles:['clusterMonitor'],mechanisms:['SCRAM-SHA-1']})" >/dev/null
until_ok docker exec live-ms /opt/mssql-tools18/bin/sqlcmd -C -U sa -P $PW -Q 'SELECT 1'
for x in live-or23/FREEPDB1 live-or21/XEPDB1 live-or11/XE; do
	db=${x%/*} service=${x#*/}
	until_ok docker exec $db sh -c "echo exit | sqlplus -s -L mon/$PW@//localhost/$service"
	at=system/$PW@//localhost/$service
	docker exec -i $db sqlplus -s "$at" >/dev/null <<EOF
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
done
sleep 90 # the password of "soon" lasts one minute, and then 30 days of grace
echo started
