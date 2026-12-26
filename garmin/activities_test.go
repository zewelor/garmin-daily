package garmin

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func activityJSON(id int, local, gmt, extra string) string {
	return fmt.Sprintf(`{"activityId":%d,"activityName":"ride","startTimeLocal":%q,"startTimeGMT":%q,"activityType":{"typeKey":"cycling"}%s}`, id, local, gmt, extra)
}

func activityPage(count int, local, gmt string) string {
	items := make([]string, count)
	for i := range items {
		items[i] = activityJSON(i+1, local, gmt, "")
	}
	return "[" + strings.Join(items, ",") + "]"
}

func TestActivitiesPaginateAndPreserveMonitoringWireModel(t *testing.T) {
	const from, to = "2026-03-29", "2026-03-29"
	var starts []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		starts = append(starts, q.Get("start"))
		if q.Get("limit") != "100" || q.Get("startDate") != from || q.Get("endDate") != to || q.Get("sortOrder") != "asc" || q.Get("excludeChildren") != "false" {
			t.Errorf("monitoring activity query changed: %v", q)
		}
		switch q.Get("start") {
		case "0":
			items := make([]string, 100)
			for i := range items {
				extra := ""
				if i == 0 {
					extra = `,"duration":0,"distance":0,"averageSpeed":1e-10,"calories":0,"averageHR":0,"aerobicTrainingEffect":0,"activityTrainingLoad":1.234567890123456789,"totalSets":0,"totalReps":0,"maxDepth":0,"differenceBodyBattery":-100,"summarizedExerciseSets":[{"category":"strength_training","subCategory":"bench_press","reps":0,"sets":0,"duration":0,"maxWeight":0,"volume":0}]`
				}
				items[i] = activityJSON(i+1, "2026-03-29 02:30:00", "2026-03-29 01:30:00", extra)
			}
			fmt.Fprintf(w, "[%s]", strings.Join(items, ","))
		case "100":
			fmt.Fprint(w, "[", activityJSON(101, "2026-03-29 02:30:00", "2026-03-29 01:30:00", ""), "]")
		case "101":
			fmt.Fprint(w, `[]`)
		default:
			t.Errorf("unexpected offset %q", q.Get("start"))
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer server.Close()
	client := NewClient(server.URL, server.Client())
	activities, err := client.Activities(context.Background(), from, to)
	if err != nil {
		t.Fatal(err)
	}
	if len(activities) != 101 || strings.Join(starts, ",") != "0,100,101" {
		t.Fatalf("activities=%d offsets=%v", len(activities), starts)
	}
	a := activities[0]
	if a.ID != 1 || a.Name != "ride" || a.StartLocal != "2026-03-29 02:30:00" || a.StartGMT != "2026-03-29 01:30:00" || a.Type.Key != "cycling" {
		t.Fatalf("monitoring wire fields changed: %+v", a)
	}
	if a.Duration == nil || a.Duration.String() != "0" || a.Distance == nil || a.Distance.String() != "0" || a.AverageSpeed == nil || a.AverageSpeed.String() != "1e-10" || a.TrainingLoad == nil || a.TrainingLoad.String() != "1.234567890123456789" {
		t.Fatalf("optional zero or exact activity values lost: %+v", a)
	}
	if a.BodyBatteryChange == nil || *a.BodyBatteryChange != -100 || a.TotalSets == nil || *a.TotalSets != 0 || len(a.Exercises) != 1 || a.Exercises[0].Volume == nil || a.Exercises[0].Volume.String() != "0" {
		t.Fatalf("extended activity fields lost: %+v", a)
	}
}

func TestActivitiesRejectInvalidPages(t *testing.T) {
	const local, gmt = "2026-10-26 00:15:00", "2026-10-25 23:15:00"
	page := func(extra string) string {
		return "[" + activityJSON(1, local, gmt, extra) + "]"
	}
	row := activityJSON(1, local, gmt, "")
	valid := "[" + row + "]"
	full := activityPage(100, local, gmt)
	for _, tc := range []struct {
		name  string
		pages []string
	}{
		{"duplicate within page", []string{"[" + row + "," + row + "]"}},
		{"duplicate across pages", []string{full, valid}},
		{"child reuses a root ID", []string{full, page(`,"parentId":2`)}},
		{"repeated page", []string{full, full}},
		{"missing ID", []string{strings.Replace(valid, `"activityId":1,`, "", 1)}},
		{"fractional ID", []string{strings.Replace(valid, `"activityId":1`, `"activityId":1.5`, 1)}},
		{"missing timestamp", []string{`[{"activityId":1,"startTimeLocal":"2026-10-26 00:15:00","activityType":{"typeKey":"cycling"}}]`}},
		{"missing sport", []string{`[{"activityId":1,"startTimeLocal":"2026-10-26 00:15:00","startTimeGMT":"2026-10-25 23:15:00"}]`}},
		{"local date outside range", []string{"[" + activityJSON(1, "2026-10-27 00:15:00", "2026-10-26 23:15:00", "") + "]"}},
		{"negative parent ID", []string{page(`,"parentId":-1`)}},
		{"negative average speed", []string{page(`,"averageSpeed":-1`)}},
		{"negative time in zone", []string{page(`,"hrTimeInZone_1":-1`)}},
		{"invalid Body Battery change", []string{page(`,"differenceBodyBattery":101`)}},
		{"negative exercise volume in child", []string{page(`,"parentId":2,"summarizedExerciseSets":[{"volume":-1}]`)}},
		{"null response", []string{"null"}},
		{"object response", []string{`{"activities":[]}`}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				calls++
				if calls > len(tc.pages) {
					// End pagination cleanly if the client accepts the bad page.
					fmt.Fprint(w, `[]`)
					return
				}
				fmt.Fprint(w, tc.pages[calls-1])
			}))
			defer server.Close()
			client := NewClient(server.URL, server.Client())
			got, err := client.Activities(context.Background(), "2026-10-26", "2026-10-26")
			if err == nil || got != nil || calls != len(tc.pages) {
				t.Fatalf("activities=%d err=%v calls=%d, want nil activities and error on page %d", len(got), err, calls, len(tc.pages))
			}
			if strings.Contains(err.Error(), tc.pages[len(tc.pages)-1]) {
				t.Fatalf("response body leaked: %v", err)
			}
		})
	}
}

func TestActivitiesRejectSecondPageError(t *testing.T) {
	const body = "secret upstream response"
	var starts []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := r.URL.Query().Get("start")
		starts = append(starts, start)
		if start == "0" {
			fmt.Fprint(w, activityPage(100, "2026-10-26 00:15:00", "2026-10-25 23:15:00"))
			return
		}
		w.Header().Set("Retry-After", "0")
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprint(w, body)
	}))
	defer server.Close()
	got, err := NewClient(server.URL, server.Client()).Activities(context.Background(), "2026-10-26", "2026-10-26")
	if err == nil || got != nil || strings.Join(starts, ",") != "0,100,100,100" {
		t.Fatalf("activities=%d err=%v offsets=%v, want nil activities and error after retries", len(got), err, starts)
	}
	if strings.Contains(err.Error(), body) {
		t.Fatalf("response body leaked: %v", err)
	}
}

func TestActivitiesIncludeSourceLocalDateBoundaries(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("startDate") != "2026-10-25" || r.URL.Query().Get("endDate") != "2026-10-27" {
			t.Errorf("unexpected range: %v", r.URL.Query())
		}
		if r.URL.Query().Get("start") == "2" {
			fmt.Fprint(w, `[]`)
			return
		}
		fmt.Fprint(w, "[",
			activityJSON(1, "2026-10-25 00:00:00", "2026-10-24 23:00:00", ""), ",",
			activityJSON(2, "2026-10-27 23:59:59", "2026-10-27 22:59:59", ""), "]")
	}))
	defer server.Close()
	client := NewClient(server.URL, server.Client())
	activities, err := client.Activities(context.Background(), "2026-10-25", "2026-10-27")
	if err != nil || len(activities) != 2 || activities[0].StartLocal[:10] != "2026-10-25" || activities[1].StartLocal[:10] != "2026-10-27" {
		t.Fatalf("activities=%+v err=%v", activities, err)
	}
}
