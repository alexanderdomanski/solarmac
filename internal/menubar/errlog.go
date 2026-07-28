package menubar

import "fmt"

// errorLog collapses repeated identical poll failures. The poller runs every few seconds,
// so an outage that lasts a day would otherwise produce thousands of identical lines and
// bury everything else. Reporting is returned as a string rather than logged directly,
// which keeps the decision testable.
type errorLog struct {
	last    error
	message string
	count   int
}

// Report records the outcome of a poll and returns the line worth logging, if any.
// A nil error marks a successful poll and ends any ongoing failure streak.
func (l *errorLog) Report(err error) string {
	if err == nil {
		return l.recover()
	}

	message := err.Error()
	l.last = err

	if message == l.message {
		l.count++
		return ""
	}

	suppressed := l.count - 1
	l.message = message
	l.count = 1

	if suppressed > 0 {
		return fmt.Sprintf("%s (previous error repeated %d more %s)",
			message, suppressed, times(suppressed))
	}

	return message
}

// Last returns the most recent error, or nil after a successful poll.
// The dropdown uses it to show what went wrong.
func (l *errorLog) Last() error {
	return l.last
}

// recover ends a failure streak, reporting how many polls failed.
func (l *errorLog) recover() string {
	if l.message == "" {
		return ""
	}

	failed := l.count
	l.last = nil
	l.message = ""
	l.count = 0

	return fmt.Sprintf("recovered after %d failed %s", failed, polls(failed))
}

// times renders the singular or plural of "time".
func times(n int) string {
	if n == 1 {
		return "time"
	}
	return "times"
}

// polls renders the singular or plural of "poll".
func polls(n int) string {
	if n == 1 {
		return "poll"
	}
	return "polls"
}
