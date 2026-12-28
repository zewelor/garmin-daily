package garmin

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestDefaultRetryWaitAcceptsTwoMinutes(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "120")
		w.WriteHeader(http.StatusGatewayTimeout)
	}))
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	err := NewClient(s.URL, s.Client()).Authenticate(ctx, "key")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected to wait until cancellation, got %v", err)
	}
}

func TestConfiguredRetryWait(t *testing.T) {
	for _, tc := range []struct {
		name   string
		header string
		limit  time.Duration
		wait   bool
	}{
		{"accept at limit", "2", 2 * time.Second, true},
		{"reject above limit", "2", time.Second, false},
		{"reject date above limit", time.Now().Add(3 * time.Minute).UTC().Format(http.TimeFormat), time.Minute, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.Header().Set("Retry-After", tc.header)
				w.WriteHeader(http.StatusGatewayTimeout)
			}))
			defer s.Close()
			c := NewClient(s.URL, s.Client())
			c.RetryMaxWait = tc.limit
			ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
			defer cancel()
			err := c.Authenticate(ctx, "key")
			if tc.wait && !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("expected to wait until cancellation, got %v", err)
			}
			if !tc.wait && (err == nil || !strings.Contains(err.Error(), "exceeds "+tc.limit.String())) {
				t.Fatalf("expected configured limit error, got %v", err)
			}
			if calls != 1 {
				t.Fatalf("calls=%d, want 1", calls)
			}
		})
	}
}

func TestHTTPFailures(t *testing.T) {
	for _, status := range []int{401, 404, 429, 500} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			calls := 0
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				w.Header().Set("Retry-After", "0")
				w.WriteHeader(status)
				fmt.Fprint(w, "secret response")
			}))
			defer s.Close()
			c := NewClient(s.URL, s.Client())
			err := c.Authenticate(context.Background(), "test-key")
			want := 1
			if status == 429 || status == 500 {
				want = 3
			}
			if calls != want || err == nil {
				t.Fatalf("calls=%d want=%d err=%v", calls, want, err)
			}
			if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "test-key") {
				t.Fatal("leaked credentials/body")
			}
		})
	}
}

func TestRetryThenSuccessAndCancellation(t *testing.T) {
	calls := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(503)
			return
		}
		fmt.Fprint(w, "token")
	}))
	defer s.Close()
	c := NewClient(s.URL, s.Client())
	if err := c.Authenticate(context.Background(), "key"); err != nil || calls != 2 {
		t.Fatalf("calls=%d err=%v", calls, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := c.Authenticate(ctx, "key"); err == nil {
		t.Fatal("ignored cancellation")
	}
}

func TestTimeoutAndLongRetryAfter(t *testing.T) {
	t.Run("timeout", func(t *testing.T) {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(50 * time.Millisecond)
			fmt.Fprint(w, "token")
		}))
		defer s.Close()
		h := s.Client()
		h.Timeout = 5 * time.Millisecond
		if err := NewClient(s.URL, h).Authenticate(context.Background(), "key"); err == nil {
			t.Fatal("ignored timeout")
		}
	})
	t.Run("long retry-after", func(t *testing.T) {
		calls := 0
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			w.Header().Set("Retry-After", "99999999999")
			w.WriteHeader(429)
		}))
		defer s.Close()
		if err := NewClient(s.URL, s.Client()).Authenticate(context.Background(), "key"); err == nil || calls != 1 {
			t.Fatalf("unbounded retry calls=%d err=%v", calls, err)
		}
	})
}

func TestAuthenticateFailurePreservesPreviousToken(t *testing.T) {
	calls := 0
	var gotAuth string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == tokenPath {
			calls++
			if calls == 1 {
				fmt.Fprint(w, "good-token")
				return
			}
			fmt.Fprint(w, "bad token with spaces")
			return
		}
		gotAuth = r.Header.Get("Authorization")
		fmt.Fprint(w, `{"data":[{"calendarDate":"2026-03-29"}]}`)
	}))
	defer s.Close()

	c := NewClient(s.URL, s.Client())
	if err := c.Authenticate(context.Background(), "key"); err != nil {
		t.Fatalf("initial Authenticate() error = %v", err)
	}
	if err := c.Authenticate(context.Background(), "key"); err == nil {
		t.Fatal("expected second Authenticate() with malformed token to fail")
	}
	if _, err := c.DailySummary(context.Background(), "2026-03-29"); err != nil {
		t.Fatalf("DailySummary() after failed re-auth error = %v", err)
	}
	if gotAuth != "Bearer good-token" {
		t.Fatalf("Authorization = %q, want %q", gotAuth, "Bearer good-token")
	}
}
