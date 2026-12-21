package intellogin

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/dhana0123/bellu-code/internal/intellogin/intellogintest"
	"pgregory.net/rapid"
)

type p12Vault struct{}

func (p12Vault) Get(context.Context, string) (string, bool, error) { return "", false, nil }
func (p12Vault) Put(context.Context, string, string) error         { return nil }
func (p12Vault) Delete(context.Context, string) error              { return nil }

type p12Clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *p12Clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *p12Clock) add(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// Feature: bellu-intel-login, Property 12: Client poll spacing
//
// **Validates: Requirements 11.2, 11.3**
func TestProperty12ClientPollSpacing(t *testing.T) {
	rapid.Check(t, func(rt *rapid.T) {
		fake := intellogintest.New()
		defer fake.Close()
		clk := &p12Clock{t: time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)}
		svc, err := NewService(Options{
			IntelURL:   fake.URL,
			Vault:      p12Vault{},
			Now:        clk.now,
			DeviceName: "p12",
		})
		if err != nil {
			rt.Fatal(err)
		}
		ctx := context.Background()
		d, err := svc.DeviceStart(ctx)
		if err != nil {
			rt.Fatal(err)
		}
		interval := time.Duration(d.Interval) * time.Second
		var last time.Time
		contacted := false
		count := fake.Count("/oauth/token")

		steps := rapid.IntRange(1, 40).Draw(rt, "steps")
		for i := 0; i < steps; i++ {
			// at most 12 s per step, 40 steps: stays inside the 600 s device lifetime
			clk.add(time.Duration(rapid.IntRange(0, 12000).Draw(rt, "advanceMs")) * time.Millisecond)
			slow := rapid.Bool().Draw(rt, "slowDown")
			if slow {
				fake.SlowDownNext(1)
			}
			now := clk.now()
			mayContact := !contacted || now.Sub(last) >= interval

			res, err := svc.DevicePoll(ctx)
			if err != nil {
				rt.Fatalf("step %d: %v", i, err)
			}
			if res.Result != ResultPending {
				rt.Fatalf("step %d: result %q, want pending", i, res.Result)
			}
			n := fake.Count("/oauth/token")
			did := n - count
			count = n
			if did > 1 {
				rt.Fatalf("step %d: %d contacts in one poll", i, did)
			}
			if did == 1 && !mayContact {
				rt.Fatalf("step %d: Intel contacted %v after last contact, interval %v", i, now.Sub(last), interval)
			}
			if did == 0 && mayContact {
				rt.Fatalf("step %d: Intel not contacted although interval %v elapsed", i, interval)
			}
			if did == 1 {
				contacted, last = true, now
				if slow {
					interval += 5 * time.Second
				}
			} else if slow {
				// the queued slow_down was not consumed; clear it for the next step
				fake.SlowDownNext(0)
			}
		}
	})
}
