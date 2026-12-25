package garmin

import (
	"encoding/json"
	"errors"
	"maps"
	"reflect"
	"testing"
	"time"

	"pgregory.net/rapid"
)

func drawSleepDate(t *rapid.T) time.Time {
	year := rapid.IntRange(2000, 2099).Draw(t, "year")
	month := time.Month(rapid.IntRange(1, 12).Draw(t, "month"))
	// Bias toward calendar transitions, including leap days and year ends.
	if rapid.Bool().Draw(t, "month end") {
		return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC)
	}
	return time.Date(year, month, rapid.IntRange(1, 28).Draw(t, "day"), 0, 0, 0, 0, time.UTC)
}

func emptySleepFields(date time.Time) map[string]any {
	day := date.Format(time.DateOnly)
	return map[string]any{
		"calendarDate":   nil,
		"napTimeSeconds": nil,
		"sleepNeed":      map[string]string{"calendarDate": day},
		"sleepAlignment": map[string]string{"calendarDate": day},
		"nextSleepNeed":  map[string]string{"calendarDate": date.Add(24 * time.Hour).Format(time.DateOnly)},
	}
}

func parseSleepFields(t *rapid.T, day string, fields map[string]any) (*Sleep, error) {
	body, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	var response sleepResponse
	if err := json.Unmarshal(body, &response); err != nil {
		t.Fatal(err)
	}
	return parseSleep(day, response)
}

func TestEmptySleepRequiresConsistentDates(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		date := drawSleepDate(t)
		day := date.Format(time.DateOnly)
		fields := emptySleepFields(date)
		sleep, err := parseSleepFields(t, day, fields)
		if err != nil || sleep == nil || *sleep != (Sleep{Day: day}) {
			t.Fatalf("valid empty response for %s rejected or changed: %v", day, err)
		}
		offset := rapid.IntRange(1, 366).Draw(t, "distance in days")
		if rapid.Bool().Draw(t, "future") {
			offset++ // Tomorrow is valid for nextSleepNeed.
		} else {
			offset = -offset
		}
		wrong := date.Add(time.Duration(offset) * 24 * time.Hour).Format(time.DateOnly)
		for _, key := range []string{"calendarDate", "napTimeSeconds", "sleepNeed", "sleepAlignment", "nextSleepNeed"} {
			broken := maps.Clone(fields)
			delete(broken, key)
			if sleep, err := parseSleepFields(t, day, broken); sleep != nil || !errors.Is(err, ErrSleepDate) {
				t.Fatalf("missing %s did not trigger a date error", key)
			}
			switch key {
			case "napTimeSeconds":
				continue
			case "calendarDate":
				broken[key] = wrong
			default:
				broken[key] = map[string]string{"calendarDate": wrong}
			}
			if sleep, err := parseSleepFields(t, day, broken); sleep != nil || !errors.Is(err, ErrSleepDate) {
				t.Fatalf("conflicting %s did not trigger a date error", key)
			}
		}
	})
}

func TestNullSleepDateRejectsEveryNightlyMeasurement(t *testing.T) {
	rapid.Check(t, func(t *rapid.T) {
		date := drawSleepDate(t)
		day := date.Format(time.DateOnly)
		fields := emptySleepFields(date)
		if rapid.Bool().Draw(t, "numeric nap") {
			nap := rapid.Int32Range(0, 86400).Draw(t, "nap")
			fields["napTimeSeconds"] = nap
			sleep, err := parseSleepFields(t, day, fields)
			if err != nil || sleep == nil || sleep.Day != day || sleep.Nap == nil || *sleep.Nap != nap {
				t.Fatal("dated nap changed")
			}
		}
		value := rapid.IntRange(0, 100).Draw(t, "measurement")
		model := reflect.TypeFor[Sleep]()
		for i := 0; i < model.NumField(); i++ {
			key := model.Field(i).Tag.Get("json")
			switch key {
			case "calendarDate", "napTimeSeconds":
				continue
			case "sleepScores":
				// The overall score is the only nested measurement.
				fields[key] = map[string]any{"overall": map[string]int{"value": value}}
			default:
				fields[key] = value
			}
			if sleep, err := parseSleepFields(t, day, fields); sleep != nil || !errors.Is(err, ErrSleepDate) {
				t.Fatalf("nightly field %s did not trigger a date error", key)
			}
			delete(fields, key)
		}
	})
}
