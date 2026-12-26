package notify

import "errors"

// CauseRetired: the service has been shut down, or will be on a published
// date, and is no longer supported.
const CauseRetired = "retired"

// retired are the presets that were removed because their service ends,
// with what to do instead. They are not offered and send nothing. A file
// that still names one loads with a warning, so that an upgrade never
// stops the monitoring of everything else.
var retired = map[string]RetiredError{
	// www.atlassian.com/software/opsgenie/migration
	"opsgenie":    {"Opsgenie", "Atlassian shuts it down on 5 April 2027; use a Jira Service Management channel (preset=jsm) instead"},
	"messagebird": {"MessageBird", "its API is being replaced by Bird; use another SMS channel instead"},
	"pushbullet":  {"Pushbullet", "its iPhone and Mac apps have ended; use another push channel such as ntfy, Bark or Pushover instead"},
	"keep":        {"Keep", "its hosted service no longer answers; use another incident channel instead"},
	// github.com/easychen/pushdeer, at the top of the README
	"pushdeer": {"PushDeer", "its author no longer maintains it, and the Android app has stopped working; use the successor ServerChan (preset=serverchan) instead"},
	// www.lunasea.app
	"lunasea": {"LunaSea", "its notification service was shut down on 30 April 2025; use another push channel such as ntfy, Bark or Pushover instead"},
}

// RetiredError is what a channel of a retired service is answered with.
type RetiredError struct{ Label, Why string }

func (e RetiredError) Error() string { return e.Label + " is no longer supported: " + e.Why }

// WarningCode tells the configuration loader to warn and go on: files that
// loaded before must not keep an installation from starting.
func (e RetiredError) WarningCode() string { return "retired_channel" }

// oneRecipientError refuses a list where the service's key belongs to one
// recipient. Earlier versions loaded such a file, and never delivered.
type oneRecipientError struct{ field string }

func (e oneRecipientError) Error() string {
	return e.field + " takes one recipient: the key of this service belongs to one number; add a channel for each"
}

func (e oneRecipientError) WarningCode() string { return "one_recipient" }

// OnlyWarns reports whether err is one a file is loaded with; a form does
// not save such a channel.
func OnlyWarns(err error) bool {
	var w interface{ WarningCode() string }
	return errors.As(err, &w)
}

// IsRetired reports whether err refuses a channel only because its
// service has ended.
func IsRetired(err error) bool {
	var r RetiredError
	return errors.As(err, &r)
}
