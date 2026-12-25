#!/bin/sh
# Starts a real Kafka cluster of three brokers in containers, on
# 127.0.0.1:19421 to 19423 (SASL), with the topics TestLiveKafkaCluster
# expects (go test -tags live -run TestLiveKafkaCluster ./internal/probe).
# The test stops and starts single brokers itself. "kafka-cluster.sh stop"
# removes them.
set -e
PW=Unagi-Test-1 # of throwaway containers that listen on this machine only
IMAGE=${KAFKA_IMAGE:-apache/kafka:4.1.1}
docker rm -f live-kc1 live-kc2 live-kc3 >/dev/null 2>&1 || true
docker network rm live-kc >/dev/null 2>&1 || true
[ "$1" = stop ] && exit 0
mkdir -p /tmp/live
cat >/tmp/live/jaas-cluster.conf <<EOF
KafkaServer {
  org.apache.kafka.common.security.plain.PlainLoginModule required username="admin" password="$PW" user_admin="$PW" user_mon="$PW";
};
EOF
docker network create live-kc >/dev/null
for i in 1 2 3; do
	docker run -d --name live-kc$i --network live-kc -p 127.0.0.1:1942$i:9094 -v /tmp/live/jaas-cluster.conf:/jaas.conf:ro -e KAFKA_HEAP_OPTS="-Xms256m -Xmx512m" \
		-e KAFKA_NODE_ID=$i -e KAFKA_PROCESS_ROLES=broker,controller -e KAFKA_CONTROLLER_LISTENER_NAMES=CONTROLLER \
		-e KAFKA_CONTROLLER_QUORUM_VOTERS=1@live-kc1:9093,2@live-kc2:9093,3@live-kc3:9093 \
		-e KAFKA_LISTENERS=PLAINTEXT://:9092,CONTROLLER://:9093,SASL://:9094 -e KAFKA_ADVERTISED_LISTENERS=PLAINTEXT://live-kc$i:9092,SASL://127.0.0.1:1942$i \
		-e KAFKA_LISTENER_SECURITY_PROTOCOL_MAP=PLAINTEXT:PLAINTEXT,CONTROLLER:PLAINTEXT,SASL:SASL_PLAINTEXT -e KAFKA_INTER_BROKER_LISTENER_NAME=PLAINTEXT \
		-e KAFKA_SASL_ENABLED_MECHANISMS=PLAIN -e KAFKA_OPTS=-Djava.security.auth.login.config=/jaas.conf \
		-e KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR=3 -e KAFKA_BROKER_SESSION_TIMEOUT_MS=6000 -e KAFKA_BROKER_HEARTBEAT_INTERVAL_MS=1000 "$IMAGE" >/dev/null
done
i=0
until docker exec live-kc1 /opt/kafka/bin/kafka-topics.sh --bootstrap-server live-kc1:9092,live-kc2:9092,live-kc3:9092 --list >/dev/null 2>&1; do
	i=$((i + 1))
	[ $i -gt 40 ] && echo "not ready" >&2 && exit 1
	sleep 2
done
# orders: on all brokers. strict: takes a message only while all three have
# it. one: a single copy, on broker 1. two: a single copy, on broker 2.
docker exec live-kc1 sh -c "t='/opt/kafka/bin/kafka-topics.sh --bootstrap-server live-kc1:9092 --create --topic'
\$t orders --partitions 6 --replication-factor 3 && \$t strict --partitions 3 --replication-factor 3 --config min.insync.replicas=3 && \$t one --replica-assignment 1 && \$t two --replica-assignment 2" >/dev/null
echo started
