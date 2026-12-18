package appprofile

import (
	"errors"
	"strings"
	"testing"
)

const rabbitPage = `rabbitmq_queue_messages_ready{vhost="/",queue="orders"} 100
rabbitmq_queue_messages_ready{vhost="shop",queue="orders"} 7
rabbitmq_queue_messages_ready{vhost="/",queue="mail"} 3
rabbitmq_queue_messages_unacked{vhost="/",queue="orders"} 20
rabbitmq_queue_consumers{vhost="/",queue="orders"} 2
rabbitmq_queue_messages_ready{vhost="/",queue="bare"} 5
`

// select= may name several labels: vhost and queue together pick one
// queue; a queue name alone that two vhosts have is ambiguous, never a
// sum of the two.
func TestSelectSeveralLabels(t *testing.T) {
	p, _ := Get("rabbitmq")
	sel, err := ParseSelect("vhost=/,queue=orders")
	if err != nil {
		t.Fatal(err)
	}
	v, err := p.Read([]byte(rabbitPage), sel)
	if err != nil || v["messages_ready"] != 100 || v["messages_unacked"] != 20 {
		t.Fatalf("vhost=/,queue=orders: %v %v", v, err)
	}
	sel, _ = ParseSelect("queue=orders")
	_, err = p.Read([]byte(rabbitPage), sel)
	var amb *AmbiguousError
	if !errors.As(err, &amb) || !strings.Contains(err.Error(), "vhost") {
		t.Fatalf("queue=orders in two vhosts: %v", err)
	}
	// One vhost has it: not ambiguous.
	sel, _ = ParseSelect("queue=mail")
	if v, err := p.Read([]byte(rabbitPage), sel); err != nil || v["messages_ready"] != 3 {
		t.Fatalf("queue=mail: %v %v", v, err)
	}
	// A queue that is not on the page is no data, not a wrong page.
	sel, _ = ParseSelect("vhost=/,queue=gone")
	if _, err := p.Read([]byte(rabbitPage), sel); !errors.Is(err, ErrNoSeries) {
		t.Fatalf("gone: %v", err)
	}
	for _, bad := range []string{"", "queue", "queue=", "=x", "a=1,b", "a=1,a=2", "a=1,b=2,c=3,d=4,e=5"} {
		if _, err := ParseSelect(bad); err == nil {
			t.Errorf("select %q accepted", bad)
		}
	}
	if s, _ := ParseSelect(" vhost = / , queue = orders "); s.String() != "vhost=/,queue=orders" {
		t.Errorf("String: %q", s.String())
	}
}
