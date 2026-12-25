package lab

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func testThroughputServices(t *testing.T, response func(int) (int, []byte, time.Duration)) (services, func()) {
	t.Helper()
	var active atomic.Int32
	var peak atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		current := active.Add(1)
		for {
			old := peak.Load()
			if current <= old || peak.CompareAndSwap(old, current) {
				break
			}
		}
		defer active.Add(-1)
		if r.URL.Path != "/v2/screen" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		var envelope struct {
			Ordinal int `json:"ordinal"`
		}
		if err := json.NewDecoder(r.Body).Decode(&envelope); err != nil {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		status, body, delay := response(envelope.Ordinal)
		time.Sleep(delay)
		w.WriteHeader(status)
		_, _ = w.Write(body)
	}))
	endpoint, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	svc := services{nodeBase: endpoint, client: &http.Client{Timeout: time.Second}}
	return svc, func() {
		server.Close()
		t.Logf("HTTP handler peak in-flight: %d", peak.Load())
	}
}

func envelopes(count int) [][]byte {
	result := make([][]byte, count)
	for ordinal := range result {
		result[ordinal] = []byte(fmt.Sprintf(`{"ordinal":%d}`, ordinal))
	}
	return result
}

func TestCaptureClosedLoopUsesFixedWorkersAndOrdinalExactlyOnce(t *testing.T) {
	svc, closeServer := testThroughputServices(t, func(ordinal int) (int, []byte, time.Duration) {
		delay := time.Millisecond
		if ordinal == 0 {
			delay = 30 * time.Millisecond
		}
		return http.StatusOK, []byte("ok"), delay
	})
	defer closeServer()
	for _, concurrency := range []int{1, 2, 4} {
		pass := captureClosedLoop(context.Background(), svc, envelopes(12), concurrency, 16, 192)
		if pass.failure != nil || pass.attempted != 12 || pass.completedResponse != 12 {
			t.Fatalf("C=%d pass failed: %+v", concurrency, pass)
		}
		if pass.peakInFlight < 1 || pass.peakInFlight > concurrency {
			t.Fatalf("C=%d peak in-flight is outside bound: %d", concurrency, pass.peakInFlight)
		}
		seen := make(map[int]int, 12)
		for ordinal, response := range pass.slots {
			if !response.attempted || response.status != http.StatusOK || string(response.body) != "ok" {
				t.Fatalf("C=%d ordinal %d has invalid capture: %+v", concurrency, ordinal, response)
			}
			seen[ordinal]++
		}
		for ordinal := 0; ordinal < 12; ordinal++ {
			if seen[ordinal] != 1 {
				t.Fatalf("C=%d ordinal %d admitted %d times", concurrency, ordinal, seen[ordinal])
			}
		}
		if concurrency > 1 && pass.slots[1].completionSequence >= pass.slots[0].completionSequence {
			t.Fatalf("C=%d did not preserve out-of-order completion evidence", concurrency)
		}
	}
}

func TestCaptureClosedLoopStopsAdmissionAndBoundsBodiesAndAggregate(t *testing.T) {
	var seen atomic.Int32
	svc, closeServer := testThroughputServices(t, func(ordinal int) (int, []byte, time.Duration) {
		seen.Add(1)
		if ordinal == 0 {
			return http.StatusInternalServerError, []byte("failure"), 5 * time.Millisecond
		}
		return http.StatusOK, []byte("1234"), 30 * time.Millisecond
	})
	pass := captureClosedLoop(context.Background(), svc, envelopes(8), 2, 4, 8)
	closeServer()
	if pass.failure == nil || pass.attempted > 2 || seen.Load() > 2 {
		t.Fatalf("failure did not stop bounded admission: %+v, seen=%d", pass, seen.Load())
	}

	oversized, closeOversized := testThroughputServices(t, func(int) (int, []byte, time.Duration) {
		return http.StatusOK, []byte("12345"), 0
	})
	defer closeOversized()
	pass = captureClosedLoop(context.Background(), oversized, envelopes(1), 1, 4, 8)
	if pass.failure == nil || pass.retainedBytes != 0 {
		t.Fatalf("oversized body was retained or accepted: %+v", pass)
	}

	exact, closeExact := testThroughputServices(t, func(int) (int, []byte, time.Duration) {
		return http.StatusOK, []byte("1234"), 0
	})
	defer closeExact()
	pass = captureClosedLoop(context.Background(), exact, envelopes(2), 1, 4, 8)
	if pass.failure != nil || pass.retainedBytes != 8 || pass.completedResponse != 2 {
		t.Fatalf("exact response/aggregate boundaries failed: %+v", pass)
	}
}

func TestCaptureClosedLoopCancellationDrainsAdmittedWorkers(t *testing.T) {
	entered := make(chan struct{}, 2)
	svc, closeServer := testThroughputServices(t, func(ordinal int) (int, []byte, time.Duration) {
		entered <- struct{}{}
		if ordinal == 0 {
			return http.StatusInternalServerError, []byte("fail"), 10 * time.Millisecond
		}
		return http.StatusOK, []byte("ok"), 100 * time.Millisecond
	})
	defer closeServer()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	var wg sync.WaitGroup
	wg.Add(1)
	done := make(chan throughputPass, 1)
	go func() {
		defer wg.Done()
		done <- captureClosedLoop(ctx, svc, envelopes(10), 2, 16, 64)
	}()
	<-entered
	<-entered
	pass := <-done
	wg.Wait()
	if pass.failure == nil || pass.attempted != 2 {
		t.Fatalf("terminal failure did not stop further admission after draining peers: %+v", pass)
	}
}
