package garmin_test

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/zewelor/garmin-daily/garmin"
)

func dailySleepResponse(t *testing.T, day, body string) (*garmin.Sleep, error) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, body)
	}))
	defer server.Close()
	return garmin.NewClient(server.URL, server.Client()).DailySleep(t.Context(), day)
}

func TestDailySleepRepeatedNap(t *testing.T) {
	const day = "2026-12-24"
	const body = `{"calendarDate":"2026-12-24","napTimeSeconds":%s,"napTimeSeconds":0}`
	for _, first := range []string{`"bad"`, "2147483648"} {
		sleep, err := dailySleepResponse(t, day, fmt.Sprintf(body, first))
		if sleep != nil || err == nil || err.Error() != "invalid Garmin JSON response" {
			t.Errorf("first nap %s: got (%v, %v), want JSON error", first, sleep, err)
		}
	}

	sleep, err := dailySleepResponse(t, day, fmt.Sprintf(body, "123"))
	if err != nil || sleep == nil || sleep.Nap == nil || *sleep.Nap != 0 {
		t.Fatalf("valid repeated nap: got (%v, %v), want final zero", sleep, err)
	}
}

func TestDailySleepInvalidRequestedDate(t *testing.T) {
	for _, tc := range []struct{ day, body string }{
		{"", `{"calendarDate":null,"napTimeSeconds":0}`},
		{"2026-02-29", `{"calendarDate":null,"napTimeSeconds":0,"sleepNeed":{"calendarDate":"2026-02-29"}}`},
		{"0000-01-01", `{"calendarDate":null,"napTimeSeconds":null,"sleepNeed":{"calendarDate":"0000-01-01"},
			"sleepAlignment":{"calendarDate":"0000-01-01"},"nextSleepNeed":{"calendarDate":"0000-01-02"}}`},
	} {
		sleep, err := dailySleepResponse(t, tc.day, tc.body)
		if sleep != nil || !errors.Is(err, garmin.ErrSleepDate) {
			t.Errorf("day %q: got (%v, %v), want ErrSleepDate", tc.day, sleep, err)
		}
	}
}
