package coro_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/nnikolash/go-chrono"
	"github.com/nnikolash/go-coro"
	"github.com/stretchr/testify/require"
)

// Production runs on RealClock and a backtest on Simulator. Both must start the tasks of one source in the order
// of posting: otherwise an older price overwrites a newer one in production and never does in a backtest.
func TestEventLoop_TasksStartInTheOrderOfPosting(t *testing.T) {
	post := map[string]func(loop coro.EventLoop, task func(i int) func(coro.Context)){
		"from outside": func(loop coro.EventLoop, task func(i int) func(coro.Context)) {
			for i := 0; i < 5; i++ {
				loop.AddTask(task(i))
			}
		},
		"from a task": func(loop coro.EventLoop, task func(i int) func(coro.Context)) {
			loop.AddTask(func(ctx coro.Context) {
				for i := 0; i < 4; i++ {
					loop.AddTask(task(i))
				}
				ctx.Go(task(4))
			})
		},
		"through Callback1": func(loop coro.EventLoop, task func(i int) func(coro.Context)) {
			onMessage := coro.Callback1(loop, func(ctx coro.Context, i int) { task(i)(ctx) })
			for i := 0; i < 5; i++ {
				onMessage(i)
			}
		},
		"of one planned moment": func(loop coro.EventLoop, task func(i int) func(coro.Context)) {
			at := loop.Clock().Now().Add(time.Millisecond)
			for i := 0; i < 5; i++ {
				loop.AddPlannedTask(at, task(i))
			}
		},
	}

	for name, post := range post {
		for _, clockName := range []string{"simulator", "real"} {
			t.Run(name+"/"+clockName, func(t *testing.T) {
				for round := 0; round < 100; round++ {
					var clock chrono.Clock = chrono.NewRealClock()
					if clockName == "simulator" {
						clock = chrono.NewSimulator(time.Now())
					}

					var started []int
					var all sync.WaitGroup
					all.Add(5)
					post(coro.NewEventLoop(clock), func(i int) func(coro.Context) {
						return func(coro.Context) { started = append(started, i); all.Done() }
					})
					if sim, ok := clock.(*chrono.Simulator); ok {
						_, err := sim.ProcessAll(context.Background())
						require.NoError(t, err)
					}
					all.Wait()
					require.Equal(t, []int{0, 1, 2, 3, 4}, started)
				}
			})
		}
	}
}

// Coroutines that wait for one moment wake up in the order they fell asleep in.
func TestSleepUntil_CoroutinesOfOneMomentWakeInTheOrderTheyFellAsleep(t *testing.T) {
	moments := map[string]func(now time.Time) time.Time{
		"with a monotonic reading": func(now time.Time) time.Time { return now.Add(2 * time.Millisecond) },
		"wall clock only":          func(now time.Time) time.Time { return now.Add(2 * time.Millisecond).UTC().Round(0) },
	}

	for name, moment := range moments {
		for _, clockName := range []string{"simulator", "real"} {
			t.Run(name+"/"+clockName, func(t *testing.T) {
				for round := 0; round < 50; round++ {
					var clock chrono.Clock = chrono.NewRealClock()
					if clockName == "simulator" {
						clock = chrono.NewSimulator(time.Now())
					}
					loop := coro.NewEventLoop(clock)
					at := moment(clock.Now())

					var woke []int
					var all sync.WaitGroup
					all.Add(4)
					for i := 0; i < 4; i++ {
						loop.AddTask(func(ctx coro.Context) {
							ctx.SleepUntil(at)
							woke = append(woke, i)
							all.Done()
						})
					}
					if sim, ok := clock.(*chrono.Simulator); ok {
						_, err := sim.ProcessAll(context.Background())
						require.NoError(t, err)
					}
					all.Wait()
					require.Equal(t, []int{0, 1, 2, 3}, woke)
				}
			})
		}
	}
}

// What AddUrgentTask promises and what it does not, on both clocks: it overtakes the tasks of the loop, but not
// the coroutines that a context has put into the queue of the clock itself.
func TestAddUrgentTask_OvertakesTasksOfTheLoopButNotChildrenOfAContext(t *testing.T) {
	for _, clockName := range []string{"simulator", "real"} {
		t.Run(clockName, func(t *testing.T) {
			for round := 0; round < 100; round++ {
				var clock chrono.Clock = chrono.NewRealClock()
				if clockName == "simulator" {
					clock = chrono.NewSimulator(time.Now())
				}
				loop := coro.NewEventLoop(clock)

				var ran []string
				var all sync.WaitGroup
				all.Add(3)
				task := func(name string) func(coro.Context) {
					return func(coro.Context) { ran = append(ran, name); all.Done() }
				}
				loop.AddTask(func(ctx coro.Context) {
					ctx.Go(task("child"))
					loop.AddTask(task("task"))
					loop.AddUrgentTask(task("urgent"))
				})
				if sim, ok := clock.(*chrono.Simulator); ok {
					_, err := sim.ProcessAll(context.Background())
					require.NoError(t, err)
				}
				all.Wait()
				require.Equal(t, []string{"child", "urgent", "task"}, ran)
			}
		})
	}
}
