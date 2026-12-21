package probe

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// RabbitMQ per-queue numbers: vhost and queue together pick one queue; a
// queue name two vhosts have, a field missing from the page, or a queue
// that is not there is UNKNOWN, never a sum or a zero.
func TestAppRabbitMQQueue(t *testing.T) {
	page := `# TYPE rabbitmq_queue_messages_ready gauge
rabbitmq_queue_messages_ready{vhost="/",queue="orders"} 101
rabbitmq_queue_messages_ready{vhost="shop",queue="orders"} 7
rabbitmq_queue_messages_unacked{vhost="/",queue="orders"} 51
rabbitmq_queue_consumers{vhost="/",queue="orders"} 1
rabbitmq_queue_messages_ready{vhost="/",queue="bare"} 5
`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, page) }))
	t.Cleanup(srv.Close)
	check := func(o map[string]string) Result {
		return run(t, Spec{Type: "HTTP", Target: srv.URL + "/metrics/detailed", Opts: o})
	}
	r := check(map[string]string{"app": "rabbitmq", "select": "vhost=/,queue=orders", "warn": "100", "crit": "500"})
	if r.Vote != VoteOK || r.Metrics["value"] != 101 {
		t.Fatalf("vhost=/,queue=orders: %+v", r)
	}
	want(t, check(map[string]string{"app": "rabbitmq", "select": "queue=orders"}), VoteAbstain, ReasonNoData)
	want(t, check(map[string]string{"app": "rabbitmq", "select": "vhost=/,queue=gone"}), VoteAbstain, ReasonNoData)
	// The queue is there, the field is not.
	want(t, check(map[string]string{"app": "rabbitmq", "select": "vhost=/,queue=bare", "field": "messages_unacked"}), VoteAbstain, ReasonNoData)
	// Any metric, through app=metrics: the same rules.
	r = check(map[string]string{"app": "metrics", "field": "rabbitmq_queue_consumers", "select": "vhost=/,queue=orders"})
	if r.Vote != VoteOK || r.Metrics["value"] != 1 {
		t.Fatalf("consumers: %+v", r)
	}
	want(t, check(map[string]string{"app": "metrics", "field": "rabbitmq_queue_messages_ready", "select": "queue=orders"}), VoteAbstain, ReasonNoData)
	want(t, check(map[string]string{"app": "metrics", "field": "rabbitmq_queue_consumers", "select": "vhost=/,queue=bare"}), VoteAbstain, ReasonNoData)
	want(t, check(map[string]string{"app": "metrics", "field": "rabbitmq_queue_consumers", "select": "vhost=/,queue=gone"}), VoteAbstain, ReasonNoData)
}
