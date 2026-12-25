#!/bin/sh
# Starts real servers that speak TLS with a certificate for localhost, and not
# for 127.0.0.1, from an authority of their own, for TestLiveTLS: Redis
# (16380), PostgreSQL (15433), MariaDB (13307), Mosquitto (18883), RabbitMQ
# (15671), Kafka (19431) and MongoDB (27019). "tls.sh stop" ends them.
# Debian and Ubuntu: apt-get install redis-server postgresql mariadb-server
# mosquitto; the others run in Docker.
#
#   SSL_CERT_FILE=/tmp/live/tls/ca.crt go test -tags live -run TestLiveTLS ./internal/probe
set -e
PW=Unagi-Test-1 # of throwaway servers that listen on this machine only
D=/tmp/live/tls
PGBIN=$(ls -d /usr/lib/postgresql/*/bin | head -1)
docker rm -f tls-rmq tls-kf tls-mg >/dev/null 2>&1 || true
for p in redis maria mosq; do
	pid=$(cat $D/$p.pid 2>/dev/null) || continue
	kill "$pid" 2>/dev/null || true
	while kill -0 "$pid" 2>/dev/null; do sleep 1; done
done
[ -d $D/pg ] && runuser -u postgres -- "$PGBIN/pg_ctl" -D $D/pg -m immediate stop >/dev/null 2>&1 || true
rm -rf $D
[ "$1" = stop ] && exit 0
mkdir -p $D && chmod 777 $D && cd $D
openssl req -x509 -newkey rsa:2048 -nodes -keyout ca.key -out ca.crt -days 3650 -subj /CN=live-tls-ca -addext basicConstraints=critical,CA:TRUE 2>/dev/null
openssl req -new -newkey rsa:2048 -nodes -keyout s.key -subj /CN=localhost -out s.csr 2>/dev/null
printf 'subjectAltName=DNS:localhost\nextendedKeyUsage=serverAuth\n' >ext
openssl x509 -req -in s.csr -CA ca.crt -CAkey ca.key -CAcreateserial -days 3650 -extfile ext -out s.crt 2>/dev/null
cat s.crt s.key >s.pem
cat s.key s.crt ca.crt >chain.pem
openssl pkcs12 -export -inkey s.key -in s.crt -certfile ca.crt -name s -out s.p12 -passout pass:$PW
chmod 644 s.key s.pem chain.pem s.p12

redis-server --port 0 --tls-port 16380 --bind 127.0.0.1 --tls-cert-file $D/s.crt --tls-key-file $D/s.key --tls-ca-cert-file $D/ca.crt --tls-auth-clients no \
	--requirepass $PW --daemonize yes --pidfile $D/redis.pid --save "" --dir $D >/dev/null

mkdir pg mdb && chown postgres:postgres pg && chown mysql:mysql mdb
cp s.key pg.key && chown postgres:postgres pg.key && chmod 600 pg.key
echo $PW >pw && chmod 644 pw
runuser -u postgres -- "$PGBIN/initdb" -D $D/pg -A scram-sha-256 --pwfile=$D/pw -U mon >/dev/null
echo "hostssl all all 127.0.0.1/32 scram-sha-256" >pg/pg_hba.conf # nobody without TLS
runuser -u postgres -- "$PGBIN/pg_ctl" -D $D/pg -o "-p 15433 -c listen_addresses=127.0.0.1 -c unix_socket_directories=$D -c ssl=on -c ssl_cert_file=$D/s.crt -c ssl_key_file=$D/pg.key" -l $D/pg/log -w start >/dev/null

mariadb-install-db --user=mysql --datadir=$D/mdb --auth-root-authentication-method=normal >/dev/null 2>&1
mariadbd --user=mysql --datadir=$D/mdb --port=13307 --bind-address=127.0.0.1 --socket=$D/mdb.sock --pid-file=$D/maria.pid \
	--ssl-cert=$D/s.crt --ssl-key=$D/s.key --ssl-ca=$D/ca.crt --require-secure-transport=ON >mdb.log 2>&1 &

echo "mon:$PW" >mq && mosquitto_passwd -U mq 2>/dev/null && chmod 644 mq
printf 'listener 18883 127.0.0.1\ncertfile %s/s.crt\nkeyfile %s/s.key\npassword_file %s/mq\nallow_anonymous false\n' $D $D $D >mosq.conf
mosquitto -c mosq.conf >mosq.log 2>&1 &
echo $! >mosq.pid

printf 'listeners.tcp = none\nlisteners.ssl.default = 5671\nssl_options.cacertfile = /tls/ca.crt\nssl_options.certfile = /tls/s.crt\nssl_options.keyfile = /tls/s.key\nssl_options.verify = verify_none\nloopback_users = none\n' >rmq.conf
docker run -d --name tls-rmq -p 127.0.0.1:15671:5671 -v $D:/tls:ro -v $D/rmq.conf:/etc/rabbitmq/conf.d/90-tls.conf:ro -e RABBITMQ_DEFAULT_USER=mon -e RABBITMQ_DEFAULT_PASS=$PW rabbitmq:4-management >/dev/null

cat >jaas.conf <<J
KafkaServer {
  org.apache.kafka.common.security.plain.PlainLoginModule required username="admin" password="$PW" user_admin="$PW" user_mon="$PW";
};
J
docker run -d --name tls-kf -p 127.0.0.1:19431:9094 -v $D:/tls:ro \
	-e KAFKA_NODE_ID=1 -e KAFKA_PROCESS_ROLES=broker,controller -e KAFKA_CONTROLLER_QUORUM_VOTERS=1@localhost:9093 -e KAFKA_CONTROLLER_LISTENER_NAMES=CONTROLLER \
	-e KAFKA_LISTENERS=PLAINTEXT://:9092,CONTROLLER://:9093,SECURE://:9094 -e KAFKA_ADVERTISED_LISTENERS=PLAINTEXT://localhost:9092,SECURE://localhost:19431 \
	-e KAFKA_LISTENER_SECURITY_PROTOCOL_MAP=PLAINTEXT:PLAINTEXT,CONTROLLER:PLAINTEXT,SECURE:SASL_SSL -e KAFKA_INTER_BROKER_LISTENER_NAME=PLAINTEXT \
	-e KAFKA_SASL_ENABLED_MECHANISMS=PLAIN -e KAFKA_OPTS=-Djava.security.auth.login.config=/tls/jaas.conf \
	-e KAFKA_SSL_KEYSTORE_LOCATION=/tls/s.p12 -e KAFKA_SSL_KEYSTORE_PASSWORD=$PW -e KAFKA_SSL_KEY_PASSWORD=$PW -e KAFKA_SSL_KEYSTORE_TYPE=PKCS12 \
	-e KAFKA_OFFSETS_TOPIC_REPLICATION_FACTOR=1 apache/kafka:4.1.1 >/dev/null
docker run -d --name tls-mg -p 127.0.0.1:27019:27017 -v $D:/tls:ro -e MONGO_INITDB_ROOT_USERNAME=mon -e MONGO_INITDB_ROOT_PASSWORD=$PW mongo:8 \
	--tlsMode requireTLS --tlsCertificateKeyFile /tls/s.pem --tlsCAFile /tls/ca.crt --tlsAllowConnectionsWithoutCertificates >/dev/null

until_ok() { i=0; until "$@" >/dev/null 2>&1; do i=$((i + 1)); [ $i -gt 45 ] && { echo "not ready: $*" >&2; exit 1; }; sleep 2; done; }
until_ok mariadb -S $D/mdb.sock -e "CREATE USER 'mon'@'127.0.0.1' IDENTIFIED BY '$PW'"
until_ok docker exec -u rabbitmq tls-rmq rabbitmqctl await_startup
until_ok docker exec tls-kf /opt/kafka/bin/kafka-topics.sh --bootstrap-server localhost:9092 --create --if-not-exists --topic orders
until_ok docker exec tls-mg mongosh --tls --tlsAllowInvalidCertificates -u mon -p $PW --quiet --eval 'db.adminCommand({ping:1})'
echo started
