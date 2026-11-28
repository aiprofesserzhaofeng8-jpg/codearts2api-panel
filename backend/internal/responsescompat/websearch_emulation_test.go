package apicompat

import (
	"errors"
	"testing"
)

func TestWebSearchStreamStopsOnWriteError(t *testing.T) {
	message := WebSearchMessage("m", "t", "model", "query", nil)
	sentinel := errors.New("client disconnected")
	for failAt := 1; failAt <= 10; failAt++ {
		calls := 0
		err := StreamWebSearchMessage(message, func(_ string, _ any) error {
			calls++
			if calls == failAt {
				return sentinel
			}
			return nil
		})
		if !errors.Is(err, sentinel) || calls != failAt {
			t.Fatalf("failure=%d calls=%d err=%v", failAt, calls, err)
		}
	}
}
