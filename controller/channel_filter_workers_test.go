package controller

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/songquanpeng/one-api/model"
)

func makeTestChannels(n int) []*model.Channel {
	channels := make([]*model.Channel, n)
	for i := range channels {
		channels[i] = &model.Channel{Id: i + 1}
	}
	return channels
}

func TestRunChannelWorkersProcessesEachChannelOnce(t *testing.T) {
	channels := makeTestChannels(100)
	var mu sync.Mutex
	seen := make(map[int]int)
	runChannelWorkers(channels, 8, func(channel *model.Channel) {
		mu.Lock()
		seen[channel.Id]++
		mu.Unlock()
	})
	if len(seen) != len(channels) {
		t.Fatalf("processed %d distinct channels, want %d", len(seen), len(channels))
	}
	for id, count := range seen {
		if count != 1 {
			t.Fatalf("channel %d processed %d times, want 1", id, count)
		}
	}
}

func TestRunChannelWorkersRespectsConcurrencyLimit(t *testing.T) {
	for _, tc := range []struct {
		concurrency int
		wantMax     int64
	}{
		{concurrency: 4, wantMax: 4},
		{concurrency: 0, wantMax: 1},
		{concurrency: -3, wantMax: 1},
	} {
		var current, peak int64
		runChannelWorkers(makeTestChannels(40), tc.concurrency, func(*model.Channel) {
			n := atomic.AddInt64(&current, 1)
			for {
				p := atomic.LoadInt64(&peak)
				if n <= p || atomic.CompareAndSwapInt64(&peak, p, n) {
					break
				}
			}
			time.Sleep(2 * time.Millisecond)
			atomic.AddInt64(&current, -1)
		})
		if peak > tc.wantMax {
			t.Fatalf("concurrency=%d: peak %d exceeds %d", tc.concurrency, peak, tc.wantMax)
		}
		if tc.wantMax > 1 && peak < 2 {
			t.Fatalf("concurrency=%d: peak %d, expected parallel execution", tc.concurrency, peak)
		}
	}
}

func TestRunChannelWorkersEmpty(t *testing.T) {
	called := false
	runChannelWorkers(nil, 8, func(*model.Channel) { called = true })
	if called {
		t.Fatal("fn should not be called for empty channel list")
	}
}
