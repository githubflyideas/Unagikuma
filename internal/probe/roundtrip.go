package probe

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// roundtrip=yes sends a message through a broker and waits for it, as a
// producer and a consumer would. It is the one kind of check that writes
// into the service, so only an administrator may set it (see access.go).

const (
	roundtripField      = "roundtrip" // the time it took, in milliseconds
	maxRoundtripMessage = 1024
)

var roundtripProtos = []string{"amqp", "kafka", "mqtt"}

// roundtripText is the message: the monitor's own, or one that no other
// check sends.
func roundtripText(o opts) string {
	return o.str("message", "unagikuma check "+fmt.Sprintf("%x", randBytes(8)))
}

func validateRoundtrip(o opts, proto string) error {
	on, err := o.boolOpt("roundtrip", false)
	if err != nil {
		return err
	}
	if o.has("message") {
		m := o.str("message", "")
		switch {
		case !on:
			return errors.New("message needs roundtrip=yes")
		case m == "" || len(m) > maxRoundtripMessage || !utf8.ValidString(m):
			return fmt.Errorf("message must be a text of 1 to %d bytes", maxRoundtripMessage)
		}
	}
	if !on {
		return nil
	}
	switch proto {
	case "amqp":
		if !o.has("user") {
			return errors.New("roundtrip needs user= (the check signs in to send a message)")
		}
	case "kafka", "mqtt":
		if !o.has("topic") {
			return errors.New("roundtrip needs topic=, the topic the message is sent to")
		}
	}
	return nil
}

// judgedField is the named number a check over a broker judges, "" for a
// protocol whose number has no name.
func judgedField(o opts, proto string) string {
	if f := o.str("field", ""); f != "" {
		return f
	}
	switch {
	case proto == "amqp" && o.has("queue"):
		return "messages"
	case o.on("roundtrip"):
		return roundtripField
	case proto == "kafka" && o.has("topic"):
		return "under_replicated"
	case proto == "kafka":
		return "brokers"
	}
	return ""
}

// protoUnit is the unit of the number a check over proto judges.
func protoUnit(o opts, proto string) string {
	if slices.Contains(roundtripProtos, proto) && judgedField(o, proto) == roundtripField {
		return "ms"
	}
	return ""
}

// validateRoundtripRules refuses a rule about a number the check does not
// read: a field that needs roundtrip=yes or a queue.
func validateRoundtripRules(o opts, proto string) error {
	used := " " + o.str("field", "") + " " + o.str("warn", "") + " " + o.str("crit", "") + " "
	if strings.Contains(used, roundtripField) && !o.on("roundtrip") {
		return errors.New("roundtrip is measured with roundtrip=yes")
	}
	if proto == "amqp" && !o.has("queue") {
		for _, f := range []string{"messages", "consumers"} {
			if strings.Contains(used, f) {
				return fmt.Errorf("%s is a number of a queue: set queue=", f)
			}
		}
	}
	return nil
}
