package garmin

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func dailySleepFrom(t *testing.T, day string, fields map[string]any) (*Sleep, error) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if err := json.NewEncoder(w).Encode(fields); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	return NewClient(server.URL, server.Client()).DailySleep(t.Context(), day)
}

func checkSleepValue[T comparable](t *testing.T, name string, got *T, want T) {
	t.Helper()
	if got == nil {
		t.Errorf("%s is nil, want %v", name, want)
	} else if *got != want {
		t.Errorf("%s = %v, want %v", name, *got, want)
	}
}

func sleepMetadata(day string) map[string]string {
	return map[string]string{"calendarDate": day}
}

func sleepScores(value any) map[string]any {
	return map[string]any{"overall": map[string]any{"value": value}}
}

func TestDailySleepMeasurements(t *testing.T) {
	const day = "2026-10-25"
	s, err := dailySleepFrom(t, day, map[string]any{
		"calendarDate": day, "sleepStartTimestampGMT": int64(1792879200000), "sleepEndTimestampGMT": int64(1792908000000),
		"sleepTimeSeconds": 28000, "napTimeSeconds": 900, "deepSleepSeconds": 4600, "lightSleepSeconds": 17100,
		"remSleepSeconds": 6200, "awakeSleepSeconds": 800, "unmeasurableSleepSeconds": 100,
		"avgHeartRate": 51.25, "avgSleepStress": 18.5, "averageRespirationValue": 13.2, "averageSpO2Value": 97.4,
		"sleepScores": sleepScores(82),
	})
	if err != nil || s == nil || s.Day != day {
		t.Fatalf("DailySleep = %+v, %v, want measurements for %s", s, err, day)
	}
	checkSleepValue(t, "Start", s.Start, EpochMillis{time.UnixMilli(1792879200000).UTC()})
	checkSleepValue(t, "End", s.End, EpochMillis{time.UnixMilli(1792908000000).UTC()})
	checkSleepValue(t, "Duration", s.Duration, 28000)
	checkSleepValue(t, "Nap", s.Nap, 900)
	checkSleepValue(t, "Deep", s.Deep, 4600)
	checkSleepValue(t, "Light", s.Light, 17100)
	checkSleepValue(t, "REM", s.REM, 6200)
	checkSleepValue(t, "Awake", s.Awake, 800)
	checkSleepValue(t, "Unmeasurable", s.Unmeasurable, 100)
	checkSleepValue(t, "HeartRate", s.HeartRate, "51.25")
	checkSleepValue(t, "Stress", s.Stress, "18.5")
	checkSleepValue(t, "Respiration", s.Respiration, "13.2")
	checkSleepValue(t, "SpO2", s.SpO2, "97.4")
	checkSleepValue(t, "Overall score", s.Scores.Overall.Value, 82)
}

func TestDailySleepNapOnly(t *testing.T) {
	const day = "2026-08-08"
	for _, nap := range []int32{0, 123} {
		for _, tc := range []struct {
			name   string
			fields map[string]any
		}{
			{"sleepNeed only", map[string]any{
				"calendarDate": nil, "sleepNeed": sleepMetadata(day),
				"sleepStartTimestampGMT": nil, "sleepEndTimestampGMT": nil, "sleepTimeSeconds": nil,
				"deepSleepSeconds": nil, "lightSleepSeconds": nil, "remSleepSeconds": nil,
				"awakeSleepSeconds": nil, "unmeasurableSleepSeconds": nil, "avgHeartRate": nil,
				"avgSleepStress": nil, "averageRespirationValue": nil, "averageSpO2Value": nil,
				"sleepScores": sleepScores(nil),
			}},
			{"full metadata", emptySleepFields(day, "2026-08-09")},
		} {
			t.Run(fmt.Sprintf("%s/nap=%d", tc.name, nap), func(t *testing.T) {
				tc.fields["napTimeSeconds"] = nap
				s, err := dailySleepFrom(t, day, tc.fields)
				if err != nil || s == nil || *s != (Sleep{Day: day, Nap: s.Nap}) {
					t.Fatalf("DailySleep = %+v, %v, want only day and nap", s, err)
				}
				checkSleepValue(t, "Nap", s.Nap, nap)
			})
		}
	}
}

func emptySleepFields(day, nextDay string) map[string]any {
	return map[string]any{
		"calendarDate": nil, "napTimeSeconds": nil,
		"sleepStartTimestampGMT": nil, "sleepEndTimestampGMT": nil, "sleepTimeSeconds": nil,
		"sleepNeed":      sleepMetadata(day),
		"sleepAlignment": sleepMetadata(day),
		"nextSleepNeed":  sleepMetadata(nextDay),
	}
}

func TestDailySleepDatedEmptyResponse(t *testing.T) {
	for _, tc := range []struct{ day, nextDay string }{
		{"2026-12-24", "2026-12-25"},
		{"2026-04-30", "2026-05-01"},
		{"2026-12-31", "2027-01-01"},
		{"2024-02-28", "2024-02-29"},
		{"2024-02-29", "2024-03-01"},
		{"2025-02-28", "2025-03-01"},
	} {
		t.Run(tc.day, func(t *testing.T) {
			s, err := dailySleepFrom(t, tc.day, emptySleepFields(tc.day, tc.nextDay))
			if err != nil || s == nil || *s != (Sleep{Day: tc.day}) {
				t.Fatalf("DailySleep = %+v, %v, want only day %s", s, err, tc.day)
			}
		})
	}
}

func requireSleepDateError(t *testing.T, day string, fields map[string]any) {
	t.Helper()
	if s, err := dailySleepFrom(t, day, fields); s != nil || !errors.Is(err, ErrSleepDate) {
		t.Fatalf("DailySleep = %+v, %v, want nil and ErrSleepDate", s, err)
	}
}

func TestDailySleepRejectsIncompleteOrConflictingDates(t *testing.T) {
	const day, next = "2026-12-24", "2026-12-25"
	for _, key := range []string{"calendarDate", "napTimeSeconds", "sleepNeed", "sleepAlignment", "nextSleepNeed"} {
		t.Run("missing "+key, func(t *testing.T) {
			fields := emptySleepFields(day, next)
			delete(fields, key)
			requireSleepDateError(t, day, fields)
		})
	}
	for _, tc := range []struct {
		key   string
		value any
	}{
		{"calendarDate", next},
		{"sleepNeed", sleepMetadata(next)},
		{"sleepAlignment", sleepMetadata(next)},
		{"nextSleepNeed", sleepMetadata(day)},
		{"nextSleepNeed", sleepMetadata("2026-12-26")},
	} {
		t.Run(fmt.Sprintf("wrong %s %v", tc.key, tc.value), func(t *testing.T) {
			fields := emptySleepFields(day, next)
			fields[tc.key] = tc.value
			requireSleepDateError(t, day, fields)
		})
	}
}

func TestDailySleepRejectsInvalidNapOnlyResponse(t *testing.T) {
	const day = "2026-08-08"
	for _, tc := range []struct {
		name, key string
		value     any
	}{
		{"wrong root date", "calendarDate", "2026-08-07"},
		{"missing metadata date", "sleepNeed", map[string]string{}},
		{"wrong metadata date", "sleepNeed", sleepMetadata("2026-08-07")},
		{"null nap without alignment or next need", "napTimeSeconds", nil},
		{"nightly duration", "sleepTimeSeconds", 1},
		{"nightly score", "sleepScores", sleepScores(75)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fields := map[string]any{"calendarDate": nil, "napTimeSeconds": 0, "sleepNeed": sleepMetadata(day)}
			fields[tc.key] = tc.value
			requireSleepDateError(t, day, fields)
		})
	}
	t.Run("missing root date", func(t *testing.T) {
		requireSleepDateError(t, day, map[string]any{"napTimeSeconds": 0, "sleepNeed": sleepMetadata(day)})
	})
}

func TestDailySleepNullDateRejectsEachNightlyMeasurement(t *testing.T) {
	const day = "2026-12-24"
	// Keep Garmin's keys independent of the model tags so a typo cannot hide a measurement.
	for _, key := range []string{
		"sleepStartTimestampGMT", "sleepEndTimestampGMT", "sleepTimeSeconds",
		"deepSleepSeconds", "lightSleepSeconds", "remSleepSeconds", "awakeSleepSeconds",
		"unmeasurableSleepSeconds", "avgHeartRate", "avgSleepStress",
		"averageRespirationValue", "averageSpO2Value", "sleepScores",
	} {
		for _, nap := range []any{0, nil} {
			t.Run(fmt.Sprintf("%s/nap=%v", key, nap), func(t *testing.T) {
				fields := emptySleepFields(day, "2026-12-25")
				fields["napTimeSeconds"] = nap
				fields[key] = 0
				if key == "sleepScores" {
					fields[key] = sleepScores(0)
				}
				requireSleepDateError(t, day, fields)
			})
		}
	}
}
