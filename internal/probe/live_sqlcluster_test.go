//go:build live

package probe

import (
	"testing"
	"time"
)

// The database clusters and the pooler of scripts/live/sql-cluster.sh. The
// test takes the majority away and leaves them so: start the script again
// before the next run.
func TestLiveSQLCluster(t *testing.T) {
	my := func(user, port string, kv ...string) Spec {
		return liveAt("mysql", port, append([]string{"user", user}, kv...)...)
	}
	pg := func(port string, kv ...string) Spec {
		return liveAt("postgres", port, append([]string{"user", "mon", "database", "mon"}, kv...)...)
	}
	for _, port := range []string{"15601", "16432"} { // direct, and through PgBouncer
		liveWant(t, "pg "+port, pg(port), VoteOK, false, "SELECT 1 ok")
		liveWant(t, "pg "+port+" query", pg(port, "query", "SELECT 7"), VoteOK, false, "= 7")
		liveWant(t, "pg "+port+" role", pg(port, "role", "primary"), VoteOK, false, "(primary)")
		liveWant(t, "pg "+port+" no such table", pg(port, "query", "SELECT x FROM nowhere"), VoteAbstain, false, "does not exist")
		liveWant(t, "pg "+port+" a query that writes", pg(port, "query", "SELECT lo_create(0)"), VoteFail, false, "read-only transaction")
		liveWant(t, "pg "+port+" a slow query", pg(port, "query", "SELECT pg_sleep(30)"), VoteFail, false, "")
	}
	time.Sleep(time.Second)
	liveSh(t, `[ "$(docker exec live-pg psql -U mon -tAc "SELECT count(*) FROM pg_stat_activity WHERE query LIKE '%pg_sleep(30)%' AND state='active' AND pid<>pg_backend_pid()")" = 0 ]`)

	liveWant(t, "galera", my("mon", "14501"), VoteOK, false, "MariaDB")
	liveWant(t, "galera, primary", my("mon", "14502", "role", "primary"), VoteOK, false, "(primary)")
	liveWant(t, "group, primary", my("mon", "14601", "role", "primary"), VoteOK, false, "(primary)")
	liveWant(t, "group, secondary", my("mon", "14602", "role", "replica"), VoteOK, false, "(replica of m1:3306, in its group)")
	liveWant(t, "group, secondary is no primary", my("mon", "14602", "role", "primary"), VoteFail, false, "read-only")
	liveWant(t, "group, few rights", my("bare", "14602"), VoteOK, false, "MySQL 8.4")
	liveWant(t, "group, few rights, replica", my("bare", "14602", "role", "replica"), VoteFail, false, "which the account may not read")

	liveSh(t, "docker kill live-g3 live-m3")
	time.Sleep(12 * time.Second)
	liveWant(t, "galera, one gone", my("mon", "14501"), VoteOK, false, "MariaDB")
	liveWant(t, "group, one gone", my("mon", "14601", "role", "primary"), VoteOK, false, "(primary)")

	liveSh(t, "docker pause live-g2 && docker kill live-m1")
	time.Sleep(12 * time.Second)
	liveWant(t, "galera without majority", my("mon", "14501"), VoteFail, false, "the Galera node serves nothing: the cluster is non-Primary")
	liveWant(t, "galera without majority, query", my("mon", "14501", "query", "SELECT 7"), VoteFail, false, "serves nothing")
	liveWant(t, "group, secondary alone", my("mon", "14602", "role", "replica"), VoteOK, true, "the MySQL group has lost its majority (1 of 3 members reachable)")
}
