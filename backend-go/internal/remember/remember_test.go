package remember

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"
)

type asked struct {
	*Cache[string, int]
	times int
}

func (a *asked) get(t *testing.T, key string) int {
	t.Helper()
	v, err := a.Get(t.Context(), key, func(context.Context) (int, bool, error) { a.times++; return a.times, true, nil })
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func TestAnswersAreKeptForAWhile(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := asked{Cache: New[string, int](time.Minute, 10)}
		first := c.get(t, "a")
		time.Sleep(time.Minute)
		if again := c.get(t, "a"); again != first {
			t.Errorf("asked again: %d", again)
		}
		time.Sleep(time.Second)
		if later := c.get(t, "a"); later == first {
			t.Error("the answer is too old")
		}
	})
}

func TestTheLeastUsedAnswerGoesFirst(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := asked{Cache: New[string, int](time.Minute, 2)}
		for _, key := range []string{"a", "b", "a", "c"} {
			c.get(t, key)
			time.Sleep(time.Second)
		}
		if c.get(t, "a"); c.times != 3 {
			t.Errorf("a was forgotten: asked %d times", c.times)
		}
		if c.get(t, "b"); c.times != 4 {
			t.Errorf("b was not forgotten: asked %d times", c.times)
		}
	})
}

func TestErrorsAndWhatShallNotBeKept(t *testing.T) {
	c := New[string, int](time.Minute, 10)
	failure := errors.New("failure")
	if _, err := c.Get(t.Context(), "a", func(context.Context) (int, bool, error) { return 0, true, failure }); err != failure {
		t.Error(err)
	}
	if _, err := c.Get(t.Context(), "a", func(context.Context) (int, bool, error) { panic("oh") }); err == nil {
		t.Error("the panic is lost")
	}
	if v, _ := c.Get(t.Context(), "a", func(context.Context) (int, bool, error) { return 1, false, nil }); v != 1 {
		t.Error(v)
	}
	if v, _ := c.Get(t.Context(), "a", func(context.Context) (int, bool, error) { return 2, true, nil }); v != 2 {
		t.Error("the answer before was not to be kept")
	}
}

func TestOneQuestionForAllAndTheAnswerComesLater(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := New[string, int](time.Hour, 10)
		times := 0
		slow := func(context.Context) (int, bool, error) { times++; time.Sleep(10 * time.Second); return 7, true, nil }
		patient := make(chan int)
		go func() { v, _ := c.Get(t.Context(), "a", slow); patient <- v }()
		synctest.Wait()
		ctx, stop := context.WithTimeout(t.Context(), time.Second)
		defer stop()
		if _, err := c.Get(ctx, "a", slow); !errors.Is(err, context.DeadlineExceeded) {
			t.Error(err)
		}
		if v := <-patient; v != 7 || times != 1 {
			t.Errorf("got %d, asked %d times", v, times)
		}
	})
}
