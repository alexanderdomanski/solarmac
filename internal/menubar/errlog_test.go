package menubar

import (
	"errors"
	"strings"
	"testing"
)

func TestErrorLogReportsTheFirstFailure(t *testing.T) {
	var log errorLog

	got := log.Report(errors.New("connection refused"))
	if got != "connection refused" {
		t.Errorf("Report() = %q, want the message itself", got)
	}
}

func TestErrorLogSuppressesRepeats(t *testing.T) {
	var log errorLog
	err := errors.New("connection refused")

	if got := log.Report(err); got == "" {
		t.Fatal("the first occurrence must be reported")
	}

	// At a ten second interval an outage would otherwise write 8640 identical lines a day.
	for i := 0; i < 5; i++ {
		if got := log.Report(err); got != "" {
			t.Errorf("repeat %d returned %q, want it suppressed", i, got)
		}
	}
}

func TestErrorLogCountsSuppressedRepeatsWhenTheErrorChanges(t *testing.T) {
	var log errorLog

	log.Report(errors.New("connection refused"))
	for i := 0; i < 3; i++ {
		log.Report(errors.New("connection refused"))
	}

	got := log.Report(errors.New("token rejected"))

	if !strings.Contains(got, "token rejected") {
		t.Errorf("Report() = %q, want the new message", got)
	}
	if !strings.Contains(got, "3") {
		t.Errorf("Report() = %q, want the three suppressed repeats mentioned", got)
	}
}

func TestErrorLogDoesNotMentionSuppressionWhenThereWasNone(t *testing.T) {
	var log errorLog

	log.Report(errors.New("connection refused"))
	got := log.Report(errors.New("token rejected"))

	if got != "token rejected" {
		t.Errorf("Report() = %q, want the bare message", got)
	}
}

func TestErrorLogReportsRecovery(t *testing.T) {
	var log errorLog
	err := errors.New("connection refused")

	log.Report(err)
	log.Report(err)
	log.Report(err)

	got := log.Report(nil)
	if !strings.Contains(got, "recovered") {
		t.Errorf("Report(nil) = %q, want a recovery notice", got)
	}
	if !strings.Contains(got, "3") {
		t.Errorf("Report(nil) = %q, want the number of failed polls", got)
	}
}

func TestErrorLogStaysQuietWhileHealthy(t *testing.T) {
	var log errorLog

	for i := 0; i < 3; i++ {
		if got := log.Report(nil); got != "" {
			t.Errorf("Report(nil) = %q, want silence when nothing failed", got)
		}
	}
}

func TestErrorLogStartsOverAfterRecovery(t *testing.T) {
	var log errorLog
	err := errors.New("connection refused")

	log.Report(err)
	log.Report(err)
	log.Report(nil)

	got := log.Report(err)
	if got != "connection refused" {
		t.Errorf("Report() = %q, want the bare message after a recovery", got)
	}
}

func TestErrorLogTracksTheLastError(t *testing.T) {
	var log errorLog

	if log.Last() != nil {
		t.Error("Last() should be nil before anything failed")
	}

	err := errors.New("connection refused")
	log.Report(err)

	if log.Last() == nil || log.Last().Error() != "connection refused" {
		t.Errorf("Last() = %v, want the reported error", log.Last())
	}

	log.Report(nil)
	if log.Last() != nil {
		t.Error("Last() should be nil again after a successful poll")
	}
}
